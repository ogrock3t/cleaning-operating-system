package worker_test

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	rules "github.com/ogrock3t/cleaning-operating-system/internal/domain/push"
	pushinfra "github.com/ogrock3t/cleaning-operating-system/internal/infra/webpush"
	"github.com/ogrock3t/cleaning-operating-system/internal/model"
	pushrepo "github.com/ogrock3t/cleaning-operating-system/internal/repository/push"
	pushusecase "github.com/ogrock3t/cleaning-operating-system/internal/usecase/push"
)

type sentPush struct {
	delivery model.PushDelivery
	payload  model.PushPayload
}
type recordingSender struct {
	mu        sync.Mutex
	responses []int
	calls     []sentPush
}

func (s *recordingSender) Send(ctx context.Context, d model.PushDelivery, body []byte) (int, time.Duration, error) {
	var payload model.PushPayload
	if e := json.Unmarshal(body, &payload); e != nil {
		return 0, 0, e
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, sentPush{d, payload})
	status := 201
	if len(s.responses) > 0 {
		status = s.responses[0]
		s.responses = s.responses[1:]
	}
	return status, 0, nil
}
func (s *recordingSender) snapshot() []sentPush {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]sentPush(nil), s.calls...)
}

type pushFixture struct {
	*reliabilityFixture
	repo    *pushrepo.Repository
	service *pushusecase.Service
	sender  *recordingSender
	key     string
}

