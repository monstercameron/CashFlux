// SPDX-License-Identifier: MIT

package investments_test

import (
	"errors"
	"math/rand/v2"
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/investments"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// moving returns the form of a holding with another account chosen.
func moving(t testing.TB, api investments.API, id, account string) investments.Edit {
	t.Helper()
	form, err := api.Form(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	if form.Edit.AccountID != form.Account.ID {
		t.Errorf("the form says %q, and the holding is in %q", form.Edit.AccountID, form.Account.ID)
	}
	form.Edit.AccountID = account
	return *form.Edit
}

// A holding moves what is still held while past sales stay in the account where they took place.
// No balance changes, nothing is booked, and what is there already stays beside it (#630).
func TestMove(t *testing.T) {
	f, api := traded(t)
	kerneltest.Seed(t, f, kernel.Accounts, account("other", domain.TypeRetirement, usd(1000), on(2024, 1, 1)))
	same := holding("same", "other", 1, 100, 100)
	same.Ticker = "Th"
	h := holding("h", "broker", 10, 100000, 15000)
	h.Lots = []domain.Lot{{ID: "first", Date: on(2024, 1, 10), Shares: 4, CostBasisMinor: 40000, Note: "gift"}, {ID: "second", Date: on(2025, 6, 1), Shares: 3, CostBasisMinor: 45000}}
	h.Sector, h.Region, h.ExpenseRatioBps = "Energy", "World", 12
	kerneltest.Seed(t, f, kernel.Holdings, h, same)
	kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "div", Name: "Dividends", Kind: domain.KindIncome})
	works(t)(api.Sell(t.Context(), investments.Order{ID: "sold", HoldingID: "h", Day: today, Shares: one, Received: usd(16000), Stamp: open(t, api, "h").Stamp}))
	works(t)(api.RecordIncome(t.Context(), investments.Income{ID: "paid", HoldingID: "h", Day: on(2026, 2, 1), Amount: usd(700), CategoryID: "div"}))
	booked := kerneltest.All(t, f, kernel.Transactions)
	old, was := open(t, api, "h"), page(t, api, investments.View{Months: 12})

	want := investments.Move{
		From: investments.MoveSide{AccountID: "broker", Account: "The broker", Balance: usd(500700), Before: worth(135000, 0), After: worth(0, 0)},
		To:   investments.MoveSide{AccountID: "other", Account: "The other", Balance: usd(1000), Before: worth(100, 0), After: worth(135100, 0), Behind: true},
	}
	if got, err := api.PreviewMove(t.Context(), "h", "other"); err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v, %v\nwant %+v", got, err, want)
	}
	before := f.Store.Dump()
	edit := moving(t, api, "h", "other")
	receipt, err := api.Edit(t.Context(), edit)
	done(t, receipt, err)
	now := open(t, api, "h")
	if now.AccountID != "other" || now.Account != "The other" || now.ID != "h" {
		t.Errorf("%+v", now.Row)
	}
	now.AccountID, now.Account, now.Stamp = old.AccountID, old.Account, old.Stamp
	for i := range now.Purchases {
		now.Purchases[i].Stamp = old.Stamp
	}
	if !reflect.DeepEqual(now, old) {
		t.Errorf("more changed than the account:\n%+v\n%+v", now, old)
	}
	if got := kerneltest.All(t, f, kernel.Transactions); !reflect.DeepEqual(got, booked) {
		t.Errorf("transactions %+v, want %+v", got, booked)
	}
	is := page(t, api, investments.View{Months: 12})
	if !reflect.DeepEqual(is.Total, was.Total) || !reflect.DeepEqual(is.Result, was.Result) || !reflect.DeepEqual(is.Opening, was.Opening) || !reflect.DeepEqual(is.Points, was.Points) {
		t.Errorf("total %+v, result %+v, opening %+v", is.Total, is.Result, is.Opening)
	}
	if len(is.Behind) != 1 || is.Behind[0] != (investments.Behind{AccountID: "other", Account: "The other", Balance: usd(1000), Holdings: usd(135100)}) {
		t.Errorf("behind %+v", is.Behind)
	}
	if sale, err := api.Sale(t.Context(), "sold"); err != nil || sale.AccountID != "broker" || !sale.CanTakeBack {
		t.Errorf("%+v, %v", sale, err)
	}
	if _, err := api.Edit(t.Context(), edit); !errors.Is(err, kernel.ErrConflict) {
		t.Errorf("sent twice: %v", err)
	}
	undo(t, f, receipt, before)

	// The old account can be closed, the sale stays in it, and taking the sale back restores the shares
	// to the holding where it is now.
	works(t)(api.Edit(t.Context(), moving(t, api, "h", "other")))
	closed := account("broker", domain.TypeInvestment, usd(500000), on(2024, 1, 1))
	closed.Archived = true
	kerneltest.Seed(t, f, kernel.Accounts, closed)
	if sale, err := api.Sale(t.Context(), "sold"); err != nil || sale.AccountID != "broker" || !sale.CanTakeBack {
		t.Errorf("sale with archived old account: %+v, %v", sale, err)
	}
	works(t)(api.TakeBack(t.Context(), "sold"))
	if h := open(t, api, "h"); h.Shares != 10*one || *h.Cost != usd(100000) || h.AccountID != "other" {
		t.Errorf("%+v", h.Row)
	}
}

