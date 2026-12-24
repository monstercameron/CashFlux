// SPDX-License-Identifier: MIT

package device_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
)

const oldKey = "cashflux:websearch-key"

// holders are the values in the drawer that hold the old key.
func (f *fixture) holders() []string {
	var out []string
	for name, value := range f.drawer.values {
		if name == oldKey || strings.Contains(value, "secret-search") {
			out = append(out, name)
		}
	}
	return out
}

func TestTheOldWebKeyGoesEverywhere(t *testing.T) {
	f := home(t)
	ctx := t.Context()
	must(t, f.StartSample) // keeps a copy, and the household its own key
	ok(t, f.AddBook(ctx, "boat", "Boat"))
	if _, there := f.app.GetSettingKV(oldKey); there {
		t.Error("a new workspace got the old key")
	}
	if !must(t, f.Service).OldWebKey {
		t.Fatal("the key of the workspace that is not open is not found")
	}
	f.drawer.values[oldKey] = "secret-search"
	ok(t, f.app.SetKV(oldKey, "secret-search"))
	before := f.accounts()
	told := len(f.told.receipts)

	broken := errors.New("broken")
	f.drawer.fails = broken
	if err := f.RemoveOldWebKey(ctx); !errors.Is(err, broken) || !must(t, f.Service).OldWebKey {
		t.Errorf("nothing was saved, and it says %v", err)
	}
	f.drawer.fails = nil
	ok(t, f.RemoveOldWebKey(ctx))
	if left := f.holders(); len(left) != 0 || must(t, f.Service).OldWebKey {
		t.Errorf("the key is left in %q", left)
	}
	if _, there := f.app.GetKV(oldKey); there {
		t.Error("the open household still has it")
	}
	if len(f.told.receipts) != told+1 || f.told.receipts[told].Command != "device.removeOldWebKey" {
		t.Errorf("told %+v", f.told.receipts[told:])
	}

	// Everything else is as it was.
	if f.accounts() != before {
		t.Errorf("accounts %q", f.accounts())
	}
	ok(t, f.OpenBook(ctx, "default"))
	copies := must(t, f.Safety).Copies
	if len(copies) != 1 {
		t.Fatalf("copies %+v", copies)
	}
	must(t, with(f.GoBack, copies[0].ID))
	if f.accounts() != "checking savings" || must(t, f.Service).OldWebKey {
		t.Errorf("the copy brought %q", f.accounts())
	}
	if prefs, _ := f.app.GetSettingKV("cashflux:prefs"); !strings.Contains(prefs, "secret-token") {
		t.Errorf("the connection to the server is gone: %q", prefs)
	}
	ok(t, f.RemoveOldWebKey(ctx)) // there is nothing left to remove
}

func TestAnOldWebKeyInSomethingDamaged(t *testing.T) {
	f := home(t)
	ctx := t.Context()
	ok(t, f.app.DeleteSettingKV(oldKey))
	if must(t, f.Service).OldWebKey {
		t.Error("there is none")
	}
	kept := must(t, f.StartSample)
	name := "cashflux:checkpoint-data:" + kept.ID
	whole := f.drawer.values[name]
	f.drawer.values[name] = `{"settingsState":{"` + oldKey + `":"secret-`
	fresh := device.New(f.app, device.Options{Drawer: f.drawer})
	if !must(t, fresh.Service).OldWebKey {
		t.Error("nobody can say that the key is gone")
	}
	refused(t, fresh.RemoveOldWebKey(ctx), ": "+settings.ProblemDamaged)
	// Somebody only wrote about it.
	f.drawer.values[name] = strings.Replace(whole, `"Bread"`, `"Removed `+oldKey+`"`, 1)
	if f.drawer.values[name] == whole {
		t.Fatal("the copy has no bread")
	}
	if must(t, device.New(f.app, device.Options{Drawer: f.drawer}).Service).OldWebKey {
		t.Error("a word in a transaction is no key")
	}
}
