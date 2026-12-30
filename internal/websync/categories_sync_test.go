// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package websync_test

import (
	"context"
	"encoding/json"
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

func TestSyncCrossedCategoryMergesKeepOneSurvivor(t *testing.T) {
	homeStory(t, "crossed merges", 2, func(r *homeRun) {
		r.must(0, "seed", homeTalk("test.cats", func(tx *kernel.Tx) error {
			if err := kernel.Put(tx, kernel.Categories, domain.Category{ID: "car", Name: "Car", Kind: domain.KindExpense}); err != nil {
				return err
			}
			return kernel.Put(tx, kernel.Categories, domain.Category{ID: "tires", Name: "Tires", Kind: domain.KindExpense})
		}))
		r.must(0, "buy1", homeBuy("t1", "chk", "USD", "car", 50_00, r.first))
		r.must(0, "buy2", homeBuy("t2", "chk", "USD", "tires", 30_00, r.first))
		r.meet()

		r.must(0, "merge tires->car", func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
			d, err := h.Categories.Category(ctx, "tires")
			if err != nil {
				return kernel.Receipt{}, err
			}
			m, err := h.Categories.Merge(ctx, categories.Merge{FromID: "tires", Stamp: d.Stamp, Into: categories.MergeTarget{ID: "car"}})
			return m.Receipt, err
		})
		r.must(1, "merge car->tires", func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
			d, err := h.Categories.Category(ctx, "car")
			if err != nil {
				return kernel.Receipt{}, err
			}
			m, err := h.Categories.Merge(ctx, categories.Merge{FromID: "car", Stamp: d.Stamp, Into: categories.MergeTarget{ID: "tires"}})
			return m.Receipt, err
		})
		r.meet(0, 1)

		for i, d := range r.devs {
			var cats []string
			for _, c := range d.data().Categories {
				if c.ID == "car" || c.ID == "tires" {
					cats = append(cats, c.ID)
				}
			}
			slices.Sort(cats)
			if len(cats) != 1 || cats[0] != "car" {
				t.Errorf("dev %d: surviving categories = %v, want [car]", i, cats)
			}
			for _, tx := range d.data().Transactions {
				if (tx.ID == "t1" || tx.ID == "t2") && tx.CategoryID != "car" {
					t.Errorf("dev %d: txn %s category = %q, want %q", i, tx.ID, tx.CategoryID, "car")
				}
			}
			var merges map[string]string
			if raw := d.data().KV[kernel.MergesKey]; raw != "" {
				if err := json.Unmarshal([]byte(raw), &merges); err != nil {
					t.Fatalf("dev %d: bad merges JSON: %v", i, err)
				}
			}
			if merges["car"] != "" {
				t.Errorf("dev %d: survivor still has merge edge car->%q (merges=%v)", i, merges["car"], merges)
			}
		}
	})
}

func TestSyncMergeIntoCategoryDeletedOfflineKeepsTarget(t *testing.T) {
	homeStory(t, "merge vs delete target", 2, func(r *homeRun) {
		r.must(0, "seed", homeTalk("test.cats", func(tx *kernel.Tx) error {
			if err := kernel.Put(tx, kernel.Categories, domain.Category{ID: "ca", Name: "CatA", Kind: domain.KindExpense}); err != nil {
				return err
			}
			return kernel.Put(tx, kernel.Categories, domain.Category{ID: "cb", Name: "CatB", Kind: domain.KindExpense})
		}))
		r.must(0, "buyA", homeBuy("ta", "chk", "USD", "ca", 50_00, r.first))
		r.meet()

		r.must(0, "merge ca->cb", func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
			d, err := h.Categories.Category(ctx, "ca")
			if err != nil {
				return kernel.Receipt{}, err
			}
			m, err := h.Categories.Merge(ctx, categories.Merge{FromID: "ca", Stamp: d.Stamp, Into: categories.MergeTarget{ID: "cb"}})
			return m.Receipt, err
		})
		r.must(1, "delete cb", func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
			d, err := h.Categories.Category(ctx, "cb")
			if err != nil {
				return kernel.Receipt{}, err
			}
			rm, err := h.Categories.Remove(ctx, "cb", d.Stamp)
			return rm.Receipt, err
		})
		r.meet(0, 1)

		for i, d := range r.devs {
			var cats []string
			for _, c := range d.data().Categories {
				if c.ID == "ca" || c.ID == "cb" {
					cats = append(cats, c.ID)
				}
			}
			if !slices.Equal(cats, []string{"cb"}) {
				t.Errorf("dev %d: surviving categories = %v, want [cb]", i, cats)
			}
			for _, tx := range d.data().Transactions {
				if tx.ID == "ta" && tx.CategoryID != "cb" {
					t.Errorf("dev %d: txn ta category = %q, want %q", i, tx.CategoryID, "cb")
				}
			}
		}
	})
}

