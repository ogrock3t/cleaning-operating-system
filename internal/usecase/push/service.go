package push

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/google/uuid"
	rules "github.com/ogrock3t/cleaning-operating-system/internal/domain/push"
	"github.com/ogrock3t/cleaning-operating-system/internal/model"
	"log/slog"
	"strings"
	"time"
)

type Service struct {
	repo      Repository
	tx        Transactions
	sender    Sender
	publicKey string
	logger    *slog.Logger
}

func New(repo Repository, tx Transactions, sender Sender, key string, logger *slog.Logger) *Service {
	return &Service{repo, tx, sender, key, logger}
}
func (s *Service) PublicKey() string { return s.publicKey }
func (s *Service) Subscribe(ctx context.Context, session model.Session, input model.PushSubscription) error {
	if session.User.Role != "WORKER" || session.ID == uuid.Nil {
		return rules.ErrInvalid
	}
	if e := rules.Validate(input); e != nil {
		return e
	}
	return s.tx.WithinTransaction(ctx, func(ctx context.Context) error { return s.repo.Subscribe(ctx, session, input, s.publicKey) })
}
func (s *Service) Unsubscribe(ctx context.Context, session model.Session, endpoint string) error {
	if !rules.ValidEndpoint(endpoint) {
		return rules.ErrInvalid
	}
	return s.repo.Unsubscribe(ctx, session.User.ID, endpoint)
}
func (s *Service) Test(ctx context.Context, session model.Session, endpoint string) (model.PushReceipt, error) {
	if !rules.ValidEndpoint(endpoint) {
		return model.PushReceipt{}, rules.ErrInvalid
	}
	var receipt model.PushReceipt
	e := s.tx.WithinTransaction(ctx, func(ctx context.Context) error {
		var e error
		receipt, e = s.repo.Test(ctx, session, endpoint)
		return e
	})
	return receipt, e
}
func (s *Service) Receipt(ctx context.Context, userID, id uuid.UUID) (model.PushReceipt, error) {
	return s.repo.Receipt(ctx, userID, id)
}
func (s *Service) HandleEvent(ctx context.Context, raw []byte) error {
	var event model.Event
	if e := json.Unmarshal(raw, &event); e != nil {
		return nil
	}
	if event.Type != "task.created" {
		return nil
	}
	if event.SchemaVersion != 1 || event.ID == uuid.Nil || event.EntityID == uuid.Nil || event.OccurredAt.IsZero() {
		return nil
	}
	var assignment *uuid.UUID
	if event.Type == "task.assigned" {
		var details struct {
			AssignmentID uuid.UUID `json:"assignment_id"`
		}
		var envelope struct {
			Data json.RawMessage `json:"data"`
		}
		if e := json.Unmarshal(raw, &envelope); e != nil {
			return nil
		}
		if e := json.Unmarshal(envelope.Data, &details); e != nil || details.AssignmentID == uuid.Nil {
			return nil
		}
		assignment = &details.AssignmentID
	}
	return s.tx.WithinTransaction(ctx, func(ctx context.Context) error { return s.repo.EnqueueEvent(ctx, event, assignment) })
}

var names = map[string]string{"WET_FLOOR": "Мокрый пол", "MISSING_SUPPLIES": "Нет бумаги", "FULL_BIN": "Переполнена урна", "OTHER": "Другое", "UNSPECIFIED": "Нужна уборка", "NORMAL_DIRT": "Загрязнение", "HEAVY_DIRT": "Сильное загрязнение"}

func (s *Service) payload(ctx context.Context, d model.PushDelivery) ([]byte, error) {
	p := model.PushPayload{ID: d.ID, Title: "Проверка уведомлений CleanOps", Body: "Уведомления включены. Новые задачи будут приходить сюда.", URL: "/worker", ExpiresAt: d.ExpiresAt}
	if d.TaskID != nil {
		t, e := s.repo.Task(ctx, *d.TaskID)
		if e != nil {
			return nil, e
		}
		problems := []string{}
		for _, typ := range t.Problems {
			if label := names[typ]; label != "" {
				problems = append(problems, label)
			}
		}
		p.Title = "Новая заявка на уборку"
		if d.Kind == "TASK_ASSIGNED" {
			p.Title = "Вам назначена заявка на уборку"
		}
		p.Body = fmt.Sprintf("№%d · %s · этаж %s · %s. %s", t.Number, t.Building, t.Floor, t.Room, strings.Join(problems, ", "))
		p.URL = "/worker?task=" + d.TaskID.String()
	}
	return json.Marshal(p)
}
func (s *Service) deliver(ctx context.Context) (bool, error) {
	d, e := s.repo.Lease(ctx)
	if e != nil || d == nil {
		return false, e
	}
	now := time.Now()
	finish := func(state string, status int, next time.Time, disable bool) error {
		return s.tx.WithinTransaction(ctx, func(ctx context.Context) error { return s.repo.Finish(ctx, *d, state, status, next, disable) })
	}
	eligible, e := s.repo.Eligible(ctx, *d, s.publicKey)
	if e != nil {
		return true, e
	}
	if !eligible || !now.Before(d.ExpiresAt) {
		return true, finish("CANCELLED", 0, now, false)
	}
	body, e := s.payload(ctx, *d)
	if e != nil {
		return true, e
	}
	status, retry, sendError := s.sender.Send(ctx, *d, body)
	if sendError == nil && status >= 200 && status < 300 {
		return true, finish("SENT", status, now, false)
	}
	if status == 404 || status == 410 {
		return true, finish("FAILED", status, now, true)
	}
	retryable := status == 0 || status == 408 || status == 429 || status >= 500
	if !retryable || d.Attempts >= 8 {
		return true, finish("FAILED", status, now, false)
	}
	delay := time.Duration(1<<min(d.Attempts, 8)) * time.Second
	if retry > delay {
		delay = retry
	}
	next := now.Add(delay)
	if !next.Before(d.ExpiresAt) {
		return true, finish("FAILED", status, now, false)
	}
	// Never log provider URLs, subscription keys, or payloads.
	s.logger.Warn("web push delivery will retry", "delivery_id", d.ID, "status", status, "attempt", d.Attempts)
	return true, finish("PENDING", status, next, false)
}
func (s *Service) Run(ctx context.Context) {
	for ctx.Err() == nil {
		run, cancel := context.WithTimeout(ctx, 15*time.Second)
		sent, e := s.deliver(run)
		cancel()
		if e != nil && ctx.Err() == nil {
			s.logger.Warn("web push queue processing failed")
		}
		if e != nil || !sent {
			timer := time.NewTimer(time.Second)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
		}
	}
}
