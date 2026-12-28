// SPDX-License-Identifier: MIT

package keep_test

import (
	"errors"
	"maps"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/keep"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/saved"
)

// blanks are texts that no version has ever saved as a household.
var blanks = map[string]string{
	"an object with nothing in it": "{}", "nothing": "null", "a list": "[]", "an empty text": "",
	"a version alone": `{"schemaVersion":3}`, "a version and settings": `{"schemaVersion":3,"settings":{"baseCurrency":"USD"}}`,
	"nothing in the usual wrapping": saved.Checkpoint([]byte("{}"), "g"), "half a wrapping": `{"schemaVersion":4,"cashfluxRecordCheck`,
}

// An empty household never takes the place of one that was here without a word.
func TestABlankHouseholdIsDamaged(t *testing.T) {
	for name, blank := range blanks {
		if blank == "" {
			continue // without a backup and a journal it is a device that never had a household
		}
		t.Run(name, func(t *testing.T) {
			d := newDisk()
			fill(t, d)
			d.values[saved.DatasetKey], d.values[saved.HeadKey] = blank, ""
			delete(d.values, saved.BackupKey)
			before := maps.Clone(d.values)

			w := closed(t, d)
			if err := w.open(t); !errors.Is(err, keep.ErrDamaged) {
				t.Fatalf("Open = %v", err)
			}
			w.is(t, settings.SavingStatus{State: settings.SavingUnopened, Trouble: settings.TroubleDamaged, Copied: true})
			w.change(t, "new")
			if err := w.Save(t.Context()); err == nil || w.clock.planned != nil || !maps.Equal(before, d.values) {
				t.Errorf("it is saved over: %v", err)
			}
			ok(t, w.StartOver(t.Context()))
			d.holds(t, "new")
			if !strings.Contains(strings.Join(values(d.values, saved.RecoveryPrefix), ""), "cashfluxRecordRecovery") {
				t.Error("no copy of what was there is kept")
			}
		})
	}
}

// With the backup beside it the household comes back, and the window says that something may be missing.
func TestABlankHouseholdComesBackFromItsBackup(t *testing.T) {
	for name, blank := range blanks {
		t.Run(name, func(t *testing.T) {
			d := newDisk()
			w := open(t, d)
			w.change(t, "one")
			w.clock.ring(t)
			d.values[saved.DatasetKey] = blank

			w = open(t, d)
			w.shows(t, "one")
			w.change(t, "two")
			w.clock.ring(t)
			d.holds(t, "one two")
		})
	}
}

func TestANewDeviceStartsWithoutAWord(t *testing.T) {
	d := newDisk()
	w := closed(t, d)
	if there, err := w.Open(t.Context(), w.home); there || err != nil || w.Lacks() {
		t.Fatalf("Open = %v, %v", there, err)
	}
	w.is(t, settings.SavingStatus{Copied: w.Status().Copied})
	w.change(t, "one")
	w.clock.ring(t)
	d.holds(t, "one")
}