func TestSyncMergeAndDeleteBothUnusedCategoriesStaysDeleted(t *testing.T) {
	homeStory(t, "merge unused vs delete target", 2, func(r *homeRun) {
		r.must(0, "seed", homeTalk("test.cats", func(tx *kernel.Tx) error {
			if err := kernel.Put(tx, kernel.Categories, domain.Category{ID: "ua", Name: "UnusedA", Kind: domain.KindExpense}); err != nil {
				return err
			}
			return kernel.Put(tx, kernel.Categories, domain.Category{ID: "ub", Name: "UnusedB", Kind: domain.KindExpense})
		}))
		r.meet()

		r.must(0, "merge ua->ub", func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
			d, err := h.Categories.Category(ctx, "ua")
			if err != nil {
				return kernel.Receipt{}, err
			}
			m, err := h.Categories.Merge(ctx, categories.Merge{FromID: "ua", Stamp: d.Stamp, Into: categories.MergeTarget{ID: "ub"}})
			return m.Receipt, err
		})
		r.must(1, "delete ub", func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
			d, err := h.Categories.Category(ctx, "ub")
			if err != nil {
				return kernel.Receipt{}, err
			}
			rm, err := h.Categories.Remove(ctx, "ub", d.Stamp)
			return rm.Receipt, err
		})
		r.meet(0, 1)

		for i, d := range r.devs {
			for _, c := range d.data().Categories {
				if c.ID == "ua" || c.ID == "ub" {
					t.Errorf("dev %d: genuinely unused category %s should stay deleted", i, c.ID)
				}
			}
		}
	})
}

func TestSyncConcurrentReparentBreaksCycle(t *testing.T) {
	homeStory(t, "reparent cycle", 2, func(r *homeRun) {
		r.must(0, "seed cats", homeTalk("test.cats", func(tx *kernel.Tx) error {
			if err := kernel.Put(tx, kernel.Categories, domain.Category{ID: "ca", Name: "CatA", Kind: domain.KindExpense}); err != nil {
				return err
			}
			if err := kernel.Put(tx, kernel.Categories, domain.Category{ID: "cb", Name: "CatB", Kind: domain.KindExpense}); err != nil {
				return err
			}
			return kernel.Put(tx, kernel.Budgets, domain.Budget{
				ID: "budA", Name: "BudA", CategoryID: "ca", OwnerID: domain.GroupOwnerID,
				Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: money.New(500_00, "USD"),
				EffectiveFrom: r.first.AddDate(0, -2, 0),
			})
		}))
		r.must(0, "buy in B", homeBuy("tb", "chk", "USD", "cb", 40_00, r.first))
		r.meet()

		r.must(0, "ca in cb", func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
			f, err := h.Categories.Form(ctx, "ca", "")
			if err != nil {
				return kernel.Receipt{}, err
			}
			f.Draft.PartOfID = "cb"
			return h.Categories.Edit(ctx, f.Draft)
		})
		r.must(1, "cb in ca", func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
			f, err := h.Categories.Form(ctx, "cb", "")
			if err != nil {
				return kernel.Receipt{}, err
			}
			f.Draft.PartOfID = "ca"
			return h.Categories.Edit(ctx, f.Draft)
		})
		r.meet(0, 1)

		for i, d := range r.devs {
			raw, err := d.app.ExportJSON()
			if err != nil {
				t.Fatalf("dev %d: export: %v", i, err)
			}
			var stored struct {
				Categories []domain.Category `json:"categories"`
			}
			if err := json.Unmarshal(raw, &stored); err != nil {
				t.Fatalf("dev %d: decode raw: %v", i, err)
			}
			parents := map[string]string{}
			for _, c := range stored.Categories {
				if c.ID == "ca" || c.ID == "cb" {
					parents[c.ID] = c.ParentID
				}
			}
			if parents["ca"] != "" || parents["cb"] != "ca" {
				t.Errorf("dev %d: parents = %v, want ca->\"\" cb->\"ca\"", i, parents)
			}
			catPage, err := d.host.Categories.Page(r.ctx, categories.View{})
			if err != nil {
				t.Fatalf("dev %d: categories page: %v", i, err)
			}
			var caSpend int64
			for _, c := range catPage.Spending.Categories {
				if c.ID == "ca" {
					caSpend = c.Total.Amount.Amount
				}
			}
			budPage, err := d.host.Budgets.Page(r.ctx, budgets.View{From: r.first, To: r.first.AddDate(0, 1, -1)})
			if err != nil {
				t.Fatalf("dev %d: budgets page: %v", i, err)
			}
			var budSpend int64
			for _, b := range budPage.Budgets {
				if b.ID == "budA" {
					budSpend = b.Gone().Amount
				}
			}
			if caSpend != 40_00 || budSpend != 40_00 {
				t.Errorf("dev %d: caSpend=%d budSpend=%d, want both 4000 (cats=%+v)", i, caSpend, budSpend, catPage.Spending.Categories)
			}
		}
	})
}

