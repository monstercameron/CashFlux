// SPDX-License-Identifier: MIT

package loans_test

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/loans"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/reviewqueue"
)

func usd(amount int64) money.Money { return money.New(amount, "USD") }

func on(month time.Month, day int) time.Time {
	return time.Date(2026, month, day, 0, 0, 0, 0, time.UTC)
}

func ptr[T any](v T) *T { return &v }

// carLoan is the loan of #561: $16,200.00 at 7.4%, $620.00 a month.
func carLoan() domain.Account {
	return domain.Account{ID: "car", Name: "Car loan", Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD",
		OpeningBalance: usd(-16200_00), InterestRateAPR: ptr(7.4), MinPayment: usd(620_00), DueDayOfMonth: 5}
}

func household(t *testing.T, accounts ...domain.Account) *kerneltest.Fixture {
	t.Helper()
	f := kerneltest.New(t, func(cfg *kernel.Config) { cfg.Reactions = loans.Reactions() })
	f.Clock.Set(time.Date(2026, 6, 20, 12, 0, 0, 0, time.UTC))
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "checking", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: usd(90000_00)})
	kerneltest.Seed(t, f, kernel.Accounts, accounts...)
	return f
}

// pays are the two rows of a transfer into a debt.
func pays(id, to string, day time.Time, amount int64) []domain.Transaction {
	return []domain.Transaction{
		{ID: id + "-out", AccountID: "checking", Date: day, Desc: "Payment", Amount: usd(-amount), TransferAccountID: to, TransferGroupID: id},
		{ID: id, AccountID: to, Date: day, Desc: "Payment", Amount: usd(amount), TransferAccountID: "checking", TransferGroupID: id},
	}
}

func change(t *testing.T, f *kerneltest.Fixture, put []domain.Transaction, remove ...string) kernel.Receipt {
	t.Helper()
	receipt, err := f.Do(t.Context(), kernel.Command{Name: "test.change", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		for _, row := range put {
			if err := kernel.Put(tx, kernel.Transactions, row); err != nil {
				return err
			}
		}
		for _, id := range remove {
			if _, err := kernel.Delete(tx, kernel.Transactions, id); err != nil {
				return err
			}
		}
		return nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	return receipt
}

// extras are the entries on a loan that are no payments, by id.
func extras(t *testing.T, f *kerneltest.Fixture, loan string) map[string]int64 {
	t.Helper()
	out := map[string]int64{}
	for _, row := range kerneltest.All(t, f, kernel.Transactions) {
		if row.AccountID == loan && !row.IsTransfer() {
			out[row.ID] = row.Amount.Amount
		}
	}
	return out
}

func expect(t *testing.T, f *kerneltest.Fixture, why string, want map[string]int64) {
	t.Helper()
	if got := extras(t, f, "car"); !reflect.DeepEqual(got, want) {
		t.Errorf("%s: %v, want %v", why, got, want)
	}
}

const may, june = "loan-interest-car-2026-05", "loan-interest-car-2026-06"

func TestAPaymentBooksItsInterest(t *testing.T) {
	f := household(t, carLoan())
	receipt := change(t, f, pays("p1", "car", on(5, 5), 620_00))
	expect(t, f, "first payment", map[string]int64{may: -99_90})
	if len(receipt.Notices) != 1 || receipt.Notices[0].Code != loans.NoticeInterest || !reflect.DeepEqual(receipt.Notices[0].Args, []any{"Car loan", usd(99_90)}) {
		t.Errorf("notices %+v", receipt.Notices)
	}
	// The lender says $15,679.90 now, and a month's interest on that is $96.69.
	change(t, f, pays("p2", "car", on(6, 5), 620_00))
	expect(t, f, "second payment", map[string]int64{may: -99_90, june: -96_69})
	change(t, f, pays("p2", "car", on(6, 5), 620_00))
	expect(t, f, "the same again", map[string]int64{may: -99_90, june: -96_69})
	change(t, f, pays("more", "car", on(6, 8), 100_00))
	expect(t, f, "more in the same due window", map[string]int64{may: -99_90, june: -96_69})
	// A payment after June 5's grace period falls in July 5's window and books July's interest ($15,056.59 * 7.4%/12 = $92.85).
	change(t, f, pays("july-early", "car", on(6, 19), 100_00))
	expect(t, f, "early for July 5", map[string]int64{may: -99_90, june: -96_69, "loan-interest-car-2026-07": -92_85})
}

func TestAMissedMonthCostsInterestToo(t *testing.T) {
	f := household(t, carLoan())
	change(t, f, pays("p1", "car", on(4, 5), 620_00))
	change(t, f, pays("p2", "car", on(6, 5), 620_00))
	expect(t, f, "two months later", map[string]int64{"loan-interest-car-2026-04": -99_90, june: -193_39})
}

func TestInterestFollowsItsPayment(t *testing.T) {
	f := household(t, carLoan())
	change(t, f, pays("p1", "car", on(5, 5), 620_00))
	change(t, f, pays("p2", "car", on(5, 8), 100_00))
	change(t, f, nil, "p1", "p1-out")
	expect(t, f, "another payment is left", map[string]int64{may: -99_90})
	change(t, f, pays("p2", "car", on(6, 2), 100_00))
	expect(t, f, "moved to another month", map[string]int64{june: -99_90})
	change(t, f, nil, "p2", "p2-out")
	expect(t, f, "the last payment is gone", map[string]int64{})
}

func TestInterestTurnedIntoTransferStaysOnRelease(t *testing.T) {
	f := household(t, carLoan())
	change(t, f, pays("p1", "car", on(5, 5), 620_00))

	// Turn the auto-booked interest entry into a transfer paired with a peer in checking (#884).
	var interest domain.Transaction
	for _, row := range kerneltest.All(t, f, kernel.Transactions) {
		if row.ID == may {
			interest = row
		}
	}
	if interest.ID == "" {
		t.Fatal("expected interest entry to be booked")
	}
	interest.TransferAccountID, interest.TransferGroupID = "checking", "grp-interest"
	peer := domain.Transaction{
		ID: "peer-1", AccountID: "checking", Date: interest.Date, Desc: interest.Desc,
		Amount: usd(99_90), TransferAccountID: "car", TransferGroupID: "grp-interest",
	}
	change(t, f, []domain.Transaction{interest, peer})

	// End the original loan payment transfer (as transactions.EndTransfer does) and also record a lender charge:
	// release must leave the transferred interest leg intact so peer-1 is never orphaned.
	unlinked := pays("p1", "car", on(5, 5), 620_00)
	for i := range unlinked {
		unlinked[i].TransferAccountID, unlinked[i].TransferGroupID = "", ""
	}
	change(t, f, unlinked)
	change(t, f, []domain.Transaction{{ID: "bank", AccountID: "car", Date: on(5, 7), Desc: "Interest charged", Amount: usd(-99_12)}})

	byID := map[string]domain.Transaction{}
	for _, row := range kerneltest.All(t, f, kernel.Transactions) {
		byID[row.ID] = row
	}
	gotInterest, okI := byID[may]
	gotPeer, okP := byID["peer-1"]
	if !okI || !okP || gotInterest.TransferGroupID != "grp-interest" || gotPeer.TransferGroupID != "grp-interest" {
		t.Fatalf("transferred interest leg or peer lost/corrupted: interest=%+v (%v), peer=%+v (%v)", gotInterest, okI, gotPeer, okP)
	}
}

func TestThePersonsChoicesStay(t *testing.T) {
	f := household(t, carLoan())
	change(t, f, pays("p1", "car", on(5, 5), 620_00))
	entry := kerneltest.All(t, f, kernel.Transactions)
	for _, row := range entry {
		if row.ID == may {
			row.CategoryID, row.Amount = "interest", usd(-98_00)
			kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "interest", Name: "Interest", Kind: domain.KindExpense})
			change(t, f, []domain.Transaction{row})
		}
	}
	change(t, f, pays("p2", "car", on(6, 5), 620_00))
	for _, row := range kerneltest.All(t, f, kernel.Transactions) {
		if (row.ID == may || row.ID == june) && row.CategoryID != "interest" {
			t.Errorf("%s has category %q", row.ID, row.CategoryID)
		}
	}
	change(t, f, nil, june)
	change(t, f, pays("p3", "car", on(6, 8), 50_00))
	expect(t, f, "deleted by hand", map[string]int64{may: -98_00})
}

