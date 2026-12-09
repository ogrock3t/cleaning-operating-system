package model

import (
	"github.com/google/uuid"
	"time"
)

type PushKeys struct{ Public, Private string }
type PushSubscription struct {
	Endpoint string `json:"endpoint"`
	Keys     struct {
		P256DH string `json:"p256dh"`
		Auth   string `json:"auth"`
	} `json:"keys"`
}
type PushDelivery struct {
	ID                     uuid.UUID
	LeaseID                uuid.UUID
	SubscriptionID         uuid.UUID
	UserID                 uuid.UUID
	TaskID                 *uuid.UUID
	AssignmentID           *uuid.UUID
	Kind                   string
	Attempts               int
	ExpiresAt              time.Time
	Endpoint, P256DH, Auth string
}
type PushReceipt struct {
	ID    uuid.UUID `json:"id"`
	State string    `json:"state"`
}
type PushTask struct {
	Number                int64
	Building, Floor, Room string
	Problems              []string
}
type PushPayload struct {
	ID        uuid.UUID `json:"id"`
	Title     string    `json:"title"`
	Body      string    `json:"body"`
	URL       string    `json:"url"`
	ExpiresAt time.Time `json:"expires_at"`
}
