// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package artifacts_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/artifacts"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/artifacts"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

func realArtifacts(t *testing.T) (*webuitest.App, *kerneltest.Files, artifacts.API) {
	t.Helper()
	app := webuitest.New(t)
	files := &kerneltest.Files{}
	k, err := kernel.New(kernel.Config{Storage: app.Store, Clock: app.Clock, Identity: app.Identity, Files: files})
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
