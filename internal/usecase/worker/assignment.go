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

func (s *Service) ActOnAssignment(ctx context.Context, user model.StaffUser, id uuid.UUID, action string, reason *string) (model.AssignmentResult, error) {
	transition, err := task.WorkerAction(action)
	if err != nil {
		return model.AssignmentResult{}, err
	}
	reason, err = task.WorkerReason(action, reason)
	if err != nil {
		return model.AssignmentResult{}, err
	}
	result := model.AssignmentResult{ID: id}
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
		if !transition.Allows(a.Status) {
			return task.ErrTransition
		}
		now := s.now()
		shift, err := s.repo.Shift(ctx, a.ShiftID, user.ID, *user.BuildingID)
		if err != nil {
			return err
		}
		finishing := action == "COMPLETE" || action == "DECLINE"
		if shift == nil || (!finishing && (shift.Status != "ACTIVE" || !now.Before(shift.EndsAt))) {
			return ErrShift
		}
		if a.Status == "ASSIGNED" && !now.Before(a.RespondBy) {
			return ErrExpired
		}

		result.Status = transition.To
		switch action {
		case "DECLINE":
			result.Version, err = s.requeue(ctx, *a, now, "DECLINED", &user.ID, reason, false)
		case "REPORT_ISSUE":
			result.Status = a.Status
			result.Version, err = s.raiseAssignmentAttention(ctx, *a, "WORKER_ISSUE", &user.ID, reason, now)
		default:
			result.Version, err = s.advanceAssignment(ctx, *a, *shift, action, transition, now)
		}
		return err
	})
	if err != nil {
		return model.AssignmentResult{}, err
	}
	return result, nil
}

func (s *Service) advanceAssignment(ctx context.Context, a model.Assignment, shift model.Shift, action string, transition task.WorkerTransition, now time.Time) (int64, error) {
	switch action {
	case "ACCEPT":
		if err := s.repo.AcceptAssignment(ctx, a.ID, now); err != nil {
			return 0, err
		}
	case "COMPLETE":
		if err := s.repo.CloseAssignment(ctx, a.ID, "COMPLETED", now); err != nil {
			return 0, err
		}
	}
	version, err := s.repo.UpdateTask(ctx, a.TaskID, transition.To, now)
	if err != nil {
		return 0, err
	}
	if err := s.repo.RecordTask(ctx, model.TaskChange{
		TaskID: a.TaskID, AssignmentID: &a.ID, From: a.Status, To: transition.To,
		Kind: transition.Kind, Version: version, Actor: &a.WorkerID, At: now,
	}); err != nil {
		return 0, err
	}
	data := assignmentData(a)
	if action == "START" {
		first := now
		if a.FirstStartedAt != nil {
			first = a.FirstStartedAt.UTC()
		}
		data["first_started_at"] = first
	}
	if err := s.publish(ctx, taskTopic, "task", transition.Event, a.TaskID, version, now, data); err != nil {
		return 0, err
	}
	if action == "COMPLETE" && shift.Status == "ACTIVE" && shift.Available && now.Before(shift.EndsAt) {
		if err := s.workerAvailable(ctx, shift, "ASSIGNMENT_RELEASED", now); err != nil {
			return 0, err
		}
	}
	return version, nil
}

func (s *Service) raiseAssignmentAttention(ctx context.Context, a model.Assignment, cause string, actor *uuid.UUID, reason *string, at time.Time) (int64, error) {
	version, err := s.repo.FlagAssignmentAttention(ctx, a.TaskID, cause)
	if err != nil {
		return 0, err
	}
	if err := s.repo.RecordTask(ctx, model.TaskChange{
		TaskID: a.TaskID, AssignmentID: &a.ID, From: a.Status, To: a.Status,
		Kind: "ATTENTION_RAISED", Version: version, Actor: actor, Reason: reason, At: at,
	}); err != nil {
		return 0, err
	}
	if err := s.repo.NotifyAdmins(ctx, a.TaskID, &a.ID, cause, a.ID.String(), at); err != nil {
		return 0, err
	}
	data := assignmentData(a)
	data["cause"] = cause
	return version, s.publish(ctx, taskTopic, "task", "task.needs_attention", a.TaskID, version, at, data)
}

func assignmentData(assignment model.Assignment) map[string]any {
	return map[string]any{
		"building_id": assignment.Location.BuildingID, "assignment_id": assignment.ID,
		"worker_id": assignment.WorkerID, "shift_id": assignment.ShiftID,
	}
}
