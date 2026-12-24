// SPDX-License-Identifier: MIT

package saved_test

import (
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/saved"
	"github.com/monstercameron/CashFlux/internal/store"
)

// write does to the device what a save asks for.
func write(d *device, values map[string]string) { maps.Copy(d.values, values) }

// changed returns the records by which a household of its own gained events with these names.
func changed(t *testing.T, names ...string) []store.RecordChange {
	t.Helper()
	s, err := store.NewMemory()
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	from, err := s.ChangeCursor()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		add(t, s, name)
	}
	through, err := s.ChangeCursor()
	if err != nil {
		t.Fatal(err)
	}
	page, err := s.CaptureChanges(from, through, 64)
	if err != nil {
		t.Fatal(err)
	}
	return page.Changes
}

func journalOf(d *device) []string {
	var keys []string
	for key, value := range d.values {
		if strings.HasPrefix(key, saved.WorkspacePrefix(place)) && value != "" {
			keys = append(keys, key)
		}
	}
	slices.Sort(keys)
	return keys
}

func baseOf(t *testing.T, d *device) saved.Base {
	t.Helper()
	b, err := saved.BaseOf(place, d.values, d.snapshot().Read)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func sorted(keys []string) []string {
	keys = slices.Clone(keys)
	slices.Sort(keys)
	return keys
}

func TestChangesFollowTheJournal(t *testing.T) {
	d := onDevice(t)
	d.values[saved.OwnerKey] = "somebody"
	b := baseOf(t, d)
	if !b.Wrapped || !slices.Equal(sorted(b.Journal), journalOf(d)) {
		t.Fatalf("the base lacks a part of the journal: %+v", b)
	}
	for i, name := range []string{"four", "five"} {
		pauses := 0
		save, err := b.Changes(changed(t, name), []string{"g4", "g5"}[i], func() { pauses++ })
		if err != nil {
			t.Fatal(err)
		}
		for _, key := range []string{saved.DatasetKey, saved.GenerationKey, saved.HeadKey, saved.OwnerKey} {
			if save.Expected[key] != d.values[key] {
				t.Errorf("save %d expects %q as %s", i, save.Expected[key], key)
			}
		}
		if pauses != 0 {
			t.Errorf("%d pauses for one record", pauses)
		}
		write(d, save.Values)
		// What the save says of the device is what is read from it.
		read := baseOf(t, d)
		if !slices.Equal(sorted(save.Next.Journal), journalOf(d)) || save.Next.Head != read.Head || save.Next.Generation != read.Generation || save.Next.Checkpoint != read.Checkpoint {
			t.Errorf("after save %d the base is %+v, and on the device lies %+v", i, save.Next, read)
		}
		b = save.Next
	}
	portable, _, repair, err := d.snapshot().Recover()
	if err != nil || repair || events(t, portable) != "base five four one three two" {
		t.Errorf("Recover = %q, repair %v, %v", portable, repair, err)
	}
	if strict, err := d.snapshot().Portable(); err != nil || events(t, strict) != "base five four one three two" {
		t.Errorf("Portable = %q, %v", strict, err)
	}
}

func TestChangesPause(t *testing.T) {
	pauses := 0
	if _, err := baseOf(t, onDevice(t)).Changes(make([]store.RecordChange, 70), "g4", func() { pauses++ }); err != nil || pauses != 2 {
		t.Errorf("%d pauses for 70 records, %v", pauses, err)
	}
}

func TestWholeClearsTheJournal(t *testing.T) {
	d := onDevice(t)
	portable, _, _, err := d.snapshot().Recover()
	if err != nil {
		t.Fatal(err)
	}
	b := baseOf(t, d)
	save := b.Whole([]byte(portable), "g4")
	if save.Expected[saved.GenerationKey] != "g3" || save.Expected[saved.HeadKey] != b.Head {
		t.Errorf("the save expects %v", save.Expected)
	}
	write(d, save.Values)
	if left := journalOf(d); len(left) != 0 {
		t.Errorf("left of the journal: %v", left)
	}
	if len(save.Next.Journal) != 0 || !save.Next.Wrapped {
		t.Errorf("the next base is %+v", save.Next)
	}
	got, _, repair, err := d.snapshot().Recover()
	if err != nil || repair || events(t, got) != everything {
		t.Errorf("Recover = %q, repair %v, %v", got, repair, err)
	}
	// The backup alone is enough as well.
	d.values[saved.DatasetKey] = "{"
	if got, _, _, err := d.snapshot().Recover(); err != nil || events(t, got) != everything {
		t.Errorf("from the backup: %q, %v", got, err)
	}
	write(d, saved.Erased([]string{d.tails[0]}))
	for _, key := range []string{saved.DatasetKey, saved.GenerationKey, saved.HeadKey, saved.BackupKey, d.tails[0]} {
		if d.values[key] != "" {
			t.Errorf("%s is left after erasing", key)
		}
	}
}

func TestBaseOf(t *testing.T) {
	d := onDevice(t)
	d.values[saved.DatasetKey] = saved.Checkpoint([]byte("{}"), "g3")
	if b := baseOf(t, d); len(b.Journal) != 0 {
		t.Errorf("the journal of another checkpoint is taken for ours: %v", b.Journal)
	}
	d = onDevice(t)
	delete(d.values, d.tails[1])
	b, err := saved.BaseOf(place, d.values, d.snapshot().Read)
	if err == nil || b.Journal != nil || b.Checkpoint != d.values[saved.DatasetKey] {
		t.Errorf("with a damaged journal: %+v, %v", b, err)
	}
	if b := baseOf(t, &device{values: map[string]string{saved.DatasetKey: "{}"}}); b.Wrapped {
		t.Error("a plain export counts as a checkpoint")
	}
	b = baseOf(t, onDevice(t))
	for _, test := range []struct {
		initialized, forced, want bool
	}{{true, false, false}, {true, true, true}, {false, false, true}} {
		if got := b.NeedsWhole(test.initialized, test.forced); got != test.want {
			t.Errorf("NeedsWhole(%v, %v) = %v", test.initialized, test.forced, got)
		}
	}
	// The keys of the journal that was replaced are cleared by the next whole save.
	if next := b.Replaced("{}", "g9"); !slices.Equal(next.Journal, b.Journal) || next.Head != "" || next.Whole([]byte("{}"), "g10").Values[b.Journal[0]] != "" {
		t.Errorf("Replaced = %+v", next)
	}
}

func TestRepair(t *testing.T) {
	d := onDevice(t)
	d.values[saved.OwnerKey] = "somebody"
	old := saved.WorkspacePrefix(place) + "old:0"
	d.values[old] = ""
	s := d.snapshot()
	s.Errors[d.tails[2]] = errDamaged
	delete(d.values, d.tails[2])
	portable, _, repair, err := s.Recover()
	if err != nil || !repair {
		t.Fatalf("repair %v, %v", repair, err)
	}
	fix := s.Repair(portable, "g4", "kept")
	if _, writes := fix.Values[old]; writes || !slices.Contains(fix.Conditions, old) {
		t.Error("a deleted key is written again, or not compared")
	}
	if !slices.Contains(fix.Conditions, d.tails[2]) {
		t.Error("the damaged save is not compared")
	}
	var kept saved.RecoveryCopy
	if err := json.Unmarshal([]byte(fix.Values["kept"]), &kept); err != nil || kept.Head != d.values[saved.HeadKey] || fix.Copy != fix.Values["kept"] {
		t.Errorf("the copy is %q, %v", fix.Values["kept"], err)
	}
	s.Repaired(fix)
	got, _, again, err := s.Recover()
	if err != nil || again || events(t, got) != "base one two" {
		t.Errorf("after the repair: %q, repair %v, %v", got, again, err)
	}
	if len(journalOf(d)) != 0 || len(s.Errors) != 0 {
		t.Errorf("left: %v, %v", journalOf(d), s.Errors)
	}
}

func TestPortableGivesNothingUp(t *testing.T) {
	d := onDevice(t)
	s := d.snapshot()
	s.Open = func(raw string) (string, error) { return raw, nil }
	if got, err := s.Portable(); err != nil || events(t, got) != everything {
		t.Errorf("Portable = %q, %v", got, err)
	}
	s.Open = func(string) (string, error) { return "", errDamaged }
	if _, err := s.Portable(); !errors.Is(err, errDamaged) {
		t.Errorf("without the passcode: %v", err)
	}
	delete(d.values, d.tails[1])
	if _, err := d.snapshot().Portable(); err == nil {
		t.Error("a missing save: no error")
	}
	s = d.snapshot()
	s.Errors[saved.HeadKey] = errDamaged
	if _, err := s.Portable(); !errors.Is(err, errDamaged) {
		t.Errorf("a damaged head: %v", err)
	}
}

// sampled returns a device that holds the example.
func sampled(t *testing.T) *device {
	t.Helper()
	dataset, err := store.Export(store.Dataset{KV: map[string]string{"cashflux:sampleActive": "1"}})
	if err != nil {
		t.Fatal(err)
	}
	return &device{values: saved.Whole(place, "", "s0", dataset, nil)}
}

func TestChoose(t *testing.T) {
	const prefix = "cashflux:quarantine:"
	household := onDevice(t).snapshot().Copy()
	other := onDevice(t)
	more, err := baseOf(t, other).Changes(changed(t, "four"), "g4", func() {})
	if err != nil {
		t.Fatal(err)
	}
	write(other, more.Values)
	for name, test := range map[string]struct {
		copies map[string]string
		hosted bool
		source string
		many   bool
	}{
		"nothing":                         {},
		"one household":                   {copies: map[string]string{prefix + "1": household}, source: prefix + "1"},
		"why it is there is no household": {copies: map[string]string{prefix + "1:reason": household}},
		"under another name":              {copies: map[string]string{"cashflux:other": household}},
		"restored before":                 {copies: map[string]string{prefix + "1": household, saved.SourceKey: prefix + "1"}},
		"no text of ours":                 {copies: map[string]string{prefix + "1": "{"}},
		"of another workspace":            {copies: map[string]string{prefix + "1": strings.ReplaceAll(household, `"workspace":"`+place+`"`, `"workspace":"work"`)}},
		"without an account, hosted":      {copies: map[string]string{prefix + "1": household}, hosted: true},
		"two households":                  {copies: map[string]string{prefix + "1": household, prefix + "2": other.snapshot().Copy()}, many: true},
	} {
		t.Run(name, func(t *testing.T) {
			d := sampled(t)
			write(d, test.copies)
			current, sample := d.snapshot().Sample()
			if !sample {
				t.Fatal("the example is not known as one")
			}
			got := d.snapshot().Choose(prefix, current, test.hosted)
			if got.Source != test.source || got.Several != test.many || (got.Portable != "") != (test.source != "") {
				t.Fatalf("Choose = %+v", got)
			}
			if test.source == "" {
				return
			}
			fix := d.snapshot().Restore(got, "", "s1", "kept")
			if !slices.Contains(fix.Conditions, test.source) || fix.Values["kept"] != fix.Copy || fix.Values[saved.SourceKey] != test.source {
				t.Errorf("Restore = %+v", fix)
			}
			write(d, fix.Values)
			if portable, sample := d.snapshot().Sample(); sample || events(t, portable) != everything {
				t.Errorf("restored: %q, the example %v", portable, sample)
			}
			// The same copy is not chosen a second time.
			if again := d.snapshot().Choose(prefix, got.Portable, false); again.Portable != "" {
				t.Errorf("chosen again: %+v", again)
			}
		})
	}
	d := onDevice(t)
	d.values[saved.DatasetKey], d.values[saved.BackupKey] = "{", ""
	if _, sample := d.snapshot().Sample(); sample {
		t.Error("what cannot be read counts as the example")
	}
}
