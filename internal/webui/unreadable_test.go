// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package webui

import (
	"context"
	"encoding/json"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/activity"
	"github.com/monstercameron/CashFlux/internal/settings"
)

// notLoaded are the words of a page, or of a part of one, that did not open.
var notLoaded = []string{"This could not be loaded", "could not be opened", "Something went wrong"}

// savedNames returns the name of every value that is recorded, read from the list in the kernel. One that ends in
// an id has those of some records of the household.
func savedNames(t *testing.T) []string {
	t.Helper()
	source, err := os.ReadFile("../kernel/recorded.go")
	if err != nil {
		t.Fatal(err)
	}
	_, list, _ := strings.Cut(string(source), "var recordedValues")
	var out []string
	for _, found := range regexp.MustCompile(`(?m)^\t"([^"]+)":`).FindAllStringSubmatch(list, -1) {
		name := found[1]
		if !strings.HasSuffix(name, ":") && !strings.HasSuffix(name, ".") {
			out = append(out, name)
			continue
		}
		for _, id := range []string{"ana", "ben", "chk", "gym", "g-trip", "gym-2603", "account:chk", "goal:g-trip", "income", "rule", "extra"} {
			out = append(out, name+id)
		}
	}
	if len(out) < 100 {
		t.Fatalf("the list was not found: %q", out)
	}
	return out
}

// wholeApp are the addresses of every page, view and drawer that need nothing that was done before.
func wholeApp() []string {
	all := slices.Concat(slices.Collect(maps.Values(everyAddress()))...)
	all = append(all, "/settings?view=data&open=check", "/settings?view=notifications")
	return slices.Sorted(slices.Values(slices.DeleteFunc(all, func(address string) bool { return strings.Contains(address, "{") })))
}

// After a damaged backup no saved value may be the reason that a page is gone: not one, and not all of them. The
// app says above every page that there is something, because a figure can be another one without it.
func TestEveryPageOpensWithoutTheSavedValues(t *testing.T) {
	names := savedNames(t)
	for _, text := range []string{"{", `{"a":1}`} {
		ds := livedBooks()
		ds.KV, ds.SettingsKV = map[string]string{}, map[string]string{}
		for _, name := range names {
			ds.KV[name], ds.SettingsKV[name] = text, text
		}
		c := newLived(t, ds, dayOf(2026, 3, 18).Add(12*time.Hour))
		for _, address := range wholeApp() {
			said := c.open(t, address, "en").HTML()
			for _, bad := range notLoaded {
				if strings.Contains(said, bad) {
					t.Errorf("%s with %s for every saved value: %s", address, text, bad)
				}
			}
			if text != `{"a":1}` && !strings.Contains(said, "saved things can") {
				t.Errorf("%s with %s for every saved value does not say so", address, text)
			}
		}
	}
}

// An exchange rate that no currency has is as good as none on every page, and the app says which one it is. What was
// saved instead of the main currency closes no page either.
func TestEveryPageOpensWithARateThatCannotBeRight(t *testing.T) {
	for i, c := range []struct{ settings, says string }{
		{`{"baseCurrency":"USD","fxRates":{"EUR":1e15,"JPY":0.00671}}`, "The saved exchange rate for EUR can"},
		{`{"baseCurrency":"USD","fxRates":{"EUR":-1,"JPY":0.00671},"pastRates":[{"until":"2026-03-01T00:00:00Z","base":"USD","rates":{"EUR":1e15,"JPY":1e-15}}]}`, "The saved exchange rate for EUR can"},
		{`{"baseCurrency":"ZZZ","fxRates":{"EUR":1.0837}}`, ""},
		{`{}`, ""},
	} {
		ds := livedBooks()
		ds.Settings = settings.Settings{}
		if err := json.Unmarshal([]byte(c.settings), &ds.Settings); err != nil {
			t.Fatal(err)
		}
		app, addresses := newLived(t, ds, dayOf(2026, 3, 18).Add(12*time.Hour)), wholeApp()
		if i > 0 { // the others differ only in what a page adds up, which it does without its drawers
			addresses = slices.Concat(slices.Collect(maps.Values(alwaysOpen))...)
		}
		for _, address := range addresses {
			said := app.open(t, address, "en").HTML()
			for _, bad := range notLoaded {
				if strings.Contains(said, bad) {
					t.Errorf("%s with %s: %s", address, c.settings, bad)
				}
			}
			if !strings.Contains(said, c.says) {
				t.Errorf("%s with %s does not say %q", address, c.settings, c.says)
			}
		}
	}
}

