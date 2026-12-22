// SPDX-License-Identifier: MIT

package apphost

import (
	"io"
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/accountedit"
	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/extract"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/txnform"
)

// Whatever way an entry reaches a new card, a charge raises what is owed and is spending, a refund
// takes both back, and a payment lowers what is owed and is neither spending nor income (#530).
func TestEveryWayOntoANewCardAgrees(t *testing.T) {
	for name, owed := range map[string]int64{"nothing owed": 0, "1,000 owed": 1000_00} {
		t.Run(name, func(t *testing.T) {
			app, err := appstate.New(io.Discard, false)
			if err != nil {
				t.Fatal(err)
			}
			host, err := New(app, Options{})
			if err != nil {
				t.Fatal(err)
			}
			for _, draft := range []accounts.Draft{
				{ID: "bank", Details: accountedit.Details{Name: "Bank", Type: domain.TypeChecking, Opening: money.New(5000_00, "USD")}},
				{ID: "card", Details: accountedit.Details{Name: "Card", Type: domain.TypeCreditCard, Opening: money.New(owed, "USD")}},
			} {
				draft.OwnerID, draft.Currency = domain.GroupOwnerID, "USD"
				if _, err := host.Accounts.Add(t.Context(), draft); err != nil {
					t.Fatal(err)
				}
			}
			spent, income := int64(0), int64(0)
			check := func(step string, change, spending int64) {
				t.Helper()
				owed, spent = owed+change, spent+spending
				all := app.Accounts()
				card := all[slices.IndexFunc(all, func(a domain.Account) bool { return a.ID == "card" })]
				balance, err := ledger.Balance(card, app.Transactions())
				if err != nil {
					t.Fatal(err)
				}
				if balance.Amount != -owed {
					t.Errorf("after %s the balance is %d, want %d", step, balance.Amount, -owed)
				}
				from := today().AddDate(0, 0, 1-today().Day())
				in, out, err := ledger.PeriodTotals(app.Transactions(), from, from.AddDate(0, 1, 0), currency.Rates{Base: "USD"})
				if err != nil {
					t.Fatal(err)
				}
				if out.Amount != spent || in.Amount != income {
					t.Errorf("after %s the month shows %d spent and %d earned, want %d and %d", step, out.Amount, in.Amount, spent, income)
				}
			}
			check("opening it", 0, 0)

			day := today().Format("2006-01-02")
			for _, entry := range []struct {
				direction string
				change    int64
				spending  int64
			}{{"Expense", 50_00, 50_00}, {"Income", -20_00, 0}} {
				row, err := txnform.BuildQuick(txnform.QuickDraft{Amount: "50", Direction: entry.direction, Payee: "Shop", Date: day},
					app.Accounts(), "card", "", "typed-"+entry.direction, today())
				if err != nil {
					t.Fatal(err)
				}
				if entry.direction == "Income" {
					row.Amount.Amount, income = 20_00, income+20_00
				}
				if err := app.PutTransaction(row); err != nil {
					t.Fatal(err)
				}
				check("a typed "+entry.direction, entry.change, entry.spending)
			}

			file, err := app.StageCSV([]byte("date,desc,amount\n"+day+",Market,-30\n"), "card")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := app.Commit(file, "", ""); err != nil {
				t.Fatal(err)
			}
			check("a file", 30_00, 30_00)

			statement, err := app.Stage(domain.DocImage, []extract.Row{{Date: day, Description: "Cinema", Amount: "-12.00"}}, "card")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := app.Commit(statement, "", ""); err != nil {
				t.Fatal(err)
			}
			check("a statement that was read", 12_00, 12_00)

			if _, err := host.Accounts.Transfer(t.Context(), accounts.Transfer{ID: "pay", FromAccountID: "bank", ToAccountID: "card",
				Amount: money.New(40_00, "USD"), Description: "Payment"}); err != nil {
				t.Fatal(err)
			}
			check("a payment", -40_00, 0)
		})
	}
}