func worth(cents int64, noValue int, missing ...string) investments.HeldWorth {
	return investments.HeldWorth{Total: kernel.Total{Amount: usd(cents), Missing: missing}, NoValue: noValue}
}

// What has no value is named, and does not look as if it were worth nothing.
func TestMovePreviewNamesWhatIsUnknown(t *testing.T) {
	f, api := empty(t)
	kerneltest.Seed(t, f, kernel.Accounts, account("a", domain.TypeInvestment, usd(5000), on(2024, 1, 1)), account("b", domain.TypeInvestment, usd(5000), on(2024, 1, 1)))
	yen, unpriced, plain := holding("yen", "a", 1, 100, 500), holding("unpriced", "a", 1, 100, 0), holding("plain", "b", 1, 100, 300)
	yen.Currency, unpriced.PriceAsOf = "JPY", on(2026, 3, 1)
	kerneltest.Seed(t, f, kernel.Holdings, yen, unpriced, plain)
	for id, want := range map[string][4]investments.HeldWorth{
		"yen":      {worth(0, 1, "JPY"), worth(0, 1), worth(300, 0), worth(300, 0, "JPY")},
		"unpriced": {worth(0, 1, "JPY"), worth(0, 0, "JPY"), worth(300, 0), worth(300, 1)},
	} {
		got, err := api.PreviewMove(t.Context(), id, "b")
		if sides := [4]investments.HeldWorth{got.From.Before, got.From.After, got.To.Before, got.To.After}; err != nil || !reflect.DeepEqual(sides, want) {
			t.Errorf("%s: got %+v, %v\nwant %+v", id, sides, err, want)
		}
	}
}

func TestMoveRefuses(t *testing.T) {
	f, api := traded(t)
	closed := account("closed", domain.TypeInvestment, usd(1), on(2024, 1, 1))
	closed.Archived = true
	kerneltest.Seed(t, f, kernel.Accounts, closed, account("cash", domain.TypeChecking, usd(1), on(2024, 1, 1)), account("fine", domain.TypeCrypto, usd(1), on(2024, 1, 1)))
	kerneltest.Seed(t, f, kernel.Holdings, holding("unclear", "euros", 1, 1, 1))
	before := f.Store.Dump()
	for to, want := range map[string]error{"closed": kernel.ErrNotFound, "cash": kernel.ErrNotFound, "gone": kernel.ErrNotFound} {
		if _, err := api.Edit(t.Context(), moving(t, api, "h", to)); !errors.Is(err, want) {
			t.Errorf("to %s: %v", to, err)
		}
		if _, err := api.PreviewMove(t.Context(), "h", to); !errors.Is(err, want) {
			t.Errorf("preview to %s: %v", to, err)
		}
	}
	_, err := api.Edit(t.Context(), moving(t, api, "h", "euros"))
	refuses(t, err, "account otherAccount")
	var invalid *kernel.InvalidError
	if errors.As(err, &invalid); invalid.Problems[0].Args[0] != "USD" {
		t.Errorf("%v", invalid.Problems[0].Args)
	}
	_, err = api.PreviewMove(t.Context(), "h", "euros")
	refuses(t, err, "account otherAccount")
	_, err = api.PreviewMove(t.Context(), "unclear", "fine")
	refuses(t, err, "currency unclear")
	_, err = api.Edit(t.Context(), investments.Edit{HoldingID: "unclear", AccountID: "fine"})
	refuses(t, err, "currency unclear")
	if _, err = api.PreviewMove(t.Context(), "h", "broker"); !errors.Is(err, kernel.ErrInvalid) {
		t.Errorf("to where it is: %v", err)
	}
	f.Identity.Become(domain.RoleViewer)
	if _, err := api.Edit(t.Context(), moving(t, api, "h", "fine")); !errors.Is(err, kernel.ErrForbidden) {
		t.Errorf("a viewer: %v", err)
	}
	if !reflect.DeepEqual(f.Store.Dump(), before) {
		t.Error("what was refused changed something")
	}
}

