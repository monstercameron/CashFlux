// SPDX-License-Identifier: MIT

package fixstep_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread/fixstep"
	"github.com/monstercameron/CashFlux/internal/kernelread/saving"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/safespend"
)

func on(month time.Month, day int) time.Time {
	return time.Date(2026, month, day, 0, 0, 0, 0, time.UTC)
}

func usd(amount int64) money.Money { return money.New(amount, "USD") }

func account(id string, class domain.AccountClass, kind domain.AccountType, amount int64) domain.Account {
	return domain.Account{ID: id, Name: id, Class: class, Type: kind, Currency: "USD", OpeningBalance: usd(amount)}
}

func query[T any](t *testing.T, f *kerneltest.Fixture, read func(r kernel.Reader, now time.Time) (T, error)) T {
	t.Helper()
	out, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (T, error) { return read(r, f.Kernel.Now()) })
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// TestTheStepCountsWhatThePagesCount compares the cash and the month that a step is judged by with those
// of Home, Goals and Allocate, for records that are easy to count in two ways.
func TestTheStepCountsWhatThePagesCount(t *testing.T) {
	f := kerneltest.New(t)
	locked, old := account("locked", domain.ClassAsset, domain.TypeSavings, 90000), account("old", domain.ClassLiability, domain.TypeLoan, -500000)
	locked.LockUntil, old.Archived = on(9, 1), true
	left := account("left", domain.ClassAsset, domain.TypeSavings, 70000)
	left.ExcludeFromNetWorth = true
	kerneltest.Seed(t, f, kernel.Accounts, account("checking", domain.ClassAsset, domain.TypeChecking, 100000), account("savings", domain.ClassAsset, domain.TypeSavings, 20000),
		account("short", domain.ClassAsset, domain.TypeChecking, -3000), account("loan", domain.ClassLiability, domain.TypeLoan, -800000), locked, old, left)
	var rows []domain.Transaction
	for i, month := range []time.Time{on(0, 1), on(1, 1), on(2, 1)} {
		id := string(rune('a' + i))
		row := func(kind string, amount int64) domain.Transaction {
			return domain.Transaction{ID: kind + id, AccountID: "checking", Date: month, Amount: usd(amount)}
		}
		from, to := row("from", -10000), row("to", 10000)
		from.TransferAccountID, to.AccountID, to.TransferAccountID = "loan", "loan", "checking"
		hidden, corrected := row("hidden", -4000), row("corrected", 7000)
		hidden.ExcludeFromReports, corrected.BalanceCheckpointAt = true, month
		rows = append(rows, row("pay", 90000), row("rent", -50000), row("shoes", -6000), row("back", 6000), from, to, hidden, corrected)
	}
	later := domain.Transaction{ID: "later", AccountID: "checking", Date: on(3, 25), Amount: usd(-1000)}
	kerneltest.Seed(t, f, kernel.Transactions, append(rows, later)...)
	kerneltest.Seed(t, f, kernel.TxnLinks, domain.TxnLink{ID: "l", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"shoesa", "backa"}})

	steps, book := query(t, f, fixstep.Read), query(t, f, saving.Read)
	cash, err := safespend.Household{Accounts: book.Accounts, Transactions: book.Transactions, Rates: book.Rates, Today: book.Today}.CashTotal()
	if err != nil {
		t.Fatal(err)
	}
	seen := false
	for _, step := range steps.Steps {
		if step.Kind != fixstep.Reserve {
			continue
		}
		seen = true
		if step.Savings.Cash.Amount != usd(cash) {
			t.Errorf("the step has %v in cash, Home %v", step.Savings.Cash.Amount, usd(cash))
		}
		if step.Savings.Month != book.Month.Cost {
			t.Errorf("a month costs %v for the step, and %v for Goals and Home", step.Savings.Month, book.Month.Cost)
		}
	}
	if !seen {
		t.Error("there is no reserve")
	}
}

