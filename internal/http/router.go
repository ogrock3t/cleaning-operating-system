package http

import (
	"context"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	chimiddleware "github.com/go-chi/chi/v5/middleware"

	"github.com/ogrock3t/cleaning-operating-system/internal/http/middleware"
	"github.com/ogrock3t/cleaning-operating-system/internal/http/session"
	"github.com/ogrock3t/cleaning-operating-system/internal/http/web"
	"github.com/ogrock3t/cleaning-operating-system/internal/http/worker"
)

func NewRouter(checkDatabase func(context.Context) error, openQR, createReport, qrScript http.Handler, limiter *middleware.ReportLimiter, staff web.StaffAssets, sessions *session.Handler, workers *worker.Handler, dashboard, overview, demoQR http.HandlerFunc) http.Handler {
	router := chi.NewRouter()
	router.Use(chimiddleware.RequestID)
	router.Get("/q/{token}", openQR.ServeHTTP)
	if demoQR != nil {
		router.Get("/demo/qr", demoQR)
	}
	router.With(limiter.Wrap).Post("/api/v1/public/qr/{token}/reports", createReport.ServeHTTP)
	router.Get("/assets/qr.css", web.QRStyles())
	router.Get("/assets/qr.js", qrScript.ServeHTTP)
	router.Get("/assets/staff.js", staff.Script)
	router.Get("/assets/staff.css", staff.Styles)
	router.Get("/login", web.StaffPage)
	router.Get("/worker", sessions.RolePage("WORKER", http.HandlerFunc(web.StaffPage)).ServeHTTP)
	router.Get("/admin", sessions.RolePage("ADMIN", http.HandlerFunc(web.StaffPage)).ServeHTTP)
	loginLimiter := middleware.NewReportLimiter(10, time.Now)
	router.With(loginLimiter.Wrap).Post("/api/v1/session", sessions.SignIn)
	router.Group(func(router chi.Router) {
		router.Use(sessions.Require)
		router.Get("/api/v1/session", sessions.Get)
		router.With(session.RequireAdmin).Get("/api/v1/admin/dashboard", dashboard)
		router.With(session.RequireAdmin).Get("/api/v1/admin/overview", overview)
		router.With(sessions.RequireCSRF).Delete("/api/v1/session", sessions.SignOut)
		router.Get("/api/v1/notifications", workers.Notifications)
		router.With(sessions.RequireCSRF).Put("/api/v1/notifications/{notificationId}/read", workers.ReadNotification)
		router.Route("/api/v1/worker", func(router chi.Router) {
			router.Use(session.RequireWorker)
			router.Get("/shift", workers.GetShift)
			router.Get("/assignments/current", workers.CurrentAssignment)
			router.With(sessions.RequireCSRF).Post("/shift/actions", workers.ShiftAction)
			router.With(sessions.RequireCSRF).Put("/availability", workers.Availability)
			router.With(sessions.RequireCSRF).Post("/assignments/{assignmentId}/actions", workers.AssignmentAction)
		})
	})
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
