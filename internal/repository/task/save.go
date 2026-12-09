package task

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/ogrock3t/cleaning-operating-system/internal/model"
	"github.com/ogrock3t/cleaning-operating-system/internal/repository/sqlc"
)

func (r *Repository) Create(ctx context.Context, task model.NewTask) (model.TaskRef, error) {
	row, err := sqlc.New(r.tx.Executor(ctx)).CreateTaskFromReport(ctx, sqlc.CreateTaskFromReportParams{
		LocationID:  pgtype.UUID{Bytes: task.Location.ID, Valid: true},
		BuildingID:  pgtype.UUID{Bytes: task.Location.BuildingID, Valid: true},
		ProblemType: string(task.Problem), Priority: task.Priority, ReactionMinutes: int32(task.ReactionMinutes),
		ReactionDeadline: pgtype.Timestamptz{Time: task.ReactionDeadline, Valid: true},
		CreatedAt:        pgtype.Timestamptz{Time: task.CreatedAt, Valid: true},
	})
	if err != nil {
		return model.TaskRef{}, fmt.Errorf("create task from report: %w", err)
	}
	return model.TaskRef{ID: uuid.UUID(row.ID.Bytes), Status: row.Status, Version: row.Version}, nil
}

func (r *Repository) RecordReport(ctx context.Context, task model.TaskRef, reportID uuid.UUID, at time.Time, created bool) error {
	kind := "REPORT_ADDED"
	if created {
		kind = "CREATED"
	}
	if err := sqlc.New(r.tx.Executor(ctx)).RecordPublicReport(ctx, sqlc.RecordPublicReportParams{
		TaskID: pgtype.UUID{Bytes: task.ID, Valid: true},
		Kind:   kind, OccurredAt: pgtype.Timestamptz{Time: at, Valid: true}, TaskVersion: task.Version,
		OldStatus: pgtype.Text{String: task.Status, Valid: !created}, NewStatus: task.Status,
		ReportID: pgtype.UUID{Bytes: reportID, Valid: true},
	}); err != nil {
		return fmt.Errorf("record report in task history: %w", err)
	}
	return nil
}

// A new problem can raise urgency without invalidating the worker's current assignment.
func (r *Repository) ApplyReportPolicy(ctx context.Context, id uuid.UUID, policy model.NewTask) error {
	_, err := r.tx.Executor(ctx).Exec(ctx, `
		UPDATE tasks SET
			priority=CASE WHEN array_position(ARRAY['CRITICAL','HIGH','MEDIUM','STANDARD'], $2::text)
				< array_position(ARRAY['CRITICAL','HIGH','MEDIUM','STANDARD'], priority) THEN $2 ELSE priority END,
			reaction_minutes=least(reaction_minutes,$3),
			overdue_at=CASE WHEN overdue_at IS NOT NULL THEN least(reaction_deadline,$4) ELSE NULL END,
			reaction_deadline=least(reaction_deadline,$4)
		WHERE id=$1`, id, policy.Priority, policy.ReactionMinutes, policy.ReactionDeadline)
	return err
}
