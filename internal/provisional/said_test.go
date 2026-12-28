// SPDX-License-Identifier: MIT

package provisional

import (
	"math"
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/reconcile"
)

func day(d int) time.Time { return time.Date(2026, 3, d, 0, 0, 0, 0, time.UTC) }

func entry(id string, d int, minor int64, source domain.TxnSource) domain.Transaction {
	return domain.Transaction{ID: id, AccountID: "a", Date: day(d), Amount: money.New(minor, "USD"), Source: source}
}

func said(d int, minor int64) domain.SaidBalance {
	return domain.SaidBalance{Day: day(d), Minor: minor, Text: "Correction"}
}

func bank(opening int64) domain.Account {
	return domain.Account{ID: "a", Class: domain.ClassAsset, Currency: "USD", OpeningBalance: money.New(opening, "USD")}
}

func held(t *testing.T, account domain.Account, said []domain.SaidBalance, rows []domain.Transaction) []domain.Transaction {
	t.Helper()
	changes, err := Hold(account, said, rows)
	if err != nil {
		t.Fatal(err)
	}
	return Kept(rows, changes)
}

func amounts(rows []domain.Transaction) map[string]int64 {
	out := map[string]int64{}
	for _, c := range Of("a", rows) {
		out[c.ID] = c.Amount.Amount
	}
	return out
}

// Any balances for any days, on accounts of each sign, whatever entries come and go: each day holds what was said, and
// corrections that fit already change no more.
func TestHoldKeepsWhatWasSaid(t *testing.T) {
	random := rand.New(rand.NewPCG(7, 17))
	accounts := []domain.Account{bank(100_00),
		{ID: "a", Class: domain.ClassLiability, Currency: "USD", OpeningBalance: money.New(-50_00, "USD")},
		{ID: "a", Class: domain.ClassLiability, Currency: "USD", OpeningBalance: money.New(50_00, "USD")}}
	for range 400 {
		account := accounts[random.IntN(len(accounts))]
		var rows []domain.Transaction
		var list []domain.SaidBalance
		for i := range 12 {
			switch id := string(rune('A' + i)); random.IntN(4) {
			case 0:
				list = With(list, said(1+random.IntN(9), int64(random.IntN(2000))-1000))
			case 1:
				if len(rows) > 0 {
					rows = slices.DeleteFunc(rows, func(t domain.Transaction) bool { return !t.IsBalanceCheckpoint() && random.IntN(3) == 0 })
				}
			default:
				rows = append(rows, entry(id, 1+random.IntN(9), int64(random.IntN(2000))-1000, domain.TxnSourceImported))
			}
			rows = held(t, account, list, rows)
			for _, s := range list {
				through, err := ledger.BalanceThrough(account, rows, s.Day)
				if got := reconcile.Stated(through.Amount, reconcile.ConventionFor(account)); err != nil || got != s.Minor {
					t.Fatalf("%v holds %d, want %d, %v", s.Day, got, s.Minor, err)
				}
			}
			if again, err := Hold(account, list, rows); err != nil || len(again) > 0 {
				t.Fatalf("again: %+v, %v", again, err)
			}
			if slices.ContainsFunc(rows, func(t domain.Transaction) bool { return t.IsBalanceCheckpoint() && t.Amount.IsZero() }) {
				t.Fatal("a correction of nothing")
			}
		}
	}
}

// What is typed for the day itself after its balance was said comes on top. What a file has for it was in the balance.
func TestWhatIsTypedOnTheDayComesOnTop(t *testing.T) {
	rows := []domain.Transaction{entry("tea", 5, -3_00, domain.TxnSourceManual)}
	now, err := Said(bank(100_00), rows, day(5), true)
	if err != nil || now.Minor != 97_00 || now.Entered == nil || *now.Entered != -3_00 {
		t.Fatalf("%+v, %v", now, err)
	}
	now.Minor = 90_00
	rows = append(rows, entry("cake", 5, -4_00, domain.TxnSourceManual), entry("bus", 5, -2_00, domain.TxnSourceImported), entry("rent", 4, -1_00, domain.TxnSourceManual))
	rows = held(t, bank(100_00), []domain.SaidBalance{now}, rows)
	if got, err := ledger.BalanceThrough(bank(100_00), rows, day(5)); err != nil || got.Amount != 86_00 {
		t.Errorf("holds %v, %v, want 86.00", got, err)
	}
}

// The account of a household from an earlier version says nothing about its corrections.
func TestDaysReadsWhatOldCorrectionsStoodFor(t *testing.T) {
	old := checkpoint("old", "a", -7_00, day(3))
	twin := checkpoint("twin", "a", -1_00, day(3))
	account := bank(100_00)
	account.SaidBalances = []domain.SaidBalance{said(8, 50_00)}
	days, err := Days(account, []domain.Transaction{old, twin, entry("tea", 2, -3_00, domain.TxnSourceImported)})
	if err != nil || len(days) != 2 || !days[0].Day.Equal(day(3)) || days[0].Minor != 89_00 || days[1].Minor != 50_00 {
		t.Fatalf("%+v, %v", days, err)
	}
	// One entry more, and of two corrections of one day the first one takes it.
	rows := held(t, account, days, []domain.Transaction{old, twin, entry("tea", 2, -3_00, domain.TxnSourceImported), entry("cake", 1, -2_00, domain.TxnSourceImported)})
	if got := amounts(rows); len(got) != 2 || got["old"] != -6_00 || got[IDPrefix+"a-2026-03-08"] != -39_00 {
		t.Errorf("%v", got)
	}
}

func TestTheListOfWhatWasSaid(t *testing.T) {
	list := With(With(With(nil, said(5, 1)), said(2, 2)), said(5, 3))
	if len(list) != 2 || list[0].Minor != 2 || list[1].Minor != 3 {
		t.Fatalf("%+v", list)
	}
	if got := After(list, day(2)); len(got) != 1 || got[0].Minor != 3 {
		t.Errorf("after the 2nd: %+v", got)
	}
	if got := Without(Without(list, day(5)), day(2)); got != nil {
		t.Errorf("without both: %+v", got)
	}
	if _, there := On(list, day(3)); there {
		t.Error("something was said for the 3rd")
	}
}

func TestHoldRefusesWhatCannotBeAdded(t *testing.T) {
	huge := []domain.Transaction{entry("a", 1, math.MaxInt64, domain.TxnSourceManual), entry("b", 1, math.MaxInt64, domain.TxnSourceManual)}
	if _, err := Hold(bank(0), []domain.SaidBalance{said(2, 1)}, huge); err == nil {
		t.Error("Hold added them")
	}
	if _, err := Days(bank(0), append(huge, checkpoint("c", "a", 1, day(3)))); err == nil {
		t.Error("Days added them")
	}
}
