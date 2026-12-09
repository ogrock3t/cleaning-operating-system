package model

import (
	"github.com/google/uuid"
	"time"
)

type AdminHours struct {
	Weekday int    `json:"weekday"`
	Opens   string `json:"opens_at"`
	Closes  string `json:"closes_at"`
}
type AdminBuilding struct {
	ID       uuid.UUID    `json:"id"`
	Name     string       `json:"name"`
	TimeZone string       `json:"time_zone"`
	Hours    []AdminHours `json:"weekly_hours"`
}
type BuildingInput struct {
	Name     string       `json:"name"`
	TimeZone string       `json:"time_zone"`
	Hours    []AdminHours `json:"weekly_hours"`
}
type LocationInput struct {
	BuildingID uuid.UUID `json:"building_id"`
	Floor      string    `json:"floor"`
	Room       string    `json:"room"`
}
type AdminLocation struct {
	Address AssignmentLocation `json:"address"`
	QRURL   string             `json:"qr_url"`
}
type UserInput struct {
	Login      string     `json:"login,omitempty"`
	Password   string     `json:"password,omitempty"`
	Name       string     `json:"name"`
	Role       string     `json:"role"`
	BuildingID *uuid.UUID `json:"building_id"`
	Active     bool       `json:"active"`
}
type ShiftInput struct {
	UserID   uuid.UUID `json:"user_id"`
	StartsAt time.Time `json:"starts_at"`
	EndsAt   time.Time `json:"ends_at"`
}
type AdminTask struct {
	DashboardTask
	ID           uuid.UUID  `json:"id"`
	BuildingID   uuid.UUID  `json:"building_id"`
	Version      int64      `json:"version"`
	AssignmentID *uuid.UUID `json:"assignment_id"`
}
type AdminTaskAction struct {
	Action          string     `json:"action"`
	ExpectedVersion int64      `json:"expected_version"`
	WorkerID        *uuid.UUID `json:"worker_id,omitempty"`
	Reason          *string    `json:"reason,omitempty"`
	Priority        *string    `json:"priority,omitempty"`
}
type AdminHistory struct {
	ID        uuid.UUID `json:"id"`
	Kind      string    `json:"kind"`
	At        time.Time `json:"occurred_at"`
	Version   int64     `json:"task_version"`
	ActorType string    `json:"actor_type"`
	ActorName *string   `json:"actor_name"`
	OldStatus *string   `json:"old_status"`
	NewStatus string    `json:"new_status"`
	Reason    *string   `json:"reason"`
}
type AdminCandidate struct {
	WorkerID      uuid.UUID `json:"worker_id"`
	Name          string    `json:"name"`
	ShiftID       uuid.UUID `json:"shift_id"`
	AssignedCount int       `json:"assigned_count"`
}
type AdminFilter struct {
	BuildingID    *uuid.UUID
	Role          string
	UserID        *uuid.UUID
	From, To      *time.Time
	Limit, Offset int
}
type Page[T any] struct {
	Items      []T  `json:"items"`
	NextOffset *int `json:"next_offset"`
}
