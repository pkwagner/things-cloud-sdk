package sync

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"sync"
	"testing"

	things "github.com/arthursoares/things-cloud-sdk"
)

// TestSyncFetchesAllPagesNotJustFirst is a regression test for the cursor-advance
// bug: Sync() must walk every page (advancing by LoadedServerIndex), not jump to
// the server head after page 1 and silently drop the rest of history.
//
// The mock serves 5 item-groups across two pages, [0,3) and [3,5). With the bug
// (startIndex = LatestServerIndex), the second request would use start-index=5
// and come back empty, yielding only 3 tasks.
func TestSyncFetchesAllPagesNotJustFirst(t *testing.T) {
	t.Parallel()

	const head = 5 // total item-groups; page size below is 3
	var mu sync.Mutex
	var startIndexes []int

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		// Head probe used by getServerIndex.
		if r.URL.Path == "/version/1/history/history-id" {
			fmt.Fprintf(w, `{"latest-server-index":%d}`, head)
			return
		}
		if r.URL.Path != "/version/1/history/history-id/items" {
			t.Errorf("unexpected path %q", r.URL.Path)
			return
		}
		start, _ := strconv.Atoi(r.URL.Query().Get("start-index"))
		mu.Lock()
		startIndexes = append(startIndexes, start)
		mu.Unlock()

		end := start + 3 // page size 3
		if end > head {
			end = head
		}
		groups := ""
		for i := start; i < end; i++ {
			if groups != "" {
				groups += ","
			}
			groups += fmt.Sprintf(`{"task-%d":{"e":"Task6","t":0,"p":{"tt":"Task %d"}}}`, i, i)
		}
		fmt.Fprintf(w, `{"items":[%s],"current-item-index":%d}`, groups, head)
	}))
	defer server.Close()

	client := things.New(server.URL, "test@example.com", "password")
	syncer, err := Open(filepath.Join(t.TempDir(), "things.db"), client)
	if err != nil {
		t.Fatal(err)
	}
	defer syncer.Close()
	syncer.history = client.HistoryWithID("history-id") // skip OwnHistory/Verify

	if _, err := syncer.Sync(); err != nil {
		t.Fatalf("Sync: %v", err)
	}

	tasks, err := syncer.State().AllTasks(QueryOpts{})
	if err != nil {
		t.Fatal(err)
	}
	if len(tasks) != head {
		t.Fatalf("synced %d tasks, want %d (pages after the first were dropped)", len(tasks), head)
	}

	mu.Lock()
	defer mu.Unlock()
	if got, want := fmt.Sprint(startIndexes), fmt.Sprint([]int{0, 3}); got != want {
		t.Fatalf("item start-index sequence = %s, want %s (must advance by LoadedServerIndex)", got, want)
	}
}
