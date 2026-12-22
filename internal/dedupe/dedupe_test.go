// SPDX-License-Identifier: MIT

package dedupe

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func day(y int, m time.Month, d int) time.Time {
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

func txn(idStr, desc string, minor int64, on time.Time) domain.Transaction {
	return domain.Transaction{ID: idStr, Desc: desc, Amount: money.New(minor, "USD"), Date: on}
}

func TestFindDuplicates(t *testing.T) {
	txns := []domain.Transaction{
		txn("a", "Coffee", -500, day(2026, time.June, 1)),
		txn("b", " coffee ", -500, day(2026, time.June, 1)), // same date/amount/desc (normalized) → dup of a
		txn("c", "Coffee", -500, day(2026, time.June, 2)),   // different date → not a dup
		txn("d", "Rent", -100000, day(2026, time.June, 1)),
		txn("e", "Rent", -100000, day(2026, time.June, 1)), // dup of d
		txn("f", "Rent", -100001, day(2026, time.June, 1)), // 1 cent off → not a dup
		{ID: "x", Desc: "Move", Amount: money.New(-200, "USD"), TransferAccountID: "acc", Date: day(2026, time.June, 1)},
		{ID: "y", Desc: "Move", Amount: money.New(-200, "USD"), TransferAccountID: "acc", Date: day(2026, time.June, 1)}, // transfers excluded
	}
	groups := FindDuplicates(txns)
	if len(groups) != 2 {
		t.Fatalf("got %d groups, want 2 (coffee, rent): %+v", len(groups), groups)
	}
	// 2 dup pairs → 2 removable.
	if c := Count(groups); c != 2 {
		t.Errorf("Count = %d, want 2", c)
	}
	// Find the coffee group; it should contain a and b only, sorted.
	var coffee *Group
	for i := range groups {
		if groups[i].Description == "Coffee" || groups[i].Description == "coffee" {
			coffee = &groups[i]
		}
	}
	if coffee == nil {
		t.Fatalf("no coffee group: %+v", groups)
	}
	if len(coffee.IDs) != 2 || coffee.IDs[0] != "a" || coffee.IDs[1] != "b" {
		t.Errorf("coffee ids = %v, want [a b]", coffee.IDs)
	}
}

func TestFindDuplicatesNone(t *testing.T) {
	txns := []domain.Transaction{
		txn("a", "Coffee", -500, day(2026, time.June, 1)),
		txn("b", "Tea", -500, day(2026, time.June, 1)),
	}
	if groups := FindDuplicates(txns); len(groups) != 0 {
		t.Errorf("distinct transactions should yield no groups, got %+v", groups)
	}
	if Count(nil) != 0 {
		t.Error("Count(nil) should be 0")
	}
}

func TestFindDuplicatesIncludesMerchantCurrencyAndAccount(t *testing.T) {
	d := day(2026, time.June, 1)
	base := txn("a", "Coffee", -450, d)
	base.AccountID, base.Payee = "checking", "Cafe North"
	differentMerchant := base
	differentMerchant.ID, differentMerchant.Payee = "b", "Parking"
	differentAccount := base
	differentAccount.ID, differentAccount.AccountID = "c", "card"
	differentCurrency := base
	differentCurrency.ID, differentCurrency.Amount = "d", money.New(-450, "CAD")
	got := FindDuplicates([]domain.Transaction{base, differentMerchant, differentAccount, differentCurrency})
	if len(got) != 0 {
		t.Fatalf("distinct merchant/account/currency should not group: %+v", got)
	}
	base2 := base
	base2.ID = "f"
	if got := FindDuplicates([]domain.Transaction{base, base2}); len(got) != 1 {
		t.Fatalf("matching rows should group: %+v", got)
	}
}

func TestClearedStatusDoesNotPreventDuplicateDetection(t *testing.T) {
	d := day(2026, time.June, 1)
	tests := []struct {
		name            string
		existingCleared bool
		incomingCleared bool
	}{
		{name: "cleared existing matches pending import", existingCleared: true},
		{name: "pending existing matches cleared import", incomingCleared: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			existing := txn("existing", "Coffee", -450, d)
			existing.AccountID = "checking"
			existing.Cleared = tc.existingCleared
			incoming := txn("incoming", "Coffee", -450, d)
			incoming.AccountID = "checking"
			incoming.Cleared = tc.incomingCleared

			if Key(existing) != Key(incoming) {
				t.Fatalf("cleared state changed duplicate key: existing %q, incoming %q", Key(existing), Key(incoming))
			}
			if got := CountIncomingDuplicates([]domain.Transaction{incoming}, []domain.Transaction{existing}, ""); got != 1 {
				t.Errorf("CountIncomingDuplicates = %d, want 1", got)
			}
			groups := FindDuplicates([]domain.Transaction{existing, incoming})
			if len(groups) != 1 || len(groups[0].IDs) != 2 {
				t.Errorf("FindDuplicates = %+v, want both rows grouped", groups)
			}
		})
	}
}

