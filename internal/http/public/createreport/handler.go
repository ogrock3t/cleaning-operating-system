package createreport

import (
	"context"
	"encoding/json"
	"log/slog"
	"mime"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/google/uuid"

	"github.com/ogrock3t/cleaning-operating-system/internal/generated"
	"github.com/ogrock3t/cleaning-operating-system/internal/http/domainerror"
)

type Handler struct {
	usecase CreateReport
	logger  *slog.Logger
}

func New(usecase CreateReport, logger *slog.Logger) *Handler {
	return &Handler{usecase: usecase, logger: logger}
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	contentType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || contentType != "application/json" {
		domainerror.Write(w, r, domainerror.Problem{
			Status: http.StatusUnsupportedMediaType, Code: "UNSUPPORTED_MEDIA_TYPE",
			Message: "Отправьте данные в формате JSON.",
		})
		return
	}

	keys := r.Header.Values("Idempotency-Key")
	if len(keys) != 1 || len(keys[0]) != 36 {
		writeInvalidKey(w, r)
		return
	}
	key, err := uuid.Parse(keys[0])
	if err != nil {
		writeInvalidKey(w, r)
		return
	}

	body, err := decodeInput(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	if err != nil {
		domainerror.Write(w, r, domainerror.Problem{
			Status: http.StatusBadRequest, Code: "INVALID_REQUEST", Message: "Проверьте поля заявки и попробуйте ещё раз.",
		})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	result, err := h.usecase.Execute(ctx, chi.URLParam(r, "token"), key, body.problem, body.comment)
	if err != nil {
		problem := domainerror.From(err)
		if problem.Status >= http.StatusInternalServerError {
			h.logger.ErrorContext(r.Context(), "register report failed", "request_id", middleware.GetReqID(r.Context()))
		}
		domainerror.Write(w, r, problem)
		return
	}

	status := http.StatusCreated
	if result.Replayed {
		status = http.StatusOK
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(generated.ReportReceipt{
		ReportId: result.Receipt.ID, CreatedAt: result.Receipt.CreatedAt,
	})
}

func writeInvalidKey(w http.ResponseWriter, r *http.Request) {
	domainerror.Write(w, r, domainerror.Problem{
		Status: http.StatusBadRequest, Code: "INVALID_REQUEST", Message: "Требуется ключ отправки в формате UUID.",
	})
}
