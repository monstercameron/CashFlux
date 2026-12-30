// SPDX-License-Identifier: MIT

package assistant

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

func TestTheMonthSoFar(t *testing.T) {
	h := household(t)
	got := must(h.Insights(t.Context()))(t).Month
	if got.Spent.Amount != usd(140000) || !got.Before.Equal(day(2, 18)) || got.Compared != More || got.Difference != usd(20000) || got.Mover != "Groceries" || got.MoverCompared != More {
		t.Errorf("%+v", got)
	}
	// On the last day the whole months are compared.
	h.Clock.Set(day(3, 31).Add(9 * time.Hour))
	if got := must(h.Insights(t.Context()))(t).Month; !got.Before.Equal(day(2, 28)) || got.Difference != usd(20000) {
		t.Errorf("%+v", got)
	}
}

// Home says "Without a category changed the most" of the same payments.
func TestWhatHasNoCategoryCanChangeMost(t *testing.T) {
	h := household(t)
	kerneltest.Seed(t, h.Fixture, kernel.Transactions, pay("cash", day(3, 14), "Market", "", -20001))
	if got := must(h.Insights(t.Context()))(t).Month; got.Mover != "" || got.MoverCompared != More || got.Difference != usd(40001) {
		t.Errorf("Groceries rose by less than what has no category: %+v", got)
	}
}

func TestShifts(t *testing.T) {
	h := household(t)
	shifts := func() []Shift { return must(h.Insights(t.Context()))(t).Shifts }
	got := shifts()
	if len(got) != 1 || got[0].CategoryID != "food" || got[0].Compared != More || got[0].Difference != usd(20000) || got[0].Usual != usd(20000) || got[0].Spent.Amount != usd(40000) ||
		got[0].Purchases != 1 || !got[0].From.Equal(day(3, 1)) || !got[0].To.Equal(day(3, 18)) {
		t.Fatalf("%+v", got)
	}
	_, err := h.Judge(t.Context(), got[0].ID, "whatever")
	isError(t, err, kernel.ErrInvalid)
	_, err = h.Judge(t.Context(), "gone|2026-03", OneTime)
	isError(t, err, kernel.ErrNotFound)
	must(h.Judge(t.Context(), got[0].ID, OneTime))(t)
	must(h.Judge(t.Context(), got[0].ID, OneTime))(t)
	if left := shifts(); len(left) != 0 {
		t.Errorf("%+v", left)
	}
	// In April the usual amount is that of January and February, and March counts for nothing.
	kerneltest.Seed(t, h.Fixture, kernel.Transactions, pay("rent-4", day(4, 2), "Landlord", "rent", -100000), pay("food-4", day(4, 5), "Corner shop", "food", -20000), pay("food-4b", day(4, 6), "Butcher", "food", -20000))
	h.Clock.Set(day(4, 18).Add(9 * time.Hour))
	if got := shifts(); len(got) != 1 || got[0].Difference != usd(20000) {
		t.Errorf("%+v", got)
	}
	h.Clock.Set(day(3, 18).Add(9 * time.Hour))
	must(h.Judge(t.Context(), got[0].ID, Expected))(t)
	h.Clock.Set(day(4, 18).Add(9 * time.Hour))
	if got := shifts(); len(got) != 0 {
		t.Errorf("400 is expected since March: %+v", got)
	}
	kerneltest.Seed(t, h.Fixture, kernel.Transactions, pay("food-4c", day(4, 7), "Fishmonger", "food", -30000))
	if got := shifts(); len(got) != 1 || got[0].Usual != usd(40000) || got[0].Spent.Amount != usd(70000) || got[0].Difference != usd(30000) {
		t.Errorf("700 against the 400 of March: %+v", got)
	}
	h.Identity.Become(domain.RoleViewer)
	_, err = h.Judge(t.Context(), "food|2026-04", OneTime)
	isError(t, err, kernel.ErrForbidden)
}

// Half a cent of the usual amount counts as a whole one, as in every other amount.
func TestTheUsualAmountRoundsAsMoneyDoes(t *testing.T) {
	h := household(t)
	must(h.Judge(t.Context(), "food|2026-03", OneTime))(t)
	kerneltest.Seed(t, h.Fixture, kernel.Transactions, pay("cent", day(2, 7), "Corner shop", "food", -1),
		pay("rent-4", day(4, 2), "Landlord", "rent", -100000), pay("food-4", day(4, 5), "Corner shop", "food", -40000))
	h.Clock.Set(day(4, 18).Add(9 * time.Hour))
	if got := must(h.Insights(t.Context()))(t).Shifts; len(got) != 1 || got[0].Usual != usd(20001) || got[0].Difference != usd(19999) {
		t.Errorf("$200.00 and $200.01 are $200.01 a month: %+v", got)
	}
}

