package sync

import (
	"path/filepath"
	"testing"
	"time"

	things "github.com/arthursoares/things-cloud-sdk"
)

// TestViewMembershipByScheduleAndDate pins the Today/Anytime/Upcoming/Someday
// mapping. Today is decided by the date having arrived, in either start bucket:
// a deferred task whose day has come is due even before a device flips it to
// started, and a started task keeps carrying over until it is done.
func TestViewMembershipByScheduleAndDate(t *testing.T) {
	t.Parallel()
	syncer, err := Open(filepath.Join(t.TempDir(), "things.db"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer syncer.Close()

	now := time.Now()
	today := time.Date(now.Year(), now.Month(), now.Day(), 6, 0, 0, 0, now.Location())
	yesterday := today.AddDate(0, 0, -1)
	future := today.AddDate(0, 0, 7)

	seed := []*things.Task{
		{UUID: "started-today", Schedule: things.TaskScheduleAnytime, ScheduledDate: &today},
		{UUID: "started-carried", Schedule: things.TaskScheduleAnytime, ScheduledDate: &yesterday},
		{UUID: "deferred-due", Schedule: things.TaskScheduleSomeday, ScheduledDate: &yesterday},
		{UUID: "deferred-future", Schedule: things.TaskScheduleSomeday, ScheduledDate: &future},
		{UUID: "anytime", Schedule: things.TaskScheduleAnytime},
		{UUID: "someday", Schedule: things.TaskScheduleSomeday},
	}
	for _, task := range seed {
		if err := syncer.saveTask(task); err != nil {
			t.Fatal(err)
		}
	}

	state := syncer.State()
	cases := []struct {
		view  string
		query func(QueryOpts) ([]*things.Task, error)
		want  []string
	}{
		{"Today", state.TasksInToday, []string{"started-today", "started-carried", "deferred-due"}},
		{"Upcoming", state.TasksInUpcoming, []string{"deferred-future"}},
		{"Anytime", state.TasksInAnytime, []string{"anytime"}},
		{"Someday", state.TasksInSomeday, []string{"someday"}},
	}
	for _, tc := range cases {
		tasks, err := tc.query(QueryOpts{})
		if err != nil {
			t.Fatalf("%s: %v", tc.view, err)
		}
		got := map[string]bool{}
		for _, task := range tasks {
			got[task.UUID] = true
		}
		if len(got) != len(tc.want) {
			t.Errorf("%s = %v, want %v", tc.view, keysOf(got), tc.want)
			continue
		}
		for _, uuid := range tc.want {
			if !got[uuid] {
				t.Errorf("%s missing %q (got %v)", tc.view, uuid, keysOf(got))
			}
		}
	}
}

func keysOf(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

// TestTodayOrderGroupsByScheduledDate pins the Today ordering. today_index is
// counted from a reference date, so it is only comparable within one scheduled
// date; ordering by it alone interleaves days.
func TestTodayOrderGroupsByScheduledDate(t *testing.T) {
	t.Parallel()
	syncer, err := Open(filepath.Join(t.TempDir(), "things.db"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer syncer.Close()

	now := time.Now()
	day := func(offset int) *time.Time {
		d := time.Date(now.Year(), now.Month(), now.Day()+offset, 0, 0, 0, 0, time.UTC)
		return &d
	}
	seed := []*things.Task{
		{UUID: "hautarzt", Schedule: things.TaskScheduleSomeday, ScheduledDate: day(0), TodayIndex: 3610},
		{UUID: "nicole", Schedule: things.TaskScheduleSomeday, ScheduledDate: day(0), TodayIndex: 4606},
		{UUID: "erweiterung", Schedule: things.TaskScheduleSomeday, ScheduledDate: day(0), TodayIndex: 7130},
		{UUID: "gurke", Schedule: things.TaskScheduleAnytime, ScheduledDate: day(-2), TodayIndex: -7665},
		{UUID: "wanderschuhe", Schedule: things.TaskScheduleSomeday, ScheduledDate: day(-2), TodayIndex: -7355},
		{UUID: "thinx", Schedule: things.TaskScheduleSomeday, ScheduledDate: day(-5), TodayIndex: 4335},
	}
	for _, task := range seed {
		if err := syncer.saveTask(task); err != nil {
			t.Fatal(err)
		}
	}

	tasks, err := syncer.State().TasksInToday(QueryOpts{})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, task := range tasks {
		got = append(got, task.UUID)
	}
	want := []string{"hautarzt", "nicole", "erweiterung", "gurke", "wanderschuhe", "thinx"}
	if len(got) != len(want) {
		t.Fatalf("Today = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("Today order = %v, want %v", got, want)
		}
	}
}

// TestCompletedAndCanceledFiltering verifies normal views exclude terminal
// tasks and Logbook includes them.
func TestCompletedAndCanceledFiltering(t *testing.T) {
	t.Parallel()
	syncer, err := Open(filepath.Join(t.TempDir(), "things.db"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer syncer.Close()

	now := time.Now()
	for _, task := range []*things.Task{
		{UUID: "pending", Schedule: things.TaskScheduleInbox, Status: things.TaskStatusPending},
		{UUID: "completed", Schedule: things.TaskScheduleInbox, Status: things.TaskStatusCompleted, CompletionDate: &now},
		{UUID: "canceled", Schedule: things.TaskScheduleInbox, Status: things.TaskStatusCanceled, CompletionDate: &now},
	} {
		if err := syncer.saveTask(task); err != nil {
			t.Fatal(err)
		}
	}

	inbox, err := syncer.State().TasksInInbox(QueryOpts{})
	if err != nil {
		t.Fatal(err)
	}
	if len(inbox) != 1 || inbox[0].UUID != "pending" {
		t.Fatalf("Inbox = %v, want pending only", keysOfTasks(inbox))
	}
	logbook, err := syncer.State().TasksInLogbook(QueryOpts{})
	if err != nil {
		t.Fatal(err)
	}
	if len(logbook) != 2 {
		t.Fatalf("Logbook = %v, want completed and canceled", keysOfTasks(logbook))
	}
}

func keysOfTasks(tasks []*things.Task) []string {
	out := make([]string, len(tasks))
	for i, task := range tasks {
		out[i] = task.UUID
	}
	return out
}
