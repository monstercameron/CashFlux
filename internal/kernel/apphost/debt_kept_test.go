// SPDX-License-Identifier: MIT

package apphost

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
)

// oldCard is a household with a card from an earlier version, which stores the $1,000.00 owed as positive, a
// category for spending ("shop") and one for income ("pay"), and these entries on the card.
func oldCard(t *testing.T, rows ...domain.Transaction) (*appstate.App, *Host) {
	t.Helper()
	app, err := appstate.New(io.Discard, false)
	must(t, err)
	host, err := New(app, Options{})
	must(t, err)
	must(t, app.PutCategory(domain.Category{ID: "shop", Name: "Shopping", Kind: domain.KindExpense}))
	must(t, app.PutCategory(domain.Category{ID: "pay", Name: "Other income", Kind: domain.KindIncome}))
	must(t, app.PutAccount(domain.Account{ID: "card", Name: "Old card", Currency: "USD", Class: domain.ClassLiability, Type: domain.TypeCreditCard,
		LiabilitySign: domain.LiabilityPositiveOwed, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, OpeningBalance: usd(1000_00)}))
	for _, row := range rows {
		row.AccountID, row.Date, row.Desc = "card", today(), row.ID
		must(t, app.PutTransaction(row))
	}
	return app, host
}

func usd(minor int64) money.Money { return money.New(minor, "USD") }

func entryOf(t *testing.T, app *appstate.App, id string) domain.Transaction {
	t.Helper()
	rows := app.Transactions()
	i := slices.IndexFunc(rows, func(row domain.Transaction) bool { return row.ID == id })
	if i < 0 {
		t.Fatalf("%s is gone", id)
	}
	return rows[i]
}

// A charge on such a card is above zero, so it could be filed under a category for income, whole or in part.
// Whatever a person answers, the card gets its sign, the charge leaves that category, and the command says so.
func TestAnOldCardWithSpendingUnderIncome(t *testing.T) {
	whole := domain.Transaction{ID: "cinema", CategoryID: "pay", Amount: usd(12_00), Source: domain.TxnSourceScanned}
	split := domain.Transaction{ID: "market", Amount: usd(30_00), Source: domain.TxnSourceImported, Splits: []domain.CategorySplit{
		{CategoryID: "pay", Amount: usd(10_00)}, {CategoryID: "shop", Amount: usd(20_00)}}}
	marked := domain.Transaction{ID: "marked", CategoryID: "shop", MoneyBack: true, Amount: usd(5_00), Source: domain.TxnSourceScanned}
	for name, tt := range map[string]struct {
		rows    []domain.Transaction
		reading accounts.DebtReading
		notice  kernel.Notice
	}{
		"nobody is asked": {[]domain.Transaction{whole}, accounts.DebtUndecided, kernel.Notice{Code: accounts.NoticeDebtUnfiled, Args: []any{"cinema", "Other income"}}},
		"as shown":        {[]domain.Transaction{split}, accounts.DebtAsShown, kernel.Notice{Code: accounts.NoticeDebtUnfiled, Args: []any{"market", "Other income"}}},
		"as typed":        {[]domain.Transaction{whole, split}, accounts.DebtAsTyped, kernel.Notice{Code: accounts.NoticeDebtUnfiled, Args: []any{"cinema", "Other income"}}},
		"several":         {[]domain.Transaction{whole, split, marked}, accounts.DebtAsShown, kernel.Notice{Code: accounts.NoticeDebtsUnfiled, Args: []any{2, "cinema"}}},
	} {
		t.Run(name, func(t *testing.T) {
			app, host := oldCard(t, tt.rows...)
			receipt, err := host.Accounts.RepairDebt(t.Context(), "card", accounts.DebtRepair{Copy: "copy", Reading: tt.reading})
			must(t, err)
			if len(receipt.Notices) != 1 || receipt.Notices[0].Code != tt.notice.Code || !slices.Equal(receipt.Notices[0].Args, tt.notice.Args) {
				t.Errorf("it says %+v, want %+v", receipt.Notices, tt.notice)
			}
			for _, was := range tt.rows {
				now := entryOf(t, app, was.ID)
				turned := tt.reading != accounts.DebtAsTyped || was.ID == "cinema"
				if (now.Amount.Amount < 0) != turned || turned && (now.CategoryID == "pay" || now.MoneyBack) {
					t.Errorf("%s: %+v", was.ID, now)
				}
				if len(now.Splits) == 2 && (now.Splits[0].CategoryID == "pay") == turned || len(now.Splits) == 2 && now.Splits[1].CategoryID != "shop" {
					t.Errorf("%s: %+v", was.ID, now.Splits)
				}
			}
			tiesOut(t, host)
		})
	}
}

