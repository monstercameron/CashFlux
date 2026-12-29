// SPDX-License-Identifier: MIT

package accounts_test

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

// oldCard is a household with a bank account and a card that owes 1,000.00 and stores it as positive.
func oldCard(t *testing.T, rows ...domain.Transaction) (*kerneltest.Fixture, accounts.API) {
	t.Helper()
	f := kerneltest.New(t, func(c *kernel.Config) { c.Reactions, c.Invariants = accounts.Reactions(), accounts.Invariants() })
	f.Clock.Set(day(31).Add(12 * time.Hour)) // after every entry
	card := debt("card", "Old card", domain.TypeCreditCard, domain.LiabilityPositiveOwed)
	card.OpeningBalance = usd(1000_00)
	bank := domain.Account{ID: "bank", Name: "Bank", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: usd(5000_00)}
	euros := bank
	euros.ID, euros.Currency, euros.OpeningBalance = "euros", "EUR", money.New(5000_00, "EUR")
	second := debt("card2", "Second card", domain.TypeCreditCard, domain.LiabilityNegativeOwed)
	kerneltest.Seed(t, f, kernel.Accounts, card, second, bank, euros)
	kerneltest.Seed(t, f, kernel.Transactions, rows...)
	setRates(t, f, map[string]float64{"EUR": 2})
	return f, accounts.New(f.Kernel)
}

// expense is an entry as the form makes it when nobody changes "Expense".
func expense(id string, on int, minor int64, change ...func(*domain.Transaction)) domain.Transaction {
	t := domain.Transaction{ID: id, AccountID: "card", Date: day(on), Desc: "Shop", Amount: usd(-minor), Source: domain.TxnSourceManual}
	for _, c := range change {
		c(&t)
	}
	return t
}

func onAccount(id string) func(*domain.Transaction) {
	return func(t *domain.Transaction) { t.AccountID = id }
}

