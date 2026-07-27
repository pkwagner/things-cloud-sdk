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

// TestSetTaskStatusWritesAndUpdatesLocalState verifies the outbound mutation and cache update.
func TestSetTaskStatusWritesAndUpdatesLocalState(t *testing.T) {
	t.Parallel()

	var body map[string]struct {
		Kind   things.ItemKind              `json:"e"`
		Action things.ItemAction            `json:"t"`
		P      things.TaskActionItemPayload `json:"p"`
	}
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
		if err := json.Unmarshal(rawBody, &body); err != nil {
			t.Errorf("decode request: %v", err)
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
	if err := syncer.saveTask(&things.Task{UUID: "task-id", Title: "Task"}); err != nil {
		t.Fatal(err)
	}

	if err := syncer.SetTaskStatus("task-id", things.TaskStatusCompleted); err != nil {
		t.Fatal(err)
	}

	written, ok := body["task-id"]
	if !ok {
		t.Fatalf("request body = %#v", body)
	}
	if written.Kind != things.ItemKindTask || written.Action != things.ItemActionModified {
		t.Fatalf("item = %#v", written)
	}
	if written.P.Status == nil || *written.P.Status != things.TaskStatusCompleted {
		t.Fatalf("status payload = %#v", written.P.Status)
	}
	if written.P.ModificationDate == nil || written.P.CompletionDate == nil {
		t.Fatalf("date payloads missing: %#v", written.P)
	}

	task, err := syncer.getTask("task-id")
	if err != nil {
		t.Fatal(err)
	}
	if task.Status != things.TaskStatusCompleted || task.CompletionDate == nil {
		t.Fatalf("local task = %#v", task)
	}

	if err := syncer.SetTaskStatus("task-id", things.TaskStatusPending); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(rawBody), `"sp":null`) {
		t.Fatalf("reopen payload does not clear completion date: %s", rawBody)
	}
	task, err = syncer.getTask("task-id")
	if err != nil {
		t.Fatal(err)
	}
	if task.Status != things.TaskStatusPending || task.CompletionDate != nil {
		t.Fatalf("reopened local task = %#v", task)
	}

	if err := syncer.TrashTask("task-id"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(rawBody), `"tr":true`) {
		t.Fatalf("trash payload = %s", rawBody)
	}
	task, err = syncer.getTask("task-id")
	if err != nil {
		t.Fatal(err)
	}
	if !task.InTrash {
		t.Fatalf("trashed local task = %#v", task)
	}

	title := "Updated"
	note := "Two\nlines"
	if err := syncer.UpdateTask("task-id", TaskUpdate{
		Title: &title,
		Note:  &note,
		Scheduling: &TaskScheduling{
			Schedule: things.TaskScheduleSomeday,
		},
		DeadlineSet: true,
	}); err != nil {
		t.Fatal(err)
	}
	payload := string(rawBody)
	for _, field := range []string{`"tt":"Updated"`, `"st":2`, `"sr":null`, `"tir":null`, `"dd":null`, `"v":"Two\nlines"`} {
		if !strings.Contains(payload, field) {
			t.Fatalf("update payload missing %s: %s", field, payload)
		}
	}
	task, err = syncer.getTask("task-id")
	if err != nil {
		t.Fatal(err)
	}
	if task.Title != title || task.Note != note || task.Schedule != things.TaskScheduleSomeday || task.ScheduledDate != nil || task.DeadlineDate != nil {
		t.Fatalf("updated local task = %#v", task)
	}
}

// TestSetTaskStatusRejectsUnknownStatus verifies unknown states are rejected.
func TestSetTaskStatusRejectsUnknownStatus(t *testing.T) {
	t.Parallel()
	syncer := &Syncer{}
	if err := syncer.SetTaskStatus("task-id", things.TaskStatus(1)); err == nil {
		t.Fatal("expected unsupported status error")
	}
}
