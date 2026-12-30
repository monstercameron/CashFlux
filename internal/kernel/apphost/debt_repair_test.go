// SPDX-License-Identifier: MIT

package apphost

import (
	"fmt"
	"io"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/counted"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/extract"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/reconcile"
	"github.com/monstercameron/CashFlux/internal/txnform"
)

var euroRates = currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 2})}

// figures are what a person sees: every balance, net worth, and spending and income by month.
type figures struct {
	balances map[string]money.Money
	worth    int64
	months   map[time.Time][2]int64 // earned, spent
}

func look(t *testing.T, app *appstate.App) figures {
	t.Helper()
	rows, out := app.Transactions(), figures{map[string]money.Money{}, 0, map[time.Time][2]int64{}}
	for _, a := range app.Accounts() {
		b, err := ledger.Balance(a, rows)
		if err != nil {
			t.Fatal(err)
		}
		out.balances[a.ID] = money.New(reconcile.Stated(b.Amount, reconcile.ConventionFor(a)), a.Currency)
	}
	net, _, _, err := ledger.NetWorth(app.Accounts(), rows, euroRates)
	if err != nil {
		t.Fatal(err)
	}
	out.worth = net.Amount
	counter := counted.NewWithLater(rows, app.TxnLinks(), euroRates) // as every page counts
	for _, row := range rows {
		month := time.Date(row.Date.Year(), row.Date.Month(), 1, 0, 0, 0, 0, time.UTC)
		entry, err := counter.Count(row)
		if err != nil {
			t.Fatal(err)
		}
		sum := out.months[month]
		switch entry.Kind {
		case counted.Income:
			sum[0] += entry.Value.Amount
		case counted.Spent:
			sum[1] -= entry.Value.Amount
		}
		out.months[month] = sum
	}
	return out
}

// explain applies what the report says to the figures from before.
func (f figures) explain(t *testing.T, rows []accounts.DebtRepairRow) figures {
	t.Helper()
	inBase := func(m money.Money) int64 {
		c, err := euroRates.Convert(m, "USD")
		if err != nil {
			t.Fatal(err)
		}
		return c.Amount
	}
	for _, row := range rows {
		if row.State != accounts.DebtDone {
			continue
		}
		if f.balances[row.AccountID] != row.Before {
			t.Errorf("%s: the report says %v before, it was %v", row.Account, row.Before, f.balances[row.AccountID])
		}
		f.worth += inBase(row.After) - inBase(row.Before)
		f.balances[row.AccountID] = row.After
		for _, m := range row.Months {
			was := f.months[m.Month]
			f.months[m.Month] = [2]int64{was[0] + inBase(m.EarnedAfter) - inBase(m.EarnedBefore), was[1] + inBase(m.SpentAfter) - inBase(m.SpentBefore)}
		}
	}
	return f
}

// mixedHousehold uses three cards the way the app lets a person use them: one that follows the one
// sign, one that stores what is owed as positive, and one of those in euros.
func mixedHousehold(t *testing.T) (*appstate.App, *Host) {
	t.Helper()
	app, err := appstate.New(io.Discard, false)
	if err != nil {
		t.Fatal(err)
	}
	settings := app.Settings()
	settings.BaseCurrency, settings.FXRates = "USD", euroRates.Rates
	if err := app.PutSettings(settings); err != nil {
		t.Fatal(err)
	}
	host, err := New(app, Options{})
	if err != nil {
		t.Fatal(err)
	}
	put := func(id string, class domain.AccountClass, kind domain.AccountType, sign domain.LiabilitySign, opening money.Money) {
		t.Helper()
		if err := app.PutAccount(domain.Account{ID: id, Name: id, Currency: opening.Currency, Class: class, Type: kind, LiabilitySign: sign,
			OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, OpeningBalance: opening}); err != nil {
			t.Fatal(err)
		}
	}
	put("bank", domain.ClassAsset, domain.TypeChecking, "", money.New(9000_00, "USD"))
	put("right", domain.ClassLiability, domain.TypeCreditCard, domain.LiabilityNegativeOwed, money.New(-1000_00, "USD"))
	put("old", domain.ClassLiability, domain.TypeCreditCard, domain.LiabilityPositiveOwed, money.New(1000_00, "USD"))
	put("euro", domain.ClassLiability, domain.TypeCreditCard, domain.LiabilityPositiveOwed, money.New(300_00, "EUR"))
	for i, card := range []string{"right", "old", "euro"} {
		useCard(t, app, host, card, today().AddDate(0, -3, i))
	}
	return app, host
}

