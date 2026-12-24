// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/backup"
	"github.com/monstercameron/CashFlux/internal/browserstore"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/CashFlux/internal/workspace"
	"github.com/monstercameron/GoWebComponents/v8/state"
	"github.com/monstercameron/GoWebComponents/v8/testkit/render"
	uic "github.com/monstercameron/GoWebComponents/v8/ui"
)

// asked shows the dialogs of the app to a test. answer answers the open one and fails without one.
type asked struct {
	t    *testing.T
	atom state.Atom[*uistate.DialogRequest]
}

func dialogs(t *testing.T, f *render.Fixture) asked {
	t.Helper()
	a := asked{t: t}
	f.Render(uic.CreateElement(func() uic.Node {
		a.atom = uistate.UseDialog()
		uistate.CaptureDialog(a.atom)
		return nil
	}))
	f.Stabilize()
	a.atom.Set(nil)
	return a
}

func (a asked) message() string {
	if request := a.atom.Get(); request != nil {
		return request.Message
	}
	return ""
}

func (a asked) answer(ok bool) {
	a.t.Helper()
	request := a.atom.Get()
	if request == nil {
		a.t.Fatal("nothing was asked")
	}
	a.atom.Set(nil)
	request.OnResult(ok, "")
}

// copies puts the copies of households into memory, and lets a test refuse them.
func copies(t *testing.T, refuse error) map[string]string {
	t.Helper()
	saved := map[string]string{}
	t.Cleanup(uistate.SetCheckpointCommitForTest(func(values, _ map[string]string, done func(error)) {
		if refuse == nil {
			for key, value := range values {
				saved[key] = value
			}
		}
		done(refuse)
	}))
	return saved
}

func holds(t *testing.T, saved map[string]string, row domain.Transaction) bool {
	t.Helper()
	for _, value := range saved {
		if ds, err := store.Import([]byte(value)); err == nil {
			for _, r := range ds.Transactions {
				if r.ID == row.ID && r.Desc == row.Desc {
					return true
				}
			}
		}
	}
	return false
}

// Loading the sample replaced a whole household at once: no question, no copy, no way back (#651).
func TestTheSampleReplacesAHouseholdOnlyAfterAQuestionAndACopy(t *testing.T) {
	fixture := solp22Journal(t)
	saved, ask := copies(t, nil), dialogs(t, fixture.view)
	still := func() bool {
		row, found, err := fixture.app.Store().GetTransaction(fixture.row.ID)
		return err == nil && found && row.Desc == fixture.row.Desc
	}
	var said string
	load := func() { loadSample(func() {}, func(text string, _ bool) { said = text }) }

	load()
	if !still() {
		t.Fatal("the household was replaced without a question")
	}
	ask.answer(false)
	if !still() || len(saved) != 0 {
		t.Fatal("the household was replaced after a no")
	}
	load()
	ask.answer(true)
	if still() || !holds(t, saved, fixture.row) {
		t.Errorf("no copy of the household that was replaced, still there: %v", still())
	}
	if !strings.Contains(said, uistate.T("replace.copied")) {
		t.Errorf("the person is told %q", said)
	}
}

func TestWithoutACopyThePersonDecides(t *testing.T) {
	fixture := solp22Journal(t)
	copies(t, errors.New("storage is full"))
	ask := dialogs(t, fixture.view)
	replacements := 0
	replace := func(copied bool) {
		if copied {
			t.Error("there is no copy")
		}
		replacements++
	}
	replaceHousehold("Before", replace)
	if replacements != 0 || ask.message() != uistate.T("replace.noCopy") {
		t.Fatalf("%d replacements, asked %q", replacements, ask.message())
	}
	ask.answer(false)
	if replacements != 0 {
		t.Fatal("replaced after a no")
	}
	replaceHousehold("Before", replace)
	ask.answer(true)
	if replacements != 1 {
		t.Fatalf("%d replacements after a yes", replacements)
	}

	// Nothing is lost with an empty household, so nobody is asked.
	if err := fixture.app.Store().Load(store.EmptyDataset()); err != nil {
		t.Fatal(err)
	}
	replaceHousehold("Before", replace)
	if replacements != 2 || ask.message() != "" {
		t.Errorf("%d replacements, asked %q", replacements, ask.message())
	}
}

