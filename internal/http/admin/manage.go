package admin

import (
	"errors"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	rules "github.com/ogrock3t/cleaning-operating-system/internal/domain/admin"
	"github.com/ogrock3t/cleaning-operating-system/internal/http/domainerror"
	"github.com/ogrock3t/cleaning-operating-system/internal/http/session"
	"github.com/ogrock3t/cleaning-operating-system/internal/model"
	usecase "github.com/ogrock3t/cleaning-operating-system/internal/usecase/admin"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type Management struct {
	service   *usecase.Service
	publicURL string
}

func NewManagement(s *usecase.Service, url string) *Management { return &Management{s, url} }
func (m *Management) Routes(r chi.Router) {
	for _, resource := range []string{"buildings", "locations", "users", "shifts"} {
		r.Get("/"+resource, m.List(resource))
		r.Post("/"+resource, m.Save(resource))
		r.Put("/"+resource+"/{id}", m.Save(resource))
	}
	r.Put("/users/{id}/password", m.Password)
	r.Post("/locations/{id}/qr", m.RotateQR)
	r.Get("/locations/{id}/qr", m.QR)
	r.Get("/locations/{id}/sign", m.Sign)
	r.Delete("/shifts/{id}", m.CancelShift)
	r.Get("/tasks/{id}", m.Task)
	r.Get("/tasks/{id}/history", m.History)
	r.Post("/tasks/{id}/actions", m.Act)
}
func respondAdmin(w http.ResponseWriter, r *http.Request, result any, err error) {
	if err == nil {
		if result == nil {
			w.WriteHeader(http.StatusNoContent)
		} else {
			domainerror.JSON(w, 200, result)
		}
		return
	}
	switch {
	case errors.Is(err, rules.ErrInvalid):
		domainerror.Invalid(w, r, strings.TrimPrefix(err.Error(), rules.ErrInvalid.Error()+": "))
	case errors.Is(err, rules.ErrForbidden):
		domainerror.Write(w, r, domainerror.Problem{Status: 403, Code: "FORBIDDEN", Message: "Действие недоступно для вашего корпуса или роли."})
	case errors.Is(err, rules.ErrNotFound):
		domainerror.Write(w, r, domainerror.Problem{Status: 404, Code: "NOT_FOUND", Message: "Запись не найдена. Обновите список."})
	case errors.Is(err, rules.ErrConflict):
		domainerror.Write(w, r, domainerror.Problem{Status: 409, Code: "RESOURCE_CONFLICT", Message: conflictMessage(err)})
	default:
		domainerror.Server(w, r, err)
	}
}
func entityID(r *http.Request) (uuid.UUID, error) {
	s := chi.URLParam(r, "id")
	if s == "" {
		return uuid.Nil, nil
	}
	id, e := uuid.Parse(s)
	if e != nil || id == uuid.Nil {
		return uuid.Nil, rules.Invalid("Некорректный идентификатор.")
	}
	return id, nil
}
func readFilter(r *http.Request) (model.AdminFilter, error) {
	q := r.URL.Query()
	f := model.AdminFilter{Role: q.Get("role")}
	var err error
	if q.Has("limit") {
		f.Limit, err = strconv.Atoi(q.Get("limit"))
		if err != nil {
			return f, rules.ErrInvalid
		}
	}
	if q.Has("offset") {
		f.Offset, err = strconv.Atoi(q.Get("offset"))
		if err != nil {
			return f, rules.ErrInvalid
		}
	}
	for key, target := range map[string]**uuid.UUID{"building_id": &f.BuildingID, "user_id": &f.UserID} {
		if q.Get(key) != "" {
			id, e := uuid.Parse(q.Get(key))
			if e != nil {
				return f, rules.ErrInvalid
			}
			*target = &id
		}
	}
	for key, target := range map[string]**time.Time{"from": &f.From, "to": &f.To} {
		if q.Get(key) != "" {
			v, e := time.Parse(time.RFC3339, q.Get(key))
			if e != nil {
				return f, rules.ErrInvalid
			}
			*target = &v
		}
	}
	return f, nil
}
func (m *Management) List(resource string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		f, err := readFilter(r)
		if err != nil {
			respondAdmin(w, r, nil, rules.Invalid("Проверьте параметры списка."))
			return
		}
		u := session.Current(r).User
		var result any
		switch resource {
		case "buildings":
			result, err = m.service.Buildings(r.Context(), u, f)
		case "locations":
			result, err = m.service.Locations(r.Context(), u, f)
		case "users":
			result, err = m.service.Users(r.Context(), u, f)
		case "shifts":
			result, err = m.service.Shifts(r.Context(), u, f)
		}
		respondAdmin(w, r, result, err)
	}
}
func (m *Management) Save(resource string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := entityID(r)
		if err != nil {
			respondAdmin(w, r, nil, err)
			return
		}
		u := session.Current(r).User
		switch resource {
		case "buildings":
			var in model.BuildingInput
			if !domainerror.ReadJSON(w, r, &in) {
				return
			}
			err = m.service.SaveBuilding(r.Context(), u, id, in)
		case "locations":
			var in model.LocationInput
			if !domainerror.ReadJSON(w, r, &in) {
				return
			}
			err = m.service.SaveLocation(r.Context(), u, id, in)
		case "users":
			in := model.UserInput{Active: true}
			if !domainerror.ReadJSON(w, r, &in) {
				return
			}
			err = m.service.SaveUser(r.Context(), u, id, in)
		case "shifts":
			var in model.ShiftInput
			if !domainerror.ReadJSON(w, r, &in) {
				return
			}
			err = m.service.SaveShift(r.Context(), u, id, in)
		}
		respondAdmin(w, r, nil, err)
	}
}
func (m *Management) Password(w http.ResponseWriter, r *http.Request) {
	id, e := entityID(r)
	if e != nil {
		respondAdmin(w, r, nil, e)
		return
	}
	var in struct {
		Password string `json:"password"`
	}
	if !domainerror.ReadJSON(w, r, &in) {
		return
	}
	respondAdmin(w, r, nil, m.service.Password(r.Context(), session.Current(r).User, id, in.Password))
}
func (m *Management) RotateQR(w http.ResponseWriter, r *http.Request) {
	id, e := entityID(r)
	if e != nil {
		respondAdmin(w, r, nil, e)
		return
	}
	respondAdmin(w, r, nil, m.service.RotateQR(r.Context(), session.Current(r).User, id))
}
func (m *Management) CancelShift(w http.ResponseWriter, r *http.Request) {
	id, e := entityID(r)
	if e != nil {
		respondAdmin(w, r, nil, e)
		return
	}
	respondAdmin(w, r, nil, m.service.CancelShift(r.Context(), session.Current(r).User, id))
}
func (m *Management) Task(w http.ResponseWriter, r *http.Request) {
	id, e := entityID(r)
	if e != nil {
		respondAdmin(w, r, nil, e)
		return
	}
	result, e := m.service.Task(r.Context(), session.Current(r).User, id)
	respondAdmin(w, r, result, e)
}
func (m *Management) History(w http.ResponseWriter, r *http.Request) {
	id, e := entityID(r)
	if e != nil {
		respondAdmin(w, r, nil, e)
		return
	}
	f, e := readFilter(r)
	if e != nil {
		respondAdmin(w, r, nil, e)
		return
	}
	result, e := m.service.History(r.Context(), session.Current(r).User, id, f)
	respondAdmin(w, r, result, e)
}
func (m *Management) Candidates(w http.ResponseWriter, r *http.Request) {
	id, e := entityID(r)
	if e != nil {
		respondAdmin(w, r, nil, e)
		return
	}
	f, e := readFilter(r)
	if e != nil {
		respondAdmin(w, r, nil, e)
		return
	}
	result, e := m.service.Candidates(r.Context(), session.Current(r).User, id, f)
	respondAdmin(w, r, result, e)
}
func (m *Management) Act(w http.ResponseWriter, r *http.Request) {
	id, e := entityID(r)
	if e != nil {
		respondAdmin(w, r, nil, e)
		return
	}
	var in model.AdminTaskAction
	if !domainerror.ReadJSON(w, r, &in) {
		return
	}
	result, e := m.service.Act(r.Context(), session.Current(r).User, id, in)
	respondAdmin(w, r, result, e)
}
func (m *Management) QR(w http.ResponseWriter, r *http.Request) {
	id, e := entityID(r)
	if e != nil {
		respondAdmin(w, r, nil, e)
		return
	}
	room, e := m.service.Sign(r.Context(), session.Current(r).User, id)
	if e != nil {
		respondAdmin(w, r, nil, e)
		return
	}
	png, e := renderQRSign(room.QRURL, room.Address.BuildingName, room.Address.Floor, room.Address.Room)
	if e != nil {
		respondAdmin(w, r, nil, e)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Disposition", `attachment; filename="cleanops-qr-`+id.String()+`.png"`)
	w.Write(png)
}

func conflictMessage(err error) string {
	if err.Error() == rules.ErrConflict.Error() {
		return "Действие недоступно в текущем состоянии. Обновите данные и повторите попытку."
	}
	return strings.TrimPrefix(err.Error(), rules.ErrConflict.Error()+": ")
}
