package sync

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	things "github.com/arthursoares/things-cloud-sdk"
)

// TestTaskMutationsWriteAndUpdateLocalState verifies the mutation API.
func TestTaskMutationsWriteAndUpdateLocalState(t *testing.T) {
	t.Parallel()

	var rawBody []byte
	requestCount := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/version/1/history/history-id/commit" {
			t.Errorf("path = %q", r.URL.Path)
		}
		wantIndex := 17 + requestCount
		if got := r.URL.Query().Get("ancestor-index"); got != fmt.Sprint(wantIndex) {
			t.Errorf("ancestor-index = %q, want %d", got, wantIndex)
		}
		var err error
		rawBody, err = io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read request: %v", err)
		}
		requestCount++
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"server-head-index":%d}`, 17+requestCount)
	}))
	defer server.Close()

	client := things.New(server.URL, "test@example.com", "password")
	syncer, err := Open(filepath.Join(t.TempDir(), "things.db"), client)
	if err != nil {
		t.Fatal(err)
	}
	defer syncer.Close()
	syncer.history = client.HistoryWithID("history-id")
	syncer.history.LatestServerIndex = 17
	taskID := things.NewUUID()
	if err := syncer.saveTask(&things.Task{UUID: taskID, Title: "Task"}); err != nil {
		t.Fatal(err)
	}

	if err := syncer.SetTaskStatus(taskID, things.TaskStatusCompleted); err != nil {
		t.Fatal(err)
	}
	assertMutationPayload(t, rawBody, taskID, `"ss":3`, `"sp":`)
	task, err := syncer.getTask(taskID)
	if err != nil || task.Status != things.TaskStatusCompleted || task.CompletionDate == nil {
		t.Fatalf("completed local task = %#v, err %v", task, err)
	}

	if err := syncer.SetTaskStatus(taskID, things.TaskStatusPending); err != nil {
		t.Fatal(err)
	}
	assertMutationPayload(t, rawBody, taskID, `"sp":null`)
	task, _ = syncer.getTask(taskID)
	if task.Status != things.TaskStatusPending || task.CompletionDate != nil {
		t.Fatalf("reopened local task = %#v", task)
	}

	if err := syncer.TrashTask(taskID); err != nil {
		t.Fatal(err)
	}
	assertMutationPayload(t, rawBody, taskID, `"tr":true`)
	task, _ = syncer.getTask(taskID)
	if !task.InTrash {
		t.Fatalf("trashed local task = %#v", task)
	}

	title := "Updated"
	note := "Two\nlines"
	if err := syncer.UpdateTask(taskID, TaskUpdate{
		Title: &title,
		Note:  &note,
		Scheduling: &TaskScheduling{
			Schedule: things.TaskScheduleSomeday,
		},
		DeadlineSet: true,
	}); err != nil {
		t.Fatal(err)
	}
	assertMutationPayload(t, rawBody, taskID,
		`"tt":"Updated"`, `"st":2`, `"sr":null`, `"tir":null`, `"dd":null`, `"v":"Two\nlines"`)
	task, _ = syncer.getTask(taskID)
	if task.Title != title || task.Note != note || task.Schedule != things.TaskScheduleSomeday || task.ScheduledDate != nil || task.DeadlineDate != nil {
		t.Fatalf("updated local task = %#v", task)
	}
}

// assertMutationPayload checks the envelope and selected payload fragments.
func assertMutationPayload(t *testing.T, raw []byte, taskID string, fragments ...string) {
	t.Helper()
	var body map[string]struct {
		Kind   things.ItemKind   `json:"e"`
		Action things.ItemAction `json:"t"`
		P      json.RawMessage   `json:"p"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatal(err)
	}
	written, ok := body[taskID]
	if !ok || written.Kind != things.ItemKindTask || written.Action != things.ItemActionModified {
		t.Fatalf("mutation envelope = %#v", body)
	}
	for _, fragment := range fragments {
		if !strings.Contains(string(written.P), fragment) {
			t.Errorf("payload missing %s: %s", fragment, written.P)
		}
	}
}

// TestSetTaskStatusRejectsUnknownStatus verifies unknown states are rejected.
func TestSetTaskStatusRejectsUnknownStatus(t *testing.T) {
	t.Parallel()
	syncer := &Syncer{}
	if err := syncer.SetTaskStatus(things.NewUUID(), things.TaskStatus(1)); err == nil {
		t.Fatal("expected unsupported status error")
	}
}