// The message names a value that nobody can read and leads to where the person starts afresh.
func TestABrokenSavedValueIsNamedUntilSomebodyStartsAfresh(t *testing.T) {
	ds := livedBooks()
	ds.KV = map[string]string{"cashflux:occurrences:paid": "{"}
	c := newLived(t, ds, dayOf(2026, 3, 18).Add(12*time.Hour))
	mustSay(t, "Home in Spanish", newLived(t, ds, c.now).open(t, "/", "es").said(), "No se puede leer la lista de facturas que marcaste como pagadas")
	const named = "The list of bills you marked as paid can't be read, so some bills can show as not paid."
	home := c.open(t, "/", "en")
	mustSay(t, "Home", home.said(), named)
	check := c.open(t, "/settings?view=data&open=check", "en")
	check.press("button", "Start afresh")
	if said := check.said(); strings.Contains(said, named) {
		t.Errorf("still named after starting afresh:\n%.600s", said)
	}
	home.settle()
	if strings.Contains(home.said(), named) {
		t.Error("the page that was open still says so")
	}
}

// The Undo right after brings the damaged list back, and with it the message.
func TestStartingAfreshIsTakenBack(t *testing.T) {
	for _, name := range []string{"cashflux:occurrences:paid", "cashflux:prefs"} { // the weeks of the budgets follow the preferences
		ds := livedBooks()
		ds.KV, ds.SettingsKV = map[string]string{name: "{"}, map[string]string{name: "{"}
		startAfreshAndBack(t, newLived(t, ds, dayOf(2026, 3, 18).Add(12*time.Hour)), name)
	}
}

func startAfreshAndBack(t *testing.T, c *lived, name string) {
	t.Helper()
	screen := c.open(t, "/settings?view=data&open=check", "en")
	was := screen.seen()
	receipt := done(t, func(ctx context.Context) (kernel.Receipt, error) {
		return c.host.Settings.Renew(ctx, name)
	})
	is := screen.seen()
	if is == was {
		t.Fatal("nobody sees that the list was started afresh")
	}
	undone := must[kernel.Receipt](t)(c.host.Kernel.Undo(t.Context(), receipt))
	differ(t, "undone right after", was, screen.seen())
	must[kernel.Receipt](t)(c.host.Kernel.Undo(t.Context(), undone))
	differ(t, "put back right after", is, screen.seen())
}

// Activity takes it back as well, although nobody can work out a figure with the damaged list. And while the list is
// there, it keeps nobody from entering anything.
func TestADamagedListIsInTheWayOfNothing(t *testing.T) {
	for _, name := range []string{"cashflux:occurrences:paid", "cashflux:billmatch:refused", "regularSpendOverrides.v1"} {
		ds := livedBooks()
		ds.KV = map[string]string{name: "{"}
		c := newLived(t, ds, dayOf(2026, 3, 18).Add(12*time.Hour))
		change := func(what string, plan func(tx *kernel.Tx) error) {
			if _, err := c.host.Kernel.Do(t.Context(), kernel.Command{Name: "test", Needs: kernel.EditRecords, Plan: plan}); err != nil {
				t.Errorf("%s: %s is refused: %v", name, what, err)
			}
		}
		change("a payment", func(tx *kernel.Tx) error {
			return kernel.Put(tx, kernel.Transactions, domain.Transaction{ID: "new", AccountID: "chk", Date: dayOf(2026, 3, 18), Desc: "Gym", Payee: "Gym", Amount: usd(-2999)})
		})
		change("taking it away", func(tx *kernel.Tx) error { _, err := kernel.Delete(tx, kernel.Transactions, "new"); return err })
		if name == "cashflux:billmatch:refused" {
			continue // Activity does not have what the app decided by itself
		}
		receipt := must[kernel.Receipt](t)(c.host.Settings.Renew(t.Context(), name))
		plan := must[activity.Plan](t)(c.host.Activity.Plan(t.Context(), receipt.EntryID))
		if plan.Blocked != activity.NotBlocked {
			t.Errorf("%s: Activity refuses to bring it back: %s %+v", name, plan.Blocked, plan.Broken)
			continue
		}
		must[kernel.Receipt](t)(c.host.Activity.Undo(t.Context(), receipt.EntryID, plan.Stamp))
	}
}
