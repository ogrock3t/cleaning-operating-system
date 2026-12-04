package domainerror

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/go-chi/chi/v5/middleware"

	"github.com/ogrock3t/cleaning-operating-system/internal/domain/location"
	"github.com/ogrock3t/cleaning-operating-system/internal/domain/report"
	"github.com/ogrock3t/cleaning-operating-system/internal/generated"
)

type Problem struct {
	Status  int
	Code    generated.ProblemCode
	Message string
}

func From(err error) Problem {
	switch {
	case errors.Is(err, location.ErrQRNotFound):
		return Problem{http.StatusNotFound, "QR_NOT_FOUND", "QR-код недействителен. Отсканируйте действующий код в помещении."}
	case errors.Is(err, report.ErrProblemType):
		return Problem{http.StatusBadRequest, "INVALID_REQUEST", "Выберите тип проблемы из списка."}
	case errors.Is(err, report.ErrComment):
		return Problem{http.StatusBadRequest, "INVALID_REQUEST", fmt.Sprintf("Проверьте комментарий. Максимальная длина — %d символов.", report.MaxCommentLength)}
	case errors.Is(err, report.ErrIdempotencyConflict):
		return Problem{http.StatusConflict, "IDEMPOTENCY_CONFLICT", "Эта отправка уже была использована. Откройте форму заново для новой заявки."}
	case errors.Is(err, context.DeadlineExceeded):
		return Problem{http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE", "Сервис пока занят. Попробуйте отправить заявку ещё раз."}
	default:
		return Problem{http.StatusInternalServerError, "INTERNAL_ERROR", "Не удалось сохранить заявку. Попробуйте ещё раз."}
	}
}

func Write(w http.ResponseWriter, r *http.Request, problem Problem) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(problem.Status)
	_ = json.NewEncoder(w).Encode(generated.Problem{
		Code: problem.Code, Message: problem.Message, RequestId: middleware.GetReqID(r.Context()),
	})
}
