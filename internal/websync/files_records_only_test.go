// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package websync_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/artifacts"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/store"
)

// withShelf gives a device a store for files, as the app has one.
func withShelf(t *testing.T, d *reviewDevice) *kerneltest.Files {
	t.Helper()
	files := &kerneltest.Files{}
	host, err := apphost.New(d.app, apphost.Options{Observers: []kernel.Observer{d.keeper, d.syncer, d.rec}, Files: files, Save: d.keeper.Save})
	d.must("a store for files", err)
	d.host = host
	return files
}

// fileOf is what a device has of a file: what the page shows, and the contents when they can be opened.
func (d *reviewDevice) fileOf(ctx context.Context, id string) (artifacts.File, []byte) {
	d.t.Helper()
	file, err := d.host.Artifacts.File(ctx, id)
	d.must("looks at "+id, err)
	contents, err := d.host.Artifacts.Contents(ctx, id)
	if err != nil {
		var invalid *kernel.InvalidError
		if !errors.As(err, &invalid) || len(invalid.Problems) != 1 || invalid.Problems[0].Code != artifacts.ProblemMissing {
			d.t.Fatalf("%s opens %s: %v", d.devID, id, err)
		}
	}
	return file, contents.Data
}

// The records of files travel between devices and their contents never do, whether the contents are beside
// the record or, after a restore, still in it. Whatever the other device does with the record, the contents
// stay where they are. The other device takes contents that come in a record, so when it has none, none
// were sent.
func TestOnlyTheRecordsOfFilesTravel(t *testing.T) {
	ctx := t.Context()
	inRecord, beside := []byte("contents that a restore left in the record"), []byte("\x89PNG\r\n\x1a\n contents beside the record")
	seed := store.EmptyDataset()
	seed.Settings.BaseCurrency = "USD"
	seed.Artifacts = []domain.Artifact{{ID: "restored", Name: "Lease", Kind: "image", File: "lease.png", MIME: "image/png", Size: len(inRecord), Bytes: inRecord}}
	raw, err := store.Export(seed)
	if err != nil {
		t.Fatal(err)
	}
	devices := reviewCluster(t, ctx, "files-travel", raw)
	a, b := devices[0], devices[1]
	withShelf(t, a)
	shelf := withShelf(t, b)
	both := func() {
		t.Helper()
		for range 3 {
			a.sync(ctx)
			b.sync(ctx)
		}
	}
	_, err = a.host.Artifacts.Add(ctx, artifacts.Draft{FileID: "photo", Upload: artifacts.Upload{Name: "roof.png", MIME: "image/png", Data: beside}})
	a.must("adds a file", err)
	both()

	want := map[string][]byte{"restored": inRecord, "photo": beside}
	check := func(when string) {
		t.Helper()
		for id, contents := range want {
			if file, got := a.fileOf(ctx, id); file.State != artifacts.Here || !bytes.Equal(got, contents) {
				t.Errorf("%s: %s is %s with %q where it was added", when, id, file.State, got)
			}
			if file, got := b.fileOf(ctx, id); file.State != artifacts.Elsewhere || len(got) != 0 {
				t.Errorf("%s: %s is %s with %q on the other device", when, id, file.State, got)
			}
		}
		if held, err := shelf.Held(ctx); err != nil || len(held) != 0 {
			t.Errorf("%s: the other device stores %+v, %v", when, held, err)
		}
		everything, err := b.app.ExportJSON()
		b.must("writes everything it has", err)
		for id, contents := range want {
			if bytes.Contains(everything, []byte(base64.StdEncoding.EncodeToString(contents))) {
				t.Errorf("%s: the contents of %s are in the household of the other device", when, id)
			}
		}
		for _, d := range devices {
			for _, file := range d.data().Artifacts {
				if file.BlobRef != nil {
					t.Errorf("%s: %s of %s points to a copy on the server", when, file.ID, d.devID)
				}
			}
		}
	}
	check("after they came")

	// The change of a record that carries its contents has them in it, before and after, on the device.
	for _, d := range []*reviewDevice{b, a} {
		for id := range want {
			file, _ := d.fileOf(ctx, id)
			_, err := d.host.Artifacts.Rename(ctx, id, id+" by "+d.devID, file.Stamp)
			d.must("renames "+id, err)
		}
		both()
		check("after " + d.devID + " renamed them")
		for _, other := range devices {
			for id := range want {
				if file, _ := other.fileOf(ctx, id); file.Name != id+" by "+d.devID {
					t.Errorf("on %s %s is still %q", other.devID, id, file.Name)
				}
			}
		}
	}
}

// The rows of a table are in its record, for the tiles that show them, so they do travel. The file they
// were read from does not.
func TestTheRowsOfATableTravel(t *testing.T) {
	ctx := t.Context()
	devices := reviewCluster(t, ctx, "tables-travel", seedReviewHousehold(t, 1, 0))
	a, b := devices[0], devices[1]
	withShelf(t, a)
	shelf := withShelf(t, b)
	_, err := a.host.Artifacts.Add(ctx, artifacts.Draft{FileID: "hours", Upload: artifacts.Upload{Name: "hours.csv", MIME: "text/csv", Data: []byte("Day,Hours\nMonday,3\n")}})
	a.must("adds a table", err)
	for range 3 {
		a.sync(ctx)
		b.sync(ctx)
	}
	there := b.data().Artifacts
	if len(there) != 1 || !slices.Equal(there[0].Columns, []string{"Day", "Hours"}) || len(there[0].Rows) != 1 || !slices.Equal(there[0].Rows[0], []string{"Monday", "3"}) || len(there[0].Bytes) != 0 {
		t.Errorf("the record on the other device is %+v", there)
	}
	if held, err := shelf.Held(ctx); err != nil || len(held) != 0 {
		t.Errorf("the other device stores %+v, %v", held, err)
	}
	if file, _ := b.fileOf(ctx, "hours"); file.State != artifacts.Elsewhere {
		t.Errorf("the file is %s on the other device", file.State)
	}
}
