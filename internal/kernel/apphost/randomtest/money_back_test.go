// SPDX-License-Identifier: MIT

package randomtest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"math/rand/v2"
	"os"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/duplicates"
	"github.com/monstercameron/CashFlux/internal/kernel/reports"
	"github.com/monstercameron/CashFlux/internal/kernel/rules"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/widgetcfg"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

// TestRandomMoneyBackAddsUp puts money back under categories for income in every way there is: new payments
// as a file, the assistant or an older app makes them, the mark, merging copies, rules over old payments,
// categories that change their kind, are merged or removed, splits, changes to several at once, a workflow,
// and a copy that is opened. After every step it adds up the payments itself and holds Reports, Budgets, Home
// and Transactions against that, undoes the step and does it again.
//
// CASHFLUX_MONEYBACK_SEEDS says how many households there are, and CASHFLUX_MONEYBACK_SEED which is the first.
func TestRandomMoneyBackAddsUp(t *testing.T) {
	number := func(key string, usual int) int {
		if n, err := strconv.Atoi(os.Getenv(key)); err == nil {
			return n
		}
		return usual
	}
	first, count := number("CASHFLUX_MONEYBACK_SEED", 1), number("CASHFLUX_MONEYBACK_SEEDS", 12)
	done := map[string]int{}
	for seed := first; seed < first+count && !t.Failed(); seed++ {
		t.Run(fmt.Sprint("seed=", seed), func(t *testing.T) {
			h := newBackHome(t, seed)
			for range 40 {
				h.step(done)
			}
		})
	}
	if t.Failed() || count < 12 {
		return
	}
	for _, way := range backWays {
		if done[way.name] == 0 {
			t.Errorf("%q changed nothing in any household", way.name)
		}
	}
}

// backHome is a household with money back in it.
type backHome struct {
	t      *testing.T
	random *rand.Rand
	app    *appstate.App
	host   *apphost.Host
	last   string // the step made last
	made   int
	older  []kernel.Receipt
}

var backToday = time.Date(2026, time.March, 28, 12, 0, 0, 0, time.UTC)

func newBackHome(t *testing.T, seed int) *backHome {
	h := &backHome{t: t, random: rand.New(rand.NewPCG(uint64(seed), 922)), last: "at the start"}
	h.open(nil)
	settings := h.app.Settings()
	settings.BaseCurrency, settings.FXRates = "USD", currency.Quotes(map[string]float64{"EUR": 1.25})
	h.must(h.app.PutSettings(settings))
	h.must(h.do("test.seed", func(tx *kernel.Tx) error {
		var failed []error
		for _, code := range []string{"USD", "EUR"} {
			failed = append(failed, kernel.Put(tx, kernel.Accounts, domain.Account{ID: code, Name: code, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
				Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: code, OpeningBalance: money.New(5000_00, code)}))
		}
		for _, c := range []domain.Category{
			{ID: "salary", Kind: domain.KindIncome}, {ID: "bonus", Kind: domain.KindIncome}, {ID: "food", Kind: domain.KindExpense},
			{ID: "coffee", Kind: domain.KindExpense, ParentID: "food"}, {ID: "misc", Kind: domain.KindExpense},
			{ID: "odds", Kind: domain.KindExpense, ParentID: "misc"}, {ID: "fun", Kind: domain.KindExpense}, {ID: "shop", Kind: domain.KindExpense},
		} {
			c.Name = c.ID
			failed = append(failed, kernel.Put(tx, kernel.Categories, c))
		}
		failed = append(failed, kernel.Put(tx, kernel.Budgets, domain.Budget{ID: "b", Name: "Food", CategoryID: "food", OwnerID: domain.GroupOwnerID,
			Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: usd(400_00)}))
		if h.random.IntN(3) == 0 {
			failed = append(failed, kernel.Put(tx, kernel.Workflows, workflow.Workflow{ID: "w", Name: "File", Enabled: true,
				Trigger: workflow.Trigger{Kind: workflow.TriggerTxnAdded}, Actions: []workflow.Action{{Kind: workflow.ActionSetCategory, CategoryID: "salary"}}}))
		}
		return errors.Join(failed...)
	}))
	h.check()
	return h
}