func TestSyncDeleteParentOfEndedBudgetKeepsConcurrentSubcategory(t *testing.T) {
	homeStory(t, "delete parent ended budget vs subcat", 2, func(r *homeRun) {
		prevMonth := r.first.AddDate(0, -1, 0)
		r.must(0, "seed", homeTalk("test.seed", func(tx *kernel.Tx) error {
			if err := kernel.Put(tx, kernel.Categories, domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense}); err != nil {
				return err
			}
			if err := kernel.Put(tx, kernel.Categories, domain.Category{ID: "groc", Name: "Groceries", Kind: domain.KindExpense, ParentID: "food"}); err != nil {
				return err
			}
			return kernel.Put(tx, kernel.Budgets, domain.Budget{
				ID: "bfood", Name: "Food", CategoryID: "food", OwnerID: domain.GroupOwnerID,
				Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: money.New(400_00, "USD"),
				EffectiveFrom: r.first.AddDate(0, -3, 0),
			})
		}))
		r.must(0, "buy groc prev", homeBuy("tprev", "chk", "USD", "groc", 100_00, prevMonth))
		r.must(0, "end budget", func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
			pg, err := h.Budgets.Page(ctx, budgets.View{From: r.first, To: r.first.AddDate(0, 1, -1)})
			if err != nil {
				return kernel.Receipt{}, err
			}
			for _, l := range pg.Budgets {
				if l.ID == "bfood" {
					return h.Budgets.Remove(ctx, l.ID, l.Stamp)
				}
			}
			return kernel.Receipt{}, nil
		})
		r.meet()

		r.must(0, "delete food", func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
			d, err := h.Categories.Category(ctx, "food")
			if err != nil {
				return kernel.Receipt{}, err
			}
			rm, err := h.Categories.Remove(ctx, "food", d.Stamp)
			return rm.Receipt, err
		})
		r.must(1, "add bakery", func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
			return h.Categories.Add(ctx, categories.Draft{ID: "bakery", Name: "Bakery", Kind: categories.Spending, PartOfID: "food"})
		})
		r.must(1, "buy bakery prev", homeBuy("tbak", "chk", "USD", "bakery", 50_00, prevMonth))
		r.meet(0, 1)

		for i, d := range r.devs {
			var bCats []string
			for _, b := range d.data().Budgets {
				if b.ID == "bfood" {
					bCats = b.TrackedCategoryIDs()
				}
			}
			if !slices.Contains(bCats, "groc") || !slices.Contains(bCats, "bakery") {
				t.Errorf("dev %d: bfood tracked = %v, want groc and bakery", i, bCats)
			}
			pg, err := d.host.Budgets.Page(r.ctx, budgets.View{From: prevMonth, To: prevMonth.AddDate(0, 1, -1)})
			if err != nil {
				t.Fatalf("dev %d: budgets page: %v", i, err)
			}
			var spent int64
			for _, l := range pg.Budgets {
				if l.ID == "bfood" {
					spent = l.Gone().Amount
				}
			}
			if spent != 150_00 {
				t.Errorf("dev %d: bfood prevMonth spent = %d, want 15000", i, spent)
			}
		}
	})
}

