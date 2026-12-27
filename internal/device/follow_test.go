// SPDX-License-Identifier: MIT

package device_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/artifacts"
	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/store"
)

// saved is what lies on the device after everything is saved.
func (f *fixture) saved(t *testing.T) []byte {
	t.Helper()
	ok(t, failed(f.Save(t.Context())))
	return []byte(f.drawer.values["cashflux:dataset"])
}

func (f *fixture) nothingToSave(t *testing.T) {
	t.Helper()
	if saved, err := f.Save(t.Context()); saved || err != nil {
		t.Errorf("what came from the device is saved again: %v, %v", saved, err)
	}
}

func (f *fixture) follows(t *testing.T, dataset []byte) {
	t.Helper()
	if again, err := f.Follow(t.Context(), dataset); again || err != nil {
		t.Fatalf("Follow = %v, %v", again, err)
	}
}

// Another window has saved: this one takes over what differs, and only that.
func TestFollow(t *testing.T) {
	f, other := home(t), home(t)
	start := other.saved(t)
	ok(t, f.Enter(t.Context(), start))
	f.nothingToSave(t)
	if got := f.told.receipts; len(got) != 1 || got[0].Command != device.CommandEnter || !got[0].Whole {
		t.Fatalf("told %+v", got)
	}
	if got := f.app.Settings().OpenAIKey; got != "secret-openai" {
		t.Errorf("the key of the AI service is %q", got)
	}
	f.follows(t, start)
	if len(f.told.receipts) != 1 {
		t.Errorf("nothing has changed, and it says %+v", f.told.receipts)
	}

	ok(t, other.app.PutAccount(account("new")))
	renamed := account("checking")
	renamed.Name = "Renamed"
	ok(t, other.app.PutAccount(renamed))
	ok(t, failed(other.app.Store().DeleteTransaction("t-checking")))
	next := other.saved(t)
	f.follows(t, next)
	if got := f.accounts(); got != other.accounts() || len(f.app.Transactions()) != 0 {
		t.Errorf("it shows %s and %d transactions, want %s", got, len(f.app.Transactions()), other.accounts())
	}
	f.nothingToSave(t)
	if got := f.app.Settings().OpenAIKey; got != "secret-openai" {
		t.Errorf("the key of the AI service is %q", got)
	}
	receipt := f.told.receipts[len(f.told.receipts)-1]
	changed := map[string]bool{}
	for _, c := range receipt.Changes {
		changed[c.ID] = true
	}
	if receipt.Command != device.CommandFollow || !receipt.Whole || !changed["new"] || !changed["checking"] || !changed["t-checking"] || changed["savings"] {
		t.Errorf("told %+v", receipt)
	}

	ok(t, f.app.PutAccount(account("mine")))
	before := f.accounts()
	if _, err := f.Follow(t.Context(), start); !errors.Is(err, device.ErrUnsaved) || f.accounts() != before {
		t.Errorf("with an unsaved change: %v, %s", err, f.accounts())
	}
	for _, spoiled := range []string{"{", `{"schemaVersion":999999}`} {
		if failed(f.Follow(t.Context(), []byte(spoiled))) == nil || f.Enter(t.Context(), []byte(spoiled)) == nil || f.accounts() != before {
			t.Errorf("%s is taken over", spoiled)
		}
	}
	ok(t, f.Enter(t.Context(), nil))
	if f.accounts() != "" {
		t.Errorf("it shows %s, want nothing", f.accounts())
	}
	f.follows(t, next)
	f.follows(t, nil)
	if f.accounts() != "" {
		t.Errorf("the other window deleted everything, and it shows %s", f.accounts())
	}
	if got := f.app.Settings().OpenAIKey; got != "" {
		t.Errorf("everything was deleted, and the key is still %q", got)
	}
}

// A copy of the window has what is not saved, does not need the device, and has no secrets.
func TestWindow(t *testing.T) {
	f := home(t)
	f.drawer.fails = device.ErrNoRoom
	ok(t, f.app.PutAccount(account("unsaved")))
	ok(t, f.app.Store().PutArtifact(domain.Artifact{ID: "gone", Name: "receipt.jpg", Kind: artifacts.KindImage, Size: 10}))
	file := must(t, f.Window)
	ds, err := store.Import(file.Data)
	ok(t, err)
	if len(ds.Accounts) != 3 || strings.Contains(string(file.Data), "secret-") {
		t.Errorf("%d accounts, or a secret", len(ds.Accounts))
	}
	if len(file.Left) != 1 || file.Left[0] != "receipt.jpg" || !strings.HasPrefix(file.Name, "cashflux-window-") {
		t.Errorf("%s without %v", file.Name, file.Left)
	}
}

