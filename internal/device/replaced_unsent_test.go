// SPDX-License-Identifier: MIT

package device_test

import (
	"io"
	"maps"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/store"
)

// Whoever puts a household back wants it on every device. So it is noted as not sent, in the same step that
// saves it, also when it belongs to a workspace that is not open. Opening another workspace sends nothing.
func TestAHouseholdThatWasPutBackIsNotedAsUnsent(t *testing.T) {
	const first = "default"
	inBoat := func(t *testing.T, f *fixture) {
		ok(t, f.OpenBook(t.Context(), "boat"))
	}
	for name, tc := range map[string]struct {
		before func(*testing.T, *fixture)
		change func(*testing.T, *fixture, settings.Incoming, string)
		want   string
	}{
		"a file":                                {change: accept, want: "default whole, boat whole"},
		"a file, and another workspace is open": {before: inBoat, change: accept, want: "default whole, boat whole"},
		"a copy":                                {change: goBack, want: "default whole"},
		"a copy, and another workspace is open": {before: inBoat, change: goBack, want: "default whole"},
		"another workspace opens":               {change: func(t *testing.T, f *fixture, _ settings.Incoming, _ string) { inBoat(t, f) }},
	} {
		t.Run(name, func(t *testing.T) {
			f := noting(t)
			fill(t, f.app, "checking")
			ok(t, f.AddBook(t.Context(), "boat", "Boat"))
			ok(t, f.OpenBook(t.Context(), first))
			file := must(t, with(f.Backup, ""))
			kept := must(t, with(f.KeepCopy, settings.CopyDebts))
			if tc.before != nil {
				tc.before(t, f)
			}
			in := f.read(t, file.Data, "")
			must(t, f.Save)
			maps.DeleteFunc(f.drawer.values, func(name, _ string) bool { return strings.HasPrefix(name, "unsent:") })
			tc.change(t, f, in, kept.ID)
			var got []string
			for _, book := range []string{first, "boat"} {
				if note := f.drawer.values["unsent:"+book]; note != "" {
					got = append(got, book+" "+note)
				}
			}
			if got := strings.Join(got, ", "); got != tc.want {
				t.Errorf("not sent: %q, want %q", got, tc.want)
			}
		})
	}
}

func accept(t *testing.T, f *fixture, in settings.Incoming, _ string) { must(t, with(f.Accept, in.ID)) }

func goBack(t *testing.T, f *fixture, _ settings.Incoming, copyID string) {
	must(t, with(f.GoBack, copyID))
}

// The file of a workspace opens it. What was entered in the one that was open, and is not saved yet, is noted.
func TestWhatWasEnteredBeforeAFileOpensItsWorkspaceIsNotedAsUnsent(t *testing.T) {
	f := noting(t)
	in := f.read(t, must(t, with(f.BookFile, "default")).Data, "")
	must(t, f.Save)
	delete(f.drawer.values, "unsent:default")
	fill(t, f.app, "checking")
	must(t, with(f.Accept, in.ID))
	if got := must(t, f.Books).List; len(got) != 2 {
		t.Fatalf("workspaces %+v", got)
	}
	if note := f.drawer.values["unsent:default"]; note != "changes" {
		t.Errorf("not sent: %q", note)
	}
}

// noting is a device that writes down what is not sent yet.
func noting(t *testing.T) *fixture {
	t.Helper()
	app, err := appstate.New(io.Discard, false)
	ok(t, err)
	f := &fixture{app: app, drawer: &drawer{values: map[string]string{}}, told: &counter{}, ai: &service{}}
	f.Device = device.New(app, device.Options{Drawer: f.drawer, AI: f.ai,
		KeepUnsent: func(bookID string, _ []store.RecordChange, whole bool, values map[string]string) (func(), error) {
			values["unsent:"+bookID] = "changes"
			if whole {
				values["unsent:"+bookID] = "whole"
			}
			return func() {}, nil
		}})
	return f
}
