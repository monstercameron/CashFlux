// SPDX-License-Identifier: MIT

package syncengine

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/syncstate"
)

// pair is two devices with the same household, in dollars, and nothing on the way.
func pair(t *testing.T) (a, b *device) {
	t.Helper()
	h := newDevices(t, 1, 2)
	h.calm = true
	return h.devices[0], h.devices[1]
}

func syncs(t *testing.T, d *device) syncstate.SyncPhase {
	t.Helper()
	if err := d.engine.SyncOnce(t.Context()); err != nil {
		t.Fatalf("device %s: %v", d.name, err)
	}
	return d.engine.Status().Phase
}

// savings is an account of 5,000 of the smallest units.
func savings(id, code string) domain.Account {
	return domain.Account{ID: id, Name: "Savings " + id, Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: code, OpeningBalance: money.New(5000, code)}
}

// opens adds an account and queues it. An old app counts it with two decimals and does not say so in what it
// queues. The household of the device is then as this version opens it.
func (d *device) opens(t *testing.T, account domain.Account, oldApp bool) {
	t.Helper()
	raw, err := json.Marshal(account)
	if err != nil {
		t.Fatal(err)
	}
	units, err := d.Units() // what somebody enters is counted like the rest of the household
	if err != nil {
		t.Fatal(err)
	}
	if oldApp {
		units = currency.OnceTwoDecimals()
	}
	changes := captureDelta(t, d.local.db, func() {
		if err := d.local.db.ReplayFrom([]store.RecordChange{{Table: accountTable, ID: account.ID, After: raw}}, units); err != nil {
			t.Fatal(err)
		}
	})
	if oldApp {
		changes = slices.DeleteFunc(changes, func(c store.RecordChange) bool { return c.Table == "settings" })
	}
	if err := d.engine.EnqueueRecords("open-"+d.name+account.ID, changes); err != nil {
		t.Fatal(err)
	}
	if !oldApp {
		return
	}
	queue, err := d.LoadOutbox()
	if err != nil {
		t.Fatal(err)
	}
	last := &queue[len(queue)-1]
	last.Version, last.TwoDecimals = 0, nil
	if err := d.memStateStore.SaveOutbox(queue); err != nil {
		t.Fatal(err)
	}
}

// holds checks that a device has this account and counts it so.
func (d *device) holds(t *testing.T, id, want string) {
	t.Helper()
	units, err := d.Units()
	if err != nil {
		t.Fatal(err)
	}
	accounts, err := d.local.db.ListAccounts()
	if err != nil {
		t.Fatal(err)
	}
	got := "nothing"
	for _, a := range accounts {
		if a.ID == id {
			got = units.Plain(a.OpeningBalance) + " " + a.Currency
		}
	}
	if got != want {
		t.Errorf("device %s: %s holds %s, want %s", d.name, id, got, want)
	}
}

// An app from before counts won with two decimals. A household of this version that never used won takes
// them over as they were meant, and goes on so on every device.
func TestAnOldAppsRecordsKeepTheirWorth(t *testing.T) {
	a, b := pair(t)
	a.opens(t, savings("old", "KRW"), true)
	for _, d := range []*device{a, b, a} {
		if phase := syncs(t, d); phase != syncstate.PhaseSynced {
			t.Fatalf("device %s: %s", d.name, phase)
		}
	}
	b.opens(t, savings("later", "KRW"), false)
	syncs(t, b)
	syncs(t, a)
	for _, d := range []*device{a, b} {
		d.holds(t, "old", "50.00 KRW")
		d.holds(t, "later", "50.00 KRW")
	}
	// Another device begins with the log and the whole copies on the server.
	c := newDeviceOf(t, a)
	syncs(t, c)
	c.holds(t, "old", "50.00 KRW")
	c.holds(t, "later", "50.00 KRW")
}

func newDeviceOf(t *testing.T, of *device) *device {
	t.Helper()
	d := &device{memStateStore: newMemStateStore(), h: of.h, name: "C", local: newSQLiteLocalAdapter(t)}
	d.open()
	return d
}

func TestAnOldAppsWholeCopyKeepsItsWorth(t *testing.T) {
	a, b := pair(t)
	a.opens(t, savings("old", "KRW"), true)
	raw, err := a.ExportRedactedJSON()
	if err != nil {
		t.Fatal(err)
	}
	var copied map[string]any
	if err := json.Unmarshal(raw, &copied); err != nil {
		t.Fatal(err)
	}
	copied["schemaVersion"] = 2
	delete(copied["settings"].(map[string]any), "twoDecimals")
	if raw, err = json.Marshal(copied); err != nil {
		t.Fatal(err)
	}
	if err := a.memStateStore.SaveOutbox(nil); err != nil {
		t.Fatal(err)
	}
	if err := a.engine.EnqueueSnapshot("whole", raw); err != nil {
		t.Fatal(err)
	}
	syncs(t, a)
	syncs(t, b)
	b.holds(t, "old", "50.00 KRW")
	c := newDeviceOf(t, a)
	syncs(t, c)
	c.holds(t, "old", "50.00 KRW")
}

