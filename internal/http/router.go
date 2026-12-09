package http

import (
	"context"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	chimiddleware "github.com/go-chi/chi/v5/middleware"

	"github.com/ogrock3t/cleaning-operating-system/internal/http/admin"
	"github.com/ogrock3t/cleaning-operating-system/internal/http/middleware"
	pushhttp "github.com/ogrock3t/cleaning-operating-system/internal/http/push"
	"github.com/ogrock3t/cleaning-operating-system/internal/http/session"
	"github.com/ogrock3t/cleaning-operating-system/internal/http/web"
	"github.com/ogrock3t/cleaning-operating-system/internal/http/worker"
)

func NewRouter(checkDatabase func(context.Context) error, openQR, createReport, qrScript http.Handler, limiter *middleware.ReportLimiter, staff web.StaffAssets, sessions *session.Handler, workers *worker.Handler, dashboard, overview, demoQR http.HandlerFunc, management *admin.Management, pushes *pushhttp.Handler) http.Handler {
	router := chi.NewRouter()
	router.Use(chimiddleware.RequestID)
	router.Get("/q/{token}", openQR.ServeHTTP)
	if demoQR != nil {
		router.Get("/demo/qr", demoQR)
	}
	router.With(limiter.Wrap).Post("/api/v1/public/qr/{token}/reports", createReport.ServeHTTP)
	router.Get("/assets/qr.css", web.QRStyles())
	router.Get("/assets/qr-sign.css", web.QRSignStyles)
	router.Get("/assets/qr.js", qrScript.ServeHTTP)
	router.Get("/assets/staff.js", staff.Script)
	router.Get("/assets/staff.css", staff.Styles)
	router.Get("/push-sw.js", web.PushWorker)
	router.Get("/manifest.webmanifest", web.PushManifest)
	router.Get("/assets/push-icon-192.png", web.PushIcon192)
	router.Get("/assets/push-icon-512.png", web.PushIcon512)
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
		router.Route("/api/v1/admin", func(r chi.Router) {
			r.Use(session.RequireAdmin)
			r.Use(func(next http.Handler) http.Handler {
				return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
					if req.Method == http.MethodGet {
						next.ServeHTTP(w, req)
					} else {
						sessions.RequireCSRF(next).ServeHTTP(w, req)
					}
				})
			})
			management.Routes(r)
		})
		router.With(sessions.RequireCSRF).Delete("/api/v1/session", sessions.SignOut)
		router.Get("/api/v1/notifications", workers.Notifications)
		router.With(sessions.RequireCSRF).Put("/api/v1/notifications/{notificationId}/read", workers.ReadNotification)
		router.Route("/api/v1/worker", func(router chi.Router) {
			router.Use(session.RequireWorker)
			router.Get("/push/config", pushes.Config)
			router.With(sessions.RequireCSRF).Put("/push/subscriptions", pushes.Subscribe)
			router.With(sessions.RequireCSRF).Delete("/push/subscriptions", pushes.Unsubscribe)
			router.With(sessions.RequireCSRF).Post("/push/test", pushes.Test)
			router.Get("/push/deliveries/{deliveryId}", pushes.Receipt)
			router.Get("/shift", workers.GetShift)
			router.Get("/assignments/current", workers.CurrentAssignment)
			router.Get("/tasks/available", workers.AvailableTasks)
			router.With(sessions.RequireCSRF).Post("/shift/actions", workers.ShiftAction)
			router.With(sessions.RequireCSRF).Put("/availability", workers.Availability)
			router.With(sessions.RequireCSRF).Post("/assignments/{assignmentId}/actions", workers.AssignmentAction)
			router.With(sessions.RequireCSRF).Post("/tasks/{taskId}/claim", workers.ClaimTask)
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
