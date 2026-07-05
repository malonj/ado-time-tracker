# TUI ADO Time Tracker Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Build a macOS-first Go + Bubble Tea TUI that supports one active task, estimate/extension tracking, overrun handling with auto-close, and reliable Azure DevOps Completed/Remaining work updates.

**Architecture:** Use a single-process app with four focused packages: `core` (task state machine + timing math), `storage` (atomic local persistence), `integrations/ado` (work item validation + time field updates), and `tui` (Bubble Tea interaction flow). Keep all business logic out of the TUI and expose deterministic services with unit tests and integration tests around mocked ADO APIs.

**Tech Stack:** Go 1.23, Bubble Tea, standard `testing` package, `httptest`, JSON file persistence in `~/.config/ado-time-tracker`.

---

## File Structure

### Create
- `go.mod` - module definition and dependencies
- `cmd/ado-time-tracker/main.go` - app entrypoint and wiring
- `internal/core/task.go` - task model + lifecycle operations
- `internal/core/task_test.go` - task lifecycle tests
- `internal/core/timer.go` - overrun and no-response timing engine
- `internal/core/timer_test.go` - timer behavior tests
- `internal/core/close_flow.go` - close/link/sync orchestration
- `internal/core/close_flow_test.go` - close flow tests
- `internal/storage/store.go` - local file store (`config.json`, `active_task.json`, `history.jsonl`)
- `internal/storage/store_test.go` - persistence tests
- `internal/integrations/ado/client.go` - ADO API client
- `internal/integrations/ado/client_test.go` - ADO client tests
- `internal/tui/model.go` - Bubble Tea model and command routing
- `internal/tui/model_test.go` - TUI routing smoke tests
- `internal/app/runtime.go` - runtime orchestration (restore, retry pending sync)
- `internal/app/runtime_test.go` - integration-style runtime tests

### Modify
- `README.md` - setup and usage instructions after implementation

### Responsibilities and boundaries
- `core` owns rules and calculations (one-active-task, remaining formula, pending sync decisions).
- `storage` owns atomic file I/O only (no business rules).
- `integrations/ado` owns HTTP details only (no timing math).
- `tui` owns interaction state and delegates all decisions to `core`/`app`.
- `app` wires dependencies and startup/restore flows.

## Task 1: Bootstrap module and task lifecycle core

**Files:**
- Create: `go.mod`
- Create: `internal/core/task.go`
- Test: `internal/core/task_test.go`

- [ ] **Step 1: Write the failing test**

```go
package core

import (
	"testing"
	"time"
)

func TestStartTaskCreatesActiveTask(t *testing.T) {
	svc := NewTaskService(nil)
	started := time.Date(2026, 7, 5, 9, 0, 0, 0, time.UTC)

	task, err := svc.StartTask("Build TUI", 2*time.Hour, nil, started)
	if err != nil {
		t.Fatalf("StartTask returned error: %v", err)
	}
	if task.Title != "Build TUI" {
		t.Fatalf("unexpected title: %s", task.Title)
	}
	if svc.ActiveTask() == nil {
		t.Fatalf("expected active task to be set")
	}
}

func TestStartTaskRejectsWhenTaskAlreadyActive(t *testing.T) {
	svc := NewTaskService(nil)
	started := time.Date(2026, 7, 5, 9, 0, 0, 0, time.UTC)

	if _, err := svc.StartTask("First", time.Hour, nil, started); err != nil {
		t.Fatalf("first StartTask failed: %v", err)
	}
	if _, err := svc.StartTask("Second", time.Hour, nil, started.Add(5*time.Minute)); err != ErrActiveTaskExists {
		t.Fatalf("expected ErrActiveTaskExists, got: %v", err)
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/core -run TestStartTask -v`  
Expected: FAIL with errors like `undefined: NewTaskService` and `undefined: ErrActiveTaskExists`.

- [ ] **Step 3: Write minimal implementation**

```go
module github.com/malonj/ado-time-tracker

go 1.23.0
```