func TestInterestCopiesLatestFiledCategory(t *testing.T) {
	const july, august = "loan-interest-car-2026-07", "loan-interest-car-2026-08"
	f := household(t, carLoan())
	f.Clock.Set(on(8, 20))
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "interest", Name: "Interest", Kind: domain.KindExpense},
		domain.Category{ID: "auto-interest", Name: "Car interest", Kind: domain.KindExpense})
	byID := func(id string) domain.Transaction {
		t.Helper()
		for _, row := range kerneltest.All(t, f, kernel.Transactions) {
			if row.ID == id {
				return row
			}
		}
		t.Fatalf("missing transaction %q", id)
		return domain.Transaction{}
	}
	waiting := func() int {
		return reviewqueue.CountOpen(kerneltest.All(t, f, kernel.Transactions), nil, f.Clock.Now())
	}

	// First interest entry waits without a category.
	change(t, f, pays("p1", "car", on(5, 5), 620_00))
	mayRow := byID(may)
	if mayRow.CategoryID != "" || !reviewqueue.Needs(mayRow) || reviewqueue.ReasonFor(mayRow) != reviewqueue.ReasonUncategorized || waiting() != 1 {
		t.Fatalf("first entry: %+v, waiting=%d", mayRow, waiting())
	}

	// Second entry also waits; filing only the older of the two still gives the next entry that category.
	change(t, f, pays("p2", "car", on(6, 5), 620_00))
	juneRow := byID(june)
	if juneRow.CategoryID != "" || !reviewqueue.Needs(juneRow) || waiting() != 2 {
		t.Fatalf("second entry: %+v, waiting=%d", juneRow, waiting())
	}
	mayRow.CategoryID, mayRow.Reviewed = "interest", true
	change(t, f, []domain.Transaction{mayRow})
	if waiting() != 1 {
		t.Fatalf("after filing older entry: waiting=%d, want 1", waiting())
	}

	change(t, f, pays("p3", "car", on(7, 5), 620_00))
	julyRow := byID(july)
	if julyRow.CategoryID != "interest" || julyRow.Reviewed || reviewqueue.Needs(julyRow) || waiting() != 1 {
		t.Fatalf("third entry after filing older: %+v, waiting=%d", julyRow, waiting())
	}

	// Filing the newest entry (July) with another category makes the next one (August) follow it.
	julyRow.CategoryID, julyRow.Reviewed = "auto-interest", true
	change(t, f, []domain.Transaction{julyRow})
	change(t, f, pays("p4", "car", on(8, 5), 620_00))
	augRow := byID(august)
	if augRow.CategoryID != "auto-interest" || reviewqueue.Needs(augRow) || waiting() != 1 {
		t.Fatalf("fourth entry after filing newer: %+v, waiting=%d", augRow, waiting())
	}
}

func TestWhatWasSavedBeforeStays(t *testing.T) {
	f := household(t, carLoan())
	kerneltest.Seed(t, f, kernel.Transactions, pays("old", "car", on(5, 5), 620_00)...)
	change(t, f, pays("old", "car", on(5, 6), 630_00))
	change(t, f, pays("extra", "car", on(5, 20), 100_00))
	change(t, f, pays("old", "car", on(4, 6), 620_00))
	expect(t, f, "an old payment that was changed", map[string]int64{})
}

func TestTheLendersChargeWins(t *testing.T) {
	charge := domain.Transaction{ID: "bank", AccountID: "car", Date: on(5, 7), Desc: "Interest charged", Amount: usd(-99_12)}
	f := household(t, carLoan())
	change(t, f, pays("p1", "car", on(5, 5), 620_00))
	change(t, f, []domain.Transaction{charge})
	expect(t, f, "charge after the payment", map[string]int64{"bank": -99_12})

	f = household(t, carLoan())
	change(t, f, []domain.Transaction{charge})
	change(t, f, pays("p1", "car", on(5, 5), 620_00))
	expect(t, f, "charge before the payment", map[string]int64{"bank": -99_12})

	f = household(t, carLoan())
	charge.Amount = usd(-25_00) // a late fee is no interest
	change(t, f, append(pays("p1", "car", on(5, 5), 620_00), charge))
	expect(t, f, "a fee", map[string]int64{"bank": -25_00, may: -99_90})
}

func TestNoInterestIsBooked(t *testing.T) {
	with := func(edit func(*domain.Account)) domain.Account {
		loan := carLoan()
		edit(&loan)
		return loan
	}
	for why, loan := range map[string]domain.Account{
		"no rate":       with(func(a *domain.Account) { a.InterestRateAPR = nil }),
		"no interest":   with(func(a *domain.Account) { a.InterestRateAPR = ptr(0.0) }),
		"nothing owed":  with(func(a *domain.Account) { a.OpeningBalance, a.LiabilitySign = usd(0), domain.LiabilityNegativeOwed }),
		"a card":        with(func(a *domain.Account) { a.Type = domain.TypeCreditCard }),
		"checked since": with(func(a *domain.Account) { a.BalanceAsOf = on(5, 20) }),
		"matched since": with(func(a *domain.Account) {
			a.Reconciliations = []domain.Reconciliation{{At: on(5, 20), StatementDate: on(5, 10), StatementBalance: usd(-16200_00)}}
		}),
	} {
		f := household(t, loan)
		change(t, f, pays("p1", "car", on(5, 5), 620_00))
		expect(t, f, why, map[string]int64{})
	}
	f := household(t, carLoan())
	change(t, f, []domain.Transaction{{ID: "refund", AccountID: "car", Date: on(5, 5), Desc: "Credit", Amount: usd(620_00)}})
	expect(t, f, "money that is no transfer", map[string]int64{"refund": 620_00})
}

func TestADebtStoredAsPositiveBooksTheSame(t *testing.T) {
	loan := carLoan()
	loan.OpeningBalance, loan.LiabilitySign = usd(16200_00), domain.LiabilityPositiveOwed
	f := household(t, loan)
	rows := pays("p1", "car", on(5, 5), 620_00)
	rows[1].Amount = usd(-620_00)
	change(t, f, rows)
	expect(t, f, "stored as positive", map[string]int64{may: 99_90})
}

func TestTaxesAndInsuranceNeverLowerTheDebt(t *testing.T) {
	loan := carLoan()
	loan.Type, loan.PaymentIncludes = domain.TypeMortgage, ptr(usd(120_00))
	f := household(t, loan)
	receipt := change(t, f, pays("p1", "car", on(5, 5), 620_00))
	expect(t, f, "regular payment", map[string]int64{may: -99_90, "loan-included-car-2026-05": -120_00})
	if len(receipt.Notices) != 2 || receipt.Notices[1].Code != loans.NoticeIncluded {
		t.Errorf("notices %+v", receipt.Notices)
	}
	change(t, f, pays("p2", "car", on(6, 5), 100_00))
	got := extras(t, f, "car")
	if _, booked := got["loan-included-car-2026-06"]; booked || got[june] == 0 {
		t.Errorf("a small extra payment: %v", got)
	}
	change(t, f, nil, "p1", "p1-out")
	if got := extras(t, f, "car"); len(got) != 1 {
		t.Errorf("the payment is gone: %v", got)
	}
}

func TestOneCommandWithManyPayments(t *testing.T) {
	f := household(t, carLoan())
	var rows []domain.Transaction
	for _, month := range []time.Month{6, 4, 5} {
		rows = append(rows, pays("p"+month.String(), "car", on(month, 5), 620_00)...)
	}
	change(t, f, rows)
	expect(t, f, "three months at once", map[string]int64{"loan-interest-car-2026-04": -99_90, may: -96_69, june: -93_47})
}

