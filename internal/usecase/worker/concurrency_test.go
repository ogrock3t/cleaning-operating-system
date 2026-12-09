package worker_test

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/ogrock3t/cleaning-operating-system/internal/domain/report"
	"github.com/ogrock3t/cleaning-operating-system/internal/domain/task"
	"github.com/ogrock3t/cleaning-operating-system/internal/infra/postgres/transaction"
	"github.com/ogrock3t/cleaning-operating-system/internal/model"
	locationrepo "github.com/ogrock3t/cleaning-operating-system/internal/repository/location"
	outboxrepo "github.com/ogrock3t/cleaning-operating-system/internal/repository/outbox"
	reportrepo "github.com/ogrock3t/cleaning-operating-system/internal/repository/report"
	taskrepo "github.com/ogrock3t/cleaning-operating-system/internal/repository/task"
	workerrepo "github.com/ogrock3t/cleaning-operating-system/internal/repository/worker"
	reportcreate "github.com/ogrock3t/cleaning-operating-system/internal/usecase/report/create"
	"github.com/ogrock3t/cleaning-operating-system/internal/usecase/worker"
)

type reliabilityFixture struct {
	db      *pgxpool.Pool
	tx      *transaction.Manager
	campus  lifecycleCampus
	reports *reportcreate.Usecase
	workers *worker.Service
}

func reliability(t *testing.T) *reliabilityFixture {
	t.Helper()
	db := lifecycleDB(t)
	tx := transaction.New(db)
	campus := seedLifecycle(t, tx)
	// Push selection uses database wall time, so real shifts surround the current time.
	if _, err := db.Exec(t.Context(), "UPDATE shifts SET starts_at=statement_timestamp()-interval '1 minute',started_at=statement_timestamp()-interval '1 minute',ends_at=statement_timestamp()+interval '1 hour'"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(t.Context(), "UPDATE building_hours SET opens_minute=0,closes_minute=1440"); err != nil {
		t.Fatal(err)
	}
	locations := locationrepo.New(tx)
	outbox := outboxrepo.New(tx)
	return &reliabilityFixture{db, tx, campus, reportcreate.New(locations, reportrepo.New(tx), taskrepo.New(tx), outbox, tx, time.Now), worker.New(workerrepo.New(tx), outbox, locations, tx, time.Now, false)}
}
func parallel[T any](n int, run func(int) T) []T {
	start := make(chan struct{})
	results := make([]T, n)
	var workers sync.WaitGroup
	for i := range n {
		workers.Add(1)
		go func() { defer workers.Done(); <-start; results[i] = run(i) }()
	}
	close(start)
	workers.Wait()
	return results
}
func count(t *testing.T, db *pgxpool.Pool, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := db.QueryRow(t.Context(), sql, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}
func eventually(t *testing.T, timeout time.Duration, description string, condition func() (bool, error)) {
	t.Helper()
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	ticker := time.NewTicker(25 * time.Millisecond)
	defer ticker.Stop()
	for {
		ok, err := condition()
		if err != nil {
			t.Fatalf("%s: %v", description, err)
		}
		if ok {
			return
		}
		select {
		case <-deadline.C:
			t.Fatalf("timed out waiting for %s", description)
		case <-t.Context().Done():
			t.Fatal(t.Context().Err())
		case <-ticker.C:
		}
	}
}
func loop(t *testing.T, run func(context.Context)) context.CancelFunc {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); run(ctx) }()
	stop := func() {
		cancel()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Error("background worker did not stop")
		}
	}
	t.Cleanup(stop)
	return stop
}
func (f *reliabilityFixture) report(t *testing.T, token string) uuid.UUID {
	t.Helper()
	receipt, err := f.reports.Execute(t.Context(), token, uuid.New(), nil, "test")
	if err != nil {
		t.Fatal(err)
	}
	var id uuid.UUID
	if err := f.db.QueryRow(t.Context(), "SELECT task_id FROM reports WHERE id=$1", receipt.Receipt.ID).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}
