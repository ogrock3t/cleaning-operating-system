package middleware

import (
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"sync"
	"time"

	"github.com/ogrock3t/cleaning-operating-system/internal/http/domainerror"
)

const maxTrackedClients = 4096

type ReportLimiter struct {
	mu         sync.Mutex
	limit      int
	now        func() time.Time
	windowEnds time.Time
	counts     map[netip.Addr]int
}

func NewReportLimiter(limit int, now func() time.Time) *ReportLimiter {
	return &ReportLimiter{limit: limit, now: now, counts: make(map[netip.Addr]int)}
}

func (l *ReportLimiter) Wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, _ := net.SplitHostPort(r.RemoteAddr)
		client, _ := netip.ParseAddr(host)
		retry := l.retryAfter(client.Unmap().WithZone(""))
		if retry > 0 {
			w.Header().Set("Retry-After", strconv.Itoa(retry))
			domainerror.Write(w, r, domainerror.Problem{
				Status: http.StatusTooManyRequests, Code: "RATE_LIMITED",
				Message: fmt.Sprintf("Слишком много отправок. Подождите %d сек. и попробуйте ещё раз.", retry),
			})
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (l *ReportLimiter) retryAfter(client netip.Addr) int {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.now()
	if !now.Before(l.windowEnds) {
		clear(l.counts)
		l.windowEnds = now.Add(time.Minute)
	}
	count := l.counts[client]
	if count >= l.limit || (count == 0 && len(l.counts) >= maxTrackedClients) {
		return int((l.windowEnds.Sub(now) + time.Second - 1) / time.Second)
	}
	l.counts[client] = count + 1
	return 0
}