// A payment of 200.00 typed as an expense had lowered the debt, which was right. Taking it for a
// purchase would raise the debt by 400.00.
func TestAPaymentTypedAsAnExpenseIsAskedAbout(t *testing.T) {
	bank := onAccount("bank")
	category := domain.Category{ID: "debts", Name: "Debt payments", Kind: domain.KindExpense}
	for name, tt := range map[string]struct {
		pay    func(*domain.Transaction)
		others []domain.Transaction
		seed   func(*testing.T, *kerneltest.Fixture)
		asks   bool
	}{
		"nothing speaks for a payment": {},
		"a bill on the card":           {pay: func(t *domain.Transaction) { t.Source = domain.TxnSourceRecurring }},
		"somebody linked it": {asks: true, seed: func(t *testing.T, f *kerneltest.Fixture) {
			kerneltest.Seed(t, f, kernel.DebtPayments, domain.DebtPaymentLink{ID: "l", DebtAccountID: "card", TransactionIDs: []string{"pay"}, Currency: "USD"})
		}},
		"the payee has a rule": {asks: true, pay: func(t *domain.Transaction) { t.Payee = "Big  Bank" }, seed: func(t *testing.T, f *kerneltest.Fixture) {
			kerneltest.Seed(t, f, kernel.DebtPayeeRules, domain.DebtPayeeRule{ID: "r", Payee: "big bank", DebtAccountID: "card"})
		}},
		"the rule is about another debt": {pay: func(t *domain.Transaction) { t.Payee = "Big Bank" }, seed: func(t *testing.T, f *kerneltest.Fixture) {
			kerneltest.Seed(t, f, kernel.DebtPayeeRules, domain.DebtPayeeRule{ID: "r", Payee: "big bank", DebtAccountID: "loan"})
		}},
		"the bank lost the same amount five days before": {asks: true, others: []domain.Transaction{expense("out", 5, 200_00, bank)}},
		"or five days after":                             {asks: true, others: []domain.Transaction{expense("out", 15, 200_00, bank)}},
		"six days are too far":                           {others: []domain.Transaction{expense("out", 4, 200_00, bank), expense("late", 16, 200_00, bank)}},
		"another card had a purchase of that size":       {others: []domain.Transaction{expense("other", 9, 200_00, onAccount("card2"))}},
		"another amount":                                 {others: []domain.Transaction{expense("out", 9, 200_01, bank)}},
		"a due card payment": {asks: true, pay: func(t *domain.Transaction) { t.Source = domain.TxnSourceRecurring },
			others: []domain.Transaction{expense("out", 10, 200_00, bank)}},
		"the bank's money went to another account": {others: []domain.Transaction{
			expense("out", 9, 200_00, bank, func(t *domain.Transaction) { t.TransferAccountID, t.TransferGroupID = "euros", "g" }),
			{ID: "in", AccountID: "euros", Date: day(9), Desc: "In", Amount: money.New(100_00, "EUR"), TransferAccountID: "bank", TransferGroupID: "g"}}},
		"the bank names this card and nothing arrived": {asks: true, others: []domain.Transaction{
			expense("out", 9, 200_00, bank, func(t *domain.Transaction) { t.TransferAccountID = "card" })}},
		"the converted amount left, at the bank's own rate": {asks: true, others: []domain.Transaction{
			expense("out", 9, 0, onAccount("euros"), func(t *domain.Transaction) { t.Amount = money.New(-102_00, "EUR") })}},
		"no rate for the other currency": {others: []domain.Transaction{
			expense("out", 9, 0, onAccount("euros"), func(t *domain.Transaction) { t.Amount = money.New(-200_00, "XTS") })}, seed: func(_ *testing.T, f *kerneltest.Fixture) {
			f.Broken("the entry has a currency without a rate", integrity.CheckCurrencyMismatch)
		}},
		"its category is for payments": {asks: true, pay: func(t *domain.Transaction) { t.CategoryID = "debts" }},
		"so is that of a part": {asks: true, pay: func(t *domain.Transaction) {
			t.Splits = []domain.CategorySplit{{CategoryID: "debts", Amount: usd(-150_00)}, {Amount: usd(-50_00)}}
		}},
		"its words say so":              {asks: true, pay: func(t *domain.Transaction) { t.Desc = "Payment, thank you" }},
		"also when left out of reports": {asks: true, pay: func(t *domain.Transaction) { t.Desc, t.ExcludeFromReports = "Transfer to card", true }},
	} {
		t.Run(name, func(t *testing.T) {
			f, api := oldCard(t, append(tt.others, expense("pay", 10, 200_00, func(t *domain.Transaction) {
				if tt.pay != nil {
					tt.pay(t)
				}
			}), expense("shop", 20, 50_00))...)
			kerneltest.Seed(t, f, kernel.Categories, category)
			if tt.seed != nil {
				tt.seed(t, f)
			}
			row := repairs(t, api)["card"]
			if row.Before != usd(-750_00) {
				t.Fatalf("the card shows %v", row.Before)
			}
			if !tt.asks {
				if row.State != accounts.DebtReady || row.After != usd(-1250_00) {
					t.Fatalf("a purchase was not taken for one: %+v", row)
				}
				return
			}
			if row.State != accounts.DebtAsks || len(row.Open) != 1 || row.Open[0].ID != "pay" {
				t.Fatalf("not asked: %+v", row)
			}
			// The purchase of 50.00 raises the debt with either answer, by the 100.00 it was wrong.
			if *row.Shown != usd(-850_00) || *row.Typed != usd(-1250_00) {
				t.Errorf("as shown %v, as typed %v", row.Shown, row.Typed)
			}
			if _, err := api.RepairDebt(t.Context(), "card", accounts.DebtRepair{Copy: "c", Reading: accounts.DebtAsShown, Expected: row.Shown}); err != nil {
				t.Fatal(err)
			}
			if got := record(t, f, kernel.Transactions, "pay").Amount; got != usd(200_00) {
				t.Errorf("the payment is %v", got)
			}
		})
	}
}