// open starts the app, with a copy of a household when there is one.
func (h *backHome) open(raw []byte) {
	h.t.Helper()
	app, err := appstate.New(io.Discard, false)
	h.must(err)
	app.SetClock(func() time.Time { return backToday.Add(time.Duration(h.made) * time.Minute) }) // the history goes by time
	if raw != nil {
		h.must(app.ImportJSON(raw))
	}
	host, err := apphost.New(app, apphost.Options{})
	h.must(err)
	h.app, h.host = app, host
}

func (h *backHome) must(err error) {
	h.t.Helper()
	if err != nil {
		h.t.Fatalf("step %d, %s: %v", h.made, h.last, err)
	}
}

func (h *backHome) do(name string, plan func(tx *kernel.Tx) error) error {
	_, err := h.host.Kernel.Do(h.t.Context(), kernel.Command{Name: name, Needs: kernel.EditRecords, Plan: plan})
	return err
}

func (h *backHome) dump() storageSnapshot {
	h.t.Helper()
	out, err := dumpStorage(h.t.Context(), h.app, false)
	h.must(err)
	return out
}

func (h *backHome) category() string {
	all := h.app.Categories()
	return all[h.random.IntN(len(all))].ID
}

// payment picks one that fits, and refs gives the reference to some.
func (h *backHome) payment(fits func(domain.Transaction) bool) (domain.Transaction, bool) {
	all := slices.DeleteFunc(slices.Clone(h.app.Transactions()), func(p domain.Transaction) bool { return !fits(p) })
	if len(all) == 0 {
		return domain.Transaction{}, false
	}
	return all[h.random.IntN(len(all))], true
}

func (h *backHome) refs(ids ...string) []transactions.Ref {
	h.t.Helper()
	refs, err := h.host.Transactions.Refs(h.t.Context(), ids)
	h.must(err)
	return refs
}

func anyPayment(domain.Transaction) bool { return true }

func cameIn(p domain.Transaction) bool { return p.Amount.IsPositive() }

// backWay is one way to change payments. It returns errNothing when the household has nothing it fits.
type backWay struct {
	name string
	do   func(ctx context.Context, h *backHome) (kernel.Receipt, error)
}

var errNothing = errors.New("nothing to change")