func TestSyncMergeRewritesOfflineWorkflowCondition(t *testing.T) {
	homeStory(t, "merge vs workflow", 2, func(r *homeRun) {
		r.must(0, "seed", homeTalk("test.cats", func(tx *kernel.Tx) error {
			if err := kernel.Put(tx, kernel.Categories, domain.Category{ID: "car", Name: "Car", Kind: domain.KindExpense}); err != nil {
				return err
			}
			return kernel.Put(tx, kernel.Categories, domain.Category{ID: "tires", Name: "Tires", Kind: domain.KindExpense})
		}))
		r.meet()

		r.must(0, "merge", func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
			d, err := h.Categories.Category(ctx, "tires")
			if err != nil {
				return kernel.Receipt{}, err
			}
			m, err := h.Categories.Merge(ctx, categories.Merge{FromID: "tires", Stamp: d.Stamp, Into: categories.MergeTarget{ID: "car"}})
			return m.Receipt, err
		})
		r.must(1, "add wf", homeTalk("test.wf", func(tx *kernel.Tx) error {
			return kernel.Put(tx, kernel.Workflows, workflow.Workflow{
				ID: "wf1", Name: "Tag Tires", Enabled: true,
				Condition: `txn_category == "Tires"`,
				Actions:   []workflow.Action{{Kind: workflow.ActionSetCategory, CategoryID: "tires"}},
			})
		}))
		r.meet(0, 1)

		for i, d := range r.devs {
			found := false
			for _, wf := range d.data().Workflows {
				if wf.ID != "wf1" {
					continue
				}
				found = true
				if wf.Actions[0].CategoryID != "car" {
					t.Errorf("dev %d: action category = %q, want %q", i, wf.Actions[0].CategoryID, "car")
				}
				if wf.Condition != `txn_category == "Car"` {
					t.Errorf("dev %d: condition = %q, want %q", i, wf.Condition, `txn_category == "Car"`)
				}
			}
			if !found {
				t.Errorf("dev %d: workflow wf1 missing", i)
			}
		}
	})
}

func TestSyncDeleteLeafParentOfEndedBudgetKeepsConcurrentSubcategory(t *testing.T) {
	homeStory(t, "delete leaf parent ended budget vs subcat", 2, func(r *homeRun) {
		prevMonth := r.first.AddDate(0, -1, 0)
		r.must(0, "seed", homeTalk("test.seed", func(tx *kernel.Tx) error {
			if err := kernel.Put(tx, kernel.Categories, domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense}); err != nil {
				return err
			}
			return kernel.Put(tx, kernel.Budgets, domain.Budget{
				ID: "bfood", Name: "Food", CategoryID: "food", OwnerID: domain.GroupOwnerID,
				Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: money.New(400_00, "USD"),
				EffectiveFrom: r.first.AddDate(0, -3, 0),
			})
		}))
		r.must(0, "end budget", func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
			pg, err := h.Budgets.Page(ctx, budgets.View{From: r.first, To: r.first.AddDate(0, 1, -1)})
			if err != nil {
				return kernel.Receipt{}, err
			}
			for _, l := range pg.Budgets {
				if l.ID == "bfood" {
					return h.Budgets.Remove(ctx, l.ID, l.Stamp)
				}
			}
			return kernel.Receipt{}, nil
		})
		r.meet()

		r.must(0, "delete food", func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
			d, err := h.Categories.Category(ctx, "food")
			if err != nil {
				return kernel.Receipt{}, err
			}
			rm, err := h.Categories.Remove(ctx, "food", d.Stamp)
			return rm.Receipt, err
		})
		r.must(1, "add bakery", func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
			return h.Categories.Add(ctx, categories.Draft{ID: "bakery", Name: "Bakery", Kind: categories.Spending, PartOfID: "food"})
		})
		r.must(1, "buy bakery prev", homeBuy("tbak", "chk", "USD", "bakery", 50_00, prevMonth))
		r.meet(0, 1)

		for i, d := range r.devs {
			var bCats []string
			for _, b := range d.data().Budgets {
				if b.ID == "bfood" {
					bCats = b.TrackedCategoryIDs()
				}
			}
			pg, err := d.host.Budgets.Page(r.ctx, budgets.View{From: prevMonth, To: prevMonth.AddDate(0, 1, -1)})
			if err != nil {
				t.Fatalf("dev %d: budgets page: %v", i, err)
			}
			var spent int64
			for _, l := range pg.Budgets {
				if l.ID == "bfood" {
					spent = l.Gone().Amount
				}
			}
			if !slices.Contains(bCats, "bakery") || spent != 50_00 {
				t.Errorf("dev %d: bfood tracked=%v prevMonth spent=%d, want bakery and 5000", i, bCats, spent)
			}
		}
	})
}