func TestUndoAndFailureLeaveNothingBehind(t *testing.T) {
	f := household(t, carLoan())
	before := f.Store.Dump()
	receipt := change(t, f, pays("p1", "car", on(5, 5), 620_00))
	if _, err := f.Undo(t.Context(), receipt); err != nil {
		t.Fatal(err)
	}
	if after := f.Store.Dump(); !reflect.DeepEqual(before, after) {
		t.Errorf("after undo: %v", after)
	}
	broken := errors.New("disk is full")
	f.Store.FailCommits(broken)
	_, err := f.Do(t.Context(), kernel.Command{Name: "test.change", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.Put(tx, kernel.Transactions, pays("p2", "car", on(5, 5), 620_00)[1])
	}})
	if after := f.Store.Dump(); !errors.Is(err, broken) || !reflect.DeepEqual(before, after) {
		t.Errorf("after a failure: %v, %v", err, after)
	}
	f.Store.FailCommits(nil)
}

func TestAPaymentThatWasOnTheWrongLoan(t *testing.T) {
	other := carLoan()
	other.ID, other.Name = "boat", "Boat loan"
	f := household(t, carLoan(), other)
	change(t, f, pays("p1", "boat", on(5, 5), 620_00))
	change(t, f, pays("p1", "car", on(5, 5), 620_00))
	expect(t, f, "moved to this loan", map[string]int64{may: -99_90})
	if got := extras(t, f, "boat"); len(got) != 0 {
		t.Errorf("left on the other loan: %v", got)
	}
}

// What an imported statement brings in one command: the payments of a month, and often the interest.
func TestAStatementBringsPaymentsAndInterest(t *testing.T) {
	charge := domain.Transaction{ID: "bank", AccountID: "car", Date: on(5, 31), Desc: "Interest charged", Amount: usd(-99_12)}
	rows := append(pays("p1", "car", on(5, 5), 400_00), pays("p2", "car", on(5, 19), 220_00)...)
	f := household(t, carLoan())
	change(t, f, rows)
	expect(t, f, "two payments of a month", map[string]int64{may: -99_90})
	change(t, f, []domain.Transaction{charge})
	expect(t, f, "the interest later", map[string]int64{"bank": -99_12})

	f = household(t, carLoan())
	change(t, f, append(rows, charge))
	expect(t, f, "all at once", map[string]int64{"bank": -99_12})
}

// Settle does for the old parts of the App what the reaction does for commands.
func TestSettle(t *testing.T) {
	f := household(t, carLoan())
	old := loans.NewOld(f.Kernel)
	settle := func(why string, want map[string]int64, payments ...string) {
		t.Helper()
		if _, err := old.Settle(t.Context(), payments); err != nil {
			t.Fatal(err)
		}
		expect(t, f, why, want)
	}
	kerneltest.Seed(t, f, kernel.Transactions, pays("p1", "car", on(5, 5), 620_00)...)
	settle("a payment from before", map[string]int64{})
	before := f.Store.Dump()
	f.Identity.Become(domain.RoleViewer)
	if _, err := old.Settle(t.Context(), []string{"p1"}); !errors.Is(err, kernel.ErrForbidden) {
		t.Errorf("viewer: %v", err)
	}
	f.Identity.Become(domain.RoleOwner)
	full := errors.New("disk is full")
	f.Store.FailCommits(full)
	if _, err := old.Settle(t.Context(), []string{"p1"}); !errors.Is(err, full) {
		t.Errorf("disk full: %v", err)
	}
	f.Store.FailCommits(nil)
	if !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Error("a refused settle left something behind")
	}
	receipt, err := old.Settle(t.Context(), []string{"p1"})
	if err != nil || !receipt.Changed() {
		t.Fatalf("settle: %+v, %v", receipt, err)
	}
	expect(t, f, "a new payment", map[string]int64{may: -99_90})
	if _, err := f.Undo(t.Context(), receipt); err != nil || !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Errorf("undo: %v", err)
	}
	settle("a new payment again", map[string]int64{may: -99_90}, "p1")
	settle("the same again", map[string]int64{may: -99_90}, "p1")
	kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: "bank", AccountID: "car", Date: on(5, 7), Desc: "Interest", Amount: usd(-99_12)})
	settle("the lender's charge", map[string]int64{"bank": -99_12})
	f.Store.FailCommits(full)
	if _, err := old.Settle(t.Context(), nil); err != nil {
		t.Errorf("nothing to do, and still a commit: %v", err)
	}
	f.Store.FailCommits(nil)
	empty := kerneltest.New(t)
	if r, err := loans.NewOld(empty.Kernel).Settle(t.Context(), []string{"p1"}); err != nil || r.Changed() {
		t.Errorf("empty household: %+v, %v", r, err)
	}
}

const april, july = "loan-interest-car-2026-04", "loan-interest-car-2026-07"

// Removing an earlier payment recalculates every later booked month (#561).
// On $16,200 at 7.4% ($620/month): April $99.90, May $96.69, June $93.47.
// Removing May leaves two months from April to June on $15,679.90 -> June becomes $193.39.
func TestRemovingMayRecalculatesJune(t *testing.T) {
	f := household(t, carLoan())
	change(t, f, pays("pApr", "car", on(4, 5), 620_00))
	change(t, f, pays("pMay", "car", on(5, 5), 620_00))
	change(t, f, pays("pJun", "car", on(6, 5), 620_00))
	expect(t, f, "three months in order", map[string]int64{april: -99_90, may: -96_69, june: -93_47})

	change(t, f, nil, "pMay", "pMay-out")
	expect(t, f, "after removing May", map[string]int64{april: -99_90, june: -193_39})
}

// Entering an earlier payment out of order recalculates every later booked month so the books match
// chronological entry: April $99.90, June $193.39 -> entering May makes May $96.69 and June $93.47.
func TestEnteringMayAfterJuneRecalculatesJune(t *testing.T) {
	f := household(t, carLoan())
	change(t, f, pays("pApr", "car", on(4, 5), 620_00))
	change(t, f, pays("pJun", "car", on(6, 5), 620_00))
	expect(t, f, "April and June first", map[string]int64{april: -99_90, june: -193_39})

	change(t, f, pays("pMay", "car", on(5, 5), 620_00))
	expect(t, f, "after backdating May", map[string]int64{april: -99_90, may: -96_69, june: -93_47})
}

// Editing an earlier payment's amount cascades recalculated interest through all later months.
func TestEditingEarlierPaymentRecalculatesLaterMonths(t *testing.T) {
	f := household(t, carLoan())
	f.Clock.Set(on(7, 20))
	change(t, f, pays("pApr", "car", on(4, 5), 620_00))
	change(t, f, pays("pMay", "car", on(5, 5), 620_00))
	change(t, f, pays("pJun", "car", on(6, 5), 620_00))
	change(t, f, pays("pJul", "car", on(7, 5), 620_00))

	// Raise May payment by $1,000 -> June starts at $14,156.59 ($87.30), July starts at $13,623.89 ($84.01).
	change(t, f, pays("pMay", "car", on(5, 5), 1620_00))
	expect(t, f, "after editing May amount", map[string]int64{april: -99_90, may: -96_69, june: -87_30, july: -84_01})
}

