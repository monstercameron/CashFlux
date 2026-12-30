// SPDX-License-Identifier: MIT

package studio

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

// readyAlone works the ready tiles out from records that were read for them only.
func readyAlone(t *testing.T, k *kernel.Kernel) []Ready {
	t.Helper()
	out, err := kernel.Query(t.Context(), k, func(r kernel.Reader) ([]Ready, error) {
		m, err := read(r, k.Now(), "")
		if err != nil {
			return nil, err
		}
		return m.ready()
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// seedVaried stores what the figures treat differently: two currencies with a rate and one without, an
// archived account, splits, refunds, transfers, what is left out of reports, and days still to come.
func seedVaried(t *testing.T, f *kerneltest.Fixture, rng *rand.Rand) {
	t.Helper()
	codes := []string{"USD", "EUR", "JPY", "USD"}
	for i, code := range codes {
		kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: fmt.Sprintf("a%d", i), Name: fmt.Sprintf("Account %d", i), Class: domain.ClassAsset, Type: domain.TypeChecking,
			Currency: code, OpeningBalance: money.New(rng.Int64N(500_000), code), Archived: i == 3})
	}
	kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense},
		domain.Category{ID: "fun", Name: "Fun", Kind: domain.KindExpense}, domain.Category{ID: "pay", Name: "Pay", Kind: domain.KindIncome})
	for i := range 80 {
		at := rng.IntN(len(codes))
		one := domain.Transaction{ID: fmt.Sprintf("t%02d", i), AccountID: fmt.Sprintf("a%d", at), Payee: fmt.Sprintf("Shop %d", rng.IntN(5)), CategoryID: "food",
			Date: f.Today().AddDate(0, 0, 10-rng.IntN(150)), Amount: money.New(-1-rng.Int64N(30_000), codes[at]), ExcludeFromReports: rng.IntN(12) == 0}
		switch rng.IntN(6) {
		case 0:
			one.CategoryID, one.Amount = "pay", money.New(rng.Int64N(90_000)+1, codes[at])
		case 1: // a refund
			one.Amount = one.Amount.Neg()
		case 2:
			part := one.Amount.Amount / 3
			one.CategoryID = ""
			one.Splits = []domain.CategorySplit{{CategoryID: "fun", Amount: money.New(part, codes[at])}, {CategoryID: "food", Amount: money.New(one.Amount.Amount-part, codes[at])}}
		case 3:
			if at != 0 {
				break
			}
			one.CategoryID, one.TransferAccountID, one.TransferGroupID = "", "a3", one.ID
			other := one
			other.ID, other.AccountID, other.TransferAccountID, other.Amount = one.ID+"-to", "a3", "a0", one.Amount.Neg()
			kerneltest.Seed(t, f, kernel.Transactions, other)
		}
		kerneltest.Seed(t, f, kernel.Transactions, one)
	}
}

// TestReadyComesFromTheOpenPage compares the ready tiles that are kept with the page with those worked
// out by themselves: before and after the page is opened, a change, its undo, a new day and a new member.
func TestReadyComesFromTheOpenPage(t *testing.T) {
	for seed := range uint64(8) {
		f := kerneltest.New(t, func(c *kernel.Config) { c.VerifyReads = false })
		f.Store.Write(t, "settings", "app", settings.Settings{BaseCurrency: "USD", FXRates: currency.Quotes(map[string]float64{"EUR": 1.25})})
		seedVaried(t, f, rand.New(rand.NewPCG(seed, 501)))
		svc := New(f.Kernel, Deeds{}).(service)
		same := func(when string) []Ready {
			t.Helper()
			want := readyAlone(t, f.Kernel)
			got, err := svc.Ready(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != len(readyTiles()) || !reflect.DeepEqual(got, want) {
				t.Fatalf("seed %d, %s:\n got %+v\nwant %+v", seed, when, got, want)
			}
			return got
		}
		first := same("before the page is open")
		if _, err := svc.OpenWall(t.Context(), TilesQuery{}); err != nil {
			t.Fatal(err)
		}
		again := same("with the page open")
		if !reflect.DeepEqual(first, again) {
			t.Fatalf("seed %d: opening the page changed the ready tiles", seed)
		}
		for i := range again { // what a caller does to its answer stays with the caller
			again[i].Shown.Title = "changed"
			if again[i].Value != nil {
				again[i].Value.Money.Amount++
			}
			for j := range again[i].Shown.Rows {
				again[i].Shown.Rows[j].Title = "changed"
			}
		}
		same("after the answer was changed")

		receipt, err := f.Kernel.Do(t.Context(), kernel.Command{Name: "test.spend", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
			return kernel.Put(tx, kernel.Transactions, domain.Transaction{ID: "new", AccountID: "a0", CategoryID: "fun", Payee: "Boat", Date: f.Today(), Amount: money.New(-900_000, "USD")})
		}})
		if err != nil {
			t.Fatal(err)
		}
		if after := same("after a change"); reflect.DeepEqual(first, after) {
			t.Fatalf("seed %d: the ready tiles do not show a new transaction", seed)
		}
		if _, err := f.Kernel.Undo(t.Context(), receipt); err != nil {
			t.Fatal(err)
		}
		if undone := same("after its undo"); !reflect.DeepEqual(first, undone) {
			t.Fatalf("seed %d: the ready tiles still show the undone transaction", seed)
		}
		f.Identity.Become(domain.RoleViewer)
		same("for a member who may only look")
		f.Clock.Set(f.Today().AddDate(0, 1, 0))
		same("a month later")
	}
}

// TestReadyOnlyFailsByItself says what is wrong with the ready tiles when they cannot be worked out, also
// while the page can.
func TestReadyOnlyFailsByItself(t *testing.T) {
	f := kerneltest.New(t, func(c *kernel.Config) { c.VerifyReads = false })
	f.Store.Write(t, "settings", "app", settings.Settings{BaseCurrency: "USD"})
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "a", Name: "Bank", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"})
	// Each balance fits. All that was spent does not.
	for i, minor := range []int64{-1 << 62, 1 << 62, -1 << 62, 1 << 62} {
		one := domain.Transaction{ID: fmt.Sprintf("t%d", i), AccountID: "a", CategoryID: "pay", Payee: "Shop", Date: f.Today(), Amount: money.New(minor, "USD")}
		if minor < 0 {
			one.CategoryID = "food"
		}
		kerneltest.Seed(t, f, kernel.Transactions, one)
	}
	kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense}, domain.Category{ID: "pay", Name: "Pay", Kind: domain.KindIncome})
	svc := New(f.Kernel, Deeds{}).(service)
	_, alone := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) ([]Ready, error) {
		m, err := read(r, f.Kernel.Now(), "")
		if err != nil {
			return nil, err
		}
		return m.ready()
	})
	if !errors.Is(alone, money.ErrOverflow) {
		t.Fatalf("the ready tiles say %v, want an amount that does not fit", alone)
	}
	for range 2 { // the second time the page is kept
		_, err := svc.Ready(t.Context())
		if err == nil || err.Error() != alone.Error() {
			t.Fatalf("Ready says %v, alone it says %v", err, alone)
		}
	}
}
