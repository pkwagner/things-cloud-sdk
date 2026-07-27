package sync

import (
	"encoding/json"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	things "github.com/arthursoares/things-cloud-sdk"
)

// TestExplicitNullClearsDates is a regression test for stale scheduled dates.
// Things unschedules a task by sending explicit nulls ("sr":null,"tir":null).
// Payload fields are pointers, so such a null is indistinguishable from an
// absent key after decoding; ignoring it left the old date on the task, which
// then surfaced in Today forever. Payloads below are shapes taken from a real
// account's history.
func TestExplicitNullClearsDates(t *testing.T) {
	t.Parallel()

	date := time.Date(2026, 7, 15, 0, 0, 0, 0, time.UTC)
	seed := func() *things.Task {
		return &things.Task{
			UUID:           "task-id",
			Title:          "Task",
			Schedule:       things.TaskScheduleSomeday,
			ScheduledDate:  &date,
			DeadlineDate:   &date,
			CompletionDate: &date,
		}
	}

	cases := []struct {
		name          string
		payload       string
		wantScheduled bool // date still set afterwards
		wantDeadline  bool
	}{
		{
			name:    "explicit nulls clear the schedule",
			payload: `{"st":2,"sr":null,"tir":null,"dd":null}`,
		},
		{
			name:          "absent keys leave dates untouched",
			payload:       `{"tt":"Renamed"}`,
			wantScheduled: true,
			wantDeadline:  true,
		},
		{
			name:          "a value still wins over a null in the pair",
			payload:       `{"sr":null,"tir":1784505600}`,
			wantScheduled: true,
			wantDeadline:  true,
		},
		{
			name:          "clearing only the deadline keeps the schedule",
			payload:       `{"dd":null}`,
			wantScheduled: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			syncer, err := Open(filepath.Join(t.TempDir(), "things.db"), nil)
			if err != nil {
				t.Fatal(err)
			}
			defer syncer.Close()
			if err := syncer.saveTask(seed()); err != nil {
				t.Fatal(err)
			}

			if _, err := syncer.processItems([]things.Item{{
				UUID:   "task-id",
				Kind:   things.ItemKindTask,
				Action: things.ItemActionModified,
				P:      json.RawMessage(tc.payload),
			}}, 0); err != nil {
				t.Fatal(err)
			}

			task, err := syncer.getTask("task-id")
			if err != nil {
				t.Fatal(err)
			}
			if got := task.ScheduledDate != nil; got != tc.wantScheduled {
				t.Errorf("scheduled date set = %v, want %v (%v)", got, tc.wantScheduled, task.ScheduledDate)
			}
			if got := task.DeadlineDate != nil; got != tc.wantDeadline {
				t.Errorf("deadline set = %v, want %v (%v)", got, tc.wantDeadline, task.DeadlineDate)
			}
		})
	}
}

// TestUnscheduledTaskLeavesToday walks the real-world sequence that produced the
// bug: a task is scheduled, then unscheduled. It must fall out of Today and land
// in Anytime rather than linger with a stale date.
func TestUnscheduledTaskLeavesToday(t *testing.T) {
	t.Parallel()
	syncer, err := Open(filepath.Join(t.TempDir(), "things.db"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer syncer.Close()

	item := func(payload string) things.Item {
		return things.Item{
			UUID:   "task-id",
			Kind:   things.ItemKindTask,
			Action: things.ItemActionModified,
			P:      json.RawMessage(payload),
		}
	}
	yesterday := strconv.FormatInt(time.Now().AddDate(0, 0, -1).Unix(), 10)

	// Scheduled for a day that has passed: due, so it shows in Today.
	if _, err := syncer.processItems([]things.Item{
		item(`{"tt":"Task","st":1,"sr":` + yesterday + `,"tir":` + yesterday + `}`),
	}, 0); err != nil {
		t.Fatal(err)
	}
	if tasks, err := syncer.State().TasksInToday(QueryOpts{}); err != nil || len(tasks) != 1 {
		t.Fatalf("expected the due task in Today: %v (err %v)", tasks, err)
	}

	// Unscheduled again: Things sends explicit nulls.
	if _, err := syncer.processItems([]things.Item{
		item(`{"st":1,"sr":null,"tir":null}`),
	}, 1); err != nil {
		t.Fatal(err)
	}
	today, err := syncer.State().TasksInToday(QueryOpts{})
	if err != nil {
		t.Fatal(err)
	}
	if len(today) != 0 {
		t.Fatalf("unscheduled task still in Today: %#v", today[0])
	}
	anytime, err := syncer.State().TasksInAnytime(QueryOpts{})
	if err != nil {
		t.Fatal(err)
	}
	if len(anytime) != 1 {
		t.Fatalf("unscheduled task should be in Anytime, got %d", len(anytime))
	}
}
