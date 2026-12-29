// SPDX-License-Identifier: MIT

package budgeting

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestWithoutCoveredDebtCharges(t *testing.T) {
	start := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC)
	rates := currency.Rates{Base: "USD"}
	loanA := domain.Account{ID: "loanA", Name: "Loan A", Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD"}
	loanB := domain.Account{ID: "loanB", Name: "Loan B", Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD"}
	chk := domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"}
	cats := []domain.Category{{ID: "debt", Name: "Debt", Kind: domain.KindExpense}}
	budget := domain.Budget{
		ID: "b1", Name: "Debt", CategoryID: "debt", Period: domain.PeriodMonthly,
		Limit: money.New(1000_00, "USD"), Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID,
		EffectiveFrom: start,
	}
	billA := domain.Recurring{
		ID: "billA", Label: "Loan A payment", Amount: money.New(-300_00, "USD"),
		Cadence: domain.CadenceMonthly, NextDue: start.AddDate(0, 0, 9),
		AccountID: "chk", CategoryID: "debt", PaysAccountID: "loanA", CreatedAt: start,
	}
	payA := domain.Transaction{
		ID: "payA", AccountID: "chk", TransferAccountID: "loanA",
		Amount: money.New(-300_00, "USD"), Date: start.AddDate(0, 0, 9),
	}
	interestA := domain.Transaction{
		ID: "intA", AccountID: "loanA",
		Amount: money.New(-100_00, "USD"), Date: start.AddDate(0, 0, 9), Payee: "Interest",
	}
	interestB := domain.Transaction{
		ID: "intB", AccountID: "loanB",
		Amount: money.New(-80_00, "USD"), Date: start.AddDate(0, 0, 9), Payee: "Interest",
	}
	coffee := domain.Transaction{
		ID: "coffee", AccountID: "chk",
		Amount: money.New(-15_00, "USD"), Date: start.AddDate(0, 0, 10), Payee: "Coffee",
	}

	all := NettedLedger{payA, interestA, interestB, coffee}
	known := Known{Accounts: []domain.Account{chk, loanA, loanB}, Categories: cats}
	rest, err := ComputeUnbudgetedOf("", []domain.Budget{budget}, cats, all, start, end, rates)
	if err != nil {
		t.Fatal(err)
	}
	if rest.Total.Amount != 195_00 {
		t.Fatalf("before: Total = %d, want 19500", rest.Total.Amount)
	}
	got, err := WithoutCoveredDebtCharges(rest, "", []domain.Budget{budget}, cats, []domain.Recurring{billA}, all, known, start, end, rates)
	if err != nil {
		t.Fatal(err)
	}
	// Loan A's $100 interest is covered by Loan A's $300 budgeted payment.
	// Loan B's $80 interest (no payment) and the $15 coffee stay unbudgeted.
	if got.Total.Amount != 95_00 {
		t.Fatalf("after: Total = %d, want 9500 (%+v)", got.Total.Amount, got.Categories)
	}
	if len(got.Categories) != 1 || got.Categories[0].Amount.Amount != 95_00 {
		t.Fatalf("Categories = %+v, want one uncategorized row of 9500", got.Categories)
	}

	// Partial coverage: $350 interest on Loan A exceeds the $300 payment, leaving $50 + $15 coffee = $65.
	bigInt := domain.Transaction{
		ID: "intBig", AccountID: "loanA",
		Amount: money.New(-350_00, "USD"), Date: start.AddDate(0, 0, 9), Payee: "Interest",
	}
	allPartial := NettedLedger{payA, bigInt, coffee}
	restPartial, err := ComputeUnbudgetedOf("", []domain.Budget{budget}, cats, allPartial, start, end, rates)
	if err != nil {
		t.Fatal(err)
	}
	gotPartial, err := WithoutCoveredDebtCharges(restPartial, "", []domain.Budget{budget}, cats, []domain.Recurring{billA}, allPartial, known, start, end, rates)
	if err != nil {
		t.Fatal(err)
	}
	if gotPartial.Total.Amount != 65_00 {
		t.Fatalf("partial: Total = %d, want 6500 (%+v)", gotPartial.Total.Amount, gotPartial.Categories)
	}
}

func TestWithoutCoveredDebtChargesOpenBillInRunningPeriod(t *testing.T) {
	start := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2026, 3, 8, 0, 0, 0, 0, time.UTC)
	rates := currency.Rates{Base: "USD"}
	card := domain.Account{ID: "card", Name: "Card", Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD"}
	chk := domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"}
	cats := []domain.Category{{ID: "debt", Name: "Debt", Kind: domain.KindExpense}}
	budget := domain.Budget{ID: "b1", Name: "Debt", CategoryID: "debt", Period: domain.PeriodMonthly, Limit: money.New(1000_00, "USD"), Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID, EffectiveFrom: start}
	bill := domain.Recurring{ID: "bill", Label: "Card payment", Amount: money.New(-400_00, "USD"), Cadence: domain.CadenceMonthly, NextDue: start.AddDate(0, 0, 9), AccountID: "chk", CategoryID: "debt", PaysAccountID: "card", CreatedAt: start}
	interest := domain.Transaction{ID: "int", AccountID: "card", Amount: money.New(-120_00, "USD"), Date: start.AddDate(0, 0, 4), Payee: "Interest charge"}
	all := NettedLedger{interest}
	known := Known{Accounts: []domain.Account{chk, card}, Categories: cats}
	rest, err := ComputeUnbudgetedOf("", []domain.Budget{budget}, cats, all, start, end, rates)
	if err != nil {
		t.Fatal(err)
	}
	open := []OpenDebtBill{{RecurringID: "bill", Due: bill.NextDue, Amount: money.New(400_00, "USD")}}
	got, err := WithoutCoveredDebtChargesWithOpen(rest, "", []domain.Budget{budget}, cats, []domain.Recurring{bill}, open, all, known, start, end, rates)
	if err != nil {
		t.Fatal(err)
	}
	if got.Total.Amount != 0 {
		t.Fatalf("with open $400 bill, $120 interest left unbudgeted = %d, want 0", got.Total.Amount)
	}
	// Charge above the open bill leaves the excess.
	big := domain.Transaction{ID: "big", AccountID: "card", Amount: money.New(-450_00, "USD"), Date: start.AddDate(0, 0, 4), Payee: "Interest charge"}
	restBig, err := ComputeUnbudgetedOf("", []domain.Budget{budget}, cats, NettedLedger{big}, start, end, rates)
	if err != nil {
		t.Fatal(err)
	}
	gotBig, err := WithoutCoveredDebtChargesWithOpen(restBig, "", []domain.Budget{budget}, cats, []domain.Recurring{bill}, open, NettedLedger{big}, known, start, end, rates)
	if err != nil {
		t.Fatal(err)
	}
	if gotBig.Total.Amount != 50_00 {
		t.Fatalf("with open $400 bill, $450 interest left unbudgeted = %d, want 5000", gotBig.Total.Amount)
	}
}

func TestWithoutCoveredDebtChargesExpenseAndSpreadLoanBill(t *testing.T) {
	start := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC)
	rates := currency.Rates{Base: "USD"}
	loan := domain.Account{ID: "loan", Name: "Loan", Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD"}
	chk := domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"}
	cats := []domain.Category{{ID: "debt", Name: "Debt", Kind: domain.KindExpense}}
	budget := domain.Budget{ID: "b1", Name: "Debt", CategoryID: "debt", Period: domain.PeriodMonthly, Limit: money.New(1000_00, "USD"), Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID, EffectiveFrom: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	known := Known{Accounts: []domain.Account{chk, loan}, Categories: cats}
	interest := domain.Transaction{ID: "int", AccountID: "loan", Amount: money.New(-100_00, "USD"), Date: start.AddDate(0, 0, 9), Payee: "Interest"}

	t.Run("ordinary expense naming the loan", func(t *testing.T) {
		bill := domain.Recurring{ID: "bill", Label: "Loan payment", Amount: money.New(-400_00, "USD"), Cadence: domain.CadenceMonthly, NextDue: start.AddDate(0, 0, 9), AccountID: "chk", CategoryID: "debt", PaysAccountID: "loan", CreatedAt: time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)}
		pay := domain.Transaction{ID: "pay", AccountID: "chk", CategoryID: "debt", BillAccountID: "loan", Amount: money.New(-400_00, "USD"), Date: start.AddDate(0, 0, 9), Payee: "Loan payment"}
		all := NettedLedger{pay, interest}
		rest, err := ComputeUnbudgetedOf("", []domain.Budget{budget}, cats, all, start, end, rates)
		if err != nil {
			t.Fatal(err)
		}
		got, err := WithoutCoveredDebtCharges(rest, "", []domain.Budget{budget}, cats, []domain.Recurring{bill}, all, known, start, end, rates)
		if err != nil {
			t.Fatal(err)
		}
		if got.Total.Amount != 0 {
			t.Fatalf("unbudgeted after ordinary expense payment = %d, want 0", got.Total.Amount)
		}
	})

	t.Run("quarterly spread loan bill", func(t *testing.T) {
		bill := domain.Recurring{ID: "bill", Label: "Loan payment", Amount: money.New(-400_00, "USD"), Cadence: domain.CadenceQuarterly, NextDue: start.AddDate(0, 0, 9), AccountID: "chk", CategoryID: "debt", PaysAccountID: "loan", CreatedAt: time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC), SmoothIntoBudgets: true}
		payOut := domain.Transaction{ID: "po", AccountID: "chk", TransferAccountID: "loan", TransferGroupID: "p", Amount: money.New(-400_00, "USD"), Date: start.AddDate(0, 0, 9), Payee: "Payment"}
		payIn := domain.Transaction{ID: "pi", AccountID: "loan", TransferAccountID: "chk", TransferGroupID: "p", Amount: money.New(400_00, "USD"), Date: start.AddDate(0, 0, 9), Payee: "Payment"}
		all := NettedLedger{payOut, payIn, interest}
		rest, err := ComputeUnbudgetedOf("", []domain.Budget{budget}, cats, all, start, end, rates)
		if err != nil {
			t.Fatal(err)
		}
		got, err := WithoutCoveredDebtCharges(rest, "", []domain.Budget{budget}, cats, []domain.Recurring{bill}, all, known, start, end, rates)
		if err != nil {
			t.Fatal(err)
		}
		if got.Total.Amount != 0 {
			t.Fatalf("unbudgeted after spread loan bill payment = %d, want 0", got.Total.Amount)
		}
	})
}