func TestSyncDeleteParentWithRemovedBillEndedBudgetKeepsConcurrentSubcategory(t *testing.T) {
	homeStory(t, "delete parent with removed bill ended budget vs subcat", 2, func(r *homeRun) {
		prevMonth := r.first.AddDate(0, -1, 0)
		r.must(0, "seed", homeTalk("test.seed", func(tx *kernel.Tx) error {
			if err := kernel.Put(tx, kernel.Categories, domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense}); err != nil {
				return err
			}
			if err := kernel.Put(tx, kernel.Categories, domain.Category{ID: "groc", Name: "Groceries", Kind: domain.KindExpense, ParentID: "food"}); err != nil {
				return err
			}
			if err := kernel.Put(tx, kernel.Recurring, domain.Recurring{
				ID: "rbill", Label: "Old Bill", AccountID: "chk", CategoryID: "food",
				Amount: money.New(-120_00, "USD"), Cadence: domain.CadenceYearly,
				NextDue: r.first.AddDate(1, 0, 0), SmoothIntoBudgets: true, CreatedAt: r.first.AddDate(0, -3, 0),
				RemovedOn: r.first,
			}); err != nil {
				return err
			}
			return kernel.Put(tx, kernel.Budgets, domain.Budget{
				ID: "bfood", Name: "Food", CategoryID: "food", OwnerID: domain.GroupOwnerID,
				Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: money.New(400_00, "USD"),
				EffectiveFrom: r.first.AddDate(0, -3, 0),
			})
		}))
		r.must(0, "end budget", func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
			pg, err := h.Budgets.Page(ctx, budgets.View{From: r.first, To: r.first.AddDate(0, 1, -1)})
			if err != nil {
				return kernel.Receipt{}, err
			}
			for _, l := range pg.Budgets {
				if l.ID == "bfood" {
					return h.Budgets.Remove(ctx, l.ID, l.Stamp)
				}
			}
			return kernel.Receipt{}, nil
		})
		r.meet()

		r.must(0, "delete food", func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
			d, err := h.Categories.Category(ctx, "food")
			if err != nil {
				return kernel.Receipt{}, err
			}
			rm, err := h.Categories.Remove(ctx, "food", d.Stamp)
			return rm.Receipt, err
		})
		r.must(1, "add bakery", func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
			return h.Categories.Add(ctx, categories.Draft{ID: "bakery", Name: "Bakery", Kind: categories.Spending, PartOfID: "food"})
		})
		r.must(1, "buy bakery prev", homeBuy("tbak", "chk", "USD", "bakery", 50_00, prevMonth))
		r.meet(0, 1)

		for i, d := range r.devs {
			var bCats []string
			for _, b := range d.data().Budgets {
				if b.ID == "bfood" {
					bCats = b.TrackedCategoryIDs()
				}
			}
			if !slices.Contains(bCats, "bakery") {
				t.Errorf("dev %d: bfood tracked=%v, want bakery", i, bCats)
			}
			pg, err := d.host.Budgets.Page(r.ctx, budgets.View{From: prevMonth, To: prevMonth.AddDate(0, 1, -1)})
			if err != nil {
				t.Fatalf("dev %d: budgets page: %v", i, err)
			}
			var spent int64
			for _, l := range pg.Budgets {
				if l.ID == "bfood" {
					spent = l.Gone().Amount
				}
			}
			if spent != 50_00 {
				t.Errorf("dev %d: bfood prevMonth spent=%d, want 5000", i, spent)
			}
		}
	})
}

func TestSyncMergeRewritesOfflineConditionOnlyWorkflow(t *testing.T) {
	homeStory(t, "merge vs workflow condition only", 2, func(r *homeRun) {
		r.must(0, "seed", homeTalk("test.cats", func(tx *kernel.Tx) error {
			if err := kernel.Put(tx, kernel.Categories, domain.Category{ID: "cat-car", Name: "Car", Kind: domain.KindExpense}); err != nil {
				return err
			}
			return kernel.Put(tx, kernel.Categories, domain.Category{ID: "cat-tires", Name: "Tires", Kind: domain.KindExpense})
		}))
		r.meet()

		r.must(0, "merge", func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
			d, err := h.Categories.Category(ctx, "cat-tires")
			if err != nil {
				return kernel.Receipt{}, err
			}
			m, err := h.Categories.Merge(ctx, categories.Merge{FromID: "cat-tires", Stamp: d.Stamp, Into: categories.MergeTarget{ID: "cat-car"}})
			return m.Receipt, err
		})
		r.must(1, "add wf condition only", homeTalk("test.wf", func(tx *kernel.Tx) error {
			return kernel.Put(tx, kernel.Workflows, workflow.Workflow{
				ID: "wf-cond", Name: "Tag Tires", Enabled: true,
				Condition: `txn_category == "Tires"`,
				Actions:   []workflow.Action{{Kind: workflow.ActionAddTag, Tag: "auto"}},
			})
		}))
		r.meet(0, 1)

		for i, d := range r.devs {
			for _, wf := range d.data().Workflows {
				if wf.ID == "wf-cond" && wf.Condition != `txn_category == "Car"` {
					t.Errorf("dev %d: condition-only offline workflow NOT rewritten: got %q, want %q", i, wf.Condition, `txn_category == "Car"`)
				}
			}
		}
	})
}

