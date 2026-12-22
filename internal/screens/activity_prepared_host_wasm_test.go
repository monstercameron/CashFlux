// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/auditview"
	"github.com/monstercameron/GoWebComponents/v8/testkit/render"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

func activityHostApp(t *testing.T) *appstate.App {
	t.Helper()
	app, err := appstate.New(&bytes.Buffer{}, false)
	if err != nil {
		t.Fatalf("appstate.New: %v", err)
	}
	previous := appstate.Default
	appstate.Default = app
	t.Cleanup(func() {
		appstate.Default = previous
		_ = app.Store().Close()
	})
	return app
}

func setActivityHostHistory(t *testing.T, app *appstate.App, entries []auditlog.Entry) {
	t.Helper()
	for _, entry := range entries {
		app.RecordAudit(entry)
	}
}

func activityHostNode(f *render.Fixture, tag, testID string) *render.QueryNode {
	for _, node := range f.AllByTag(tag) {
		if node.Attr("data-testid") == testID {
			return node
		}
	}
	return nil
}

func activityHostRows(f *render.Fixture) []string {
	var ids []string
	for _, node := range f.AllByTag("div") {
		id := node.Attr("data-testid")
		if strings.HasPrefix(id, "activity-entry-") {
			ids = append(ids, strings.TrimPrefix(id, "activity-entry-"))
		}
	}
	return ids
}

// Undo stands on the change it takes back and on no other row, whatever the filter (#594).
func TestActivityHostUndoStandsOnTheChangeItTakesBack(t *testing.T) {
	app := activityHostApp(t)
	day := time.Date(2026, time.October, 21, 0, 0, 0, 0, time.UTC)
	setActivityHostHistory(t, app, []auditlog.Entry{
		{ID: "txn-old", At: day.Add(-24 * time.Hour), Actor: "user", Action: "added", EntityType: "transaction", Summary: "Older transaction"},
		{ID: "txn-new", At: day.Add(12 * time.Hour), Actor: "user", Action: "updated", EntityType: "transaction", Summary: "Newest transaction",
			Details: []auditlog.FieldChange{{Field: "amount", Before: `{"Amount":-4000,"Currency":"USD"}`, After: `{"Amount":-6000,"Currency":"USD"}`}}},
		{ID: "acct-newest", At: day.Add(14 * time.Hour), Actor: "system", Action: "updated", EntityType: "account", Summary: "Newest account"},
	})

	previousNewest, previousUndo := auditview.NewestUndoID, auditview.UndoExpected
	newest := "acct-newest"
	var asked []string
	auditview.NewestUndoID = func() string { return newest }
	auditview.UndoExpected = func(id string, done func(error)) bool {
		asked = append(asked, id)
		return false
	}
	t.Cleanup(func() { auditview.NewestUndoID, auditview.UndoExpected = previousNewest, previousUndo })

	f := render.New(t)
	defer f.Cleanup()
	f.Render(ui.CreateElement(Activity))
	f.Stabilize()
	if got := strings.Join(activityHostRows(f), ","); got != "acct-newest,txn-new,txn-old" {
		t.Fatalf("initial activity row order = %q", got)
	}
	if text := f.Text(); !strings.Contains(text, "($40.00)") || !strings.Contains(text, "($60.00)") || strings.Contains(text, "Currency") {
		t.Errorf("the amounts are not shown as money (#593): %s", text)
	}
	undo := activityHostNode(f, "button", "activity-undo-acct-newest")
	if undo == nil {
		t.Fatal("the newest change has no Undo")
	}
	undo.Click()
	f.Stabilize()
	if got := strings.Join(asked, ","); got != "acct-newest" {
		t.Fatalf("Undo was asked for %q", got)
	}

	filter := activityHostNode(f, "select", "activity-entity-filter")
	if filter == nil {
		t.Fatal("activity entity filter is missing")
	}
	filter.Change("transaction")
	f.Stabilize()
	if got := strings.Join(activityHostRows(f), ","); got != "txn-new,txn-old" {
		t.Fatalf("filtered activity rows = %q", got)
	}
	for _, id := range []string{"txn-new", "txn-old"} {
		if activityHostNode(f, "button", "activity-undo-"+id) != nil {
			t.Errorf("%s offers to undo a change that is not shown", id)
		}
	}
}

func TestActivityHostReportsUnavailableHousehold(t *testing.T) {
	previous := appstate.Default
	appstate.Default = nil
	t.Cleanup(func() { appstate.Default = previous })
	f := render.New(t)
	defer f.Cleanup()
	f.Render(ui.CreateElement(Activity))
	if !strings.Contains(strings.ToLower(f.Text()), "not ready") {
		t.Fatalf("missing household did not report an unavailable source: %s", f.Text())
	}
}
