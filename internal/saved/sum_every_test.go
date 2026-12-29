// SPDX-License-Identifier: MIT

package saved_test

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/saved"
)

// TestEveryDamagedLetterOfTheJournalIsNoticed damages the records of two saves at every place: another letter there,
// one that is missing, one too many, and all that follows gone. The journal is read as it was written, or not at all. At
// some of the places the household is opened too: as it was saved, or with the word that something is missing.
func TestEveryDamagedLetterOfTheJournalIsNoticed(t *testing.T) {
	d := onDevice(t)
	own := journalOf(d)
	saves(t, d, "Rent", "Milk")
	read := func() (any, error) {
		s := d.snapshot()
		return saved.Records(s.Values[saved.DatasetKey], s.Values[saved.HeadKey], s.Values[saved.GenerationKey], s.Workspace, s.Read)
	}
	written, err := read()
	if err != nil {
		t.Fatal(err)
	}
	whole, err := d.snapshot().Recovered()
	if err != nil || whole.Lacks || whole.Repair {
		t.Fatalf("undamaged: repair %v, lacks %v, %v", whole.Repair, whole.Lacks, err)
	}
	tried, noticed := 0, 0
	for _, key := range journalOf(d) {
		raw := d.values[key]
		if slices.Contains(own, key) {
			continue
		}
		for at := range len(raw) {
			for name, damaged := range map[string]string{
				"another letter":     raw[:at] + string(rune(raw[at]^1)) + raw[at+1:],
				"a zero":             raw[:at] + "0" + raw[at+1:],
				"a missing letter":   raw[:at] + raw[at+1:],
				"a letter too many":  raw[:at] + raw[at:at+1] + raw[at:],
				"the rest is gone":   raw[:at],
				"zeros for the rest": raw[:at] + strings.Repeat("\x00", len(raw)-at),
			} {
				if damaged == raw {
					continue
				}
				d.values[key] = damaged
				tried++
				if got, err := read(); err != nil {
					noticed++
				} else if !reflect.DeepEqual(got, written) {
					t.Errorf("%s at %d of %q is read as other changes", name, at, damaged)
				}
				if tried%997 != 0 {
					continue
				}
				if got, err := d.snapshot().Recovered(); err == nil && !got.Lacks && got.Dataset != whole.Dataset {
					t.Errorf("%s at %d of %q opens as another household", name, at, damaged)
				}
			}
		}
		d.values[key] = raw
	}
	if noticed == 0 {
		t.Errorf("none of %d damages was noticed", tried)
	}
	t.Logf("%d damages, %d noticed", tried, noticed)
}