// While other devices were not heard, a debt with an expense waits, says why, and can be decided by a
// person. The other debts are converted.
func TestADebtThatWaitsForOtherDevices(t *testing.T) {
	find := func(t *testing.T, api accounts.API, unsynced bool) []accounts.DebtRepairRow {
		t.Helper()
		found, err := api.DebtRepairs(t.Context(), accounts.DebtQuery{Scope: accounts.OpenDebts, Unsynced: unsynced})
		if err != nil {
			t.Fatal(err)
		}
		return found.Rows
	}
	household := func(t *testing.T, rows ...domain.Transaction) (*kerneltest.Fixture, accounts.API) {
		t.Helper()
		f, api := oldCard(t, append(rows, expense("shop", 20, 50_00))...)
		loan := debt("loan", "A loan", domain.TypeLoan, domain.LiabilityPositiveOwed)
		loan.OpeningBalance = usd(500_00)
		kerneltest.Seed(t, f, kernel.Accounts, loan)
		return f, api
	}
	f, api := household(t)
	rows := find(t, api, true)
	if len(rows) != 2 || rows[0].AccountID != "card" || rows[1].State != accounts.DebtReady {
		t.Fatalf("%+v", rows)
	}
	row := rows[0]
	if row.State != accounts.DebtWaits || row.Question != accounts.ProblemDebtUnsynced || row.Shown != nil || *row.Typed != usd(-1050_00) ||
		row.Before != usd(-950_00) || row.After != row.Before || row.Open != nil || len(row.Alone) != 1 || row.Alone[0].ID != "shop" {
		t.Errorf("%+v", row)
	}
	if _, err := api.RepairDebt(t.Context(), "card", accounts.DebtRepair{Copy: "c", Unsynced: true}); !slices.Equal(problemCodes(t, err), []string{"reading=" + accounts.ProblemDebtUnsynced}) {
		t.Errorf("without an answer: %v", err)
	}
	if _, err := api.RepairDebt(t.Context(), "loan", accounts.DebtRepair{Copy: "c", Unsynced: true}); err != nil {
		t.Errorf("the loan has nothing to wait for: %v", err)
	}
	if rows := find(t, api, false); len(rows) != 1 || rows[0].State != accounts.DebtReady || rows[0].After != usd(-1050_00) || rows[0].Alone != nil {
		t.Errorf("after the sync: %+v", rows)
	}
	if _, err := api.RepairDebt(t.Context(), "card", accounts.DebtRepair{Copy: "c", Reading: accounts.DebtAsTyped, Expected: row.Typed, Unsynced: true}); err != nil {
		t.Fatal(err)
	}
	if done := repairs(t, api)["card"]; done.State != accounts.DebtDone || done.Chosen != 1 || done.After != usd(-1050_00) {
		t.Errorf("%+v", done)
	}
	if got := record(t, f, kernel.Transactions, "shop"); got.Amount != usd(-50_00) || !got.DebtMark.Chosen {
		t.Errorf("%+v", got)
	}

	// A question that is there anyway is asked right away. It names the expense that would have waited.
	_, api = household(t, expense("pay", 10, 200_00, func(t *domain.Transaction) { t.Desc = "Payment, thank you" }))
	if row := find(t, api, true)[0]; row.State != accounts.DebtAsks || row.Question != accounts.ProblemDebtUnclear || len(row.Open) != 1 || len(row.Alone) != 1 ||
		*row.Shown != usd(-850_00) || *row.Typed != usd(-1250_00) {
		t.Errorf("%+v", row)
	}

	// Waiting does not help when every purchase would open a statement that agreed.
	_, api = household(t, expense("ticked", 4, 7_00, func(t *domain.Transaction) { t.Cleared = true }),
		domain.Transaction{ID: "set", AccountID: "card", Date: day(5), Desc: "Set", Amount: usd(3_00), BalanceCheckpointAt: day(5)},
		domain.Transaction{ID: "reconcile-adjust-1", AccountID: "card", Date: day(6), Desc: "Adjusted", Amount: usd(2_00), Cleared: true})
	if row := find(t, api, true)[0]; row.State != accounts.DebtAsks || row.Question != accounts.ProblemDebtChecked || row.Shown == nil || row.Typed != nil {
		t.Errorf("%+v", row)
	}
}

