// SPDX-License-Identifier: MIT

package assistant

import (
	"strconv"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/leanvectors"
)

// TestAssistantBudgetsMatchTheProvedModel verifies that the Assistant reports the exact same
// remaining / over-by amount as budgeting.EvaluateViewBudget and formal/lean/CashFlux/BudgetMoves.lean
// via budget-moves-explain.tsv (kind 6), including recurring bills paid by transfer.
func TestAssistantBudgetsMatchTheProvedModel(t *testing.T) {
	lines := leanvectors.Lines(t, "budget-moves-explain.tsv")
	checked := 0
	for idx, line := range lines {
		v := parseBudgetModelInts(t, idx+1, line)
		if v[0] != 6 {
			continue
		}
		checked++
		checkAssistantBudgetParityVector(t, idx+1, v)
	}
	if checked < 6 {
		t.Fatalf("checked only %d assistant budget parity vectors, want >= 6", checked)
	}
}

func checkAssistantBudgetParityVector(t *testing.T, row int, v []int64) {
	t.Helper()
	lim, spent, pbt := v[1], v[2], v[3]
	wantLeft, wantOver, wantOverBy := v[4], v[5] == 1, v[6]

	h := household(t)
	kerneltest.Seed(t, h.Fixture, kernel.Categories,
		domain.Category{ID: "transport", Name: "Transportation", Kind: domain.KindExpense},
	)
	kerneltest.Seed(t, h.Fixture, kernel.Accounts,
		domain.Account{ID: "car-loan", Name: "Car Loan", Class: domain.ClassLiability, Type: domain.TypeLoan, LiabilitySign: domain.LiabilityNegativeOwed, Currency: "USD", OwnerID: domain.GroupOwnerID},
	)
	b := domain.Budget{ID: "b-transport", Name: "Transportation", CategoryID: "transport", Period: domain.PeriodMonthly, Limit: usd(lim), Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID}
	kerneltest.Seed(t, h.Fixture, kernel.Budgets, b)
	if pbt > 0 {
		kerneltest.Seed(t, h.Fixture, kernel.Recurring,
			domain.Recurring{ID: "rec-car", Label: "Car payment", Amount: usd(-pbt), Cadence: domain.CadenceMonthly, NextDue: day(3, 15), AccountID: "chk", CategoryID: "transport", Autopost: true},
		)
		kerneltest.Seed(t, h.Fixture, kernel.Transactions,
			domain.Transaction{ID: "tx-car-out", AccountID: "chk", TransferAccountID: "car-loan", Date: day(3, 15), Desc: "Car payment", Amount: usd(-pbt), Source: domain.TxnSourceRecurring},
			domain.Transaction{ID: "tx-car-in", AccountID: "car-loan", TransferAccountID: "chk", Date: day(3, 15), Desc: "Car payment", Amount: usd(pbt), Source: domain.TxnSourceRecurring},
		)
	}
	if spent > 0 {
		kerneltest.Seed(t, h.Fixture, kernel.Transactions,
			domain.Transaction{ID: "tx-exp", AccountID: "chk", CategoryID: "transport", Date: day(3, 16), Desc: "Expense", Amount: usd(-spent)},
		)
	}

	got, _ := h.put(t, "c-b", "q-b", "how is the transportation budget")
	if len(got.Says) != 1 {
		t.Fatalf("row %d: assistant says %+v, want 1 fact", row, got.Says)
	}
	wantFact := Fact{Kind: SayBudget, Name: "Transportation", Amount: usd(wantLeft), Until: day(3, 31)}
	if wantOver {
		wantFact = Fact{Kind: SayBudgetOver, Name: "Transportation", Amount: usd(wantOverBy), Until: day(3, 31)}
	}
	if !sameFacts(got.Says, []Fact{wantFact}) {
		t.Fatalf("row %d: assistant = %+v, want %+v", row, got.Says, wantFact)
	}

	// Cross-check against the shared pure budgeting view evaluation used by budgets.Page.
	vb, err := kernel.Query(t.Context(), h.Fixture.Kernel, func(r kernel.Reader) (budgeting.ViewBudget, error) {
		in, err := kernelread.Budgets(r, h.Fixture.Now())
		if err != nil {
			return budgeting.ViewBudget{}, err
		}
		if in.Accounts, err = kernel.List(r, kernel.Accounts); err != nil {
			return budgeting.ViewBudget{}, err
		}
		return budgeting.EvaluateViewBudget(b, in), nil
	})
	if err != nil || !vb.Valid {
		t.Fatalf("row %d: EvaluateViewBudget err=%v valid=%t", row, err, vb.Valid)
	}
	trulyLeft, err := budgeting.PeriodLeft(vb.Status.Remaining, vb.Committed.PaidByTransfer)
	if err != nil {
		t.Fatalf("row %d: PeriodLeft: %v", row, err)
	}
	if wantOver && (!trulyLeft.IsNegative() || trulyLeft.Abs() != usd(wantOverBy)) {
		t.Fatalf("row %d: pure view left=%v, assistant over=%v", row, trulyLeft, wantFact.Amount)
	}
	if !wantOver && (trulyLeft.IsNegative() || trulyLeft != usd(wantLeft)) {
		t.Fatalf("row %d: pure view left=%v, assistant left=%v", row, trulyLeft, wantFact.Amount)
	}
}

func parseBudgetModelInts(t *testing.T, row int, line string) []int64 {
	t.Helper()
	fields := strings.Split(strings.TrimRight(line, "\r"), "\t")
	out := make([]int64, len(fields))
	for i, f := range fields {
		n, err := strconv.ParseInt(f, 10, 64)
		if err != nil {
			t.Fatalf("row %d field %d (%q): %v", row, i, f, err)
		}
		out[i] = n
	}
	return out
}
