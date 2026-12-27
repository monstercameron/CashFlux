// SPDX-License-Identifier: MIT

package loans_test

import (
	"errors"
	"reflect"
	"testing"
	"time"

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
	change(t, f, pays("more", "car", on(6, 19), 100_00))
	expect(t, f, "more in the same month", map[string]int64{may: -99_90, june: -96_69})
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
	change(t, f, pays("p2", "car", on(5, 25), 100_00))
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
	change(t, f, pays("p3", "car", on(6, 15), 50_00))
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

// Changing loan terms via SetTerms recalculates un-cleared booked interest, removes it at 0%, and
// leaves cleared (statement-matched) entries untouched.
func TestChangingLoanTermsRecalculatesBookedInterest(t *testing.T) {
	f := household(t, carLoan())
	api := loans.New(f.Kernel)
	change(t, f, pays("pApr", "car", on(4, 5), 620_00))
	change(t, f, pays("pMay", "car", on(5, 5), 620_00))
	expect(t, f, "at 7.4%", map[string]int64{april: -99_90, may: -96_69})

	// Change rate to 6.0%: April = $81.00 (on $16,200), May = $78.31 (on $15,661.00).
	form, err := api.Form(t.Context(), "car")
	if err != nil {
		t.Fatal(err)
	}
	rate6, err := money.Percent(6.0)
	if err != nil {
		t.Fatal(err)
	}
	form.Edit.Rate = &rate6
	if _, err := api.SetTerms(t.Context(), form.Edit); err != nil {
		t.Fatal(err)
	}
	expect(t, f, "at 6.0%", map[string]int64{april: -81_00, may: -78_31})

	// Clear April so statement-matched history stays fixed, then set rate to 0%: April stays, May goes.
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
	if _, err := api.SetTerms(t.Context(), form.Edit); err != nil {
		t.Fatal(err)
	}
	expect(t, f, "at 0% with cleared April", map[string]int64{april: -81_00})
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

// If a backdated payment pays off the loan completely, later booked interest drops to zero and is removed.
func TestEarlierPayoffRemovesLaterInterest(t *testing.T) {
	f := household(t, carLoan())
	change(t, f, pays("pJun", "car", on(6, 5), 620_00))
	expect(t, f, "June alone", map[string]int64{june: -99_90})

	change(t, f, pays("pMay", "car", on(5, 5), 16500_00))
	expect(t, f, "paid off in May", map[string]int64{may: -99_90})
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
				return change(t, f, pays("pMay2", "car", on(5, 20), 50_00))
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