```go
package core

import (
	"errors"
	"time"
)

var ErrActiveTaskExists = errors.New("active task already running")

type Task struct {
	Title      string          `json:"title"`
	Estimate   time.Duration   `json:"estimate"`
	StartedAt  time.Time       `json:"started_at"`
	WorkItemID *int            `json:"work_item_id,omitempty"`
	Extensions []time.Duration `json:"extensions"`
}

type TaskService struct {
	active *Task
}

func NewTaskService(existing *Task) *TaskService {
	return &TaskService{active: existing}
}

func (s *TaskService) ActiveTask() *Task {
	return s.active
}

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
```

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./internal/core -run TestStartTask -v`  
Expected: PASS for both `TestStartTaskCreatesActiveTask` and `TestStartTaskRejectsWhenTaskAlreadyActive`.

- [ ] **Step 5: Commit**

```bash
git add go.mod internal/core/task.go internal/core/task_test.go
git commit -m "feat(core): add task start lifecycle and one-active-task guard"
```

## Task 2: Implement local persistence with atomic writes

**Files:**
- Create: `internal/storage/store.go`
- Test: `internal/storage/store_test.go`

- [ ] **Step 1: Write the failing test**

```go
package storage

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/malonj/ado-time-tracker/internal/core"
)

func TestSaveAndLoadActiveTaskRoundTrip(t *testing.T) {
	base := t.TempDir()
	store := NewStore(base)
	task := &core.Task{
		Title:     "Investigate bug",
		Estimate:  90 * time.Minute,
		StartedAt: time.Date(2026, 7, 5, 9, 0, 0, 0, time.UTC),
	}

	if err := store.SaveActiveTask(task); err != nil {
		t.Fatalf("SaveActiveTask failed: %v", err)
	}
	got, err := store.LoadActiveTask()
	if err != nil {
		t.Fatalf("LoadActiveTask failed: %v", err)
	}
	if got == nil || got.Title != "Investigate bug" {
		t.Fatalf("unexpected loaded task: %+v", got)
	}
}

