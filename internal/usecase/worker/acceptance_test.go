package worker_test

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/ogrock3t/cleaning-operating-system/internal/infra/postgres/transaction"
	"github.com/ogrock3t/cleaning-operating-system/internal/model"
	adminrepo "github.com/ogrock3t/cleaning-operating-system/internal/repository/admin"
	dashboardrepo "github.com/ogrock3t/cleaning-operating-system/internal/repository/dashboard"
	locationrepo "github.com/ogrock3t/cleaning-operating-system/internal/repository/location"
	outboxrepo "github.com/ogrock3t/cleaning-operating-system/internal/repository/outbox"
	reportrepo "github.com/ogrock3t/cleaning-operating-system/internal/repository/report"
	taskrepo "github.com/ogrock3t/cleaning-operating-system/internal/repository/task"
	workerrepo "github.com/ogrock3t/cleaning-operating-system/internal/repository/worker"
	adminusecase "github.com/ogrock3t/cleaning-operating-system/internal/usecase/admin"
	dashboardusecase "github.com/ogrock3t/cleaning-operating-system/internal/usecase/dashboard"
	reportcreate "github.com/ogrock3t/cleaning-operating-system/internal/usecase/report/create"
	"github.com/ogrock3t/cleaning-operating-system/internal/usecase/worker"
)