var backWays = []backWay{
	{"new payments", func(ctx context.Context, h *backHome) (kernel.Receipt, error) {
		return h.host.Kernel.Do(ctx, kernel.Command{Name: "test.add", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error { return h.newPayments(tx) }})
	}},
	{"the mark", func(ctx context.Context, h *backHome) (kernel.Receipt, error) {
		p, ok := h.payment(cameIn)
		if !ok {
			return kernel.Receipt{}, errNothing
		}
		return h.host.Transactions.SetMoneyBack(ctx, h.refs(p.ID)[0], !p.MoneyBack)
	}},
	{"merging copies", func(ctx context.Context, h *backHome) (kernel.Receipt, error) {
		page, err := h.host.Duplicates.Page(ctx, duplicates.View{})
		groups := slices.Concat(page.Likely, page.Unclear)
		if err != nil || len(groups) == 0 {
			return kernel.Receipt{}, cmpErr(err, errNothing)
		}
		merge := duplicates.Merge{Right: map[duplicates.Field]string{}}
		for _, e := range groups[h.random.IntN(len(groups))].Entries {
			merge.Group = append(merge.Group, duplicates.Entry{TransactionID: e.TransactionID, Stamp: e.Stamp})
			merge.TickedIDs = append(merge.TickedIDs, e.TransactionID)
		}
		merge.Right[duplicates.FieldCategory] = merge.TickedIDs[h.random.IntN(len(merge.TickedIDs))]
		return h.host.Duplicates.Merge(ctx, merge)
	}},
	{"a new rule", func(ctx context.Context, h *backHome) (kernel.Receipt, error) {
		return h.host.Rules.Add(ctx, rules.Draft{ID: fmt.Sprint("r", h.made), Text: backShops[h.random.IntN(len(backShops))], Category: h.category()})
	}},
	{"rules over old payments", func(ctx context.Context, h *backHome) (kernel.Receipt, error) {
		how := []rules.How{rules.Fill, rules.Change}[h.random.IntN(2)]
		return h.host.Rules.FilePast(ctx, rules.Past{How: how})
	}},
	{"a category of another kind", func(ctx context.Context, h *backHome) (kernel.Receipt, error) {
		form, err := h.host.Categories.Form(ctx, h.category(), "")
		if err != nil {
			return kernel.Receipt{}, err
		}
		if form.Draft.Kind == categories.Income {
			form.Draft.Kind = categories.Spending
		} else {
			form.Draft.Kind = categories.Income
		}
		return h.host.Categories.Edit(ctx, form.Draft)
	}},
	{"merging categories", func(ctx context.Context, h *backHome) (kernel.Receipt, error) {
		from, into := h.category(), h.category()
		form, err := h.host.Categories.Form(ctx, from, "")
		if err != nil || from == into {
			return kernel.Receipt{}, cmpErr(err, errNothing)
		}
		merged, err := h.host.Categories.Merge(ctx, categories.Merge{FromID: from, Stamp: form.Draft.Stamp, Into: categories.MergeTarget{ID: into}})
		return merged.Receipt, err
	}},
	{"removing a category", func(ctx context.Context, h *backHome) (kernel.Receipt, error) {
		id := h.category()
		form, err := h.host.Categories.Form(ctx, id, "")
		if err != nil || len(h.app.Categories()) < 5 {
			return kernel.Receipt{}, cmpErr(err, errNothing)
		}
		removed, err := h.host.Categories.Remove(ctx, id, form.Draft.Stamp)
		return removed.Receipt, err
	}},
	{"a split", func(ctx context.Context, h *backHome) (kernel.Receipt, error) {
		p, ok := h.payment(anyPayment)
		if !ok {
			return kernel.Receipt{}, errNothing
		}
		form, err := h.host.Transactions.SplitForm(ctx, p.ID)
		if err != nil {
			return kernel.Receipt{}, err
		}
		one := money.New(form.Amount.Amount/400*100, form.Amount.Currency)
		two := money.New(form.Amount.Amount-one.Amount, form.Amount.Currency)
		return h.host.Transactions.Split(ctx, transactions.Split{Ref: form.Ref, Lines: []transactions.SplitLine{
			{ID: "1", CategoryID: h.category(), Amount: &one}, {ID: "2", CategoryID: h.category(), Amount: &two}}})
	}},
	{"several at once", func(ctx context.Context, h *backHome) (kernel.Receipt, error) {
		var ids []string
		for range 3 {
			if p, ok := h.payment(anyPayment); ok && !slices.Contains(ids, p.ID) {
				ids = append(ids, p.ID)
			}
		}
		if len(ids) == 0 {
			return kernel.Receipt{}, errNothing
		}
		to := h.category()
		return h.host.Transactions.Change(ctx, transactions.Change{Transactions: h.refs(ids...), CategoryID: &to})
	}},
}

func cmpErr(err, other error) error {
	if err != nil {
		return err
	}
	return other
}

var backShops = []string{"Acme", "Corner Shop", "Payroll"}

// newPayments records one to three payments without asking whether money back may be where it is put. Some are
// copies of others. All amounts are whole in both currencies, so that no page rounds.
func (h *backHome) newPayments(tx *kernel.Tx) error {
	for i := range 1 + h.random.IntN(3) {
		p := domain.Transaction{AccountID: []string{"USD", "EUR"}[h.random.IntN(2)], Payee: backShops[h.random.IntN(3)],
			Date: time.Date(2026, time.March, 1+h.random.IntN(28), 0, 0, 0, 0, time.UTC), MoneyBack: h.random.IntN(2) == 0}
		minor := (1 + h.random.Int64N(50)) * 400
		if h.random.IntN(3) == 0 {
			minor = -minor
		}
		p.Amount = money.New(minor, p.AccountID)
		if other, ok := h.payment(anyPayment); ok && h.random.IntN(2) == 0 {
			p.AccountID, p.Payee, p.Date, p.Amount = other.AccountID, other.Payee, other.Date, other.Amount
		}
		p.ID, p.Desc = fmt.Sprintf("p%d-%d", h.made, i), p.Payee
		switch h.random.IntN(4) {
		case 0: // without a category
		case 1:
			half := p.Amount.Amount / 200 * 100
			p.Splits = []domain.CategorySplit{{CategoryID: h.category(), Amount: money.New(half, p.AccountID)},
				{CategoryID: h.category(), Amount: money.New(p.Amount.Amount-half, p.AccountID)}}
		default:
			p.CategoryID = h.category()
		}
		if err := kernel.Create(tx, kernel.Transactions, p); err != nil {
			return err
		}
	}
	return nil
}

