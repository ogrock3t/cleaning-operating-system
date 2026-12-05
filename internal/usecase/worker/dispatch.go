package worker

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/ogrock3t/cleaning-operating-system/internal/domain/building"
	"github.com/ogrock3t/cleaning-operating-system/internal/domain/demo"
	"github.com/ogrock3t/cleaning-operating-system/internal/domain/task"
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
	buildings, err := s.repo.ActiveBuildings(ctx)
	if err != nil {
		return err
	}
	for _, buildingID := range buildings {
		err := s.withinBuilding(ctx, buildingID, func(ctx context.Context) error {
			if err := s.expireShifts(ctx, buildingID, s.now()); err != nil {
				return err
			}
			return s.dispatch(ctx, buildingID)
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) dispatch(ctx context.Context, buildingID uuid.UUID) error {
	var practiceRooms []uuid.UUID
	if s.demoEnabled && buildingID == demo.BuildingID() {
		practiceRooms = demo.RoomIDs()
		if err := s.expireDemoOffers(ctx, s.now()); err != nil {
			return err
		}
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
	queue, err := s.repo.Queue(ctx, buildingID, s.now(), practiceRooms)
	if err != nil {
		return err
	}
	for _, pending := range queue {
		at := s.now()
		if !schedule.IsOpenAt(at) {
			return nil
		}
		shift, err := s.repo.Candidate(ctx, buildingID, pending.ID, pending.Cycle, at)
		if err != nil {
			return err
		}
		if shift == nil {
			continue
		}
		deadline := at.Add(task.ResponseSeconds * time.Second)
		assignmentID, err := s.repo.Offer(ctx, pending, *shift, at, deadline)
		if err != nil {
			return err
		}
		version, err := s.repo.UpdateTask(ctx, pending.ID, "ASSIGNED", at)
		if err != nil {
			return err
		}
		if err := s.repo.RecordTask(ctx, pending.ID, assignmentID, "CREATED", "ASSIGNED", "ASSIGNED", version, nil, at); err != nil {
			return err
		}
		if err := s.publish(ctx, taskTopic, "task", "task.assigned", pending.ID, version, at, map[string]any{
			"building_id": buildingID, "assignment_id": assignmentID, "worker_id": shift.UserID,
			"shift_id": shift.ID, "previous_assignment_id": nil, "cycle": pending.Cycle, "mode": "AUTO", "respond_by": deadline,
		}); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) expireDemoOffers(ctx context.Context, now time.Time) error {
	offers, err := s.repo.ExpiredDemoOffers(ctx, demo.CleanerID(), demo.RoomIDs(), now)
	if err != nil {
		return err
	}
	for _, offer := range offers {
		if err := s.requeue(ctx, offer, demo.CleanerID(), now, "TIMEOUT", true); err != nil {
			return err
		}
	}
	return nil
}