// Changing loan terms via SetTerms with RateWasWrong recalculates un-cleared, un-corrected booked
// interest, takes it to zero at 0%, and leaves cleared (statement-matched) and person-corrected entries
// untouched. Leaving RateKind unchosen when interest is booked is refused.
func TestChangingLoanTermsRecalculatesBookedInterest(t *testing.T) {
	f := household(t, carLoan())
	api := loans.New(f.Kernel)
	change(t, f, pays("pApr", "car", on(4, 5), 620_00))
	change(t, f, pays("pMay", "car", on(5, 5), 620_00))
	expect(t, f, "at 7.4%", map[string]int64{april: -99_90, may: -96_69})

	// Change rate to 6.0%: without RateKind it must be refused (no silent default).
	form, err := api.Form(t.Context(), "car")
	if err != nil || !form.HasBookedInterest {
		t.Fatalf("form: %+v, %v", form, err)
	}
	rate6, err := money.Percent(6.0)
	if err != nil {
		t.Fatal(err)
	}
	form.Edit.Rate = &rate6
	if _, err := api.SetTerms(t.Context(), form.Edit); err == nil {
		t.Fatal("expected refusal when RateKind is unchosen with booked interest")
	}
	// With RateWasWrong: April = $81.00 (on $16,200), May = $78.31 (on $15,661.00).
	form.Edit.RateKind = loans.RateWasWrong
	if _, err := api.SetTerms(t.Context(), form.Edit); err != nil {
		t.Fatal(err)
	}
	expect(t, f, "at 6.0%", map[string]int64{april: -81_00, may: -78_31})

	// Clear April so statement-matched history stays fixed, then set rate to 0%: April stays, May is zero.
	for _, row := range kerneltest.All(t, f, kernel.Transactions) {
		if row.ID == april {
			row.Cleared = true
			change(t, f, []domain.Transaction{row})
		}
	}
	form, err = api.Form(t.Context(), "car")
	if err != nil {
		t.Fatal(err)
	}
	rate0, err := money.Percent(0)
	if err != nil {
		t.Fatal(err)
	}
	form.Edit.Rate = &rate0
	form.Edit.RateKind = loans.RateWasWrong
	if _, err := api.SetTerms(t.Context(), form.Edit); err != nil {
		t.Fatal(err)
	}
	expect(t, f, "at 0% with cleared April", map[string]int64{april: -81_00, may: 0})

	// The rate was no mistake after all, so everything is as it was (R7, second check).
	form, err = api.Form(t.Context(), "car")
	if err != nil {
		t.Fatal(err)
	}
	if !form.HasBookedInterest {
		t.Fatal("the form does not ask what changed, as if nothing had been booked")
	}
	form.Edit.Rate, form.Edit.RateKind = &rate6, loans.RateWasWrong
	if _, err := api.SetTerms(t.Context(), form.Edit); err != nil {
		t.Fatal(err)
	}
	expect(t, f, "at 6% again", map[string]int64{april: -81_00, may: -78_31})
}

// A statement-matched (cleared) interest entry stays unchanged when an earlier payment changes.
func TestClearedInterestStaysUntouchedOnRecalculation(t *testing.T) {
	f := household(t, carLoan())
	change(t, f, pays("pApr", "car", on(4, 5), 620_00))
	change(t, f, pays("pMay", "car", on(5, 5), 620_00))
	change(t, f, pays("pJun", "car", on(6, 5), 620_00))
	for _, row := range kerneltest.All(t, f, kernel.Transactions) {
		if row.ID == june {
			row.Cleared = true
			change(t, f, []domain.Transaction{row})
		}
	}
	change(t, f, nil, "pMay", "pMay-out")
	expect(t, f, "cleared June stays", map[string]int64{april: -99_90, june: -93_47})
}

// Importing multiple mortgage payments in one command books escrow before interest so later months'
// interest agrees with sequential entry.
func TestBatchImportMortgageMatchesSequential(t *testing.T) {
	mortgage := carLoan()
	mortgage.Type, mortgage.PaymentIncludes = domain.TypeMortgage, ptr(usd(120_00))

	seq := household(t, mortgage)
	change(t, seq, pays("pMay", "car", on(5, 5), 620_00))
	change(t, seq, pays("pJun", "car", on(6, 5), 620_00))

	batch := household(t, mortgage)
	rows := append(pays("pMay", "car", on(5, 5), 620_00), pays("pJun", "car", on(6, 5), 620_00)...)
	change(t, batch, rows)

	if got, want := extras(t, batch, "car"), extras(t, seq, "car"); !reflect.DeepEqual(got, want) {
		t.Errorf("batch %v, sequential %v", got, want)
	}
}

// If a backdated payment pays off the loan completely, later booked interest is zero, and it comes
// back when that payment goes.
func TestEarlierPayoffLeavesNoLaterInterest(t *testing.T) {
	f := household(t, carLoan())
	change(t, f, pays("pJun", "car", on(6, 5), 620_00))
	expect(t, f, "June alone", map[string]int64{june: -99_90})

	change(t, f, pays("pMay", "car", on(5, 5), 16500_00))
	expect(t, f, "paid off in May", map[string]int64{may: -99_90, june: 0})

	change(t, f, nil, "pMay", "pMay-out")
	expect(t, f, "June alone again", map[string]int64{june: -99_90})
}

// Every row of the R7-specialist-15-2 report table must keep the person's $98.00 statement
// correction on the $16,200 car loan at 7.4%. Edits of a payment that change neither amount, day
// nor account must recalculate nothing, and later months must start from what is owed with $98.00.
func TestCorrectedInterestStaysAcrossEdits(t *testing.T) {
	rowOf := func(t *testing.T, f *kerneltest.Fixture, id string) domain.Transaction {
		t.Helper()
		for _, row := range kerneltest.All(t, f, kernel.Transactions) {
			if row.ID == id {
				return row
			}
		}
		t.Fatalf("missing transaction %s", id)
		return domain.Transaction{}
	}
	for name, tc := range map[string]struct {
		act        func(t *testing.T, f *kerneltest.Fixture, p domain.Transaction) kernel.Receipt
		noRecalc   bool
		wantExtras map[string]int64
	}{
		"mark May payment reviewed": {
			act: func(t *testing.T, f *kerneltest.Fixture, p domain.Transaction) kernel.Receipt {
				p.Reviewed = true
				return change(t, f, []domain.Transaction{p})
			},
			noRecalc:   true,
			wantExtras: map[string]int64{may: -98_00},
		},
		"mark May payment cleared": {
			act: func(t *testing.T, f *kerneltest.Fixture, p domain.Transaction) kernel.Receipt {
				p.Cleared = true
				return change(t, f, []domain.Transaction{p})
			},
			noRecalc:   true,
			wantExtras: map[string]int64{may: -98_00},
		},
		"change description of May payment": {
			act: func(t *testing.T, f *kerneltest.Fixture, p domain.Transaction) kernel.Receipt {
				p.Desc = "May car payment"
				return change(t, f, []domain.Transaction{p})
			},
			noRecalc:   true,
			wantExtras: map[string]int64{may: -98_00},
		},
		"add a second payment in May": {
			act: func(t *testing.T, f *kerneltest.Fixture, _ domain.Transaction) kernel.Receipt {
				return change(t, f, pays("pMay2", "car", on(5, 8), 50_00))
			},
			wantExtras: map[string]int64{may: -98_00},
		},
		"add a forgotten April payment": {
			act: func(t *testing.T, f *kerneltest.Fixture, _ domain.Transaction) kernel.Receipt {
				return change(t, f, pays("pApr", "car", on(4, 5), 620_00))
			},
			wantExtras: map[string]int64{april: -99_90, may: -98_00},
		},
		"add a payment in June": {
			act: func(t *testing.T, f *kerneltest.Fixture, _ domain.Transaction) kernel.Receipt {
				return change(t, f, pays("pJun", "car", on(6, 5), 620_00))
			},
			// Owed after May is $16,200 - $620 + $98.00 = $15,678.00 -> 7.4%/12 = $96.68.
			wantExtras: map[string]int64{may: -98_00, june: -96_68},
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := household(t, carLoan())
			change(t, f, pays("pMay", "car", on(5, 5), 620_00))
			entry := rowOf(t, f, may)
			if entry.ShareSource != domain.ShareByApp {
				t.Fatalf("fresh entry ShareSource = %q, want %q", entry.ShareSource, domain.ShareByApp)
			}
			entry.Amount, entry.Reviewed = usd(-98_00), true
			change(t, f, []domain.Transaction{entry})
			if got := rowOf(t, f, may); got.ShareSource != domain.ShareByPerson {
				t.Fatalf("corrected entry ShareSource = %q, want %q", got.ShareSource, domain.ShareByPerson)
			}

			rec := tc.act(t, f, rowOf(t, f, "pMay"))
			expect(t, f, name, tc.wantExtras)
			if got := rowOf(t, f, may); got.Amount != usd(-98_00) || got.ShareSource != domain.ShareByPerson {
				t.Errorf("May entry = %v (%q), want -$98.00 (person)", got.Amount, got.ShareSource)
			}
			if tc.noRecalc {
				for _, ch := range rec.Changes {
					if ch.ID == may {
						t.Errorf("no-op payment edit touched May interest entry: %+v", ch)
					}
				}
			}
		})
	}
}

