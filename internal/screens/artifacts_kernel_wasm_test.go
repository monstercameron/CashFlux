// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	"github.com/monstercameron/GoWebComponents/v8/testkit/render"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// The Files screen says what a file belongs to, counts each thing that uses it once, and follows a
// change of the household.
func TestTheFilesScreenSaysWhatAFileIsFor(t *testing.T) {
	stubBudgetRowBrowser(t)
	previousCSS := css.SetSink(reportTestCSSSink{})
	t.Cleanup(func() { css.SetSink(previousCSS) })
	app := primaryTodoNotificationsApp(t)
	host, err := uistate.Kernel()
	if err != nil {
		t.Fatal(err)
	}
	today := host.Kernel.Today()
	pay := func(id, name string, days int, files ...domain.AttachmentRef) domain.Transaction {
		return domain.Transaction{ID: id, AccountID: "cash", Desc: name, Date: today.AddDate(0, 0, days), Amount: money.New(-100, "USD"), Attachments: files}
	}
	receipt := domain.AttachmentRef{ArtifactID: "receipt"}
	for _, err := range []error{
		app.PutMember(domain.Member{ID: "alice", Name: "Alice", IsDefault: true, Role: domain.RoleOwner}),
		app.PutAccount(domain.Account{ID: "cash", Name: "Cash", Currency: "USD", Class: domain.ClassAsset, Type: domain.TypeChecking, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared}),
		app.PutArtifact(domain.Artifact{ID: "receipt", Name: "Receipt", Kind: "document", Bytes: []byte("x"), Size: 1}),
		app.PutTransaction(pay("first", "Lamp", -1, receipt, receipt)),
		app.PutCustomPage(domain.CustomPage{ID: "page", Name: "Receipts", Slug: "receipts", Widgets: []domain.PageWidget{{ID: "w", Type: "image", Binding: domain.WidgetBinding{ArtifactID: "receipt"}}}}),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	f := render.New(t)
	t.Cleanup(f.Cleanup)
	f.Render(ui.CreateElement(Artifacts))
	says := func(id, want string) {
		t.Helper()
		waitForWhatChangedHost(t, f, id+" with "+want, func() bool {
			node := byTestID(f, "div", id)
			return node != nil && strings.Contains(node.Text(), want)
		})
	}
	says("artifact-name", "Receipt")
	says("artifact-refs", uistate.T("artifacts.use.transaction", "Lamp")+" "+uistate.T("artifacts.use.more", 1))

	if err := app.PutTransaction(pay("second", "Shade", 0, receipt)); err != nil {
		t.Fatal(err)
	}
	uistate.BumpDataRevision()
	says("artifact-refs", uistate.T("artifacts.use.transaction", "Shade")+" "+uistate.T("artifacts.use.more", 2))
}
