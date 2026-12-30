// SPDX-License-Identifier: MIT

package apphost

import (
	"io"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

// upkeepApp is an App without sample data on which somebody pays from one account.
func upkeepApp(t *testing.T, items ...domain.Recurring) *appstate.App {
	t.Helper()
	app, err := appstate.New(io.Discard, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := app.PutAccount(domain.Account{ID: "checking", Name: "Checking", Currency: "USD", Class: domain.ClassAsset,
		Type: domain.TypeChecking, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, OpeningBalance: money.Zero("USD")}); err != nil {
		t.Fatal(err)
	}
	for _, item := range items {
		if err := app.PutRecurring(item); err != nil {
			t.Fatal(err)
		}
	}
	return app
}

func today() time.Time {
	now := time.Now()
	return time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
}

// The old screens save transactions through the App. Its bills are matched all the same, and a
// match that a person took apart stays apart when the next transaction is saved.
func TestTheAppMatchesBills(t *testing.T) {
	due := today()
	app := upkeepApp(t, domain.Recurring{ID: "net", Label: "Netflix", Cadence: domain.CadenceMonthly, NextDue: due,
		AccountID: "checking", Amount: money.New(-1599, "USD")})
	spend := func(id, payee string, amount int64) {
		t.Helper()
		if err := app.PutTransaction(domain.Transaction{ID: id, AccountID: "checking", Date: due, Payee: payee, Desc: payee,
			Amount: money.New(-amount, "USD")}); err != nil {
			t.Fatal(err)
		}
	}
	spend("paid", "Netflix", 1650)
	if link, ok := app.BillMatchForOccurrence("net", due); !ok || link.Primary() != "paid" {
		t.Fatalf("links = %+v", app.TxnLinks())
	}
	if over, ok := app.BillMatchVariance("net", due, 1599); !ok || over != 51 {
		t.Errorf("paid %d more than expected, %v", over, ok)
	}
	host, err := New(app, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := host.Recurring.Unmatch(t.Context(), recurring.Match{TransactionID: "paid"}); err != nil {
		t.Fatal(err)
	}
	spend("other", "Bakery", 700)
	if len(app.TxnLinks()) != 0 {
		t.Errorf("matched again: %+v", app.TxnLinks())
	}
}

// An import that sets off a workflow which books what is due ends with everything saved once.
func TestAnImportBooksWhatIsDueOnce(t *testing.T) {
	due := today()
	app := upkeepApp(t, domain.Recurring{ID: "r", Label: "Rent", AccountID: "checking", Amount: money.New(-100, "USD"),
		Cadence: domain.CadenceMonthly, NextDue: due, Autopost: true})
	if err := app.Store().PutWorkflow(workflow.Workflow{ID: "post", Name: "Post", Enabled: true, Trigger: workflow.Trigger{Kind: workflow.TriggerTxnAdded},
		Actions: []workflow.Action{{Kind: workflow.ActionPostRecurring}}}); err != nil {
		t.Fatal(err)
	}
	seen := 0
	app.OnTxnMutated(func() { seen = len(app.Transactions()) })
	result, err := app.ImportTransactionsCSV([]byte("date,desc,amount\n2026-03-01,One,-2\n2026-03-02,Two,-3\n"), "checking", "")
	if err != nil || result.Imported != 2 || len(app.Transactions()) != 3 || seen != 3 {
		t.Errorf("%+v, %v; %d rows, the last observer saw %d", result, err, len(app.Transactions()), seen)
	}
	// One run for each imported row. What a workflow books does not set off another one.
	if runs := len(app.WorkflowRuns()); runs != 2 {
		t.Errorf("%d workflow runs", runs)
	}
}
