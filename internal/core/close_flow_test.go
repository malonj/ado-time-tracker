package core

import (
	"context"
	"errors"
	"testing"
	"time"
)

type fakeAdo struct {
	validateOK bool
	updateErr  error
}

func (f *fakeAdo) ValidateWorkItem(_ context.Context, _ int) (bool, error) { return f.validateOK, nil }
func (f *fakeAdo) UpdateTimeFields(_ context.Context, _ int, _ float64, _ float64) error {
	return f.updateErr
}

func TestCloseTaskUpdatesAdoWhenLinked(t *testing.T) {
	id := 1001
	svc := NewTaskService(&Task{
		Title:      "Implement close flow",
		Estimate:   2 * time.Hour,
		StartedAt:  time.Date(2026, 7, 5, 9, 0, 0, 0, time.UTC),
		WorkItemID: &id,
	})
	ado := &fakeAdo{validateOK: true}
	record, err := svc.CloseTask(context.Background(), ado, time.Date(2026, 7, 5, 10, 30, 0, 0, time.UTC), nil)
	if err != nil {
		t.Fatalf("CloseTask error: %v", err)
	}
	if record.SyncStatus != SyncStatusSynced {
		t.Fatalf("expected synced, got %s", record.SyncStatus)
	}
}

func TestCloseTaskMarksPendingSyncWhenUpdateFails(t *testing.T) {
	id := 1002
	svc := NewTaskService(&Task{
		Title:      "Sync retry",
		Estimate:   time.Hour,
		StartedAt:  time.Date(2026, 7, 5, 9, 0, 0, 0, time.UTC),
		WorkItemID: &id,
	})
	ado := &fakeAdo{validateOK: true, updateErr: errors.New("temporary failure")}
	record, err := svc.CloseTask(context.Background(), ado, time.Date(2026, 7, 5, 10, 10, 0, 0, time.UTC), nil)
	if err != nil {
		t.Fatalf("CloseTask error: %v", err)
	}
	if record.SyncStatus != SyncStatusPendingSync {
		t.Fatalf("expected pending_sync, got %s", record.SyncStatus)
	}
}

func TestCloseTaskLinksOnCloseWhenUnlinkedAndValidationSucceeds(t *testing.T) {
	id := 2001
	svc := NewTaskService(&Task{
		Title:     "Link on close",
		Estimate:  time.Hour,
		StartedAt: time.Date(2026, 7, 5, 9, 0, 0, 0, time.UTC),
		// WorkItemID: nil,
	})
	ado := &fakeAdo{validateOK: true}

	link := id
	record, err := svc.CloseTask(context.Background(), ado, time.Date(2026, 7, 5, 10, 0, 0, 0, time.UTC), &link)
	if err != nil {
		t.Fatalf("CloseTask error: %v", err)
	}
	if record.WorkItemID == nil || *record.WorkItemID != id {
		t.Fatalf("expected record to be linked to %d, got %v", id, record.WorkItemID)
	}
	if record.SyncStatus != SyncStatusSynced {
		t.Fatalf("expected synced after successful update, got %s", record.SyncStatus)
	}
}
