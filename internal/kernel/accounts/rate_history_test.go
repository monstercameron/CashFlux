// SPDX-License-Identifier: MIT

package accounts_test

import (
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/repay"
)

func aprPtr(v float64) *float64 { return &v }

func loadAccount(t *testing.T, f *kerneltest.Fixture, id string) domain.Account {
	t.Helper()
	got, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (domain.Account, error) {
		return kernel.Require(r, kernel.Accounts, id)
	})
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func seedLoanWithInterest(t *testing.T, loan domain.Account) (*kerneltest.Fixture, accounts.API) {
	t.Helper()
	f := kerneltest.New(t)
	api := accounts.New(f.Kernel)
	checking := domain.Account{
		ID: "bank", Name: "Checking", OwnerID: domain.GroupOwnerID, Type: domain.TypeChecking, Class: domain.ClassAsset,
		Currency: "USD", OpeningBalance: money.New(500000, "USD"),
	}
	kerneltest.Seed(t, f, kernel.Accounts, checking, loan)
	jan := time.Date(2026, time.January, 15, 0, 0, 0, 0, time.UTC)
	feb := time.Date(2026, time.February, 15, 0, 0, 0, 0, time.UTC)
	mar := time.Date(2026, time.March, 15, 0, 0, 0, 0, time.UTC)
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "p-jan", AccountID: loan.ID, Date: jan, Amount: money.New(30000, "USD"), TransferAccountID: "bank", TransferGroupID: "tr-jan"},
		domain.Transaction{ID: "p-jan-out", AccountID: "bank", Date: jan, Amount: money.New(-30000, "USD"), TransferAccountID: loan.ID, TransferGroupID: "tr-jan"},
		domain.Transaction{ID: repay.ShareID(repay.InterestPrefix, loan.ID, jan), AccountID: loan.ID, Date: jan, Amount: money.New(-5000, "USD")},
		domain.Transaction{ID: "p-feb", AccountID: loan.ID, Date: feb, Amount: money.New(30000, "USD"), TransferAccountID: "bank", TransferGroupID: "tr-feb"},
		domain.Transaction{ID: "p-feb-out", AccountID: "bank", Date: feb, Amount: money.New(-30000, "USD"), TransferAccountID: loan.ID, TransferGroupID: "tr-feb"},
		domain.Transaction{ID: repay.ShareID(repay.InterestPrefix, loan.ID, feb), AccountID: loan.ID, Date: feb, Amount: money.New(-4875, "USD")},
		domain.Transaction{ID: "p-mar", AccountID: loan.ID, Date: mar, Amount: money.New(30000, "USD"), TransferAccountID: "bank", TransferGroupID: "tr-mar"},
		domain.Transaction{ID: "p-mar-out", AccountID: "bank", Date: mar, Amount: money.New(-30000, "USD"), TransferAccountID: loan.ID, TransferGroupID: "tr-mar"},
		domain.Transaction{ID: repay.ShareID(repay.InterestPrefix, loan.ID, mar), AccountID: loan.ID, Date: mar, Amount: money.New(-4750, "USD")},
	)
	return f, api
}

func hasProblem(err error, field, code string) bool {
	var inv *kernel.InvalidError
	if !errors.As(err, &inv) {
		return false
	}
	for _, p := range inv.Problems {
		if p.Field == field && p.Code == code {
			return true
		}
	}
	return false
}

