package core

import (
	"context"
	"fmt"
	"time"
)

// WorkItemClient defines the ADO interaction required by core close flow.
type WorkItemClient interface {
	ValidateWorkItem(ctx context.Context, id int) (bool, error)
	UpdateTimeFields(ctx context.Context, id int, completedHours, remainingHours float64) error
}

// CloseTask closes the active task, optionally linking it to a work item and
// attempting to update ADO time fields. Returns a CloseRecord describing the
// closed session and any sync status details.
func (s *TaskService) CloseTask(ctx context.Context, ado WorkItemClient, closedAt time.Time, linkOnClose *int) (CloseRecord, error) {
	if s.active == nil {
		return CloseRecord{}, ErrNoActiveTask
	}

	task := s.active

	// If task is not linked but user requested linking on close, validate first.
	if task.WorkItemID == nil && linkOnClose != nil {
		ok, err := ado.ValidateWorkItem(ctx, *linkOnClose)
		if err != nil {
			return CloseRecord{}, err
		}
		if !ok {
			return CloseRecord{}, fmt.Errorf("work item #%d not found", *linkOnClose)
		}
		// attach the link
		task.WorkItemID = linkOnClose
	}

	plannedTotal := task.Estimate + totalExtensions(task.Extensions)
	actual := closedAt.Sub(task.StartedAt)
	if actual < 0 {
		actual = 0
	}
	remaining := plannedTotal - actual
	if remaining < 0 {
		remaining = 0
	}

	record := CloseRecord{
		Title:          task.Title,
		WorkItemID:     task.WorkItemID,
		StartedAt:      task.StartedAt,
		ClosedAt:       closedAt,
		Estimate:       task.Estimate,
		Extensions:     append([]time.Duration{}, task.Extensions...),
		ActualElapsed:  actual,
		PlannedTotal:   plannedTotal,
		CompletedHours: actual.Hours(),
		RemainingHours: remaining.Hours(),
		SyncStatus:     SyncStatusSynced,
	}

	if task.WorkItemID != nil {
		if err := ado.UpdateTimeFields(ctx, *task.WorkItemID, record.CompletedHours, record.RemainingHours); err != nil {
			record.SyncStatus = SyncStatusPendingSync
			record.SyncError = err.Error()
		}
	}

	// clear active task
	s.active = nil
	return record, nil
}
