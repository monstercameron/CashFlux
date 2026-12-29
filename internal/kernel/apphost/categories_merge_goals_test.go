// SPDX-License-Identifier: MIT

package apphost

import (
	"fmt"
	"io"
	"math/rand/v2"
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/kernelread/goalbook"
	"github.com/monstercameron/CashFlux/internal/money"
)

func catTestDay(y, m, d int) time.Time { return time.Date(y, time.Month(m), d, 0, 0, 0, 0, time.UTC) }
func catTestUSD(c int64) money.Money   { return money.New(c, "USD") }

type catMergeWorld struct {
	t   *testing.T
	h   *Host
	now time.Time
}

func newCatMergeWorld(t *testing.T, today time.Time) *catMergeWorld {
	t.Helper()
	w := &catMergeWorld{t: t, now: today.Add(12 * time.Hour)}
	app, err := appstate.New(io.Discard, false)
	if err != nil {
		t.Fatal(err)
	}
	app.SetClock(func() time.Time { return w.now })
	w.h, err = New(app, Options{Settings: device.New(app, device.Options{})})
	if err != nil {
		t.Fatal(err)
	}
	w.putAccounts(
		domain.Account{ID: "chk", Name: "Checking", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: catTestUSD(50_000_00)},
		domain.Account{ID: "sav", Name: "Savings", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "USD", OpeningBalance: catTestUSD(50_000_00)},
	)
	return w
}

func (w *catMergeWorld) do(plan func(*kernel.Tx) error) kernel.Receipt {
	w.t.Helper()
	r, err := w.h.Kernel.Do(w.t.Context(), kernel.Command{Name: "seed", Needs: kernel.EditRecords, Plan: plan})
	if err != nil {
		w.t.Fatal(err)
	}
	return r
}

func (w *catMergeWorld) putAccounts(all ...domain.Account) {
	w.do(func(tx *kernel.Tx) error {
		for _, a := range all {
			if err := kernel.Put(tx, kernel.Accounts, a); err != nil {
				return err
			}
		}
		return nil
	})
}

func seedInto[T any](w *catMergeWorld, c kernel.Collection[T], all ...T) {
	w.t.Helper()
	w.do(func(tx *kernel.Tx) error {
		for _, v := range all {
			if err := kernel.Put(tx, c, v); err != nil {
				return err
			}
		}
		return nil
	})
}

func readAll[T any](w *catMergeWorld, c kernel.Collection[T]) []T {
	w.t.Helper()
	out, err := kernel.Query(w.t.Context(), w.h.Kernel, func(r kernel.Reader) ([]T, error) { return kernel.List(r, c) })
	if err != nil {
		w.t.Fatal(err)
	}
	return out
}

func (w *catMergeWorld) goalMoney(id string) money.Money {
	w.t.Helper()
	all, err := kernel.Query(w.t.Context(), w.h.Kernel, func(r kernel.Reader) ([]domain.Goal, error) {
		return goalbook.All(r, w.now)
	})
	if err != nil {
		w.t.Fatal(err)
	}
	for _, g := range all {
		if g.ID == id {
			return g.CurrentAmount
		}
	}
	w.t.Fatalf("goal %q not found", id)
	return money.Money{}
}

func (w *catMergeWorld) merge(from, into string) categories.Merged {
	w.t.Helper()
	d, err := w.h.Categories.Category(w.t.Context(), from)
	if err != nil {
		w.t.Fatal(err)
	}
	m, err := w.h.Categories.Merge(w.t.Context(), categories.Merge{
		FromID: from, Stamp: d.Stamp, Into: categories.MergeTarget{ID: into}, NewID: "fresh",
	})
	if err != nil {
		w.t.Fatal(err)
	}
	return m
}

func spendCat(id, name, parent string) domain.Category {
	return domain.Category{ID: id, Name: name, Kind: domain.KindExpense, ParentID: parent}
}

func catTx(id string, day time.Time, cat string, cents int64) domain.Transaction {
	return domain.Transaction{ID: id, AccountID: "chk", Payee: id, Date: day, CategoryID: cat, Amount: catTestUSD(cents)}
}

func sinkingFund(id, name, cat string, has int64) domain.Goal {
	return domain.Goal{
		ID: id, Name: name, CategoryID: cat, IsSinkingFund: true,
		OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
		TargetAmount: catTestUSD(1000_00), CurrentAmount: catTestUSD(has),
		CreatedAt: catTestDay(2026, 12, 1),
	}
}