// Correcting an interest entry, asking for the estimate again, deleting the corrected entry, and
// undoing each step must all be exact (R7-specialist-15-2).
func TestCorrectedInterestUseEstimateDeleteAndUndo(t *testing.T) {
	f := household(t, carLoan())
	api := loans.New(f.Kernel)
	change(t, f, pays("pMay", "car", on(5, 5), 620_00))
	change(t, f, pays("pJun", "car", on(6, 5), 620_00))
	expect(t, f, "initial estimates", map[string]int64{may: -99_90, june: -96_69})

	beforeCorrect := f.Store.Dump()
	var mayRow domain.Transaction
	for _, row := range kerneltest.All(t, f, kernel.Transactions) {
		if row.ID == may {
			mayRow = row
		}
	}
	mayRow.Amount = usd(-98_00)
	correctRec := change(t, f, []domain.Transaction{mayRow})
	expect(t, f, "after correction", map[string]int64{may: -98_00, june: -96_68})

	// Undo of the correction restores exact prior state (ShareByApp, $99.90, and June $96.69).
	if _, err := f.Undo(t.Context(), correctRec); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(beforeCorrect, f.Store.Dump()) {
		t.Fatalf("after undoing correction: store differs")
	}

	// Re-apply the correction, then ask for the estimate again.
	change(t, f, []domain.Transaction{mayRow})
	afterCorrect := f.Store.Dump()

	// Viewer cannot call UseEstimate; missing/non-loan returns ErrNotFound; zero month is a no-op.
	f.Identity.Become(domain.RoleViewer)
	if _, err := api.UseEstimate(t.Context(), "car", on(5, 5)); !errors.Is(err, kernel.ErrForbidden) {
		t.Errorf("viewer UseEstimate: %v", err)
	}
	f.Identity.Become(domain.RoleOwner)
	if _, err := api.UseEstimate(t.Context(), "checking", on(5, 5)); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("non-loan UseEstimate: %v", err)
	}
	if rec, err := api.UseEstimate(t.Context(), "car", time.Time{}); err != nil || rec.Changed() {
		t.Errorf("zero month UseEstimate: %+v, %v", rec, err)
	}

	restoreRec, err := api.UseEstimate(t.Context(), "car", on(5, 5))
	if err != nil || !restoreRec.Changed() {
		t.Fatalf("UseEstimate on corrected month: %+v, %v", restoreRec, err)
	}
	expect(t, f, "after UseEstimate", map[string]int64{may: -99_90, june: -96_69})
	if again, err := api.UseEstimate(t.Context(), "car", on(5, 5)); err != nil || again.Changed() {
		t.Errorf("second UseEstimate should be a no-op: %+v, %v", again, err)
	}
	if _, err := f.Undo(t.Context(), restoreRec); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(afterCorrect, f.Store.Dump()) {
		t.Fatalf("after undoing UseEstimate: store differs")
	}

	// Deleting the corrected entry lets UseEstimate book it again, and Undo removes it again.
	change(t, f, nil, may)
	afterDelete := f.Store.Dump()
	rebookRec, err := api.UseEstimate(t.Context(), "car", on(5, 5))
	if err != nil || !rebookRec.Changed() {
		t.Fatalf("UseEstimate after delete: %+v, %v", rebookRec, err)
	}
	expect(t, f, "rebooked after delete", map[string]int64{may: -99_90, june: -96_69})
	if _, err := f.Undo(t.Context(), rebookRec); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(afterDelete, f.Store.Dump()) {
		t.Fatalf("after undoing rebook: store differs")
	}

	// Deleting both the corrected entry and its payment lets a new payment book it again.
	change(t, f, nil, "pMay", "pMay-out")
	change(t, f, pays("pMayNew", "car", on(5, 5), 620_00))
	expect(t, f, "new payment after deleting corrected entry", map[string]int64{may: -99_90, june: -96_69})

	// Asking for the estimate after the payment was deleted removes the orphaned corrected entry.
	mayRow.Amount = usd(-98_00)
	change(t, f, []domain.Transaction{mayRow})
	change(t, f, nil, "pMayNew", "pMayNew-out")
	// Owed before June is $16,200 + $98.00 = $16,298.00 -> 7.4%/12 = $100.50.
	expect(t, f, "corrected entry stays when payment removed", map[string]int64{may: -98_00, june: -100_50})
	if _, err := api.UseEstimate(t.Context(), "car", on(5, 5)); err != nil {
		t.Fatal(err)
	}
	expect(t, f, "UseEstimate without payment removes orphaned entry", map[string]int64{june: -99_90})
}

// Counterpart to TestChangingLoanTermsRecalculatesBookedInterest (R7-specialist-15-3):
// $300,000 at 6%, $1,800 paid from January to November, rate rises to 7% from December.
// January to November stay as they are, and what is owed does not jump by $2,817.41.
func TestRateChangeFromDayKeepsHistory(t *testing.T) {
	home := domain.Account{
		ID: "home", Name: "Home", Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD",
		OpeningBalance: usd(-300_000_00), InterestRateAPR: ptr(6.0), MinPayment: usd(1_800_00), DueDayOfMonth: 5,
	}
	f := household(t, home)
	f.Clock.Set(time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC))
	for m := time.January; m <= time.November; m++ {
		change(t, f, pays("p"+m.String(), "home", on(m, 5), 1_800_00))
	}
	owed := func() int64 {
		t.Helper()
		p, err := loans.New(f.Kernel).Page(t.Context(), loans.View{AccountID: "home"})
		if err != nil || p.Loan == nil || p.Loan.Owed == nil {
			t.Fatalf("page: %+v, %v", p, err)
		}
		return p.Loan.Owed.Amount
	}
	beforeOwed := owed()
	if beforeOwed != 296_616_25 {
		t.Fatalf("owed after Jan-Nov at 6%% = %d, want 29661625", beforeOwed)
	}
	beforeMonths := extras(t, f, "home")
	beforeDump := f.Store.Dump()

	api := loans.New(f.Kernel)
	form, err := api.Form(t.Context(), "home")
	if err != nil || !form.HasBookedInterest || !form.Today.Equal(on(12, 20)) {
		t.Fatalf("form: %+v, %v", form, err)
	}
	rate7, err := money.Percent(7)
	if err != nil {
		t.Fatal(err)
	}

	// Without choosing why the rate changed, PreviewTerms asks and SetTerms refuses.
	terms := form.Terms
	terms.Rate = &rate7
	prev, err := api.PreviewTerms(t.Context(), terms)
	if err != nil || !prev.NeedsRateChoice || prev.Months != 0 || !prev.OwedChange.IsZero() {
		t.Fatalf("preview without choice = %+v, %v", prev, err)
	}
	if _, err := api.SetTerms(t.Context(), loans.Edit{Terms: terms, Stamp: form.Stamp}); err == nil {
		t.Fatal("SetTerms accepted rate change without RateKind")
	}

	// Preview for "old rate was wrong": all 11 months change and what is owed rises by $2,817.41.
	termsWrong := terms
	termsWrong.RateKind = loans.RateWasWrong
	prevWrong, err := api.PreviewTerms(t.Context(), termsWrong)
	if err != nil || prevWrong.NeedsRateChoice || prevWrong.Months != 11 || prevWrong.OwedChange != usd(2_817_41) {
		t.Fatalf("preview RateWasWrong = %+v, %v; want 11 months, +$2,817.41", prevWrong, err)
	}

	// Preview for "rate changed from Oct 1": 2 months (Oct, Nov) change.
	termsOct := terms
	termsOct.RateKind = loans.RateChanged
	termsOct.RateFrom = on(10, 1)
	prevOct, err := api.PreviewTerms(t.Context(), termsOct)
	if err != nil || prevOct.Months != 2 || !prevOct.OwedChange.IsPositive() {
		t.Fatalf("preview from Oct 1 = %+v, %v", prevOct, err)
	}

	// Preview and save for "rate changed from Dec 1": 0 months change, $0 owed change.
	termsDec := terms
	termsDec.RateKind = loans.RateChanged
	termsDec.RateFrom = on(12, 1)
	prevDec, err := api.PreviewTerms(t.Context(), termsDec)
	if err != nil || prevDec.NeedsRateChoice || prevDec.Months != 0 || !prevDec.OwedChange.IsZero() {
		t.Fatalf("preview from Dec 1 = %+v, %v; want 0 months, $0", prevDec, err)
	}
	rec, err := api.SetTerms(t.Context(), loans.Edit{Terms: termsDec, Stamp: form.Stamp})
	if err != nil || !rec.Changed() {
		t.Fatalf("SetTerms RateChanged: %+v, %v", rec, err)
	}
	if got := owed(); got != beforeOwed {
		t.Fatalf("owed after raising rate from Dec 1 = %d, want %d (jumped by %d)", got, beforeOwed, got-beforeOwed)
	}
	if got := extras(t, f, "home"); !reflect.DeepEqual(got, beforeMonths) {
		t.Fatalf("Jan-Nov booked interest changed:\ngot:  %v\nwant: %v", got, beforeMonths)
	}

	// December payment uses the new 7% rate on $296,616.25 -> $1,730.26.
	decRec := change(t, f, pays("pDec", "home", on(12, 5), 1_800_00))
	const decID = "loan-interest-home-2026-12"
	if got := extras(t, f, "home")[decID]; got != -1_730_26 {
		t.Fatalf("Dec interest at 7%% = %d, want -173026", got)
	}

	// Undo December payment and undo the rate change: exact original state restored.
	if _, err := f.Undo(t.Context(), decRec); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Undo(t.Context(), rec); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(beforeDump, f.Store.Dump()) {
		t.Fatalf("store after undo differs from before")
	}

	// Default RateFrom (zero) uses today (Dec 20): Jan-Nov stay, and RateChanged with nil rate is refused.
	form, err = api.Form(t.Context(), "home")
	if err != nil {
		t.Fatal(err)
	}
	nilEdit := form.Edit
	nilEdit.Rate, nilEdit.RateKind = nil, loans.RateChanged
	if got := problems(t, api, nilEdit); len(got) != 1 || got[0].Code != loans.ProblemRate {
		t.Errorf("RateChanged with nil rate: %+v", got)
	}
	defaultDay := form.Edit
	defaultDay.Rate, defaultDay.RateKind = &rate7, loans.RateChanged
	if _, err := api.SetTerms(t.Context(), defaultDay); err != nil {
		t.Fatalf("SetTerms with default RateFrom: %v", err)
	}
	if got := owed(); got != beforeOwed {
		t.Fatalf("owed with default RateFrom (today) = %d, want %d", got, beforeOwed)
	}
	if _, err := api.PreviewTerms(t.Context(), loans.Terms{AccountID: "missing"}); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("PreviewTerms missing: %v", err)
	}
}

