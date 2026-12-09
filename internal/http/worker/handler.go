package worker

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/ogrock3t/cleaning-operating-system/internal/domain/task"
	"github.com/ogrock3t/cleaning-operating-system/internal/http/domainerror"
	"github.com/ogrock3t/cleaning-operating-system/internal/http/session"
	"github.com/ogrock3t/cleaning-operating-system/internal/model"
	workerusecase "github.com/ogrock3t/cleaning-operating-system/internal/usecase/worker"
)

type Handler struct{ service *workerusecase.Service }

func New(service *workerusecase.Service) *Handler { return &Handler{service: service} }

func (h *Handler) GetShift(w http.ResponseWriter, r *http.Request) {
	shift, err := h.service.CurrentShift(r.Context(), session.Current(r).User)
	respond(w, r, shift, err)
}

func (h *Handler) ShiftAction(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Action  string    `json:"action"`
		ShiftID uuid.UUID `json:"shift_id"`
	}
	if !domainerror.ReadJSON(w, r, &input) {
		return
	}
	if input.Action != "START" && (input.Action != "END" || input.ShiftID == uuid.Nil) {
		domainerror.Invalid(w, r, "Укажите смену и действие.")
		return
	}
	shift, err := h.service.ActOnShift(r.Context(), session.Current(r).User, input.ShiftID, input.Action)
	respond(w, r, shift, err)
}

func (h *Handler) Availability(w http.ResponseWriter, r *http.Request) {
	var input struct {
		ShiftID   uuid.UUID `json:"shift_id"`
		Available *bool     `json:"available"`
	}
	if !domainerror.ReadJSON(w, r, &input) {
		return
	}
	if input.ShiftID == uuid.Nil || input.Available == nil {
		domainerror.Invalid(w, r, "Укажите смену и доступность.")
		return
	}
	shift, err := h.service.Availability(r.Context(), session.Current(r).User, input.ShiftID, *input.Available)
	respond(w, r, shift, err)
}

func (h *Handler) CurrentAssignment(w http.ResponseWriter, r *http.Request) {
	assignment, now, err := h.service.CurrentAssignment(r.Context(), session.Current(r).User.ID)
	respond(w, r, struct {
		Assignment *model.Assignment `json:"assignment"`
		ServerTime time.Time         `json:"server_time"`
	}{assignment, now}, err)
}

func (h *Handler) AvailableTasks(w http.ResponseWriter, r *http.Request) {
	tasks, err := h.service.AvailableTasks(r.Context(), session.Current(r).User)
	now := time.Now()
	respond(w, r, struct {
		Tasks      []model.AvailableTask `json:"tasks"`
		ServerTime time.Time             `json:"server_time"`
	}{tasks, now}, err)
}

func (h *Handler) ClaimTask(w http.ResponseWriter, r *http.Request) {
	taskID, err := uuid.Parse(chi.URLParam(r, "taskId"))
	if err != nil {
		domainerror.Invalid(w, r, "Неверный номер задачи.")
		return
	}
	result, err := h.service.ClaimTask(r.Context(), session.Current(r).User, taskID)
	respond(w, r, result, err)
}

func (h *Handler) AssignmentAction(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "assignmentId"))
	if err != nil {
		domainerror.Invalid(w, r, "Неверный номер назначения.")
		return
	}
	var input struct {
		Action string  `json:"action"`
		Reason *string `json:"reason"`
	}
	if !domainerror.ReadJSON(w, r, &input) {
		return
	}
	if _, err := task.WorkerAction(input.Action); err != nil {
		domainerror.Invalid(w, r, "Недоступное действие для назначения.")
		return
	}
	result, err := h.service.ActOnAssignment(r.Context(), session.Current(r).User, id, input.Action, input.Reason)
	respond(w, r, result, err)
}

func (h *Handler) Notifications(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	limit, offset := 25, 0
	unread := false
	var err error
	if query.Has("limit") {
		limit, err = strconv.Atoi(query.Get("limit"))
		if err != nil || limit < 1 || limit > 100 {
			domainerror.Invalid(w, r, "Неверный размер страницы.")
			return
		}
	}
	if query.Has("offset") {
		offset, err = strconv.Atoi(query.Get("offset"))
		if err != nil || offset < 0 || offset > 2147483500 {
			domainerror.Invalid(w, r, "Неверное смещение.")
			return
		}
	}
	if query.Has("unread") {
		unread, err = strconv.ParseBool(query.Get("unread"))
		if err != nil {
			domainerror.Invalid(w, r, "Неверный фильтр уведомлений.")
			return
		}
	}
	inbox, err := h.service.Notifications(r.Context(), session.Current(r).User.ID, unread, offset, limit)
	respond(w, r, inbox, err)
}

func (h *Handler) ReadNotification(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "notificationId"))
	if err != nil {
		domainerror.Invalid(w, r, "Неверный номер уведомления.")
		return
	}
	if err := h.service.ReadNotification(r.Context(), session.Current(r).User.ID, id); err != nil {
		respond(w, r, nil, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func respond(w http.ResponseWriter, r *http.Request, result any, err error) {
	switch {
	case err == nil:
		domainerror.JSON(w, http.StatusOK, result)
	case errors.Is(err, workerusecase.ErrNotFound):
		domainerror.Write(w, r, domainerror.Problem{Status: 404, Code: "NOT_FOUND", Message: "Запись не найдена."})
	case errors.Is(err, workerusecase.ErrShift):
		domainerror.Write(w, r, domainerror.Problem{Status: 409, Code: "SHIFT_NOT_ACTIVE", Message: "Действие доступно во время активной смены."})
	case errors.Is(err, workerusecase.ErrStale):
		domainerror.Write(w, r, domainerror.Problem{Status: 409, Code: "STALE_ASSIGNMENT", Message: "Это назначение уже закрыто."})
	case errors.Is(err, workerusecase.ErrExpired):
		domainerror.Write(w, r, domainerror.Problem{Status: 409, Code: "ASSIGNMENT_EXPIRED", Message: "Время для ответа на назначение истекло."})
	case errors.Is(err, task.ErrReason):
		domainerror.Invalid(w, r, "Для сообщения о проблеме укажите причину. Допустимо до 500 символов.")
	case errors.Is(err, task.ErrTransition):
		domainerror.Write(w, r, domainerror.Problem{Status: 409, Code: "INVALID_TRANSITION", Message: "Текущий статус задачи не позволяет выполнить действие."})
	default:
		domainerror.Server(w, r, err)
	}
}
