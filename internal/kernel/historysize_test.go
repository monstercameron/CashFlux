// SPDX-License-Identifier: MIT

package kernel_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

const megabyte = 1 << 20

// removal is an entry from some minutes ago whose undo needs about so many bytes.
func removal(f *kerneltest.Fixture, id string, minutes, size int) auditlog.Entry {
	record, _ := json.Marshal(map[string]string{"id": id, "name": strings.Repeat("x", size)})
	return auditlog.Entry{ID: id, At: f.Now().AddDate(0, 0, -1).Add(-time.Duration(minutes) * time.Minute), Command: "test.remove", Needs: "records",
		Changes: auditlog.Changes{{Table: "categories", ID: id, Before: "check", Name: id, Record: record}}}
}

func undoable(t *testing.T, f *kerneltest.Fixture) []string {
	t.Helper()
	var ids []string
	for _, e := range entries(t, f) {
		if !e.Dropped {
			ids = append(ids, e.ID)
		}
	}
	return ids
}

// The values of the newest entries stay, up to 20 MB of them. The other entries can still be read.
func TestTrimHistoryLimitsAllValuesTogether(t *testing.T) {
	f := kerneltest.New(t)
	seeded := make([]auditlog.Entry, 12)
	var newest []string
	for i := range seeded {
		seeded[i] = removal(f, string(rune('a'+i)), i, 2*megabyte-100)
		if i < 10 {
			newest = append(newest, seeded[i].ID)
		}
	}
	kerneltest.Seed(t, f, kernel.History, seeded...)
	if _, err := f.TrimHistory(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := undoable(t, f); !slices.Equal(got, newest) {
		t.Errorf("the values of %v are kept, want %v", got, newest)
	}
	all := entries(t, f)
	if last := all[len(all)-1]; len(all) != 12 || last.Changes[0].Name != "l" || last.Changes[0].Record != nil || last.Size != seeded[11].ValuesSize() {
		t.Errorf("%d entries are left, the oldest is %+v", len(all), last)
	}
	if again, err := f.TrimHistory(t.Context()); err != nil || again.Changed() {
		t.Errorf("trimming again changed %d entries: %v", len(again.Changes), err)
	}
	// One that arrives late from another device is older than some that had to go, so it goes too,
	// also when it is small enough for the room that is left.
	kerneltest.Seed(t, f, kernel.History, removal(f, "late", 100, 10))
	if _, err := f.TrimHistory(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := undoable(t, f); !slices.Equal(got, newest) {
		t.Errorf("after a late one the values of %v are kept, want %v", got, newest)
	}
}

// What was too large to keep in the first place takes no room from the others.
func TestValuesThatWereNeverKeptTakeNoRoom(t *testing.T) {
	f := kerneltest.New(t)
	kerneltest.Seed(t, f, kernel.Categories, category("a", strings.Repeat("x", 3*megabyte))) // from an earlier version
	receipt := do(t, f, remove("test.remove", "a"))
	if got := entries(t, f)[0]; got.ID != receipt.EntryID || !got.Dropped || got.ValuesSize() != 0 {
		t.Errorf("got dropped %v, size %d", got.Dropped, got.ValuesSize())
	}
}

// Old Whole entries recorded before Whole was set are compacted without evicting normal history.
func TestTrimHistoryCompactsWholeCommands(t *testing.T) {
	f := kerneltest.New(t)
	normal := removal(f, "keep", 1, megabyte)
	oldStart := removal(f, "old-start", 2, 25*megabyte)
	oldStart.Command = "setup.startOwn"
	oldStart.EntityType, oldStart.EntityID, oldStart.Summary = "category", "old-start", "Sample"
	oldSample := removal(f, "old-sample", 3, 2*megabyte)
	oldSample.Command = "setup.loadSample"
	oldUndo := removal(f, "old-undo", 4, 2*megabyte)
	oldUndo.Command = "setup.startOwn.undo"
	oldUndo.Action = auditlog.ActionUndone
	kerneltest.Seed(t, f, kernel.History, normal, oldStart, oldSample, oldUndo)
	if _, err := f.TrimHistory(t.Context()); err != nil {
		t.Fatal(err)
	}
	byID := map[string]auditlog.Entry{}
	for _, e := range entries(t, f) {
		byID[e.ID] = e
	}
	if got := byID["keep"]; got.Dropped || len(got.Changes) != 1 {
		t.Errorf("normal entry lost its values: %+v", got)
	}
	for _, id := range []string{"old-start", "old-sample", "old-undo"} {
		if got := byID[id]; !got.Whole || !got.Dropped || got.Size != 0 || got.Records != 1 || len(got.Changes) != 0 || got.EntityType != "" || got.EntityID != "" || got.Summary != "" {
			t.Errorf("%s not compacted: %+v", id, got)
		}
	}
	if again, err := f.TrimHistory(t.Context()); err != nil || again.Changed() {
		t.Errorf("second trim changed %d entries: %v", len(again.Changes), err)
	}
}