func TestEditLoanWithoutHistoryRefusesSilentRecalcAndSupportsDatedChange(t *testing.T) {
	loan := domain.Account{
		ID: "loan-1", Name: "Car loan", OwnerID: domain.GroupOwnerID, Type: domain.TypeLoan, Class: domain.ClassLiability,
		Currency: "USD", LiabilitySign: domain.LiabilityNegativeOwed,
		OpeningBalance: money.New(-1000000, "USD"), MinPayment: money.New(30000, "USD"),
	}.WithRateAPR(6)
	f, api := seedLoanWithInterest(t, loan)
	form, err := api.Form(t.Context(), "loan-1")
	if err != nil {
		t.Fatal(err)
	}
	if !form.HasBookedInterest {
		t.Fatal("HasBookedInterest = false, want true")
	}
	// Fault 1: changing the rate without choosing RateKind must be refused.
	e := form.Edit
	e.APR = aprPtr(9)
	prev, err := api.PreviewEdit(t.Context(), e)
	if err != nil || !prev.NeedsRateChoice {
		t.Fatalf("PreviewEdit unchosen = (%+v, %v), want NeedsRateChoice=true", prev, err)
	}
	before := f.Store.Dump()
	if _, err := api.Edit(t.Context(), e); !hasProblem(err, "rateKind", accounts.ProblemRateKind) {
		t.Fatalf("Edit without RateKind = %v, want rateKind/%s", err, accounts.ProblemRateKind)
	}
	if !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Fatal("refused edit mutated store")
	}

	// Nobody is asked since when an impossible rate holds.
	impossible := e
	impossible.APR = aprPtr(9000)
	if _, err := api.Edit(t.Context(), impossible); !slices.Equal(problemCodes(t, err), []string{"apr=" + accounts.ProblemRange}) {
		t.Fatalf("an impossible rate: %v", err)
	}

	// Choosing RateChanged from March 1 only affects March (1 month), not Jan/Feb.
	e.RateKind = accounts.RateChanged
	e.RateFrom = time.Date(2026, time.March, 1, 0, 0, 0, 0, time.UTC)
	prev, err = api.PreviewEdit(t.Context(), e)
	if err != nil || prev.NeedsRateChoice || prev.Months != 1 || !prev.OwedChange.IsPositive() {
		t.Fatalf("PreviewEdit RateChanged = (%+v, %v), want Months=1, OwedChange>0", prev, err)
	}
	rec, err := api.Edit(t.Context(), e)
	if err != nil {
		t.Fatalf("Edit RateChanged: %v", err)
	}
	saved := loadAccount(t, f, "loan-1")
	if got, _ := saved.RateAPROn(time.Date(2026, time.February, 15, 0, 0, 0, 0, time.UTC)); got != 6 {
		t.Fatalf("Feb effective rate = %v, want 6", got)
	}
	if got, _ := saved.RateAPROn(time.Date(2026, time.March, 15, 0, 0, 0, 0, time.UTC)); got != 9 {
		t.Fatalf("Mar effective rate = %v, want 9", got)
	}
	if _, err := f.Kernel.Undo(t.Context(), rec); err != nil {
		t.Fatalf("Undo: %v", err)
	}
	if !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Fatal("Undo did not restore exact store")
	}
}

