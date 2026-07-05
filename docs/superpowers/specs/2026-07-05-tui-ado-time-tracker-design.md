# TUI ADO Time Tracker Design

**Date:** 2026-07-05  
**Status:** Approved  
**Stack:** Go + Bubble Tea  
**Primary goal:** Fast daily start/extend/close workflow with reliable ADO time-field sync

## 1. Scope

Build a macOS-first console app (TUI) for personal work-time tracking with exactly one active task at a time. Tasks can be started with or without an ADO work item ID (`#123456`). The app tracks elapsed time, handles estimate overruns with extension prompts, auto-closes on no response, and updates ADO time fields when closing linked tasks.

### In scope
- Start a task with title, estimate, and optional ADO `#id`
- Validate ADO item existence when `#id` is provided
- Overrun prompt with default +1h extension and custom extension option
- Auto-close after 30 minutes of no user response to overrun prompt
- Close flow with optional late linking when task started without `#id`
- ADO update on close for:
  - Completed Work
  - Remaining Work (recalculated)
- Local persistence and crash recovery
- Retry path for failed ADO sync

### Out of scope (v1)
- Multiple concurrent active tasks
- Background daemon/service mode
- Team/shared multi-user workflows
- Rich analytics dashboards

## 2. Architecture

Single-process architecture with clear layers:

1. `tui` layer: Bubble Tea models/views, user input handling, prompts, summaries
2. `core` layer: task lifecycle state machine, timer rules, close/sync orchestration
3. `integrations/ado` layer: ADO validation and update operations
4. `storage` layer: local file persistence with atomic writes

The TUI does not call ADO directly. All business rules and side effects are coordinated through core services.

## 3. Components

### 3.1 TaskService (core)
- Commands: `StartTask`, `ExtendTask`, `CloseTask`, `LinkTask`
- Enforces one-active-task invariant
- Coordinates persistence and integration calls via interfaces

### 3.2 TimerEngine (core)
- Tracks elapsed time from task start timestamp
- Detects estimate overrun
- Triggers overrun prompt state
- Starts and evaluates 30-minute no-response window

### 3.3 CloseFlowCoordinator (core)
- Computes final timing values
- Handles optional link-on-close path if task started without `#id`
- Attempts ADO update when linked
- Marks close result as synced or pending sync

### 3.4 StateStore (storage)
- Loads/saves active task state
- Appends immutable close records to history log
- Uses temp-file + rename semantics for atomicity

### 3.5 AdoClient (integrations)
- Validates work item existence by ID
- Updates Completed Work and Remaining Work fields
- Returns typed failures for retry logic

### 3.6 TUI Model (presentation)
- Start form
- Active task view
- Overrun prompt and extension input
- Close summary and sync result/retry prompt

## 4. Persistence Model

Default base path:

`~/.config/ado-time-tracker`

Overridable via CLI flag or environment variable.

Files:

- `config.json`
  - ADO org/project settings
  - PAT source reference
  - UI defaults (for example: terminal bell enabled/disabled)
- `active_task.json`
  - Current running task and timer state (if any)
  - Overrun prompt state and no-response deadline
- `history.jsonl`
  - Append-only records for closed tasks
  - Includes sync status (`synced` or `pending_sync`)

## 5. Core Data Flow

### 5.1 Start
1. User enters title + estimate + optional `#id`
2. If `#id` exists, validate with ADO before activation
3. Persist `active_task.json`
4. Transition to active view

### 5.2 Run and overrun
1. TimerEngine updates elapsed display
2. When elapsed exceeds estimate, show highlighted prompt + optional bell
3. User chooses:
   - default +1h extension
   - custom extension
   - close now

### 5.3 No-response auto-close
1. After overrun prompt, start 30-minute response window
2. If no response, record extra wait interval
3. Auto-close task locally
4. Attempt ADO sync if linked; otherwise remain local

### 5.4 Close and sync
1. Compute:
   - `actual_elapsed`
   - `planned_total = estimate + approved_extensions`
   - `remaining = max(0, planned_total - actual_elapsed)`
2. If task is unlinked, prompt for optional `#id` linking and validate if provided
3. If linked, update ADO Completed Work + Remaining Work
4. Append close record to `history.jsonl`
5. Clear `active_task.json`

## 6. Error Handling

- Missing/invalid config or PAT:
  - show actionable setup error
  - block ADO operations until corrected
- Start with invalid `#id`:
  - reject start and keep user in start form
- ADO update failure on close:
  - keep task close record as `pending_sync`
  - offer explicit retry flow from TUI
- Storage read/write failures:
  - surface error explicitly
  - do not continue transitions that risk data loss
- Crash recovery:
  - if `active_task.json` exists, restore state on startup and continue from timestamps

No silent failures are allowed for sync or persistence operations.

## 7. Interface Contracts (v1)

### 7.1 Core to storage
- `LoadActiveTask()`
- `SaveActiveTask(task)`
- `ClearActiveTask()`
- `AppendHistory(record)`

### 7.2 Core to ADO
- `ValidateWorkItem(id)`
- `UpdateTimeFields(id, completedWork, remainingWork)`

Core owns calculation of completed/remaining values. ADO client only sends provided values.

## 8. Testing Strategy

### 8.1 Unit tests
- State transitions:
  - start, extend, close, auto-close
  - one-active-task rule
- Remaining-work formula correctness
- No-response timeout behavior
- Storage atomic write + restore behaviors
- ADO payload mapping and typed error propagation

### 8.2 Integration-style tests (mocked ADO)
- Start with valid and invalid linked IDs
- Close linked task with successful update
- Close linked task with failed update resulting in `pending_sync`
- Link-on-close flow for tasks started without ID

### 8.3 TUI smoke coverage
- Start command path
- Overrun prompt path
- Extension selection path
- Close summary and retry action routing

## 9. Acceptance Criteria

v1 is successful when:

1. User can start, extend, and close tasks quickly in TUI with one active task rule enforced
2. Overrun/no-response behavior works exactly as defined (default extension, custom extension, 30-minute auto-close)
3. Linked tasks reliably write Completed Work + recalculated Remaining Work to ADO
4. Failures are explicit and recoverable (`pending_sync` + retry), with no silent data loss
5. Restarting app restores active session state correctly
