package bootstrap

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/ogrock3t/cleaning-operating-system/internal/domain/demo"
	reportcreate "github.com/ogrock3t/cleaning-operating-system/internal/usecase/report/create"
)

type DemoSlots interface {
	DemoTaskSlot(context.Context, demo.Room) (string, uuid.UUID, error)
}

type DemoReports interface {
	Execute(context.Context, string, uuid.UUID, *string, string) (reportcreate.Output, error)
}

func RefillDemoTasks(ctx context.Context, slots DemoSlots, reports DemoReports) error {
	for _, room := range demo.Rooms() {
		// The preceding task ID identifies the next report for this slot, even across instances.
		token, key, err := slots.DemoTaskSlot(ctx, room)
		if err != nil {
			return fmt.Errorf("load demo task slot %s: %w", room.Name, err)
		}
		if token == "" {
			continue
		}
		if _, err := reports.Execute(ctx, token, key, &room.Problem, room.Comment); err != nil {
			return fmt.Errorf("refill demo task slot %s: %w", room.Name, err)
		}
	}
	return nil
}