func TestEditLoanWithHistoryShowsTodayAndUpdatesEffectiveRate(t *testing.T) {
	// Today in kerneltest is 2026-03-18.
	loan := domain.Account{
		ID: "loan-1", Name: "Car loan", OwnerID: domain.GroupOwnerID, Type: domain.TypeLoan, Class: domain.ClassLiability,
		Currency: "USD", LiabilitySign: domain.LiabilityNegativeOwed,
		OpeningBalance: money.New(-1000000, "USD"), MinPayment: money.New(30000, "USD"),
	}.WithRateAPR(5).
		WithRateChange(6, time.Date(2026, time.February, 1, 0, 0, 0, 0, time.UTC)).
		WithRateChange(7, time.Date(2026, time.June, 1, 0, 0, 0, 0, time.UTC))
	f, api := seedLoanWithInterest(t, loan)
	form, err := api.Form(t.Context(), "loan-1")
	if err != nil {
		t.Fatal(err)
	}
	// Fault 2a: Form must show today's effective rate (6), not the future dated rate (7).
	if form.APR == nil || *form.APR != 6 {
		t.Fatalf("Form.APR = %v, want 6 (today's effective rate)", form.APR)
	}
	// Editing only Name keeps RateHistory (including future June 7%) intact.
	rename := form.Edit
	rename.Name = "Blue car loan"
	if _, err := api.Edit(t.Context(), rename); err != nil {
		t.Fatalf("rename edit: %v", err)
	}
	renamed := loadAccount(t, f, "loan-1")
	if got, _ := renamed.RateAPROn(time.Date(2026, time.June, 15, 0, 0, 0, 0, time.UTC)); got != 7 {
		t.Fatalf("rename lost future rate: got %v, want 7", got)
	}
	// Fault 2b: Changing APR to 6.5 with RateChanged updates RateHistory so RateAPROn(today) sees 6.5.
	form, _ = api.Form(t.Context(), "loan-1")
	changed := form.Edit
	changed.APR = aprPtr(6.5)
	changed.RateKind = accounts.RateChanged
	changed.RateFrom = time.Date(2026, time.March, 1, 0, 0, 0, 0, time.UTC)
	if _, err := api.Edit(t.Context(), changed); err != nil {
		t.Fatalf("dated rate edit: %v", err)
	}
	after := loadAccount(t, f, "loan-1")
	if got, _ := after.RateAPROn(time.Date(2026, time.March, 18, 0, 0, 0, 0, time.UTC)); got != 6.5 {
		t.Fatalf("effective rate on today = %v, want 6.5", got)
	}
	if got, _ := after.RateAPROn(time.Date(2026, time.February, 15, 0, 0, 0, 0, time.UTC)); got != 6 {
		t.Fatalf("Feb effective rate = %v, want 6", got)
	}
	// RateWasWrong replaces history everywhere via WithCorrectedRate.
	form, _ = api.Form(t.Context(), "loan-1")
	wrong := form.Edit
	wrong.APR = aprPtr(4.5)
	wrong.RateKind = accounts.RateWasWrong
	if _, err := api.Edit(t.Context(), wrong); err != nil {
		t.Fatalf("corrected rate edit: %v", err)
	}
	corrected := loadAccount(t, f, "loan-1")
	if len(corrected.RateHistory) != 0 {
		t.Fatalf("RateWasWrong left RateHistory = %+v, want nil", corrected.RateHistory)
	}
	if got, _ := corrected.RateAPROn(time.Date(2026, time.January, 15, 0, 0, 0, 0, time.UTC)); got != 4.5 {
		t.Fatalf("Jan effective rate after correction = %v, want 4.5", got)
	}
}

