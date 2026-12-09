package create

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/ogrock3t/cleaning-operating-system/internal/domain/building"
	"github.com/ogrock3t/cleaning-operating-system/internal/domain/location"
	"github.com/ogrock3t/cleaning-operating-system/internal/domain/report"
	"github.com/ogrock3t/cleaning-operating-system/internal/domain/task"
	"github.com/ogrock3t/cleaning-operating-system/internal/model"
)

type Usecase struct {
	locations Locations
	reports   Reports
	tasks     Tasks
	outbox    Outbox
	tx        Transactions
	now       func() time.Time
}

type Output struct {
	Receipt  model.ReportReceipt
	Replayed bool
}

func New(locations Locations, reports Reports, tasks Tasks, outbox Outbox, tx Transactions, now func() time.Time) *Usecase {
	return &Usecase{locations: locations, reports: reports, tasks: tasks, outbox: outbox, tx: tx, now: now}
}

func (u *Usecase) Execute(ctx context.Context, token string, key uuid.UUID, problem *string, comment string) (Output, error) {
	if !location.ValidQR(token) {
		return Output{}, location.ErrQRNotFound
	}
	input, err := report.Normalize(problem, comment)
	if err != nil {
		return Output{}, err
	}

	var result Output
	err = u.tx.WithinTransaction(ctx, func(ctx context.Context) error {
		// One current QR per room serializes registration and QR replacement for that room.
		room, err := u.locations.LockCurrentQR(ctx, token)
		if err != nil {
			return err
		}
		fingerprint := input.Fingerprint()
		stored, found, err := u.reports.FindByKey(ctx, room.QRCodeID, key)
		if err != nil {
			return err
		}
		if found {
			if stored.Fingerprint != fingerprint {
				return report.ErrIdempotencyConflict
			}
			result = Output{Receipt: stored.Receipt, Replayed: true}
			return nil
		}
		if err := input.ValidateNew(); err != nil {
			return err
		}

		at := u.now().UTC().Truncate(time.Microsecond)
		target, active, err := u.tasks.FindActiveForUpdate(ctx, room.ID)
		if err != nil {
			return err
		}
		newTask, err := u.newTask(ctx, room, input.Problem, at)
		if err != nil {
			return err
		}
		if !active {
			target, err = u.tasks.Create(ctx, newTask)
			if err != nil {
				return err
			}
		}

		if active {
			if err := u.tasks.ApplyReportPolicy(ctx, target.ID, newTask); err != nil {
				return err
			}
		}

		receipt, err := u.reports.Save(ctx, model.NewReport{
			Location: room, TaskID: target.ID, Idempotency: key, Input: input,
			Fingerprint: fingerprint, CreatedAt: at,
		})
		if err != nil {
			return err
		}
		if err := u.tasks.RecordReport(ctx, target, receipt.ID, receipt.CreatedAt, !active); err != nil {
			return err
		}
		if !active {
			if err := u.saveCreatedEvent(ctx, target, newTask); err != nil {
				return err
			}
		}
		result.Receipt = receipt
		return nil
	})
	if err != nil {
		return Output{}, err
	}
	return result, nil
}

func (u *Usecase) newTask(ctx context.Context, room model.QRLocation, problem report.ProblemType, at time.Time) (model.NewTask, error) {
	hours, err := u.locations.GetBuildingHours(ctx, room.BuildingID)
	if err != nil {
		return model.NewTask{}, err
	}
	schedule, err := building.NewSchedule(hours.TimeZone, hours.Hours)
	if err != nil {
		return model.NewTask{}, err
	}
	priority, minutes := task.InitialPolicy(problem)
	return model.NewTask{
		Location: room, Problem: problem, Priority: priority, ReactionMinutes: minutes,
		ReactionDeadline: schedule.Deadline(at, minutes), CreatedAt: at,
	}, nil
}

func (u *Usecase) saveCreatedEvent(ctx context.Context, target model.TaskRef, newTask model.NewTask) error {
	eventID, err := uuid.NewRandom()
	if err != nil {
		return fmt.Errorf("create event ID: %w", err)
	}
	return u.outbox.Save(ctx, "cleanops.tasks.v1", model.Event{
		SchemaVersion: 1, ID: eventID, Type: "task.created", EntityType: "task",
		EntityID: target.ID, EntityVersion: target.Version, OccurredAt: newTask.CreatedAt,
		Data: model.TaskCreatedData{
			BuildingID: newTask.Location.BuildingID, LocationID: newTask.Location.ID,
			Problem: newTask.Problem, Priority: newTask.Priority, ReactionDeadline: newTask.ReactionDeadline,
		},
	})
}
