package sync

import (
	"database/sql"
	"time"

	things "github.com/arthursoares/things-cloud-sdk"
)

// State provides read-only access to the synced Things state
type State struct {
	db dbExecutor
}

// State returns a read-only view of the current aggregated state
func (s *Syncer) State() *State {
	return &State{db: s.rawDB}
}

// QueryOpts controls filtering for state queries
type QueryOpts struct {
	IncludeCompleted bool
	IncludeTrashed   bool
}

// Task retrieves a task by UUID
func (st *State) Task(uuid string) (*things.Task, error) {
	return (&Syncer{db: st.db}).getTask(uuid)
}

// Area retrieves an area by UUID
func (st *State) Area(uuid string) (*things.Area, error) {
	return (&Syncer{db: st.db}).getArea(uuid)
}

// Tag retrieves a tag by UUID
func (st *State) Tag(uuid string) (*things.Tag, error) {
	return (&Syncer{db: st.db}).getTag(uuid)
}

// AllTasks returns all tasks matching the query options
func (st *State) AllTasks(opts QueryOpts) ([]*things.Task, error) {
	query := `SELECT uuid FROM tasks WHERE type = 0 AND deleted = 0`
	if !opts.IncludeCompleted {
		query += " AND status NOT IN (2, 3)"
	}
	if !opts.IncludeTrashed {
		query += " AND in_trash = 0"
	}
	query += ` ORDER BY "index"`
	return st.queryTasks(query)
}

// AllProjects returns all projects
func (st *State) AllProjects(opts QueryOpts) ([]*things.Task, error) {
	query := `SELECT uuid FROM tasks WHERE type = 1 AND deleted = 0`
	if !opts.IncludeCompleted {
		query += " AND status NOT IN (2, 3)"
	}
	if !opts.IncludeTrashed {
		query += " AND in_trash = 0"
	}
	query += ` ORDER BY "index"`
	return st.queryTasks(query)
}