// The other side of a payment comes in after the expense was read as a purchase. The question shows
// both balances, and the report says in the end what came out.
func TestTheOtherSideAfterTheConversion(t *testing.T) {
	for reading, want := range map[accounts.DebtReading]int64{accounts.DebtAsShown: -800_00, accounts.DebtAsTyped: -1200_00} {
		f, api := oldCard(t, expense("pay", 10, 200_00))
		if _, err := api.RepairDebt(t.Context(), "card", accounts.DebtRepair{Copy: "c"}); err != nil {
			t.Fatal(err)
		}
		kerneltest.Seed(t, f, kernel.Transactions, expense("out", 12, 200_00, onAccount("bank")))
		row := repairs(t, api)["card"]
		if row.State != accounts.DebtAsks || row.Before != usd(-1200_00) || row.After != row.Before || *row.Shown != usd(-800_00) || *row.Typed != usd(-1200_00) ||
			len(row.Open) != 1 || row.Open[0].ID != "pay" || row.Entries != 0 {
			t.Fatalf("%+v", row)
		}
		if _, err := api.RepairDebt(t.Context(), "card", accounts.DebtRepair{Copy: "c", Reading: reading}); err != nil {
			t.Fatal(err)
		}
		row = repairs(t, api)["card"]
		if row.State != accounts.DebtDone || row.Before != usd(-800_00) || row.After != usd(want) || row.Chosen != 1 {
			t.Errorf("%s: %+v", reading, row)
		}
		if now, err := api.Balance(t.Context(), "card"); err != nil || now.Now != usd(want) {
			t.Errorf("%s: the account reads %v, %v", reading, now.Now, err)
		}
	}
}

// A debt with an entry in another currency is left alone, and the others are not.
func TestAnEntryInAnotherCurrency(t *testing.T) {
	euro := expense("euro", 3, 0, func(t *domain.Transaction) { t.Amount = money.New(-7_00, "EUR") })
	f, api := oldCard(t, euro)
	f.Broken("a debt with such an entry is what this is about", integrity.CheckCurrencyMismatch)
	loan := debt("loan", "Loan", domain.TypeLoan, domain.LiabilityPositiveOwed)
	loan.OpeningBalance = usd(500_00)
	kerneltest.Seed(t, f, kernel.Accounts, loan)
	rows := repairs(t, api)
	if card := rows["card"]; card.State != accounts.DebtAsks || card.Question != accounts.ProblemDebtCurrency || card.Shown != nil || card.Typed != nil {
		t.Errorf("the card: %+v", card)
	}
	if rows["loan"].State != accounts.DebtReady {
		t.Errorf("the loan: %+v", rows["loan"])
	}
	for _, reading := range []accounts.DebtReading{accounts.DebtUndecided, accounts.DebtAsShown, accounts.DebtAsTyped} {
		if _, err := api.RepairDebt(t.Context(), "card", accounts.DebtRepair{Copy: "c", Reading: reading}); !slices.Equal(problemCodes(t, err), []string{"reading=" + accounts.ProblemDebtCurrency}) {
			t.Errorf("%q: %v", reading, err)
		}
	}

	// One that comes after the conversion changes nothing about the report.
	if _, err := api.RepairDebt(t.Context(), "loan", accounts.DebtRepair{Copy: "c"}); err != nil {
		t.Fatal(err)
	}
	euro.ID, euro.AccountID, euro.DebtMark = "later", "loan", &domain.DebtMark{ID: "later", Read: domain.DebtNew}
	kerneltest.Seed(t, f, kernel.Transactions, euro)
	if row := repairs(t, api)["loan"]; row.State != accounts.DebtDone || row.After != usd(-500_00) {
		t.Errorf("a debt that is done: %+v", row)
	}
}

// Without a rate nothing can be compared, and nothing fails.
func TestDebtsWithoutRates(t *testing.T) {
	f, api := oldCard(t, expense("shop", 3, 5_00), expense("out", 3, 0, onAccount("euros"), func(t *domain.Transaction) { t.Amount = money.New(-2_50, "EUR") }))
	setRates(t, f, nil)
	if row := repairs(t, api)["card"]; row.State != accounts.DebtReady {
		t.Errorf("%+v", row)
	}
}