func useCard(t *testing.T, app *appstate.App, host *Host, card string, start time.Time) {
	t.Helper()
	on := func(day int) string { return start.AddDate(0, 0, day).Format("2006-01-02") }
	kind := app.Accounts()[slices.IndexFunc(app.Accounts(), func(a domain.Account) bool { return a.ID == card })]
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	charge := func(id, amount string, day int, change func(*domain.Transaction)) {
		t.Helper()
		row, err := txnform.BuildQuick(txnform.QuickDraft{Amount: amount, Direction: "Expense", Payee: "Shop", Date: on(day)},
			app.Accounts(), card, "", card+"-"+id, today())
		must(err)
		row.Source = domain.TxnSourceManual
		if change != nil {
			change(&row)
		}
		must(app.PutTransaction(row))
	}
	charge("first", "50", 1, nil)
	charge("split", "30", 2, func(row *domain.Transaction) {
		half := money.New(row.Amount.Amount/2, row.Amount.Currency)
		row.Splits = []domain.CategorySplit{{CategoryID: "", Amount: half}, {CategoryID: "", Amount: half}}
	})
	statement, err := app.Stage(domain.DocImage, []extract.Row{{Date: on(3), Description: "Cinema", Amount: "-12.00"}, {Date: on(4), Description: "Refund", Amount: "5.00", Kind: "refund"}}, card)
	must(err)
	_, err = app.Commit(statement, "", "")
	must(err)
	arrives := money.New(40_00, kind.Currency)
	_, err = host.Accounts.Transfer(t.Context(), accounts.Transfer{ID: card + "-pay", FromAccountID: "bank", ToAccountID: card,
		Amount: money.New(80_00, "USD"), Received: map[bool]*money.Money{true: &arrives}[kind.Currency != "USD"], Day: start.AddDate(0, 0, 5), Description: "Payment"})
	must(err)
	_, err = host.Accounts.SetBalance(t.Context(), card, accounts.BalanceUpdate{EntryID: card + "-set", Target: money.New(700_00, kind.Currency), Owed: true, Day: start.AddDate(0, 0, 10), Description: "Balance"})
	must(err)
	charge("later", "20", 40, nil)
	// Two purchases of which 20.00 came back on this card a month later. The second was paid by the bank.
	for i, purchase := range []string{card, map[bool]string{true: "bank", false: card}[kind.Currency == "USD"]} {
		charge(fmt.Sprintf("shop%d", i), []string{"50", "65"}[i], 12, func(row *domain.Transaction) { row.AccountID = purchase })
		back, err := app.Stage(domain.DocImage, []extract.Row{{Date: on(41 + i), Description: fmt.Sprintf("%s-back%d", card, i), Amount: "20.00", Kind: "refund"}}, card)
		must(err)
		_, err = app.Commit(back, "", "")
		must(err)
	}
	if card == "right" {
		linkRefunds(t, app, card)
	}
}

