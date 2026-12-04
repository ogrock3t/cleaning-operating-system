package task

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/ogrock3t/cleaning-operating-system/internal/domain/report"
	"github.com/ogrock3t/cleaning-operating-system/internal/model"
	"github.com/ogrock3t/cleaning-operating-system/internal/repository/sqlc"
)

func (r *Repository) FindActiveForUpdate(ctx context.Context, locationID uuid.UUID, problem report.ProblemType) (model.TaskRef, bool, error) {
	row, err := sqlc.New(r.tx.Executor(ctx)).LockActiveTaskByLocationAndType(ctx, sqlc.LockActiveTaskByLocationAndTypeParams{
		LocationID:  pgtype.UUID{Bytes: locationID, Valid: true},
		ProblemType: string(problem),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return model.TaskRef{}, false, nil
	}
	if err != nil {
		return model.TaskRef{}, false, fmt.Errorf("find active task: %w", err)
	}
	return model.TaskRef{ID: uuid.UUID(row.ID.Bytes), Status: row.Status, Version: row.Version}, true, nil
}