// Merging a category with old purchases into a sinking fund's category enters nothing, so it takes nothing from the goal.
func TestMergeIntoFundCategory(t *testing.T) {
	w := newCatMergeWorld(t, catTestDay(2026, 12, 20))
	seedInto(w, kernel.Categories, spendCat("car", "Car", ""), spendCat("tires", "Tires", ""))
	seedInto(w, kernel.Transactions,
		catTx("old1", catTestDay(2025, 3, 3), "tires", -300_00),
		catTx("old2", catTestDay(2026, 2, 3), "tires", -250_00),
	)
	seedInto(w, kernel.Goals, sinkingFund("g", "Car repairs", "car", 500_00))
	before := w.goalMoney("g")
	m := w.merge("tires", "car")
	if got := w.goalMoney("g"); got != before {
		t.Fatalf("after merge: goal holds %v, want %v", got, before)
	}
	w.now = catTestDay(2027, 1, 20).Add(12 * time.Hour)
	if got := w.goalMoney("g"); got != before {
		t.Fatalf("a month later: goal holds %v, want %v", got, before)
	}
	w.now = catTestDay(2026, 12, 20).Add(12 * time.Hour)
	undo, err := w.h.Kernel.Undo(t.Context(), m.Receipt)
	if err != nil {
		t.Fatal(err)
	}
	if got := w.goalMoney("g"); got != before {
		t.Fatalf("after undo: goal holds %v, want %v", got, before)
	}
	if _, err := w.h.Kernel.Undo(t.Context(), undo); err != nil {
		t.Fatal(err)
	}
	if got := w.goalMoney("g"); got != before {
		t.Fatalf("after redo: goal holds %v, want %v", got, before)
	}
}

// Merging two categories that each have a sinking fund leaves both goals' money alone.
func TestMergeTwoFunds(t *testing.T) {
	w := newCatMergeWorld(t, catTestDay(2026, 12, 20))
	seedInto(w, kernel.Categories, spendCat("car", "Car", ""), spendCat("tires", "Tires", ""))
	seedInto(w, kernel.Goals, sinkingFund("g1", "Car repairs", "car", 500_00), sinkingFund("g2", "New tires", "tires", 100_00))
	seedInto(w, kernel.Transactions, catTx("buy", catTestDay(2026, 12, 5), "tires", -300_00))
	if got := w.goalMoney("g1"); got != catTestUSD(500_00) {
		t.Fatalf("before merge g1 = %v, want $500.00", got)
	}
	if got := w.goalMoney("g2"); got != catTestUSD(0) {
		t.Fatalf("before merge g2 = %v, want $0.00", got)
	}
	m := w.merge("tires", "car")
	if got1, got2 := w.goalMoney("g1"), w.goalMoney("g2"); got1 != catTestUSD(500_00) || got2 != catTestUSD(0) {
		t.Fatalf("after merge: g1 = %v (want $500.00), g2 = %v (want $0.00)", got1, got2)
	}
	w.now = catTestDay(2027, 1, 20).Add(12 * time.Hour)
	if got1, got2 := w.goalMoney("g1"), w.goalMoney("g2"); got1 != catTestUSD(500_00) || got2 != catTestUSD(0) {
		t.Fatalf("a month later: g1 = %v (want $500.00), g2 = %v (want $0.00)", got1, got2)
	}
	w.now = catTestDay(2026, 12, 20).Add(12 * time.Hour)
	undo, err := w.h.Kernel.Undo(t.Context(), m.Receipt)
	if err != nil {
		t.Fatal(err)
	}
	if got1, got2 := w.goalMoney("g1"), w.goalMoney("g2"); got1 != catTestUSD(500_00) || got2 != catTestUSD(0) {
		t.Fatalf("after undo: g1 = %v (want $500.00), g2 = %v (want $0.00)", got1, got2)
	}
	if _, err := w.h.Kernel.Undo(t.Context(), undo); err != nil {
		t.Fatal(err)
	}
	if got1, got2 := w.goalMoney("g1"), w.goalMoney("g2"); got1 != catTestUSD(500_00) || got2 != catTestUSD(0) {
		t.Fatalf("after redo: g1 = %v (want $500.00), g2 = %v (want $0.00)", got1, got2)
	}
}

