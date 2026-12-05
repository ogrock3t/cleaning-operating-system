package worker

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/ogrock3t/cleaning-operating-system/internal/domain/task"
	"github.com/ogrock3t/cleaning-operating-system/internal/model"
)

func (s *Service) CurrentAssignment(ctx context.Context, userID uuid.UUID) (*model.Assignment, time.Time, error) {
	assignment, err := s.repo.CurrentAssignment(ctx, userID)
	return assignment, s.now(), err
}

func (s *Service) ActOnAssignment(ctx context.Context, user model.StaffUser, id uuid.UUID, action string) (model.AssignmentResult, error) {
	transition, err := task.WorkerAction(action)
	if err != nil {
		return model.AssignmentResult{}, err
	}
	var result model.AssignmentResult
	err = s.withinBuilding(ctx, *user.BuildingID, func(ctx context.Context) error {
		a, err := s.repo.LockAssignment(ctx, id, user.ID, *user.BuildingID)
		if err != nil {
			return err
		}
		if a == nil {
			return ErrNotFound
		}
		if a.ClosedAt != nil {
			return ErrStale
		}
		if a.Status != transition.From {
			return task.ErrTransition
		}
		now := s.now()
		shift, err := s.repo.Shift(ctx, a.ShiftID, user.ID, *user.BuildingID)
		if err != nil {
			return err
		}
		if shift == nil || shift.Status != "ACTIVE" || !now.Before(shift.EndsAt) {
			return ErrShift
		}

		if action == "ACCEPT" {
			if !now.Before(a.RespondBy) {
				return ErrExpired
			}
			if err := s.repo.AcceptAssignment(ctx, id, now); err != nil {
				return err
			}
		}
		if action == "COMPLETE" {
			if err := s.repo.CloseAssignment(ctx, id, "COMPLETED", now); err != nil {
				return err
			}
		}
		version, err := s.repo.UpdateTask(ctx, a.TaskID, transition.To, now)
		if err != nil {
			return err
		}
		if err := s.repo.RecordTask(ctx, a.TaskID, id, a.Status, transition.To, transition.Kind, version, &user.ID, now); err != nil {
			return err
		}

		data := assignmentData(*a, user.ID)
		if action == "START" {
			first := now
			if a.FirstStartedAt != nil {
				first = a.FirstStartedAt.UTC()
			}
			data["first_started_at"] = first
		}
		if err := s.publish(ctx, taskTopic, "task", transition.Event, a.TaskID, version, now, data); err != nil {
			return err
		}
		if action == "COMPLETE" && shift.Available {
			if err := s.workerAvailable(ctx, *shift, "ASSIGNMENT_RELEASED", now); err != nil {
				return err
			}
		}
		result = model.AssignmentResult{ID: id, Status: transition.To, Version: version}
		return nil
	})
	if err != nil {
		return model.AssignmentResult{}, err
	}
	return result, nil
}

func assignmentData(assignment model.Assignment, workerID uuid.UUID) map[string]any {
	return map[string]any{
		"building_id": assignment.Location.BuildingID, "assignment_id": assignment.ID,
		"worker_id": workerID, "shift_id": assignment.ShiftID,
	}
}
