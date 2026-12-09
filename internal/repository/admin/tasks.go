package admin

import (
	"context"
	"encoding/json"
	"github.com/google/uuid"
	rules "github.com/ogrock3t/cleaning-operating-system/internal/domain/admin"
	"github.com/ogrock3t/cleaning-operating-system/internal/model"
	"time"
)

func (r *Repository) Task(ctx context.Context, id uuid.UUID) (model.AdminTask, error) {
	var raw []byte
	err := r.tx.Executor(ctx).QueryRow(ctx, `SELECT jsonb_build_object(
 'id',t.id,'building_id',t.building_id,'version',t.version,'number',t.number,
 'building',b.name,'floor',l.floor,'room',l.room,'problem_type',t.problem_type,'problem_types',task_problem_types(t.id,t.problem_type),
 'priority',t.priority,'status',t.status,'created_at',t.created_at,'attention_reasons',t.attention_reasons,
 'report_count',(SELECT count(*) FROM reports WHERE task_id=t.id),
 'comment',(SELECT string_agg(comment,E'\n\n' ORDER BY created_at,id) FROM reports WHERE task_id=t.id AND nullif(btrim(comment),'') IS NOT NULL),
 'worker_name',(SELECT u.name FROM assignments a JOIN users u ON u.id=a.worker_id WHERE a.task_id=t.id AND (a.closed_at IS NULL OR t.status='COMPLETED') ORDER BY a.assigned_at DESC,a.id DESC LIMIT 1),
 'assignment_id',(SELECT id FROM assignments WHERE task_id=t.id AND closed_at IS NULL))
 FROM tasks t JOIN buildings b ON b.id=t.building_id JOIN locations l ON l.id=t.location_id WHERE t.id=$1`, id).Scan(&raw)
	if err != nil {
		return model.AdminTask{}, dbError(err)
	}
	var t model.AdminTask
	err = json.Unmarshal(raw, &t)
	return t, err
}
func (r *Repository) History(ctx context.Context, id uuid.UUID, f model.AdminFilter) (model.Page[model.AdminHistory], error) {
	return page[model.AdminHistory](ctx, r.tx.Executor(ctx), `SELECT coalesce(jsonb_agg(x ORDER BY x.sequence),'[]') FROM (
 SELECT e.id,e.kind,e.occurred_at,e.task_version,e.actor_type,u.name AS actor_name,e.old_status,e.new_status,e.reason,e.sequence
 FROM task_events e LEFT JOIN users u ON u.id=e.actor_id WHERE e.task_id=$1 ORDER BY e.sequence LIMIT $2 OFFSET $3) x`, f, id, f.Limit+1, f.Offset)
}
func (r *Repository) Candidates(ctx context.Context, id uuid.UUID, f model.AdminFilter, now time.Time) (model.Page[model.AdminCandidate], error) {
	return page[model.AdminCandidate](ctx, r.tx.Executor(ctx), `SELECT coalesce(jsonb_agg(x ORDER BY x.assigned_count,x.name,x.worker_id),'[]') FROM (
 SELECT u.id AS worker_id,u.name,s.id AS shift_id,(SELECT count(*) FROM assignments WHERE shift_id=s.id) AS assigned_count
 FROM tasks t JOIN users u ON u.building_id=t.building_id JOIN shifts s ON s.user_id=u.id AND s.building_id=t.building_id
 WHERE t.id=$1 AND t.status IN ('CREATED','ASSIGNED','ACCEPTED','IN_PROGRESS') AND u.role='WORKER' AND u.active
 AND s.status='ACTIVE' AND s.available AND s.starts_at<=$2 AND s.ends_at>$2
 AND NOT EXISTS(SELECT 1 FROM assignments a WHERE a.worker_id=u.id AND a.closed_at IS NULL)
 ORDER BY assigned_count,u.name,u.id LIMIT $3 OFFSET $4) x`, f, id, now, f.Limit+1, f.Offset)
}
func (r *Repository) ChangeTask(ctx context.Context, user model.StaffUser, t model.AdminTask, in model.AdminTaskAction, now time.Time) (int64, error) {
	db := r.tx.Executor(ctx)
	// The building lock serializes worker and admin transitions. Refresh task after acquiring it.
	if _, err := db.Exec(ctx, "SELECT id FROM buildings WHERE id=$1 FOR UPDATE", t.BuildingID); err != nil {
		return 0, err
	}
	var status string
	var version int64
	var cycle int
	if err := db.QueryRow(ctx, "SELECT status,version,cycle,priority FROM tasks WHERE id=$1 FOR UPDATE", t.ID).Scan(&status, &version, &cycle, &t.Priority); err != nil {
		return 0, dbError(err)
	}
	if version != in.ExpectedVersion {
		return 0, rules.Conflict("Заявка уже изменилась. Обновите карточку и повторите действие.")
	}
	if status == "COMPLETED" || status == "CANCELLED" {
		return 0, rules.Conflict("Завершённую или отменённую заявку изменять нельзя.")
	}
	var previous *uuid.UUID
	if err := db.QueryRow(ctx, "SELECT (SELECT id FROM assignments WHERE task_id=$1 AND closed_at IS NULL)", t.ID).Scan(&previous); err != nil {
		return 0, err
	}
	next, kind := status, "PRIORITY_CHANGED"
	var assigned *uuid.UUID
	switch in.Action {
	case "ASSIGN", "REASSIGN":
		if in.Action == "ASSIGN" && (status != "CREATED" || previous != nil) || in.Action == "REASSIGN" && previous == nil {
			return 0, rules.ErrConflict
		}
		// Recheck candidate under the building lock, not the earlier UI list.
		var shift uuid.UUID
		err := db.QueryRow(ctx, `SELECT s.id FROM shifts s JOIN users u ON u.id=s.user_id
   WHERE u.id=$1 AND u.role='WORKER' AND u.active AND u.building_id=$2 AND s.building_id=$2
   AND s.status='ACTIVE' AND s.available AND s.starts_at<=$3 AND s.ends_at>$3
   AND NOT EXISTS(SELECT 1 FROM assignments WHERE worker_id=u.id AND closed_at IS NULL) FOR UPDATE OF s`, in.WorkerID, t.BuildingID, now).Scan(&shift)
		if err != nil {
			return 0, rules.Conflict("Выберите свободного сотрудника на активной смене этого корпуса.")
		}
		if previous != nil {
			if _, err := db.Exec(ctx, "UPDATE assignments SET closed_at=$2,close_reason='REASSIGNED' WHERE id=$1", previous, now); err != nil {
				return 0, err
			}
		}
		id := uuid.New()
		assigned = &id
		if _, err := db.Exec(ctx, `INSERT INTO assignments(id,task_id,building_id,worker_id,shift_id,mode,cycle,assigned_at,respond_by)
   VALUES($1,$2,$3,$4,$5,'MANUAL',$6,$7::timestamptz,$7::timestamptz+interval '120 seconds')`, id, t.ID, t.BuildingID, in.WorkerID, shift, cycle, now); err != nil {
			return 0, dbError(err)
		}
		if _, err := db.Exec(ctx, `INSERT INTO notifications(recipient_id,task_id,assignment_id,type,dedupe_key,created_at)
   VALUES($1,$2,$3,'ASSIGNMENT_OFFERED',$4,$5)`, in.WorkerID, t.ID, id, id.String(), now); err != nil {
			return 0, err
		}
		next, kind = "ASSIGNED", "ASSIGNED"
		if in.Action == "REASSIGN" {
			kind = "REASSIGNED"
		}
	case "REQUEUE", "CANCEL":
		if previous != nil {
			if _, err := db.Exec(ctx, "UPDATE assignments SET closed_at=$2,close_reason=$3 WHERE id=$1", previous, now, in.Action); err != nil {
				return 0, err
			}
		}
		next, kind = "CREATED", "REQUEUED"
		if in.Action == "CANCEL" {
			next, kind = "CANCELLED", "CANCELLED"
		}
		cycle++
	}
	var priority any = in.Priority
	if _, err := db.Exec(ctx, `UPDATE tasks SET status=$2,priority=coalesce($3,priority),version=version+1,cycle=$4,
 retry_from=NULL,attention_reasons=CASE WHEN $5 THEN attention_reasons ELSE '{}'::text[] END,
 cancelled_at=CASE WHEN $2='CANCELLED' THEN $6::timestamptz ELSE NULL END WHERE id=$1`, t.ID, next, priority, cycle, in.Action == "SET_PRIORITY", now); err != nil {
		return 0, dbError(err)
	}
	version++
	_, err := db.Exec(ctx, `INSERT INTO task_events(task_id,kind,occurred_at,task_version,actor_type,actor_id,old_status,new_status,
 assignment_id,previous_assignment_id,reason,details) VALUES($1,$2,$3,$4,'ADMIN',$5,$6,$7,$8,$9,$10,
 jsonb_build_object('old_priority',$11::text,'new_priority',$12::text))`, t.ID, kind, now, version, user.ID, status, next, assigned, previous, in.Reason, t.Priority, in.Priority)
	return version, err
}

func (r *Repository) ActionEventData(ctx context.Context, id uuid.UUID) (map[string]any, error) {
	var raw []byte
	err := r.tx.Executor(ctx).QueryRow(ctx, `SELECT jsonb_build_object('building_id',t.building_id,'cycle',t.cycle,
 'assignment_id',a.id,'worker_id',a.worker_id,'shift_id',a.shift_id,'mode',a.mode,'respond_by',a.respond_by,
 'previous_assignment_id',e.previous_assignment_id,'old_priority',e.details->'old_priority','new_priority',t.priority)
 FROM tasks t JOIN LATERAL(SELECT * FROM task_events WHERE task_id=t.id ORDER BY sequence DESC LIMIT 1)e ON true
 LEFT JOIN assignments a ON a.id=coalesce(e.assignment_id,e.previous_assignment_id) WHERE t.id=$1`, id).Scan(&raw)
	if err != nil {
		return nil, err
	}
	data := map[string]any{}
	err = json.Unmarshal(raw, &data)
	return data, err
}
