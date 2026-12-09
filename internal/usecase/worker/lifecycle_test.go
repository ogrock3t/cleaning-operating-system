package worker_test

import (
	"context"
	"errors"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ogrock3t/cleaning-operating-system/internal/domain/demo"
	"github.com/ogrock3t/cleaning-operating-system/internal/domain/task"
	"github.com/ogrock3t/cleaning-operating-system/internal/infra/postgres"
	"github.com/ogrock3t/cleaning-operating-system/internal/infra/postgres/transaction"
	"github.com/ogrock3t/cleaning-operating-system/internal/model"
	bootstraprepo "github.com/ogrock3t/cleaning-operating-system/internal/repository/bootstrap"
	dashboardrepo "github.com/ogrock3t/cleaning-operating-system/internal/repository/dashboard"
	locationrepo "github.com/ogrock3t/cleaning-operating-system/internal/repository/location"
	outboxrepo "github.com/ogrock3t/cleaning-operating-system/internal/repository/outbox"
	reportrepo "github.com/ogrock3t/cleaning-operating-system/internal/repository/report"
	taskrepo "github.com/ogrock3t/cleaning-operating-system/internal/repository/task"
	workerrepo "github.com/ogrock3t/cleaning-operating-system/internal/repository/worker"
	reportcreate "github.com/ogrock3t/cleaning-operating-system/internal/usecase/report/create"
	"github.com/ogrock3t/cleaning-operating-system/internal/usecase/worker"
	"github.com/ogrock3t/cleaning-operating-system/migrations"
)

