package push

import (
	"context"
	"errors"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	rules "github.com/ogrock3t/cleaning-operating-system/internal/domain/push"
	"github.com/ogrock3t/cleaning-operating-system/internal/infra/postgres/transaction"
	"github.com/ogrock3t/cleaning-operating-system/internal/model"
	"time"
)

type Repository struct{ tx *transaction.Manager }

func New(tx *transaction.Manager) *Repository { return &Repository{tx} }
func (r *Repository) Keys(ctx context.Context, proposed model.PushKeys) (model.PushKeys, error) {
	db := r.tx.Executor(ctx)
	if _, e := db.Exec(ctx, "INSERT INTO push_vapid_keys(public_key,private_key) VALUES($1,$2) ON CONFLICT(id) DO NOTHING", proposed.Public, proposed.Private); e != nil {
		return model.PushKeys{}, e
	}
	var keys model.PushKeys
	e := db.QueryRow(ctx, "SELECT public_key,private_key FROM push_vapid_keys WHERE id=true").Scan(&keys.Public, &keys.Private)
	return keys, e
}
func (r *Repository) Subscribe(ctx context.Context, s model.Session, input model.PushSubscription, key string) error {

	db := r.tx.Executor(ctx)
	if _, err := db.Exec(ctx, "SELECT id FROM users WHERE id=$1 FOR UPDATE", s.User.ID); err != nil {
		return err
	}
	var count int
	if err := db.QueryRow(ctx, "SELECT count(*) FROM push_subscriptions WHERE user_id=$1 AND disabled_at IS NULL AND endpoint<>$2", s.User.ID, input.Endpoint).Scan(&count); err != nil {
		return err
	}
	if count >= 10 {
		return rules.ErrDevicesLimit
	}
	_, e := r.tx.Executor(ctx).Exec(ctx, `INSERT INTO push_subscriptions(user_id,session_id,endpoint,p256dh,auth,public_key)
 VALUES($1,$2,$3,$4,$5,$6) ON CONFLICT(endpoint) DO UPDATE SET user_id=EXCLUDED.user_id,session_id=EXCLUDED.session_id,
 created_at=CASE WHEN push_subscriptions.user_id<>EXCLUDED.user_id OR push_subscriptions.session_id<>EXCLUDED.session_id OR push_subscriptions.disabled_at IS NOT NULL THEN statement_timestamp() ELSE push_subscriptions.created_at END,
 p256dh=EXCLUDED.p256dh,auth=EXCLUDED.auth,public_key=EXCLUDED.public_key,updated_at=statement_timestamp(),disabled_at=NULL`, s.User.ID, s.ID, input.Endpoint, input.Keys.P256DH, input.Keys.Auth, key)
	return e
}
func (r *Repository) Unsubscribe(ctx context.Context, userID uuid.UUID, endpoint string) error {
	_, e := r.tx.Executor(ctx).Exec(ctx, "UPDATE push_subscriptions SET disabled_at=statement_timestamp() WHERE user_id=$1 AND endpoint=$2", userID, endpoint)
	return e
}
func (r *Repository) EnqueueEvent(ctx context.Context, event model.Event, assignment *uuid.UUID) error {
	db := r.tx.Executor(ctx)
	tag, e := db.Exec(ctx, "INSERT INTO processed_events(consumer_name,event_id)VALUES('cleanops-push-v1',$1)ON CONFLICT DO NOTHING", event.ID)
	if e != nil || tag.RowsAffected() == 0 {
		return e
	}
	kind := "TASK_CREATED"
	if event.Type == "task.assigned" {
		kind = "TASK_ASSIGNED"
	}
	_, e = db.Exec(ctx, `INSERT INTO push_deliveries(event_id,subscription_id,user_id,task_id,assignment_id,kind,expires_at)
 SELECT $1,p.id,p.user_id,t.id,$3,$4,least(statement_timestamp()+interval '10 minutes',$5::timestamptz+interval '10 minutes')
 FROM tasks t JOIN users u ON u.building_id=t.building_id
 JOIN push_subscriptions p ON p.user_id=u.id
 JOIN sessions login ON login.id=p.session_id AND login.user_id=u.id
 WHERE t.id=$2 AND u.role='WORKER' AND u.active AND p.disabled_at IS NULL
 AND login.revoked_at IS NULL AND login.expires_at>statement_timestamp() AND p.created_at<=$5
 AND $5>statement_timestamp()-interval '10 minutes'
 AND EXISTS(SELECT 1 FROM shifts s WHERE s.user_id=u.id AND s.building_id=t.building_id
  AND s.status='ACTIVE' AND s.available AND s.starts_at<=statement_timestamp() AND s.ends_at>statement_timestamp())
 AND (($4='TASK_CREATED' AND t.status='CREATED' AND NOT EXISTS(SELECT 1 FROM assignments WHERE worker_id=u.id AND closed_at IS NULL))
 OR ($4='TASK_ASSIGNED' AND t.status='ASSIGNED' AND EXISTS(SELECT 1 FROM assignments a WHERE a.id=$3 AND a.task_id=t.id AND a.worker_id=u.id AND a.closed_at IS NULL AND a.respond_by>statement_timestamp())))
 ON CONFLICT(subscription_id,event_id) DO NOTHING`, event.ID, event.EntityID, assignment, kind, event.OccurredAt)
	return e
}
func (r *Repository) Test(ctx context.Context, s model.Session, endpoint string) (model.PushReceipt, error) {
	db := r.tx.Executor(ctx)
	if _, e := db.Exec(ctx, "SELECT id FROM users WHERE id=$1 FOR UPDATE", s.User.ID); e != nil {
		return model.PushReceipt{}, e
	}
	var limited bool
	if e := db.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM push_deliveries WHERE user_id=$1 AND kind='TEST' AND created_at>statement_timestamp()-interval '30 seconds')", s.User.ID).Scan(&limited); e != nil {
		return model.PushReceipt{}, e
	}
	if limited {
		return model.PushReceipt{}, rules.ErrRateLimit
	}
	receipt := model.PushReceipt{State: "PENDING"}
	e := db.QueryRow(ctx, `INSERT INTO push_deliveries(event_id,subscription_id,user_id,kind,expires_at)
 SELECT gen_random_uuid(),id,user_id,'TEST',statement_timestamp()+interval '2 minutes' FROM push_subscriptions
 WHERE user_id=$1 AND endpoint=$2 AND session_id=$3 AND disabled_at IS NULL RETURNING id`, s.User.ID, endpoint, s.ID).Scan(&receipt.ID)
	if errors.Is(e, pgx.ErrNoRows) {
		e = rules.ErrNotFound
	}
	return receipt, e
}
func (r *Repository) Receipt(ctx context.Context, userID, id uuid.UUID) (model.PushReceipt, error) {
	var receipt model.PushReceipt
	e := r.tx.Executor(ctx).QueryRow(ctx, "SELECT id,state FROM push_deliveries WHERE user_id=$1 AND id=$2", userID, id).Scan(&receipt.ID, &receipt.State)
	if errors.Is(e, pgx.ErrNoRows) {
		e = rules.ErrNotFound
	}
	return receipt, e
}
func (r *Repository) Lease(ctx context.Context) (*model.PushDelivery, error) {
	d := model.PushDelivery{}
	e := r.tx.Executor(ctx).QueryRow(ctx, `WITH candidate AS (
 SELECT id FROM push_deliveries WHERE state='PENDING' AND next_attempt_at<=statement_timestamp()
 AND (lease_until IS NULL OR lease_until<statement_timestamp()) ORDER BY next_attempt_at,id LIMIT 1 FOR UPDATE SKIP LOCKED
 ),claimed AS (UPDATE push_deliveries d SET lease_until=statement_timestamp()+interval '30 seconds',lease_id=gen_random_uuid(),attempts=attempts+1
 FROM candidate c WHERE d.id=c.id RETURNING d.*)
 SELECT c.id,c.lease_id,c.subscription_id,c.user_id,c.task_id,c.assignment_id,c.kind,c.attempts,c.expires_at,p.endpoint,p.p256dh,p.auth
 FROM claimed c JOIN push_subscriptions p ON p.id=c.subscription_id`).Scan(&d.ID, &d.LeaseID, &d.SubscriptionID, &d.UserID, &d.TaskID, &d.AssignmentID, &d.Kind, &d.Attempts, &d.ExpiresAt, &d.Endpoint, &d.P256DH, &d.Auth)
	if errors.Is(e, pgx.ErrNoRows) {
		return nil, nil
	}
	return &d, e
}
func (r *Repository) Eligible(ctx context.Context, d model.PushDelivery, key string) (bool, error) {
	var ok bool
	e := r.tx.Executor(ctx).QueryRow(ctx, `SELECT EXISTS(
 SELECT 1 FROM push_subscriptions p JOIN users u ON u.id=p.user_id JOIN sessions login ON login.id=p.session_id
 WHERE p.id=$1 AND p.user_id=$2 AND p.disabled_at IS NULL AND p.public_key=$6 AND p.p256dh=$7 AND p.auth=$8 AND u.active AND u.role='WORKER'
 AND login.user_id=u.id AND login.revoked_at IS NULL AND login.expires_at>statement_timestamp()
 AND ($3::uuid IS NULL OR EXISTS(SELECT 1 FROM tasks t WHERE t.id=$3 AND t.building_id=u.building_id
 AND EXISTS(SELECT 1 FROM shifts s WHERE s.user_id=u.id AND s.building_id=t.building_id AND s.status='ACTIVE' AND s.available AND s.ends_at>statement_timestamp())
 AND (($5='TASK_CREATED' AND t.status='CREATED' AND NOT EXISTS(SELECT 1 FROM assignments WHERE worker_id=u.id AND closed_at IS NULL))
 OR ($5='TASK_ASSIGNED' AND t.status='ASSIGNED' AND EXISTS(SELECT 1 FROM assignments a WHERE a.id=$4 AND a.task_id=t.id AND a.worker_id=u.id AND a.closed_at IS NULL AND a.respond_by>statement_timestamp()))))))`, d.SubscriptionID, d.UserID, d.TaskID, d.AssignmentID, d.Kind, key, d.P256DH, d.Auth).Scan(&ok)
	return ok, e
}
func (r *Repository) Task(ctx context.Context, id uuid.UUID) (model.PushTask, error) {
	var t model.PushTask
	e := r.tx.Executor(ctx).QueryRow(ctx, `SELECT t.number,b.name,l.floor,l.room,task_problem_types(t.id,t.problem_type)
 FROM tasks t JOIN buildings b ON b.id=t.building_id JOIN locations l ON l.id=t.location_id WHERE t.id=$1`, id).Scan(&t.Number, &t.Building, &t.Floor, &t.Room, &t.Problems)
	return t, e
}
func (r *Repository) Finish(ctx context.Context, d model.PushDelivery, state string, status int, next time.Time, disable bool) error {
	db := r.tx.Executor(ctx)
	tag, e := db.Exec(ctx, `UPDATE push_deliveries SET state=$3,last_status=$4,next_attempt_at=$5,lease_until=NULL,lease_id=NULL,
 sent_at=CASE WHEN $3='SENT' THEN statement_timestamp() ELSE NULL END WHERE id=$1 AND lease_id=$2`, d.ID, d.LeaseID, state, status, next)
	if e != nil {
		return e
	}
	// A worker whose lease has been replaced must not affect the current subscription.
	if tag.RowsAffected() == 0 {
		return nil
	}
	if disable {
		_, e = db.Exec(ctx, "UPDATE push_subscriptions SET disabled_at=statement_timestamp() WHERE id=$1 AND user_id=$2 AND endpoint=$3 AND p256dh=$4 AND auth=$5", d.SubscriptionID, d.UserID, d.Endpoint, d.P256DH, d.Auth)
	}
	return e
}