// What took money out before the correction as well keeps the category it has: that is not what is corrected.
func TestAnOldCardKeepsWhatWasSpendingBefore(t *testing.T) {
	app, host := oldCard(t, domain.Transaction{ID: "typed", CategoryID: "pay", Amount: usd(-9_00), Source: domain.TxnSourceManual})
	receipt, err := host.Accounts.RepairDebt(t.Context(), "card", accounts.DebtRepair{Copy: "copy"})
	must(t, err)
	if got := entryOf(t, app, "typed"); got.CategoryID != "pay" || got.Amount != usd(-9_00) || len(receipt.Notices) != 0 {
		t.Errorf("%+v, it says %v", got, receipt.Notices)
	}
}

// storedTables returns everything that is stored but the history, by table.
func storedTables(t *testing.T, app *appstate.App) map[string]string {
	t.Helper()
	ds, err := app.Store().Snapshot()
	must(t, err)
	ds.AuditEntries = nil
	raw, err := json.Marshal(ds)
	must(t, err)
	var parts map[string]json.RawMessage
	must(t, json.Unmarshal(raw, &parts))
	out := make(map[string]string, len(parts))
	for name, part := range parts {
		out[name] = string(part)
	}
	return out
}

// Everything that somebody can link an entry with stays when the correction of its card turns the sign: an order of
// several payments, a refund, a trip, a bill, a goal and a payment of another debt. The months in the report of the
// correction are those of Reports, and the correction can be undone and put back exactly.
func TestTheCorrectionOfACardKeepsItsLinks(t *testing.T) {
	scanned := func(id string, amount int64) domain.Transaction {
		return domain.Transaction{ID: id, CategoryID: "shop", Amount: usd(amount), Source: domain.TxnSourceScanned}
	}
	app, host := oldCard(t, scanned("one", 20_00), scanned("two", 30_01), scanned("lamp", 120_00), scanned("lamp back", -30_00),
		scanned("hotel", 80_00), scanned("gym", 40_00), scanned("loan", 50_00), scanned("saved for", 60_00))
	must(t, app.PutAccount(domain.Account{ID: "loan", Name: "Loan", Currency: "USD", Class: domain.ClassLiability, Type: domain.TypeLoan,
		LiabilitySign: domain.LiabilityNegativeOwed, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, OpeningBalance: usd(-500_00)}))
	must(t, app.Store().PutEvent(domain.Event{ID: "trip", Name: "Trip", Start: today(), End: today()}))
	must(t, app.PutRecurring(domain.Recurring{ID: "gym", Label: "Gym", Amount: usd(-40_00), AccountID: "card", Cadence: domain.CadenceMonthly, NextDue: today().AddDate(0, 1, 0)}))
	must(t, app.Store().PutTxnLink(domain.TxnLink{ID: "order", Kind: domain.TxnLinkOrderGroup, TxnIDs: []string{"one", "two"}}))
	must(t, app.Store().PutTxnLink(domain.RefundLink("lamp", "lamp back", today())))
	must(t, app.Store().PutTxnLink(domain.TxnLink{ID: "in trip", Kind: domain.TxnLinkEventTxn, EventID: "trip", TxnIDs: []string{"hotel"}}))
	must(t, app.Store().PutTxnLink(domain.TxnLink{ID: "bill", Kind: domain.TxnLinkBillMatch, RecurringID: "gym", OccurrenceDate: today(), TxnIDs: []string{"gym"}}))
	must(t, app.Store().PutDebtPaymentLink(domain.DebtPaymentLink{ID: "paid", DebtAccountID: "loan", TransactionIDs: []string{"loan"}}))
	must(t, app.PutGoal(domain.Goal{ID: "goal", Name: "Sofa", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, TargetAmount: usd(500_00), CurrentAmount: usd(100_00)}))
	saved := entryOf(t, app, "saved for")
	saved.GoalID = "goal"
	must(t, app.Store().PutTransaction(saved))

	before := storedTables(t, app)
	shown := look(t, app)
	receipt, err := host.Accounts.RepairDebt(t.Context(), "card", accounts.DebtRepair{Copy: "copy"})
	must(t, err)
	after := storedTables(t, app)
	for name := range after {
		if before[name] != after[name] && !slices.Contains([]string{"accounts", "transactions", "balanceSnapshots"}, name) {
			t.Errorf("the correction changed %s\nwas %s\nis  %s", name, before[name], after[name])
		}
	}
	report, err := host.Accounts.DebtRepairs(t.Context(), accounts.DebtQuery{Scope: accounts.AllDebts})
	must(t, err)
	if got, want := look(t, app), shown.explain(t, report.Rows); !reflect.DeepEqual(got, want) {
		t.Errorf("after\n%+v\nwant what the report explains\n%+v", got, want)
	}
	if got := entryOf(t, app, "lamp back"); got.Amount != usd(30_00) {
		t.Errorf("the refund is %v", got.Amount)
	}
	tiesOut(t, host)

	undone, err := host.Kernel.Undo(t.Context(), receipt)
	must(t, err)
	if got := storedTables(t, app); !maps.Equal(got, before) {
		t.Error("the undo is not exact")
	}
	_, err = host.Kernel.Undo(t.Context(), undone)
	must(t, err)
	if got := storedTables(t, app); !maps.Equal(got, after) {
		t.Error("putting it back is not exact")
	}
}