func TestMergeFundSeenOnBudgets(t *testing.T) {
	w := newCatMergeWorld(t, catTestDay(2026, 12, 20))
	seedInto(w, kernel.Categories, spendCat("car", "Car", ""), spendCat("tires", "Tires", ""))
	seedInto(w, kernel.Transactions,
		catTx("dec", catTestDay(2026, 12, 3), "tires", -120_00),
		catTx("nov", catTestDay(2026, 11, 3), "tires", -80_00),
	)
	seedInto(w, kernel.Goals, sinkingFund("g", "Car repairs", "car", 500_00))
	seedInto(w, kernel.Budgets, domain.Budget{
		ID: "b", Name: "Car", CategoryID: "car", Period: domain.PeriodMonthly,
		Limit: catTestUSD(400_00), Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID,
		EffectiveFrom: catTestDay(2026, 9, 1),
	})
	w.merge("tires", "car")
	if got := w.goalMoney("g"); got != catTestUSD(500_00) {
		t.Fatalf("goal = %v, want $500.00", got)
	}
	for _, m := range []time.Time{catTestDay(2026, 11, 1), catTestDay(2026, 12, 1)} {
		p, err := w.h.Budgets.Page(t.Context(), budgets.View{From: m, To: m.AddDate(0, 1, -1)})
		if err != nil {
			t.Fatal(err)
		}
		if !p.Budgets[0].FromGoals.IsZero() {
			t.Fatalf("%s: from goals = %v, want $0.00", m.Format("Jan"), p.Budgets[0].FromGoals)
		}
	}
}

func TestMergeSplitIntoFundCategory(t *testing.T) {
	w := newCatMergeWorld(t, catTestDay(2026, 12, 20))
	seedInto(w, kernel.Categories, spendCat("car", "Car", ""), spendCat("tires", "Tires", ""), spendCat("food", "Food", ""))
	seedInto(w, kernel.Transactions, domain.Transaction{
		ID: "split1", AccountID: "chk", Payee: "Store", Date: catTestDay(2026, 11, 10), Amount: catTestUSD(-250_00),
		Splits: []domain.CategorySplit{
			{CategoryID: "tires", Amount: catTestUSD(-200_00)},
			{CategoryID: "food", Amount: catTestUSD(-50_00)},
		},
	})
	seedInto(w, kernel.Goals, sinkingFund("g", "Car repairs", "car", 500_00))
	w.merge("tires", "car")
	if got := w.goalMoney("g"); got != catTestUSD(500_00) {
		t.Fatalf("after split merge: goal = %v, want $500.00", got)
	}
}

func TestMergeFundViaForget(t *testing.T) {
	for _, withKey := range []bool{true, false} {
		name := "withoutMergesKey"
		if withKey {
			name = "withMergesKey"
		}
		t.Run(name, func(t *testing.T) {
			w := newCatMergeWorld(t, catTestDay(2026, 12, 20))
			seedInto(w, kernel.Categories, spendCat("car", "Car", ""))
			seedInto(w, kernel.Transactions, catTx("old", catTestDay(2025, 3, 3), "tires", -300_00))
			seedInto(w, kernel.Goals, sinkingFund("g", "Car repairs", "car", 500_00))
			if withKey {
				w.do(func(tx *kernel.Tx) error {
					return kernel.SetValue(tx, kernel.Values, kernel.MergesKey, `{"tires":"car"}`)
				})
			}
			w.do(func(tx *kernel.Tx) error {
				return categories.Forget(tx, "tires", "car", "")
			})
			if got := w.goalMoney("g"); got != catTestUSD(500_00) {
				t.Fatalf("after forget (%s): goal = %v, want $500.00", name, got)
			}
		})
	}
}

func TestMergeFundRefileSingleStillTakes(t *testing.T) {
	w := newCatMergeWorld(t, catTestDay(2026, 12, 20))
	seedInto(w, kernel.Categories, spendCat("car", "Car", ""), spendCat("tires", "Tires", ""))
	seedInto(w, kernel.Goals, sinkingFund("g", "Car repairs", "car", 500_00))
	seedInto(w, kernel.Transactions, catTx("old", catTestDay(2025, 3, 3), "tires", -300_00))
	seedInto(w, kernel.Transactions, catTx("old", catTestDay(2025, 3, 3), "car", -300_00))
	if got := w.goalMoney("g"); got != catTestUSD(200_00) {
		t.Fatalf("refiling one purchase: goal = %v, want $200.00", got)
	}
}