// Whatever moves where, the accounts keep their balances and the household its totals, and the preview says
// what the page then shows.
func TestMovesKeepEveryTotal(t *testing.T) {
	moved, behind := 0, 0
	for round := range uint64(60) {
		dice := rand.New(rand.NewPCG(630, round))
		f, api := empty(t)
		accounts, codes := []string{"a", "b", "c", "d"}, []string{"USD", "USD", "EUR", "EUR"}
		for i, id := range accounts {
			a := account(id, []domain.AccountType{domain.TypeInvestment, domain.TypeRetirement, domain.TypeCrypto}[dice.IntN(3)], usd(dice.Int64N(900_000)), on(2025, 1, 10))
			a.Currency, a.OpeningBalance.Currency, a.ExcludeFromNetWorth = codes[i], codes[i], dice.IntN(5) == 0
			kerneltest.Seed(t, f, kernel.Accounts, a)
		}
		ids := []string{"h0", "h1", "h2", "h3", "h4"}
		for _, id := range ids {
			h := holding(id, accounts[dice.IntN(4)], float64(1+dice.IntN(90_000))/1000, dice.Int64N(500_000), dice.Int64N(3)*dice.Int64N(9000)) // float: how shares are saved
			h.Currency = []string{"USD", "EUR", "JPY"}[dice.IntN(3)]
			kerneltest.Seed(t, f, kernel.Holdings, h)
		}
		for range 6 {
			id, to := ids[dice.IntN(5)], accounts[dice.IntN(4)]
			was := page(t, api, investments.View{})
			preview, err := api.PreviewMove(t.Context(), id, to)
			_, failed := api.Edit(t.Context(), moving(t, api, id, to))
			var one, other *kernel.InvalidError
			if errors.As(err, &one) != errors.As(failed, &other) {
				t.Fatalf("round %d: the preview says %v, and Edit %v", round, err, failed)
			}
			if err != nil {
				continue
			}
			if failed != nil {
				t.Fatalf("round %d: the preview allows it: %v", round, failed)
			}
			moved++
			is := page(t, api, investments.View{})
			if !reflect.DeepEqual(is.Total, was.Total) || !reflect.DeepEqual(is.Points, was.Points) {
				t.Fatalf("round %d: %v is %v now", round, was.Total, is.Total)
			}
			for _, side := range []investments.MoveSide{preview.From, preview.To} {
				named := false
				for _, b := range is.Behind {
					if named = named || b.AccountID == side.AccountID; b.AccountID == side.AccountID && b.Holdings != side.After.Amount {
						t.Fatalf("round %d: %+v, the page says %+v", round, side, b)
					}
				}
				for _, a := range is.Accounts {
					if a.ID != side.AccountID {
						continue
					}
					if a.Balance != side.Balance || side.Behind && a.Cash != nil {
						t.Fatalf("round %d: %+v, the page says %+v", round, side, a)
					}
					if a.Cash != nil {
						if rest, err := side.Balance.Sub(side.After.Amount); err != nil || *a.Cash != rest {
							t.Fatalf("round %d: %+v, the page says %v in cash", round, side, a.Cash)
						}
					}
				}
				if len(is.Behind) < 3 && named != side.Behind {
					t.Fatalf("round %d: %+v, the page names %+v", round, side, is.Behind)
				}
				if side.Behind {
					behind++
				}
			}
		}
	}
	if moved < 60 || behind < 20 {
		t.Errorf("%d moves and %d accounts behind say little", moved, behind)
	}
}
