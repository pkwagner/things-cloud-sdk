package sync

import (
	"hash/crc32"
	"math/big"
	"time"

	things "github.com/arthursoares/things-cloud-sdk"
	"github.com/google/uuid"
)

// CreateTask creates a new task on Things Cloud and in local state. The payload
// mirrors the full field set the real Things client sends on creation (all
// fields present, "md" null, "cd" the creation timestamp); sending a sparse
// create can crash the desktop app (see docs/client-side-bugs.md). schedule and
// the optional dates follow the same st/sr/tir/dd semantics as UpdateTask.
func (s *Syncer) CreateTask(title string, schedule things.TaskSchedule, scheduledDate, deadline *time.Time, note string) (*things.Task, error) {
	if s.history == nil {
		if _, err := s.Sync(); err != nil {
			return nil, err
		}
	}

	id := newTaskUUID()
	now := time.Now().UTC()

	nt := fullTextNote{TypeTag: "tx", Value: note, Type: things.NoteTypeFullText}
	if note != "" {
		nt.Checksum = int64(crc32.ChecksumIEEE([]byte(note)))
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
		"md":   nil, // must be null on create — the desktop app crashes otherwise
		"ti":   0,
		"dd":   unixOrNil(deadline),
		"ato":  nil,
		"nt":   nt,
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
		ScheduledDate:    dayOrNil(scheduledDate), // as written to the server
		DeadlineDate:     dayOrNil(deadline),
		Note:             note,
	}
	if err := s.saveTask(task); err != nil {
		return nil, err
	}
	return task, nil
}

// unixOrNil returns the Unix-second value of t, or nil when t is nil, matching
// the wire encoding Things uses for the optional sr/tir/dd date fields. The value
// is reduced to its calendar day at midnight UTC, the form those fields always
// take.
func unixOrNil(t *time.Time) any {
	if t == nil {
		return nil
	}
	return dateOnlyUTC(*t).Unix()
}

// dayOrNil is unixOrNil's counterpart for local state: the same calendar day, or
// nil, so the stored task matches what the server was told.
func dayOrNil(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	day := dateOnlyUTC(*t)
	return &day
}

// newTaskUUID returns a base58-encoded UUID, the identifier format Things uses.
func newTaskUUID() string {
	u := uuid.New()
	const alphabet = "123456789ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz"
	n := new(big.Int).SetBytes(u[:])
	base := big.NewInt(58)
	mod := new(big.Int)
	var encoded []byte
	for n.Sign() > 0 {
		n.DivMod(n, base, mod)
		encoded = append(encoded, alphabet[mod.Int64()])
	}
	for i, j := 0, len(encoded)-1; i < j; i, j = i+1, j-1 {
		encoded[i], encoded[j] = encoded[j], encoded[i]
	}
	return string(encoded)
}