func TestSyncMergeRewritesOfflineNameBasedTile(t *testing.T) {
	homeStory(t, "merge vs tile cat:Name", 2, func(r *homeRun) {
		r.must(0, "seed", homeTalk("test.cats", func(tx *kernel.Tx) error {
			if err := kernel.Put(tx, kernel.Categories, domain.Category{ID: "cat-car", Name: "Car", Kind: domain.KindExpense}); err != nil {
				return err
			}
			return kernel.Put(tx, kernel.Categories, domain.Category{ID: "cat-tires", Name: "Tires", Kind: domain.KindExpense})
		}))
		r.meet()

		r.must(0, "merge", func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
			d, err := h.Categories.Category(ctx, "cat-tires")
			if err != nil {
				return kernel.Receipt{}, err
			}
			m, err := h.Categories.Merge(ctx, categories.Merge{FromID: "cat-tires", Stamp: d.Stamp, Into: categories.MergeTarget{ID: "cat-car"}})
			return m.Receipt, err
		})
		r.must(1, "add tile", homeTalk("test.tile", func(tx *kernel.Tx) error {
			spec := domain.WidgetSpec{
				ID: "w1", Title: "Tires", Kind: domain.KindChart,
				Pipeline: &domain.Pipeline{Source: domain.Source{Kind: domain.SourceSeries, Series: domain.SeriesSpec{Filter: "cat:Tires"}}},
			}
			return kernel.Put(tx, kernel.Placements, domain.Placement{ID: "pl1", Surface: "studio", Spec: spec})
		}))
		r.meet(0, 1)

		for i, d := range r.devs {
			for _, pl := range d.data().Placements {
				if pl.ID == "pl1" && pl.Spec.Pipeline.Source.Series.Filter != "cat:cat-car" {
					t.Errorf("dev %d: offline tile cat:Tires NOT rewritten: got %q, want cat:cat-car", i, pl.Spec.Pipeline.Source.Series.Filter)
				}
			}
		}
	})
}