func (f *reliabilityFixture) event(t *testing.T, id uuid.UUID) (model.Event, []byte) {
	t.Helper()
	var raw []byte
	if err := f.db.QueryRow(t.Context(), "SELECT envelope FROM outbox_events WHERE entity_id=$1 AND envelope->>'type'='task.created'", id).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var event model.Event
	if err := json.Unmarshal(raw, &event); err != nil {
		t.Fatal(err)
	}
	return event, raw
}
func TestConcurrentReportRegistration(t *testing.T) {
	t.Run("different problems share one active task", func(t *testing.T) {
		f := reliability(t)
		types := []string{"MISSING_SUPPLIES", "FULL_BIN", "WET_FLOOR", "OTHER"}
		results := parallel(24, func(i int) error {
			_, err := f.reports.Execute(t.Context(), f.campus.token, uuid.New(), &types[i%len(types)], "comment")
			return err
		})
		for _, err := range results {
			if err != nil {
				t.Fatal(err)
			}
		}
		if n := count(t, f.db, "SELECT count(*) FROM tasks"); n != 1 {
			t.Fatalf("tasks=%d, want 1", n)
		}
		for table, want := range map[string]int{"reports": 24, "task_events": 24, "outbox_events": 1} {
			if n := count(t, f.db, "SELECT count(*) FROM "+table); n != want {
				t.Fatalf("%s=%d, want %d", table, n, want)
			}
		}
		var priority string
		var typesCount int
		if err := f.db.QueryRow(t.Context(), "SELECT priority,cardinality(task_problem_types(id,problem_type)) FROM tasks").Scan(&priority, &typesCount); err != nil || priority != "CRITICAL" || typesCount != 4 {
			t.Fatalf("merged policy: %s %d %v", priority, typesCount, err)
		}
	})
	t.Run("same idempotency key", func(t *testing.T) {
		f := reliability(t)
		key := uuid.New()
		type result struct {
			output reportcreate.Output
			err    error
		}
		outputs := parallel(24, func(int) result {
			o, e := f.reports.Execute(t.Context(), f.campus.token, key, nil, "same")
			return result{o, e}
		})
		fresh := 0
		id := outputs[0].output.Receipt.ID
		for _, r := range outputs {
			if r.err != nil {
				t.Fatal(r.err)
			}
			if r.output.Receipt.ID != id {
				t.Fatal("idempotent calls returned different receipts")
			}
			if !r.output.Replayed {
				fresh++
			}
		}
		if fresh != 1 || count(t, f.db, "SELECT count(*) FROM reports") != 1 || count(t, f.db, "SELECT count(*) FROM outbox_events") != 1 {
			t.Fatal("duplicate report or event")
		}
		_, err := f.reports.Execute(t.Context(), f.campus.token, key, nil, "different")
		if !errors.Is(err, report.ErrIdempotencyConflict) {
			t.Fatalf("conflicting retry: %v", err)
		}
	})
}
func TestConcurrentTaskClaims(t *testing.T) {
	t.Run("two workers race for one task", func(t *testing.T) {
		f := reliability(t)
		id := f.report(t, f.campus.token)
		users := []model.StaffUser{f.campus.a, f.campus.b}
		results := parallel(2, func(i int) error { _, e := f.workers.ClaimTask(t.Context(), users[i], id); return e })
		successes := 0
		for _, e := range results {
			if e == nil {
				successes++
			} else if !errors.Is(e, worker.ErrNotFound) {
				t.Fatalf("unexpected claim error: %v", e)
			}
		}
		if successes != 1 || count(t, f.db, "SELECT count(*) FROM assignments WHERE closed_at IS NULL") != 1 {
			t.Fatal("task was claimed more than once")
		}
	})
	t.Run("one worker races for two tasks", func(t *testing.T) {
		f := reliability(t)
		ids := []uuid.UUID{f.report(t, f.campus.token), f.report(t, f.campus.secondToken)}
		results := parallel(2, func(i int) error { _, e := f.workers.ClaimTask(t.Context(), f.campus.a, ids[i]); return e })
		successes := 0
		for _, e := range results {
			if e == nil {
				successes++
			} else if !errors.Is(e, task.ErrTransition) {
				t.Fatal(e)
			}
		}
		if successes != 1 || count(t, f.db, "SELECT count(*) FROM assignments WHERE closed_at IS NULL") != 1 || count(t, f.db, "SELECT count(*) FROM tasks WHERE status='CREATED'") != 1 {
			t.Fatal("worker got two simultaneous tasks")
		}
	})
	t.Run("completion races with decline", func(t *testing.T) {
		f := reliability(t)
		id := f.report(t, f.campus.token)
		claimed, err := f.workers.ClaimTask(t.Context(), f.campus.a, id)
		if err != nil {
			t.Fatal(err)
		}
		actions := []string{"COMPLETE", "DECLINE"}
		results := parallel(2, func(i int) error {
			_, e := f.workers.ActOnAssignment(t.Context(), f.campus.a, claimed.ID, actions[i], nil)
			return e
		})
		successes := 0
		for _, e := range results {
			if e == nil {
				successes++
			} else if !errors.Is(e, worker.ErrStale) {
				t.Fatal(e)
			}
		}
		if successes != 1 || count(t, f.db, "SELECT count(*) FROM assignments WHERE closed_at IS NULL") != 0 || count(t, f.db, "SELECT count(*) FROM task_events WHERE kind IN ('COMPLETED','REQUEUED')") != 1 {
			t.Fatal("conflicting actions both committed")
		}
	})
}
func TestConcurrentAdminNotificationDeduplication(t *testing.T) {
	f := reliability(t)
	id := f.report(t, f.campus.token)
	repo := workerrepo.New(f.tx)
	results := parallel(24, func(int) error {
		return repo.NotifyAdmins(t.Context(), id, nil, "TASK_OVERDUE", id.String(), time.Now())
	})
	for _, e := range results {
		if e != nil {
			t.Fatal(e)
		}
	}
	if n := count(t, f.db, "SELECT count(*) FROM notifications WHERE task_id=$1 AND type='TASK_OVERDUE'", id); n != 1 {
		t.Fatalf("got %d duplicate admin notices", n)
	}
}
