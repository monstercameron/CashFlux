// SPDX-License-Identifier: MIT

package device_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/artifacts"
	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/domain"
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
	ok(t, f.Follow(t.Context(), start))
	if len(f.told.receipts) != 1 {
		t.Errorf("nothing has changed, and it says %+v", f.told.receipts)
	}

	ok(t, other.app.PutAccount(account("new")))
	renamed := account("checking")
	renamed.Name = "Renamed"
	ok(t, other.app.PutAccount(renamed))
	ok(t, failed(other.app.Store().DeleteTransaction("t-checking")))
	next := other.saved(t)
	ok(t, f.Follow(t.Context(), next))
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
	if err := f.Follow(t.Context(), start); !errors.Is(err, device.ErrUnsaved) || f.accounts() != before {
		t.Errorf("with an unsaved change: %v, %s", err, f.accounts())
	}
	for _, spoiled := range []string{"{", `{"schemaVersion":999999}`} {
		if f.Follow(t.Context(), []byte(spoiled)) == nil || f.Enter(t.Context(), []byte(spoiled)) == nil || f.accounts() != before {
			t.Errorf("%s is taken over", spoiled)
		}
	}
	ok(t, f.Enter(t.Context(), nil))
	if f.accounts() != "" {
		t.Errorf("it shows %s, want nothing", f.accounts())
	}
	ok(t, f.Follow(t.Context(), next))
	ok(t, f.Follow(t.Context(), nil))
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