// Less than usual is said too, without payments that explain it.
func TestSpendingLess(t *testing.T) {
	h := household(t)
	h.do(t, func(tx *kernel.Tx) error { _, err := kernel.Delete(tx, kernel.Transactions, "rent-2603"); return err })
	got := must(h.Insights(t.Context()))(t).Shifts
	at := slices.IndexFunc(got, func(s Shift) bool { return s.CategoryID == "rent" })
	if at != 0 || got[at].Compared != Less || got[at].Difference != usd(100000) || got[at].Usual != usd(100000) || got[at].Spent.Amount != usd(0) || got[at].Purchases != 0 {
		t.Errorf("%+v", got)
	}
}

func TestManySmallPurchases(t *testing.T) {
	h := household(t)
	for month := time.Month(0); month <= 3; month++ {
		kerneltest.Seed(t, h.Fixture, kernel.Transactions, pay(fmt.Sprintf("fun-%d", month), day(month, 6), "Cinema", "fun", -2000))
	}
	for i := range 9 {
		kerneltest.Seed(t, h.Fixture, kernel.Transactions, pay(fmt.Sprintf("small-%d", i), day(3, 7+i), fmt.Sprintf("Shop %d", i), "fun", -1000))
	}
	got := must(h.Insights(t.Context()))(t).Shifts
	at := slices.IndexFunc(got, func(s Shift) bool { return s.CategoryID == "fun" })
	if at < 0 || got[at].Difference != usd(9000) || got[at].Purchases != 0 {
		t.Errorf("%+v", got)
	}
}

func TestShiftsNeedThreeMonths(t *testing.T) {
	h := household(t)
	h.do(t, func(tx *kernel.Tx) error {
		for _, id := range []string{"in-2512", "rent-2512", "food-2512"} {
			if _, err := kernel.Delete(tx, kernel.Transactions, id); err != nil {
				return err
			}
		}
		return nil
	})
	if got := must(h.Insights(t.Context()))(t); len(got.Shifts) != 0 || len(got.Habits) != 0 {
		t.Errorf("%+v", got)
	}
}

func TestHabits(t *testing.T) {
	h := household(t)
	for on := day(0, 1); on.Before(day(3, 1)); on = on.AddDate(0, 0, 1) {
		if on.Weekday() == time.Saturday || on.Weekday() == time.Sunday {
			kerneltest.Seed(t, h.Fixture, kernel.Transactions, pay("out-"+on.Format(time.DateOnly), on, "Cafe", "fun", -30000))
		}
	}
	got := must(h.Insights(t.Context()))(t).Habits
	if !slices.Contains(kinds(got), HabitWeekend) {
		t.Fatalf("%+v", got)
	}
	for _, habit := range got {
		if !habit.Amount.IsPositive() {
			t.Errorf("%+v", habit)
		}
	}
}

// Judgements belong to the category's ID: renaming a category keeps its judgement, two categories
// with the same name do not share one, a category named after another's ID does not inherit it, and
// judging can be undone (#580).
func TestJudgementsStayWithTheCategoryID(t *testing.T) {
	h := household(t)
	kerneltest.Seed(t, h.Fixture, kernel.Categories,
		domain.Category{ID: "d1", Name: "Dining", Kind: domain.KindExpense},
		domain.Category{ID: "d2", Name: "Dining", Kind: domain.KindExpense},
		domain.Category{ID: "alias", Name: "food", Kind: domain.KindExpense},
	)
	for _, cat := range []string{"d1", "d2", "alias"} {
		for month := time.Month(0); month <= 2; month++ {
			kerneltest.Seed(t, h.Fixture, kernel.Transactions, pay(fmt.Sprintf("%s-%d", cat, month), day(month, 5), "Place", cat, -20000))
		}
		kerneltest.Seed(t, h.Fixture, kernel.Transactions, pay(cat+"-3", day(3, 5), "Place", cat, -40000))
	}
	has := func(catID string) bool {
		return slices.ContainsFunc(must(h.Insights(t.Context()))(t).Shifts, func(s Shift) bool { return s.CategoryID == catID })
	}
	for _, catID := range []string{"food", "d1", "d2", "alias"} {
		if !has(catID) {
			t.Fatalf("expected initial shift for %s", catID)
		}
	}
	// Judging "food" hides "food" even after rename, and must not hide category "alias" whose Name is "food".
	receipt := must(h.Judge(t.Context(), "food|2026-03", OneTime))(t)
	if has("food") {
		t.Error("food should be hidden after judging")
	}
	if !has("alias") {
		t.Error("category named \"food\" should not share judgement of category with ID \"food\"")
	}
	h.do(t, func(tx *kernel.Tx) error {
		cat, err := kernel.Require(tx, kernel.Categories, "food")
		if err != nil {
			return err
		}
		cat.Name = "Market"
		return kernel.Put(tx, kernel.Categories, cat)
	})
	if has("food") {
		t.Error("judgement was lost after renaming category")
	}
	// Undoing Judge brings the shift back.
	must(h.Undo(t.Context(), receipt))(t)
	if !has("food") {
		t.Error("undoing Judge did not restore the shift")
	}
	// Two categories with the same name do not share a judgement.
	must(h.Judge(t.Context(), "d1|2026-03", OneTime))(t)
	if has("d1") || !has("d2") {
		t.Errorf("same-name categories: d1=%v d2=%v", has("d1"), has("d2"))
	}
}
