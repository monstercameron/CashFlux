// SPDX-License-Identifier: MIT

package device_test

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/store"
)

// Putting another household in place of the open one waits for the browser's storage. What a person or the
// app enters in the meantime was said to be done, so it has to be in the household that is kept.
func TestWhatIsEnteredWhileAnotherHouseholdOpensIsKept(t *testing.T) {
	const want = "card checking savings"
	for name, change := range map[string]func(*testing.T, *fixture) func(){
		"go back to a copy": func(t *testing.T, f *fixture) func() {
			earlier := must(t, with(f.KeepCopy, settings.CopyDebts))
			return func() {
				kept := must(t, with(f.GoBack, earlier.ID))
				must(t, with(f.GoBack, kept.ID))
			}
		},
		"bring a backup in": func(t *testing.T, f *fixture) func() {
			in := f.read(t, must(t, with(f.Backup, "")).Data, "")
			return func() {
				kept := must(t, with(f.Accept, in.ID))
				must(t, with(f.GoBack, kept.ID))
			}
		},
		"start the sample": func(t *testing.T, f *fixture) func() {
			return func() {
				kept, err := f.StartSample(t.Context())
				ok(t, err)
				must(t, with(f.GoBack, kept.ID))
			}
		},
		"open another workspace": func(t *testing.T, f *fixture) func() {
			first := must(t, f.Books).List[0].ID
			ok(t, f.AddBook(t.Context(), "boat", "Boat"))
			ok(t, f.OpenBook(t.Context(), first))
			return func() {
				ok(t, f.OpenBook(t.Context(), "boat"))
				if got := f.accounts(); got != "" {
					t.Errorf("the other workspace has %q", got)
				}
				ok(t, f.OpenBook(t.Context(), first))
			}
		},
		"add a workspace": func(t *testing.T, f *fixture) func() {
			first := must(t, f.Books).List[0].ID
			return func() {
				ok(t, f.AddBook(t.Context(), "boat", "Boat"))
				ok(t, f.OpenBook(t.Context(), first))
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := home(t)
			run := change(t, f)
			f.drawer.during = func() { ok(t, f.app.PutAccount(account("card"))) }
			run()
			if got := f.accounts(); got != want {
				t.Errorf("accounts %q, want %q", got, want)
			}
		})
	}
}

// What sync still has to send is noted with the household that opens. When that one does not open after all,
// the note goes back as well, and so does everything else.
func TestAHouseholdThatDoesNotOpenLeavesNothing(t *testing.T) {
	app, err := appstate.New(io.Discard, false)
	ok(t, err)
	fill(t, app, "checking")
	f := &fixture{app: app, drawer: &drawer{values: map[string]string{}}, told: &counter{}, ai: &service{}}
	f.Device = device.New(app, device.Options{Drawer: f.drawer, Observers: []kernel.Observer{f.told}, AI: f.ai,
		KeepUnsent: func(_ string, _ []store.RecordChange, _ bool, values map[string]string) (func(), error) {
			values["unsent"] = "everything"
			return func() {}, nil
		}})
	earlier := must(t, with(f.KeepCopy, settings.CopyDebts))
	must(t, f.Save)
	delete(f.drawer.values, "unsent")
	before, told := maps.Clone(f.drawer.values), len(f.told.receipts)

	entered := "checking"
	var enter func()
	enter = func() {
		next := fmt.Sprintf("later-%02d", strings.Count(entered, " "))
		ok(t, app.PutAccount(account(next)))
		entered += " " + next
		f.drawer.during = enter
	}
	f.drawer.during = enter
	if err := failed(f.GoBack(t.Context(), earlier.ID)); !errors.Is(err, kernel.ErrConflict) {
		t.Errorf("the household never rested: %v", err)
	}
	if !maps.Equal(f.drawer.values, before) || len(f.told.receipts) != told {
		t.Errorf("%d values, want %d as before, and %d receipts", len(f.drawer.values), len(before), len(f.told.receipts)-told)
	}
	if got := f.accounts(); got != entered {
		t.Errorf("accounts %q, want %q", got, entered)
	}
}