// When a person says that what is linked as money back was a purchase, it is no refund any more. With the other
// answer it stays one. The report agrees with Reports both times, also when the other side is in another account.
func TestARefundThatWasAPurchase(t *testing.T) {
	for _, account := range []string{"card", "bank"} {
		for reading, links := range map[accounts.DebtReading]int{accounts.DebtAsShown: 0, accounts.DebtAsTyped: 1} {
			t.Run(account+" "+string(reading), func(t *testing.T) {
				app, host := oldCard(t, domain.Transaction{ID: "buy", CategoryID: "shop", Amount: usd(-80_00), Source: domain.TxnSourceManual},
					domain.Transaction{ID: "back", CategoryID: "pay", Amount: usd(30_00), Source: domain.TxnSourceManual})
				must(t, app.PutAccount(domain.Account{ID: "bank", Name: "Bank", Currency: "USD", Class: domain.ClassAsset, Type: domain.TypeChecking,
					OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, OpeningBalance: usd(500_00)}))
				buy := entryOf(t, app, "buy")
				buy.AccountID, buy.Date = account, today().AddDate(0, -1, 0)
				must(t, app.PutTransaction(buy))
				refs, err := host.Transactions.Refs(t.Context(), []string{"back"})
				must(t, err)
				_, err = host.Transactions.Link(t.Context(), transactions.Link{Transaction: refs[0], Kind: transactions.LinkRefund, RecordID: "buy"})
				must(t, err)

				found, err := host.Accounts.DebtRepairs(t.Context(), accounts.DebtQuery{Scope: accounts.OpenDebts})
				must(t, err)
				if row := found.Rows[0]; row.State != accounts.DebtAsks || row.Shown == nil || row.Typed == nil {
					t.Fatalf("%+v", row)
				}
				_, err = host.Accounts.RepairDebt(t.Context(), "card", accounts.DebtRepair{Copy: "copy", Reading: reading})
				must(t, err)
				if got := app.TxnLinks(); len(got) != links {
					t.Errorf("%d links: %+v", len(got), got)
				}
				earned, spent := int64(0), int64(0)
				for _, month := range look(t, app).months {
					earned, spent = earned+month[0], spent+month[1]
				}
				if want := map[accounts.DebtReading]int64{accounts.DebtAsShown: 110_00, accounts.DebtAsTyped: 50_00}[reading]; spent != want || earned != 0 {
					t.Errorf("spent %d and earned %d, want %d and nothing", spent, earned, want)
				}
				tiesOut(t, host)
			})
		}
	}
}

// Whatever is on an old card: when the page says that it is ready, or offers an answer, the correction goes
// through. No spending is left under income that was not there before, the books tie out, the report explains every
// difference, and Undo and Redo are exact.
func TestRandomOldCards(t *testing.T) {
	t.Parallel()
	for seed := range uint64(120) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) { randomOldCard(t, rand.New(rand.NewPCG(seed, 6))) })
	}
}

