// SPDX-License-Identifier: MIT

package transactions_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
)

func TestSumTracksAllUncountedEntries(t *testing.T) {
	_, api := household(t)
	s, err := api.Sum(t.Context(), transactions.View{}, []string{"mystery", "lunch", "concert"})
	if err != nil {
		t.Fatal(err)
	}
	if s.Uncounted != 2 {
		t.Fatalf("sum of 1 counted + 1 left-out + 1 later reported Uncounted=%d, want 2", s.Uncounted)
	}
	only, err := api.Sum(t.Context(), transactions.View{}, []string{"lunch", "concert"})
	if err != nil {
		t.Fatal(err)
	}
	if only.Case != transactions.Uncounted || only.Uncounted != 2 {
		t.Fatalf("sum of only uncounted = Case:%q Uncounted:%d, want Uncounted / 2", only.Case, only.Uncounted)
	}
}

func TestAnswerDoesNotClaimNothingWhenMissingRate(t *testing.T) {
	f, api := household(t)
	jan := func(d int) time.Time { return time.Date(2026, time.January, d, 0, 0, 0, 0, time.UTC) }
	in := spent("jan-pay", "Work", "pay", jan(5), -100_00)
	out := spent("jan-swiss", "Coop", "fun", jan(6), 50_00)
	out.AccountID, out.Amount.Currency = "swiss", "CHF"
	kerneltest.Seed(t, f, kernel.Transactions, in, out)
	a := page(t, api, transactions.View{Time: transactions.Time{Kind: transactions.Month, From: jan(1)}}).Answer
	if a.Case == transactions.OnlyIn {
		t.Errorf("claims nothing was spent although CHF 50.00 has no rate: %+v", a)
	}

	// Only a transfer and an unrated expense must not claim "only moved money".
	may := func(d int) time.Time { return time.Date(2025, time.May, d, 0, 0, 0, 0, time.UTC) }
	move := spent("may-move", "", "", may(5), 50_00)
	move.TransferAccountID = "savings"
	unrated := spent("may-swiss", "Coop", "fun", may(6), 25_00)
	unrated.AccountID, unrated.Amount.Currency = "swiss", "CHF"
	kerneltest.Seed(t, f, kernel.Transactions, move, unrated)
	m := page(t, api, transactions.View{Time: transactions.Time{Kind: transactions.Month, From: may(1)}}).Answer
	if m.Case == transactions.OnlyMoved {
		t.Errorf("claims only moved money although CHF 25.00 has no rate: %+v", m)
	}
}

func TestNoRateConcernSkipsOneAccountAndUncountedEntries(t *testing.T) {
	f, api := household(t)
	p := page(t, api, transactions.View{AccountIDs: []string{"swiss"}})
	for _, c := range p.Concerns {
		if c.Kind == transactions.ConcernNoRate {
			t.Errorf("OneAccount page reports ConcernNoRate: %+v", c)
		}
	}

	// On a month view, excluded and future-dated unrated entries do not inflate ConcernNoRate.
	left := spent("chf-left", "Coop", "fun", day(10), 20_00)
	left.AccountID, left.Amount.Currency, left.ExcludeFromReports = "swiss", "CHF", true
	later := spent("chf-later", "Coop", "fun", day(28), 30_00)
	later.AccountID, later.Amount.Currency = "swiss", "CHF"
	kerneltest.Seed(t, f, kernel.Transactions, left, later)
	month := page(t, api, transactions.View{})
	for _, c := range month.Concerns {
		if c.Kind == transactions.ConcernNoRate && c.Count != 1 {
			t.Errorf("month ConcernNoRate Count = %d, want 1 (ignoring left-out and later)", c.Count)
		}
	}
}

func TestOddCurrencyEntryDoesNotCloseAccount(t *testing.T) {
	f, api := household(t)
	odd := spent("odd", "Shop", "fun", day(3), 5_00)
	odd.AccountID = "euro"
	kerneltest.Seed(t, f, kernel.Transactions, odd)
	f.Broken("dollars in an account in euros", integrity.CheckCurrencyMismatch)
	p, err := api.Page(t.Context(), transactions.View{AccountIDs: []string{"euro"}})
	if err != nil {
		t.Fatalf("page of the account failed: %v", err)
	}
	if p.Count == 0 {
		t.Fatal("expected odd entry to stay listed")
	}
	for _, g := range p.Groups {
		for _, r := range g.Rows {
			if r.ID == "odd" && r.Balance != nil {
				t.Errorf("odd entry should have no running balance, got %v", *r.Balance)
			}
		}
	}
}

