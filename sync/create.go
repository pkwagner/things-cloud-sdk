package sync

import (
	"hash/crc32"
	"time"

	things "github.com/arthursoares/things-cloud-sdk"
)

// CreateTask creates a task on Things Cloud and in local state. Its payload
// includes the complete field set expected by Things clients; sparse creates
// can crash the desktop app.
func (s *Syncer) CreateTask(title string, schedule things.TaskSchedule, scheduledDate, deadline *time.Time, note string) (*things.Task, error) {
	if s.history == nil {
		if _, err := s.Sync(); err != nil {
			return nil, err
		}
	}

	id := things.NewUUID()
	now := time.Now().UTC()
	notePayload := fullTextNote{TypeTag: "tx", Value: note, Type: things.NoteTypeFullText}
	if note != "" {
		notePayload.Checksum = int64(crc32.ChecksumIEEE([]byte(note)))
	}
	payload := map[string]any{
		"tp":   0,
		"sr":   unixOrNil(scheduledDate),
		"dds":  nil,
		"rt":   []string{},
		"rmd":  nil,
		"ss":   int(things.TaskStatusPending),
		"tr":   false,
		"dl":   []string{},
		"icp":  false,
		"st":   int(schedule),
		"ar":   []string{},
		"tt":   title,
		"do":   0,
		"lai":  nil,
		"tir":  unixOrNil(scheduledDate),
		"tg":   []string{},
		"agr":  []string{},
		"ix":   0,
		"cd":   float64(now.UnixNano()) / 1e9,
		"lt":   false,
		"icc":  0,
		"md":   nil,
		"ti":   0,
		"dd":   unixOrNil(deadline),
		"ato":  nil,
		"nt":   notePayload,
		"icsd": nil,
		"pr":   []string{},
		"rp":   nil,
		"acrd": nil,
		"sp":   nil,
		"sb":   0,
		"rr":   nil,
		"xx":   map[string]any{"sn": map[string]any{}, "_t": "oo"},
	}

	if err := s.history.Write(taskMutation{
		Item: things.Item{UUID: id, Kind: things.ItemKindTask, Action: things.ItemActionCreated},
		P:    payload,
	}); err != nil {
		return nil, err
	}

	task := &things.Task{
		UUID:             id,
		Title:            title,
		Status:           things.TaskStatusPending,
		Schedule:         schedule,
		CreationDate:     now,
		ModificationDate: &now,
		ScheduledDate:    dayOrNil(scheduledDate),
		DeadlineDate:     dayOrNil(deadline),
		Note:             note,
	}
	if err := s.saveTask(task); err != nil {
		return nil, err
	}
	return task, nil
}

// unixOrNil returns a date-only Unix timestamp, or nil.
func unixOrNil(t *time.Time) any {
	if t == nil {
		return nil
	}
	return dateOnlyUTC(*t).Unix()
}

// dayOrNil returns a normalized date pointer, or nil.
func dayOrNil(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	day := dateOnlyUTC(*t)
	return &day
}
