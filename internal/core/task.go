package core

import (
	"errors"
	"time"
)

var (
	ErrActiveTaskExists = errors.New("active task already running")
	ErrNoActiveTask     = errors.New("no active task")
)

// SyncStatus indicates whether a close record was synced to ADO
type SyncStatus string

const (
	SyncStatusSynced      SyncStatus = "synced"
	SyncStatusPendingSync SyncStatus = "pending_sync"
)

// Task represents a running work session
type Task struct {
	Title      string          `json:"title"`
	Estimate   time.Duration   `json:"estimate"`
	StartedAt  time.Time       `json:"started_at"`
	WorkItemID *int            `json:"work_item_id,omitempty"`
	Extensions []time.Duration `json:"extensions"`
}

// CloseRecord is an immutable snapshot written to history when a task is closed
type CloseRecord struct {
	Title          string          `json:"title"`
	WorkItemID     *int            `json:"work_item_id,omitempty"`
	StartedAt      time.Time       `json:"started_at"`
	ClosedAt       time.Time       `json:"closed_at"`
	Estimate       time.Duration   `json:"estimate"`
	Extensions     []time.Duration `json:"extensions"`
	ActualElapsed  time.Duration   `json:"actual_elapsed"`
	PlannedTotal   time.Duration   `json:"planned_total"`
	CompletedHours float64         `json:"completed_hours"`
	RemainingHours float64         `json:"remaining_hours"`
	SyncStatus     SyncStatus      `json:"sync_status"`
	SyncError      string          `json:"sync_error,omitempty"`
}

// TaskService holds the active task (if any) and offers lifecycle operations.
type TaskService struct {
	active *Task
}

func NewTaskService(existing *Task) *TaskService {
	return &TaskService{active: existing}
}

func (s *TaskService) ActiveTask() *Task { return s.active }

func (s *TaskService) StartTask(title string, estimate time.Duration, workItemID *int, startedAt time.Time) (*Task, error) {
	if s.active != nil {
		return nil, ErrActiveTaskExists
	}
	task := &Task{
		Title:      title,
		Estimate:   estimate,
		StartedAt:  startedAt,
		WorkItemID: workItemID,
		Extensions: []time.Duration{},
	}
	s.active = task
	return task, nil
}

func (s *TaskService) ExtendActiveTask(d time.Duration) error {
	if s.active == nil {
		return ErrNoActiveTask
	}
	if d <= 0 {
		return errors.New("extension must be > 0")
	}
	s.active.Extensions = append(s.active.Extensions, d)
	return nil
}

func totalExtensions(ext []time.Duration) time.Duration {
	var total time.Duration
	for _, e := range ext {
		total += e
	}
	return total
}