// Even when "the old rate was wrong" recalculates past months, a person-corrected entry stays.
func TestRateWasWrongStillKeepsPersonCorrection(t *testing.T) {
	f := household(t, carLoan())
	api := loans.New(f.Kernel)
	change(t, f, pays("pApr", "car", on(4, 5), 620_00))
	change(t, f, pays("pMay", "car", on(5, 5), 620_00))
	for _, row := range kerneltest.All(t, f, kernel.Transactions) {
		if row.ID == april {
			row.Amount = usd(-98_00)
			change(t, f, []domain.Transaction{row})
		}
	}
	form, err := api.Form(t.Context(), "car")
	if err != nil {
		t.Fatal(err)
	}
	rate6, _ := money.Percent(6)
	form.Edit.Rate, form.Edit.RateKind = &rate6, loans.RateWasWrong
	// Preview: only 1 month (May) changes; April ($98.00) stays.
	// Owed after April is $16,200 - $620 + $98 = $15,678.00 -> May at 6% = $78.39 (was $96.68, delta -$18.29).
	prev, err := api.PreviewTerms(t.Context(), form.Terms)
	if err != nil || prev.Months != 1 || prev.OwedChange != usd(-18_29) {
		t.Fatalf("preview = %+v, %v; want 1 month, -$18.29", prev, err)
	}
	if _, err := api.SetTerms(t.Context(), form.Edit); err != nil {
		t.Fatal(err)
	}
	expect(t, f, "April correction kept when rate was wrong", map[string]int64{april: -98_00, may: -78_39})
}

func TestHomeLoanRateWasWrongKeepsCorrectedAndMatchesPreview(t *testing.T) {
	home := domain.Account{
		ID: "home", Name: "Home", Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD",
		OpeningBalance: usd(-300_000_00), InterestRateAPR: ptr(6.0), MinPayment: usd(1_800_00), DueDayOfMonth: 5,
	}
	f := household(t, home)
	f.Clock.Set(time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC))
	for m := time.January; m <= time.November; m++ {
		change(t, f, pays("p"+m.String(), "home", on(m, 5), 1_800_00))
	}
	const juneID = "loan-interest-home-2026-06"
	for _, row := range kerneltest.All(t, f, kernel.Transactions) {
		if row.ID == juneID {
			row.Amount = usd(-1_450_00)
			change(t, f, []domain.Transaction{row})
		}
	}
	owed := func() int64 {
		p, err := loans.New(f.Kernel).Page(t.Context(), loans.View{AccountID: "home"})
		if err != nil || p.Loan == nil || p.Loan.Owed == nil {
			t.Fatalf("page: %+v, %v", p, err)
		}
		return p.Loan.Owed.Amount
	}
	beforeDump := f.Store.Dump()
	beforeOwed := owed()
	beforeMonths := extras(t, f, "home")

	api := loans.New(f.Kernel)
	form, err := api.Form(t.Context(), "home")
	if err != nil {
		t.Fatal(err)
	}
	rate7, _ := money.Percent(7)
	form.Edit.Rate, form.Edit.RateKind = &rate7, loans.RateWasWrong
	prev, err := api.PreviewTerms(t.Context(), form.Terms)
	if err != nil || prev.Months != 10 {
		t.Fatalf("preview = %+v, %v; want 10 months (all except corrected June)", prev, err)
	}
	rec, err := api.SetTerms(t.Context(), form.Edit)
	if err != nil {
		t.Fatal(err)
	}
	afterMonths := extras(t, f, "home")
	if afterMonths[juneID] != -1_450_00 {
		t.Fatalf("corrected June changed to %d, want -145000", afterMonths[juneID])
	}
	changedCount := 0
	for id, v := range afterMonths {
		if beforeMonths[id] != v {
			changedCount++
		}
	}
	if changedCount != prev.Months || owed()-beforeOwed != prev.OwedChange.Amount {
		t.Fatalf("saved (%d months, %d owed delta) != preview (%d months, %d owed delta)",
			changedCount, owed()-beforeOwed, prev.Months, prev.OwedChange.Amount)
	}
	if _, err := f.Undo(t.Context(), rec); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(beforeDump, f.Store.Dump()) {
		t.Fatal("undo did not restore exact records")
	}
}