func TestSyncDeleteGrandparentAndParentOfEndedBudgetKeepsConcurrentGrandchild(t *testing.T) {
	for _, tc := range []struct {
		name      string
		order     []int
		withRoot  bool
		wantParen string
	}{
		{name: "deleter first", order: []int{0, 1}},
		{name: "child adder first", order: []int{1, 0}},
		{name: "with surviving root deleter first", order: []int{0, 1}, withRoot: true, wantParen: "root"},
		{name: "with surviving root adder first", order: []int{1, 0}, withRoot: true, wantParen: "root"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			homeStory(t, tc.name, 2, func(r *homeRun) {
				prevMonth := r.first.AddDate(0, -1, 0)
				r.must(0, "seed", homeTalk("test.seed", func(tx *kernel.Tx) error {
					gpParent := ""
					if tc.withRoot {
						gpParent = "root"
						if err := kernel.Put(tx, kernel.Categories, domain.Category{ID: "root", Name: "All", Kind: domain.KindExpense}); err != nil {
							return err
						}
					}
					if err := kernel.Put(tx, kernel.Categories, domain.Category{ID: "gp", Name: "Transport", Kind: domain.KindExpense, ParentID: gpParent}); err != nil {
						return err
					}
					if err := kernel.Put(tx, kernel.Categories, domain.Category{ID: "food", Name: "Car", Kind: domain.KindExpense, ParentID: "gp"}); err != nil {
						return err
					}
					return kernel.Put(tx, kernel.Budgets, domain.Budget{
						ID: "bgp", Name: "Transport", CategoryID: "gp", OwnerID: domain.GroupOwnerID,
						Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: money.New(400_00, "USD"),
						EffectiveFrom: r.first.AddDate(0, -3, 0),
					})
				}))
				r.must(0, "end budget", func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
					pg, err := h.Budgets.Page(ctx, budgets.View{From: r.first, To: r.first.AddDate(0, 1, -1)})
					if err != nil {
						return kernel.Receipt{}, err
					}
					for _, l := range pg.Budgets {
						if l.ID == "bgp" {
							return h.Budgets.Remove(ctx, l.ID, l.Stamp)
						}
					}
					return kernel.Receipt{}, nil
				})
				r.meet()

				r.must(0, "delete food", func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
					d, err := h.Categories.Category(ctx, "food")
					if err != nil {
						return kernel.Receipt{}, err
					}
					rm, err := h.Categories.Remove(ctx, "food", d.Stamp)
					return rm.Receipt, err
				})
				r.must(0, "delete gp", func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
					d, err := h.Categories.Category(ctx, "gp")
					if err != nil {
						return kernel.Receipt{}, err
					}
					rm, err := h.Categories.Remove(ctx, "gp", d.Stamp)
					return rm.Receipt, err
				})
				r.must(1, "add bakery", func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
					return h.Categories.Add(ctx, categories.Draft{ID: "bakery", Name: "Bakery", Kind: categories.Spending, PartOfID: "food"})
				})
				r.must(1, "buy bakery prev", homeBuy("tbak", "chk", "USD", "bakery", 50_00, prevMonth))
				r.meet(tc.order...)

				for i, d := range r.devs {
					var bCats []string
					for _, b := range d.data().Budgets {
						if b.ID == "bgp" {
							bCats = b.TrackedCategoryIDs()
						}
					}
					var bakeryParent string
					for _, c := range d.data().Categories {
						if c.ID == "bakery" {
							bakeryParent = c.ParentID
						}
					}
					if bakeryParent != tc.wantParen {
						t.Errorf("dev %d: bakery.ParentID = %q, want %q", i, bakeryParent, tc.wantParen)
					}
					pg, err := d.host.Budgets.Page(r.ctx, budgets.View{From: prevMonth, To: prevMonth.AddDate(0, 1, -1)})
					if err != nil {
						t.Fatalf("dev %d: budgets page: %v", i, err)
					}
					var spent int64
					for _, l := range pg.Budgets {
						if l.ID == "bgp" {
							spent = l.Gone().Amount
						}
					}
					if !slices.Contains(bCats, "bakery") || spent != 50_00 {
						t.Errorf("dev %d: bgp tracked=%v prevMonth spent=%d, want bakery and 5000", i, bCats, spent)
					}
				}
			})
		})
	}
}

