package model

import (
	"time"

	"github.com/google/uuid"
)

type DashboardFilter struct {
	Status      string
	BuildingID  *uuid.UUID
	ProblemType string
	OldestFirst bool
	Location    string
	From        *time.Time
	To          *time.Time
	Offset      int
	Limit       int
}

type DashboardCounts struct {
	Total     int `json:"total"`
	New       int `json:"new"`
	Working   int `json:"working"`
	Completed int `json:"completed"`
	Active    int `json:"active"`
	Overdue   int `json:"overdue"`
	Attention int `json:"attention"`
}

type DashboardTask struct {
	ID               uuid.UUID `json:"id"`
	AttentionReasons []string  `json:"attention_reasons,omitempty"`
	Number           int64     `json:"number"`
	Building         string    `json:"building"`
	Floor            string    `json:"floor"`
	Room             string    `json:"room"`
	Problem          string    `json:"problem_type"`
	Problems         []string  `json:"problem_types"`
	Priority         string    `json:"priority"`
	Status           string    `json:"status"`
	CreatedAt        time.Time `json:"created_at"`
	Comment          *string   `json:"comment"`
	Reports          int       `json:"report_count"`
	Worker           *string   `json:"worker_name"`
}

type Dashboard struct {
	Counts     DashboardCounts `json:"counts"`
	Items      []DashboardTask `json:"items"`
	NextOffset *int            `json:"next_offset"`
	Matched    int             `json:"matched"`
}

type Overview struct {
	Buildings  []BuildingOption    `json:"buildings"`
	Staff      []StaffOverview     `json:"staff"`
	Rooms      []RoomOverview      `json:"rooms"`
	Statistics DashboardStatistics `json:"statistics"`
}

type BuildingOption struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
}

type StaffOverview struct {
	ID         uuid.UUID `json:"id"`
	Name       string    `json:"name"`
	BuildingID uuid.UUID `json:"building_id"`
	OnShift    bool      `json:"on_shift"`
	Tasks      int       `json:"tasks"`
}

type RoomOverview struct {
	ID         uuid.UUID `json:"id"`
	BuildingID uuid.UUID `json:"building_id"`
	Floor      string    `json:"floor"`
	Room       string    `json:"room"`
	QRToken    *string   `json:"qr_token"`
}

type DashboardStatistics struct {
	Reports   int            `json:"reports"`
	Active    int            `json:"active"`
	Total     int            `json:"total"`
	Completed int            `json:"completed"`
	Days      []DailyCount   `json:"days"`
	Problems  []ProblemCount `json:"problems"`
}

type DailyCount struct {
	Date  string `json:"date"`
	Count int    `json:"count"`
}

type ProblemCount struct {
	Type  string `json:"type"`
	Count int    `json:"count"`
}
