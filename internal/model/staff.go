package model

import (
	"time"

	"github.com/google/uuid"
)

type StaffUser struct {
	ID         uuid.UUID  `json:"id"`
	Login      string     `json:"login"`
	Name       string     `json:"name"`
	Role       string     `json:"role"`
	BuildingID *uuid.UUID `json:"building_id"`
	Active     bool       `json:"active"`
}

type Session struct {
	User      StaffUser `json:"user"`
	CSRFToken string    `json:"csrf_token"`
	ExpiresAt time.Time `json:"expires_at"`
}

type Shift struct {
	ID         uuid.UUID  `json:"id"`
	UserID     uuid.UUID  `json:"user_id"`
	BuildingID uuid.UUID  `json:"building_id"`
	StartsAt   time.Time  `json:"starts_at"`
	EndsAt     time.Time  `json:"ends_at"`
	StartedAt  *time.Time `json:"started_at"`
	EndedAt    *time.Time `json:"ended_at"`
	Status     string     `json:"status"`
	Available  bool       `json:"-"`
}

type WorkerShift struct {
	BuildingID uuid.UUID    `json:"building_id"`
	Shift      *Shift       `json:"shift"`
	Available  bool         `json:"available"`
	CanStart   bool         `json:"can_start"`
	ServerTime time.Time    `json:"server_time"`
	DemoQueue  []WorkerTask `json:"demo_queue,omitempty"`
}

type WorkerTask struct {
	Number  int64  `json:"number"`
	Room    string `json:"room"`
	Problem string `json:"problem_type"`
}

type AssignmentLocation struct {
	ID           uuid.UUID `json:"id"`
	BuildingID   uuid.UUID `json:"building_id"`
	BuildingName string    `json:"building_name"`
	Floor        string    `json:"floor"`
	Room         string    `json:"room"`
}

type Assignment struct {
	ID               uuid.UUID          `json:"assignment_id"`
	TaskID           uuid.UUID          `json:"task_id"`
	Number           int64              `json:"task_number"`
	Status           string             `json:"task_status"`
	Version          int64              `json:"task_version"`
	Location         AssignmentLocation `json:"location"`
	Problem          string             `json:"problem_type"`
	Priority         string             `json:"priority"`
	Comment          *string            `json:"comment"`
	RespondBy        time.Time          `json:"respond_by"`
	AttentionReasons []string           `json:"attention_reasons"`
	ShiftID          uuid.UUID          `json:"-"`
	Cycle            int                `json:"-"`
	FirstStartedAt   *time.Time         `json:"-"`
	ClosedAt         *time.Time         `json:"-"`
}

type AssignmentResult struct {
	ID      uuid.UUID `json:"assignment_id"`
	Status  string    `json:"task_status"`
	Version int64     `json:"task_version"`
}

type Notification struct {
	ID           uuid.UUID  `json:"id"`
	Type         string     `json:"type"`
	TaskID       uuid.UUID  `json:"task_id"`
	TaskNumber   int64      `json:"task_number"`
	AssignmentID *uuid.UUID `json:"assignment_id"`
	CreatedAt    time.Time  `json:"created_at"`
	ReadAt       *time.Time `json:"read_at"`
}

type QueuedTask struct {
	ID    uuid.UUID
	Cycle int
}

type Inbox struct {
	Items      []Notification `json:"items"`
	NextOffset *int           `json:"next_offset"`
}
