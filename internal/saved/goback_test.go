// SPDX-License-Identifier: MIT

package saved_test

import (
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/saved"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/workspace"
)

const other = "other place"

// upgraded is a device after a newer version has saved two workspaces and made a third. here is open.
// Each of the first two had been saved by this version, one of them open and with changes beside it.
func upgraded(t *testing.T, here string) *device {
	t.Helper()
	d := onDevice(t)
	kept := maps.Clone(d.values)
	delete(kept, saved.WorkspacesKey)
	delete(kept, saved.BackupKey)
	parked, err := json.Marshal(map[string]string{saved.DatasetKey: plain(t, "boat"), "more": "x"})
	if err != nil {
		t.Fatal(err)
	}
	newer := `{"schemaVersion":` + strconv.Itoa(store.SchemaVersion+2) + `,"cashfluxRecordCheckpoint":1,"dataset":{"schemaVersion":` + strconv.Itoa(store.SchemaVersion+1) + `}}`
	bundle, _ := json.Marshal(map[string]string{saved.DatasetKey: newer})
	list := workspace.Registry{}.Add(place, "Home").Add(other, "Boat").Add("new", "New").SetActive(here)
	raw, _ := json.Marshal(list)
	d.values = map[string]string{
		saved.WorkspacesKey: string(raw), saved.DatasetKey: newer, saved.GenerationKey: "newest", saved.BackupKey: "newer",
		saved.WorkspacePrefix(here) + "newest:0":         "a change",
		saved.BeforeName(store.SchemaVersion, place):     saved.Before{Version: store.SchemaVersion, Workspace: place, Values: kept}.Encode(),
		saved.BeforeName(store.SchemaVersion, other):     saved.Before{Version: store.SchemaVersion, Workspace: other, Values: map[string]string{saved.ParkedPrefix + other: string(parked)}}.Encode(),
		saved.BeforeName(store.SchemaVersion-1, "older"): "of a version before this one",
	}
	for _, id := range []string{place, other, "new"} {
		if id != here {
			d.values[saved.ParkedPrefix+id] = string(bundle)
		}
	}
	return d
}

// plain is an exported household with an event of this name.
func plain(t *testing.T, name string) string {
	t.Helper()
	export, err := store.Export(store.EmptyDataset())
	if err != nil {
		t.Fatal(err)
	}
	out, err := saved.Portable(string(export), changed(t, name))
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// parkedEvents are those of a workspace that is not open.
func (d *device) parkedEvents(t *testing.T, id string) string {
	t.Helper()
	var bundle map[string]string
	if err := json.Unmarshal([]byte(d.values[saved.ParkedPrefix+id]), &bundle); err != nil {
		t.Fatalf("%s: %v", id, err)
	}
	return events(t, bundle[saved.DatasetKey])
}

func TestGoBack(t *testing.T) {
	want := map[string]string{place: "base one three two", other: "boat"}
	for here, back := range map[string]string{place: place, other: other, "new": place} {
		t.Run(here, func(t *testing.T) {
			d := upgraded(t, here)
			was := maps.Clone(d.values)
			values, err := saved.GoBack(d.values, "back", "id")
			if err != nil {
				t.Fatal(err)
			}
			for name, value := range values {
				if d.values[name] = value; value == "" {
					delete(d.values, name)
				}
			}
			if open, err := saved.Workspace(d.values[saved.WorkspacesKey]); err != nil || open != back {
				t.Fatalf("%q is open, %v", open, err)
			}
			snapshot := saved.Snapshot{Values: d.values, Workspace: back}
			data, _, repair, err := snapshot.Recover()
			if err != nil || repair || events(t, data) != want[back] {
				t.Errorf("it opens %q, repair %v, %v", events(t, data), repair, err)
			}
			if d.values[saved.GenerationKey] != "back" {
				t.Error("a window that is open cannot tell that something has changed")
			}
			for id, names := range want {
				if id != back && d.parkedEvents(t, id) != names {
					t.Errorf("%s has %q", id, d.parkedEvents(t, id))
				}
			}
			if here == "new" && !saved.Newer(encoded(t, d.values[saved.ParkedPrefix+here])) {
				t.Error("the workspace that the newer version made is gone")
			}
			left := slices.Sorted(maps.Keys(d.values))
			if slices.ContainsFunc(left, func(name string) bool { return strings.HasPrefix(name, saved.BeforeName(store.SchemaVersion, "")) }) {
				t.Errorf("a copy is left, which the next newer version would find: %q", left)
			}
			if d.values[saved.BeforeName(store.SchemaVersion-1, "older")] == "" {
				t.Error("a copy for another version is gone")
			}
			kept := d.values[saved.RecoveryPrefix+"id"]
			for _, name := range []string{saved.DatasetKey, saved.WorkspacePrefix(here) + "newest:0"} {
				text, _ := json.Marshal(was[name])
				if !strings.Contains(kept, string(text)) {
					t.Errorf("%s of the newer version is lost", name)
				}
			}
		})
	}
}

func encoded(t *testing.T, bundle string) string {
	t.Helper()
	var values map[string]string
	if err := json.Unmarshal([]byte(bundle), &values); err != nil {
		t.Fatal(err)
	}
	return values[saved.DatasetKey]
}

// The open workspace was never saved by the newer version, and stays as it is.
func TestGoBackLeavesWhatIsInThisForm(t *testing.T) {
	d := upgraded(t, place)
	d.values[saved.DatasetKey] = plain(t, "mine")
	delete(d.values, saved.BeforeName(store.SchemaVersion, place))
	values, err := saved.GoBack(d.values, "back", "id")
	if err != nil {
		t.Fatal(err)
	}
	if _, touched := values[saved.DatasetKey]; touched || values[saved.ParkedPrefix+other] == "" {
		t.Errorf("it writes %q", slices.Sorted(maps.Keys(values)))
	}
}

func TestNoWayBack(t *testing.T) {
	name := saved.BeforeName(store.SchemaVersion, place)
	for what, c := range map[string]struct {
		spoil func(map[string]string)
		want  error
	}{
		"no copies": {func(v map[string]string) {
			maps.DeleteFunc(v, func(name, _ string) bool { return strings.HasPrefix(name, saved.BeforePrefix) })
		}, saved.ErrNoWayBack},
		"nothing newer and no copies": {func(v map[string]string) { clear(v) }, saved.ErrNoWayBack},
		"a damaged copy":              {func(v map[string]string) { v[name] = "{" }, nil},
		"a damaged household in it": {func(v map[string]string) {
			v[name] = saved.Before{Workspace: place, Values: map[string]string{saved.DatasetKey: "{"}}.Encode()
		}, saved.ErrNoCheckpoint},
		"a damaged bundle": {func(v map[string]string) {
			v[name] = saved.Before{Workspace: place, Values: map[string]string{saved.ParkedPrefix + place: "{"}}.Encode()
		}, nil},
		"a damaged list": {func(v map[string]string) { v[saved.WorkspacesKey] = "{" }, nil},
	} {
		d := upgraded(t, place)
		c.spoil(d.values)
		if values, err := saved.GoBack(d.values, "back", "id"); err == nil || values != nil || c.want != nil && !errors.Is(err, c.want) {
			t.Errorf("%s: it writes %d values, %v", what, len(values), err)
		}
	}
}
