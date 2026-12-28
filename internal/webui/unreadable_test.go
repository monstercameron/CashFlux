// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package webui

import (
	"context"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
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
	ds := livedBooks()
	ds.KV = map[string]string{"cashflux:occurrences:paid": "{"}
	c := newLived(t, ds, dayOf(2026, 3, 18).Add(12*time.Hour))
	screen := c.open(t, "/settings?view=data&open=check", "en")
	was := screen.seen()
	receipt := done(t, func(ctx context.Context) (kernel.Receipt, error) {
		return c.host.Settings.Renew(ctx, "cashflux:occurrences:paid")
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
