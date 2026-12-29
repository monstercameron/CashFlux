// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package accounts_test

import (
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/web/device"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// insured is the account with a policy that runs out on a day of March.
func insured(t *testing.T, until int) (*webuitest.App, *webuitest.Screen) {
	t.Helper()
	account := checking()
	account.DocRefs = []domain.AccountDocRef{{ArtifactID: "policy", Label: "Car policy", AttachedAt: noon(2), ExpiresAt: day(until)}}
	app, api := household(t, account)
	kerneltest.Seed(t, app.Fixture, kernel.Artifacts, domain.Artifact{ID: "policy", Name: "scan.pdf", Kind: "document", Size: 9})
	s := open(t, app, api, "/accounts?open=checking")
	s.WaitFor("the document", has(s, "Car policy"))
	return app, s
}

func TestAttachDocument(t *testing.T) {
	app, api := household(t, checking())
	s := open(t, app, api, "/accounts?open=checking")
	s.WaitFor("the account", has(s, "Everyday Checking holds"))
	choose(s, "Attach document")
	s.WaitFor("the form", has(s, "What is it?"))
	inDrawer(s, "Attach document")
	s.WaitFor("the refusal", func() bool { return len(s.QueryAll(`[role="dialog"] [role="alert"]`)) > 0 })
	if len(stored(t, app, "checking").DocRefs) != 0 {
		t.Fatal("a form without a file was saved")
	}
	pick := func(name, mime, data string) {
		s.QueryAll(`[role="dialog"] input[type="file"]`)[0].SelectFiles(device.NewMemoryFile(name, mime, []byte(data)))
	}
	pick("notes.html", "text/html", "<html>")
	inDrawer(s, "Attach document")
	s.WaitFor("the kind of file", has(s, "Use a PDF or an image."))
	pick("prog.pdf", "application/pdf", "MZ\x90\x00\x03\x00")
	inDrawer(s, "Attach document")
	s.WaitFor("a program called .pdf is refused", has(s, "Use a PDF or an image."))
	if len(stored(t, app, "checking").DocRefs) != 0 {
		t.Fatal("a program named .pdf was attached")
	}
	pick("scan.pdf", "application/pdf", "%PDF-1.4")
	enter(s, "What is it?", "Car policy")
	enter(s, "Runs out on", "2026-03-30")
	inDrawer(s, "Attach document")
	s.WaitFor("the message", has(s, "Document attached"))
	s.WaitFor("the list", has(s, "Runs out Mar 30"))
	refs := stored(t, app, "checking").DocRefs
	if len(refs) != 1 || refs[0].Label != "Car policy" || !refs[0].ExpiresAt.Equal(day(30)) {
		t.Errorf("stored %+v", refs)
	}
	if tasks := kerneltest.All(t, app.Fixture, kernel.Tasks); len(tasks) != 1 || tasks[0].Title != "Renew Car policy" || tasks[0].RelatedID != "checking" {
		t.Errorf("to-dos %+v", tasks)
	}
}

func TestRemoveDocument(t *testing.T) {
	app, s := insured(t, 1)
	if !has(s, "Ran out Mar 1")() {
		t.Error("a policy that is over is not said to be")
	}
	inDrawer(s, "Delete")
	s.WaitFor("the message", has(s, "Document deleted"))
	s.WaitFor("the list without it", lacks(s, "Car policy"))
	if refs := stored(t, app, "checking").DocRefs; len(refs) != 0 {
		t.Errorf("still filed: %+v", refs)
	}
	s.Press("button", "Undo")
	s.WaitFor("the document again", has(s, "Car policy"))
}

// A document comes near its last day while nobody changes anything, so opening the page is what adds
// the to-do, and only once.
func TestThePageRemindsOfDocuments(t *testing.T) {
	app, s := insured(t, 25)
	s.WaitFor("the to-do", func() bool { return len(kerneltest.All(t, app.Fixture, kernel.Tasks)) == 1 })
	if task := kerneltest.All(t, app.Fixture, kernel.Tasks)[0]; task.Title != "Renew Car policy" || !task.Due.Equal(day(25)) {
		t.Errorf("to-do %+v", task)
	}
}
