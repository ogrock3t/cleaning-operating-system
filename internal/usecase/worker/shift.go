package worker

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/ogrock3t/cleaning-operating-system/internal/domain/demo"
	"github.com/ogrock3t/cleaning-operating-system/internal/domain/task"
	"github.com/ogrock3t/cleaning-operating-system/internal/model"
)

func (s *Service) CurrentShift(ctx context.Context, user model.StaffUser) (model.WorkerShift, error) {
	now := s.now()
	building := *user.BuildingID
	shift, err := s.repo.CurrentShift(ctx, user.ID, building, now)
	if err != nil {
		return model.WorkerShift{}, err
	}
	demoCleaner := s.isDemoCleaner(user.ID, building)
	result := model.WorkerShift{
		BuildingID: building, Shift: shift, Available: shift != nil && shift.Available, ServerTime: now,
		CanStart: shift != nil && shift.Status == "PLANNED" && !now.Before(shift.StartsAt),
	}
	if demoCleaner {
		result.CanStart = shift == nil || shift.Status != "ACTIVE"
		result.DemoQueue, err = s.repo.DemoQueue(ctx, building, demo.RoomIDs())
	}
	return result, err
}

func (s *Service) ActOnShift(ctx context.Context, user model.StaffUser, id uuid.UUID, action string) (model.WorkerShift, error) {
	err := s.withinBuilding(ctx, *user.BuildingID, func(ctx context.Context) error {
		now := s.now()
		if err := s.expireShifts(ctx, *user.BuildingID, now); err != nil {
			return err
		}
		if action == "START" && id == uuid.Nil {
			if !s.isDemoCleaner(user.ID, *user.BuildingID) {
				return ErrShift
			}
			return s.startDemoShift(ctx, user, now)
		}
		shift, err := s.repo.Shift(ctx, id, user.ID, *user.BuildingID)
		if err != nil {
			return err
		}
		if shift == nil {
			return ErrNotFound
		}
		switch action {
		case "START":
			return s.startShift(ctx, *shift, now)
		case "END":
			if shift.Status == "ENDED" {
				return nil
			}
			if shift.Status != "ACTIVE" {
				return ErrShift
			}
			return s.endShift(ctx, *shift, now)
		default:
			return task.ErrTransition
		}
	})
	if err != nil {
		return model.WorkerShift{}, err
	}
	return s.CurrentShift(ctx, user)
}

func (s *Service) startShift(ctx context.Context, shift model.Shift, now time.Time) error {
	if shift.Status == "ACTIVE" {
		return nil
	}
	if shift.Status != "PLANNED" || now.Before(shift.StartsAt) || !now.Before(shift.EndsAt) {
		return ErrShift
	}
	if err := s.repo.StartShift(ctx, shift.ID, now); err != nil {
		return err
	}
	return s.notifyShiftStart(ctx, shift, now)
}

func (s *Service) startDemoShift(ctx context.Context, user model.StaffUser, now time.Time) error {
	shift, err := s.repo.CurrentShift(ctx, user.ID, *user.BuildingID, now)
	if err != nil {
		return err
	}
	endsAt := now.Add(8 * time.Hour)
	if shift != nil {
		if !now.Before(shift.StartsAt) {
			return s.startShift(ctx, *shift, now)
		}
		if shift.StartsAt.Before(endsAt) {
			endsAt = shift.StartsAt
		}
	}
	shift, err = s.repo.CreateDemoShift(ctx, user.ID, *user.BuildingID, now, endsAt)
	if err != nil {
		return err
	}
	return s.notifyShiftStart(ctx, *shift, now)
}

func (s *Service) notifyShiftStart(ctx context.Context, shift model.Shift, now time.Time) error {
	assignment, err := s.repo.CurrentAssignment(ctx, shift.UserID)
	if err != nil || assignment != nil {
		return err
	}
	return s.workerAvailable(ctx, shift, "SHIFT_STARTED", now)
}

func (s *Service) Availability(ctx context.Context, user model.StaffUser, id uuid.UUID, available bool) (model.WorkerShift, error) {
	err := s.withinBuilding(ctx, *user.BuildingID, func(ctx context.Context) error {
		now := s.now()
		shift, err := s.repo.Shift(ctx, id, user.ID, *user.BuildingID)
		if err != nil {
			return err
		}
		if shift == nil {
			return ErrNotFound
		}
		if shift.Status != "ACTIVE" || !now.Before(shift.EndsAt) {
			return ErrShift
		}
		if shift.Available == available {
			return nil
		}
		if err := s.repo.SetAvailable(ctx, id, available); err != nil {
			return err
		}
		if !available {
			return nil
		}
		assignment, err := s.repo.CurrentAssignment(ctx, user.ID)
		if err != nil || assignment != nil {
			return err
		}
		return s.workerAvailable(ctx, *shift, "AVAILABILITY_ENABLED", now)
	})
	if err != nil {
		return model.WorkerShift{}, err
	}
	return s.CurrentShift(ctx, user)
}

func (s *Service) expireShifts(ctx context.Context, buildingID uuid.UUID, now time.Time) error {
	shifts, err := s.repo.ExpiredShifts(ctx, buildingID, now)
	if err != nil {
		return err
	}
	for _, shift := range shifts {
		if err := s.endShift(ctx, shift, shift.EndsAt.UTC()); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) endShift(ctx context.Context, shift model.Shift, at time.Time) error {
	if err := s.repo.EndShift(ctx, shift.ID, at); err != nil {
		return err
	}
	assignment, err := s.repo.CurrentAssignment(ctx, shift.UserID)
	if err != nil || assignment == nil || assignment.ShiftID != shift.ID {
		return err
	}

	retryDemo := s.isDemoCleaner(shift.UserID, shift.BuildingID) && demo.IsRoom(assignment.Location.ID)
	if assignment.Status == "ASSIGNED" || retryDemo {
		return s.requeue(ctx, *assignment, shift.UserID, at, "SHIFT_ENDED", retryDemo)
	}
	data := assignmentData(*assignment, shift.UserID)

	version, err := s.repo.FlagShiftEnd(ctx, assignment.TaskID)
	if err != nil {
		return err
	}
	if err := s.repo.RecordTask(ctx, assignment.TaskID, assignment.ID, assignment.Status, assignment.Status, "ATTENTION_RAISED", version, nil, at); err != nil {
		return err
	}
	if err := s.repo.NotifyShiftEnd(ctx, *assignment, at); err != nil {
		return err
	}
	data["cause"] = "SHIFT_ENDED_WITH_TASK"
	return s.publish(ctx, taskTopic, "task", "task.needs_attention", assignment.TaskID, version, at, data)
}

func (s *Service) requeue(ctx context.Context, assignment model.Assignment, userID uuid.UUID, at time.Time, cause string, newCycle bool) error {
	if err := s.repo.CloseAssignment(ctx, assignment.ID, cause, at); err != nil {
		return err
	}
	cycle := assignment.Cycle
	var version int64
	var err error
	if newCycle {
		version, cycle, err = s.repo.RequeueDemoTask(ctx, assignment.TaskID)
	} else {
		version, err = s.repo.UpdateTask(ctx, assignment.TaskID, "CREATED", at)
	}
	if err != nil {
		return err
	}
	if err := s.repo.RecordTask(ctx, assignment.TaskID, assignment.ID, assignment.Status, "CREATED", "REQUEUED", version, nil, at); err != nil {
		return err
	}
	data := assignmentData(assignment, userID)
	data["cause"], data["cycle"] = cause, cycle
	return s.publish(ctx, taskTopic, "task", "task.requeued", assignment.TaskID, version, at, data)
}
