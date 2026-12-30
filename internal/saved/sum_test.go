// SPDX-License-Identifier: MIT

package saved_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/saved"
	"github.com/monstercameron/CashFlux/internal/store"
)

// saves writes one save for each name into the journal of d.
func saves(t *testing.T, d *device, names ...string) {
	t.Helper()
	b := baseOf(t, d)
	for i, name := range names {
		save, err := b.Changes(changed(t, name), fmt.Sprintf("sum-%d", i), func() {})
		if err != nil {
			t.Fatal(err)
		}
		write(d, save.Values)
		b = save.Next
	}
}

// TestADamagedRecordCountsAsMissing: one letter is another one, and what is there still reads like a record. It is not
// taken for what somebody entered.
func TestADamagedRecordCountsAsMissing(t *testing.T) {
	for name, damage := range map[string]func(key, raw string) string{
		"a record": func(key, raw string) string {
			return strings.Replace(raw, "Rent", "Bent", 1)
		},
		"a list of records": func(key, raw string) string {
			return strings.Replace(raw, `"from":`, `"fron":`, 1)
		},
	} {
		t.Run(name, func(t *testing.T) {
			d := onDevice(t)
			before, err := d.snapshot().Recovered()
			if err != nil {
				t.Fatal(err)
			}
			own := journalOf(d)
			saves(t, d, "Rent")
			whole, err := d.snapshot().Recovered()
			if err != nil || whole.Lacks || whole.Repair || whole.Dataset == before.Dataset {
				t.Fatalf("undamaged: repair %v, lacks %v, %v", whole.Repair, whole.Lacks, err)
			}
			touched := 0
			for _, key := range journalOf(d) {
				if raw := d.values[key]; !slices.Contains(own, key) {
					if d.values[key] = damage(key, raw); d.values[key] != raw {
						touched++
					}
				}
			}
			if touched != 1 {
				t.Fatalf("%d records damaged, want 1", touched)
			}
			got, err := d.snapshot().Recovered()
			if err != nil || !got.Repair || !got.Lacks || got.Missing != 1 {
				t.Errorf("repair %v, lacks %v, %d missing, %v; want one save missing", got.Repair, got.Lacks, got.Missing, err)
			}
			if events(t, got.Dataset) != events(t, before.Dataset) {
				t.Errorf("the household has %s, want %s", events(t, got.Dataset), events(t, before.Dataset))
			}
			if _, _, err := d.snapshot().VerifiedChain(d.values[saved.GenerationKey]); err == nil {
				t.Error("the journal passes for whole")
			}
			if !strings.Contains(d.snapshot().Copy(), "Rent"[1:]) {
				t.Error("the copy of what could not be read does not have it")
			}
		})
	}
}

// TestRecordsFromBeforeTheChecksum are read as they are, also next to new ones.
func TestRecordsFromBeforeTheChecksum(t *testing.T) {
	d := onDevice(t)
	saves(t, d, "Rent", "Milk", "Fuel")
	want, err := d.snapshot().Recovered()
	if err != nil {
		t.Fatal(err)
	}
	keys, old := journalOf(d), 0
	for i, key := range keys {
		if raw := d.values[key]; i%2 == 0 && strings.HasPrefix(raw, `{"sum":"`) {
			_, rest, _ := strings.Cut(raw, ",")
			d.values[key] = "{" + rest
			old++
		}
	}
	got, err := d.snapshot().Recovered()
	if err != nil || old == 0 || got.Repair || got.Lacks || got.Dataset != want.Dataset {
		t.Errorf("%d records without a checksum: repair %v, lacks %v, %v", old, got.Repair, got.Lacks, err)
	}
}

// BenchmarkChanges is what adding a save to the journal costs, for one record and for a large file.
func BenchmarkChanges(b *testing.B) {
	for _, size := range []int{1, 500} {
		b.Run(fmt.Sprint(size), func(b *testing.B) {
			record := store.RecordChange{Table: "transactions", ID: "t", After: []byte(`{"id":"t","note":"` + strings.Repeat("Groceries ", 60) + `"}`)}
			records := slices.Repeat([]store.RecordChange{record}, size)
			base := saved.Base{Workspace: place}
			for b.Loop() {
				if _, err := base.Changes(records, "g", func() {}); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