func TestEditCardAndBlankRateWithAndWithoutBookedInterest(t *testing.T) {
	f := kerneltest.New(t)
	api := accounts.New(f.Kernel)
	// A card that somehow carried an old RateHistory asks nothing and uses WithCorrectedRate.
	card := domain.Account{
		ID: "card-1", Name: "Rewards Card", OwnerID: domain.GroupOwnerID, Type: domain.TypeCreditCard, Class: domain.ClassLiability,
		Currency: "USD", LiabilitySign: domain.LiabilityNegativeOwed,
		OpeningBalance: money.New(-50000, "USD"),
	}.WithRateAPR(19).WithRateChange(21, time.Date(2026, time.February, 1, 0, 0, 0, 0, time.UTC))
	kerneltest.Seed(t, f, kernel.Accounts, card)

	form, err := api.Form(t.Context(), "card-1")
	if err != nil {
		t.Fatal(err)
	}
	if form.HasBookedInterest {
		t.Fatal("card has HasBookedInterest = true")
	}
	e := form.Edit
	e.APR = aprPtr(24)
	if _, err := api.Edit(t.Context(), e); err != nil {
		t.Fatalf("card rate edit without RateKind: %v", err)
	}
	saved := loadAccount(t, f, "card-1")
	if len(saved.RateHistory) != 0 {
		t.Fatalf("card kept old RateHistory: %+v", saved.RateHistory)
	}
	if got, ok := saved.RateAPROn(time.Date(2026, time.March, 18, 0, 0, 0, 0, time.UTC)); !ok || got != 24 {
		t.Fatalf("card effective rate = (%v, %v), want (24, true)", got, ok)
	}
	// Blank rate on card clears both InterestRateAPR and RateHistory without asking.
	form, _ = api.Form(t.Context(), "card-1")
	blankCard := form.Edit
	blankCard.APR = nil
	if _, err := api.Edit(t.Context(), blankCard); err != nil {
		t.Fatalf("blank card rate: %v", err)
	}
	cleared := loadAccount(t, f, "card-1")
	if _, ok := cleared.RateAPROn(time.Date(2026, time.March, 18, 0, 0, 0, 0, time.UTC)); ok {
		t.Fatalf("blank card rate still has rate: %+v", cleared)
	}

	// Blank rate on a loan with booked interest: unchosen refused, RateChanged refused, RateWasWrong clears.
	loan := domain.Account{
		ID: "loan-blank", Name: "Student loan", OwnerID: domain.GroupOwnerID, Type: domain.TypeLoan, Class: domain.ClassLiability,
		Currency: "USD", LiabilitySign: domain.LiabilityNegativeOwed,
		OpeningBalance: money.New(-1000000, "USD"), MinPayment: money.New(30000, "USD"),
	}.WithRateAPR(6)
	lf, lapi := seedLoanWithInterest(t, loan)
	lform, _ := lapi.Form(t.Context(), "loan-blank")
	blankLoan := lform.Edit
	blankLoan.APR = nil
	if _, err := lapi.Edit(t.Context(), blankLoan); !hasProblem(err, "rateKind", accounts.ProblemRateKind) {
		t.Fatalf("blank loan rate unchosen = %v, want rateKind/%s", err, accounts.ProblemRateKind)
	}
	blankLoan.RateKind = accounts.RateChanged
	if _, err := lapi.Edit(t.Context(), blankLoan); !hasProblem(err, "apr", accounts.ProblemMissing) {
		t.Fatalf("blank loan rate with RateChanged = %v, want apr/%s", err, accounts.ProblemMissing)
	}
	blankLoan.RateKind = accounts.RateWasWrong
	before := lf.Store.Dump()
	rec, err := lapi.Edit(t.Context(), blankLoan)
	if err != nil {
		t.Fatalf("blank loan rate with RateWasWrong: %v", err)
	}
	clearedLoan := loadAccount(t, lf, "loan-blank")
	if _, ok := clearedLoan.RateAPROn(time.Date(2026, time.March, 18, 0, 0, 0, 0, time.UTC)); ok {
		t.Fatalf("cleared loan still has rate: %+v", clearedLoan)
	}
	if _, err := lf.Kernel.Undo(t.Context(), rec); err != nil {
		t.Fatalf("Undo blank loan rate: %v", err)
	}
	if !reflect.DeepEqual(before, lf.Store.Dump()) {
		t.Fatal("Undo blank loan rate did not restore exact store")
	}
}

