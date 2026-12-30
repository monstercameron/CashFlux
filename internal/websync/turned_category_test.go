// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package websync_test

import (
	"context"
	"fmt"
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/money"
)

// homeCategoryForm changes the category trip in its form.
func homeCategoryForm(change func(*categories.Draft)) homeDo {
	return func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
		f, err := h.Categories.Form(ctx, "trip", "")
		if err != nil {
			return kernel.Receipt{}, err
		}
		change(&f.Draft)
		return h.Categories.Edit(ctx, f.Draft)
	}
}

func homeTurnsToIncome(d *categories.Draft) { d.Name, d.Kind = "Journeys", categories.Income }

// One device makes a category that nothing uses one for income, and gives it a name. Another one, which has not heard of
// it, spends from it. On one device the form refuses this. After they met the category and what is in it are for spending
// again on every device, with their marks. The new name stays, and every device says which categories these are.
func TestACategoryKeepsItsKindWhenAnotherDeviceSpentFromIt(t *testing.T) {
	uses := map[string]func(r *homeRun) homeDo{
		"a purchase":         func(r *homeRun) homeDo { return homeBuy("b", "chk", "USD", "trip", 15_98, r.first) },
		"a purchase in part": func(r *homeRun) homeDo { return homeBuy("b", "chk", "USD", "hotel", 15_98, r.first) },
		"a bill": func(r *homeRun) homeDo {
			return homeTalk("test.bill", func(tx *kernel.Tx) error {
				return kernel.Put(tx, kernel.Recurring, domain.Recurring{ID: "stay", Label: "Stay", AccountID: "chk", CategoryID: "hotel", Amount: money.New(-40_00, "USD"),
					Cadence: domain.CadenceMonthly, NextDue: r.first.AddDate(0, 0, 20)})
			})
		},
		"a budget": func(*homeRun) homeDo {
			return homeTalk("test.budget", func(tx *kernel.Tx) error {
				return kernel.Put(tx, kernel.Budgets, domain.Budget{ID: "limit", Name: "Trips", CategoryID: "trip", OwnerID: domain.GroupOwnerID, Period: domain.PeriodMonthly, Limit: money.New(200_00, "USD")})
			})
		},
	}
	for name, use := range uses {
		for _, asks := range []bool{false, true} {
			for _, order := range [][]int{{0, 1, 2}, {1, 0, 2}} {
				homeStory(t, fmt.Sprintf("%s, asks %v, %c first", name, asks, 'a'+order[0]), 3, func(r *homeRun) {
					r.must(0, "adds the categories", homeTalk("test.categories", func(tx *kernel.Tx) error {
						if err := kernel.Put(tx, kernel.Categories, domain.Category{ID: "trip", Name: "Trips", Kind: domain.KindExpense, Need: domain.NeedWant}); err != nil {
							return err
						}
						return kernel.Put(tx, kernel.Categories, domain.Category{ID: "hotel", Name: "Hotels", Kind: domain.KindExpense, ParentID: "trip", Need: domain.NeedNeed})
					}))
					r.meet()
					r.must(0, "turns", homeCategoryForm(homeTurnsToIncome))
					used := r.must(1, name, use(r))
					if asks {
						r.must(0, "renames", homeCategory("Food"))
						r.must(1, "renames", homeCategory("Eating"))
					}
					if asked := r.meet(order...); asked != asks {
						t.Fatalf("somebody was asked: %v", asked)
					}
					for i, d := range r.devs {
						categoriesAreForSpending(r, 'a'+rune(i), d)
					}
					// nothing is in the way of the change once what was recorded is gone
					r.undoOnActivity(1, used)
					r.must(1, "turns again", homeCategoryForm(homeTurnsToIncome))
					r.meet()
				})
			}
		}
	}
}

func categoriesAreForSpending(r *homeRun, name rune, d *reviewDevice) {
	r.t.Helper()
	want := map[string]domain.Category{
		"trip":  {ID: "trip", Name: "Journeys", Kind: domain.KindExpense, Need: domain.NeedWant},
		"hotel": {ID: "hotel", Name: "Hotels", Kind: domain.KindExpense, ParentID: "trip", Need: domain.NeedNeed},
	}
	for _, c := range d.data().Categories {
		if was, there := want[c.ID]; there && (c.Name != was.Name || c.Kind != was.Kind || c.ParentID != was.ParentID || c.Need != was.Need) {
			r.t.Errorf("device %c has %+v", name, c)
		}
	}
	st, err := d.syncer.SyncStatus(r.ctx)
	d.must("status", err)
	for _, category := range []string{"Journeys", "Hotels"} {
		if !slices.ContainsFunc(st.PaidTwice, func(told settings.PaidTwice) bool {
			return told.What == settings.TwiceCategory && told.Name == category && told.Due.IsZero()
		}) {
			r.t.Errorf("device %c does not say it of %s: %+v", name, category, st.PaidTwice)
		}
	}
}

// One device makes a category one for income, and another one, which has not heard of it, puts a new one into that
// category. After they met both are of one kind on every device: the new one goes with its place, unless something is
// recorded in it that needs the earlier kind.
func TestANewSubcategoryIsOfOneKindWithItsPlace(t *testing.T) {
	for name, test := range map[string]struct {
		buys bool
		want domain.CategoryKind
	}{
		"nothing in it": {want: domain.KindIncome},
		"a purchase":    {buys: true, want: domain.KindExpense},
	} {
		for _, order := range [][]int{{0, 1, 2}, {1, 0, 2}} {
			homeStory(t, fmt.Sprintf("%s, %c first", name, 'a'+order[0]), 3, func(r *homeRun) {
				r.must(0, "adds the category", homeTalk("test.category", func(tx *kernel.Tx) error {
					return kernel.Put(tx, kernel.Categories, domain.Category{ID: "trip", Name: "Trips", Kind: domain.KindExpense})
				}))
				r.meet()
				r.must(0, "turns", homeCategoryForm(homeTurnsToIncome))
				r.must(1, "adds one to it", func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
					return h.Categories.Add(ctx, categories.Draft{ID: "ferry", Name: "Ferries", Kind: categories.Spending, PartOfID: "trip"})
				})
				if test.buys {
					r.must(1, "buys", homeBuy("b", "chk", "USD", "ferry", 15_98, r.first))
				}
				if r.meet(order...) {
					t.Fatal("somebody was asked")
				}
				for i, d := range r.devs {
					got := map[string]domain.Category{}
					for _, c := range d.data().Categories {
						got[c.ID] = c
					}
					if got["trip"].Kind != test.want || got["ferry"].Kind != test.want || got["ferry"].ParentID != "trip" {
						t.Errorf("device %c has %+v in %+v", 'a'+i, got["ferry"], got["trip"])
					}
					st, err := d.syncer.SyncStatus(r.ctx)
					d.must("status", err)
					if !slices.ContainsFunc(st.PaidTwice, func(told settings.PaidTwice) bool { return told.What == settings.TwiceCategory }) {
						t.Errorf("device %c says nothing of it", 'a'+i)
					}
				}
			})
		}
	}
}
