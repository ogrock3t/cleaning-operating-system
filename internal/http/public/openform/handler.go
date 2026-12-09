package openform

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/google/uuid"

	"github.com/ogrock3t/cleaning-operating-system/internal/domain/location"
	"github.com/ogrock3t/cleaning-operating-system/internal/http/web"
)

type Handler struct {
	usecase OpenQR
	logger  *slog.Logger
}

func New(usecase OpenQR, logger *slog.Logger) *Handler {
	return &Handler{usecase: usecase, logger: logger}
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	token := chi.URLParam(r, "token")
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	form, err := h.usecase.Execute(ctx, token)
	switch {
	case errors.Is(err, location.ErrQRNotFound):
		h.render(w, r, http.StatusNotFound, page{
			Title: "QR-код недействителен", Message: "Отсканируйте действующий код на табличке в помещении.",
		})
	case err != nil:
		h.unavailable(w, r)
	default:
		key, keyErr := uuid.NewRandom()
		if keyErr != nil {
			h.unavailable(w, r)
			return
		}
		h.render(w, r, http.StatusOK, formPage(form, token, key.String()))
	}
}

func (h *Handler) unavailable(w http.ResponseWriter, r *http.Request) {
	h.logger.ErrorContext(r.Context(), "open QR form failed", "request_id", middleware.GetReqID(r.Context()))
	h.render(w, r, http.StatusInternalServerError, page{
		Title: "Форма недоступна", Message: "Попробуйте открыть ссылку ещё раз.",
	})
}

func (h *Handler) render(w http.ResponseWriter, r *http.Request, status int, data page) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; connect-src 'self'; form-action 'self'; base-uri 'none'; frame-ancestors 'none'")

	var body bytes.Buffer
	if err := web.RenderQR(&body, data); err != nil {
		h.logger.ErrorContext(r.Context(), "render QR form failed", "request_id", middleware.GetReqID(r.Context()))
		http.Error(w, "Форма недоступна", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = body.WriteTo(w)
}
