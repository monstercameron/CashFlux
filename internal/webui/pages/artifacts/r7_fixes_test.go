// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package artifacts_test

import (
	"context"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/web/device"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/artifacts"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/artifacts"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

type tellObserver func(context.Context, kernel.Receipt)

func (fn tellObserver) Committed(ctx context.Context, r kernel.Receipt) { fn(ctx, r) }

func realArtifacts(t *testing.T) (*webuitest.App, *kerneltest.Files, artifacts.API) {
	t.Helper()
	app := webuitest.New(t)
	files := &kerneltest.Files{}
	k, err := kernel.New(kernel.Config{
		Storage: app.Store, Clock: app.Clock, Identity: app.Identity, Files: files,
		Observers: []kernel.Observer{tellObserver(func(ctx context.Context, r kernel.Receipt) {
			app.Tell(ctx, r.Command)
		})},
	})
	if err != nil {
		t.Fatal(err)
	}
	return app, files, artifacts.New(k)
}

func TestDamagedFileAlertAppearsWithoutShowBroken(t *testing.T) {
	app, files, api := realArtifacts(t)
	if _, err := api.Add(t.Context(), artifacts.Draft{
		FileID: "ok-csv",
		Upload: artifacts.Upload{Name: "r7-ok.csv", MIME: "text/csv", Data: []byte("Date,Amount\n2026-12-01,10\n")},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := api.Add(t.Context(), artifacts.Draft{
		FileID: "bad-csv",
		Upload: artifacts.Upload{Name: "r7-c.csv", MIME: "text/csv", Data: []byte("Date,Amount\n2026-12-02,20\n")},
	}); err != nil {
		t.Fatal(err)
	}
	files.Damage(t, "bad-csv")
	// Fresh service so nothing is remembered from Add, as after a page reload.
	k, err := kernel.New(kernel.Config{Storage: app.Store, Clock: app.Clock, Identity: app.Identity, Files: files})
	if err != nil {
		t.Fatal(err)
	}
	s := app.Open(t, "/artifacts", "/artifacts", page.Page(artifacts.New(k)), page.Copy)
	s.WaitFor("the damaged file alert", has(s, "r7-c is damaged"))
	s.WaitFor("the broken count in the opening", has(s, "1 of your 2 files cannot be opened on this device."))
}

func TestRenameKeepsFocusInsideDrawer(t *testing.T) {
	app, _, api := realArtifacts(t)
	if _, err := api.Add(t.Context(), artifacts.Draft{
		FileID: "photo",
		Upload: artifacts.Upload{Name: "IMG_2231.csv", MIME: "text/csv", Data: []byte("Date,Amount\n2026-12-01,10\n")},
	}); err != nil {
		t.Fatal(err)
	}
	s := app.Open(t, "/artifacts", "/artifacts?open=photo", page.Page(api), page.Copy)
	s.WaitFor("the file drawer", has(s, "IMG_2231"))
	s.Press("button", "Rename")
	s.WaitFor("the rename form", func() bool { return s.Find("button", "Save name") != nil })
	s.Fill("Name", "Dentist")
	s.Press("button", "Save name")
	s.WaitFor("the renamed file", func() bool {
		return drawers(s) == 1 && has(s, "Dentist")() && s.Find("button", "Rename") != nil
	})
	s.Flush()
	focused := s.FocusedID()
	if focused == "" || len(s.QueryAll(`[role="dialog"] #`+focused)) == 0 {
		t.Fatalf("focus escaped the drawer after renaming: focusedID=%q", focused)
	}
}

func TestRestoreSameContentsShowsMessage(t *testing.T) {
	app, files, api := realArtifacts(t)
	raw := []byte("Date,Amount\n2026-12-01,10\n")
	if _, err := api.Add(t.Context(), artifacts.Draft{
		FileID: "same-csv",
		Upload: artifacts.Upload{Name: "same.csv", MIME: "text/csv", Data: raw},
	}); err != nil {
		t.Fatal(err)
	}
	files.Lose("same-csv")
	s := app.Open(t, "/artifacts", "/artifacts?open=same-csv", page.Page(api), page.Copy)
	s.WaitFor("missing state", has(s, "The file itself is not on this device."))
	s.Press("button", "More")
	s.Press("menuitem", "Choose again")
	s.WaitFor("the file picker", func() bool { return len(s.QueryAll(`input[type="file"]`)) == 1 })
	choose(s, device.NewMemoryFile("same.csv", "text/csv", raw))
	s.WaitFor("the file to be back", func() bool { return s.Find("button", "Download") != nil })
	s.WaitFor("the restored message", has(s, "File is back"))
}

type tileUseAPI struct {
	artifacts.API
	tileID string
}

func (a tileUseAPI) File(ctx context.Context, id string) (artifacts.File, error) {
	file, err := a.API.File(ctx, id)
	if err != nil {
		return file, err
	}
	file.Uses = append(file.Uses, artifacts.Use{Kind: artifacts.ForTile, RecordID: a.tileID, Name: "Monthly surplus"})
	return file, nil
}

func TestTileUseLinksToStudioEdit(t *testing.T) {
	app, _, api := realArtifacts(t)
	if _, err := api.Add(t.Context(), artifacts.Draft{
		FileID: "tile-pic",
		Upload: artifacts.Upload{Name: "banner.csv", MIME: "text/csv", Data: []byte("Date,Amount\n2026-12-01,10\n")},
	}); err != nil {
		t.Fatal(err)
	}
	s := app.Open(t, "/artifacts", "/artifacts?open=tile-pic", page.Page(tileUseAPI{API: api, tileID: "pw:page-side-hustle:w-surplus"}), page.Copy)
	s.WaitFor("tile use row", has(s, "Monthly surplus"))
	want := "/studio?edit=pw%3Apage-side-hustle%3Aw-surplus"
	if links := s.QueryAll(`[role="dialog"] a[href="` + want + `"]`); len(links) != 1 {
		t.Fatalf("expected tile use link %q, got links %v", want, s.QueryAll(`[role="dialog"] a`))
	}
}