// linkRefunds links the refunds of these cards with their purchases. On an old card that is possible once
// it is converted: before, the refund is stored as an expense.
func linkRefunds(t *testing.T, app *appstate.App, cards ...string) {
	t.Helper()
	for _, card := range cards {
		for i := range 2 {
			name, rows := fmt.Sprintf("%s-back%d", card, i), app.Transactions()
			at := slices.IndexFunc(rows, func(row domain.Transaction) bool { return row.Desc == name })
			if at < 0 {
				t.Fatalf("no %s", name)
			}
			if err := app.PutTxnLink(domain.TxnLink{ID: name, Kind: domain.TxnLinkRefundPair, TxnIDs: []string{fmt.Sprintf("%s-shop%d", card, i), rows[at].ID}}); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// The figures after the conversion are the ones from before, plus what the report says.
func TestTheReportExplainsEveryDifference(t *testing.T) {
	app, host := mixedHousehold(t)
	before := look(t, app)
	if before.balances["old"] != money.New(-590_00, "USD") {
		t.Fatalf("the old card shows %v, and its purchases of 20.00 and 50.00 should have lowered it by mistake", before.balances["old"])
	}
	backup, err := app.ExportJSON()
	if err != nil {
		t.Fatal(err)
	}
	convertAll(t, host)
	linkRefunds(t, app, "old", "euro")
	report, err := host.Accounts.DebtRepairs(t.Context(), accounts.DebtQuery{Scope: accounts.AllDebts})
	if err != nil || len(report.Rows) != 2 {
		t.Fatalf("%+v, %v", report, err)
	}
	after := look(t, app)
	if want := before.explain(t, report.Rows); !reflect.DeepEqual(after, want) {
		t.Errorf("after\n%+v\nwant what the report explains\n%+v", after, want)
	}
	if after.balances["old"] != after.balances["right"] || after.balances["old"] != money.New(-730_00, "USD") {
		t.Errorf("two cards that were used alike show %v and %v", after.balances["old"], after.balances["right"])
	}
	if after.balances["euro"] != money.New(-795_00, "EUR") {
		t.Errorf("the card in euros shows %v", after.balances["euro"])
	}

	// A backup from before converts to the same, and one from after stays as it is.
	for _, file := range [][]byte{backup, exported(t, app)} {
		other, err := appstate.New(io.Discard, false)
		if err != nil {
			t.Fatal(err)
		}
		if err := other.ImportJSON(file); err != nil {
			t.Fatal(err)
		}
		otherHost, err := New(other, Options{})
		if err != nil {
			t.Fatal(err)
		}
		convertAll(t, otherHost)
		linkRefunds(t, other, "old", "euro")
		if got := look(t, other); !reflect.DeepEqual(got, after) {
			t.Errorf("from a file\n%+v\nwant\n%+v", got, after)
		}
	}
}

func exported(t *testing.T, app *appstate.App) []byte {
	t.Helper()
	data, err := app.ExportJSON()
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// tiesOut fails the test when the books of the household do not add up.
func tiesOut(t *testing.T, host *Host) {
	t.Helper()
	books, err := kernel.Query(t.Context(), host.Kernel, func(r kernel.Reader) (integrity.Input, error) {
		return kernelread.Books(r, today())
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, found := range integrity.Run(books) {
		if found.Severity == integrity.SevWarning {
			t.Errorf("the books do not tie out: %v", found)
		}
	}
}

func convertAll(t *testing.T, host *Host) {
	t.Helper()
	found, err := host.Accounts.DebtRepairs(t.Context(), accounts.DebtQuery{Scope: accounts.AllDebts})
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range found.Rows {
		if row.State == accounts.DebtAsks {
			t.Fatalf("%s asks: %+v", row.Account, row)
		}
		if _, err := host.Accounts.RepairDebt(t.Context(), row.AccountID, accounts.DebtRepair{Copy: "copy"}); err != nil {
			t.Fatal(err)
		}
	}
	tiesOut(t, host)
}

// A row from a file says nothing about its sign, so the card waits for an answer, and either answer
// gives what was shown.
func TestAFileOnAnOldCardAsks(t *testing.T) {
	for _, reading := range []accounts.DebtReading{accounts.DebtAsShown, accounts.DebtAsTyped} {
		app, host := mixedHousehold(t)
		file, err := app.StageCSV([]byte("date,desc,amount\n"+today().Format("2006-01-02")+",Market,-30\n"), "old")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := app.Commit(file, "", ""); err != nil {
			t.Fatal(err)
		}
		found, err := host.Accounts.DebtRepairs(t.Context(), accounts.DebtQuery{Scope: accounts.AllDebts})
		if err != nil || found.Rows[0].AccountID != "old" || found.Rows[0].State != accounts.DebtAsks || len(found.Rows[0].Open) != 1 {
			t.Fatalf("%+v, %v", found, err)
		}
		choice := map[accounts.DebtReading]*money.Money{accounts.DebtAsShown: found.Rows[0].Full.Shown, accounts.DebtAsTyped: found.Rows[0].Full.Typed}[reading]
		before := look(t, app)
		if _, err := host.Accounts.RepairDebt(t.Context(), "old", accounts.DebtRepair{Copy: "copy", Reading: reading, Expected: choice}); err != nil {
			t.Fatal(err)
		}
		linkRefunds(t, app, "old")
		report, err := host.Accounts.DebtRepairs(t.Context(), accounts.DebtQuery{Scope: accounts.AllDebts})
		if err != nil {
			t.Fatal(err)
		}
		tiesOut(t, host)
		after := look(t, app)
		if want := before.explain(t, report.Rows); !reflect.DeepEqual(after, want) || after.balances["old"] != *choice {
			t.Errorf("%s: after\n%+v\nwant what the report explains\n%+v", reading, after, want)
		}
	}
}

// The sample household has always followed the one sign.
func TestTheSampleHouseholdStaysAsItIs(t *testing.T) {
	app, host := newHost(t, Options{})
	before := exported(t, app)
	convertAll(t, host)
	if !reflect.DeepEqual(exported(t, app), before) {
		t.Error("the sample household was changed")
	}
}