func TestSyncMergeRewritesOfflineConditionOnlyWorkflowAndTilesReverseOrder(t *testing.T) {
	for _, tc := range []struct {
		name  string
		order []int
	}{
		{name: "merger first", order: []int{0, 1}},
		{name: "refs adder first", order: []int{1, 0}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			homeStory(t, tc.name, 2, func(r *homeRun) {
				r.must(0, "seed", homeTalk("test.cats", func(tx *kernel.Tx) error {
					if err := kernel.Put(tx, kernel.Categories, domain.Category{ID: "cat-car", Name: "Car", Kind: domain.KindExpense}); err != nil {
						return err
					}
					return kernel.Put(tx, kernel.Categories, domain.Category{ID: "cat-tires", Name: "Tires", Kind: domain.KindExpense})
				}))
				r.meet()

				r.must(0, "merge", func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
					d, err := h.Categories.Category(ctx, "cat-tires")
					if err != nil {
						return kernel.Receipt{}, err
					}
					m, err := h.Categories.Merge(ctx, categories.Merge{FromID: "cat-tires", Stamp: d.Stamp, Into: categories.MergeTarget{ID: "cat-car"}})
					return m.Receipt, err
				})
				r.must(1, "add wf+tile+cp", homeTalk("test.refs", func(tx *kernel.Tx) error {
					if err := kernel.Put(tx, kernel.Workflows, workflow.Workflow{
						ID: "wf-cond", Name: "Tag Tires", Enabled: true,
						Condition: `txn_category == "Tires"`,
						Actions:   []workflow.Action{{Kind: workflow.ActionAddTag, Tag: "auto"}},
					}); err != nil {
						return err
					}
					spec := domain.WidgetSpec{
						ID: "w1", Title: "Tires", Kind: domain.KindChart,
						Pipeline: &domain.Pipeline{Source: domain.Source{Kind: domain.SourceSeries, Series: domain.SeriesSpec{Filter: "cat:Tires"}}},
					}
					if err := kernel.Put(tx, kernel.Placements, domain.Placement{ID: "pl1", Surface: "studio", Spec: spec}); err != nil {
						return err
					}
					return kernel.Put(tx, kernel.CustomPages, domain.CustomPage{
						ID: "cp1", Name: "My Page",
						Widgets: []domain.PageWidget{{ID: "pw1", Title: "TiresW", Spec: &spec}},
					})
				}))

				first, second := tc.order[0], tc.order[1]
				r.devs[first].sync(r.ctx)
				r.devs[second].sync(r.ctx)

				check := func(stage string, devIdx int) {
					d := r.devs[devIdx].data()
					for _, wf := range d.Workflows {
						if wf.ID == "wf-cond" && wf.Condition != `txn_category == "Car"` {
							t.Errorf("%s dev %d: wf-cond Condition = %q, want %q", stage, devIdx, wf.Condition, `txn_category == "Car"`)
						}
					}
					for _, pl := range d.Placements {
						if pl.ID == "pl1" && pl.Spec.Pipeline.Source.Series.Filter != "cat:cat-car" {
							t.Errorf("%s dev %d: pl1 Filter = %q, want cat:cat-car", stage, devIdx, pl.Spec.Pipeline.Source.Series.Filter)
						}
					}
					for _, cp := range d.CustomPages {
						if cp.ID == "cp1" && len(cp.Widgets) > 0 && cp.Widgets[0].Spec.Pipeline.Source.Series.Filter != "cat:cat-car" {
							t.Errorf("%s dev %d: cp1 Filter = %q, want cat:cat-car", stage, devIdx, cp.Widgets[0].Spec.Pipeline.Source.Series.Filter)
						}
					}
				}
				// The merging device (second to sync) must have all three updated immediately after SyncDone.
				check("IMMEDIATE", second)

				r.meet(first, second)
				for i := range r.devs {
					check("FINAL", i)
				}
			})
		})
	}
	t.Run("ambiguous name stays untouched reverse order", func(t *testing.T) {
		homeStory(t, "ambiguous reverse", 2, func(r *homeRun) {
			r.must(0, "seed", homeTalk("test.cats", func(tx *kernel.Tx) error {
				for _, c := range []domain.Category{
					{ID: "car", Name: "Car", Kind: domain.KindExpense},
					{ID: "home", Name: "Home", Kind: domain.KindExpense},
					{ID: "car-other", Name: "Other", Kind: domain.KindExpense, ParentID: "car"},
					{ID: "home-other", Name: "Other", Kind: domain.KindExpense, ParentID: "home"},
				} {
					if err := kernel.Put(tx, kernel.Categories, c); err != nil {
						return err
					}
				}
				return nil
			}))
			r.meet()

			r.must(0, "merge car-other->car", func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
				d, err := h.Categories.Category(ctx, "car-other")
				if err != nil {
					return kernel.Receipt{}, err
				}
				m, err := h.Categories.Merge(ctx, categories.Merge{FromID: "car-other", Stamp: d.Stamp, Into: categories.MergeTarget{ID: "car"}})
				return m.Receipt, err
			})
			r.must(1, "add ambiguous wf+tile", homeTalk("test.other", func(tx *kernel.Tx) error {
				if err := kernel.Put(tx, kernel.Workflows, workflow.Workflow{
					ID: "wf-other", Name: "Tag Other", Enabled: true,
					Condition: `txn_category == "Other"`,
					Actions:   []workflow.Action{{Kind: workflow.ActionAddTag, Tag: "misc"}},
				}); err != nil {
					return err
				}
				spec := domain.WidgetSpec{
					ID: "w1", Title: "Other", Kind: domain.KindChart,
					Pipeline: &domain.Pipeline{Source: domain.Source{Kind: domain.SourceSeries, Series: domain.SeriesSpec{Filter: "cat:Other"}}},
				}
				return kernel.Put(tx, kernel.Placements, domain.Placement{ID: "pl-other", Surface: "studio", Spec: spec})
			}))
			r.devs[1].sync(r.ctx)
			r.devs[0].sync(r.ctx)
			r.meet(1, 0)

			for i, d := range r.devs {
				for _, wf := range d.data().Workflows {
					if wf.ID == "wf-other" && wf.Condition != `txn_category == "Other"` {
						t.Errorf("dev %d: ambiguous wf-other rewritten to %q", i, wf.Condition)
					}
				}
				for _, pl := range d.data().Placements {
					if pl.ID == "pl-other" && pl.Spec.Pipeline.Source.Series.Filter != "cat:Other" {
						t.Errorf("dev %d: ambiguous pl-other rewritten to %q", i, pl.Spec.Pipeline.Source.Series.Filter)
					}
				}
			}
		})
	})
}