func pushes(t *testing.T) *pushFixture {
	t.Helper()
	f := reliability(t)
	repo := pushrepo.New(f.tx)
	keys, e := pushinfra.GenerateKeys()
	if e != nil {
		t.Fatal(e)
	}
	stored, e := repo.Keys(t.Context(), keys)
	if e != nil {
		t.Fatal(e)
	}
	sender := &recordingSender{}
	return &pushFixture{f, repo, pushusecase.New(repo, f.tx, sender, stored.Public, slog.New(slog.NewTextHandler(io.Discard, nil))), sender, stored.Public}
}
func (f *pushFixture) subscribe(t *testing.T, user model.StaffUser) (model.Session, model.PushSubscription) {
	t.Helper()
	user.Role = "WORKER"
	user.Active = true
	session := model.Session{ID: uuid.New(), User: user, CSRFToken: uuid.NewString(), ExpiresAt: time.Now().Add(time.Hour)}
	hash := make([]byte, 32)
	if _, err := rand.Read(hash); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec(t.Context(), `INSERT INTO sessions(id,user_id,token_hash,csrf_token,expires_at)VALUES($1,$2,$3,$4,$5)`, session.ID, user.ID, hash, session.CSRFToken, session.ExpiresAt); err != nil {
		t.Fatal(err)
	}
	key, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	input := model.PushSubscription{Endpoint: "https://fcm.googleapis.com/fcm/send/" + uuid.NewString()}
	input.Keys.P256DH = base64.RawURLEncoding.EncodeToString(key.PublicKey().Bytes())
	auth := make([]byte, 16)
	if _, err = rand.Read(auth); err != nil {
		t.Fatal(err)
	}
	input.Keys.Auth = base64.RawURLEncoding.EncodeToString(auth)
	if err := f.service.Subscribe(t.Context(), session, input); err != nil {
		t.Fatal(err)
	}
	return session, input
}
func (f *pushFixture) publishTask(t *testing.T) (uuid.UUID, model.Event, []byte) {
	t.Helper()
	id := f.report(t, f.campus.token)
	event, raw := f.event(t, id)
	if err := f.service.HandleEvent(t.Context(), raw); err != nil {
		t.Fatal(err)
	}
	return id, event, raw
}
func (f *pushFixture) waitState(t *testing.T, id uuid.UUID, state string) {
	t.Helper()
	eventually(t, 8*time.Second, "push state "+state, func() (bool, error) {
		r, e := f.repo.Receipt(t.Context(), f.campus.a.ID, id)
		return e == nil && r.State == state, e
	})
}
func TestPushEventReplayAndRollback(t *testing.T) {
	f := pushes(t)
	f.subscribe(t, f.campus.a)
	f.subscribe(t, f.campus.b)
	f.subscribe(t, f.campus.c)
	f.subscribe(t, f.campus.other)
	id := f.report(t, f.campus.token)
	event, raw := f.event(t, id)
	rollback := errors.New("simulate failure before transaction commits")
	err := f.tx.WithinTransaction(t.Context(), func(ctx context.Context) error {
		if e := f.service.HandleEvent(ctx, raw); e != nil {
			return e
		}
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Fatal(err)
	}
	if count(t, f.db, "SELECT count(*) FROM processed_events WHERE event_id=$1", event.ID) != 0 || count(t, f.db, "SELECT count(*) FROM push_deliveries") != 0 {
		t.Fatal("partial push fanout committed")
	}
	for _, err := range parallel(16, func(int) error { return f.service.HandleEvent(t.Context(), raw) }) {
		if err != nil {
			t.Fatal(err)
		}
	}
	if n := count(t, f.db, "SELECT count(*) FROM push_deliveries WHERE event_id=$1", event.ID); n != 2 {
		t.Fatalf("want one push per eligible device, got %d", n)
	}
	if n := count(t, f.db, "SELECT count(*) FROM processed_events WHERE consumer_name='cleanops-push-v1' AND event_id=$1", event.ID); n != 1 {
		t.Fatalf("processed marks=%d", n)
	}
	if count(t, f.db, "SELECT count(*) FROM push_deliveries WHERE user_id IN ($1,$2)", f.campus.c.ID, f.campus.other.ID) != 0 {
		t.Fatal("push leaked outside available workers of this building")
	}
}
func TestPushParallelDeliveryLeases(t *testing.T) {
	f := pushes(t)
	f.subscribe(t, f.campus.a)
	f.subscribe(t, f.campus.b)
	_, event, _ := f.publishTask(t)
	// Independent sender workers must not both claim the same delivery.
	for range 4 {
		loop(t, f.service.Run)
	}
	eventually(t, 8*time.Second, "two accepted pushes", func() (bool, error) {
		return count(t, f.db, "SELECT count(*) FROM push_deliveries WHERE event_id=$1 AND state='SENT'", event.ID) == 2, nil
	})
	calls := f.sender.snapshot()
	if len(calls) != 2 {
		t.Fatalf("duplicate network sends: %d", len(calls))
	}
	if calls[0].delivery.ID == calls[1].delivery.ID {
		t.Fatal("same delivery leased twice")
	}
	for _, c := range calls {
		if c.payload.ID != c.delivery.ID || c.payload.URL != "/worker?task="+c.delivery.TaskID.String() {
			t.Fatalf("incorrect payload %+v", c.payload)
		}
	}
}
func TestPushRetryAndLeaseRecovery(t *testing.T) {
	t.Run("transient provider failure", func(t *testing.T) {
		f := pushes(t)
		session, sub := f.subscribe(t, f.campus.a)
		f.sender.responses = []int{503, 201}
		receipt, e := f.service.Test(t.Context(), session, sub.Endpoint)
		if e != nil {
			t.Fatal(e)
		}
		loop(t, f.service.Run)
		eventually(t, 5*time.Second, "scheduled retry", func() (bool, error) {
			var ok bool
			e := f.db.QueryRow(t.Context(), "SELECT attempts=1 AND state='PENDING' AND lease_until IS NULL AND next_attempt_at>statement_timestamp() FROM push_deliveries WHERE id=$1", receipt.ID).Scan(&ok)
			return ok, e
		})
		if _, e := f.db.Exec(t.Context(), "UPDATE push_deliveries SET next_attempt_at=statement_timestamp() WHERE id=$1", receipt.ID); e != nil {
			t.Fatal(e)
		}
		f.waitState(t, receipt.ID, "SENT")
		calls := f.sender.snapshot()
		if len(calls) != 2 || calls[0].delivery.ID != calls[1].delivery.ID || calls[0].payload.ID != calls[1].payload.ID {
			t.Fatal("retry changed delivery identity")
		}
	})
	t.Run("expired lease after worker crash", func(t *testing.T) {
		f := pushes(t)
		session, sub := f.subscribe(t, f.campus.a)
		receipt, e := f.service.Test(t.Context(), session, sub.Endpoint)
		if e != nil {
			t.Fatal(e)
		}
		abandoned, e := f.repo.Lease(t.Context())
		if e != nil || abandoned == nil {
			t.Fatalf("lease: %+v %v", abandoned, e)
		}
		if _, e := f.db.Exec(t.Context(), "UPDATE push_deliveries SET lease_until=statement_timestamp()-interval '1 second' WHERE id=$1", receipt.ID); e != nil {
			t.Fatal(e)
		}
		recovered, e := f.repo.Lease(t.Context())
		if e != nil || recovered == nil || recovered.ID != abandoned.ID || recovered.LeaseID == abandoned.LeaseID {
			t.Fatalf("recovered lease: %+v %v", recovered, e)
		}
		// The old process must not be able to confirm the new owner's lease.
		if e := f.repo.Finish(t.Context(), *abandoned, "SENT", 201, time.Now(), false); e != nil {
			t.Fatal(e)
		}
		state, e := f.repo.Receipt(t.Context(), session.User.ID, receipt.ID)
		if e != nil || state.State != "PENDING" {
			t.Fatal("stale lease completed the delivery")
		}

		if e := f.repo.Finish(t.Context(), *abandoned, "FAILED", 410, time.Now(), true); e != nil {
			t.Fatal(e)
		}
		if count(t, f.db, "SELECT count(*) FROM push_subscriptions WHERE user_id=$1 AND disabled_at IS NOT NULL", session.User.ID) != 0 {
			t.Fatal("stale lease disabled a subscription owned by the new lease")
		}
		if e := f.repo.Finish(t.Context(), *recovered, "SENT", 201, time.Now(), false); e != nil {
			t.Fatal(e)
		}
		f.waitState(t, receipt.ID, "SENT")
	})
	t.Run("provider rejects expired subscription", func(t *testing.T) {
		f := pushes(t)
		session, sub := f.subscribe(t, f.campus.a)
		f.sender.responses = []int{410}
		receipt, e := f.service.Test(t.Context(), session, sub.Endpoint)
		if e != nil {
			t.Fatal(e)
		}
		loop(t, f.service.Run)
		f.waitState(t, receipt.ID, "FAILED")
		if count(t, f.db, "SELECT count(*) FROM push_subscriptions WHERE user_id=$1 AND disabled_at IS NOT NULL", session.User.ID) != 1 {
			t.Fatal("expired subscription stayed active")
		}
	})
}
func TestPushCancelsStaleRecipients(t *testing.T) {
	for _, scenario := range []string{"logout", "unsubscribe", "shift ended", "task already claimed", "delivery expired", "device changed account"} {
		t.Run(scenario, func(t *testing.T) {
			f := pushes(t)
			session, sub := f.subscribe(t, f.campus.a)
			id, _, _ := f.publishTask(t)
			var deliveryID uuid.UUID
			if e := f.db.QueryRow(t.Context(), "SELECT id FROM push_deliveries WHERE user_id=$1", session.User.ID).Scan(&deliveryID); e != nil {
				t.Fatal(e)
			}
			var e error
			switch scenario {
			case "logout":
				_, e = f.db.Exec(t.Context(), "UPDATE sessions SET revoked_at=statement_timestamp() WHERE id=$1", session.ID)
			case "unsubscribe":
				e = f.service.Unsubscribe(t.Context(), session, sub.Endpoint)
			case "shift ended":
				_, e = f.db.Exec(t.Context(), "UPDATE shifts SET status='ENDED',ended_at=statement_timestamp(),available=false WHERE user_id=$1", session.User.ID)
			case "task already claimed":
				_, e = f.workers.ClaimTask(t.Context(), f.campus.b, id)
			case "delivery expired":
				_, e = f.db.Exec(t.Context(), "UPDATE push_deliveries SET expires_at=statement_timestamp()-interval '1 second' WHERE id=$1", deliveryID)
			case "device changed account":
				other, _ := f.subscribe(t, f.campus.other)
				e = f.service.Subscribe(t.Context(), other, sub)
			}
			if e != nil {
				t.Fatal(e)
			}
			loop(t, f.service.Run)
			f.waitState(t, deliveryID, "CANCELLED")
			if len(f.sender.snapshot()) != 0 {
				t.Fatal("stale recipient received a push")
			}
		})
	}
}
func TestConcurrentPushTestLimit(t *testing.T) {
	f := pushes(t)
	session, sub := f.subscribe(t, f.campus.a)
	results := parallel(12, func(int) error { _, e := f.service.Test(t.Context(), session, sub.Endpoint); return e })
	accepted := 0
	for _, e := range results {
		if e == nil {
			accepted++
		} else if !errors.Is(e, rules.ErrRateLimit) {
			t.Fatal(e)
		}
	}
	if accepted != 1 || count(t, f.db, "SELECT count(*) FROM push_deliveries WHERE kind='TEST'") != 1 {
		t.Fatal("test push rate limit raced")
	}
}