// step makes one change, undoes it and does it again, with a check of everything each time.
func (h *backHome) step(done map[string]int) {
	h.made++
	switch n := h.random.IntN(10); {
	case n == 0:
		h.openCopy()
		return
	case n == 1 && len(h.older) > 0:
		h.undoOlder()
		return
	case n < 5:
		h.change(backWays[0], done) // new payments, so that there is something to change
	default:
		h.change(backWays[1+h.random.IntN(len(backWays)-1)], done)
	}
}

func (h *backHome) change(way backWay, done map[string]int) {
	h.last = way.name
	before := h.dump()
	receipt, err := way.do(h.t.Context(), h)
	if err != nil {
		var invalid *kernel.InvalidError
		if !errors.Is(err, errNothing) && !errors.As(err, &invalid) {
			h.must(err)
		}
		h.same("a refused "+way.name, before)
		return
	}
	h.check()
	if !receipt.Changed() {
		return
	}
	done[way.name]++
	after := h.dump()
	undone, err := h.host.Kernel.Undo(h.t.Context(), receipt)
	h.must(err)
	h.same("undoing "+way.name, before)
	h.check()
	redone, err := h.host.Kernel.Undo(h.t.Context(), undone)
	h.must(err)
	h.same("doing again "+way.name, after)
	h.check()
	h.older = append(h.older, redone)
}

func (h *backHome) same(when string, want storageSnapshot) {
	h.t.Helper()
	if got := h.dump(); !bytes.Equal(got.raw, want.raw) {
		h.t.Fatalf("step %d, %s:\n%s", h.made, when, diffStorage(want, got))
	}
}

// undoOlder undoes a change with others after it. It is refused or leaves everything right. A step that was
// done again is undone by undoing its latest receipt.
func (h *backHome) undoOlder() {
	i := h.random.IntN(len(h.older))
	h.last = "undoing an older step"
	before := h.dump()
	if _, err := h.host.Kernel.Undo(h.t.Context(), h.older[i]); err != nil {
		h.same("a refused undo", before)
		return
	}
	h.older = slices.Delete(h.older, i, i+1)
	h.check()
}

// openCopy saves the household, puts some money back under income in the file, as a version without the rule
// left it, and opens that.
func (h *backHome) openCopy() {
	h.last = "opening a copy"
	raw, err := h.app.ExportJSON()
	h.must(err)
	var ds store.Dataset
	h.must(json.Unmarshal(raw, &ds))
	income := slices.IndexFunc(ds.Categories, func(c domain.Category) bool { return c.Kind == domain.KindIncome })
	if income >= 0 {
		for i := range ds.Transactions {
			if p := &ds.Transactions[i]; p.IsMoneyBack() && h.random.IntN(3) == 0 {
				if len(p.Splits) > 0 {
					p.Splits[0].CategoryID = ds.Categories[income].ID
				} else {
					p.CategoryID = ds.Categories[income].ID
				}
			}
		}
	}
	raw, err = json.Marshal(ds)
	h.must(err)
	h.open(raw)
	h.older = nil
	h.check()
}

