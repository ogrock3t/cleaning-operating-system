package openform

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
)

func (h *Handler) Demo(currentToken func(context.Context) (string, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		token, err := currentToken(ctx)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			http.NotFound(w, r)
		case err != nil:
			h.logger.ErrorContext(ctx, "load demo QR", slog.Any("error", err))
			http.Error(w, "Форма недоступна.", http.StatusServiceUnavailable)
		default:
			w.Header().Set("Cache-Control", "no-store")
			http.Redirect(w, r, "/q/"+token, http.StatusFound)
		}
	}
}