func TestFindDuplicatesTriple(t *testing.T) {
	d := day(2026, time.June, 3)
	txns := []domain.Transaction{
		txn("a", "Lunch", -1500, d),
		txn("b", "Lunch", -1500, d),
		txn("c", "Lunch", -1500, d),
	}
	groups := FindDuplicates(txns)
	if len(groups) != 1 || len(groups[0].IDs) != 3 {
		t.Fatalf("triple should be one group of 3: %+v", groups)
	}
	if Count(groups) != 2 { // 3 entries → 2 removable
		t.Errorf("Count = %d, want 2", Count(groups))
	}
}

func TestCountIncomingDuplicates(t *testing.T) {
	d := day(2026, time.June, 1)
	existing := []domain.Transaction{
		txn("e1", "Coffee", -500, d),
		txn("e2", "Rent", -100000, d),
	}
	// Assign AccountID so per-account signatures match.
	for i := range existing {
		existing[i].AccountID = "acc1"
	}

	tests := []struct {
		name      string
		incoming  []domain.Transaction
		wantDupes int
	}{
		{
			name: "no duplicates",
			incoming: []domain.Transaction{
				func() domain.Transaction { t := txn("n1", "Groceries", -2000, d); t.AccountID = "acc1"; return t }(),
			},
			wantDupes: 0,
		},
		{
			name: "one of two is a duplicate of existing",
			incoming: []domain.Transaction{
				func() domain.Transaction { t := txn("n1", "Coffee", -500, d); t.AccountID = "acc1"; return t }(),     // dup
				func() domain.Transaction { t := txn("n2", "Groceries", -2000, d); t.AccountID = "acc1"; return t }(), // fresh
			},
			wantDupes: 1,
		},
		{
			name: "two existing matches are skipped and repeated new rows remain new",
			incoming: []domain.Transaction{
				func() domain.Transaction { t := txn("n1", "Coffee", -500, d); t.AccountID = "acc1"; return t }(),     // dup of e1
				func() domain.Transaction { t := txn("n2", "Rent", -100000, d); t.AccountID = "acc1"; return t }(),    // dup of e2
				func() domain.Transaction { t := txn("n3", "Groceries", -2000, d); t.AccountID = "acc1"; return t }(), // fresh
				func() domain.Transaction { t := txn("n4", "Fuel", -4000, d); t.AccountID = "acc1"; return t }(),      // fresh
				func() domain.Transaction { t := txn("n5", "Groceries", -2000, d); t.AccountID = "acc1"; return t }(), // same-file repeat, imported
			},
			wantDupes: 2,
		},
		{
			name: "fallback accountID applied when AccountID is blank",
			incoming: []domain.Transaction{
				func() domain.Transaction { t := txn("n1", "Coffee", -500, d); t.AccountID = ""; return t }(), // blank → "acc1" fallback → dup
			},
			wantDupes: 1,
		},
		{
			name: "different account means no dup",
			incoming: []domain.Transaction{
				func() domain.Transaction { t := txn("n1", "Coffee", -500, d); t.AccountID = "acc2"; return t }(), // same sig but different account → fresh
			},
			wantDupes: 0,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := CountIncomingDuplicates(tc.incoming, existing, "acc1")
			if got != tc.wantDupes {
				t.Errorf("CountIncomingDuplicates = %d, want %d", got, tc.wantDupes)
			}
		})
	}
}
