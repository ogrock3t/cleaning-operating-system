package admin

import (
	"context"
	"github.com/google/uuid"
	rules "github.com/ogrock3t/cleaning-operating-system/internal/domain/admin"
	"github.com/ogrock3t/cleaning-operating-system/internal/model"
	"strings"
	"time"
)

type Service struct {
	repo   Repository
	tx     Transactions
	outbox Outbox
	hash   func(string) (string, error)
	now    func() time.Time
}

func New(r Repository, tx Transactions, outbox Outbox, hash func(string) (string, error), now func() time.Time) *Service {
	return &Service{r, tx, outbox, hash, now}
}
func (s *Service) Filter(user model.StaffUser, f model.AdminFilter) (model.AdminFilter, error) {
	if user.Role != "ADMIN" {
		return f, rules.ErrForbidden
	}
	if user.BuildingID != nil {
		if f.BuildingID != nil && *f.BuildingID != *user.BuildingID {
			return f, rules.ErrForbidden
		}
		f.BuildingID = user.BuildingID
	}
	if f.Limit == 0 {
		f.Limit = 50
	}
	if f.Limit < 1 || f.Limit > 100 || f.Offset < 0 || f.Offset > 1000000 {
		return f, rules.Invalid("Проверьте параметры списка.")
	}
	if f.Role != "" && f.Role != "ADMIN" && f.Role != "WORKER" {
		return f, rules.Invalid("Проверьте роль.")
	}
	if f.From != nil && f.To != nil && !f.From.Before(*f.To) {
		return f, rules.Invalid("Начало периода должно быть раньше окончания.")
	}
	return f, nil
}
func (s *Service) Buildings(ctx context.Context, u model.StaffUser, f model.AdminFilter) (model.Page[model.AdminBuilding], error) {
	f, e := s.Filter(u, f)
	if e != nil {
		return model.Page[model.AdminBuilding]{}, e
	}
	return s.repo.Buildings(ctx, f)
}
func (s *Service) Locations(ctx context.Context, u model.StaffUser, f model.AdminFilter) (model.Page[model.AdminLocation], error) {
	f, e := s.Filter(u, f)
	if e != nil {
		return model.Page[model.AdminLocation]{}, e
	}
	return s.repo.Locations(ctx, f)
}
func (s *Service) Users(ctx context.Context, u model.StaffUser, f model.AdminFilter) (model.Page[model.StaffUser], error) {
	f, e := s.Filter(u, f)
	if e != nil {
		return model.Page[model.StaffUser]{}, e
	}
	return s.repo.Users(ctx, f)
}
func (s *Service) Shifts(ctx context.Context, u model.StaffUser, f model.AdminFilter) (model.Page[model.Shift], error) {
	f, e := s.Filter(u, f)
	if e != nil {
		return model.Page[model.Shift]{}, e
	}
	return s.repo.Shifts(ctx, f)
}
func (s *Service) catalog(ctx context.Context, u model.StaffUser, run func(context.Context) error) error {
	if u.Role != "ADMIN" {
		return rules.ErrForbidden
	}
	return s.tx.WithinTransaction(ctx, func(ctx context.Context) error {
		if err := s.repo.LockCatalog(ctx); err != nil {
			return err
		}
		return run(ctx)
	})
}
func (s *Service) SaveBuilding(ctx context.Context, u model.StaffUser, id uuid.UUID, in model.BuildingInput) error {
	if id == uuid.Nil && u.BuildingID != nil {
		return rules.ErrForbidden
	}
	if id != uuid.Nil {
		if err := rules.Scope(u, id); err != nil {
			return err
		}
	}
	in.Name = strings.TrimSpace(in.Name)
	if err := rules.Building(in); err != nil {
		return err
	}
	return s.catalog(ctx, u, func(ctx context.Context) error { return s.repo.SaveBuilding(ctx, id, in) })
}
func (s *Service) SaveLocation(ctx context.Context, u model.StaffUser, id uuid.UUID, in model.LocationInput) error {
	in.Floor = strings.TrimSpace(in.Floor)
	in.Room = strings.TrimSpace(in.Room)
	if !rules.Label(in.Floor, 100) || !rules.Label(in.Room, 100) {
		return rules.Invalid("Укажите этаж и название помещения до 100 символов.")
	}
	return s.catalog(ctx, u, func(ctx context.Context) error {
		b := in.BuildingID
		if id != uuid.Nil {
			var err error
			b, err = s.repo.LocationBuilding(ctx, id)
			if err != nil {
				return err
			}
			if in.BuildingID != uuid.Nil && in.BuildingID != b {
				return rules.Invalid("Перенос помещения в другой корпус недоступен.")
			}
		}
		if b == uuid.Nil {
			return rules.Invalid("Выберите корпус.")
		}
		if err := rules.Scope(u, b); err != nil {
			return err
		}
		in.BuildingID = b
		return s.repo.SaveLocation(ctx, id, in)
	})
}
func (s *Service) RotateQR(ctx context.Context, u model.StaffUser, id uuid.UUID) error {
	return s.catalog(ctx, u, func(ctx context.Context) error {
		b, e := s.repo.LocationBuilding(ctx, id)
		if e != nil {
			return e
		}
		if e = rules.Scope(u, b); e != nil {
			return e
		}
		return s.repo.RotateQR(ctx, id, s.now())
	})
}
func (s *Service) QR(ctx context.Context, u model.StaffUser, id uuid.UUID) (string, error) {
	b, e := s.repo.LocationBuilding(ctx, id)
	if e != nil {
		return "", e
	}
	if e = rules.Scope(u, b); e != nil {
		return "", e
	}
	return s.repo.QRToken(ctx, id)
}
func (s *Service) SaveUser(ctx context.Context, u model.StaffUser, id uuid.UUID, in model.UserInput) error {
	in.Name = strings.TrimSpace(in.Name)
	in.Login = strings.ToLower(strings.TrimSpace(in.Login))
	if err := rules.User(in, id == uuid.Nil); err != nil {
		return err
	}
	var hash string
	if id == uuid.Nil {
		var err error
		hash, err = s.hash(in.Password)
		if err != nil {
			return err
		}
	}
	return s.catalog(ctx, u, func(ctx context.Context) error {
		if u.BuildingID != nil {
			if in.Role != "WORKER" || in.BuildingID == nil || *in.BuildingID != *u.BuildingID {
				return rules.ErrForbidden
			}
			if id != uuid.Nil {
				before, e := s.repo.User(ctx, id)
				if e != nil {
					return e
				}
				if before.Role != "WORKER" || before.BuildingID == nil || *before.BuildingID != *u.BuildingID {
					return rules.ErrForbidden
				}
			}
		}
		if id == u.ID && (!in.Active || in.Role != u.Role || (u.BuildingID == nil) != (in.BuildingID == nil) || u.BuildingID != nil && *in.BuildingID != *u.BuildingID) {
			return rules.ErrConflict
		}
		return s.repo.SaveUser(ctx, id, in, hash, s.now())
	})
}
func (s *Service) Password(ctx context.Context, u model.StaffUser, id uuid.UUID, password string) error {
	if !rules.Password(password) {
		return rules.Invalid("Пароль должен содержать от 4 до 128 символов.")
	}
	hash, e := s.hash(password)
	if e != nil {
		return e
	}
	return s.catalog(ctx, u, func(ctx context.Context) error {
		target, e := s.repo.User(ctx, id)
		if e != nil {
			return e
		}
		if u.BuildingID != nil && (target.Role != "WORKER" || target.BuildingID == nil || *target.BuildingID != *u.BuildingID) {
			return rules.ErrForbidden
		}
		return s.repo.SetPassword(ctx, id, hash, s.now())
	})
}
func (s *Service) SaveShift(ctx context.Context, u model.StaffUser, id uuid.UUID, in model.ShiftInput) error {
	if in.StartsAt.IsZero() || !in.StartsAt.Before(in.EndsAt) || !s.now().Before(in.EndsAt) || in.EndsAt.Sub(in.StartsAt) > 7*24*time.Hour {
		return rules.Invalid("Укажите интервал смены до 7 дней с окончанием в будущем.")
	}
	return s.catalog(ctx, u, func(ctx context.Context) error {
		if id != uuid.Nil {
			before, e := s.repo.Shift(ctx, id)
			if e != nil {
				return e
			}
			if e = rules.Scope(u, before.BuildingID); e != nil {
				return e
			}
			if before.Status != "PLANNED" {
				return rules.ErrConflict
			}
			in.UserID = before.UserID
		}
		target, e := s.repo.User(ctx, in.UserID)
		if e != nil {
			return e
		}
		if target.Role != "WORKER" || !target.Active || target.BuildingID == nil {
			return rules.ErrConflict
		}
		if e = rules.Scope(u, *target.BuildingID); e != nil {
			return e
		}
		return s.repo.SaveShift(ctx, id, in)
	})
}
func (s *Service) CancelShift(ctx context.Context, u model.StaffUser, id uuid.UUID) error {
	return s.catalog(ctx, u, func(ctx context.Context) error {
		target, e := s.repo.Shift(ctx, id)
		if e != nil {
			return e
		}
		if e = rules.Scope(u, target.BuildingID); e != nil {
			return e
		}
		if target.Status != "PLANNED" {
			return rules.ErrConflict
		}
		return s.repo.CancelShift(ctx, id)
	})
}
func (s *Service) Task(ctx context.Context, u model.StaffUser, id uuid.UUID) (model.AdminTask, error) {
	t, e := s.repo.Task(ctx, id)
	if e != nil {
		return t, e
	}
	return t, rules.Scope(u, t.BuildingID)
}
func (s *Service) History(ctx context.Context, u model.StaffUser, id uuid.UUID, f model.AdminFilter) (model.Page[model.AdminHistory], error) {
	if _, e := s.Task(ctx, u, id); e != nil {
		return model.Page[model.AdminHistory]{}, e
	}
	f, e := s.Filter(u, f)
	if e != nil {
		return model.Page[model.AdminHistory]{}, e
	}
	return s.repo.History(ctx, id, f)
}
func (s *Service) Candidates(ctx context.Context, u model.StaffUser, id uuid.UUID, f model.AdminFilter) (model.Page[model.AdminCandidate], error) {
	if _, e := s.Task(ctx, u, id); e != nil {
		return model.Page[model.AdminCandidate]{}, e
	}
	f, e := s.Filter(u, f)
	if e != nil {
		return model.Page[model.AdminCandidate]{}, e
	}
	return s.repo.Candidates(ctx, id, f, s.now())
}
func (s *Service) Act(ctx context.Context, u model.StaffUser, id uuid.UUID, in model.AdminTaskAction) (model.AdminTask, error) {
	if err := rules.Action(in); err != nil {
		return model.AdminTask{}, err
	}
	var result model.AdminTask
	err := s.tx.WithinTransaction(ctx, func(ctx context.Context) error {
		t, err := s.Task(ctx, u, id)
		if err != nil {
			return err
		}
		now := s.now().UTC().Truncate(time.Microsecond)
		version, err := s.repo.ChangeTask(ctx, u, t, in, now)
		if err != nil {
			return err
		}
		// Admin commands are published atomically with state and history.
		eventType := map[string]string{"ASSIGN": "task.assigned", "REASSIGN": "task.assigned", "REQUEUE": "task.requeued", "CANCEL": "task.cancelled", "SET_PRIORITY": "task.priority_changed"}[in.Action]
		metadata, err := s.repo.ActionEventData(ctx, id)
		if err != nil {
			return err
		}
		data := map[string]any{"building_id": metadata["building_id"]}
		switch in.Action {
		case "ASSIGN", "REASSIGN":
			for _, key := range []string{"assignment_id", "worker_id", "shift_id", "cycle", "mode", "respond_by", "previous_assignment_id"} {
				data[key] = metadata[key]
			}
		case "REQUEUE":
			for _, key := range []string{"assignment_id", "worker_id", "shift_id", "cycle"} {
				data[key] = metadata[key]
			}
			data["cause"] = "ADMIN_REQUEUE"
		case "CANCEL":
			data["previous_assignment_id"] = metadata["previous_assignment_id"]
		case "SET_PRIORITY":
			data["old_priority"] = metadata["old_priority"]
			data["new_priority"] = metadata["new_priority"]
		}
		if err := s.outbox.Save(ctx, "cleanops.tasks.v1", model.Event{SchemaVersion: 1, ID: uuid.New(), Type: eventType, EntityType: "task", EntityID: id, EntityVersion: version, OccurredAt: now, Data: data}); err != nil {
			return err
		}
		result, err = s.repo.Task(ctx, id)
		return err
	})
	return result, err
}

func (s *Service) Sign(ctx context.Context, u model.StaffUser, id uuid.UUID) (model.AdminLocation, error) {
	room, err := s.repo.Location(ctx, id)
	if err != nil {
		return room, err
	}
	return room, rules.Scope(u, room.Address.BuildingID)
}