// Two devices are updated apart from each other, and each has something in a currency that the other does
// not know of.
func TestDevicesUpdatedApartKeepBothUnits(t *testing.T) {
	a, b := pair(t)
	a.opens(t, savings("won", "KRW"), true)
	b.opens(t, savings("dinar", "KWD"), true)
	b.opens(t, savings("krona", "ISK"), false)
	for _, d := range []*device{a, b, a} {
		if phase := syncs(t, d); phase != syncstate.PhaseSynced {
			t.Fatalf("device %s: %s", d.name, phase)
		}
	}
	for _, d := range []*device{a, b} {
		d.holds(t, "won", "50.00 KRW")
		d.holds(t, "dinar", "50.00 KWD")
		d.holds(t, "krona", "5000 ISK")
	}
}

// Both began to use won, one before the update and one after it. No device may read the amounts of the
// other in its own way, so a person chooses.
func TestTheSameCurrencyInTwoUnitsIsAConflict(t *testing.T) {
	for _, first := range []string{"the old one", "the new one"} {
		a, b := pair(t)
		a.opens(t, savings("old", "KRW"), true)
		b.opens(t, savings("new", "KRW"), false)
		sent, asked := a, b
		if first == "the new one" {
			sent, asked = b, a
		}
		syncs(t, sent)
		if phase := syncs(t, asked); phase != syncstate.PhaseConflict {
			t.Fatalf("%s came first: %s, want a conflict", first, phase)
		}
		a.holds(t, "old", "50.00 KRW")
		a.holds(t, "new", "nothing")
		b.holds(t, "new", "5000 KRW")
		b.holds(t, "old", "nothing")

		if _, err := asked.engine.ResolveMerge(t.Context(), PreferLocal); !errors.Is(err, store.ErrOtherDecimals) {
			t.Errorf("%s came first: putting them together says %v, want ErrOtherDecimals", first, err)
		}
		if err := asked.engine.ResolveUseServer(t.Context()); err != nil {
			t.Fatal(err)
		}
		for _, d := range []*device{sent, asked} {
			if phase := syncs(t, d); phase != syncstate.PhaseSynced {
				t.Errorf("%s came first, afterwards device %s: %s", first, d.name, phase)
			}
			if first == "the old one" {
				d.holds(t, "old", "50.00 KRW")
				d.holds(t, "new", "nothing")
			} else {
				d.holds(t, "new", "5000 KRW")
				d.holds(t, "old", "nothing")
			}
		}
	}
}

func TestAMergeKeepsTheUnitsOfBothDevices(t *testing.T) {
	base := household()
	local, server := household(), household()
	local.Accounts = append(local.Accounts, savings("won", "KRW"))
	local.Settings.TwoDecimals = currency.Units{"KRW"}
	server.Accounts = append(server.Accounts, savings("dinar", "KWD"), savings("krona", "ISK"))
	server.Settings.TwoDecimals = currency.Units{"KWD"}
	for _, prefer := range []MergePreference{PreferLocal, PreferServer} {
		got := merge(t, base, local, server, prefer)
		if want := (currency.Units{"KRW", "KWD"}); !slices.Equal(got.Settings.TwoDecimals, want) {
			t.Errorf("preferring %v: units %v, want %v", prefer, got.Settings.TwoDecimals, want)
		}
		if len(got.Accounts) != 5 {
			t.Errorf("preferring %v: %d accounts, want 5", prefer, len(got.Accounts))
		}
	}
}

// The numbers of the batches are what tells an old app's records from new ones, so an entry that waited in
// the queue during the update goes out with the number it was written under.
func TestWhatWaitedDuringTheUpdateKeepsItsVersion(t *testing.T) {
	at := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	var old OutboxEntry
	if err := json.Unmarshal([]byte(`{"changeId":"c","kind":"records","changes":[]}`), &old); err != nil {
		t.Fatal(err)
	}
	old.QueuedAt = at
	if got := old.ToBatch(); got.Version != 1 || !slices.Equal(got.units(), currency.OnceTwoDecimals()) {
		t.Errorf("version %d with units %v, want 1 with all that were once kept with two", got.Version, got.units())
	}
	now := OutboxEntry{Version: BatchFormatVersion, TwoDecimals: currency.Units{"KRW"}}
	if got := now.ToBatch(); got.Version != BatchFormatVersion || !slices.Equal(got.units(), currency.Units{"KRW"}) {
		t.Errorf("version %d with units %v, want %d with KRW", got.Version, got.units(), BatchFormatVersion)
	}
}
