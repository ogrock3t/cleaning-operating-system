package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestReportLimiterSharesQuotaAcrossPortsAndResets(t *testing.T) {
	now := time.Unix(100, 0)
	handler := NewReportLimiter(2, func() time.Time { return now }).Wrap(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusCreated)
	}))

	for _, test := range []struct {
		address string
		status  int
		advance time.Duration
	}{
		{"192.0.2.1:1234", 201, 0},
		{"192.0.2.1:4321", 201, 0},
		{"[::ffff:192.0.2.1]:1234", 429, 0},
		{"192.0.2.2:1234", 201, 0},
		{"192.0.2.1:1234", 201, time.Minute},
	} {
		now = now.Add(test.advance)
		request := httptest.NewRequest(http.MethodPost, "/", nil)
		request.RemoteAddr = test.address
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, request)
		if recorder.Code != test.status {
			t.Errorf("%s: status = %d, want %d", test.address, recorder.Code, test.status)
		}
		if test.status == 429 && recorder.Header().Get("Retry-After") != "60" {
			t.Errorf("Retry-After = %q, want 60", recorder.Header().Get("Retry-After"))
		}
	}
}