func TestSecondRateChangeEarlierDayAndFutureDay(t *testing.T) {
	home := domain.Account{
		ID: "home", Name: "Home", Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD",
		OpeningBalance: usd(-300_000_00), InterestRateAPR: ptr(6.0), MinPayment: usd(1_800_00), DueDayOfMonth: 5,
	}
	f := household(t, home)
	f.Clock.Set(time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC))
	for m := time.January; m <= time.November; m++ {
		change(t, f, pays("p"+m.String(), "home", on(m, 5), 1_800_00))
	}
	api := loans.New(f.Kernel)
	owed := func() int64 {
		p, err := api.Page(t.Context(), loans.View{AccountID: "home"})
		if err != nil || p.Loan == nil || p.Loan.Owed == nil {
			t.Fatalf("page: %+v, %v", p, err)
		}
		return p.Loan.Owed.Amount
	}
	saveAndCheckPreview := func(apr float64, from time.Time, wantMonths int) kernel.Receipt {
		t.Helper()
		form, err := api.Form(t.Context(), "home")
		if err != nil {
			t.Fatal(err)
		}
		r, err := money.Percent(apr)
		if err != nil {
			t.Fatal(err)
		}
		form.Edit.Rate, form.Edit.RateKind, form.Edit.RateFrom = &r, loans.RateChanged, from
		prev, err := api.PreviewTerms(t.Context(), form.Terms)
		if err != nil || prev.Months != wantMonths {
			t.Fatalf("preview(%v from %s) = %+v, %v; want %d months", apr, from.Format(time.DateOnly), prev, err, wantMonths)
		}
		beforeOwed := owed()
		beforeM := extras(t, f, "home")
		rec, err := api.SetTerms(t.Context(), form.Edit)
		if err != nil {
			t.Fatal(err)
		}
		afterM := extras(t, f, "home")
		diffMonths := 0
		for id, v := range afterM {
			if beforeM[id] != v {
				diffMonths++
			}
		}
		if diffMonths != prev.Months || owed()-beforeOwed != prev.OwedChange.Amount {
			t.Fatalf("save(%v from %s): actual (%d, %d) != preview (%d, %d)",
				apr, from.Format(time.DateOnly), diffMonths, owed()-beforeOwed, prev.Months, prev.OwedChange.Amount)
		}
		return rec
	}

	// 1. Future effective day (Dec 1 while today is Nov 20): 0 past months change, payoff plan uses 7%, Dec payment uses 7%.
	janNovBefore := extras(t, f, "home")
	saveAndCheckPreview(7.0, on(12, 1), 0)
	if !reflect.DeepEqual(extras(t, f, "home"), janNovBefore) {
		t.Fatal("future rate change altered past months")
	}
	pFuture, err := api.Page(t.Context(), loans.View{AccountID: "home"})
	if err != nil || pFuture.Loan == nil || pFuture.Loan.Next == nil {
		t.Fatalf("page after future change: %+v, %v", pFuture, err)
	}
	// On Nov 20, next payment is Dec 5, so payoff plan uses the future 7% rate.
	if pFuture.Loan.Next.Interest.Amount != 1_730_26 {
		t.Fatalf("future plan Dec interest = %d, want 173026 (7%%)", pFuture.Loan.Next.Interest.Amount)
	}
	// Move clock to Dec 20 and record Dec payment -> booked at 7%.
	f.Clock.Set(time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC))
	change(t, f, pays("pDecember", "home", on(12, 5), 1_800_00))
	if got := extras(t, f, "home")["loan-interest-home-2026-12"]; got != -1_730_26 {
		t.Fatalf("Dec booked interest = %d, want -173026", got)
	}

	// 2. Second change (7.5% from Jan 1, 2027): Jan-Nov stay 6%, Dec stays 7%.
	beforeSecond := extras(t, f, "home")
	saveAndCheckPreview(7.5, time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC), 0)
	if !reflect.DeepEqual(extras(t, f, "home"), beforeSecond) {
		t.Fatal("second future rate change altered earlier months")
	}

	// 3. Change with a day BEFORE the last two changes (6.5% from Oct 1): Oct, Nov, Dec recalculate (3 months); Jan-Sep stay 6%.
	beforeEarlierDump := f.Store.Dump()
	beforeEarlier := extras(t, f, "home")
	recEarlier := saveAndCheckPreview(6.5, on(10, 1), 3)
	afterEarlier := extras(t, f, "home")
	for m := time.January; m <= time.September; m++ {
		id := fmt.Sprintf("loan-interest-home-2026-%02d", m)
		if afterEarlier[id] != beforeEarlier[id] {
			t.Errorf("month %s changed from %d to %d despite change starting Oct 1", m, beforeEarlier[id], afterEarlier[id])
		}
	}
	if _, err := f.Undo(t.Context(), recEarlier); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(beforeEarlierDump, f.Store.Dump()) {
		t.Fatal("undo of earlier-day change did not restore exact records")
	}

	// Same APR moved to an earlier day (7% moved from Dec 1 back to Oct 1) and RateWasWrong
	// collapsing a dated history back to a uniform rate.
	form, err := api.Form(t.Context(), "home")
	if err != nil {
		t.Fatal(err)
	}
	rate7, _ := money.Percent(7)
	moveEarlier := form.Edit
	moveEarlier.Rate, moveEarlier.RateKind, moveEarlier.RateFrom = &rate7, loans.RateChanged, on(10, 1)
	if prev, err := api.PreviewTerms(t.Context(), moveEarlier.Terms); err != nil || prev.Months != 3 {
		t.Fatalf("preview moving 7%% back to Oct 1 = %+v, %v; want 3 months (Oct-Dec)", prev, err)
	}
	if _, err := api.SetTerms(t.Context(), moveEarlier); err != nil {
		t.Fatal(err)
	}
	form, _ = api.Form(t.Context(), "home")
	collapse := form.Edit
	collapse.Rate, collapse.RateKind = &rate7, loans.RateWasWrong
	if prev, err := api.PreviewTerms(t.Context(), collapse.Terms); err != nil || prev.Months != 12 {
		t.Fatalf("preview collapsing to uniform 7%% = %+v, %v; want 12 months", prev, err)
	}
	if _, err := api.SetTerms(t.Context(), collapse); err != nil {
		t.Fatal(err)
	}

	// Edge cases for PreviewTerms and UseEstimate: nil rate, invalid rate, no-op terms, non-rate change,
	// missing account, zero month, and already app-booked month.
	form, _ = api.Form(t.Context(), "home")
	nilRate := form.Terms
	nilRate.Rate = nil
	if prev, err := api.PreviewTerms(t.Context(), nilRate); err != nil || !prev.NeedsRateChoice {
		t.Fatalf("preview nil rate = %+v, %v; want NeedsRateChoice", prev, err)
	}
	badRate, _ := money.Percent(150)
	overRate := form.Terms
	overRate.Rate = &badRate
	if _, err := api.PreviewTerms(t.Context(), overRate); err == nil {
		t.Fatal("preview >100%% rate succeeded")
	}
	if prev, err := api.PreviewTerms(t.Context(), form.Terms); err != nil || prev.Months != 0 || !prev.OwedChange.IsZero() {
		t.Fatalf("preview unchanged = %+v, %v", prev, err)
	}
	dueOnly := form.Terms
	dueOnly.DueDay = ptr(10)
	if prev, err := api.PreviewTerms(t.Context(), dueOnly); err != nil || prev.Months != 0 {
		t.Fatalf("preview dueDay only = %+v, %v", prev, err)
	}
	if _, err := api.UseEstimate(t.Context(), "missing", on(5, 5)); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("UseEstimate missing: %v", err)
	}
	if rec, err := api.UseEstimate(t.Context(), "home", time.Time{}); err != nil || rec.Changed() {
		t.Errorf("UseEstimate zero month: %+v, %v", rec, err)
	}
	if rec, err := api.UseEstimate(t.Context(), "home", on(5, 5)); err != nil || rec.Changed() {
		t.Errorf("UseEstimate already app-booked: %+v, %v", rec, err)
	}
}

// Interest that somebody turned into money coming in, with a category for income, gives the next interest
// neither its category nor its direction.
func TestInterestTurnedIntoIncomeSaysNothingAboutTheNext(t *testing.T) {
	f := household(t, carLoan())
	kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "interest", Name: "Interest", Kind: domain.KindExpense}, domain.Category{ID: "job", Name: "Job", Kind: domain.KindIncome})
	category := func(id, category string, amount int64) {
		for _, row := range kerneltest.All(t, f, kernel.Transactions) {
			if row.ID == id {
				row.CategoryID, row.Amount = category, usd(amount)
				change(t, f, []domain.Transaction{row})
			}
		}
	}
	change(t, f, pays("p0", "car", on(4, 5), 620_00))
	category("loan-interest-car-2026-04", "interest", -99_90)
	change(t, f, pays("p1", "car", on(5, 5), 620_00))
	category(may, "job", 203_97)
	change(t, f, pays("p2", "car", on(6, 5), 620_00))
	for _, row := range kerneltest.All(t, f, kernel.Transactions) {
		if row.ID == june && (row.CategoryID != "interest" || !row.Amount.IsNegative()) {
			t.Errorf("got %+v", row)
		}
	}
	if _, booked := extras(t, f, "car")[june]; !booked {
		t.Error("no interest in June")
	}
}

