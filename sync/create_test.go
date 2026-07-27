package sync

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	things "github.com/arthursoares/things-cloud-sdk"
)

// TestCreateTaskWritesFullPayload verifies a create sends an ItemActionCreated
// Task6 with the full field set the desktop app expects: st/sr/tir reflecting the
// schedule and date, "md" null, "cd" present, and that the task is saved locally.
func TestCreateTaskWritesFullPayload(t *testing.T) {
	t.Parallel()

	var body map[string]json.RawMessage
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/version/1/history/history-id/commit" {
			t.Errorf("path = %q", r.URL.Path)
		}
		raw, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(raw, &body); err != nil {
			t.Errorf("decode request: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"server-head-index":18}`)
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

	date := time.Date(2026, 7, 20, 0, 0, 0, 0, time.UTC)
	task, err := syncer.CreateTask("Buy milk", things.TaskScheduleSomeday, &date, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	if task.UUID == "" {
		t.Fatal("created task has no UUID")
	}

	item, ok := body[task.UUID]
	if !ok {
		t.Fatalf("commit body missing task %q: %s", task.UUID, body)
	}
	var wire struct {
		T int             `json:"t"`
		E string          `json:"e"`
		P json.RawMessage `json:"p"`
	}
	if err := json.Unmarshal(item, &wire); err != nil {
		t.Fatal(err)
	}
	if wire.T != int(things.ItemActionCreated) {
		t.Errorf("action = %d, want %d (created)", wire.T, things.ItemActionCreated)
	}
	if wire.E != string(things.ItemKindTask) {
		t.Errorf("kind = %q, want %q", wire.E, things.ItemKindTask)
	}

	var p map[string]json.RawMessage
	if err := json.Unmarshal(wire.P, &p); err != nil {
		t.Fatal(err)
	}
	assertJSON(t, p, "tt", `"Buy milk"`)
	assertJSON(t, p, "st", "2")
	assertJSON(t, p, "sr", "1784505600")
	assertJSON(t, p, "tir", "1784505600")
	assertJSON(t, p, "dd", "null")
	assertJSON(t, p, "md", "null") // creates must send md null
	if _, ok := p["cd"]; !ok {
		t.Error("payload missing cd (creation date)")
	}

	// Saved locally so a subsequent list reflects it.
	got, err := syncer.getTask(task.UUID)
	if err != nil || got == nil {
		t.Fatalf("created task not saved locally: %v", err)
	}
	if got.Title != "Buy milk" || got.Schedule != things.TaskScheduleSomeday {
		t.Fatalf("local task = %#v", got)
	}
}

func assertJSON(t *testing.T, m map[string]json.RawMessage, key, want string) {
	t.Helper()
	if got := string(m[key]); got != want {
		t.Errorf("payload[%q] = %s, want %s", key, got, want)
	}
}