// What is typed while the copy is saved is in the copy that counts.
func TestTheCopyHasTheLastChange(t *testing.T) {
	fixture := solp22Journal(t)
	saved := map[string]string{}
	tries := 0
	t.Cleanup(uistate.SetCheckpointCommitForTest(func(values, _ map[string]string, done func(error)) {
		if tries++; tries == 1 {
			fixture.row.Desc = "Typed in between"
			if err := fixture.app.PutTransaction(fixture.row); err != nil {
				t.Error(err)
			}
		}
		clear(saved)
		for key, value := range values {
			saved[key] = value
		}
		done(nil)
	}))
	done := false
	replaceHousehold("Before", func(copied bool) { done = copied })
	if !done || tries != 2 || !holds(t, saved, fixture.row) {
		t.Errorf("replaced %v after %d copies", done, tries)
	}
}

// Resetting to the sample clears what was worked out from the old data, and keeps the copy of it.
func TestResettingTheSampleKeepsTheCopy(t *testing.T) {
	isolateDurableGlobals(t)
	fixture := solp22Journal(t)
	reloads, ask := onReload(t), dialogs(t, fixture.view)
	t.Cleanup(func() {
		for _, c := range uistate.Checkpoints() {
			uistate.DeleteCheckpoint(c.ID)
		}
		browserstore.Barrier()
	})
	resetSampleData(func(text string, failed bool) { t.Errorf("notice %q, %v", text, failed) })
	ask.answer(true)
	select {
	case <-reloads:
	case <-time.After(30 * time.Second):
		t.Fatal("the page was not reloaded")
	}
	all := uistate.Checkpoints()
	if len(all) != 1 || all[0].Label != uistate.T("replace.beforeSample") {
		t.Fatalf("copies: %+v", all)
	}
	if _, ok := uistate.RestoreCheckpoint(all[0].ID); !ok {
		t.Fatal("the copy cannot be restored")
	}
	if row, found, err := fixture.app.Store().GetTransaction(fixture.row.ID); err != nil || !found || row.Desc != fixture.row.Desc {
		t.Errorf("restored: %+v, %v, %v", row, found, err)
	}
}

// The comparison before a restore looked for the open workspace at its place on this device, and so
// compared Home with the 1 account of Business.
func TestTheComparisonIsWithTheSameWorkspace(t *testing.T) {
	fixture := solp22Journal(t)
	registry, _ := json.Marshal(workspace.Registry{}.Add("first", "First").Add("solp22-workspace", "Home").SetActive("solp22-workspace"))
	solp22Batch(t, map[string]string{workspacesKey: string(registry)}, nil)
	home, err := fixture.app.ExportJSONRedacted()
	if err != nil {
		t.Fatal(err)
	}
	business := store.EmptyDataset()
	business.Accounts = []domain.Account{{ID: "till", Name: "Till", Class: domain.ClassAsset, Type: domain.TypeCash, Currency: "USD"}}
	other, err := store.Export(business)
	if err != nil {
		t.Fatal(err)
	}
	inFile, _ := json.Marshal(workspace.Registry{}.Add("solp22-workspace", "Home").Add("business", "Business").SetActive("solp22-workspace"))
	side, ok := envelopeSide(backup.Envelope{Datasets: []string{string(home), string(other)}, WorkspaceRegistry: string(inFile)})
	if want := len(appstate.Default.Accounts()); !ok || side.Counts.Accounts != want {
		t.Errorf("compared with %d accounts, want %d", side.Counts.Accounts, want)
	}
}

// A backup without a list of workspaces goes to the open one, wherever it is in the list here.
func TestABackupWithoutWorkspacesReplacesTheOpenOne(t *testing.T) {
	isolateDurableGlobals(t)
	solp22Journal(t)
	copies(t, nil)
	reloads := onReload(t)
	registry, _ := json.Marshal(workspace.Registry{}.Add("first", "First").Add("solp22-workspace", "Home").SetActive("solp22-workspace"))
	solp22Batch(t, map[string]string{workspacesKey: string(registry)}, nil)
	empty, err := store.Export(store.EmptyDataset())
	if err != nil {
		t.Fatal(err)
	}
	applyBackup(backup.Envelope{Datasets: []string{string(empty)}})
	select {
	case <-reloads:
	case <-time.After(30 * time.Second):
		t.Fatal("the page was not reloaded")
	}
	browserstore.Barrier()
	if open, _, err := materializeLocalDataset(); err != nil {
		t.Fatal(err)
	} else if ds, err := store.Import([]byte(open)); err != nil || len(ds.Transactions) != 0 {
		t.Errorf("the open household still has %d transactions, %v", len(ds.Transactions), err)
	}
	if loadRegistry().ActiveID != "solp22-workspace" {
		t.Errorf("%q is open", loadRegistry().ActiveID)
	}
}
