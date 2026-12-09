package task

import (
	"errors"
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	ResponseSeconds = 120
	RetrySeconds    = 120
)

var (
	ErrTransition = errors.New("invalid task transition")
	ErrReason     = errors.New("invalid action reason")
)

type WorkerTransition struct {
	From            []string
	To, Kind, Event string
}

func WorkerAction(action string) (WorkerTransition, error) {
	switch action {
	case "ACCEPT":
		return WorkerTransition{[]string{"ASSIGNED"}, "ACCEPTED", "ACCEPTED", "task.accepted"}, nil
	case "DECLINE":
		return WorkerTransition{[]string{"ACCEPTED", "IN_PROGRESS"}, "CREATED", "REQUEUED", "task.requeued"}, nil
	case "START":
		return WorkerTransition{[]string{"ACCEPTED"}, "IN_PROGRESS", "STARTED", "task.started"}, nil
	case "COMPLETE":
		return WorkerTransition{[]string{"ACCEPTED", "IN_PROGRESS"}, "COMPLETED", "COMPLETED", "task.completed"}, nil
	case "REPORT_ISSUE":
		return WorkerTransition{[]string{"ACCEPTED", "IN_PROGRESS"}, "", "ATTENTION_RAISED", "task.needs_attention"}, nil
	default:
		return WorkerTransition{}, ErrTransition
	}
}

func (t WorkerTransition) Allows(status string) bool {
	return slices.Contains(t.From, status)
}

func WorkerReason(action string, reason *string) (*string, error) {
	if reason == nil {
		if action == "REPORT_ISSUE" {
			return nil, ErrReason
		}
		return nil, nil
	}
	if action != "DECLINE" && action != "REPORT_ISSUE" {
		return nil, ErrReason
	}
	if !utf8.ValidString(*reason) || utf8.RuneCountInString(*reason) > 500 || strings.ContainsRune(*reason, 0) {
		return nil, ErrReason
	}
	trimmed := strings.TrimSpace(*reason)
	if trimmed == "" {
		return nil, ErrReason
	}
	return &trimmed, nil
}
