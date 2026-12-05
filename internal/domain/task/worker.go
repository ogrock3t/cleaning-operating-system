package task

import "errors"

const ResponseSeconds = 120

var ErrTransition = errors.New("invalid task transition")

type WorkerTransition struct {
	From, To, Kind, Event string
}

func WorkerAction(action string) (WorkerTransition, error) {
	switch action {
	case "ACCEPT":
		return WorkerTransition{"ASSIGNED", "ACCEPTED", "ACCEPTED", "task.accepted"}, nil
	case "START":
		return WorkerTransition{"ACCEPTED", "IN_PROGRESS", "STARTED", "task.started"}, nil
	case "COMPLETE":
		return WorkerTransition{"IN_PROGRESS", "COMPLETED", "COMPLETED", "task.completed"}, nil
	default:
		return WorkerTransition{}, ErrTransition
	}
}