// A planned purchase moved into a sinking fund's category leaves the goal alone on the merge day
// and draws from it on the purchase's day, matching a purchase planned there from the start.
func TestMergePlannedPurchaseStillDrawsLater(t *testing.T) {
	for _, merge := range []bool{false, true} {
		name := "direct"
		if merge {
			name = "merged"
		}
		t.Run(name, func(t *testing.T) {
			w := newCatMergeWorld(t, catTestDay(2026, 12, 20))
			seedInto(w, kernel.Categories, spendCat("car", "Car", ""), spendCat("tires", "Tires", ""))
			seedInto(w, kernel.Goals, sinkingFund("g", "Car repairs", "car", 500_00))
			cat := "car"
			if merge {
				cat = "tires"
			}
			seedInto(w, kernel.Transactions, catTx("plan", catTestDay(2027, 1, 5), cat, -50_00))
			if merge {
				w.merge("tires", "car")
			}
			if got := w.goalMoney("g"); got != catTestUSD(500_00) {
				t.Fatalf("on merge day: goal = %v, want $500.00", got)
			}
			w.now = catTestDay(2027, 1, 20).Add(12 * time.Hour)
			if got := w.goalMoney("g"); got != catTestUSD(450_00) {
				t.Fatalf("on 20 Jan: goal = %v, want $450.00", got)
			}
		})
	}
}

func TestMergeFundsRandom(t *testing.T) {
	const seeds = 200
	for seed := range seeds {
		r := rand.New(rand.NewPCG(uint64(seed)+1, 7))
		today := catTestDay(2026, 12, 20)
		w := newCatMergeWorld(t, today)
		nCats := 3 + r.IntN(4)
		cats := make([]domain.Category, nCats)
		for i := range nCats {
			parent := ""
			if i > 0 && r.IntN(3) == 0 {
				parent = cats[r.IntN(i)].ID
			}
			cats[i] = spendCat(fmt.Sprintf("c%d", i), fmt.Sprintf("Cat %d", i), parent)
		}
		seedInto(w, kernel.Categories, cats...)
		nGoals := 1 + r.IntN(4)
		goals := make([]domain.Goal, nGoals)
		for i := range nGoals {
			catID := cats[r.IntN(nCats)].ID
			goals[i] = sinkingFund(fmt.Sprintf("g%d", i), fmt.Sprintf("Goal %d", i), catID, int64(50_00+r.IntN(500_00)))
		}
		seedInto(w, kernel.Goals, goals...)
		nTxns := 3 + r.IntN(10)
		for i := range nTxns {
			daysAgo := r.IntN(400) - 20 // includes past, today, and up to 19 days ahead
			day := today.AddDate(0, 0, -daysAgo)
			amt := -int64(10_00 + r.IntN(200_00))
			tx := catTx(fmt.Sprintf("t%d", i), day, cats[r.IntN(nCats)].ID, amt)
			if r.IntN(3) == 0 {
				part := amt / 2
				tx.CategoryID = ""
				tx.Splits = []domain.CategorySplit{
					{CategoryID: cats[r.IntN(nCats)].ID, Amount: catTestUSD(part)},
					{CategoryID: cats[r.IntN(nCats)].ID, Amount: catTestUSD(amt - part)},
				}
			}
			seedInto(w, kernel.Transactions, tx)
		}
		snapshot := func() map[string]money.Money {
			out := make(map[string]money.Money, len(goals))
			for _, g := range readAll(w, kernel.Goals) {
				out[g.ID] = g.CurrentAmount
			}
			return out
		}
		before := snapshot()
		a := cats[r.IntN(nCats)].ID
		b := cats[r.IntN(nCats)].ID
		for b == a {
			b = cats[r.IntN(nCats)].ID
		}
		m := w.merge(a, b)
		if after := snapshot(); !reflect.DeepEqual(before, after) {
			t.Fatalf("seed %d: merge %s->%s changed goal money: before=%v after=%v", seed, a, b, before, after)
		}
		undo, err := w.h.Kernel.Undo(t.Context(), m.Receipt)
		if err != nil {
			t.Fatalf("seed %d: undo: %v", seed, err)
		}
		if afterUndo := snapshot(); !reflect.DeepEqual(before, afterUndo) {
			t.Fatalf("seed %d: undo changed goal money: before=%v after=%v", seed, before, afterUndo)
		}
		if _, err := w.h.Kernel.Undo(t.Context(), undo); err != nil {
			t.Fatalf("seed %d: redo: %v", seed, err)
		}
		if afterRedo := snapshot(); !reflect.DeepEqual(before, afterRedo) {
			t.Fatalf("seed %d: redo %s->%s changed goal money: before=%v after=%v", seed, a, b, before, afterRedo)
		}
	}
}