func TestDebtPaymentsInBudgetsCountsEachTransferOnce(t *testing.T) {
	start := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC)
	rates := currency.Rates{Base: "USD"}
	card := domain.Account{ID: "card", Name: "Card", Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD"}
	chk := domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"}
	cats := []domain.Category{{ID: "debt", Name: "Debt", Kind: domain.KindExpense}}
	budget := domain.Budget{ID: "b1", Name: "Debt", CategoryID: "debt", Period: domain.PeriodMonthly, Limit: money.New(2000_00, "USD"), Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID, EffectiveFrom: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	byID := map[string]domain.Account{"chk": chk, "card": card}

	monthly := domain.Recurring{ID: "m", Label: "Monthly", Amount: money.New(-400_00, "USD"), Cadence: domain.CadenceMonthly, NextDue: start.AddDate(0, 0, 9), AccountID: "chk", CategoryID: "debt", PaysAccountID: "card", CreatedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	spreadA := domain.Recurring{ID: "sa", Label: "Spread A", Amount: money.New(-300_00, "USD"), Cadence: domain.CadenceYearly, NextDue: time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC), AccountID: "chk", CategoryID: "debt", PaysAccountID: "card", CreatedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), SmoothIntoBudgets: true}
	spreadB := domain.Recurring{ID: "sb", Label: "Spread B", Amount: money.New(-400_00, "USD"), Cadence: domain.CadenceYearly, NextDue: time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC), AccountID: "chk", CategoryID: "debt", PaysAccountID: "card", CreatedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), SmoothIntoBudgets: true}
	tr := func(id string, day int, amt int64) domain.Transaction {
		return domain.Transaction{ID: id, AccountID: "chk", TransferAccountID: "card", TransferGroupID: "g-" + id, Amount: money.New(-amt, "USD"), Date: start.AddDate(0, 0, day-1)}
	}
	for _, tc := range []struct {
		name    string
		bills   []domain.Recurring
		txns    []domain.Transaction
		matched map[string]bills.DueRef
		want    int64
	}{
		{"monthly alone", []domain.Recurring{monthly}, []domain.Transaction{tr("t1", 10, 400_00)}, nil, 400_00},
		{"monthly plus yearly spread not due", []domain.Recurring{monthly, spreadA}, []domain.Transaction{tr("t1", 10, 400_00)}, nil, 400_00},
		{"two spread bills paid once each", []domain.Recurring{spreadA, spreadB}, []domain.Transaction{tr("t1", 10, 300_00), tr("t2", 12, 400_00)}, map[string]bills.DueRef{"t1": {RecurringID: "sa", Due: start}, "t2": {RecurringID: "sb", Due: start}}, 700_00},
		{"two spread bills not due and extra payment", []domain.Recurring{spreadA, spreadB}, []domain.Transaction{tr("t1", 10, 50_00)}, nil, 50_00},
		{"monthly plus spread matched plus spread not due", []domain.Recurring{monthly, spreadA, spreadB}, []domain.Transaction{tr("t1", 10, 400_00), tr("t2", 12, 300_00)}, map[string]bills.DueRef{"t2": {RecurringID: "sa", Due: start}}, 700_00},
		{"monthly plus spread not due plus extra payment", []domain.Recurring{monthly, spreadA}, []domain.Transaction{tr("t1", 10, 400_00), tr("t2", 15, 50_00)}, nil, 450_00},
	} {
		t.Run(tc.name, func(t *testing.T) {
			known := Known{Accounts: []domain.Account{chk, card}, Categories: cats}
			if tc.matched != nil {
				known.Matched.ByTxn = tc.matched
			}
			got, err := debtPaymentsInBudgets([]domain.Budget{budget}, cats, tc.bills, nil, byID, NettedLedger(tc.txns), known, start, end, "USD", rates)
			if err != nil {
				t.Fatal(err)
			}
			if got["card"] != tc.want {
				t.Errorf("counted = %d, want %d", got["card"], tc.want)
			}
		})
	}
}
