package reportview

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/scope"
)

func TestOctoberReportNetWorthIgnoresDecemberDeposit199(t *testing.T) {
	acct := domain.Account{
		ID:             "chk",
		Name:           "Joint Checking",
		Class:          domain.ClassAsset,
		Type:           domain.TypeChecking,
		Currency:       "USD",
		OpeningBalance: money.New(100000, "USD"),
	}
	octBounds := []time.Time{
		time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC),
		time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC),
	}
	rates := currency.Rates{Base: "USD"}
	octTxns := []domain.Transaction{
		{ID: "t1", AccountID: "chk", Date: time.Date(2026, 10, 15, 0, 0, 0, 0, time.UTC), Amount: money.New(50000, "USD")},
	}
	withDecTxns := append(append([]domain.Transaction(nil), octTxns...), domain.Transaction{
		ID: "t2", AccountID: "chk", Date: time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC), Amount: money.New(100000, "USD"),
	})

	run := func(txns []domain.Transaction) Activity {
		series := BuildSeries([]domain.Account{acct}, txns, txns, scope.ReportScope{}, octBounds, rates)
		got, err := BuildActivity(ActivityInput{
			Series:            series,
			Bounds:            octBounds,
			Rates:             rates,
			HouseholdAccounts: []domain.Account{acct},
			Now:               time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC),
		})
		if err != nil {
			t.Fatalf("BuildActivity: %v", err)
		}
		return got
	}

	before := run(octTxns)
	after := run(withDecTxns)
	if before.NetWorth.Amount != 150000 {
		t.Fatalf("before Oct NetWorth = %d, want 150000", before.NetWorth.Amount)
	}
	if after.NetWorth.Amount != before.NetWorth.Amount {
		t.Fatalf("December deposit mutated October NetWorth: got %d, want %d", after.NetWorth.Amount, before.NetWorth.Amount)
	}
	if after.NetWorthChange != before.NetWorthChange {
		t.Fatalf("December deposit mutated October NetWorthChange: got %d, want %d", after.NetWorthChange, before.NetWorthChange)
	}
}