func move(t *testing.T, f *kerneltest.Fixture, id, to string) error {
	t.Helper()
	_, err := f.Kernel.Do(t.Context(), kernel.Command{Name: "test.move", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		row, err := kernel.Require(tx, kernel.Transactions, id)
		if err != nil {
			return err
		}
		row.AccountID = to
		return kernel.Put(tx, kernel.Transactions, row)
	}})
	return err
}

// Nobody knows yet what the amount of an entry means on a debt that waits, so it stays there. Between
// debts that are converted an entry takes its amount along, and no correction reaches after it.
func TestMovingEntriesBetweenDebts(t *testing.T) {
	f, api := oldCard(t, expense("unclear", 3, 7_00, func(t *domain.Transaction) { t.Source = "" }),
		expense("shop", 3, 20_00, onAccount("done")),
		domain.Transaction{ID: "set", AccountID: "other", Date: day(9), Desc: "Set", Amount: usd(1_00), BalanceCheckpointAt: day(9), Source: domain.TxnSourceManual})
	for _, id := range []string{"done", "other"} {
		account := debt(id, id, domain.TypeCreditCard, domain.LiabilityPositiveOwed)
		account.OpeningBalance = usd(100_00)
		kerneltest.Seed(t, f, kernel.Accounts, account)
		if _, err := api.RepairDebt(t.Context(), id, accounts.DebtRepair{Copy: "c"}); err != nil {
			t.Fatal(err)
		}
	}
	for _, to := range []string{"done", "bank"} {
		if err := move(t, f, "unclear", to); !slices.Equal(problemCodes(t, err), []string{"accountId=" + accounts.ProblemDebtMove}) {
			t.Errorf("to %s: %v", to, err)
		}
	}
	if err := move(t, f, "shop", "other"); err != nil {
		t.Fatal(err)
	}
	if row := record(t, f, kernel.Transactions, "shop"); row.Amount != usd(-20_00) || row.DebtMark.Read != domain.DebtNew || row.DebtMark.CoveredBy != "" {
		t.Errorf("moved: %+v, %+v", row, row.DebtMark)
	}
	for id, state := range map[string]accounts.DebtState{"done": accounts.DebtDone, "other": accounts.DebtDone, "card": accounts.DebtAsks} {
		if row := repairs(t, api)[id]; row.State != state {
			t.Errorf("%s: %+v", id, row)
		}
	}
}

