// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/GoWebComponents/v8/testkit/render"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// An account card carries the balance and, beside it, the cleared-only figure. That second number
// is a reconciliation aid. An account nobody reconciles, such as a utility shell, shows no cleared
// figure, because beside the balance it would read as a second claim about what is owed. An account
// that is reconciled keeps the figure.

func clearedMeta(t *testing.T, f *render.Fixture, acc domain.Account, balance, cleared money.Money) string {
	t.Helper()
	// AccountRow owns hooks, so it must be MOUNTED as a component; calling the
	// function directly panics in the reconciler with no current fiber.
	f.Render(ui.CreateElement(AccountRow, accountRowProps{Account: acc, Balance: balance, Cleared: cleared}))
	return f.Text()
}

func utilityShell() domain.Account {
	return domain.Account{
		ID: "fpl", Name: "FPL", OwnerID: "m1", Scope: domain.ScopeIndividual,
		Class: domain.ClassLiability, Type: domain.TypeUtilities, Currency: "USD",
	}
}

// A utility shell that sits at $0 shows no cleared figure, even when its cleared balance is $120.00.
func TestUtilityShellDoesNotShowAClearedFigure(t *testing.T) {
	f := render.New(t)
	got := clearedMeta(t, f, utilityShell(), money.New(0, "USD"), money.New(12000, "USD"))
	if strings.Contains(strings.ToLower(got), "cleared") {
		t.Errorf("a utility shell showed a cleared figure:\n%s", got)
	}
	if strings.Contains(got, "120.00") {
		t.Errorf("the card states $120.00 on an account that owes nothing:\n%s", got)
	}
}

// The suppression is about the account having no statement, not about the balance
// happening to be zero — a utility shell mid-cycle has the same problem.
func TestUtilityShellWithABalanceStillShowsNoClearedFigure(t *testing.T) {
	f := render.New(t)
	got := clearedMeta(t, f, utilityShell(), money.New(9000, "USD"), money.New(12000, "USD"))
	if strings.Contains(strings.ToLower(got), "cleared") {
		t.Errorf("a utility shell with a balance showed a cleared figure:\n%s", got)
	}
}

// A checking account is reconciled against statements, so it keeps its cleared figure.
func TestCheckingStillShowsItsClearedFigure(t *testing.T) {
	chk := domain.Account{
		ID: "chk", Name: "Checking", OwnerID: "m1", Scope: domain.ScopeIndividual,
		Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD",
	}
	f := render.New(t)
	got := clearedMeta(t, f, chk, money.New(500000, "USD"), money.New(449395, "USD"))
	if !strings.Contains(strings.ToLower(got), "cleared") {
		t.Errorf("a checking account lost its cleared figure:\n%s", got)
	}
	if !strings.Contains(got, "4,493.95") {
		t.Errorf("the cleared figure is missing or misformatted:\n%s", got)
	}
}

// An overpaid card is money the lender owes the household. The card displays it as a credit, not as
// more debt, whichever sign the account stores its debt in.
func TestOverpaidCardReadsAsACreditNotMoreDebt(t *testing.T) {
	f := render.New(t)
	for _, acc := range []domain.Account{
		{ // stores debt positive; overpaid, so the balance went negative
			ID: "c1", Name: "Card", OwnerID: "m1", Scope: domain.ScopeIndividual,
			Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD",
			OpeningBalance: money.New(50000, "USD"),
		},
		{ // stores debt negative; overpaid, so the balance went positive
			ID: "c2", Name: "Card", OwnerID: "m1", Scope: domain.ScopeIndividual,
			Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD",
			OpeningBalance: money.New(-50000, "USD"),
		},
	} {
		overpaid := money.New(-2500, "USD")
		if acc.OpeningBalance.Amount < 0 {
			overpaid = money.New(2500, "USD")
		}
		f.Render(ui.CreateElement(AccountRow, accountRowProps{Account: acc, Balance: overpaid, Cleared: overpaid}))
		got := f.Text()
		if strings.Contains(got, "($25.00)") || strings.Contains(got, "-$25.00") || strings.Contains(got, "−$25.00") {
			t.Errorf("an overpaid card (opening %d) reads as debt:\n%s", acc.OpeningBalance.Amount, got)
		}
		if !strings.Contains(got, "25.00") {
			t.Errorf("the credit balance is missing entirely (opening %d):\n%s", acc.OpeningBalance.Amount, got)
		}
	}
}

func TestAccountRowRespectsAccountTypeArchetypes(t *testing.T) {
	f := render.New(t)
	aprCard := 24.99
	aprLoan := 6.5

	// Monthly bill (utility) shows "Monthly bill", monthly amount, and due day — distinct from loans/cards.
	bill := domain.Account{
		ID: "u-bill", Name: "City Power", OwnerID: "m1", Scope: domain.ScopeShared,
		Class: domain.ClassLiability, Type: domain.TypeUtilities, Currency: "USD",
		MinPayment: money.New(14500, "USD"), DueDayOfMonth: 15,
	}
	f.Render(ui.CreateElement(AccountRow, accountRowProps{Account: bill, Balance: money.New(0, "USD")}))
	got := f.Text()
	for _, want := range []string{"Monthly bill", "$145.00/mo", "Due 15th"} {
		if !strings.Contains(got, want) {
			t.Errorf("utility bill row missing %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "Installment loan") || strings.Contains(got, "Monthly statement") {
		t.Errorf("utility bill row mislabeled as loan/statement:\n%s", got)
	}

	// Credit card shows "Monthly statement", utilization meter chip, min payment, APR, and due day without redundant subtitle text.
	card := domain.Account{
		ID: "cc-1", Name: "Rewards Card", OwnerID: "m1", Scope: domain.ScopeShared,
		Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD",
		CreditLimit: money.New(1000000, "USD"), MinPayment: money.New(20000, "USD"),
		InterestRateAPR: &aprCard, DueDayOfMonth: 22,
	}
	f.Render(ui.CreateElement(AccountRow, accountRowProps{Account: card, Balance: money.New(-800000, "USD")}))
	got = f.Text()
	for _, want := range []string{"Monthly statement", "80% of $10,000.00", "Min $200.00/mo", "24.99% APR", "Due 22nd"} {
		if !strings.Contains(got, want) {
			t.Errorf("credit card row missing %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "of limit used") {
		t.Errorf("credit card subtitle repeats utilization already shown in specs strip:\n%s", got)
	}

	// Installment loan shows "Installment loan", monthly payment, APR, due day, and term.
	loan := domain.Account{
		ID: "ln-1", Name: "Auto Loan", OwnerID: "m1", Scope: domain.ScopeIndividual,
		Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD",
		MinPayment: money.New(45000, "USD"), InterestRateAPR: &aprLoan, DueDayOfMonth: 5, TermMonths: 60,
	}
	f.Render(ui.CreateElement(AccountRow, accountRowProps{Account: loan, Balance: money.New(-1800000, "USD")}))
	got = f.Text()
	for _, want := range []string{"Installment loan", "$450.00/mo", "6.5% APR", "Due 5th", "5 yr term"} {
		if !strings.Contains(got, want) {
			t.Errorf("installment loan row missing %q:\n%s", want, got)
		}
	}
}
