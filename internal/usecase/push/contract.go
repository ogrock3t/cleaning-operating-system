package push

import (
	"context"
	"github.com/google/uuid"
	"github.com/ogrock3t/cleaning-operating-system/internal/model"
	"time"
)

type Repository interface {
	Subscribe(context.Context, model.Session, model.PushSubscription, string) error
	Unsubscribe(context.Context, uuid.UUID, string) error
	EnqueueEvent(context.Context, model.Event, *uuid.UUID) error
	Test(context.Context, model.Session, string) (model.PushReceipt, error)
	Receipt(context.Context, uuid.UUID, uuid.UUID) (model.PushReceipt, error)
	Lease(context.Context) (*model.PushDelivery, error)
	Eligible(context.Context, model.PushDelivery, string) (bool, error)
	Task(context.Context, uuid.UUID) (model.PushTask, error)
	Finish(context.Context, model.PushDelivery, string, int, time.Time, bool) error
}
type Transactions interface {
	WithinTransaction(context.Context, func(context.Context) error) error
}
type Sender interface {
	Send(context.Context, model.PushDelivery, []byte) (int, time.Duration, error)
}