// After another household was opened, or everything was erased, there is nothing to save: a save would
// put an empty household where there is none.
func TestNothingIsSavedAfterErasing(t *testing.T) {
	f := home(t)
	f.saved(t)
	ok(t, failed(f.StartSample(t.Context())))
	f.nothingToSave(t)
	if last := f.told.receipts[len(f.told.receipts)-1]; !last.Whole {
		t.Errorf("told %+v", last)
	}
	ok(t, failed(f.Erase(t.Context(), f.names(t))))
	f.nothingToSave(t)
	if raw, there := f.drawer.values["cashflux:dataset"]; there {
		t.Errorf("a household of %d bytes is back", len(raw))
	}
}

// What the app did by itself since the last save is given up for what the other window saved, and it is
// told to do it again. Anything else that is not saved keeps the window from following.
func TestFollowGivesUpOnlyTheAppsOwnWork(t *testing.T) {
	do := func(t *testing.T, f *fixture, needs kernel.Access, name string) {
		t.Helper()
		host, err := apphost.New(f.app, apphost.Options{})
		ok(t, err)
		_, err = host.Kernel.Do(t.Context(), kernel.Command{Name: "test." + name, Needs: needs, Plan: func(tx *kernel.Tx) error {
			return kernel.Put(tx, kernel.Accounts, account(name))
		}})
		ok(t, err)
	}
	note := func(t *testing.T, f *fixture) {
		t.Helper()
		_, at, err := f.app.Store().GetRecord(t.Context(), kernel.Values.Table(), artifacts.PlacesKey)
		ok(t, err)
		_, err = f.app.Store().CommitAt(t.Context(), at, []store.RecordChange{{Table: kernel.Values.Table(), ID: artifacts.PlacesKey, After: []byte(`"{}"`)}})
		ok(t, err)
	}
	for name, test := range map[string]struct {
		work func(*testing.T, *fixture)
		own  bool
	}{
		"of its own":  {func(t *testing.T, f *fixture) { do(t, f, kernel.Automatic, "due") }, true},
		"twice":       {func(t *testing.T, f *fixture) { do(t, f, kernel.Automatic, "due"); do(t, f, kernel.Automatic, "fee") }, true},
		"of a person": {func(t *testing.T, f *fixture) { do(t, f, kernel.EditRecords, "mine") }, false},
		"of both": {func(t *testing.T, f *fixture) {
			do(t, f, kernel.EditRecords, "mine")
			do(t, f, kernel.Automatic, "due")
		}, false},
		"where files are": {note, true},
		"where files are and of a person": {func(t *testing.T, f *fixture) {
			note(t, f)
			do(t, f, kernel.EditRecords, "mine")
		}, false},
		"that no history knows": {func(t *testing.T, f *fixture) { ok(t, f.app.Store().PutAccount(account("mine"))) }, false},
	} {
		t.Run(name, func(t *testing.T) {
			f, other := home(t), home(t)
			ok(t, f.Enter(t.Context(), other.saved(t)))
			f.nothingToSave(t)
			ok(t, other.app.PutAccount(account("new")))
			next := other.saved(t)
			test.work(t, f)
			before := f.accounts()
			again, err := f.Follow(t.Context(), next)
			switch {
			case test.own && (!again || err != nil || f.accounts() != other.accounts()):
				t.Errorf("Follow = %v, %v, and it shows %s", again, err, f.accounts())
			case !test.own && (!errors.Is(err, device.ErrUnsaved) || f.accounts() != before):
				t.Errorf("Follow = %v, %v, and it shows %s", again, err, f.accounts())
			}
			if test.own {
				f.nothingToSave(t)
			}
		})
	}
}

// Hand gives out what the window shows, also when nothing has changed, and counts it as saved only when
// it was taken.
func TestHand(t *testing.T) {
	f := home(t)
	ok(t, f.app.PutAccount(account("new")))
	if err := f.Hand(t.Context(), func([]byte) error { return device.ErrNoRoom }); !errors.Is(err, device.ErrNoRoom) {
		t.Errorf("Hand = %v", err)
	}
	for range 2 {
		var got []byte
		ok(t, f.Hand(t.Context(), func(dataset []byte) error { got = dataset; return nil }))
		if ds, err := store.Import(got); err != nil || len(ds.Accounts) != 3 {
			t.Errorf("%d accounts, %v", len(ds.Accounts), err)
		}
		f.nothingToSave(t)
	}
}
