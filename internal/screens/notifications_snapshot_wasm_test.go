// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/uistate"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/testkit/render"
	"github.com/monstercameron/GoWebComponents/v8/ui"
	"strings"
	"testing"
)

func TestPrimaryNotificationRosterWritesRefreshSummaryAndRows(t *testing.T) {
	app := primaryTodoNotificationsApp(t)
	for _, member := range []domain.Member{{ID: "a", Name: "Alex"}, {ID: "b", Name: "Blair"}} {
		if err := app.PutMember(member); err != nil {
			t.Fatal(err)
		}
	}
	controls := &primaryNotifyControls{}
	f := render.New(t)
	f.Render(ui.CreateElement(primaryNotifyFixture, primaryNotifyProps{App: app, Controls: controls}))
	primarySetFeed(t, f, []uistate.FeedItem{{ID: "assigned", Title: "Assigned work", Severity: "warning", MemberID: "a"}})
	if err := app.PutMember(domain.Member{ID: "a", Name: "Alex renamed"}); err != nil {
		t.Fatal(err)
	}
	uistate.BumpDataRevision()
	f.Stabilize()
	chip := byTestID(f, "span", "notif-member-a")
	lens := byTestID(f, "select", "notif-member-lens")
	if chip == nil || chip.Text() != "Alex renamed" || lens == nil || !strings.Contains(lens.Text(), "Alex renamed") {
		t.Fatal("member rename did not refresh both lens options and the existing feed row")
	}
	if err := app.PutMember(domain.Member{ID: "c", Name: "Casey"}); err != nil {
		t.Fatal(err)
	}
	uistate.BumpDataRevision()
	f.Stabilize()
	if !strings.Contains(byTestID(f, "select", "notif-member-lens").Text(), "Casey") {
		t.Fatal("member addition did not refresh the lens")
	}
	if _, err := app.Store().DeleteMember("c"); err != nil {
		t.Fatal(err)
	}
	uistate.BumpDataRevision()
	f.Stabilize()
	if strings.Contains(byTestID(f, "select", "notif-member-lens").Text(), "Casey") {
		t.Fatal("member deletion left a stale lens option")
	}
}

func TestPrimaryNotificationSharedTabsKeepHistoryAndLiveTransitions(t *testing.T) {
	app := primaryTodoNotificationsApp(t)
	f := render.New(t)
	f.Render(ui.CreateElement(notifSurfaceShell, notifSurfaceShellProps{App: app, Live: P("Live feed marker")}))
	for _, view := range []string{"history", "watching", "live"} {
		primaryClick(t, f, "notif-view-"+view)
		if byTestID(f, "button", "notif-view-"+view).Attr("aria-selected") != "true" {
			t.Fatalf("triage tab %q did not become selected", view)
		}
		if view == "history" && byTestID(f, "input", "notif-history-search") == nil {
			t.Fatal("history tab did not mount the archive")
		}
		if view != "history" && !strings.Contains(f.Text(), "Live feed marker") {
			t.Fatal("live triage tab did not restore the provided feed surface")
		}
	}
}
