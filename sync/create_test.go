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

// TestCreateTaskWritesFullPayload verifies the outbound create and local cache.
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
	if err := things.ValidateUUID(task.UUID); err != nil {
		t.Fatalf("created task UUID is not canonical: %v", err)
	}

	item, ok := body[task.UUID]
	if !ok {
		t.Fatalf("commit body missing task %q: %s", task.UUID, body)
	}
	var wire struct {
		Action int             `json:"t"`
		Kind   string          `json:"e"`
		P      json.RawMessage `json:"p"`
	}
	if err := json.Unmarshal(item, &wire); err != nil {
		t.Fatal(err)
	}
	if wire.Action != int(things.ItemActionCreated) || wire.Kind != string(things.ItemKindTask) {
		t.Fatalf("wire envelope = %#v", wire)
	}

	var payload map[string]json.RawMessage
	if err := json.Unmarshal(wire.P, &payload); err != nil {
		t.Fatal(err)
	}
	assertJSON(t, payload, "tt", `"Buy milk"`)
	assertJSON(t, payload, "st", "2")
	assertJSON(t, payload, "sr", "1784505600")
	assertJSON(t, payload, "tir", "1784505600")
	assertJSON(t, payload, "dd", "null")
	assertJSON(t, payload, "md", "null")
	if len(payload) != 34 {
		t.Errorf("create payload has %d fields, want 34", len(payload))
	}
	if _, ok := payload["cd"]; !ok {
		t.Error("payload missing creation date")
	}

	got, err := syncer.getTask(task.UUID)
	if err != nil || got == nil {
		t.Fatalf("created task not saved locally: %v", err)
	}
	if got.Title != "Buy milk" || got.Schedule != things.TaskScheduleSomeday {
		t.Fatalf("local task = %#v", got)
	}
}

// assertJSON compares a raw JSON field with its expected encoding.
func assertJSON(t *testing.T, fields map[string]json.RawMessage, key, want string) {
	t.Helper()
	if got := string(fields[key]); got != want {
		t.Errorf("payload[%q] = %s, want %s", key, got, want)
	}
}

// TestCreateTaskUsesProbedServerHead verifies writes use the current ancestor
// even when the local cache is already caught up and no items page is fetched.
func TestCreateTaskUsesProbedServerHead(t *testing.T) {
	t.Parallel()

	var ancestor string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/version/1/history/history-id":
			_, _ = io.WriteString(w, `{"latest-server-index":17}`)
		case "/version/1/history/history-id/commit":
			ancestor = r.URL.Query().Get("ancestor-index")
			_, _ = io.WriteString(w, `{"server-head-index":18}`)
		default:
			t.Errorf("unexpected path %q", r.URL.Path)
		}
	}))
	defer server.Close()

	client := things.New(server.URL, "test@example.com", "password")
	syncer, err := Open(filepath.Join(t.TempDir(), "things.db"), client)
	if err != nil {
		t.Fatal(err)
	}
	defer syncer.Close()
	if err := syncer.saveSyncState("history-id", 17); err != nil {
		t.Fatal(err)
	}

	if _, err := syncer.CreateTask("Caught up", things.TaskScheduleInbox, nil, nil, ""); err != nil {
		t.Fatal(err)
	}
	if ancestor != "17" {
		t.Fatalf("ancestor-index = %q, want 17", ancestor)
	}
}