// AllAreas returns all areas
func (st *State) AllAreas() ([]*things.Area, error) {
	rows, err := st.db.Query(`SELECT uuid, title FROM areas WHERE deleted = 0 ORDER BY "index"`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var areas []*things.Area
	for rows.Next() {
		var a things.Area
		if err := rows.Scan(&a.UUID, &a.Title); err != nil {
			return nil, err
		}
		areas = append(areas, &a)
	}
	return areas, nil
}

// AllTags returns all tags
func (st *State) AllTags() ([]*things.Tag, error) {
	rows, err := st.db.Query(`SELECT uuid, title, shortcut FROM tags WHERE deleted = 0 ORDER BY "index"`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var tags []*things.Tag
	for rows.Next() {
		var t things.Tag
		if err := rows.Scan(&t.UUID, &t.Title, &t.ShortHand); err != nil {
			return nil, err
		}
		tags = append(tags, &t)
	}
	return tags, nil
}

// TasksInInbox returns tasks in the Inbox
func (st *State) TasksInInbox(opts QueryOpts) ([]*things.Task, error) {
	query := `SELECT uuid FROM tasks WHERE type = 0 AND schedule = 0 AND deleted = 0`
	if !opts.IncludeCompleted {
		query += " AND status NOT IN (2, 3)"
	}
	if !opts.IncludeTrashed {
		query += " AND in_trash = 0"
	}
	query += ` ORDER BY "index"`
	return st.queryTasks(query)
}

// TasksInToday returns tasks scheduled for today
func (st *State) TasksInToday(opts QueryOpts) ([]*things.Task, error) {
	tomorrow := startOfTomorrow()

	query := `SELECT uuid FROM tasks WHERE type = 0 AND schedule IN (1, 2)
		AND scheduled_date < ? AND deleted = 0`
	if !opts.IncludeCompleted {
		query += " AND status NOT IN (2, 3)"
	}
	if !opts.IncludeTrashed {
		query += " AND in_trash = 0"
	}
	query += ` ORDER BY scheduled_date DESC, today_index, "index"`

	rows, err := st.db.Query(query, tomorrow.Unix())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return st.scanTaskUUIDs(rows)
}

// TasksInUpcoming returns tasks scheduled after today.
func (st *State) TasksInUpcoming(opts QueryOpts) ([]*things.Task, error) {
	tomorrow := startOfTomorrow()

	query := `SELECT uuid FROM tasks WHERE type = 0 AND schedule = 2
		AND scheduled_date >= ? AND deleted = 0`
	if !opts.IncludeCompleted {
		query += " AND status NOT IN (2, 3)"
	}
	if !opts.IncludeTrashed {
		query += " AND in_trash = 0"
	}
	query += ` ORDER BY scheduled_date, "index"`

	rows, err := st.db.Query(query, tomorrow.Unix())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return st.scanTaskUUIDs(rows)
}

// startOfTomorrow returns the next UTC midnight.
func startOfTomorrow() time.Time {
	now := time.Now()
	return time.Date(now.Year(), now.Month(), now.Day()+1, 0, 0, 0, 0, time.UTC)
}

// TasksInAnytime returns incomplete unscheduled tasks.
func (st *State) TasksInAnytime(opts QueryOpts) ([]*things.Task, error) {
	query := `SELECT uuid FROM tasks WHERE type = 0 AND schedule = 1
		AND scheduled_date IS NULL AND deleted = 0`
	if !opts.IncludeCompleted {
		query += " AND status NOT IN (2, 3)"
	}
	if !opts.IncludeTrashed {
		query += " AND in_trash = 0"
	}
	query += ` ORDER BY "index"`
	return st.queryTasks(query)
}

// TasksInSomeday returns deferred tasks without a scheduled date.
func (st *State) TasksInSomeday(opts QueryOpts) ([]*things.Task, error) {
	query := `SELECT uuid FROM tasks WHERE type = 0 AND schedule = 2
		AND scheduled_date IS NULL AND deleted = 0`
	if !opts.IncludeCompleted {
		query += " AND status NOT IN (2, 3)"
	}
	if !opts.IncludeTrashed {
		query += " AND in_trash = 0"
	}
	query += ` ORDER BY "index"`
	return st.queryTasks(query)
}

// TasksInLogbook returns completed and canceled tasks, newest first.
func (st *State) TasksInLogbook(opts QueryOpts) ([]*things.Task, error) {
	query := `SELECT uuid FROM tasks WHERE type = 0 AND status IN (2, 3) AND deleted = 0`
	if !opts.IncludeTrashed {
		query += " AND in_trash = 0"
	}

	query += ` ORDER BY completion_date DESC, "index"`
	return st.queryTasks(query)
}

// TasksInProject returns tasks belonging to a project
func (st *State) TasksInProject(projectUUID string, opts QueryOpts) ([]*things.Task, error) {
	query := `SELECT uuid FROM tasks WHERE type = 0 AND project_uuid = ? AND deleted = 0`
	if !opts.IncludeCompleted {
		query += " AND status NOT IN (2, 3)"
	}
	if !opts.IncludeTrashed {
		query += " AND in_trash = 0"
	}
	query += ` ORDER BY "index"`

	rows, err := st.db.Query(query, projectUUID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return st.scanTaskUUIDs(rows)
}

// TasksInArea returns tasks belonging to an area
func (st *State) TasksInArea(areaUUID string, opts QueryOpts) ([]*things.Task, error) {
	query := `SELECT uuid FROM tasks WHERE type = 0 AND area_uuid = ? AND deleted = 0`
	if !opts.IncludeCompleted {
		query += " AND status NOT IN (2, 3)"
	}
	if !opts.IncludeTrashed {
		query += " AND in_trash = 0"
	}
	query += ` ORDER BY "index"`

	rows, err := st.db.Query(query, areaUUID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return st.scanTaskUUIDs(rows)
}

// ChecklistItems returns checklist items for a task
func (st *State) ChecklistItems(taskUUID string) ([]*things.CheckListItem, error) {
	rows, err := st.db.Query(`
		SELECT uuid, title, status, "index"
		FROM checklist_items
		WHERE task_uuid = ? AND deleted = 0
		ORDER BY "index"
	`, taskUUID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var items []*things.CheckListItem
	for rows.Next() {
		var c things.CheckListItem
		var status int
		if err := rows.Scan(&c.UUID, &c.Title, &status, &c.Index); err != nil {
			return nil, err
		}
		c.Status = things.TaskStatus(status)
		c.TaskIDs = []string{taskUUID}
		items = append(items, &c)
	}
	return items, nil
}

// Helper methods

func (st *State) queryTasks(query string) ([]*things.Task, error) {
	rows, err := st.db.Query(query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return st.scanTaskUUIDs(rows)
}

func (st *State) scanTaskUUIDs(rows *sql.Rows) ([]*things.Task, error) {
	var tasks []*things.Task
	syncer := &Syncer{db: st.db}

	for rows.Next() {
		var uuid string
		if err := rows.Scan(&uuid); err != nil {
			return nil, err
		}
		task, err := syncer.getTask(uuid)
		if err != nil {
			return nil, err
		}
		if task != nil {
			tasks = append(tasks, task)
		}
	}
	return tasks, nil
}