// No rate is not a rate of zero: who clears the field changes the rate, and who types the same one again does not.
func TestARateDiffersFromTheOneOnRecord(t *testing.T) {
	rate := func(value float64) *money.Rate {
		r, err := money.Percent(value)
		if err != nil {
			t.Fatal(err)
		}
		return &r
	}
	for _, test := range []struct {
		now, typed *money.Rate
		want       bool
	}{
		{nil, nil, false}, {rate(5), rate(5.0), false}, {rate(0), rate(0), false},
		{nil, rate(0), true}, {rate(0), nil, true}, {rate(5), rate(5.5), true},
	} {
		var form loans.Form
		form.Rate = test.now
		if got := form.RateDiffers(test.typed); got != test.want {
			t.Errorf("%v after %v differs: %v", test.typed, test.now, got)
		}
	}
}

// Marking a loan bill paid can shift an existing payment onto the next due date, so loans.bookShares
// must rebook interest in the same transaction (and Undo must restore the prior booking).
func TestMarkingLoanBillPaidRebooksShiftedDueInterest(t *testing.T) {
	f := household(t, carLoan())
	// Two payments: 04-05 pays April's due; 06-03 initially pays missed May's due.
	change(t, f, pays("p1", "car", on(4, 5), 620_00))
	change(t, f, pays("p2", "car", on(6, 3), 200_00))

	before := extras(t, f, "car")
	if _, ok := before[may]; !ok {
		t.Fatalf("expected May interest before marking May paid, got %v", before)
	}
	if _, ok := before[june]; ok {
		t.Fatalf("unexpected June interest before marking May paid, got %v", before)
	}

	// Mark May 5 paid on June 5 via bills.PaidKey (just as Recurring.MarkPaid does).
	raw, err := bills.MarkPaid("", "car", on(5, 5), bills.PaidAt(on(6, 5), on(6, 5)))
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := f.Do(t.Context(), kernel.Command{Name: "test.mark-bill-paid", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.SetValue(tx, kernel.Values, bills.PaidKey, raw)
	}})
	if err != nil {
		t.Fatal(err)
	}

	after := extras(t, f, "car")
	if _, ok := after[may]; ok {
		t.Fatalf("expected May interest removed after marking May paid, got %v", after)
	}
	if _, ok := after[june]; !ok {
		t.Fatalf("expected June interest booked after marking May paid shifted p2 to June, got %v", after)
	}

	// Undo restores the prior May interest and removes June interest.
	if _, err := f.Undo(t.Context(), receipt); err != nil {
		t.Fatal(err)
	}
	undone := extras(t, f, "car")
	if !reflect.DeepEqual(undone, before) {
		t.Fatalf("after Undo got %v, want %v", undone, before)
	}
}

func TestUseEstimateWithLegacyPaymentMonthShareDoesNotDoubleCharge(t *testing.T) {
	car := carLoan()
	apr := 12.0
	car.InterestRateAPR = &apr
	car.OpeningBalance = usd(-10_000_00)
	car.DueDayOfMonth = 10
	car.MinPayment = usd(500_00)
	car.BalanceAsOf = time.Date(2025, 12, 15, 0, 0, 0, 0, time.UTC)
	f := household(t, car)
	api := loans.New(f.Kernel)
	// Due-day loan (due on the 10th) confirmed Dec 15 and paid early on Dec 29, 2025 for the
	// Jan 10, 2026 due date, with a legacy payment-month interest entry (loan-interest-car-2025-12).
	dec29 := time.Date(2025, 12, 29, 0, 0, 0, 0, time.UTC)
	jan10 := time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC)
	legacyID := "loan-interest-car-2025-12"
	legacyRow := domain.Transaction{ID: legacyID, AccountID: "car", Date: dec29, Desc: "Interest, estimated", Amount: usd(-100_00)}
	kerneltest.Seed(t, f, kernel.Transactions, append(pays("p-early", "car", dec29, 500_00), legacyRow)...)
	// Calling UseEstimate for Jan 2026 must see the legacy entry already claimed by Jan's anchor and
	// must not create a second interest entry (loan-interest-car-2026-01).
	rec, err := api.UseEstimate(t.Context(), "car", jan10)
	if err != nil {
		t.Fatal(err)
	}
	if rec.Changed() {
		t.Fatalf("UseEstimate created duplicate interest for legacy payment-month share: %v", extras(t, f, "car"))
	}
	// If a person edited the legacy entry, UseEstimate restores it in place without duplicating it.
	edited := legacyRow
	edited.Amount = usd(-75_00)
	edited.ShareSource = domain.ShareByPerson
	change(t, f, []domain.Transaction{edited})
	if _, err := api.UseEstimate(t.Context(), "car", jan10); err != nil {
		t.Fatal(err)
	}
	got := extras(t, f, "car")
	if len(got) != 1 || got[legacyID] != -100_00 {
		t.Fatalf("after UseEstimate on edited legacy share: got %v, want single %s=-10000", got, legacyID)
	}
}

// TestShiftedInterestPreservesNotePayeeTags pins F2: when an earlier payment shifts an existing
// interest entry's due-date ID to the next month, user-authored metadata (Payee, Note, Tags,
// CategoryID, MemberIDs, Custom, ExcludeFromReports) must survive on the shifted entry, and
// exact Undo/Redo must restore everything cleanly.
func TestShiftedInterestPreservesNotePayeeTags(t *testing.T) {
	car := carLoan()
	car.OpeningBalance = usd(-10_000_00)
	car.BalanceAsOf = on(1, 15)
	car.InterestRateAPR = ptr(12.0)
	car.MinPayment = usd(200_00)
	car.DueDayOfMonth = 15
	f := household(t, car)
	jan15, feb15, feb28 := on(1, 15), on(2, 15), on(2, 28)
	rowOf := func(id string) domain.Transaction {
		t.Helper()
		var out domain.Transaction
		var found bool
		if _, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (struct{}, error) {
			var err error
			out, found, err = kernel.Get(r, kernel.Transactions, id)
			return struct{}{}, err
		}); err != nil || !found {
			t.Fatalf("row %s: found=%v err=%v", id, found, err)
		}
		return out
	}

	change(t, f, pays("p1", "car", jan15, 200_00))
	change(t, f, pays("p3", "car", feb28, 200_00))

	const febID = "loan-interest-car-2026-02"
	const marID = "loan-interest-car-2026-03"
	edited := rowOf(febID)
	edited.Payee = "My Lender"
	edited.Note = "Important tax note"
	edited.Tags = []string{"tax-deductible"}
	edited.CategoryID = "cat-int"
	edited.MemberIDs = []string{"m-alice"}
	edited.Custom = map[string]any{"ref": "L-1"}
	edited.ExcludeFromReports = true
	change(t, f, []domain.Transaction{edited})

	before := f.Store.Dump()
	rec := change(t, f, pays("p2", "car", feb15, 200_00))

	got := rowOf(marID)
	if got.Payee != "My Lender" || got.Note != "Important tax note" || !slices.Equal(got.Tags, []string{"tax-deductible"}) ||
		got.CategoryID != "cat-int" || !slices.Equal(got.MemberIDs, []string{"m-alice"}) ||
		got.Custom["ref"] != "L-1" || !got.ExcludeFromReports {
		t.Fatalf("shifted %s lost metadata: payee=%q note=%q tags=%v cat=%q members=%v custom=%v excl=%v",
			marID, got.Payee, got.Note, got.Tags, got.CategoryID, got.MemberIDs, got.Custom, got.ExcludeFromReports)
	}

	after := f.Store.Dump()
	back, err := f.Undo(t.Context(), rec)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before["transactions"], f.Store.Dump()["transactions"]) {
		t.Fatalf("Undo did not restore transactions exactly")
	}
	if _, err := f.Undo(t.Context(), back); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(after["transactions"], f.Store.Dump()["transactions"]) {
		t.Fatalf("Redo did not restore transactions exactly")
	}
}
