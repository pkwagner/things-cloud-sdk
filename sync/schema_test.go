package sync

import (
	"path/filepath"
	"testing"

	things "github.com/arthursoares/things-cloud-sdk"
)

// TestMigration3DropsCachedData verifies that reopening a pre-v3 database throws
// away the cached rows (which may hold truncated history and stale dates) and
// leaves a usable empty schema, so the next Sync() rebuilds from the server.
func TestMigration3DropsCachedData(t *testing.T) {
	t.Parallel()
	dbPath := filepath.Join(t.TempDir(), "old.db")

	// Create a DB and simulate an old (v2) install with a cursor pinned ahead.
	s1, err := Open(dbPath, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s1.db.Exec(`UPDATE schema_version SET version = 2`); err != nil {
		t.Fatal(err)
	}
	if err := s1.saveSyncState("history-id", 10951); err != nil {
		t.Fatal(err)
	}
	if _, err := s1.db.Exec(`INSERT INTO change_log (server_index, synced_at, change_type, entity_type, entity_uuid)
		VALUES (1, 0, 'x', 'task', 'u')`); err != nil {
		t.Fatal(err)
	}
	if err := s1.saveTask(&things.Task{UUID: "ghost", Title: "Stale row"}); err != nil {
		t.Fatal(err)
	}
	s1.Close()

	// Reopen: migrate() must run migration3.
	s2, err := Open(dbPath, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s2.Close()

	if _, idx, _ := s2.getSyncState(); idx != 0 {
		t.Fatalf("sync cursor = %d, want 0 (should be reset)", idx)
	}
	var n int
	if err := s2.db.QueryRow(`SELECT COUNT(*) FROM change_log`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("change_log has %d rows, want 0", n)
	}
	if err := s2.db.QueryRow(`SELECT COUNT(*) FROM tasks`).Scan(&n); err != nil {
		t.Fatal(err) // the table must exist again, and be empty
	}
	if n != 0 {
		t.Fatalf("tasks has %d rows, want 0 (cached data should be dropped)", n)
	}
	// The recreated schema must be usable.
	if err := s2.saveTask(&things.Task{UUID: "fresh", Title: "New"}); err != nil {
		t.Fatalf("schema not usable after migration: %v", err)
	}
	var v int
	if err := s2.db.QueryRow(`SELECT version FROM schema_version`).Scan(&v); err != nil {
		t.Fatal(err)
	}
	if v != schemaVersion {
		t.Fatalf("schema version = %d, want %d", v, schemaVersion)
	}
}
