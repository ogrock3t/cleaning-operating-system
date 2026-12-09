package worker_test

import (
	"encoding/json"
	"errors"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	rules "github.com/ogrock3t/cleaning-operating-system/internal/domain/admin"
	adminhttp "github.com/ogrock3t/cleaning-operating-system/internal/http/admin"
	sessionhttp "github.com/ogrock3t/cleaning-operating-system/internal/http/session"
	"github.com/ogrock3t/cleaning-operating-system/internal/infra/postgres/transaction"
	"github.com/ogrock3t/cleaning-operating-system/internal/model"
	adminrepo "github.com/ogrock3t/cleaning-operating-system/internal/repository/admin"
	dashboardrepo "github.com/ogrock3t/cleaning-operating-system/internal/repository/dashboard"
	locationrepo "github.com/ogrock3t/cleaning-operating-system/internal/repository/location"
	outboxrepo "github.com/ogrock3t/cleaning-operating-system/internal/repository/outbox"
	reportrepo "github.com/ogrock3t/cleaning-operating-system/internal/repository/report"
	sessionrepo "github.com/ogrock3t/cleaning-operating-system/internal/repository/session"
	taskrepo "github.com/ogrock3t/cleaning-operating-system/internal/repository/task"
	workerrepo "github.com/ogrock3t/cleaning-operating-system/internal/repository/worker"
	adminusecase "github.com/ogrock3t/cleaning-operating-system/internal/usecase/admin"
	reportcreate "github.com/ogrock3t/cleaning-operating-system/internal/usecase/report/create"
	sessionusecase "github.com/ogrock3t/cleaning-operating-system/internal/usecase/session"
	"github.com/ogrock3t/cleaning-operating-system/internal/usecase/worker"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestAdministratorManagement(t *testing.T) {
	db := lifecycleDB(t)
	ctx := t.Context()
	tx := transaction.New(db)
	campus := seedLifecycle(t, tx)
	at := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	repo := adminrepo.New(tx, "http://localhost:8080")
	outbox := outboxrepo.New(tx)
	service := adminusecase.New(repo, tx, outbox, func(s string) (string, error) { return s, nil }, func() time.Time { return at })
	global := model.StaffUser{ID: campus.admin, Role: "ADMIN"}
	scoped := model.StaffUser{ID: uuid.New(), Role: "ADMIN", BuildingID: campus.a.BuildingID}
	if _, err := db.Exec(ctx, "INSERT INTO users(id,login,name,role,building_id,password_hash) VALUES($1,'scoped','Scoped','ADMIN',$2,'unused')", scoped.ID, scoped.BuildingID); err != nil {
		t.Fatal(err)
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	expect := func(err, want error) {
		t.Helper()
		if !errors.Is(err, want) {
			t.Fatalf("got %v, want %v", err, want)
		}
	}
	f := model.AdminFilter{Limit: 100}
	building := model.BuildingInput{Name: "Новый корпус", TimeZone: "Europe/Moscow", Hours: []model.AdminHours{{Weekday: 1, Opens: "09:00", Closes: "18:00"}}}
	expect(service.SaveBuilding(ctx, scoped, uuid.Nil, building), rules.ErrForbidden)
	must(service.SaveBuilding(ctx, global, uuid.Nil, building))
	buildings, err := service.Buildings(ctx, global, f)
	must(err)
	var created uuid.UUID
	for _, b := range buildings.Items {
		if b.Name == building.Name {
			created = b.ID
		}
	}
	if created == uuid.Nil {
		t.Fatal("building missing")
	}
	building.Name = "Корпус обновлён"
	must(service.SaveBuilding(ctx, global, created, building))
	building.Hours = append(building.Hours, building.Hours[0])
	expect(service.SaveBuilding(ctx, global, created, building), rules.ErrInvalid)
	must(service.SaveLocation(ctx, scoped, uuid.Nil, model.LocationInput{BuildingID: *campus.a.BuildingID, Floor: "2", Room: "Туалет тест"}))
	rooms, err := service.Locations(ctx, scoped, f)
	must(err)
	var room uuid.UUID
	for _, r := range rooms.Items {
		if r.Address.Room == "Туалет тест" {
			room = r.Address.ID
		}
	}
	if room == uuid.Nil {
		t.Fatal("room missing")
	}
	token, err := service.QR(ctx, scoped, room)
	must(err)
	must(service.RotateQR(ctx, scoped, room))
	next, err := service.QR(ctx, scoped, room)
	must(err)
	if token == next {
		t.Fatal("QR not rotated")
	}
	locations := locationrepo.New(tx)
	if _, err := locations.LockCurrentQR(ctx, token); err == nil {
		t.Fatal("old QR still active")
	}
	must(service.SaveLocation(ctx, scoped, room, model.LocationInput{Floor: "3", Room: "Туалет обновлён"}))
	reports := reportcreate.New(locations, reportrepo.New(tx), taskrepo.New(tx), outbox, tx, func() time.Time { return at })
	if _, err := reports.Execute(ctx, next, uuid.New(), nil, "Нужно убрать"); err != nil {
		t.Fatal(err)
	}
	var taskID uuid.UUID
	must(db.QueryRow(ctx, "SELECT id FROM tasks WHERE location_id=$1", room).Scan(&taskID))
	other := model.StaffUser{ID: uuid.New(), Role: "ADMIN", BuildingID: campus.other.BuildingID}
	_, err = service.Task(ctx, other, taskID)
	expect(err, rules.ErrForbidden)
	expect(service.RotateQR(ctx, other, room), rules.ErrForbidden)
	wrongRole := model.UserInput{Login: "attack@test.ru", Name: "Неверная роль", Password: "test1234", Role: "ADMIN", BuildingID: scoped.BuildingID, Active: true}
	expect(service.SaveUser(ctx, scoped, uuid.Nil, wrongRole), rules.ErrForbidden)
	action := func(kind string, workerID *uuid.UUID, reason *string, priority *string) model.AdminTask {
		t.Helper()
		before, e := service.Task(ctx, scoped, taskID)
		must(e)
		result, e := service.Act(ctx, scoped, taskID, model.AdminTaskAction{Action: kind, ExpectedVersion: before.Version, WorkerID: workerID, Reason: reason, Priority: priority})
		must(e)
		return result
	}

	workers := worker.New(workerrepo.New(tx), outbox, locations, tx, func() time.Time { return at }, false)
	claim := func(user model.StaffUser) model.AdminTask {
		t.Helper()
		_, e := workers.ClaimTask(ctx, user, taskID)
		must(e)
		result, e := service.Task(ctx, scoped, taskID)
		must(e)
		return result
	}
	before, err := service.Task(ctx, scoped, taskID)
	must(err)
	_, err = service.Act(ctx, scoped, taskID, model.AdminTaskAction{Action: "ASSIGN", ExpectedVersion: before.Version, WorkerID: &campus.a.ID})
	expect(err, rules.ErrInvalid)
	assigned := claim(campus.a)
	if assigned.Status != "ACCEPTED" || assigned.AssignmentID == nil {
		t.Fatalf("assignment missing: %+v", assigned)
	}
	_, err = service.Act(ctx, scoped, taskID, model.AdminTaskAction{Action: "CANCEL", ExpectedVersion: assigned.Version - 1, Reason: ptr("Проверка")})
	expect(err, rules.ErrConflict)
	priority := "HIGH"
	updated := action("SET_PRIORITY", nil, nil, &priority)
	if updated.Priority != priority || *updated.AssignmentID != *assigned.AssignmentID {
		t.Fatal("priority changed assignment")
	}

	action("REQUEUE", nil, ptr("Возврат для другого сотрудника"), nil)
	assigned = claim(campus.b)
	_, err = workers.ActOnAssignment(ctx, campus.a, *updated.AssignmentID, "COMPLETE", nil)
	expect(err, worker.ErrStale)
	_, err = workers.ActOnAssignment(ctx, campus.b, *assigned.AssignmentID, "REPORT_ISSUE", ptr("Нет доступа"))
	must(err)
	dashboard := dashboardrepo.New(tx)
	attention, err := dashboard.Dashboard(ctx, model.DashboardFilter{Status: "attention", Limit: 100})
	must(err)
	if attention.Counts.Attention != 1 || len(attention.Items) != 1 {
		t.Fatalf("attention list missing: %+v", attention)
	}
	requeued := action("REQUEUE", nil, ptr("Доступ восстановлен"), nil)
	if requeued.Status != "CREATED" || requeued.AssignmentID != nil || len(requeued.AttentionReasons) != 0 {
		t.Fatalf("not requeued: %+v", requeued)
	}
	claim(campus.a)
	cancelled := action("CANCEL", nil, ptr("Уборка больше не нужна"), nil)
	if cancelled.Status != "CANCELLED" || cancelled.AssignmentID != nil {
		t.Fatal("cancel failed")
	}
	_, err = service.Act(ctx, scoped, taskID, model.AdminTaskAction{Action: "SET_PRIORITY", ExpectedVersion: cancelled.Version, Priority: &priority})
	expect(err, rules.ErrConflict)
	history, err := service.History(ctx, scoped, taskID, f)
	must(err)
	count := 0
	for _, e := range history.Items {
		if e.ActorType == "ADMIN" {
			count++
		}
	}
	if count != 4 {
		t.Fatalf("expected four admin history entries, got %d: %+v", count, history.Items)
	}
	var events int
	must(db.QueryRow(ctx, "SELECT count(*) FROM outbox_events WHERE entity_id=$1", taskID).Scan(&events))
	if events < 8 {
		t.Fatalf("missing outbox events: %d", events)
	}
	// Staff credentials, shift conflicts, deactivation and session invalidation.
	input := model.UserInput{Login: "new@test.ru", Name: "Новая уборщица", Password: "password", Role: "WORKER", BuildingID: scoped.BuildingID, Active: true}
	must(service.SaveUser(ctx, scoped, uuid.Nil, input))
	var userID uuid.UUID
	must(db.QueryRow(ctx, "SELECT id FROM users WHERE login=$1", input.Login).Scan(&userID))
	start := at.Add(time.Hour)
	end := start.Add(time.Hour)
	must(service.SaveShift(ctx, scoped, uuid.Nil, model.ShiftInput{UserID: userID, StartsAt: start, EndsAt: end}))
	expect(service.SaveShift(ctx, scoped, uuid.Nil, model.ShiftInput{UserID: userID, StartsAt: start, EndsAt: end}), rules.ErrConflict)
	shifts, err := service.Shifts(ctx, scoped, model.AdminFilter{UserID: &userID, Limit: 100})
	must(err)
	id := shifts.Items[0].ID
	must(service.SaveShift(ctx, scoped, id, model.ShiftInput{StartsAt: start.Add(time.Hour), EndsAt: end.Add(time.Hour)}))
	input.Active = false
	expect(service.SaveUser(ctx, scoped, userID, input), rules.ErrConflict)
	must(service.CancelShift(ctx, scoped, id))
	must(service.SaveUser(ctx, scoped, userID, input))
	expect(service.SaveUser(ctx, other, userID, input), rules.ErrForbidden)
	must(service.Password(ctx, scoped, userID, "changed"))
	var hash string
	must(db.QueryRow(ctx, "SELECT password_hash FROM users WHERE id=$1", userID).Scan(&hash))
	if hash != "changed" {
		t.Fatal("password not changed")
	}
	// Protect the only global administrator and don't allow scoped admins to elevate themselves.
	adminInput := model.UserInput{Name: "Admin", Role: "WORKER", BuildingID: scoped.BuildingID, Active: true}
	expect(service.SaveUser(ctx, global, global.ID, adminInput), rules.ErrConflict)
	expect(service.SaveUser(ctx, scoped, scoped.ID, model.UserInput{Name: "Scoped", Role: "ADMIN", Active: true}), rules.ErrForbidden)
}
func ptr(s string) *string { return &s }

func TestAdministrativeHTTPPermissions(t *testing.T) {
	db := lifecycleDB(t)
	ctx := t.Context()
	tx := transaction.New(db)
	campus := seedLifecycle(t, tx)
	now := time.Now()
	scopeID := uuid.New()
	if _, err := db.Exec(ctx, "INSERT INTO users(id,login,name,role,building_id,password_hash)VALUES($1,'scoped','Scoped','ADMIN',$2,'unused')", scopeID, campus.a.BuildingID); err != nil {
		t.Fatal(err)
	}
	sessionHandler := sessionhttp.New(sessionusecase.New(sessionrepo.New(tx), func(p, h string) bool { return p == h }, func() time.Time { return now }), mustURL("http://localhost:8080"))
	management := adminhttp.NewManagement(adminusecase.New(adminrepo.New(tx, "http://localhost:8080"), tx, outboxrepo.New(tx), func(s string) (string, error) { return s, nil }, func() time.Time { return now }), "http://localhost:8080")
	router := chi.NewRouter()
	router.Post("/api/v1/session", sessionHandler.SignIn)
	router.Group(func(r chi.Router) {
		r.Use(sessionHandler.Require)
		r.Route("/api/v1/admin", func(r chi.Router) {
			r.Use(sessionhttp.RequireAdmin)
			r.Use(func(next http.Handler) http.Handler {
				return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
					if req.Method == "GET" {
						next.ServeHTTP(w, req)
					} else {
						sessionHandler.RequireCSRF(next).ServeHTTP(w, req)
					}
				})
			})
			management.Routes(r)
		})
	})
	login := func(name string) (*http.Cookie, string) {
		t.Helper()
		req := httptest.NewRequest("POST", "/api/v1/session", strings.NewReader(`{"Login":"`+name+`","Password":"unused"}`))
		req.Header.Set("Origin", "http://localhost:8080")
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != 200 {
			t.Fatalf("login %s: %d %s", name, w.Code, w.Body.String())
		}
		var session model.Session
		if err := json.Unmarshal(w.Body.Bytes(), &session); err != nil {
			t.Fatal(err)
		}
		return w.Result().Cookies()[0], session.CSRFToken
	}
	call := func(cookie *http.Cookie, csrf, method, path, body string, want int) string {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.AddCookie(cookie)
		req.Header.Set("Origin", "http://localhost:8080")
		req.Header.Set("Content-Type", "application/json")
		if csrf != "" {
			req.Header.Set("X-CSRF-Token", csrf)
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("%s %s: got %d want %d: %s", method, path, w.Code, want, w.Body.String())
		}
		return w.Body.String()
	}
	scoped, csrf := login("scoped")
	payload := `{"building_id":"` + campus.a.BuildingID.String() + `","floor":"1","room":"HTTP тест"}`
	call(scoped, "", "POST", "/api/v1/admin/locations", payload, 403)
	call(scoped, csrf, "POST", "/api/v1/admin/locations", payload, 204)
	call(scoped, csrf, "GET", "/api/v1/admin/locations?building_id="+campus.other.BuildingID.String(), "", 403)
	staff, _ := login(campus.a.Login)
	call(staff, "", "GET", "/api/v1/admin/users", "", 403)
	// Resetting a password revokes the staff session immediately.
	call(scoped, csrf, "PUT", "/api/v1/admin/users/"+campus.a.ID.String()+"/password", `{"password":"new-pass"}`, 204)
	call(staff, "", "GET", "/api/v1/admin/users", "", 401)
	// QR replacement invalidates the old URL and returns a real PNG for the new URL.
	page := call(scoped, "", "GET", "/api/v1/admin/locations", "", 200)
	var locations model.Page[model.AdminLocation]
	if err := json.Unmarshal([]byte(page), &locations); err != nil {
		t.Fatal(err)
	}
	var room model.AdminLocation
	for _, l := range locations.Items {
		if l.Address.Room == "HTTP тест" {
			room = l
		}
	}
	old := room.QRURL
	call(scoped, csrf, "POST", "/api/v1/admin/locations/"+room.Address.ID.String()+"/qr", "", 204)

	sign := call(scoped, "", "GET", "/api/v1/admin/locations/"+room.Address.ID.String()+"/sign", "", 200)
	if !strings.Contains(sign, "Нужна уборка?") || !strings.Contains(sign, "data:image/png;base64,") || !strings.Contains(sign, room.Address.Room) {
		t.Fatal("printable sign is incomplete")
	}
	foreignRoom := uuid.New()
	if _, err := db.Exec(ctx, "INSERT INTO locations(id,building_id,floor,room)VALUES($1,$2,'1','Чужая уборная')", foreignRoom, campus.other.BuildingID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, "INSERT INTO qr_codes(location_id,token)VALUES($1,'othertest111111111111Q')", foreignRoom); err != nil {
		t.Fatal(err)
	}
	call(scoped, "", "GET", "/api/v1/admin/locations/"+foreignRoom.String()+"/sign", "", 403)
	png := call(scoped, "", "GET", "/api/v1/admin/locations/"+room.Address.ID.String()+"/qr", "", 200)
	if !strings.HasPrefix(png, "\x89PNG\r\n\x1a\n") {
		t.Fatal("QR is not PNG")
	}
	page = call(scoped, "", "GET", "/api/v1/admin/locations", "", 200)
	if strings.Contains(page, old) {
		t.Fatal("old QR still listed")
	}
}
func mustURL(s string) *url.URL {
	u, err := url.Parse(s)
	if err != nil {
		panic(err)
	}
	return u
}
