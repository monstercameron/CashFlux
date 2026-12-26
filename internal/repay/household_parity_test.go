// SPDX-License-Identifier: MIT

package repay

import (
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestHouseholdRememberingParityAndConcurrency(t *testing.T) {
	today := time.Date(2026, 6, 20, 0, 0, 0, 0, time.UTC)
	cardNeg := domain.Account{
		ID: "card-neg", Name: "Visa", Class: domain.ClassLiability, Type: domain.TypeCreditCard,
		Currency: "USD", DueDayOfMonth: 15, MinPayment: money.New(5000, "USD"), LiabilitySign: domain.LiabilityNegativeOwed,
	}
	cardPos := domain.Account{
		ID: "card-pos", Name: "Store Card", Class: domain.ClassLiability, Type: domain.TypeCreditCard,
		Currency: "USD", DueDayOfMonth: 20, MinPayment: money.New(4000, "USD"), OpeningBalance: money.New(20000, "USD"),
	}
	loanAcct := domain.Account{
		ID: "loan", Name: "Auto Loan", Class: domain.ClassLiability, Type: domain.TypeLoan,
		Currency: "USD", DueDayOfMonth: 10, MinPayment: money.New(30000, "USD"), LiabilitySign: domain.LiabilityNegativeOwed,
	}
	accounts := []domain.Account{cardNeg, cardPos, loanAcct}
	rowsByAcct := map[string][]domain.Transaction{
		"card-neg": {
			{ID: "n-buy", AccountID: "card-neg", Date: day(2026, 5, 1), Payee: "Shoe Shop #1", Amount: money.New(-8000, "USD")},
			{ID: "n-ref", AccountID: "card-neg", Date: day(2026, 5, 10), Payee: "Shoe Shop", Amount: money.New(3000, "USD")},
			{ID: "n-link", AccountID: "card-neg", Date: day(2026, 5, 12), Payee: "Other", Amount: money.New(1000, "USD")},
			{ID: "n-unsure", AccountID: "card-neg", Date: day(2026, 5, 14), Payee: "Mystery", Amount: money.New(2000, "USD")},
			{ID: "n-pay", AccountID: "card-neg", TransferAccountID: "chk", Date: day(2026, 6, 12), Amount: money.New(5000, "USD")},
		},
		"card-pos": {
			{ID: "p-buy", AccountID: "card-pos", Date: day(2026, 5, 2), Payee: "Hardware Store", Amount: money.New(9000, "USD")},
			{ID: "p-ref", AccountID: "card-pos", Date: day(2026, 5, 15), Payee: "Hardware Store", Amount: money.New(-2000, "USD")},
			{ID: "p-pay", AccountID: "card-pos", TransferAccountID: "chk", Date: day(2026, 6, 19), Amount: money.New(-4000, "USD")},
		},
		"loan": {
			{ID: "l-open", AccountID: "loan", Date: day(2026, 1, 1), Amount: money.New(-100000, "USD")},
			{ID: "l-bill", AccountID: "chk", BillAccountID: "loan", Date: day(2026, 5, 9), Amount: money.New(-30000, "USD")},
		},
	}
	stated := map[string]int64{"card-neg": -10000, "card-pos": -23000, "loan": -100000}
	base := Household{
		Accounts: accounts,
		Rows:     func(id string) []domain.Transaction { return rowsByAcct[id] },
		Stated:   func(a domain.Account) (int64, bool) { v, ok := stated[a.ID]; return v, ok },
		Refunds:  map[string]bool{"n-link": true},
		Today:    today,
	}
	remembering := base.Remembering()

	for _, acct := range accounts {
		wantP, err := base.Payments(acct)
		if err != nil {
			t.Fatalf("plain %s: %v", acct.ID, err)
		}
		gotP, err := remembering.Payments(acct)
		if err != nil {
			t.Fatalf("remembering %s: %v", acct.ID, err)
		}
		if !reflect.DeepEqual(gotP.moves, wantP.moves) || !gotP.first.Equal(wantP.first) || gotP.owed != wantP.owed {
			t.Fatalf("%s mismatch:\ngot:  %+v\nwant: %+v", acct.ID, gotP, wantP)
		}
		// Second call hits the cached moves slice and must still match identically.
		gotP2, err := remembering.Payments(acct)
		if err != nil {
			t.Fatalf("remembering second %s: %v", acct.ID, err)
		}
		if !reflect.DeepEqual(gotP2.moves, wantP.moves) || !gotP2.first.Equal(wantP.first) || gotP2.owed != wantP.owed {
			t.Fatalf("%s second call mismatch:\ngot:  %+v\nwant: %+v", acct.ID, gotP2, wantP)
		}
		wantPast, err := wantP.Past(4)
		if err != nil {
			t.Fatalf("plain past %s: %v", acct.ID, err)
		}
		gotPast, err := gotP.Past(4)
		if err != nil {
			t.Fatalf("remembering past %s: %v", acct.ID, err)
		}
		if !reflect.DeepEqual(gotPast, wantPast) {
			t.Fatalf("%s past mismatch:\ngot:  %+v\nwant: %+v", acct.ID, gotPast, wantPast)
		}
	}

	// Verify changing an account's stated balance still produces the right owed amount even when moves are cached.
	rebalanced := remembering
	rebalanced.Stated = func(a domain.Account) (int64, bool) {
		v, ok := stated[a.ID]
		return v - 5000, ok
	}
	for _, acct := range accounts {
		gotP, err := rebalanced.Payments(acct)
		if err != nil {
			t.Fatalf("rebalanced %s: %v", acct.ID, err)
		}
		wantOwed := -(stated[acct.ID] - 5000)
		if gotP.owed != wantOwed {
			t.Fatalf("%s owed after balance change = %d, want %d", acct.ID, gotP.owed, wantOwed)
		}
	}

	// Verify concurrent reads against the same remembering Household match plain results.
	var wg sync.WaitGroup
	errs := make(chan error, 24)
	for range 8 {
		for _, acct := range accounts {
			wg.Add(1)
			go func(a domain.Account) {
				defer wg.Done()
				wantP, err := base.Payments(a)
				if err != nil {
					errs <- err
					return
				}
				gotP, err := remembering.Payments(a)
				if err != nil {
					errs <- err
					return
				}
				if !reflect.DeepEqual(gotP.moves, wantP.moves) || !gotP.first.Equal(wantP.first) {
					errs <- errMismatch{account: a.ID}
				}
			}(acct)
		}
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent parity failed: %v", err)
	}
}

type errMismatch struct{ account string }

func (e errMismatch) Error() string { return "mismatch for account " + e.account }