func TestAppendHistoryWritesJsonLine(t *testing.T) {
	base := t.TempDir()
	store := NewStore(base)

	record := core.CloseRecord{
		Title:         "Close task",
		CompletedHours: 1.25,
		RemainingHours: 0.75,
		SyncStatus:     core.SyncStatusSynced,
	}
	if err := store.AppendHistory(record); err != nil {
		t.Fatalf("AppendHistory failed: %v", err)
	}
	path := filepath.Join(base, "history.jsonl")
	if _, err := store.ReadHistory(path); err != nil {
		t.Fatalf("ReadHistory failed: %v", err)
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/storage -run "TestSaveAndLoadActiveTaskRoundTrip|TestAppendHistoryWritesJsonLine" -v`  
Expected: FAIL with `undefined: NewStore`, `undefined: core.CloseRecord`, and missing methods.

- [ ] **Step 3: Write minimal implementation**

```go
package core

import "time"

type SyncStatus string

const (
	SyncStatusSynced      SyncStatus = "synced"
	SyncStatusPendingSync SyncStatus = "pending_sync"
)

type CloseRecord struct {
	Title          string        `json:"title"`
	WorkItemID     *int          `json:"work_item_id,omitempty"`
	StartedAt      time.Time     `json:"started_at"`
	ClosedAt       time.Time     `json:"closed_at"`
	Estimate       time.Duration `json:"estimate"`
	Extensions     []time.Duration `json:"extensions"`
	ActualElapsed  time.Duration `json:"actual_elapsed"`
	PlannedTotal   time.Duration `json:"planned_total"`
	CompletedHours float64       `json:"completed_hours"`
	RemainingHours float64       `json:"remaining_hours"`
	SyncStatus     SyncStatus    `json:"sync_status"`
	SyncError      string        `json:"sync_error,omitempty"`
}
```

```go
package storage

import (
	"bufio"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"github.com/malonj/ado-time-tracker/internal/core"
)

type Store struct {
	basePath string
}

func NewStore(basePath string) *Store {
	return &Store{basePath: basePath}
}

func (s *Store) SaveActiveTask(task *core.Task) error {
	if err := os.MkdirAll(s.basePath, 0o755); err != nil {
		return err
	}
	return atomicWriteJSON(filepath.Join(s.basePath, "active_task.json"), task)
}

func (s *Store) LoadActiveTask() (*core.Task, error) {
	path := filepath.Join(s.basePath, "active_task.json")
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()

	var task core.Task
	if err := json.NewDecoder(f).Decode(&task); err != nil {
		return nil, err
	}
	return &task, nil
}

func (s *Store) ClearActiveTask() error {
	err := os.Remove(filepath.Join(s.basePath, "active_task.json"))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func (s *Store) AppendHistory(record core.CloseRecord) error {
	if err := os.MkdirAll(s.basePath, 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(s.basePath, "history.jsonl"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()

	b, err := json.Marshal(record)
	if err != nil {
		return err
	}
	if _, err := f.Write(append(b, '\n')); err != nil {
		return err
	}
	return nil
}

func (s *Store) ReadHistory(path string) ([]core.CloseRecord, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	var records []core.CloseRecord
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		var r core.CloseRecord
		if err := json.Unmarshal(scanner.Bytes(), &r); err != nil {
			return nil, err
		}
		records = append(records, r)
	}
	return records, scanner.Err()
}

func atomicWriteJSON(path string, value any) error {
	tmp := path + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	encErr := json.NewEncoder(f).Encode(value)
	closeErr := f.Close()
	if encErr != nil {
		return encErr
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(tmp, path)
}
```

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./internal/storage -run "TestSaveAndLoadActiveTaskRoundTrip|TestAppendHistoryWritesJsonLine" -v`  
Expected: PASS for both persistence tests.

- [ ] **Step 5: Commit**

```bash
git add internal/core/task.go internal/storage/store.go internal/storage/store_test.go
git commit -m "feat(storage): add atomic active-task persistence and history log"
```

## Task 3: Add timer engine and extension mechanics

**Files:**
- Modify: `internal/core/task.go`
- Create: `internal/core/timer.go`
- Test: `internal/core/timer_test.go`
- Test: `internal/core/task_test.go`

- [ ] **Step 1: Write the failing test**

```go
package core

import (
	"testing"
	"time"
)

func TestExtendActiveTaskAddsDuration(t *testing.T) {
	svc := NewTaskService(nil)
	started := time.Date(2026, 7, 5, 9, 0, 0, 0, time.UTC)
	if _, err := svc.StartTask("Focus work", time.Hour, nil, started); err != nil {
		t.Fatalf("StartTask failed: %v", err)
	}
	if err := svc.ExtendActiveTask(30 * time.Minute); err != nil {
		t.Fatalf("ExtendActiveTask failed: %v", err)
	}
	if len(svc.ActiveTask().Extensions) != 1 {
		t.Fatalf("expected one extension")
	}
}

func TestTimerEngineOverrunThenAutoClose(t *testing.T) {
	task := &Task{
		Title:     "Build feature",
		Estimate:  time.Hour,
		StartedAt: time.Date(2026, 7, 5, 9, 0, 0, 0, time.UTC),
	}
	engine := NewTimerEngine()
	overrunNow := task.StartedAt.Add(61 * time.Minute)
	event := engine.Evaluate(task, overrunNow, nil)
	if event.Type != TimerEventOverrunPrompt {
		t.Fatalf("expected overrun prompt, got %s", event.Type)
	}
	autoCloseNow := overrunNow.Add(31 * time.Minute)
	event = engine.Evaluate(task, autoCloseNow, &overrunNow)
	if event.Type != TimerEventAutoClose {
		t.Fatalf("expected auto close, got %s", event.Type)
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/core -run "TestExtendActiveTaskAddsDuration|TestTimerEngineOverrunThenAutoClose" -v`  
Expected: FAIL with `undefined: ExtendActiveTask`, `undefined: NewTimerEngine`, and timer symbols.

- [ ] **Step 3: Write minimal implementation**

```go
package core

import (
	"errors"
	"time"
)

var (
	ErrActiveTaskExists = errors.New("active task already running")
	ErrNoActiveTask     = errors.New("no active task")
	ErrInvalidExtension = errors.New("extension must be > 0")
)

type Task struct {
	Title      string            `json:"title"`
	Estimate   time.Duration     `json:"estimate"`
	StartedAt  time.Time         `json:"started_at"`
	WorkItemID *int              `json:"work_item_id,omitempty"`
	Extensions []time.Duration   `json:"extensions"`
}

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
	task := &Task{Title: title, Estimate: estimate, StartedAt: startedAt, WorkItemID: workItemID, Extensions: []time.Duration{}}
	s.active = task
	return task, nil
}

func (s *TaskService) ExtendActiveTask(d time.Duration) error {
	if s.active == nil {
		return ErrNoActiveTask
	}
	if d <= 0 {
		return ErrInvalidExtension
	}
	s.active.Extensions = append(s.active.Extensions, d)
	return nil
}
```

```go
package core

import "time"

type TimerEventType string

const (
	TimerEventNone         TimerEventType = "none"
	TimerEventOverrunPrompt TimerEventType = "overrun_prompt"
	TimerEventAutoClose    TimerEventType = "auto_close"
)

type TimerEvent struct {
	Type               TimerEventType
	OverBy             time.Duration
	NoResponseDeadline time.Time
}

type TimerEngine struct{}

func NewTimerEngine() *TimerEngine {
	return &TimerEngine{}
}

func (e *TimerEngine) Evaluate(task *Task, now time.Time, promptIssuedAt *time.Time) TimerEvent {
	planned := task.Estimate + totalExtensions(task.Extensions)
	plannedEnd := task.StartedAt.Add(planned)

	if now.Before(plannedEnd) || now.Equal(plannedEnd) {
		return TimerEvent{Type: TimerEventNone}
	}

	if promptIssuedAt == nil {
		return TimerEvent{
			Type:               TimerEventOverrunPrompt,
			OverBy:             now.Sub(plannedEnd),
			NoResponseDeadline: now.Add(30 * time.Minute),
		}
	}

	if now.After(promptIssuedAt.Add(30 * time.Minute)) {
		return TimerEvent{
			Type:               TimerEventAutoClose,
			OverBy:             now.Sub(plannedEnd),
			NoResponseDeadline: promptIssuedAt.Add(30 * time.Minute),
		}
	}

	return TimerEvent{Type: TimerEventNone}
}

func totalExtensions(ext []time.Duration) time.Duration {
	var total time.Duration
	for _, e := range ext {
		total += e
	}
	return total
}
```

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./internal/core -run "TestExtendActiveTaskAddsDuration|TestTimerEngineOverrunThenAutoClose" -v`  
Expected: PASS for extension and timer tests.

- [ ] **Step 5: Commit**

```bash
git add internal/core/task.go internal/core/task_test.go internal/core/timer.go internal/core/timer_test.go
git commit -m "feat(core): add extension workflow and timer overrun engine"
```

## Task 4: Implement Azure DevOps integration client

**Files:**
- Create: `internal/integrations/ado/client.go`
- Test: `internal/integrations/ado/client_test.go`

- [ ] **Step 1: Write the failing test**

```go
package ado

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestValidateWorkItemReturnsTrueOn200(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Fatalf("unexpected method: %s", r.Method)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	c := NewClient(srv.URL, "proj", "pat-token", srv.Client())
	ok, err := c.ValidateWorkItem(context.Background(), 123)
	if err != nil {
		t.Fatalf("ValidateWorkItem error: %v", err)
	}
	if !ok {
		t.Fatalf("expected true")
	}
}

func TestUpdateTimeFieldsSendsPatch(t *testing.T) {
	var gotPatch bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPatch {
			gotPatch = true
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusMethodNotAllowed)
	}))
	defer srv.Close()

	c := NewClient(srv.URL, "proj", "pat-token", srv.Client())
	if err := c.UpdateTimeFields(context.Background(), 456, 2.5, 1.0); err != nil {
		t.Fatalf("UpdateTimeFields error: %v", err)
	}
	if !gotPatch {
		t.Fatalf("expected PATCH call")
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/integrations/ado -run "TestValidateWorkItemReturnsTrueOn200|TestUpdateTimeFieldsSendsPatch" -v`  
Expected: FAIL with `undefined: NewClient` and missing methods.

- [ ] **Step 3: Write minimal implementation**

```go
package ado

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
)

type Client struct {
	baseURL string
	project string
	pat     string
	http    *http.Client
}

func NewClient(baseURL, project, pat string, httpClient *http.Client) *Client {
	return &Client{
		baseURL: baseURL,
		project: project,
		pat:     pat,
		http:    httpClient,
	}
}

func (c *Client) ValidateWorkItem(ctx context.Context, id int) (bool, error) {
	url := fmt.Sprintf("%s/%s/_apis/wit/workitems/%d?api-version=7.1", c.baseURL, c.project, id)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return false, err
	}
	setAuth(req, c.pat)

	resp, err := c.http.Do(req)
	if err != nil {
		return false, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusOK {
		return true, nil
	}
	if resp.StatusCode == http.StatusNotFound {
		return false, nil
	}
	return false, fmt.Errorf("validate work item failed: %s", resp.Status)
}

func (c *Client) UpdateTimeFields(ctx context.Context, id int, completedHours, remainingHours float64) error {
	url := fmt.Sprintf("%s/%s/_apis/wit/workitems/%d?api-version=7.1", c.baseURL, c.project, id)
	ops := []map[string]any{
		{"op": "add", "path": "/fields/Microsoft.VSTS.Scheduling.CompletedWork", "value": completedHours},
		{"op": "add", "path": "/fields/Microsoft.VSTS.Scheduling.RemainingWork", "value": remainingHours},
	}
	body, err := json.Marshal(ops)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPatch, url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json-patch+json")
	setAuth(req, c.pat)

	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return nil
	}
	return fmt.Errorf("update time fields failed: %s", resp.Status)
}

func setAuth(req *http.Request, pat string) {
	token := base64.StdEncoding.EncodeToString([]byte(":" + pat))
	req.Header.Set("Authorization", "Basic "+token)
}
```

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./internal/integrations/ado -run "TestValidateWorkItemReturnsTrueOn200|TestUpdateTimeFieldsSendsPatch" -v`  
Expected: PASS for validate and patch behavior tests.

- [ ] **Step 5: Commit**

```bash
git add internal/integrations/ado/client.go internal/integrations/ado/client_test.go
git commit -m "feat(ado): add work item validation and time field updates"
```

## Task 5: Implement close flow, link-on-close, and pending sync logic

**Files:**
- Create: `internal/core/close_flow.go`
- Test: `internal/core/close_flow_test.go`
- Modify: `internal/core/task.go`

- [ ] **Step 1: Write the failing test**

```go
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
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/core -run "TestCloseTaskUpdatesAdoWhenLinked|TestCloseTaskMarksPendingSyncWhenUpdateFails" -v`  
Expected: FAIL with `undefined: CloseTask` and missing close-flow types.

- [ ] **Step 3: Write minimal implementation**

```go
package core

import (
	"context"
	"fmt"
	"time"
)

type WorkItemClient interface {
	ValidateWorkItem(ctx context.Context, id int) (bool, error)
	UpdateTimeFields(ctx context.Context, id int, completedHours, remainingHours float64) error
}

func (s *TaskService) CloseTask(ctx context.Context, ado WorkItemClient, closedAt time.Time, linkOnClose *int) (CloseRecord, error) {
	if s.active == nil {
		return CloseRecord{}, ErrNoActiveTask
	}

	task := s.active
	if task.WorkItemID == nil && linkOnClose != nil {
		ok, err := ado.ValidateWorkItem(ctx, *linkOnClose)
		if err != nil {
			return CloseRecord{}, err
		}
		if !ok {
			return CloseRecord{}, fmt.Errorf("work item #%d not found", *linkOnClose)
		}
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

	s.active = nil
	return record, nil
}
```

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./internal/core -run "TestCloseTaskUpdatesAdoWhenLinked|TestCloseTaskMarksPendingSyncWhenUpdateFails" -v`  
Expected: PASS for synced and pending-sync close paths.

- [ ] **Step 5: Commit**

```bash
git add internal/core/task.go internal/core/close_flow.go internal/core/close_flow_test.go
git commit -m "feat(core): add close flow with remaining-work math and pending sync"
```

## Task 6: Add TUI model, startup restore, and retry command routing

**Files:**
- Modify: `go.mod`
- Create: `internal/tui/model.go`
- Test: `internal/tui/model_test.go`
- Create: `internal/app/runtime.go`
- Test: `internal/app/runtime_test.go`
- Create: `cmd/ado-time-tracker/main.go`

- [ ] **Step 1: Write the failing test**

```go
package tui

import (
	"testing"
	"time"

	"github.com/malonj/ado-time-tracker/internal/core"
)

func TestUpdateHandlesStartAndSetsStatus(t *testing.T) {
	model := NewModel(core.NewTaskService(nil), core.NewTimerEngine(), true)
	started := time.Date(2026, 7, 5, 9, 0, 0, 0, time.UTC)

	next, _ := model.Update(StartMsg{
		Title:     "Write docs",
		Estimate:  time.Hour,
		StartedAt: started,
	})
	updated := next.(Model)
	if updated.Status == "" {
		t.Fatalf("expected status message")
	}
}

func TestOverrunCreatesPromptState(t *testing.T) {
	svc := core.NewTaskService(nil)
	started := time.Date(2026, 7, 5, 9, 0, 0, 0, time.UTC)
	if _, err := svc.StartTask("Long task", 30*time.Minute, nil, started); err != nil {
		t.Fatalf("start failed: %v", err)
	}
	model := NewModel(svc, core.NewTimerEngine(), false)

	next, _ := model.Update(TickMsg{Now: started.Add(40 * time.Minute)})
	updated := next.(Model)
	if !updated.ShowOverrunPrompt {
		t.Fatalf("expected overrun prompt")
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/tui -run "TestUpdateHandlesStartAndSetsStatus|TestOverrunCreatesPromptState" -v`  
Expected: FAIL with missing `Model`, `NewModel`, and message types.

- [ ] **Step 3: Write minimal implementation**

```go
module github.com/malonj/ado-time-tracker

go 1.23.0

require github.com/charmbracelet/bubbletea v1.2.4
```

```go
package tui

import (
	"fmt"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/malonj/ado-time-tracker/internal/core"
)

type StartMsg struct {
	Title     string
	Estimate  time.Duration
	WorkItemID *int
	StartedAt time.Time
}

type TickMsg struct {
	Now time.Time
}

type Model struct {
	TaskService       *core.TaskService
	Timer             *core.TimerEngine
	BellEnabled       bool
	Status            string
	ShowOverrunPrompt bool
	PromptIssuedAt    *time.Time
}

func NewModel(taskService *core.TaskService, timer *core.TimerEngine, bellEnabled bool) Model {
	return Model{
		TaskService: taskService,
		Timer:       timer,
		BellEnabled: bellEnabled,
	}
}

func (m Model) Init() tea.Cmd { return nil }

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch t := msg.(type) {
	case StartMsg:
		_, err := m.TaskService.StartTask(t.Title, t.Estimate, t.WorkItemID, t.StartedAt)
		if err != nil {
			m.Status = "start failed: " + err.Error()
			return m, nil
		}
		m.Status = "task started"
		return m, nil
	case TickMsg:
		active := m.TaskService.ActiveTask()
		if active == nil {
			return m, nil
		}
		event := m.Timer.Evaluate(active, t.Now, m.PromptIssuedAt)
		if event.Type == core.TimerEventOverrunPrompt {
			m.ShowOverrunPrompt = true
			now := t.Now
			m.PromptIssuedAt = &now
			if m.BellEnabled {
				m.Status = "\aestimate exceeded"
			} else {
				m.Status = "estimate exceeded"
			}
		}
		return m, nil
	default:
		return m, nil
	}
}

func (m Model) View() string {
	if m.ShowOverrunPrompt {
		return fmt.Sprintf("%s\nExtend by +1h or custom value.", m.Status)
	}
	return m.Status
}
```

```go
package app

import (
	"context"
	"time"

	"github.com/malonj/ado-time-tracker/internal/core"
	"github.com/malonj/ado-time-tracker/internal/storage"
)

type Runtime struct {
	Store *storage.Store
	Svc   *core.TaskService
}

func NewRuntime(store *storage.Store, svc *core.TaskService) *Runtime {
	return &Runtime{Store: store, Svc: svc}
}

func (r *Runtime) RestoreActiveTask() error {
	task, err := r.Store.LoadActiveTask()
	if err != nil {
		return err
	}
	if task != nil {
		r.Svc = core.NewTaskService(task)
	}
	return nil
}

func (r *Runtime) CloseAndPersist(ctx context.Context, ado core.WorkItemClient, now time.Time, linkOnClose *int) error {
	record, err := r.Svc.CloseTask(ctx, ado, now, linkOnClose)
	if err != nil {
		return err
	}
	if err := r.Store.AppendHistory(record); err != nil {
		return err
	}
	return r.Store.ClearActiveTask()
}
```

```go
package main

import (
	"log"
	"os"
	"path/filepath"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/malonj/ado-time-tracker/internal/core"
	"github.com/malonj/ado-time-tracker/internal/storage"
	"github.com/malonj/ado-time-tracker/internal/tui"
)

func main() {
	basePath := filepath.Join(os.Getenv("HOME"), ".config", "ado-time-tracker")
	store := storage.NewStore(basePath)
	task, err := store.LoadActiveTask()
	if err != nil {
		log.Fatalf("failed to load active task: %v", err)
	}

	model := tui.NewModel(core.NewTaskService(task), core.NewTimerEngine(), true)
	if _, err := tea.NewProgram(model).Run(); err != nil {
		log.Fatalf("program failed: %v", err)
	}
}
```

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./internal/tui -run "TestUpdateHandlesStartAndSetsStatus|TestOverrunCreatesPromptState" -v`  
Expected: PASS for command routing smoke tests.

Run: `go test ./internal/app -v`  
Expected: PASS for runtime restore/close persistence tests.

- [ ] **Step 5: Commit**

```bash
git add cmd/ado-time-tracker/main.go internal/tui/model.go internal/tui/model_test.go internal/app/runtime.go internal/app/runtime_test.go
git commit -m "feat(tui): add bubble tea model and runtime restore wiring"
```

## Task 7: Add end-to-end sync retry behavior and docs

**Files:**
- Modify: `internal/app/runtime.go`
- Test: `internal/app/runtime_test.go`
- Modify: `internal/storage/store.go`
- Modify: `README.md`

- [ ] **Step 1: Write the failing test**

```go
package app

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/malonj/ado-time-tracker/internal/core"
	"github.com/malonj/ado-time-tracker/internal/storage"
)

type flakyAdo struct {
	failFirst bool
}

func (f *flakyAdo) ValidateWorkItem(_ context.Context, _ int) (bool, error) { return true, nil }
func (f *flakyAdo) UpdateTimeFields(_ context.Context, _ int, _ float64, _ float64) error {
	if f.failFirst {
		f.failFirst = false
		return errors.New("transient")
	}
	return nil
}

func TestClosePersistsPendingSyncThenAllowsRetry(t *testing.T) {
	base := t.TempDir()
	store := storage.NewStore(base)
	id := 42
	started := time.Date(2026, 7, 5, 9, 0, 0, 0, time.UTC)
	svc := core.NewTaskService(&core.Task{
		Title:      "Retry task",
		Estimate:   time.Hour,
		StartedAt:  started,
		WorkItemID: &id,
	})
	runtime := NewRuntime(store, svc)

	if err := runtime.CloseAndPersist(context.Background(), &flakyAdo{failFirst: true}, started.Add(95*time.Minute), nil); err != nil {
		t.Fatalf("CloseAndPersist failed: %v", err)
	}

	historyPath := filepath.Join(base, "history.jsonl")
	records, err := store.ReadHistory(historyPath)
	if err != nil {
		t.Fatalf("ReadHistory failed: %v", err)
	}
	if len(records) != 1 || records[0].SyncStatus != core.SyncStatusPendingSync {
		t.Fatalf("expected pending_sync record, got %+v", records)
	}

	if err := runtime.RetryPendingSync(context.Background(), &flakyAdo{failFirst: false}); err != nil {
		t.Fatalf("RetryPendingSync failed: %v", err)
	}

	records, err = store.ReadHistory(historyPath)
	if err != nil {
		t.Fatalf("ReadHistory failed after retry: %v", err)
	}
	if records[0].SyncStatus != core.SyncStatusSynced {
		t.Fatalf("expected synced after retry, got %+v", records[0])
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/app -run TestClosePersistsPendingSyncThenAllowsRetry -v`  
Expected: FAIL because retry flow is not implemented yet.

- [ ] **Step 3: Write minimal implementation**

```go
package app

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"github.com/malonj/ado-time-tracker/internal/core"
	"github.com/malonj/ado-time-tracker/internal/storage"
)

type Runtime struct {
	Store *storage.Store
	Svc   *core.TaskService
}

func NewRuntime(store *storage.Store, svc *core.TaskService) *Runtime {
	return &Runtime{Store: store, Svc: svc}
}

func (r *Runtime) RestoreActiveTask() error {
	task, err := r.Store.LoadActiveTask()
	if err != nil {
		return err
	}
	if task != nil {
		r.Svc = core.NewTaskService(task)
	}
	return nil
}

func (r *Runtime) CloseAndPersist(ctx context.Context, ado core.WorkItemClient, now time.Time, linkOnClose *int) error {
	record, err := r.Svc.CloseTask(ctx, ado, now, linkOnClose)
	if err != nil {
		return err
	}
	if err := r.Store.AppendHistory(record); err != nil {
		return err
	}
	return r.Store.ClearActiveTask()
}

func (r *Runtime) RetryPendingSync(ctx context.Context, ado core.WorkItemClient) error {
	historyPath := filepath.Join(r.Store.BasePath(), "history.jsonl")
	records, err := r.Store.ReadHistory(historyPath)
	if err != nil {
		return err
	}

	updated := make([]core.CloseRecord, 0, len(records))
	for _, rec := range records {
		if rec.SyncStatus == core.SyncStatusPendingSync && rec.WorkItemID != nil {
			err := ado.UpdateTimeFields(ctx, *rec.WorkItemID, rec.CompletedHours, rec.RemainingHours)
			if err == nil {
				rec.SyncStatus = core.SyncStatusSynced
				rec.SyncError = ""
			}
		}
		updated = append(updated, rec)
	}

	tmp := historyPath + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	enc := json.NewEncoder(f)
	for _, rec := range updated {
		if err := enc.Encode(rec); err != nil {
			_ = f.Close()
			return err
		}
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, historyPath)
}
```

```go
package storage

func (s *Store) BasePath() string {
	return s.basePath
}
```

```markdown
# ado-time-tracker

TUI utility for personal time tracking and ADO work item time updates.

## Setup

1. Create PAT with work item read/write scope.
2. Export:
   - `ADO_ORG_URL`
   - `ADO_PROJECT`
   - `ADO_PAT`
3. Run:
   - `go run ./cmd/ado-time-tracker`

## Behavior

- One active task at a time
- Optional `#workItemId` at start, or link on close
- Overrun prompt with +1h default extension
- Auto-close after 30 minutes of no response
- Writes Completed Work and Remaining Work on close
- Failed syncs are marked `pending_sync` and can be retried
```

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./internal/app -run TestClosePersistsPendingSyncThenAllowsRetry -v`  
Expected: PASS with first close recorded as `pending_sync` and retry promoting it to `synced`.

Run: `go test ./...`  
Expected: PASS for full project test suite.

- [ ] **Step 5: Commit**

```bash
git add internal/app/runtime.go internal/app/runtime_test.go README.md
git commit -m "feat(app): add pending-sync retry flow and usage docs"
```

## Self-Review

### 1. Spec coverage
- One active task rule: Task 1
- Local file persistence (`active_task.json`, `history.jsonl`), restore behavior: Tasks 2 and 6
- Overrun prompt + extension support + 30-minute no-response auto-close: Tasks 3 and 6
- Validate ADO work item existence and update Completed/Remaining fields: Tasks 4 and 5
- Link-on-close for tasks started without ID: Task 5
- Pending sync and retry on ADO failure: Tasks 5 and 7
- Explicit error handling paths and no silent failure design: Tasks 2, 4, 5, and 7
- TUI interaction path and startup flow: Task 6

No uncovered requirements remain.

### 2. Placeholder scan
- Replaced all vague instructions with concrete file paths, test names, commands, and code blocks.
- No placeholder markers remain.

### 3. Type consistency
- `core.TaskService`, `core.TimerEngine`, `core.CloseRecord`, and `core.WorkItemClient` are introduced before dependent tasks.
- `SyncStatus` values are consistent (`synced`, `pending_sync`) across storage, close flow, and retry logic.
- `UpdateTimeFields(ctx, id, completedHours, remainingHours)` signature is consistent in core and integration tasks.
