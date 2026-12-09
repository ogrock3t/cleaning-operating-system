package report

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/ogrock3t/cleaning-operating-system/internal/infra/postgres/transaction"
	"github.com/ogrock3t/cleaning-operating-system/internal/model"
	"github.com/ogrock3t/cleaning-operating-system/internal/repository/sqlc"
)

type Repository struct {
	tx *transaction.Manager
}

func New(tx *transaction.Manager) *Repository {
	return &Repository{tx: tx}
}

func (r *Repository) FindByKey(ctx context.Context, codeID, key uuid.UUID) (model.StoredReport, bool, error) {
	row, err := sqlc.New(r.tx.Executor(ctx)).FindReportByKey(ctx, sqlc.FindReportByKeyParams{
		QrCodeID: pgtype.UUID{Bytes: codeID, Valid: true}, IdempotencyKey: pgtype.UUID{Bytes: key, Valid: true},
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return model.StoredReport{}, false, nil
	}
	if err != nil {
		return model.StoredReport{}, false, fmt.Errorf("look up report receipt: %w", err)
	}
	return model.StoredReport{
		Receipt:     model.ReportReceipt{ID: uuid.UUID(row.ID.Bytes), CreatedAt: row.CreatedAt.Time.UTC()},
		Fingerprint: [32]byte(row.RequestFingerprint),
	}, true, nil
}

func (r *Repository) Save(ctx context.Context, report model.NewReport) (model.ReportReceipt, error) {
	row, err := sqlc.New(r.tx.Executor(ctx)).CreatePublicReport(ctx, sqlc.CreatePublicReportParams{
		TaskID:             pgtype.UUID{Bytes: report.TaskID, Valid: true},
		LocationID:         pgtype.UUID{Bytes: report.Location.ID, Valid: true},
		QrCodeID:           pgtype.UUID{Bytes: report.Location.QRCodeID, Valid: true},
		ProblemType:        string(report.Input.Problem),
		Comment:            pgtype.Text{String: report.Input.Comment, Valid: report.Input.Comment != ""},
		IdempotencyKey:     pgtype.UUID{Bytes: report.Idempotency, Valid: true},
		RequestFingerprint: report.Fingerprint[:],
		CreatedAt:          pgtype.Timestamptz{Time: report.CreatedAt, Valid: true},
	})
	if err != nil {
		return model.ReportReceipt{}, fmt.Errorf("save report: %w", err)
	}
	return model.ReportReceipt{ID: uuid.UUID(row.ID.Bytes), CreatedAt: row.CreatedAt.Time.UTC()}, nil
}
