// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"strings"
	"testing"
	"time"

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
	t.Cleanup(func() {
		f.Render(ui.Fragment())
		f.Stabilize()
		f.Cleanup()
	})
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

func TestUseFilesPostsOnBrowserTaskAndDropsLateAnswers(t *testing.T) {
	stubBudgetRowBrowser(t)
	previousCSS := css.SetSink(reportTestCSSSink{})
	t.Cleanup(func() { css.SetSink(previousCSS) })
	app := primaryTodoNotificationsApp(t)
	if err := app.PutMember(domain.Member{ID: "alice", Name: "Alice", IsDefault: true, Role: domain.RoleOwner}); err != nil {
		t.Fatal(err)
	}
	if err := app.PutArtifact(domain.Artifact{ID: "receipt", Name: "Receipt", Kind: "document", Bytes: []byte("x"), Size: 1}); err != nil {
		t.Fatal(err)
	}

	// renderQueue must defer work to a browser macrotask and drop queued writes after close.
	ran := false
	var queue renderQueue
	done := make(chan struct{})
	go func() {
		queue.post(func() { ran = true })
		close(done)
	}()
	<-done
	if ran {
		t.Fatal("renderQueue ran callback synchronously on the worker goroutine")
	}
	queue.close()
	time.Sleep(15 * time.Millisecond)
	if ran {
		t.Fatal("renderQueue ran a cancelled callback after close")
	}

	// Unmounting before the browser task fires must drop the result without panicking.
	t.Run("unmount drops pending answer", func(t *testing.T) {
		f := render.New(t)
		t.Cleanup(func() {
			f.Render(ui.Fragment())
			f.Stabilize()
			f.Cleanup()
		})
		f.Render(ui.CreateElement(Artifacts))
		f.Stabilize()
		if byTestID(f, "div", "artifact-name") != nil {
			t.Fatal("useFiles updated component state synchronously from its worker goroutine before the browser task ran")
		}
		f.Render(ui.Fragment())
		f.Stabilize()
		time.Sleep(15 * time.Millisecond)
		f.Stabilize()
	})

	// Switching households while a read is in flight must drop the previous household's answer.
	t.Run("household switch drops previous household answer", func(t *testing.T) {
		f2 := render.New(t)
		t.Cleanup(func() {
			f2.Render(ui.Fragment())
			f2.Stabilize()
			f2.Cleanup()
		})
		f2.Render(ui.CreateElement(Artifacts))
		f2.Stabilize()
		waitForWhatChangedHost(t, f2, "initial receipt", func() bool {
			node := byTestID(f2, "div", "artifact-name")
			return node != nil && strings.Contains(node.Text(), "Receipt")
		})
		other := primaryTodoNotificationsApp(t)
		if err := other.PutMember(domain.Member{ID: "bob", Name: "Bob", IsDefault: true, Role: domain.RoleOwner}); err != nil {
			t.Fatal(err)
		}
		if err := other.PutArtifact(domain.Artifact{ID: "other-file", Name: "Other", Kind: "document", Bytes: []byte("y"), Size: 1}); err != nil {
			t.Fatal(err)
		}
		uistate.BumpDataRevision()
		waitForWhatChangedHost(t, f2, "switched household file", func() bool {
			node := byTestID(f2, "div", "artifact-name")
			return node != nil && strings.Contains(node.Text(), "Other")
		})
	})
}
