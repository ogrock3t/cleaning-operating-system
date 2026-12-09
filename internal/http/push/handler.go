package push

import (
	"errors"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	rules "github.com/ogrock3t/cleaning-operating-system/internal/domain/push"
	"github.com/ogrock3t/cleaning-operating-system/internal/http/domainerror"
	"github.com/ogrock3t/cleaning-operating-system/internal/http/session"
	"github.com/ogrock3t/cleaning-operating-system/internal/model"
	usecase "github.com/ogrock3t/cleaning-operating-system/internal/usecase/push"
	"net/http"
)

type Handler struct{ service *usecase.Service }

func New(s *usecase.Service) *Handler { return &Handler{s} }
func reply(w http.ResponseWriter, r *http.Request, result any, e error) {
	switch {
	case e == nil:
		if result == nil {
			w.WriteHeader(204)
		} else {
			domainerror.JSON(w, 200, result)
		}
	case errors.Is(e, rules.ErrInvalid):
		domainerror.Invalid(w, r, "Не удалось сохранить подписку. Включите уведомления заново в этом браузере.")
	case errors.Is(e, rules.ErrNotFound):
		domainerror.Write(w, r, domainerror.Problem{Status: 404, Code: "NOT_FOUND", Message: "Подписка не найдена. Включите уведомления на этом устройстве."})
	case errors.Is(e, rules.ErrDevicesLimit):
		domainerror.Write(w, r, domainerror.Problem{Status: 409, Code: "RESOURCE_CONFLICT", Message: "Достигнут лимит 10 устройств. Отключите уведомления на ненужном устройстве и попробуйте снова."})
	case errors.Is(e, rules.ErrRateLimit):
		w.Header().Set("Retry-After", "30")
		domainerror.Write(w, r, domainerror.Problem{Status: 429, Code: "RATE_LIMITED", Message: "Тестовый пуш можно отправлять раз в 30 секунд."})
	default:
		domainerror.Server(w, r, e)
	}
}
func (h *Handler) Config(w http.ResponseWriter, r *http.Request) {
	reply(w, r, struct {
		PublicKey string `json:"public_key"`
	}{h.service.PublicKey()}, nil)
}
func (h *Handler) Subscribe(w http.ResponseWriter, r *http.Request) {
	var input model.PushSubscription
	if !domainerror.ReadJSON(w, r, &input) {
		return
	}
	reply(w, r, nil, h.service.Subscribe(r.Context(), session.Current(r), input))
}
func (h *Handler) Unsubscribe(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Endpoint string `json:"endpoint"`
	}
	if !domainerror.ReadJSON(w, r, &input) {
		return
	}
	reply(w, r, nil, h.service.Unsubscribe(r.Context(), session.Current(r), input.Endpoint))
}
func (h *Handler) Test(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Endpoint string `json:"endpoint"`
	}
	if !domainerror.ReadJSON(w, r, &input) {
		return
	}
	result, e := h.service.Test(r.Context(), session.Current(r), input.Endpoint)
	if e != nil {
		reply(w, r, nil, e)
		return
	}
	domainerror.JSON(w, 202, result)
}
func (h *Handler) Receipt(w http.ResponseWriter, r *http.Request) {
	id, e := uuid.Parse(chi.URLParam(r, "deliveryId"))
	if e != nil {
		domainerror.Invalid(w, r, "Некорректный идентификатор доставки.")
		return
	}
	result, e := h.service.Receipt(r.Context(), session.Current(r).User.ID, id)
	reply(w, r, result, e)
}
