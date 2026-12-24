// SPDX-License-Identifier: MIT

package saved_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/saved"
	"github.com/monstercameron/CashFlux/internal/store"
)

// checkpointOf is a checkpoint as the app of a version wrote it. Its outer number is one ahead.
func checkpointOf(t *testing.T, version int, ds store.Dataset) string {
	t.Helper()
	out := saved.Checkpoint(exported(t, ds), "g0")
	for ahead := range 2 {
		for _, form := range []string{`"schemaVersion":%d`, `"schemaVersion": %d`} {
			out = strings.Replace(out, fmt.Sprintf(form, store.SchemaVersion+ahead), fmt.Sprintf(form, version+ahead), 1)
		}
	}
	return out
}

// The records behind a checkpoint are in the units of the version that wrote both.
func TestAJournalIsReadInTheUnitsItWasWrittenIn(t *testing.T) {
	raw, err := json.Marshal(domain.Account{ID: "won", Name: "Won", Currency: "KRW", Class: domain.ClassAsset, Type: domain.TypeChecking, OpeningBalance: money.New(5000, "KRW")})
	if err != nil {
		t.Fatal(err)
	}
	records := []store.RecordChange{{Table: "accounts", ID: "won", After: raw}}
	known := store.Settings{BaseCurrency: "USD", TwoDecimals: currency.Units{"KRW"}}
	for _, tt := range []struct {
		name    string
		version int
		before  store.Settings
		want    string
	}{
		{"of version 2", 2, store.Settings{BaseCurrency: "USD"}, "50.00"},
		{"of this version", store.SchemaVersion, store.Settings{BaseCurrency: "USD"}, "5000"},
		{"of this version, in a household from before", store.SchemaVersion, known, "50.00"},
	} {
		portable, err := saved.Portable(checkpointOf(t, tt.version, store.Dataset{Settings: tt.before}), records)
		if err != nil {
			t.Fatalf("%s: %v", tt.name, err)
		}
		ds := imported(t, []byte(portable))
		if got := ds.Settings.TwoDecimals.Plain(ds.Accounts[0].OpeningBalance); got != tt.want {
			t.Errorf("%s: %s won, want %s", tt.name, got, tt.want)
		}
	}
}

// Behind a checkpoint of version 2, the app of that version would open the records of this one without a
// word. So the first save after the update writes the household whole.
func TestNoJournalFollowsACheckpointOfAnEarlierVersion(t *testing.T) {
	for version, want := range map[int]bool{1: false, 2: false, store.SchemaVersion: true} {
		d := &device{values: map[string]string{saved.DatasetKey: checkpointOf(t, version, store.Dataset{})}}
		if got := baseOf(t, d).Wrapped; got != want {
			t.Errorf("behind a checkpoint of version %d: %v, want %v", version, got, want)
		}
	}
}