// check adds up the payments and compares every page with that.
func (h *backHome) check() {
	h.t.Helper()
	ctx := h.t.Context()
	h.must(checkMoneyBack(ctx, h.host.Kernel))
	top := map[string]string{"": reports.None}
	parents := map[string]string{}
	for _, c := range h.app.Categories() {
		parents[c.ID] = c.ParentID
	}
	for id := range parents {
		top[id] = id
		for parents[top[id]] != "" {
			top[id] = parents[top[id]]
		}
	}
	budgeted := map[string]bool{} // the categories of the budget, which follow a merge
	for _, b := range h.app.Budgets() {
		for id := range parents {
			for up := id; up != ""; up = parents[up] {
				budgeted[id] = budgeted[id] || up == b.CategoryID || slices.Contains(b.CategoryIDs, up)
			}
		}
	}
	var in, out, food int64
	went, came := map[string]int64{}, map[string]int64{}
	for _, p := range h.app.Transactions() {
		base := func(m money.Money) int64 {
			if m.Currency == "EUR" {
				return m.Amount * 5 / 4
			}
			return m.Amount
		}
		lines := p.Splits
		if len(lines) == 0 {
			lines = []domain.CategorySplit{{CategoryID: p.CategoryID, Amount: p.Amount}}
		}
		for _, line := range lines {
			if n := base(line.Amount); p.Amount.IsPositive() && !p.MoneyBack {
				in += n
				came["in:"+top[line.CategoryID]] += n
			} else {
				out -= n
				went[top[line.CategoryID]] -= n
				if budgeted[line.CategoryID] {
					food -= n
				}
			}
		}
	}
	wrong := func(page string, got, want any) {
		h.t.Helper()
		h.t.Fatalf("step %d, %s: %s has %v, want %v", h.made, h.last, page, got, want)
	}

	report, err := h.host.Reports.Page(ctx, reports.View{Time: reports.Time{Kind: reports.Month, From: backToday}})
	h.must(err)
	if got, want := [2]int64{report.In.Amount.Amount, report.Out.Amount.Amount}, [2]int64{in, out}; got != want {
		wrong("Reports", got, want)
	}
	for _, list := range []struct {
		name string
		got  reports.List
		want map[string]int64
	}{{"what was spent in Reports", report.Went, went}, {"what came in in Reports", report.Came, came}} {
		got := map[string]int64{}
		for _, line := range list.got.Lines {
			got[line.ID] = line.Amount.Amount
		}
		zero := func(_ string, n int64) bool { return n == 0 }
		maps.DeleteFunc(got, zero)
		maps.DeleteFunc(list.want, zero)
		if !maps.Equal(got, list.want) {
			wrong(list.name, got, list.want)
		}
	}

	home, err := h.host.Dashboard.Page(ctx, dashboard.View{Tiles: map[string]widgetcfg.Config{dashboard.TileMonth: nil, dashboard.TileBudgets: {"count": "10", "rows": "10"}}})
	h.must(err)
	if m := home.Tiles.Month; [2]int64{m.Income.Amount.Amount, m.Spending.Amount.Amount} != [2]int64{in, out} {
		wrong("Home", *m, [2]int64{in, out})
	}

	plan, err := h.host.Budgets.Page(ctx, budgets.View{})
	h.must(err)
	if got, want := [3]int64{plan.Received.Amount.Amount, plan.Spent.Amount.Amount, plan.Unbudgeted.Amount.Amount}, [3]int64{in, food, out - food}; len(plan.Budgets) == 1 && got != want {
		wrong("Budgets", got, want)
	}
	for _, b := range plan.Budgets {
		if b.Spent.Amount != food {
			wrong("the food budget", b.Spent.Amount, food)
		}
	}
	for _, b := range home.Tiles.Budgets.Rows {
		if b.Spent.Amount != food {
			wrong("the food budget on Home", b.Spent.Amount, food)
		}
	}

	list, err := h.host.Transactions.Page(ctx, transactions.View{Time: transactions.Time{Kind: transactions.ThisMonth}})
	h.must(err)
	if got, want := [2]int64{list.Answer.In.Amount.Amount, list.Answer.Spent.Amount.Amount - list.Answer.Back.Amount.Amount}, [2]int64{in, out}; got != want {
		wrong("Transactions", got, want)
	}
}
