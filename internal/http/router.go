package http

import (
	"context"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	chimiddleware "github.com/go-chi/chi/v5/middleware"

	"github.com/ogrock3t/cleaning-operating-system/internal/http/middleware"
	"github.com/ogrock3t/cleaning-operating-system/internal/http/web"
)

func NewRouter(checkDatabase func(context.Context) error, openQR, createReport http.Handler, limiter *middleware.ReportLimiter) http.Handler {
	router := chi.NewRouter()
	router.Use(chimiddleware.RequestID)
	router.Get("/q/{token}", openQR.ServeHTTP)
	router.With(limiter.Wrap).Post("/api/v1/public/qr/{token}/reports", createReport.ServeHTTP)
	router.Get("/assets/qr.css", web.QRAsset("qr.css", "text/css; charset=utf-8"))
	router.Get("/assets/qr.js", web.QRAsset("qr.js", "text/javascript; charset=utf-8"))
	router.Get("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	router.Get("/readyz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()

		if err := checkDatabase(ctx); err != nil {
			http.Error(w, "database unavailable", http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	return router
}