func TestPreviewEditWithBalanceUpdateCoversConfirmationAndErrors(t *testing.T) {
	loan := domain.Account{
		ID: "loan-bal", Name: "Auto loan", OwnerID: domain.GroupOwnerID, Type: domain.TypeLoan, Class: domain.ClassLiability,
		Currency: "USD", LiabilitySign: domain.LiabilityNegativeOwed,
		OpeningBalance: money.New(-1000000, "USD"), MinPayment: money.New(30000, "USD"),
	}.WithRateAPR(6)
	f, api := seedLoanWithInterest(t, loan)
	form, err := api.Form(t.Context(), "loan-bal")
	if err != nil {
		t.Fatal(err)
	}

	// Confirming the balance on today (2026-03-18) protects Jan/Feb/Mar (all before Mar 18).
	e := form.Edit
	e.APR = aprPtr(9)
	e.RateKind = accounts.RateWasWrong
	bal := accounts.BalanceUpdate{EntryID: "bal-1", Target: money.New(920000, "USD"), Owed: true}
	e.Balance = &bal
	prev, err := api.PreviewEdit(t.Context(), e)
	if err != nil {
		t.Fatalf("PreviewEdit with balance: %v", err)
	}
	if prev.Months != 0 || !prev.OwedChange.IsZero() {
		t.Fatalf("PreviewEdit with balance = %+v, want 0 months and 0 owed change", prev)
	}

	// Invalid balance (future day) is rejected in PreviewEdit just as in Edit.
	badDay := accounts.BalanceUpdate{EntryID: "bal-bad", Target: money.New(920000, "USD"), Owed: true, Day: time.Date(2026, time.April, 1, 0, 0, 0, 0, time.UTC)}
	eBad := e
	eBad.Balance = &badDay
	if _, err := api.PreviewEdit(t.Context(), eBad); !hasProblem(err, "day", accounts.ProblemFutureBalance) {
		t.Fatalf("PreviewEdit future balance = %v, want day/%s", err, accounts.ProblemFutureBalance)
	}

	// Missing category on balance update returns ErrNotFound just as in Edit.
	badCat := accounts.BalanceUpdate{EntryID: "bal-cat", Target: money.New(920000, "USD"), Owed: true, CategoryID: "missing-cat"}
	eCat := e
	eCat.Balance = &badCat
	if _, err := api.PreviewEdit(t.Context(), eCat); !errors.Is(err, kernel.ErrNotFound) {
		t.Fatalf("PreviewEdit missing category = %v, want ErrNotFound", err)
	}

	// Repeated balance update (already saved) does not pretend to re-confirm.
	if _, err := api.SetBalance(t.Context(), "loan-bal", bal); err != nil {
		t.Fatalf("SetBalance: %v", err)
	}
	// Add a future payment in April (after today Mar 18) with booked interest, and preview changing
	// the balance again on the same frozen clock timestamp so rowsChanged + equal BalanceAsOf runs.
	aprDay := time.Date(2026, time.April, 15, 0, 0, 0, 0, time.UTC)
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "p-apr", AccountID: "loan-bal", Date: aprDay, Amount: money.New(30000, "USD"), TransferAccountID: "bank", TransferGroupID: "tr-apr"},
		domain.Transaction{ID: "p-apr-out", AccountID: "bank", Date: aprDay, Amount: money.New(-30000, "USD"), TransferAccountID: "loan-bal", TransferGroupID: "tr-apr"},
		domain.Transaction{ID: repay.ShareID(repay.InterestPrefix, "loan-bal", aprDay), AccountID: "loan-bal", Date: aprDay, Amount: money.New(-4600, "USD")},
	)
	form2, err := api.Form(t.Context(), "loan-bal")
	if err != nil {
		t.Fatal(err)
	}
	// Repeating the exact same balance update changes nothing.
	eRep := form2.Edit
	eRep.Balance = &bal
	prevRep, err := api.PreviewEdit(t.Context(), eRep)
	if err != nil || prevRep.Months != 0 || !prevRep.OwedChange.IsZero() {
		t.Fatalf("PreviewEdit repeated balance = (%+v, %v), want 0", prevRep, err)
	}
	// Changing balance to $8,000 owed on the same frozen timestamp updates April's interest.
	balNew := accounts.BalanceUpdate{EntryID: "bal-2", Target: money.New(800000, "USD"), Owed: true}
	eNew := form2.Edit
	eNew.Balance = &balNew
	prevNew, err := api.PreviewEdit(t.Context(), eNew)
	if err != nil || prevNew.Months != 1 || prevNew.OwedChange.Amount != -600 {
		t.Fatalf("PreviewEdit balance-only on frozen clock = (%+v, %v), want Months=1 OwedChange=-600", prevNew, err)
	}
}

// No rate is not a rate of zero: who clears the field changes the rate, and who types the same one again does not.
func TestARateDiffersFromTheOneOnRecord(t *testing.T) {
	percent := func(value float64) *float64 { return &value }
	for _, test := range []struct {
		now, typed *float64
		want       bool
	}{
		{nil, nil, false}, {percent(5), percent(5), false}, {percent(0), percent(0), false},
		{nil, percent(0), true}, {percent(0), nil, true}, {percent(5), percent(5.5), true},
	} {
		var form accounts.Form
		form.APR = test.now
		if got := form.RateDiffers(test.typed); got != test.want {
			t.Errorf("%v after %v differs: %v", test.typed, test.now, got)
		}
	}
}
