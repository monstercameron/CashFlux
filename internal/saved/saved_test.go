// SPDX-License-Identifier: MIT

package saved_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/atrest"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/saved"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/workspace"
)

const place = "home"

var errDamaged = errors.New("damaged")

// device is a household with one event "base" in its checkpoint and one more event for each save of its
// journal: "one", "two" and "three".
type device struct {
	values map[string]string
	head   saved.Head
	tails  []string // of the saves, the oldest first
}

func add(t *testing.T, s *store.SQLiteStore, name string) {
	t.Helper()
	at := time.Date(2026, 5, 4, 0, 0, 0, 0, time.UTC)
	if err := s.PutEvent(domain.Event{ID: name, Name: name, Start: at, CreatedAt: at}); err != nil {
		t.Fatal(err)
	}
}

func text(t *testing.T, value any) string {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func onDevice(t *testing.T) *device {
	t.Helper()
	s, err := store.NewMemory()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	add(t, s, "base")
	ds, err := s.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := store.Export(ds)
	if err != nil {
		t.Fatal(err)
	}
	checkpoint := saved.Checkpoint(raw, "g0")
	d := &device{head: saved.Head{Version: 1, Workspace: place, BaseHash: saved.Hash(checkpoint), Generation: "g0"}, values: map[string]string{
		saved.DatasetKey: checkpoint,
		saved.BackupKey:  saved.Backup{Workspace: place, Checkpoint: checkpoint}.Encode(),
	}}
	from, err := s.ChangeCursor()
	if err != nil {
		t.Fatal(err)
	}
	for i, name := range []string{"one", "two", "three"} {
		add(t, s, name)
		through, err := s.ChangeCursor()
		if err != nil {
			t.Fatal(err)
		}
		page, err := s.CaptureChanges(from, through, 64)
		if err != nil {
			t.Fatal(err)
		}
		from = through
		generation := fmt.Sprintf("g%d", i+1)
		node := saved.Node{Parent: d.head.Tail, Generation: generation, ParentGeneration: d.head.Generation, BaseHash: d.head.BaseHash, Workspace: place, From: d.head.Cursor, Through: d.head.Cursor + 1}
		for n, change := range page.Changes {
			key := fmt.Sprintf("%s%s:%d", saved.WorkspacePrefix(place), generation, n)
			node.Keys, d.values[key] = append(node.Keys, key), text(t, change)
		}
		d.head.Tail, d.head.Generation, d.head.Cursor = saved.WorkspacePrefix(place)+generation+":batch", generation, node.Through
		d.values[d.head.Tail] = text(t, node)
		d.tails = append(d.tails, d.head.Tail)
	}
	d.values[saved.HeadKey], d.values[saved.GenerationKey] = text(t, d.head), d.head.Generation
	return d
}

func (d *device) snapshot() saved.Snapshot {
	return saved.Snapshot{Values: d.values, Errors: map[string]error{}, Workspace: place}
}

func events(t *testing.T, portable string) string {
	t.Helper()
	ds, err := store.Import([]byte(portable))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, event := range ds.Events {
		names = append(names, event.Name)
	}
	slices.Sort(names)
	return strings.Join(names, " ")
}

const everything = "base one three two"

func TestRecover(t *testing.T) {
	for name, test := range map[string]struct {
		spoil  func(*testing.T, *device, *saved.Snapshot)
		want   string
		repair bool
		lacks  bool
		// missing is how many saves are named as gone, or 0 for nobody knows.
		missing int
	}{
		"nothing is wrong": {func(*testing.T, *device, *saved.Snapshot) {}, everything, false, false, 0},
		"only a checkpoint": {func(_ *testing.T, d *device, _ *saved.Snapshot) {
			checkpoint := d.values[saved.DatasetKey]
			clear(d.values)
			d.values[saved.DatasetKey], d.values[saved.GenerationKey] = checkpoint, "g0"
		}, "base", false, false, 0},
		"deleted keys of an old journal": {func(_ *testing.T, d *device, _ *saved.Snapshot) {
			d.values[saved.WorkspacePrefix(place)+"old:0"] = ""
		}, everything, false, false, 0},
		"a record that nobody names": {func(_ *testing.T, d *device, _ *saved.Snapshot) {
			d.values[saved.WorkspacePrefix(place)+"old:0"] = "{}"
		}, everything, true, false, 0},
		"a record that nobody names and nobody can read": {func(_ *testing.T, _ *device, s *saved.Snapshot) {
			s.Errors[saved.WorkspacePrefix(place)+"old:batch"] = errDamaged
		}, everything, true, false, 0},
		"a record that nobody names, and the generation cannot be read": {func(_ *testing.T, d *device, s *saved.Snapshot) {
			d.values[saved.WorkspacePrefix(place)+"old:batch"] = "{}"
			s.Errors[saved.GenerationKey] = errDamaged
		}, everything, true, true, 1},
		"the head is gone": {func(_ *testing.T, d *device, _ *saved.Snapshot) { d.values[saved.HeadKey] = "" }, everything, true, false, 0},
		"the head is no text of ours": {func(_ *testing.T, d *device, _ *saved.Snapshot) {
			d.values[saved.HeadKey] = "{"
		}, everything, true, false, 0},
		"the head cannot be read": {func(_ *testing.T, _ *device, s *saved.Snapshot) {
			s.Errors[saved.HeadKey] = errDamaged
		}, everything, true, false, 0},
		"the checkpoint cannot be read": {func(_ *testing.T, d *device, s *saved.Snapshot) {
			s.Errors[saved.DatasetKey] = errDamaged
		}, everything, true, false, 0},
		"the checkpoint is cut off": {func(_ *testing.T, d *device, _ *saved.Snapshot) {
			d.values[saved.DatasetKey] = d.values[saved.DatasetKey][:40]
		}, everything, true, false, 0},
		"the generation is another": {func(_ *testing.T, d *device, _ *saved.Snapshot) {
			d.values[saved.GenerationKey] = "g9"
		}, everything, true, true, 0},
		"the last save cannot be read": {func(_ *testing.T, d *device, s *saved.Snapshot) {
			s.Errors[d.tails[2]] = errDamaged
			delete(d.values, d.tails[2])
		}, "base one two", true, true, 1},
		"a record of the last save is missing": {func(_ *testing.T, d *device, _ *saved.Snapshot) {
			delete(d.values, saved.WorkspacePrefix(place)+"g3:0")
		}, "base one two", true, true, 1},
		"a save in the middle is missing": {func(_ *testing.T, d *device, _ *saved.Snapshot) {
			delete(d.values, d.tails[1])
		}, "base one", true, true, 2},
		"a save in the middle is missing, and the last has an absurd number": {func(t *testing.T, d *device, _ *saved.Snapshot) {
			delete(d.values, d.tails[1])
			absurd := strings.Replace(d.values[d.tails[2]], `"through":3`, `"through":4611686018427387904`, 1)
			if absurd == d.values[d.tails[2]] {
				t.Fatal("the record has no number")
			}
			d.values[d.tails[2]] = absurd
		}, "base one", true, true, 2},
		"two saves follow the same one": {func(t *testing.T, d *device, _ *saved.Snapshot) {
			d.values[saved.HeadKey] = ""
			d.values[saved.WorkspacePrefix(place)+"fork:batch"] = strings.ReplaceAll(d.values[d.tails[2]], `"generation":"g3"`, `"generation":"fork"`)
		}, "base one two", true, true, 2},
		"the journal belongs to an older checkpoint": {func(t *testing.T, d *device, _ *saved.Snapshot) {
			d.head.BaseHash = "older"
			d.values[saved.HeadKey] = text(t, d.head)
			for _, tail := range d.tails {
				d.values[tail] = ""
			}
		}, "base", true, true, 0},
		"the generation cannot be read": {func(_ *testing.T, _ *device, s *saved.Snapshot) {
			s.Errors[saved.GenerationKey] = errDamaged
		}, everything, true, false, 0},
		"neither the generation nor the head can be read": {func(_ *testing.T, _ *device, s *saved.Snapshot) {
			s.Errors[saved.GenerationKey], s.Errors[saved.HeadKey] = errDamaged, errDamaged
		}, everything, true, true, 0}, // there may have been more
		"the generation and the last save cannot be read": {func(_ *testing.T, d *device, s *saved.Snapshot) {
			s.Errors[saved.GenerationKey], s.Errors[d.tails[2]] = errDamaged, errDamaged
			delete(d.values, d.tails[2])
		}, "base one two", true, true, 1},
		"the backup has the last save": {func(_ *testing.T, d *device, s *saved.Snapshot) {
			backup := d.values[saved.BackupKey]
			clear(d.values)
			d.values[saved.BackupKey], d.values[saved.GenerationKey] = backup, "g0"
			s.Errors[saved.DatasetKey] = errDamaged
		}, "base", true, false, 0},
		"the backup is older": {func(_ *testing.T, d *device, s *saved.Snapshot) {
			backup := d.values[saved.BackupKey]
			clear(d.values)
			d.values[saved.BackupKey], d.values[saved.GenerationKey] = backup, "g8"
			s.Errors[saved.DatasetKey] = errDamaged
		}, "base", true, true, 0},
	} {
		t.Run(name, func(t *testing.T) {
			d := onDevice(t)
			s := d.snapshot()
			test.spoil(t, d, &s)
			portable, parsed, repair, err := s.Recover()
			if err != nil {
				t.Fatal(err)
			}
			if got, err := s.Recovered(); err != nil || got.Dataset != portable || got.Repair != repair || got.Lacks != test.lacks || got.Missing != test.missing {
				t.Errorf("Recovered: repair %v, lacks %v, %d missing, %v; want %v, %v, %d", got.Repair, got.Lacks, got.Missing, err, test.repair, test.lacks, test.missing)
			}
			if got := events(t, portable); got != test.want || repair != test.repair {
				t.Errorf("Recover = %q, repair %v; want %q, %v", got, repair, test.want, test.repair)
			}
			if parsed != nil && test.want != "base" {
				t.Error("the parsed form lacks the journal")
			}
		})
	}
}

func TestRecoverRefusesAnotherHousehold(t *testing.T) {
	for name, change := range map[string]func(*testing.T, *device){
		"no backup":                     func(_ *testing.T, d *device) { d.values[saved.BackupKey] = "" },
		"the backup of another account": func(_ *testing.T, d *device) { d.values[saved.OwnerKey] = "somebody" },
		"the backup is damaged as well": func(_ *testing.T, d *device) {
			d.values[saved.BackupKey] = saved.Backup{Workspace: place, Checkpoint: "{"}.Encode()
		},
		"the backup of another workspace": func(_ *testing.T, d *device) {
			d.values[saved.BackupKey] = strings.Replace(d.values[saved.BackupKey], place, "work", 1)
		},
	} {
		t.Run(name, func(t *testing.T) {
			d := onDevice(t)
			d.values[saved.DatasetKey] = "{"
			change(t, d)
			if _, _, _, err := d.snapshot().Recover(); !errors.Is(err, saved.ErrNoCheckpoint) {
				t.Errorf("Recover = %v, want ErrNoCheckpoint", err)
			}
		})
	}
	d := onDevice(t)
	d.head.Workspace = "work"
	d.values[saved.HeadKey] = text(t, d.head)
	for _, tail := range d.tails {
		delete(d.values, tail)
	}
	if _, _, _, err := d.snapshot().Recover(); !errors.Is(err, appstate.ErrStaleDataset) {
		t.Errorf("a checkpoint of another workspace: %v, want ErrStaleDataset", err)
	}
}

// What a newer version wrote is not damaged. No older state takes its place, and nothing is repaired.
func TestRecoverLeavesWhatANewerVersionWrote(t *testing.T) {
	const later = `{"schemaVersion":999,"events":"in another form"}`
	for name, change := range map[string]func(*device, *saved.Snapshot){
		"an export":          func(d *device, _ *saved.Snapshot) { d.values[saved.DatasetKey] = later },
		"a checkpoint":       func(d *device, _ *saved.Snapshot) { d.values[saved.DatasetKey] = saved.Checkpoint([]byte(later), "g") },
		"another checkpoint": func(d *device, _ *saved.Snapshot) { d.values[saved.DatasetKey] = `{"cashfluxRecordCheckpoint":2}` },
		"another journal":    func(d *device, _ *saved.Snapshot) { d.values[saved.HeadKey] = `{"version":2}` },
		"another encryption": func(_ *device, s *saved.Snapshot) {
			s.Errors[saved.DatasetKey] = fmt.Errorf("read: %w", atrest.ErrNewer)
		},
		"an encrypted journal": func(d *device, s *saved.Snapshot) { s.Errors[d.tails[2]] = atrest.ErrNewer },
		"only its backup is whole": func(d *device, _ *saved.Snapshot) {
			d.values[saved.DatasetKey], d.values[saved.BackupKey] = "{", saved.Backup{Workspace: place, Checkpoint: later}.Encode()
		},
	} {
		t.Run(name, func(t *testing.T) {
			d := onDevice(t)
			s := d.snapshot()
			change(d, &s)
			text, _, repair, err := s.Recover()
			// Apps that know only ErrNoCheckpoint keep everything and overwrite nothing.
			if !errors.Is(err, store.ErrNewer) || !errors.Is(err, saved.ErrNoCheckpoint) || repair || text != "" {
				t.Errorf("Recover = %.20q, repair %v, %v", text, repair, err)
			}
		})
	}
}

// A window compares the head and the generation to notice another one's save. Both change with every
// save, also when the checkpoint stays the same.
func TestEachSaveIsNoticed(t *testing.T) {
	d := onDevice(t)
	base, err := saved.BaseOf(place, d.values, d.snapshot().Read)
	if err != nil {
		t.Fatal(err)
	}
	s, err := store.NewMemory()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	add(t, s, "four")
	page, err := s.CaptureChanges(0, 1, 64)
	if err != nil {
		t.Fatal(err)
	}
	heads, generations := map[string]bool{base.Head: true}, map[string]bool{base.Generation: true}
	for i := range 3 {
		save, err := base.Changes(page.Changes, fmt.Sprintf("next%d", i), func() {})
		if err != nil {
			t.Fatal(err)
		}
		head, generation := save.Values[saved.HeadKey], save.Values[saved.GenerationKey]
		if _, whole := save.Values[saved.DatasetKey]; whole || head == "" || generation == "" || heads[head] || generations[generation] {
			t.Errorf("save %d has the head %q and the generation %q", i, head, generation)
		}
		heads[head], generations[generation], base = true, true, save.Next
	}
	save := base.Whole([]byte(`{"schemaVersion":2}`), "whole")
	if head, there := save.Values[saved.HeadKey]; !there || head != "" || save.Values[saved.GenerationKey] != "whole" {
		t.Errorf("a whole save has the head %q and the generation %q", head, save.Values[saved.GenerationKey])
	}
}

func TestRecoverOpensAnEarlierForm(t *testing.T) {
	d := onDevice(t)
	plain := d.values[saved.DatasetKey]
	clear(d.values)
	d.values[saved.DatasetKey], d.values[saved.GenerationKey] = "closed", "g0"
	s := d.snapshot()
	s.Open = func(raw string) (string, error) {
		if raw != "closed" {
			return "", errDamaged
		}
		return plain, nil
	}
	portable, _, _, err := s.Recover()
	if err != nil || events(t, portable) != "base" {
		t.Errorf("Recover = %q, %v", portable, err)
	}
	s.Open = func(string) (string, error) { return "", errDamaged }
	if _, _, _, err := s.Recover(); !errors.Is(err, saved.ErrNoCheckpoint) {
		t.Errorf("without the passcode: %v", err)
	}
}

func TestCopyKeepsEverything(t *testing.T) {
	d := onDevice(t)
	s := d.snapshot()
	s.Errors[d.tails[2]] = errDamaged
	delete(d.values, d.tails[2])
	var got saved.RecoveryCopy
	if err := json.Unmarshal([]byte(s.Copy()), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.ProtectedRecords) != 0 {
		t.Errorf("there is nothing that says how it lies on the device: %v", got.ProtectedRecords)
	}
	s.Stored = func(key string) (string, bool) { return "as it was", key == d.tails[2] }
	got = saved.RecoveryCopy{}
	if err := json.Unmarshal([]byte(s.Copy()), &got); err != nil {
		t.Fatal(err)
	}
	if got.Checkpoint != d.values[saved.DatasetKey] || got.Head != d.values[saved.HeadKey] || got.Backup != d.values[saved.BackupKey] || got.Generation != "g3" || got.Workspace != place {
		t.Errorf("the copy lacks a part: %+v", got)
	}
	if got.ProtectedRecords[d.tails[2]] != "as it was" || got.ReadErrors[d.tails[2]] != errDamaged.Error() {
		t.Errorf("the damaged save is not kept: %v, %v", got.ProtectedRecords, got.ReadErrors)
	}
	for key, value := range d.values {
		if strings.HasPrefix(key, saved.WorkspacePrefix(place)) && got.Records[key] != value {
			t.Errorf("%s is not kept", key)
		}
	}
	if _, err := store.Import([]byte(s.Copy())); err == nil {
		t.Error("a recovery copy opens as an empty household")
	}
}

func TestCopyForRecovery(t *testing.T) {
	d := onDevice(t)
	s := d.snapshot()
	read, keys := s.Read, []string{d.tails[0], "cashflux:prefs"}
	copied := saved.CopyForRecovery(d.values[saved.DatasetKey], place, keys, read)
	if again := saved.CopyForRecovery(copied, place, keys, read); again != copied {
		t.Error("a copy is copied again")
	}
	if strings.Contains(copied, "cashflux:prefs") {
		t.Error("the copy takes what is not the household's")
	}
	if nowhere := saved.CopyForRecovery(d.values[saved.DatasetKey], "", keys, read); !strings.Contains(nowhere, "could not be resolved") {
		t.Error("the copy does not say that the workspace is unknown")
	}
	s.Errors[saved.HeadKey], s.Errors[d.tails[0]] = errDamaged, errDamaged
	if damaged := saved.CopyForRecovery("{}", place, keys, s.Read); strings.Count(damaged, errDamaged.Error()) != 2 {
		t.Errorf("the copy does not say what it lacks: %s", damaged)
	}
	if plain := saved.CopyForRecovery("{}", place, keys, func(string) (string, bool, error) { return "", false, nil }); plain != "{}" {
		t.Errorf("a plain export is wrapped: %s", plain)
	}
}

func TestRecordsRefuseABrokenChain(t *testing.T) {
	set := func(key string, value func(*device) string) func(*testing.T, *device) {
		return func(_ *testing.T, d *device) { d.values[key] = value(d) }
	}
	head := func(change func(*saved.Head)) func(*testing.T, *device) {
		return func(t *testing.T, d *device) {
			change(&d.head)
			d.values[saved.HeadKey] = text(t, d.head)
		}
	}
	node := func(change func(*saved.Node)) func(*testing.T, *device) {
		return func(t *testing.T, d *device) {
			var last saved.Node
			if err := json.Unmarshal([]byte(d.values[d.tails[2]]), &last); err != nil {
				t.Fatal(err)
			}
			change(&last)
			d.values[d.tails[2]] = text(t, last)
		}
	}
	first := saved.WorkspacePrefix(place) + "g3:0"
	for name, change := range map[string]func(*testing.T, *device){
		"the head is no text of ours":   set(saved.HeadKey, func(*device) string { return "{" }),
		"another generation":            set(saved.GenerationKey, func(*device) string { return "g9" }),
		"another workspace":             head(func(h *saved.Head) { h.Workspace = "work" }),
		"another format":                head(func(h *saved.Head) { h.Version = 2 }),
		"another checkpoint":            head(func(h *saved.Head) { h.BaseHash = "other" }),
		"a tail of another workspace":   head(func(h *saved.Head) { h.Tail = "elsewhere" }),
		"another place":                 head(func(h *saved.Head) { h.Cursor = 7 }),
		"a save that is its own parent": node(func(n *saved.Node) { n.Parent = saved.WorkspacePrefix(place) + "g3:batch"; n.Generation = "" }),
		"a chain that starts later":     node(func(n *saved.Node) { n.Parent = "" }),
		"a record named twice":          node(func(n *saved.Node) { n.Keys = append(n.Keys, n.Keys[0]) }),
		"a save that is no text":        func(_ *testing.T, d *device) { d.values[d.tails[2]] = "{" },
		"a save that is missing":        func(_ *testing.T, d *device) { delete(d.values, d.tails[1]) },
		"a record that is no text":      set(first, func(*device) string { return "{" }),
		"a record that is missing":      func(_ *testing.T, d *device) { delete(d.values, first) },
	} {
		t.Run(name, func(t *testing.T) {
			d := onDevice(t)
			change(t, d)
			got, err := saved.Records(d.values[saved.DatasetKey], d.values[saved.HeadKey], d.values[saved.GenerationKey], place, d.snapshot().Read)
			if err == nil {
				t.Errorf("Records = %d records and no error", len(got))
			}
		})
	}
	for _, key := range []string{first, saved.WorkspacePrefix(place) + "g3:batch"} {
		d := onDevice(t)
		s := d.snapshot()
		s.Errors[key] = errDamaged
		if _, err := saved.Records(d.values[saved.DatasetKey], d.values[saved.HeadKey], "g3", place, s.Read); !errors.Is(err, errDamaged) {
			t.Errorf("%s: %v, want the error of the read", key, err)
		}
	}
	// A new checkpoint supersedes the journal of the one before.
	d := onDevice(t)
	if got, err := saved.Records("{}", d.values[saved.HeadKey], "g9", place, d.snapshot().Read); err != nil || got != nil {
		t.Errorf("the journal of an older checkpoint: %v, %v", got, err)
	}
}

func TestJournalKeys(t *testing.T) {
	d := onDevice(t)
	got, err := saved.JournalKeys(d.head, place, d.snapshot().Read)
	if err != nil {
		t.Fatal(err)
	}
	var want []string
	for key := range d.values {
		if strings.HasPrefix(key, saved.WorkspacePrefix(place)) {
			want = append(want, key)
		}
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("JournalKeys = %v, want %v", got, want)
	}
	for name, value := range map[string]string{"no text": "{", "a foreign record": `{"keys":["elsewhere"]}`, "a circle": `{"parent":"` + d.tails[2] + `"}`} {
		d.values[d.tails[2]] = value
		if _, err := saved.JournalKeys(d.head, place, d.snapshot().Read); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	delete(d.values, d.tails[2])
	if _, err := saved.JournalKeys(d.head, place, d.snapshot().Read); err == nil {
		t.Error("a missing save: no error")
	}
	s := d.snapshot()
	s.Errors[d.tails[2]] = errDamaged
	if _, err := saved.JournalKeys(d.head, place, s.Read); !errors.Is(err, errDamaged) {
		t.Errorf("a damaged save: %v", err)
	}
}

func TestDataset(t *testing.T) {
	plain := `{"schemaVersion":2}`
	for name, test := range map[string]struct {
		raw     string
		want    string
		wrapped bool
	}{
		"plain":                {plain, plain, false},
		"with a generation":    {saved.Checkpoint([]byte(plain), "g"), plain, true},
		"without one":          {saved.Checkpoint([]byte(plain), ""), plain, true},
		"of an earlier schema": {`{"schemaVersion":1,"cashfluxRecordCheckpoint":1,"dataset":` + plain + `}`, plain, true},
	} {
		got, wrapped, err := saved.Dataset([]byte(test.raw))
		if err != nil || string(got) != test.want || wrapped != test.wrapped {
			t.Errorf("%s: %s, %v, %v", name, got, wrapped, err)
		}
	}
	for _, raw := range []string{"", "{", `{"schemaVersion":99,"cashfluxRecordCheckpoint":1,"dataset":{}}`, `{"schemaVersion":1,"cashfluxRecordCheckpoint":2,"dataset":{}}`, `{"schemaVersion":1,"cashfluxRecordCheckpoint":1}`} {
		if _, _, err := saved.Dataset([]byte(raw)); err == nil {
			t.Errorf("%q: no error", raw)
		}
	}
	// An app that does not know the journal must not open its base.
	if _, err := store.Import([]byte(saved.Checkpoint([]byte(plain), "g"))); err == nil {
		t.Error("a checkpoint opens as an ordinary export")
	}
	if got := saved.Generation(saved.Checkpoint([]byte(plain), `a "g"`)); got != `a "g"` {
		t.Errorf("Generation = %q", got)
	}
}

func TestPortableRefusesWhatIsNoHousehold(t *testing.T) {
	records := []store.RecordChange{{Table: "no such table", ID: "x"}}
	for _, raw := range []string{"{", `{"schemaVersion":99}`, `{}`} {
		if _, err := saved.Portable(raw, records); err == nil {
			t.Errorf("%q: no error", raw)
		}
	}
}

func TestWorkspace(t *testing.T) {
	for raw, want := range map[string]string{"": saved.DefaultWorkspace, "{}": saved.DefaultWorkspace, `{"activeId":"work"}`: "work"} {
		if got, err := saved.Workspace(raw); err != nil || got != want {
			t.Errorf("Workspace(%q) = %q, %v, want %q", raw, got, err, want)
		}
	}
	if _, err := saved.Workspace("{"); err == nil {
		t.Error("a damaged list: no error")
	}
}

func TestNeedsCheckpoint(t *testing.T) {
	for _, test := range []struct {
		initialized, forced bool
		records             int
		want                bool
	}{{true, false, 0, false}, {true, false, saved.JournalLimit - 1, false}, {true, false, saved.JournalLimit, true}, {true, true, 0, true}, {false, false, 0, true}} {
		if got := saved.NeedsCheckpoint(test.initialized, test.forced, test.records); got != test.want {
			t.Errorf("NeedsCheckpoint(%+v) = %v", test, got)
		}
	}
}

func TestListed(t *testing.T) {
	var list workspace.Registry
	if err := json.Unmarshal([]byte(saved.Listed("a", []string{saved.ParkedPrefix + "c", saved.ParkedPrefix + "a", saved.ParkedPrefix + "b"})), &list); err != nil {
		t.Fatal(err)
	}
	want := workspace.Registry{}.Add("a", "Default").Add("b", "Recovered 1").Add("c", "Recovered 2")
	if !reflect.DeepEqual(list, want) {
		t.Errorf("Listed = %+v, want %+v", list, want)
	}
}

func TestOrigin(t *testing.T) {
	backup := saved.Backup{Workspace: "a", Checkpoint: "one"}.Encode()
	for _, test := range []struct{ dataset, backup, want string }{{"one", backup, "a"}, {"two", backup, ""}, {"", backup, ""}, {"one", "{", ""}, {"one", "", ""}} {
		if got := saved.Origin(test.dataset, test.backup); got != test.want {
			t.Errorf("Origin(%q, %q) = %q, want %q", test.dataset, test.backup, got, test.want)
		}
	}
}
