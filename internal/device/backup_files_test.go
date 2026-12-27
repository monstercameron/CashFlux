// SPDX-License-Identifier: MIT

package device_test

import (
	"bytes"
	"io"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/artifacts"
	"github.com/monstercameron/CashFlux/internal/artifactstore"
	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
)

// withFiles is a household with a picture and a table whose contents are beside the records, as the
// Files page adds them, and with one of each whose contents are gone.
func withFiles(t *testing.T) (*device.Device, *appstate.App) {
	t.Helper()
	app, err := appstate.New(io.Discard, false)
	ok(t, err)
	fill(t, app, "checking")
	files := artifactstore.NewMemoryFiles(time.Now)
	for _, file := range []domain.Artifact{
		{ID: "photo", Name: "Roof", Kind: artifacts.KindImage, MIME: "image/png", Size: 7, Digest: "a"},
		{ID: "table", Name: "Bank", Kind: artifacts.KindCSV, MIME: "text/csv", Size: 8, Digest: "b", Columns: []string{"day"}, Rows: [][]string{{"1"}}},
		{ID: "photo-gone", Name: "Lost photo", Kind: artifacts.KindImage, MIME: "image/png", Size: 5, Digest: "c"},
		{ID: "table-gone", Name: "Lost table", Kind: artifacts.KindCSV, MIME: "text/csv", Size: 5, Digest: "d", Columns: []string{"day"}, Rows: [][]string{{"1"}}},
	} {
		ok(t, app.Store().PutArtifact(file))
	}
	ok(t, files.Put(t.Context(), kernel.FileContents{ID: "photo", MIME: "image/png", Data: []byte("picture")}))
	ok(t, files.Put(t.Context(), kernel.FileContents{ID: "table", MIME: "text/csv", Data: []byte("day;\n\"1\"")}))
	return device.New(app, device.Options{Files: files}), app
}

// Every way to take the household away takes the contents of its files along, and names what is missing,
// also when it is a table. On another device the files are there again.
func TestFilesTravelWithTheirContents(t *testing.T) {
	from, _ := withFiles(t)
	for name, save := range map[string]func() (settings.File, error){
		"a backup":                 func() (settings.File, error) { return from.Backup(t.Context(), "") },
		"a backup with a password": func() (settings.File, error) { return from.Backup(t.Context(), "correct horse battery") },
		"a text":                   func() (settings.File, error) { return from.Export(t.Context(), settings.ExportJSON) },
		"a database":               func() (settings.File, error) { return from.Export(t.Context(), settings.ExportSQLite) },
		"a copy of the window":     func() (settings.File, error) { return from.Window(t.Context()) },
	} {
		file, err := save()
		ok(t, err)
		if left := slices.Sorted(slices.Values(file.Left)); !slices.Equal(left, []string{"Lost photo", "Lost table"}) {
			t.Errorf("%s says that it leaves out %v", name, left)
		}
		app, err := appstate.New(io.Discard, false)
		ok(t, err)
		to := device.New(app, device.Options{Files: artifactstore.NewMemoryFiles(time.Now)})
		in, err := to.Read(t.Context(), file.Name, file.Data, "correct horse battery")
		ok(t, err)
		ok(t, failed(to.Accept(t.Context(), in.ID)))
		there := map[string]string{}
		for _, artifact := range app.Artifacts() {
			there[artifact.ID] = string(artifact.Bytes)
		}
		if there["photo"] != "picture" || there["table"] != "day;\n\"1\"" {
			t.Errorf("%s brings %q", name, there)
		}
	}
}

// The look through the records names the files that this device had and that cannot be opened. It counts
// those that came by sync, and those that nobody can tell anything about, without naming any.
func TestChecksNameOnlyMissingFiles(t *testing.T) {
	d, app := withFiles(t)
	calm := func(kind settings.FindingKind, count int) settings.Finding {
		return settings.Finding{ID: "files:" + string(kind), Kind: kind, Count: count, Href: "/artifacts?show=elsewhere"}
	}
	lost := settings.Finding{ID: "file:photo-gone", Kind: settings.FindingNoFile, Name: "Lost photo", Count: 1, Href: "/artifacts?open=photo-gone"}
	places := artifacts.Places{}
	for _, step := range []struct {
		file  string
		place artifacts.Place
		want  []settings.Finding
	}{
		{"photo", artifacts.WasHere, []settings.Finding{calm(settings.FindingNotHere, 2)}},
		{"table-gone", artifacts.CameAlone, []settings.Finding{calm(settings.FindingElsewhere, 1), calm(settings.FindingNotHere, 1)}},
		{"photo-gone", artifacts.CameAlone, []settings.Finding{calm(settings.FindingElsewhere, 2)}},
		{"photo-gone", artifacts.WasHere, []settings.Finding{lost, calm(settings.FindingElsewhere, 1)}},
	} {
		places.Note(step.file, step.place)
		ok(t, app.SetKV(artifacts.PlacesKey, places.Text()))
		if found := must(t, d.Checks); !slices.Equal(found, step.want) {
			t.Errorf("%s is %q: %+v", step.file, step.place, found)
		}
	}
}

// The device notes which files it has, once each, so that it can tell later that one is lost.
func TestTheDeviceNotesItsFiles(t *testing.T) {
	d, app := withFiles(t)
	tend := func(want bool) artifacts.Places {
		t.Helper()
		changed, err := d.TendFiles(t.Context())
		if err != nil || changed != want {
			t.Errorf("TendFiles = %v, %v", changed, err)
		}
		saved, _ := app.GetKV(artifacts.PlacesKey)
		return artifacts.ReadPlaces(saved)
	}
	before := artifacts.Places{}
	before.Note("photo", artifacts.CameAlone) // and somebody chose it again here
	before.Note("photo-gone", artifacts.CameAlone)
	ok(t, app.SetKV(artifacts.PlacesKey, before.Text()))
	places := tend(true)
	for id, want := range map[string]artifacts.Place{"photo": artifacts.WasHere, "table": artifacts.WasHere, "photo-gone": artifacts.CameAlone, "table-gone": artifacts.Unsure} {
		if got := places.Of(id); got != want {
			t.Errorf("%s is noted as %q, want %q", id, got, want)
		}
	}
	tend(false)
	ok(t, app.SetKV(artifacts.PlacesKey, "not a note"))
	tend(true)
	file, err := d.Backup(t.Context(), "")
	ok(t, err)
	forSync, err := d.ExportForSync("")
	ok(t, err)
	if bytes.Contains(file.Data, []byte(artifacts.PlacesKey)) || bytes.Contains(forSync, []byte(artifacts.PlacesKey)) {
		t.Error("the notes leave the device")
	}
	none := device.New(app, device.Options{})
	if changed, err := none.TendFiles(t.Context()); changed || err != nil {
		t.Errorf("without a place for files: %v, %v", changed, err)
	}
}