func TestAssignmentLifecycle(t *testing.T) {
	db := lifecycleDB(t)
	ctx := t.Context()
	now := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	tx := transaction.New(db)
	repository := workerrepo.New(tx)
	locations := locationrepo.New(tx)
	outbox := outboxrepo.New(tx)
	service := worker.New(repository, outbox, locations, tx, func() time.Time { return now }, false)
	reports := reportcreate.New(locations, reportrepo.New(tx), taskrepo.New(tx), outbox, tx, func() time.Time { return now })
	campus := seedLifecycle(t, tx)

	sweep := func() {
		t.Helper()
		if err := service.Sweep(ctx); err != nil {
			t.Fatal(err)
		}
	}
	current := func(user model.StaffUser) *model.Assignment {
		t.Helper()
		value, _, err := service.CurrentAssignment(ctx, user.ID)
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
	expectOffer := func(user model.StaffUser, cycle int) model.Assignment {
		t.Helper()
		value := current(user)
		if value == nil || value.Cycle != cycle || value.Status != "ASSIGNED" {
			t.Fatalf("worker %s: expected offer in cycle %d, got %+v", user.Login, cycle, value)
		}
		return *value
	}
	assign := func(user model.StaffUser, id uuid.UUID, action string, reason *string, want error) {
		t.Helper()
		_, err := service.ActOnAssignment(ctx, user, id, action, reason)
		if !errors.Is(err, want) {
			t.Fatalf("%s: got %v, want %v", action, err, want)
		}
	}
	inboxCount := func(kind string, taskID uuid.UUID) int {
		t.Helper()
		inbox, err := service.Notifications(ctx, campus.admin, false, 0, 100)
		if err != nil {
			t.Fatal(err)
		}
		var count int
		for _, item := range inbox.Items {
			if item.Type == kind && item.TaskID == taskID {
				count++
			}
		}
		return count
	}
	report := func(token, problem string) {
		t.Helper()
		if _, err := reports.Execute(ctx, token, uuid.New(), &problem, ""); err != nil {
			t.Fatal(err)
		}
	}

	report(campus.token, "FULL_BIN")
	sweep()
	first := expectOffer(campus.a, 1)
	now = first.RespondBy
	assign(campus.a, first.ID, "ACCEPT", nil, worker.ErrExpired)
	sweep()
	second := expectOffer(campus.b, 1)
	if first.TaskID != second.TaskID || current(campus.other) != nil {
		t.Fatal("wrong task or building")
	}
	assign(campus.a, first.ID, "ACCEPT", nil, worker.ErrStale)
	reason := "Нужен инвентарь"
	assign(campus.b, second.ID, "COMPLETE", nil, task.ErrTransition)
	assign(campus.b, second.ID, "DECLINE", nil, task.ErrTransition)
	assign(campus.b, second.ID, "ACCEPT", nil, nil)
	assign(campus.b, second.ID, "DECLINE", nil, nil)
	sweep()
	sweep()
	if inboxCount("CANDIDATES_EXHAUSTED", second.TaskID) != 1 {
		t.Fatal("expected one notice for cycle one")
	}

	now = now.Add(119 * time.Second)
	sweep()
	if current(campus.a) != nil || current(campus.b) != nil {
		t.Fatal("reoffered before the retry window")
	}
	cShift, err := service.CurrentShift(ctx, campus.c)
	if err != nil {
		t.Fatal(err)
	}
	setCAvailable := func(available bool) {
		t.Helper()
		if _, err := service.Availability(ctx, campus.c, cShift.Shift.ID, available); err != nil {
			t.Fatal(err)
		}
	}
	setCAvailable(true)
	sweep()
	untried := expectOffer(campus.c, 1)
	if untried.TaskID != first.TaskID {
		t.Fatal("a newly eligible candidate did not get the task during the pause")
	}
	assign(campus.c, untried.ID, "ACCEPT", nil, nil)
	assign(campus.c, untried.ID, "DECLINE", nil, nil)
	setCAvailable(false)
	sweep()
	if inboxCount("CANDIDATES_EXHAUSTED", first.TaskID) != 1 {
		t.Fatal("reported exhaustion twice in one cycle")
	}
	now = now.Add(time.Second)
	sweep()
	next := expectOffer(campus.a, 2)
	if next.TaskID != first.TaskID {
		t.Fatal("cycle changed the task")
	}
	assign(campus.a, next.ID, "ACCEPT", nil, nil)
	assign(campus.a, next.ID, "REPORT_ISSUE", &reason, nil)
	if task := current(campus.a); task == nil || task.Status != "ACCEPTED" {
		t.Fatal("reporting an issue changed the task status")
	}
	if inboxCount("WORKER_ISSUE", next.TaskID) != 1 {
		t.Fatal("expected one worker issue")
	}
	inbox, err := service.Notifications(ctx, campus.admin, false, 0, 100)
	if err != nil || inbox.Items[0].Reason == nil || *inbox.Items[0].Reason != reason {
		t.Fatalf("reason missing in admin inbox: %+v, %v", inbox, err)
	}

	// An unanswered offer is returned to the queue when its worker ends the shift.
	report(campus.secondToken, "OTHER")
	sweep()
	beforeEnd := expectOffer(campus.b, 1)
	if _, err := service.ActOnShift(ctx, campus.b, beforeEnd.ShiftID, "END"); err != nil {
		t.Fatal(err)
	}
	assign(campus.b, beforeEnd.ID, "ACCEPT", nil, worker.ErrStale)
	if _, err := service.ActOnShift(ctx, campus.a, next.ShiftID, "END"); err != nil {
		t.Fatal(err)
	}
	if inboxCount("SHIFT_ENDED_WITH_TASK", next.TaskID) != 1 {
		t.Fatal("expected a shift-end notice for accepted task")
	}

	setCAvailable(true)
	sweep()
	boundary := expectOffer(campus.c, 1)
	now = now.Add(5 * time.Second)
	if _, err := db.Exec(ctx, "UPDATE shifts SET ends_at=$1 WHERE id=$2", now, boundary.ShiftID); err != nil {
		t.Fatal(err)
	}
	sweep()
	if current(campus.c) != nil {
		t.Fatal("an offer remained open after the scheduled shift boundary")
	}
	assign(campus.c, boundary.ID, "ACCEPT", nil, worker.ErrStale)

	if _, err := db.Exec(ctx, `INSERT INTO shifts(user_id,building_id,starts_at,ends_at,started_at,status,available)
		VALUES($1,$2,$3,$4,$3,'ACTIVE',true)`, campus.c.ID, *campus.c.BuildingID, now, now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	sweep()
	expiring := expectOffer(campus.c, 1)
	now = expiring.RespondBy
	if err := service.Maintain(ctx); err != nil {
		t.Fatal(err)
	}
	if current(campus.c) != nil {
		t.Fatal("manual mode must clear expired offers without assigning the next task")
	}
	claimed, err := service.ClaimTask(ctx, campus.c, boundary.TaskID)
	if err != nil || claimed.Status != "ACCEPTED" {
		t.Fatalf("claim from queue: result=%+v, error=%v", claimed, err)
	}
	assign(campus.c, claimed.ID, "DECLINE", nil, nil)
	visible, err := service.AvailableTasks(ctx, campus.c)
	if err != nil || !slices.ContainsFunc(visible, func(item model.AvailableTask) bool { return item.ID == boundary.TaskID }) {
		t.Fatalf("declined task missing from queue: %v", err)
	}
	completed, err := service.ClaimTask(ctx, campus.c, boundary.TaskID)
	if err != nil || completed.Status != "ACCEPTED" || completed.ID == claimed.ID {
		t.Fatalf("claim again: result=%+v, error=%v", completed, err)
	}
	assign(campus.c, completed.ID, "COMPLETE", nil, nil)
	assign(campus.c, completed.ID, "COMPLETE", nil, worker.ErrStale)
	var status string
	var startedAt, completedAt *time.Time
	err = db.QueryRow(ctx, "SELECT status,first_started_at,completed_at FROM tasks WHERE id=$1", boundary.TaskID).
		Scan(&status, &startedAt, &completedAt)
	if err != nil || status != "COMPLETED" || startedAt != nil || completedAt == nil || !completedAt.Equal(now) {
		t.Fatalf("direct completion: status=%q, started=%v, completed=%v, error=%v", status, startedAt, completedAt, err)
	}

	now = time.Date(2026, 12, 3, 17, 58, 0, 0, time.UTC)
	report(campus.closedToken, "WET_FLOOR")
	var taskID uuid.UUID
	var deadline time.Time
	err = db.QueryRow(ctx, "SELECT id,reaction_deadline FROM tasks WHERE building_id=$1", campus.closedBuilding).Scan(&taskID, &deadline)
	if err != nil {
		t.Fatal(err)
	}
	expected := time.Date(2026, 12, 4, 9, 3, 0, 0, time.UTC)
	if !deadline.Equal(expected) {
		t.Fatalf("deadline: got %s want %s", deadline, expected)
	}
	now = expected.Add(-time.Second)
	sweep()
	if inboxCount("TASK_OVERDUE", taskID) != 0 {
		t.Fatal("overdue notification sent early")
	}
	now = expected.Add(time.Second)
	sweep()
	sweep()
	if inboxCount("TASK_OVERDUE", boundary.TaskID) != 0 {
		t.Fatal("a task completed in time was marked overdue")
	}
	if inboxCount("TASK_OVERDUE", taskID) != 1 {
		t.Fatal("expected one overdue notification even with no workers on shift")
	}
	var recorded *time.Time
	if err := db.QueryRow(ctx, "SELECT overdue_at FROM tasks WHERE id=$1", taskID).Scan(&recorded); err != nil || recorded == nil || !recorded.Equal(expected) {
		t.Fatalf("expected persisted deadline, got %v, %v", recorded, err)
	}
}

type lifecycleCampus struct {
	admin, closedBuilding           uuid.UUID
	a, b, c, other                  model.StaffUser
	token, secondToken, closedToken string
}

func seedLifecycle(t *testing.T, tx *transaction.Manager) lifecycleCampus {
	t.Helper()
	c := lifecycleCampus{
		admin: uuid.New(), closedBuilding: uuid.New(),
		token: "testqr111111111111111Q", secondToken: "testqr333333333333333Q", closedToken: "testqr222222222222222g",
	}
	a, b := uuid.New(), uuid.New()
	c.a = model.StaffUser{ID: uuid.MustParse("10000000-0000-4000-8000-000000000001"), Login: "worker-a", BuildingID: &a}
	c.b = model.StaffUser{ID: uuid.MustParse("10000000-0000-4000-8000-000000000002"), Login: "worker-b", BuildingID: &a}
	c.c = model.StaffUser{ID: uuid.New(), Login: "worker-c", BuildingID: &a}
	c.other = model.StaffUser{ID: uuid.New(), Login: "worker-other", BuildingID: &b}
	err := tx.WithinTransaction(t.Context(), func(ctx context.Context) error {
		exec := func(sql string, args ...any) {
			t.Helper()
			if _, err := tx.Executor(ctx).Exec(ctx, sql, args...); err != nil {
				t.Fatal(err)
			}
		}
		for _, building := range []uuid.UUID{a, b, c.closedBuilding} {
			exec("INSERT INTO buildings(id,name,time_zone) VALUES($1,'Корпус','UTC')", building)
			exec("INSERT INTO building_hours SELECT $1,d,540,1080 FROM generate_series(1,7) AS d", building)
		}
		exec("INSERT INTO users(id,login,name,role,password_hash) VALUES($1,'admin','Admin','ADMIN','unused')", c.admin)
		for _, user := range []model.StaffUser{c.a, c.b, c.c, c.other} {
			exec("INSERT INTO users(id,login,name,building_id,role,password_hash) VALUES($1,$2,$2,$3,'WORKER','unused')", user.ID, user.Login, *user.BuildingID)
			exec(`INSERT INTO shifts(user_id,building_id,starts_at,ends_at,started_at,status,available)
				VALUES($1,$2,'2026-12-03T09:00:00Z','2026-12-03T18:00:00Z','2026-12-03T09:00:00Z','ACTIVE',$3)`, user.ID, *user.BuildingID, user.ID != c.c.ID)
		}
		for building, token := range map[uuid.UUID]string{a: c.token, c.closedBuilding: c.closedToken} {
			room := uuid.New()
			exec("INSERT INTO locations(id,building_id,floor,room) VALUES($1,$2,'1','101')", room, building)
			exec("INSERT INTO qr_codes(location_id,token) VALUES($1,$2)", room, token)
		}
		room := uuid.New()
		exec("INSERT INTO locations(id,building_id,floor,room) VALUES($1,$2,'1','102')", room, a)
		exec("INSERT INTO qr_codes(location_id,token) VALUES($1,$2)", room, c.secondToken)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func lifecycleDB(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("CLEANOPS_TEST_DB_URL")
	if dsn == "" {
		t.Skip("set CLEANOPS_TEST_DB_URL to run the PostgreSQL lifecycle test")
	}
	ctx := t.Context()
	base, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(base.Close)
	schema := pgx.Identifier{"lifecycle_" + strings.ReplaceAll(uuid.NewString(), "-", "")}.Sanitize()
	if _, err := base.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := base.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Error(err)
		}
	})
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	query := u.Query()
	query.Set("search_path", schema+",public")
	u.RawQuery = query.Encode()
	if err := postgres.Migrate(u.String()); err != nil {
		t.Fatal(err)
	}
	db, err := pgxpool.New(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	return db
}

func TestWorkerSeesAllActiveReports(t *testing.T) {
	db := lifecycleDB(t)
	ctx := t.Context()
	tx := transaction.New(db)
	campus := seedLifecycle(t, tx)
	repo := workerrepo.New(tx)
	locations := locationrepo.New(tx)
	outbox := outboxrepo.New(tx)
	at := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	reports := reportcreate.New(locations, reportrepo.New(tx), taskrepo.New(tx), outbox, tx, func() time.Time { return at })
	service := worker.New(repo, outbox, locations, tx, func() time.Time { return at }, false)

	for _, comment := range []string{"", "4", "444"} {
		if _, err := reports.Execute(ctx, campus.token, uuid.New(), nil, comment); err != nil {
			t.Fatal(err)
		}
		at = at.Add(time.Second)
	}
	for i := 0; i < 24; i++ {
		room := uuid.New()
		if _, err := db.Exec(ctx, "INSERT INTO locations(id,building_id,floor,room) VALUES($1,$2,'1',$3)", room, *campus.a.BuildingID, room.String()); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(ctx, `INSERT INTO tasks(location_id,building_id,problem_type,priority,reaction_minutes,reaction_deadline)
			VALUES($1,$2,'UNSPECIFIED','STANDARD',30,now()+interval '30 minutes')`, room, *campus.a.BuildingID); err != nil {
			t.Fatal(err)
		}
	}
	items, err := service.AvailableTasks(ctx, campus.a)
	if err != nil || len(items) <= 20 {
		t.Fatalf("all active tasks missing: %d, %v", len(items), err)
	}
	var merged model.AvailableTask
	for _, item := range items {
		if item.Comment != nil && *item.Comment == "4\n\n444" {
			merged = item
		}
	}
	if merged.ID == uuid.Nil {
		t.Fatal("merged comments are missing")
	}
	claimed, err := service.ClaimTask(ctx, campus.a, merged.ID)
	if err != nil {
		t.Fatal(err)
	}
	items, err = service.AvailableTasks(ctx, campus.b)
	if err != nil || !slices.ContainsFunc(items, func(item model.AvailableTask) bool { return item.ID == merged.ID && item.Status == "ACCEPTED" }) {
		t.Fatalf("accepted task missing for other worker: %v", err)
	}
	current, _, err := service.CurrentAssignment(ctx, campus.a.ID)
	if err != nil || current == nil || current.Comment == nil || *current.Comment != "4\n\n444" {
		t.Fatal("comments missing from current assignment")
	}
	if _, err := service.ActOnAssignment(ctx, campus.a, claimed.ID, "COMPLETE", nil); err != nil {
		t.Fatal(err)
	}
	items, err = service.AvailableTasks(ctx, campus.a)
	if err != nil || slices.ContainsFunc(items, func(item model.AvailableTask) bool { return item.ID == merged.ID }) {
		t.Fatal("completed task remains active")
	}
	other, err := service.AvailableTasks(ctx, campus.other)
	if err != nil || len(other) != 0 {
		t.Fatal("tasks leaked across buildings")
	}
}

func TestRoomGroupsAllProblems(t *testing.T) {
	db := lifecycleDB(t)
	ctx := t.Context()
	tx := transaction.New(db)
	campus := seedLifecycle(t, tx)
	repo := workerrepo.New(tx)
	locations := locationrepo.New(tx)
	outbox := outboxrepo.New(tx)
	at := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	reports := reportcreate.New(locations, reportrepo.New(tx), taskrepo.New(tx), outbox, tx, func() time.Time { return at })
	service := worker.New(repo, outbox, locations, tx, func() time.Time { return at }, false)
	add := func(problem *string, comment string) {
		t.Helper()
		key := uuid.New()
		first, err := reports.Execute(ctx, campus.token, key, problem, comment)
		if err != nil {
			t.Fatal(err)
		}
		replay, err := reports.Execute(ctx, campus.token, key, problem, comment)
		if err != nil || !replay.Replayed || replay.Receipt.ID != first.Receipt.ID {
			t.Fatalf("replay: %+v, %v", replay, err)
		}
		at = at.Add(time.Second)
	}
	add(nil, "4")
	paper, bin, wet := "MISSING_SUPPLIES", "FULL_BIN", "WET_FLOOR"
	add(&paper, "555")
	add(&bin, "444")
	add(&paper, "555") // Identical comments from separate submissions must both survive.
	items, err := service.AvailableTasks(ctx, campus.a)
	if err != nil || len(items) != 1 {
		t.Fatalf("expected one room task: %+v, %v", items, err)
	}
	id := items[0].ID
	claim, err := service.ClaimTask(ctx, campus.a, id)
	if err != nil {
		t.Fatal(err)
	}
	add(&wet, "Мокро у входа") // New reports also enrich an accepted task.
	current, _, err := service.CurrentAssignment(ctx, campus.a.ID)
	expectedTypes := []string{paper, bin, wet}
	expectedComments := "4\n\n555\n\n444\n\n555\n\nМокро у входа"
	if err != nil || current == nil || current.TaskID != id || current.ID != claim.ID || current.Version != claim.Version ||
		!slices.Equal(current.Problems, expectedTypes) || current.Comment == nil || *current.Comment != expectedComments || current.Priority != "CRITICAL" {
		t.Fatalf("grouped current assignment: %+v, %v", current, err)
	}
	dashboard := dashboardrepo.New(tx)
	page, err := dashboard.Dashboard(ctx, model.DashboardFilter{Status: "all", ProblemType: bin, Limit: 100})
	if err != nil || len(page.Items) != 1 || page.Items[0].Reports != 5 || !slices.Equal(page.Items[0].Problems, expectedTypes) || page.Items[0].Comment == nil || *page.Items[0].Comment != expectedComments {
		t.Fatalf("grouped dashboard/filter: %+v, %v", page, err)
	}
	overview, err := dashboard.Overview(ctx, at.Add(-time.Hour), at.Add(time.Hour), nil)
	if err != nil || overview.Statistics.Total != 1 || len(overview.Statistics.Problems) != 3 {
		t.Fatalf("grouped statistics: %+v, %v", overview.Statistics, err)
	}
	if _, err := service.ActOnAssignment(ctx, campus.a, claim.ID, "COMPLETE", nil); err != nil {
		t.Fatal(err)
	}
	add(&paper, "Новая уборка")
	items, err = service.AvailableTasks(ctx, campus.a)
	if err != nil || len(items) != 1 || items[0].ID == id || items[0].Comment == nil || *items[0].Comment != "Новая уборка" {
		t.Fatalf("new task after completion: %+v, %v", items, err)
	}
}

func TestMergeLegacyRoomTasks(t *testing.T) {
	db := lifecycleDB(t)
	ctx := t.Context()
	down, err := migrations.Files.ReadFile("000005_tasks_per_location.down.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(ctx, string(down)); err != nil {
		t.Fatal(err)
	}
	tx := transaction.New(db)
	campus := seedLifecycle(t, tx)
	var room, qr uuid.UUID
	if err := db.QueryRow(ctx, "SELECT location_id,id FROM qr_codes WHERE token=$1", campus.token).Scan(&room, &qr); err != nil {
		t.Fatal(err)
	}
	ids := []uuid.UUID{uuid.New(), uuid.New()}
	for i, problem := range []string{"UNSPECIFIED", "MISSING_SUPPLIES"} {
		status := "CREATED"
		if i == 1 {
			status = "ACCEPTED"
		}
		_, err := db.Exec(ctx, `INSERT INTO tasks(id,location_id,building_id,problem_type,priority,status,reaction_minutes,reaction_deadline)
   VALUES($1,$2,$3,$4,'MEDIUM',$5,20,now()+interval '20 minutes')`, ids[i], room, *campus.a.BuildingID, problem, status)
		if err != nil {
			t.Fatal(err)
		}
		_, err = db.Exec(ctx, `INSERT INTO reports(task_id,location_id,qr_code_id,problem_type,comment,idempotency_key,request_fingerprint)
   VALUES($1,$2,$3,$4,$5,$6,decode(repeat('00',32),'hex'))`, ids[i], room, qr, problem, []string{"444", "555"}[i], uuid.New())
		if err != nil {
			t.Fatal(err)
		}
		_, err = db.Exec(ctx, `INSERT INTO assignments(task_id,building_id,worker_id,shift_id,mode,cycle,assigned_at,respond_by,accepted_at)
   SELECT $1,$2,$3,id,'MANUAL',1,now(),now()+interval '120 seconds',CASE WHEN $4 THEN now() END FROM shifts WHERE user_id=$3`, ids[i], *campus.a.BuildingID, []uuid.UUID{campus.b.ID, campus.a.ID}[i], i == 1)
		if err != nil {
			t.Fatal(err)
		}
	}
	up, err := migrations.Files.ReadFile("000005_tasks_per_location.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(ctx, string(up)); err != nil {
		t.Fatal(err)
	}
	repo := workerrepo.New(tx)
	items, err := repo.AvailableTasksForWorker(ctx, campus.a.ID, *campus.a.BuildingID)
	if err != nil || len(items) != 1 || items[0].ID != ids[1] || !slices.Equal(items[0].Problems, []string{"MISSING_SUPPLIES"}) || items[0].Comment == nil || *items[0].Comment != "444\n\n555" {
		t.Fatalf("legacy merge: %+v, %v", items, err)
	}
	current, err := repo.CurrentAssignment(ctx, campus.a.ID)
	if err != nil || current == nil || current.TaskID != ids[1] {
		t.Fatalf("accepted assignment lost: %+v, %v", current, err)
	}
	released, err := repo.CurrentAssignment(ctx, campus.b.ID)
	if err != nil || released != nil {
		t.Fatalf("duplicate assignment remains: %+v, %v", released, err)
	}
	var status string
	var count int
	if err := db.QueryRow(ctx, "SELECT status,(SELECT count(*) FROM task_events WHERE task_id=$1 AND kind='MERGED') FROM tasks WHERE id=$1", ids[0]).Scan(&status, &count); err != nil || status != "CANCELLED" || count != 1 {
		t.Fatalf("merge audit: %s %d %v", status, count, err)
	}
}

func TestCampusFixturesAndScope(t *testing.T) {
	db := lifecycleDB(t)
	ctx := t.Context()
	tx := transaction.New(db)
	bootstrap := bootstraprepo.New(tx)
	now := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	// Repeated bootstrap must preserve QR links and avoid duplicate staff or rooms.
	for i := 0; i < 2; i++ {
		if err := tx.WithinTransaction(ctx, func(ctx context.Context) error {
			return bootstrap.EnsureDemo(ctx, "cleaner-hash", "admin-hash", true, now, now.Add(time.Hour))
		}); err != nil {
			t.Fatal(err)
		}
	}
	repo := workerrepo.New(tx)
	locations := locationrepo.New(tx)
	outbox := outboxrepo.New(tx)
	reports := reportcreate.New(locations, reportrepo.New(tx), taskrepo.New(tx), outbox, tx, func() time.Time { return now })
	service := worker.New(repo, outbox, locations, tx, func() time.Time { return now }, true)
	dashboard := dashboardrepo.New(tx)
	for _, campus := range demo.Campuses() {
		buildingID := demo.ID(1, campus.Index)
		for _, room := range campus.Restrooms {
			if _, err := reports.Execute(ctx, room.Token, uuid.New(), nil, room.Name); err != nil {
				t.Fatal(err)
			}
		}
		for _, cleaner := range campus.Cleaners {
			user := model.StaffUser{ID: demo.ID(3, cleaner.Index), BuildingID: &buildingID, Role: "WORKER"}
			current, err := service.CurrentShift(ctx, user)
			if err != nil || !current.CanStart {
				t.Fatalf("cleaner cannot start: %+v %v", current, err)
			}
			if _, err := service.ActOnShift(ctx, user, uuid.Nil, "START"); err != nil {
				t.Fatal(err)
			}
			queue, err := service.AvailableTasks(ctx, user)
			if err != nil || len(queue) != 2 {
				t.Fatalf("campus queue: %+v %v", queue, err)
			}
			for _, item := range queue {
				if item.Location.BuildingID != buildingID {
					t.Fatal("another campus task leaked")
				}
			}
		}
	}
	for _, campus := range demo.Campuses() {
		buildingID := demo.ID(1, campus.Index)
		view, err := dashboard.Overview(ctx, now.Add(-time.Hour), now.Add(time.Hour), &buildingID)
		if err != nil || len(view.Buildings) != 1 || view.Buildings[0].ID != buildingID || len(view.Staff) != 2 || view.Statistics.Total != 2 {
			t.Fatalf("scoped overview: %+v %v", view, err)
		}
		for _, room := range view.Rooms {
			if room.BuildingID != buildingID {
				t.Fatal("another campus room leaked")
			}
		}
		for _, user := range view.Staff {
			if user.BuildingID != buildingID {
				t.Fatal("another campus cleaner leaked")
			}
		}
		items, err := dashboard.Dashboard(ctx, model.DashboardFilter{Status: "active", BuildingID: &buildingID, Limit: 100})
		if err != nil || len(items.Items) != 2 {
			t.Fatalf("scoped tasks: %+v %v", items, err)
		}
		var adminID uuid.UUID
		var role string
		if err := db.QueryRow(ctx, "SELECT id,role FROM users WHERE login=$1 AND building_id=$2", campus.AdminLogin, buildingID).Scan(&adminID, &role); err != nil || role != "ADMIN" {
			t.Fatalf("building admin missing: %s %v", role, err)
		}
		var taskID uuid.UUID
		if err := db.QueryRow(ctx, "SELECT id FROM tasks WHERE building_id=$1 LIMIT 1", buildingID).Scan(&taskID); err != nil {
			t.Fatal(err)
		}
		if err := repo.NotifyAdmins(ctx, taskID, nil, "TASK_OVERDUE", uuid.NewString(), now); err != nil {
			t.Fatal(err)
		}
		var leaked int
		if err := db.QueryRow(ctx, "SELECT count(*) FROM notifications n JOIN users u ON u.id=n.recipient_id WHERE n.task_id=$1 AND u.building_id<>$2", taskID, buildingID).Scan(&leaked); err != nil || leaked != 0 {
			t.Fatalf("notification leaked to another campus: %d %v", leaked, err)
		}
	}
}
