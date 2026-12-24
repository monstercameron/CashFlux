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
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/uistate"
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
	if err := app.PutAccount(domain.Account{ID: "cash", Name: "Cash", Class: domain.ClassAsset, Type: domain.TypeCash, Currency: "USD", Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID}); err != nil {
		t.Fatal(err)
	}
	if err := app.PutTransaction(domain.Transaction{ID: "new", AccountID: "cash", Date: day, Payee: "Shop", Desc: "Shop", Amount: money.New(-6000, "USD")}); err != nil {
		t.Fatal(err)
	}
	setActivityHostHistory(t, app, []auditlog.Entry{
		{ID: "txn-old", At: day.Add(-24 * time.Hour), Actor: "user", Action: "added", EntityType: "transaction", Summary: "Older transaction"},
		{ID: "txn-new", At: day.Add(12 * time.Hour), Actor: "user", Action: "updated", EntityType: "transaction", EntityID: "new", Summary: "Newest transaction",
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

// A command of the kernel can be undone from its row whenever it was made, and put back again from
// there. The transaction's own history shows all of it.
func TestActivityHostUndoesACommand(t *testing.T) {
	app := activityHostApp(t)
	host, err := uistate.Kernel()
	if err != nil {
		t.Fatal(err)
	}
	do := func(name string, plan func(*kernel.Tx) error) string {
		t.Helper()
		receipt, err := host.Kernel.Do(t.Context(), kernel.Command{Name: name, Needs: kernel.EditRecords, Plan: plan})
		if err != nil {
			t.Fatal(err)
		}
		return receipt.EntryID
	}
	purchase := domain.Transaction{ID: "buy", AccountID: "cash", Date: time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC), Payee: "Shop", Amount: money.New(-1250, "USD")}
	do("test.account", func(tx *kernel.Tx) error {
		return kernel.Create(tx, kernel.Accounts, domain.Account{ID: "cash", Name: "Cash", Class: domain.ClassAsset, Type: domain.TypeCash, Currency: "USD", Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID})
	})
	added := do("test.buy", func(tx *kernel.Tx) error { return kernel.Create(tx, kernel.Transactions, purchase) })
	edited := do("test.edit", func(tx *kernel.Tx) error {
		purchase.Amount, purchase.Payee = money.New(-1300, "USD"), "Corner shop"
		return kernel.Put(tx, kernel.Transactions, purchase)
	})

	f := render.New(t)
	defer f.Cleanup()
	f.Render(ui.CreateElement(Activity))
	f.Stabilize()
	press := func(id string) {
		t.Helper()
		button := activityHostNode(f, "button", "activity-undo-"+id)
		if button == nil {
			t.Fatalf("%s has no button: %s", id, f.Text())
		}
		button.Click()
		f.Stabilize()
	}
	amount := func() int64 {
		transaction, ok := app.TransactionByID("buy")
		if !ok {
			return 0
		}
		return transaction.Amount.Amount
	}
	press(edited)
	if got := amount(); got != -1250 {
		t.Fatalf("after the undo the amount is %d", got)
	}
	f.Render(ui.CreateElement(Activity))
	press(edited)
	if got := amount(); got != -1300 {
		t.Fatalf("after putting it back the amount is %d", got)
	}
	if activityHostNode(f, "button", "activity-undo-"+added) == nil {
		t.Error("only the newest change can be undone")
	}

	f.Cleanup() // only one page can be open at a time
	history := render.New(t)
	defer history.Cleanup()
	history.Render(TxnHistoryPanel(TxnHistoryPanelProps{TxnID: "buy"}))
	history.Stabilize()
	if text := history.Text(); !strings.Contains(text, "amount: ($12.50) → ($13.00)") || !strings.Contains(text, "payee: Shop → Corner shop") {
		t.Errorf("the transaction's history leaves something out: %s", text)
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