func TestToDoIsWhereMoneyGoes(t *testing.T) {
	step := func(kind fixstep.StepKind, state fixstep.State) fixstep.Step {
		return fixstep.Step{Kind: kind, State: state}
	}
	for _, tt := range []struct {
		name  string
		steps []fixstep.Step
		now   int
		want  fixstep.Step
	}{
		{"it begins at the step now", []fixstep.Step{step(fixstep.Starter, fixstep.ToDo), step(fixstep.AllDebts, fixstep.ToDo)}, 1, step(fixstep.AllDebts, fixstep.ToDo)},
		{"the first questions do not keep debts waiting", []fixstep.Step{step(fixstep.Deductibles, fixstep.FindOut), step(fixstep.Match, fixstep.Ask),
			step(fixstep.ExpensiveDebt, fixstep.ToDo)}, 0, step(fixstep.ExpensiveDebt, fixstep.ToDo)},
		{"deductibles nobody can pay need cash", []fixstep.Step{step(fixstep.Deductibles, fixstep.ToDo), step(fixstep.ExpensiveDebt, fixstep.ToDo)}, 0, step(fixstep.Deductibles, fixstep.ToDo)},
		{"wages pay for the match", []fixstep.Step{step(fixstep.Match, fixstep.ToDo), step(fixstep.Reserve, fixstep.ToDo)}, 0, step(fixstep.Reserve, fixstep.ToDo)},
		{"nobody can judge it", []fixstep.Step{step(fixstep.ExpensiveDebt, fixstep.Unknown), step(fixstep.Reserve, fixstep.Done),
			step(fixstep.RothAndHealth, fixstep.ToDo)}, 0, step(fixstep.RothAndHealth, fixstep.ToDo)},
		{"a question about retirement comes before the mortgage", []fixstep.Step{step(fixstep.Fifteen, fixstep.Ask), step(fixstep.Home, fixstep.ToDo)}, 0, step(fixstep.Fifteen, fixstep.Ask)},
	} {
		if got, ok := (fixstep.Book{Steps: tt.steps, Now: tt.now}).ToDo(); !ok || got.Kind != tt.want.Kind || got.State != tt.want.State {
			t.Errorf("%s: got %s, %s", tt.name, got.Kind, got.State)
		}
	}
	for name, book := range map[string]fixstep.Book{
		"giving has no end": {Steps: []fixstep.Step{step(fixstep.Give, fixstep.NoEnd)}},
		"all is done":       {Steps: []fixstep.Step{step(fixstep.Reserve, fixstep.Done)}, Now: 1},
		"no account":        {Empty: true},
	} {
		if got, ok := book.ToDo(); ok {
			t.Errorf("%s: got %+v", name, got)
		}
	}
}

// TestInvalidAPRTreatedAsUnratedInOrder verifies that negative APRs (rejected by readRate as not
// entered) never leak into payoff.Focus tie-breaking under either Snowball or Avalanche.
func TestInvalidAPRTreatedAsUnratedInOrder(t *testing.T) {
	t.Run("snowball equal balance treats negative APR identically to unset APR", func(t *testing.T) {
		f := kerneltest.New(t)
		f.Store.Write(t, "appkv", fixstep.PlanKey, string(fixstep.BabySteps))
		negDebt := account("a-neg", domain.ClassLiability, domain.TypeLoan, -50000).WithRateAPR(-5)
		nilDebt := account("b-nil", domain.ClassLiability, domain.TypeLoan, -50000)
		realDebt := account("c-real", domain.ClassLiability, domain.TypeLoan, -50000).WithRateAPR(18)
		kerneltest.Seed(t, f, kernel.Accounts,
			account("checking", domain.ClassAsset, domain.TypeChecking, 10000),
			negDebt, nilDebt, realDebt)
		book := query(t, f, fixstep.Read)
		var debts []fixstep.Debt
		for _, step := range book.Steps {
			if step.Kind == fixstep.AllDebts {
				debts = step.Debts
			}
		}
		if len(debts) != 3 || debts[0].AccountID != "c-real" || debts[1].AccountID != "a-neg" || debts[2].AccountID != "b-nil" {
			t.Fatalf("got order %+v, want c-real, a-neg, b-nil", debts)
		}
	})

	t.Run("avalanche unrated debts order by smallest balance even with negative APR", func(t *testing.T) {
		f := kerneltest.New(t)
		smallNeg := account("a-small-neg", domain.ClassLiability, domain.TypeLoan, -20000).WithRateAPR(-5)
		largeNil := account("b-large-nil", domain.ClassLiability, domain.TypeLoan, -80000)
		kerneltest.Seed(t, f, kernel.Accounts,
			account("checking", domain.ClassAsset, domain.TypeChecking, 10000),
			smallNeg, largeNil)
		book := query(t, f, fixstep.Read)
		var debts []fixstep.Debt
		for _, step := range book.Steps {
			if step.Kind == fixstep.ExpensiveDebt {
				debts = step.Debts
			}
		}
		if len(debts) != 2 || debts[0].AccountID != "a-small-neg" || debts[1].AccountID != "b-large-nil" {
			t.Fatalf("got order %+v, want a-small-neg, b-large-nil", debts)
		}
	})
}
