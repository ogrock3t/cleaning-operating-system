package worker

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/ogrock3t/cleaning-operating-system/internal/domain/building"
	"github.com/ogrock3t/cleaning-operating-system/internal/domain/demo"
	"github.com/ogrock3t/cleaning-operating-system/internal/domain/task"
	"github.com/ogrock3t/cleaning-operating-system/internal/model"
)

func (s *Service) DispatchEvent(ctx context.Context, eventID, buildingID uuid.UUID) error {
	return s.withinBuilding(ctx, buildingID, func(ctx context.Context) error {
		first, err := s.repo.MarkProcessed(ctx, DispatchConsumer, eventID)
		if err != nil || !first {
			return err
		}
		return s.dispatch(ctx, buildingID)
	})
}

func (s *Service) Sweep(ctx context.Context) error {
	return s.sweepBuildings(ctx, s.dispatch)
}

func (s *Service) Maintain(ctx context.Context) error {
	return s.sweepBuildings(ctx, s.maintainBuilding)
}

func (s *Service) sweepBuildings(ctx context.Context, run func(context.Context, uuid.UUID) error) error {
	buildings, err := s.repo.PendingBuildings(ctx, s.now())
	if err != nil {
		return err
	}
	var failures []error
	for _, buildingID := range buildings {
		err := s.withinBuilding(ctx, buildingID, func(ctx context.Context) error {
			return run(ctx, buildingID)
		})
		if err != nil {
			failures = append(failures, fmt.Errorf("process building %s: %w", buildingID, err))
		}
	}
	return errors.Join(failures...)
}

func (s *Service) maintainBuilding(ctx context.Context, buildingID uuid.UUID) error {
	now := s.now()
	if err := s.expireShifts(ctx, buildingID, now); err != nil {
		return err
	}
	offers, err := s.repo.ExpiredOffers(ctx, buildingID, now)
	if err != nil {
		return err
	}
	for _, offer := range offers {
		if _, err := s.requeue(ctx, offer, offer.RespondBy, "TIMEOUT", nil, nil, false); err != nil {
			return err
		}
	}
	return s.markOverdue(ctx, buildingID, now)
}

func (s *Service) dispatch(ctx context.Context, buildingID uuid.UUID) error {
	if err := s.maintainBuilding(ctx, buildingID); err != nil {
		return err
	}

	hours, err := s.buildings.GetBuildingHours(ctx, buildingID)
	if err != nil {
		return err
	}
	schedule, err := building.NewSchedule(hours.TimeZone, hours.Hours)
	if err != nil {
		return err
	}
	if !schedule.IsOpenAt(s.now()) {
		return nil
	}

	var practiceRooms []uuid.UUID
	if s.demoEnabled && buildingID == demo.BuildingID() {
		practiceRooms = demo.RoomIDs()
	}
	queue, err := s.repo.Queue(ctx, buildingID, practiceRooms)
	if err != nil {
		return err
	}
	for _, pending := range queue {
		at := s.now()
		if !schedule.IsOpenAt(at) {
			return nil
		}
		if err := s.dispatchTask(ctx, buildingID, pending, at); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) dispatchTask(ctx context.Context, buildingID uuid.UUID, pending model.QueuedTask, at time.Time) error {
	shift, err := s.repo.Candidate(ctx, buildingID, pending.ID, pending.Cycle, at)
	if err != nil {
		return err
	}
	if shift == nil {
		if !pending.HasFailedOffer {
			return nil
		}
		if pending.RetryFrom == nil {
			return s.markExhausted(ctx, buildingID, pending, at)
		}
		if at.Before(*pending.RetryFrom) {
			return nil
		}
		// With no untried worker free, this selects a worker excluded from the old cycle.
		pending.Cycle++
		shift, err = s.repo.Candidate(ctx, buildingID, pending.ID, pending.Cycle, at)
		if err != nil || shift == nil {
			return err
		}
	}

	deadline := at.Add(task.ResponseSeconds * time.Second)
	id, err := s.repo.Offer(ctx, pending, *shift, at, deadline)
	if err != nil {
		return err
	}
	version, err := s.repo.AssignTask(ctx, pending.ID, pending.Cycle)
	if err != nil {
		return err
	}
	if err := s.repo.RecordTask(ctx, model.TaskChange{
		TaskID: pending.ID, AssignmentID: &id, From: "CREATED", To: "ASSIGNED", Kind: "ASSIGNED", Version: version, At: at,
	}); err != nil {
		return err
	}
	return s.publish(ctx, taskTopic, "task", "task.assigned", pending.ID, version, at, map[string]any{
		"building_id": buildingID, "assignment_id": id, "worker_id": shift.UserID, "shift_id": shift.ID,
		"previous_assignment_id": pending.PriorAssignmentID, "cycle": pending.Cycle, "mode": "AUTO", "respond_by": deadline,
	})
}

func (s *Service) markExhausted(ctx context.Context, buildingID uuid.UUID, pending model.QueuedTask, at time.Time) error {
	retryFrom := at.Add(task.RetrySeconds * time.Second)
	version, err := s.repo.FlagExhaustion(ctx, pending.ID, retryFrom)
	if err != nil {
		return err
	}
	if err := s.repo.RecordTask(ctx, model.TaskChange{
		TaskID: pending.ID, From: "CREATED", To: "CREATED", Kind: "ATTENTION_RAISED", Version: version, At: at,
	}); err != nil {
		return err
	}
	const cause = "CANDIDATES_EXHAUSTED"
	if err := s.repo.NotifyAdmins(ctx, pending.ID, nil, cause, fmt.Sprintf("%s:%d", pending.ID, pending.Cycle), at); err != nil {
		return err
	}
	return s.publish(ctx, taskTopic, "task", "task.needs_attention", pending.ID, version, at, map[string]any{
		"building_id": buildingID, "cause": cause, "cycle": pending.Cycle, "retry_from": retryFrom,
	})
}

func (s *Service) markOverdue(ctx context.Context, buildingID uuid.UUID, now time.Time) error {
	items, err := s.repo.FlagOverdue(ctx, buildingID, now)
	if err != nil {
		return err
	}
	for _, item := range items {
		if err := s.repo.RecordTask(ctx, model.TaskChange{
			TaskID: item.ID, From: item.Status, To: item.Status, Kind: "OVERDUE", Version: item.Version, At: now,
		}); err != nil {
			return err
		}
		if err := s.repo.NotifyAdmins(ctx, item.ID, nil, "TASK_OVERDUE", item.ID.String(), now); err != nil {
			return err
		}
		if err := s.publish(ctx, taskTopic, "task", "task.overdue", item.ID, item.Version, now, map[string]any{
			"building_id": buildingID, "reaction_deadline": item.Deadline,
		}); err != nil {
			return err
		}
	}
	return nil
}