func randomOldCard(t *testing.T, rnd *rand.Rand) {
	app, host := oldCard(t)
	pick := func(of ...string) string { return of[rnd.IntN(len(of))] }
	var rows []domain.Transaction
	for i := range 4 + rnd.IntN(8) {
		row := domain.Transaction{ID: fmt.Sprint("t", i), Desc: fmt.Sprint("Entry ", i), AccountID: "card", CategoryID: pick("", "shop", "pay"), Date: today().AddDate(0, 0, -rnd.IntN(70)),
			Amount: usd(int64(rnd.IntN(9000)+1) * int64(1-2*rnd.IntN(2))), Cleared: rnd.IntN(4) == 0, ExcludeFromReports: rnd.IntN(12) == 0,
			Source: []domain.TxnSource{domain.TxnSourceManual, domain.TxnSourceScanned, domain.TxnSourceImported, ""}[rnd.IntN(4)]}
		if rnd.IntN(3) == 0 {
			part := row.Amount.Amount / 3
			row.CategoryID = ""
			row.Splits = []domain.CategorySplit{{CategoryID: pick("shop", "pay"), Amount: usd(part)}, {CategoryID: pick("", "pay"), Amount: usd(row.Amount.Amount - part)}}
		}
		if row.MoneyBack = row.Amount.IsPositive() && row.CategoryID == "shop" && rnd.IntN(3) == 0; row.Amount.IsNegative() && row.CategoryID == "pay" && rnd.IntN(3) > 0 {
			row.CategoryID = "shop"
		}
		must(t, app.PutTransaction(row))
		rows = append(rows, row)
	}
	must(t, app.Store().PutTxnLink(domain.TxnLink{ID: "order", Kind: domain.TxnLinkOrderGroup, TxnIDs: []string{"t0", "t1"}}))
	if rows[2].Amount.IsNegative() != rows[3].Amount.IsNegative() {
		must(t, app.Store().PutTxnLink(domain.RefundLink("t2", "t3", today())))
	}
	found, err := host.Accounts.DebtRepairs(t.Context(), accounts.DebtQuery{Scope: accounts.OpenDebts})
	must(t, err)
	row := found.Rows[0]
	answers := []accounts.DebtReading{accounts.DebtUndecided}
	if row.State == accounts.DebtAsks {
		answers = nil
		for reading, balance := range map[accounts.DebtReading]*money.Money{accounts.DebtAsShown: row.Shown, accounts.DebtAsTyped: row.Typed} {
			if balance != nil {
				answers = append(answers, reading)
			}
		}
	}
	for _, reading := range answers {
		before, shown := storedTables(t, app), look(t, app)
		receipt, err := host.Accounts.RepairDebt(t.Context(), "card", accounts.DebtRepair{Copy: "copy", Reading: reading})
		if err != nil {
			t.Fatalf("%q was offered and is refused: %v", reading, err)
		}
		after := storedTables(t, app)
		report, err := host.Accounts.DebtRepairs(t.Context(), accounts.DebtQuery{Scope: accounts.AllDebts})
		must(t, err)
		if want := shown.explain(t, report.Rows); len(app.TxnLinks()) == strings.Count(before["txnLinks"], `"kind"`) && !reflect.DeepEqual(look(t, app), want) {
			t.Errorf("%q: after\n%+v\nwant what the report explains\n%+v", reading, look(t, app), want)
		}
		for _, was := range rows {
			now := entryOf(t, app, was.ID)
			if was.Amount.IsPositive() && now.Amount.IsNegative() && (now.CategoryID == "pay" || now.MoneyBack ||
				slices.ContainsFunc(now.Splits, func(line domain.CategorySplit) bool { return line.CategoryID == "pay" })) {
				t.Errorf("%q: spending under income: %+v", reading, now)
			}
		}
		if !slices.ContainsFunc(app.TxnLinks(), func(link domain.TxnLink) bool { return link.ID == "order" && len(link.TxnIDs) == 2 }) {
			t.Errorf("%q: the order is gone: %+v", reading, app.TxnLinks())
		}
		for _, back := range []map[string]string{before, after, before} { // the last one is for the other answer
			if receipt, err = host.Kernel.Undo(t.Context(), receipt); err != nil {
				t.Fatalf("%q: %v", reading, err)
			}
			if !maps.Equal(storedTables(t, app), back) {
				t.Errorf("%q: an Undo or a Redo is not exact", reading)
			}
		}
	}
}
