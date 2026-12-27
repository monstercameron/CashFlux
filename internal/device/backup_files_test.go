// SPDX-License-Identifier: MIT

package device_test

import (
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

// The look through the records only names files that cannot be opened.
func TestChecksNameOnlyMissingFiles(t *testing.T) {
	d, _ := withFiles(t)
	found := must(t, d.Checks)
	var names []string
	for _, finding := range found {
		names = append(names, finding.Name)
	}
	if slices.Sort(names); !slices.Equal(names, []string{"Lost photo", "Lost table"}) {
		t.Errorf("the check names %v", names)
	}
}
