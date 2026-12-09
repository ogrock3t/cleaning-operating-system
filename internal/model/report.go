package model

import (
	"time"

	"github.com/google/uuid"

	"github.com/ogrock3t/cleaning-operating-system/internal/domain/building"
	"github.com/ogrock3t/cleaning-operating-system/internal/domain/report"
)

type QRLocation struct {
	QRCodeID     uuid.UUID
	ID           uuid.UUID
	BuildingID   uuid.UUID
	BuildingName string
	Floor        string
	Room         string
}

type BuildingHours struct {
	TimeZone string
	Hours    []building.Hours
}

type ReportReceipt struct {
	ID        uuid.UUID
	CreatedAt time.Time
}

type StoredReport struct {
	Receipt     ReportReceipt
	Fingerprint [32]byte
}

type NewReport struct {
	Location    QRLocation
	TaskID      uuid.UUID
	Idempotency uuid.UUID
	Input       report.Input
	Fingerprint [32]byte
	CreatedAt   time.Time
}

type TaskRef struct {
	ID      uuid.UUID
	Status  string
	Version int64
}

type NewTask struct {
	Location         QRLocation
	Problem          report.ProblemType
	Priority         string
	ReactionMinutes  int
	ReactionDeadline time.Time
	CreatedAt        time.Time
}

type Event struct {
	SchemaVersion int       `json:"schema_version"`
	ID            uuid.UUID `json:"event_id"`
	Type          string    `json:"type"`
	EntityType    string    `json:"entity_type"`
	EntityID      uuid.UUID `json:"entity_id"`
	EntityVersion int64     `json:"entity_version"`
	OccurredAt    time.Time `json:"occurred_at"`
	Data          any       `json:"data"`
}

type TaskCreatedData struct {
	BuildingID       uuid.UUID          `json:"building_id"`
	LocationID       uuid.UUID          `json:"location_id"`
	Problem          report.ProblemType `json:"problem_type"`
	Priority         string             `json:"priority"`
	ReactionDeadline time.Time          `json:"reaction_deadline"`
}