// The conversion leaves every agreement with a statement as it is, whichever entries it changes. Where
// it cannot, it stops.
func TestAgreementsWithStatementsStay(t *testing.T) {
	at := func(d int) time.Time { return day(d).Add(20 * time.Hour) }
	ticked := func(on int) func(*domain.Transaction) {
		return func(t *domain.Transaction) { *t = t.MarkCleared(true, at(on)) }
	}
	read := func(t *domain.Transaction) { t.Source = domain.TxnSourceScanned }
	for name, tt := range map[string]struct {
		rows     []domain.Transaction
		stated   int64
		accepted int64
		refused  bool
	}{
		"a match with an entry ticked after it": {stated: -1030_00, rows: []domain.Transaction{
			expense("cinema", 3, -30_00, read, ticked(10)), expense("shop", 4, 50_00, ticked(25))}},
		"a match with a typed purchase in it": {stated: -950_00, rows: []domain.Transaction{expense("shop", 4, 50_00, ticked(10))}},
		"an accepted difference": {stated: -1000_00, accepted: 30_00, rows: []domain.Transaction{
			expense("cinema", 3, -30_00, read, ticked(10))}},
		"an accepted difference with a typed purchase in it": {stated: -1000_00, accepted: -50_00, refused: true, rows: []domain.Transaction{
			expense("shop", 4, 50_00, ticked(10))}},
	} {
		t.Run(name, func(t *testing.T) {
			f, api := oldCard(t, tt.rows...)
			card := record(t, f, kernel.Accounts, "card")
			card.Reconciliations = []domain.Reconciliation{{StatementDate: day(15), StatementBalance: usd(tt.stated), DifferenceMinor: tt.accepted, Forced: tt.accepted != 0, At: at(16)}}
			kerneltest.Seed(t, f, kernel.Accounts, card)
			reading := accounts.DebtUndecided
			if tt.refused {
				for _, reading := range []accounts.DebtReading{accounts.DebtUndecided, accounts.DebtAsTyped} {
					if _, err := api.RepairDebt(t.Context(), "card", accounts.DebtRepair{Copy: "c", Reading: reading}); !slices.Equal(problemCodes(t, err), []string{"reading=" + accounts.ProblemDebtChecked}) {
						t.Fatalf("%q: %v", reading, err)
					}
				}
				reading = accounts.DebtAsShown
			}
			receipt, err := api.RepairDebt(t.Context(), "card", accounts.DebtRepair{Copy: "c", Reading: reading})
			if err != nil {
				t.Fatal(err)
			}
			for _, notice := range receipt.Notices {
				t.Errorf("a notice: %+v", notice)
			}
			after := record(t, f, kernel.Accounts, "card")
			if after.DebtRepair == nil || fmt.Sprint(after.Reconciliations) != fmt.Sprint(card.Reconciliations) {
				t.Errorf("the statements were %+v and are %+v", card.Reconciliations, after.Reconciliations)
			}
			// The match goes on being watched: a purchase that belongs to it opens it.
			if _, err := f.Kernel.Do(t.Context(), kernel.Command{Name: "test.remove", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
				_, err := kernel.Delete(tx, kernel.Transactions, tt.rows[0].ID)
				return err
			}}); err != nil {
				t.Fatal(err)
			}
			if len(record(t, f, kernel.Accounts, "card").Reconciliations) != 0 {
				t.Error("a match without one of its entries still holds")
			}
		})
	}
}

// A purchase of 100.00 is dated ahead. The question names the balance that the account shows, and what the
// answers make of that. Saving still checks every entry, so one that comes in with a later day is not missed.
func TestTheQuestionShowsTheBalanceOfToday(t *testing.T) {
	f, api := oldCard(t, expense("pay", 10, 200_00, func(t *domain.Transaction) { t.Desc = "Payment, thank you" }), expense("shop", 12, 5_00),
		expense("ahead", 25, 100_00))
	f.Clock.Set(day(20).Add(12 * time.Hour))
	shows, err := api.Balance(t.Context(), "card")
	if err != nil {
		t.Fatal(err)
	}
	row := repairs(t, api)["card"]
	if shows.Now != usd(-795_00) || row.Before != shows.Now || row.After != shows.Now || *row.Shown != usd(-805_00) || *row.Typed != usd(-1205_00) {
		t.Errorf("the account shows %v, and the question %v with %v or %v", shows.Now, row.Before, row.Shown, row.Typed)
	}
	if *row.Full.Shown != usd(-905_00) || *row.Full.Typed != usd(-1305_00) {
		t.Errorf("with the later purchase it is %v or %v", row.Full.Shown, row.Full.Typed)
	}
	repair := accounts.DebtRepair{Copy: "c", Reading: accounts.DebtAsTyped, Expected: row.Full.Typed}
	kerneltest.Seed(t, f, kernel.Transactions, expense("other device", 28, 1_00))
	if _, err := api.RepairDebt(t.Context(), "card", repair); !errors.Is(err, kernel.ErrConflict) {
		t.Fatalf("an entry of a later day came in, and it says %v", err)
	}
	row = repairs(t, api)["card"]
	repair.Expected = row.Full.Typed
	if _, err := api.RepairDebt(t.Context(), "card", repair); err != nil {
		t.Fatal(err)
	}
	if shows, err = api.Balance(t.Context(), "card"); err != nil || shows.Now != *row.Typed {
		t.Errorf("the account shows %v, %v; the answer promised %v", shows.Now, err, row.Typed)
	}
}

