package worker

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/ogrock3t/cleaning-operating-system/internal/domain/task"
	"github.com/ogrock3t/cleaning-operating-system/internal/model"
)

func (s *Service) AvailableTasks(ctx context.Context, user model.StaffUser) ([]model.AvailableTask, error) {
	if user.BuildingID == nil {
		return nil, nil
	}
	return s.repo.AvailableTasksForWorker(ctx, user.ID, *user.BuildingID)
}

func (s *Service) ClaimTask(ctx context.Context, user model.StaffUser, taskID uuid.UUID) (model.AssignmentResult, error) {
	if user.BuildingID == nil {
		return model.AssignmentResult{}, ErrNotFound
	}
	buildingID := *user.BuildingID

	var result model.AssignmentResult
	err := s.withinBuilding(ctx, buildingID, func(ctx context.Context) error {
		now := s.now()

		// Проверяем, что у сотрудника нет текущего назначения
		current, err := s.repo.CurrentAssignment(ctx, user.ID)
		if err != nil {
			return err
		}
		if current != nil {
			return task.ErrTransition
		}

		// Проверяем, что сотрудник на смене и доступен
		shift, err := s.repo.CurrentShift(ctx, user.ID, buildingID, now)
		if err != nil {
			return err
		}
		if shift == nil || shift.Status != "ACTIVE" || !shift.Available {
			return ErrShift
		}

		// Блокируем задачу
		pending, err := s.repo.LockTaskForClaim(ctx, taskID, buildingID)
		if err != nil {
			return err
		}
		if pending == nil {
			return ErrNotFound
		}

		// Создаём назначение вручную
		deadline := now.Add(task.ResponseSeconds * time.Second)
		assignmentID, err := s.repo.Offer(ctx, *pending, *shift, now, deadline)
		if err != nil {
			return err
		}

		// Переводим задачу в ASSIGNED
		version, err := s.repo.AssignTask(ctx, pending.ID, pending.Cycle)
		if err != nil {
			return err
		}

		// Сразу принимаем задачу (переводим в ACCEPTED)
		if err := s.repo.AcceptAssignment(ctx, assignmentID, now); err != nil {
			return err
		}

		version, err = s.repo.UpdateTask(ctx, pending.ID, "ACCEPTED", now)
		if err != nil {
			return err
		}

		if err := s.repo.RecordTask(ctx, model.TaskChange{
			TaskID: pending.ID, AssignmentID: &assignmentID, From: "CREATED", To: "ACCEPTED",
			Kind: "ACCEPTED", Version: version, At: now,
		}); err != nil {
			return err
		}

		if err := s.publish(ctx, taskTopic, "task", "task.accepted", pending.ID, version, now, map[string]any{
			"building_id": buildingID, "assignment_id": assignmentID, "worker_id": user.ID, "shift_id": shift.ID,
			"previous_assignment_id": pending.PriorAssignmentID, "cycle": pending.Cycle, "mode": "MANUAL",
		}); err != nil {
			return err
		}

		result = model.AssignmentResult{
			ID:      assignmentID,
			Status:  "ACCEPTED",
			Version: version,
		}
		return nil
	})

	return result, err
}