func TestAcceptanceScenario1ClosingHours(t *testing.T) {
	db := lifecycleDB(t)
	ctx := t.Context()
	tx := transaction.New(db)
	campus := seedLifecycle(t, tx)
	at := time.Date(2026, 12, 3, 17, 58, 0, 0, time.UTC)
	locations := locationrepo.New(tx)
	outbox := outboxrepo.New(tx)
	reports := reportcreate.New(locations, reportrepo.New(tx), taskrepo.New(tx), outbox, tx, func() time.Time { return at })
	workers := worker.New(workerrepo.New(tx), outbox, locations, tx, func() time.Time { return at }, false)
	wet := "WET_FLOOR"
	if _, err := reports.Execute(ctx, campus.closedToken, uuid.New(), &wet, ""); err != nil {
		t.Fatal(err)
	}
	var taskID uuid.UUID
	var deadline time.Time
	if err := db.QueryRow(ctx, "SELECT id,reaction_deadline FROM tasks WHERE building_id=$1", campus.closedBuilding).Scan(&taskID, &deadline); err != nil {
		t.Fatal(err)
	}
	expected := time.Date(2026, 12, 4, 9, 3, 0, 0, time.UTC)
	if !deadline.Equal(expected) {
		t.Fatalf("deadline %v want %v", deadline, expected)
	}
	at = time.Date(2026, 12, 4, 8, 59, 0, 0, time.UTC)
	if err := workers.Maintain(ctx); err != nil {
		t.Fatal(err)
	}
	if count(t, db, "SELECT count(*) FROM notifications WHERE task_id=$1 AND type='TASK_OVERDUE'", taskID) != 0 {
		t.Fatal("overdue while building closed")
	}
	user := model.StaffUser{ID: uuid.New(), Role: "WORKER", BuildingID: &campus.closedBuilding}
	if _, err := db.Exec(ctx, "INSERT INTO users(id,login,name,role,building_id,password_hash)VALUES($1,'closing-worker','Worker','WORKER',$2,'unused')", user.ID, campus.closedBuilding); err != nil {
		t.Fatal(err)
	}
	at = time.Date(2026, 12, 4, 9, 0, 0, 0, time.UTC)
	if _, err := workers.ActOnShift(ctx, user, uuid.Nil, "START"); err != nil {
		t.Fatal(err)
	}
	claimed, err := workers.ClaimTask(ctx, user, taskID)
	if err != nil {
		t.Fatal(err)
	}
	at = expected.Add(time.Minute)
	if err := workers.Maintain(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := workers.ActOnAssignment(ctx, user, claimed.ID, "COMPLETE", nil); err != nil {
		t.Fatal(err)
	}
	if err := workers.Maintain(ctx); err != nil {
		t.Fatal(err)
	}
	if count(t, db, "SELECT count(*) FROM notifications WHERE task_id=$1 AND type='TASK_OVERDUE'", taskID) != 1 || count(t, db, "SELECT count(*) FROM task_events WHERE task_id=$1 AND kind='COMPLETED' AND occurred_at=$2", taskID, at) != 1 {
		t.Fatal("missing completion or duplicate overdue")
	}
}
func TestAcceptanceScenario2DeclineAndPickAgain(t *testing.T) {
	f := reliability(t)
	ctx := t.Context()
	id := f.report(t, f.campus.token)
	first, err := f.workers.ClaimTask(ctx, f.campus.a, id)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.workers.ActOnAssignment(ctx, f.campus.a, first.ID, "DECLINE", nil); err != nil {
		t.Fatal(err)
	}
	queue, err := f.workers.AvailableTasks(ctx, f.campus.b)
	if err != nil || len(queue) != 1 || queue[0].Status != "CREATED" {
		t.Fatalf("declined task not in queue: %+v %v", queue, err)
	}
	if _, err = f.workers.ClaimTask(ctx, f.campus.other, id); !errors.Is(err, worker.ErrNotFound) {
		t.Fatalf("another building took task: %v", err)
	}
	again, err := f.workers.ClaimTask(ctx, f.campus.a, id)
	if err != nil {
		t.Fatal(err)
	}
	if first.ID == again.ID {
		t.Fatal("old assignment reused")
	}
	if _, err = f.workers.ActOnAssignment(ctx, f.campus.a, first.ID, "COMPLETE", nil); !errors.Is(err, worker.ErrStale) {
		t.Fatalf("old assignment completed: %v", err)
	}
	if _, err = f.workers.ClaimTask(ctx, f.campus.b, id); !errors.Is(err, worker.ErrNotFound) {
		t.Fatalf("task has two workers: %v", err)
	}
	if _, err = f.workers.ActOnAssignment(ctx, f.campus.a, again.ID, "COMPLETE", nil); err != nil {
		t.Fatal(err)
	}
	if count(t, f.db, "SELECT count(*) FROM tasks WHERE id=$1 AND status='COMPLETED'", id) != 1 {
		t.Fatal("task not completed")
	}
}
func TestAcceptanceScenario3ShiftEndedAdminRequeue(t *testing.T) {
	f := reliability(t)
	ctx := t.Context()
	id := f.report(t, f.campus.token)
	claimed, err := f.workers.ClaimTask(ctx, f.campus.a, id)
	if err != nil {
		t.Fatal(err)
	}
	current, _, err := f.workers.CurrentAssignment(ctx, f.campus.a.ID)
	if err != nil || current == nil {
		t.Fatalf("assignment missing: %v", err)
	}
	shift, err := f.workers.CurrentShift(ctx, f.campus.a)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.workers.ActOnShift(ctx, f.campus.a, shift.Shift.ID, "END"); err != nil {
		t.Fatal(err)
	}
	admin := adminusecase.New(adminrepo.New(f.tx, "http://localhost:8080"), f.tx, outboxrepo.New(f.tx), func(s string) (string, error) { return s, nil }, time.Now)
	user := model.StaffUser{ID: f.campus.admin, Role: "ADMIN"}
	before, err := admin.Task(ctx, user, id)
	if err != nil {
		t.Fatal(err)
	}
	if before.Status != "ACCEPTED" || len(before.AttentionReasons) != 1 || before.AttentionReasons[0] != "SHIFT_ENDED_WITH_TASK" {
		t.Fatalf("missing attention: %+v", before)
	}
	reason := "Смена закончилась, вернуть свободным сотрудникам"
	after, err := admin.Act(ctx, user, id, model.AdminTaskAction{Action: "REQUEUE", ExpectedVersion: before.Version, Reason: &reason})
	if err != nil {
		t.Fatal(err)
	}
	if after.Status != "CREATED" || after.AssignmentID != nil || len(after.AttentionReasons) != 0 {
		t.Fatalf("not requeued: %+v", after)
	}
	if _, err = f.workers.ActOnAssignment(ctx, f.campus.a, claimed.ID, "COMPLETE", nil); !errors.Is(err, worker.ErrStale) {
		t.Fatalf("old worker action: %v", err)
	}
	next, err := f.workers.ClaimTask(ctx, f.campus.b, id)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.workers.ActOnAssignment(ctx, f.campus.b, next.ID, "COMPLETE", nil); err != nil {
		t.Fatal(err)
	}
	if count(t, f.db, "SELECT count(*) FROM task_events WHERE task_id=$1 AND kind='REQUEUED' AND actor_type='ADMIN' AND actor_id=$2 AND reason=$3", id, user.ID, reason) != 1 {
		t.Fatal("admin reason or actor missing")
	}
	if count(t, f.db, "SELECT count(*) FROM assignments WHERE task_id=$1 AND closed_at IS NOT NULL", id) != 2 {
		t.Fatal("assignment history incomplete")
	}
}
func TestAcceptanceStatisticsByBuildingAndPeriod(t *testing.T) {
	f := reliability(t)
	ctx := t.Context()
	from := time.Date(2026, 12, 6, 21, 0, 0, 0, time.UTC)
	to := from.Add(24 * time.Hour)
	add := func(building uuid.UUID, at time.Time, status string, problems ...string) uuid.UUID {
		t.Helper()
		room, id, qr := uuid.New(), uuid.New(), uuid.New()
		if _, e := f.db.Exec(ctx, "INSERT INTO locations(id,building_id,floor,room)VALUES($1,$2,'1',$3)", room, building, room.String()); e != nil {
			t.Fatal(e)
		}
		if _, e := f.db.Exec(ctx, "INSERT INTO qr_codes(id,location_id,token)VALUES($1,$2,$3)", qr, room, uuid.NewString()[:22]); e != nil {
			t.Fatal(e)
		}
		if _, e := f.db.Exec(ctx, `INSERT INTO tasks(id,location_id,building_id,problem_type,priority,status,created_at,reaction_minutes,reaction_deadline,completed_at,cancelled_at)
   VALUES($1,$2,$3,$4,'STANDARD',$5,$6,30,$6::timestamptz+interval '30 minutes',CASE WHEN $5='COMPLETED' THEN $6::timestamptz+interval '1 minute' END,CASE WHEN $5='CANCELLED' THEN $6::timestamptz+interval '1 minute' END)`, id, room, building, problems[0], status, at); e != nil {
			t.Fatal(e)
		}
		for _, p := range problems {
			if _, e := f.db.Exec(ctx, `INSERT INTO reports(task_id,location_id,qr_code_id,problem_type,idempotency_key,request_fingerprint,created_at)VALUES($1,$2,$3,$4,$5,decode(repeat('00',32),'hex'),$6)`, id, room, qr, p, uuid.New(), at); e != nil {
				t.Fatal(e)
			}
		}
		return id
	}
	before := add(*f.campus.a.BuildingID, from.Add(-time.Second), "COMPLETED", "OTHER")
	add(*f.campus.a.BuildingID, from.Add(time.Hour), "COMPLETED", "WET_FLOOR", "FULL_BIN", "FULL_BIN")
	add(*f.campus.a.BuildingID, from.Add(2*time.Hour), "CREATED", "WET_FLOOR")
	add(*f.campus.a.BuildingID, from.Add(3*time.Hour), "CANCELLED", "OTHER")
	add(*f.campus.a.BuildingID, to, "CREATED", "OTHER")
	add(*f.campus.other.BuildingID, from.Add(time.Hour), "CREATED", "OTHER")
	// A new report on an older task counts as an incoming report, not a new task.
	if _, e := f.db.Exec(ctx, `INSERT INTO reports(task_id,location_id,qr_code_id,problem_type,idempotency_key,request_fingerprint,created_at)
 SELECT t.id,t.location_id,q.id,'OTHER',$2,decode(repeat('00',32),'hex'),$3 FROM tasks t JOIN qr_codes q ON q.location_id=t.location_id WHERE t.id=$1`, before, uuid.New(), from.Add(4*time.Hour)); e != nil {
		t.Fatal(e)
	}
	repo := dashboardrepo.New(f.tx)
	overview, err := repo.Overview(ctx, from, to, f.campus.a.BuildingID)
	if err != nil {
		t.Fatal(err)
	}
	s := overview.Statistics
	if s.Total != 2 || s.Completed != 1 || s.Active != 1 || s.Reports != 6 || len(s.Days) != 1 || s.Days[0].Count != 2 || s.Days[0].Date != "2026-12-07" {
		t.Fatalf("scoped statistics: %+v", s)
	}
	types := map[string]int{}
	for _, p := range s.Problems {
		types[p.Type] = p.Count
	}
	if types["WET_FLOOR"] != 2 || types["FULL_BIN"] != 1 || len(types) != 2 {
		t.Fatalf("type deduplication: %+v", types)
	}
	global, err := repo.Overview(ctx, from, to, nil)
	if err != nil {
		t.Fatal(err)
	}
	if global.Statistics.Total != 3 || global.Statistics.Reports != 7 {
		t.Fatalf("global statistics: %+v", global.Statistics)
	}
	usecase, err := dashboardusecase.New(repo, func() time.Time { return from.Add(12 * time.Hour) })
	if err != nil {
		t.Fatal(err)
	}
	today, err := usecase.Overview(ctx, 1, f.campus.a.BuildingID)
	if err != nil || today.Statistics.Total != 2 {
		t.Fatalf("today in Moscow: %+v %v", today, err)
	}
	empty, err := repo.Overview(ctx, to.Add(24*time.Hour), to.Add(48*time.Hour), f.campus.a.BuildingID)
	if err != nil || empty.Statistics.Total != 0 || empty.Statistics.Reports != 0 || len(empty.Statistics.Problems) != 0 || len(empty.Statistics.Days) != 1 {
		t.Fatalf("empty period: %+v %v", empty, err)
	}
}