// Money back for a purchase is taken off the purchase, in its month and also when one of the two is in
// another account. The report had counted it as income.
func TestTheReportTakesRefundsOffTheirPurchases(t *testing.T) {
	scanned := func(t *domain.Transaction) { t.Source = domain.TxnSourceScanned }
	next := func(t *domain.Transaction) { t.Date = t.Date.AddDate(0, 1, 0) }
	pair := func(purchase, refund string) domain.TxnLink {
		return domain.TxnLink{ID: purchase + refund, Kind: domain.TxnLinkRefundPair, TxnIDs: []string{purchase, refund}}
	}
	month := func(on time.Time, spentBefore, spentAfter, earnedBefore, earnedAfter int64) accounts.DebtRepairMonth {
		return accounts.DebtRepairMonth{Month: on, SpentBefore: usd(spentBefore), SpentAfter: usd(spentAfter),
			EarnedBefore: usd(earnedBefore), EarnedAfter: usd(earnedAfter)}
	}
	cinema := expense("cinema", 3, -12_00, scanned) // was counted as income
	for name, c := range map[string]struct {
		rows  []domain.Transaction
		links []domain.TxnLink
		want  []accounts.DebtRepairMonth
	}{
		"both on the card": {
			[]domain.Transaction{cinema, expense("shop", 2, 50_00), expense("back", 9, -20_00)}, []domain.TxnLink{pair("shop", "back")},
			[]accounts.DebtRepairMonth{month(day(1), 30_00, 42_00, 12_00, 0)}},
		"not linked": {
			[]domain.Transaction{cinema, expense("shop", 2, 50_00), expense("back", 9, -20_00)}, nil,
			[]accounts.DebtRepairMonth{month(day(1), 50_00, 62_00, 32_00, 20_00)}},
		"both read from a statement": {
			[]domain.Transaction{expense("shop", 2, -50_00, scanned), expense("back", 9, 20_00, scanned, next)}, []domain.TxnLink{pair("shop", "back")},
			[]accounts.DebtRepairMonth{month(day(1), 0, 30_00, 50_00, 0), month(day(1).AddDate(0, 1, 0), 20_00, 0, 0, 0)}},
		"money back that turns out to be a purchase": {
			[]domain.Transaction{expense("shop", 2, 50_00, onAccount("bank")), expense("back", 9, -20_00, scanned)}, []domain.TxnLink{pair("shop", "back")},
			[]accounts.DebtRepairMonth{month(day(1), 30_00, 70_00, 0, 0)}},
		"the purchase from the bank": {
			[]domain.Transaction{expense("shop", 2, 50_00, onAccount("bank")), expense("other", 4, 7_00, onAccount("bank")),
				expense("back", 9, 20_00, scanned, next)}, []domain.TxnLink{pair("shop", "back")},
			[]accounts.DebtRepairMonth{month(day(1), 50_00, 30_00, 0, 0), month(day(1).AddDate(0, 1, 0), 20_00, 0, 0, 0)}},
	} {
		t.Run(name, func(t *testing.T) {
			f, api := oldCard(t, c.rows...)
			f.Clock.Set(day(31).AddDate(0, 2, 0))
			kerneltest.Seed(t, f, kernel.TxnLinks, c.links...)
			row := repairs(t, api)["card"]
			// A refund typed by hand can be a purchase with the wrong sign, so that one is asked about.
			if asks := row.State == accounts.DebtAsks; !asks && !reflect.DeepEqual(row.Months, c.want) {
				t.Fatalf("before: %s %+v\nwant %+v", row.State, row.Months, c.want)
			}
			if _, err := api.RepairDebt(t.Context(), "card", accounts.DebtRepair{Copy: "c", Reading: accounts.DebtAsTyped}); err != nil {
				t.Fatal(err)
			}
			if row = repairs(t, api)["card"]; row.State != accounts.DebtDone || !reflect.DeepEqual(row.Months, c.want) {
				t.Errorf("after: %s %+v\nwant %+v", row.State, row.Months, c.want)
			}
		})
	}
}