func TestSplitWithEmptyAndDeletedCategoryCountsOnceInNoCategory(t *testing.T) {
	f, api := household(t)
	x := spent("halves", "SplitShop", "", day(3), 10_00)
	x.Splits = []domain.CategorySplit{{Amount: usd(-4_00)}, {CategoryID: "gone-for-good", Amount: usd(-6_00)}}
	kerneltest.Seed(t, f, kernel.Transactions, x)
	p := page(t, api, transactions.View{Shop: "SplitShop", By: transactions.ByCategory})
	for _, g := range p.Groups {
		if g.Count > p.Count {
			t.Errorf("group %q has count %d, page has %d", g.ID, g.Count, p.Count)
		}
	}
}

func TestOneAccountStandingForOverdrawnPropertyAndZeroDebt(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "overdrawn", Name: "Overdrawn", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD", OpeningBalance: usd(-96_00)},
		domain.Account{ID: "house", Name: "Main House", Type: domain.TypeProperty, Class: domain.ClassAsset, Currency: "USD", OpeningBalance: usd(300_000_00)},
		domain.Account{ID: "zero-card", Name: "Zero Card", Type: domain.TypeCreditCard, Class: domain.ClassLiability, LiabilitySign: domain.LiabilityNegativeOwed, Currency: "USD"},
	)
	odEntry := spent("od-1", "Shop", "fun", day(2), 10_00)
	odEntry.AccountID = "overdrawn"
	zcOut := spent("zc-1", "Shop", "fun", day(2), 10_00)
	zcOut.AccountID = "zero-card"
	zcIn := spent("zc-2", "Pay", "pay", day(3), -10_00)
	zcIn.AccountID = "zero-card"
	hEntry := spent("h-1", "Tax", "home", day(2), 30_00)
	hEntry.AccountID = "house"
	kerneltest.Seed(t, f, kernel.Transactions, odEntry, zcOut, zcIn, hEntry)
	od := page(t, api, transactions.View{AccountIDs: []string{"overdrawn"}}).Answer
	if !od.Overdrawn || od.Balance == nil || od.Balance.Amount != 106_00 {
		t.Errorf("overdrawn checking = Overdrawn:%v Balance:%v, want true / 10600 USD", od.Overdrawn, od.Balance)
	}
	zc := page(t, api, transactions.View{AccountIDs: []string{"zero-card"}}).Answer
	if !zc.Owed || zc.Balance == nil || zc.Balance.Amount != 0 {
		t.Errorf("zero-balance credit card = Owed:%v Balance:%v, want true / 0 USD", zc.Owed, zc.Balance)
	}
	house := page(t, api, transactions.View{AccountIDs: []string{"house"}}).Answer
	if !house.Worth || house.Balance == nil || house.Balance.Amount != 299_970_00 {
		t.Errorf("house = Worth:%v Balance:%v, want true / 29997000 USD", house.Worth, house.Balance)
	}
}

func TestAnswerBreaksOutLeftOutAndLater(t *testing.T) {
	f, api := household(t)
	both := spent("both-left-later", "Kiosk", "fun", day(28), 10_00)
	both.ExcludeFromReports = true
	kerneltest.Seed(t, f, kernel.Transactions, both)
	month := page(t, api, transactions.View{}).Answer
	// lunch (left out), concert (later), both-left-later (both -> counts as later only).
	if month.LeftOut != 1 || month.Later != 2 || month.Uncounted != 3 {
		t.Errorf("month Answer = LeftOut:%d Later:%d Uncounted:%d, want 1 / 2 / 3", month.LeftOut, month.Later, month.Uncounted)
	}
	// On one account, left-out entries are in In and Out, so LeftOut stays 0.
	acct := page(t, api, transactions.View{AccountIDs: []string{"checking"}}).Answer
	if acct.LeftOut != 0 || acct.Later != 2 {
		t.Errorf("account Answer = LeftOut:%d Later:%d, want 0 / 2", acct.LeftOut, acct.Later)
	}
}

func TestMoneyBackBesideUnratedSpendingUsesKnownCases(t *testing.T) {
	f, api := household(t)
	jan := func(d int) time.Time { return time.Date(2026, time.January, d, 0, 0, 0, 0, time.UTC) }
	unrated := spent("jan-chf", "Mix", "fun", jan(5), 50_00)
	unrated.AccountID, unrated.Amount.Currency = "swiss", "CHF"
	back := spent("jan-back", "Mix", "fun", jan(6), -20_00)
	back.MoneyBack = true
	kerneltest.Seed(t, f, kernel.Transactions, unrated, back)

	month := page(t, api, transactions.View{Time: transactions.Time{Kind: transactions.Month, From: jan(1)}}).Answer
	if month.Case != transactions.CameBackKnown {
		t.Errorf("month Case = %q, want %q", month.Case, transactions.CameBackKnown)
	}
	found := page(t, api, transactions.View{Search: "Mix", Time: transactions.Time{Kind: transactions.AllDays}}).Answer
	if found.Case != transactions.FoundBackKnown {
		t.Errorf("found Case = %q, want %q", found.Case, transactions.FoundBackKnown)
	}
}
