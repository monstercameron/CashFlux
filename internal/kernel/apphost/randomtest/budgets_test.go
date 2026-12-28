// SPDX-License-Identifier: MIT

package randomtest

import (
	"fmt"
	"math/rand/v2"
	"os"
	"reflect"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

// TestRandomHouseholdsAddUp makes households with random budgets, spends and pays in three months, and changes
// their budgets at random. After every change it adds up the test's own list of payments and holds the page, the
// plan, the year and the end of a month against it and against each other. Undo has to bring back every record
// and figure, and so has Redo.
//
// CASHFLUX_BUDGETS_SEEDS says how many households there are, and CASHFLUX_BUDGETS_SEED with which seed they begin:
//
//	CASHFLUX_BUDGETS_SEEDS=500 go test -run RandomHouseholds ./internal/kernel/apphost/randomtest
func TestRandomHouseholdsAddUp(t *testing.T) {
	number := func(key string, usual int) int {
		if n, err := strconv.Atoi(os.Getenv(key)); err == nil {
			return n
		}
		return usual
	}
	first, count, steps := number("CASHFLUX_BUDGETS_SEED", 1), number("CASHFLUX_BUDGETS_SEEDS", 24), 0
	for seed := first; seed < first+count && !t.Failed(); seed++ {
		t.Run(fmt.Sprint("seed=", seed), func(t *testing.T) { steps += newRandomHome(t, seed).run() })
	}
	if !t.Failed() && steps < 2*count {
		t.Errorf("only %d changes in %d households were made", steps, count)
	}
}

// randomHome is a household, with the list of payments that the test adds up itself.
type randomHome struct {
	t      *testing.T
	f      *kerneltest.Fixture
	api    budgets.API
	random *rand.Rand
	seed   int
	method budgets.Method
	// monthly means that every budget is for a month, so that a page and its budgets have the same days.
	monthly bool
	// sets means that the rent budget sets $100 a month aside for the insurance.
	sets  bool
	spent []domain.Transaction
	views []budgets.View
	last  string // the change made last
}

var (
	randomCategories = []string{"food", "car", "fun", "rent"}
	randomToday      = time.Date(2026, time.December, 27, 12, 0, 0, 0, time.UTC)
)

func usd(minor int64) money.Money { return money.New(minor, "USD") }

func in2026(m time.Month, day int) time.Time { return time.Date(2026, m, day, 0, 0, 0, 0, time.UTC) }

func newRandomHome(t *testing.T, seed int) *randomHome {
	h := &randomHome{t: t, f: kerneltest.New(t), random: rand.New(rand.NewPCG(uint64(seed), 7)), seed: seed, last: "at the start",
		method: []budgets.Method{budgets.ZeroBased, budgets.Simple, budgets.Envelope, budgets.Flex}[seed%4], monthly: seed/4%2 == 0, sets: seed/8%2 == 0}
	h.f.Clock.Set(randomToday)
	h.api = budgets.New(h.f.Kernel)
	if _, err := h.api.SetMethod(t.Context(), h.method); err != nil {
		t.Fatal(err)
	}
	if _, err := h.api.SetIncome(t.Context(), budgets.Income{Kind: budgets.FixedIncome, Fixed: usd(500000)}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.api.SetPoolLeftover(t.Context(), true); err != nil {
		t.Fatal(err)
	}
	h.records()
	h.payments()
	for m := time.October; m <= time.December+1; m++ {
		h.views = append(h.views, budgets.View{From: in2026(m, 1), To: in2026(m+1, 0)})
	}
	return h
}

// records adds the accounts, categories and budgets.
func (h *randomHome) records() {
	account := func(id string, kind domain.AccountType, class domain.AccountClass, opening, monthly int64) domain.Account {
		return domain.Account{ID: id, Name: id, Type: kind, Class: class, Currency: "USD", OwnerID: budgets.Shared, OpeningBalance: usd(opening), MonthlySavings: usd(monthly)}
	}
	kerneltest.Seed(h.t, h.f, kernel.Accounts, account("checking", domain.TypeChecking, domain.ClassAsset, 900000, 0),
		account("loan", domain.TypeLoan, domain.ClassLiability, -900000, 0), account("savings", domain.TypeSavings, domain.ClassAsset, 30000, 12345))
	periods := []domain.Period{domain.PeriodWeekly, domain.PeriodBiweekly, domain.PeriodSemimonthly, domain.PeriodMonthly, domain.PeriodQuarterly, domain.PeriodYearly}
	for _, id := range append([]string{"trip"}, randomCategories...) {
		class := domain.ClassFlex
		if id == "car" || id == "rent" {
			class = domain.ClassFixed
		}
		kerneltest.Seed(h.t, h.f, kernel.Categories, domain.Category{ID: id, Name: id, Kind: domain.KindExpense, CategoryClass: class})
		b := domain.Budget{ID: "b-" + id, Name: id, CategoryID: id, OwnerID: budgets.Shared, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: usd(1 + h.random.Int64N(80000)),
			RolloverStart: in2026(time.October, 1)}
		if !h.monthly {
			b.Period = periods[h.random.IntN(len(periods))]
		}
		if id == "trip" {
			b.Direction = domain.DirectionSave
		}
		if h.monthly && h.random.IntN(3) == 0 { // the others begin on no day of their own
			b.EffectiveFrom = in2026(time.October+time.Month(h.random.IntN(3)), 1)
			b.RolloverStart, b.LimitHistory = b.EffectiveFrom, map[string]int64{b.EffectiveFrom.Format(time.DateOnly): b.Limit.Amount}
		}
		kerneltest.Seed(h.t, h.f, kernel.Budgets, b)
	}
	bill := func(id, category string, amount int64, cadence domain.RecurringCadence, due time.Time) domain.Recurring {
		return domain.Recurring{ID: id, Label: id, Amount: usd(-amount), Cadence: cadence, NextDue: due, AccountID: "checking", CategoryID: category, SmoothIntoBudgets: cadence == domain.CadenceYearly}
	}
	kerneltest.Seed(h.t, h.f, kernel.Recurring, bill("Car loan", "car", 30000, domain.CadenceMonthly, in2026(time.December+1, 10)),
		bill("Cinema card", "fun", 2500, domain.CadenceMonthly, in2026(time.December, 28)))
	if h.sets {
		kerneltest.Seed(h.t, h.f, kernel.Recurring, bill("Insurance", "rent", 120000, domain.CadenceYearly, in2026(time.November+12, 20)))
	}
}

// payments spends in three months, never as much as a bill, pays the car loan by transfer in each, and the insurance in November. One
// payment is dated two days ahead, and so is that of a monthly bill, which is not paid until then.
func (h *randomHome) payments() {
	add := func(t domain.Transaction) {
		h.spent = append(h.spent, t)
		kerneltest.Seed(h.t, h.f, kernel.Transactions, t)
	}
	for m := time.October; m <= time.December; m++ {
		loan := func(id, from, to string, amount int64) domain.Transaction {
			return domain.Transaction{ID: fmt.Sprint(id, m), AccountID: from, TransferAccountID: to, Date: in2026(m, 10), Desc: "Car loan", Amount: usd(amount)}
		}
		add(loan("out", "checking", "loan", -30000))
		add(loan("in", "loan", "checking", 30000))
		add(domain.Transaction{ID: fmt.Sprint("card", m), AccountID: "checking", CategoryID: "fun", Desc: "Cinema card", Payee: "Cinema card", Date: in2026(m, 28), Amount: usd(-2500)})
		for i := range 6 {
			t := domain.Transaction{ID: fmt.Sprint(m, i), AccountID: "checking", CategoryID: randomCategories[h.random.IntN(4)], Desc: "Shop", Date: in2026(m, 1+h.random.IntN(26)), Amount: usd(-3000 - h.random.Int64N(26000))}
			if h.random.IntN(5) == 0 {
				t.Amount, t.MoneyBack = usd(-t.Amount.Amount/3+1), true
			}
			add(t)
		}
	}
	add(domain.Transaction{ID: "ahead", AccountID: "checking", CategoryID: "food", Desc: "Shop", Date: in2026(time.December, 29), Amount: usd(-1234)})
	if h.sets {
		add(domain.Transaction{ID: "insurance", AccountID: "checking", CategoryID: "rent", Desc: "Insurance", Payee: "Insurance", Date: in2026(time.November, 20), Amount: usd(-120000)})
	}
}

// sum adds up what was spent up to today, by the test's own list: in the categories, and by transfer for the car
// loan. The insurance is not in spent, because it is paid from what was set aside.
func (h *randomHome) sum(from, to time.Time, categories ...string) (spent, byTransfer, insurance int64) {
	for _, t := range h.spent {
		if t.Date.Before(from) || t.Date.After(to) || t.Date.After(randomToday) {
			continue
		}
		for _, id := range categories {
			switch {
			case t.ID == "insurance" && id == "rent":
				insurance -= t.Amount.Amount
			case t.CategoryID == id:
				spent -= t.Amount.Amount
			case id == "car" && t.TransferAccountID == "loan":
				byTransfer -= t.Amount.Amount
			}
		}
	}
	return spent, byTransfer, insurance
}

func (h *randomHome) same(what string, got, want any) {
	h.t.Helper()
	if !reflect.DeepEqual(got, want) {
		h.t.Fatalf("seed %d (%s, all monthly: %v), %s, %s:\n got %v\nwant %v", h.seed, h.method, h.monthly, h.last, what, got, want)
	}
}

func (h *randomHome) page(view budgets.View) budgets.Page {
	h.t.Helper()
	got, err := h.api.Page(h.t.Context(), view)
	if err != nil {
		h.t.Fatalf("seed %d, %s: %v", h.seed, h.last, err)
	}
	return got
}

func (h *randomHome) pages() []budgets.Page {
	out := make([]budgets.Page, len(h.views))
	for i, view := range h.views {
		out[i] = h.page(view)
	}
	return out
}

// check holds all answers against the list of payments and against each other.
func (h *randomHome) check() {
	if err := checkIntegrity(h.t.Context(), h.f.Kernel, randomToday); err != nil {
		h.t.Fatalf("seed %d after %s: %v", h.seed, h.last, err)
	}
	pages := h.pages()
	for i, p := range pages {
		month := p.From.Format("January, ")
		for _, l := range p.Budgets {
			h.line(month+l.Name, l)
		}
		h.month(month, p)
		h.proposal(month, p)
		if h.method == budgets.Flex {
			h.pool(month, p)
		} else if i < 2 {
			h.ended(month, p, pages[i+1])
		}
	}
	h.year(pages)
}

// line checks one budget in its own period.
func (h *randomHome) line(name string, l budgets.Line) {
	if l.Saving {
		return
	}
	spent, paid, _ := h.sum(l.From, l.To, l.CategoryIDs...)
	h.same(name+": spent", l.Spent, usd(spent))
	h.same(name+": paid by transfer", l.PaidByTransfer, usd(paid))
	h.same(name+": the limit", l.Limit.Amount, l.Base.Amount+l.CarriedIn.Amount+l.Raised.Amount)
	h.same(name+": left", l.Left.Amount, l.Limit.Amount-spent)
	if ended := l.To.Before(randomToday); !ended {
		h.same(name+": free", l.Free.Amount, l.Left.Amount-paid-l.BillsDue.Amount.Amount)
		if l.ID == "b-fun" && l.Period == budgets.Monthly && l.From.Month() == time.December {
			h.same(name+": still to pay", l.BillsDue.Amount, usd(2500))
		}
	} else if h.sets && l.ID == "b-rent" && l.Period == budgets.Monthly {
		h.same(name+": set aside", l.SetAside, usd(10000))
	}
}

// month checks the sums of a page.
func (h *randomHome) month(month string, p budgets.Page) {
	var in []string
	var limits, left, paid, gone, saved int64
	for _, l := range p.Budgets {
		if l.Saving {
			saved += l.Base.Amount
			continue
		}
		in = append(in, l.CategoryIDs...)
		limits, left, paid, gone = limits+l.Limit.Amount, left+l.Left.Amount, paid+l.PaidByTransfer.Amount, gone+l.Gone().Amount
	}
	spent, _, insurance := h.sum(p.From, p.To, in...)
	h.same(month+"spent", p.Spent.Amount, usd(spent+insurance))
	if free := p.Unassigned; free != nil {
		h.same(month+"not planned", free.Amount, p.Income.Amount.Amount+p.CarriedIn.Amount.Amount-p.Planned.Amount.Amount-p.Saved.Amount.Amount)
	}
	if !h.monthly {
		return
	}
	h.same(month+"saving", p.Saved.Amount, usd(saved+12345))
	if w := p.Whole; w != nil {
		h.same(month+"all budgets together", []int64{w.Limit.Amount.Amount, w.Left.Amount.Amount, w.PaidByTransfer.Amount, w.Gone().Amount}, []int64{limits, left, paid, gone})
	}
}

// proposal checks that the plan drawer begins with what the page says.
func (h *randomHome) proposal(month string, p budgets.Page) {
	got, err := h.api.Proposal(h.t.Context(), budgets.PlanAsk{Day: p.From, Start: budgets.StartNow, IncludeIDs: []string{}})
	if err != nil {
		h.t.Fatalf("seed %d, %s, %s%v", h.seed, h.last, month, err)
	}
	h.same(month+"the plan gives out", got.Total.Amount.Amount, p.Planned.Amount.Amount+p.Saved.Amount.Amount)
	h.same(month+"the plan leaves", got.Unassigned, p.Unassigned)
}

// ended checks a month that is over: finishing it, its sentence, and what the next month gets from it.
func (h *randomHome) ended(month string, p, next budgets.Page) {
	closing, err := h.api.Closing(h.t.Context(), p.From, "")
	if err != nil {
		h.t.Fatal(err)
	}
	if h.method != budgets.Envelope {
		h.same(month+"what the next month gets", next.CarriedIn.Amount, closing.Left.Amount)
	}
	if !h.monthly {
		return
	}
	over, left := int64(0), int64(0)
	for _, l := range p.Budgets {
		if l.Saving {
			continue
		}
		rest := l.LeftAfterTransfer().Amount
		over, left = over+max(-rest, 0), left+max(rest, 0)
		for _, then := range next.Budgets {
			if then.ID == l.ID && h.method == budgets.Envelope {
				h.same(month+l.Name+": kept for the next month", then.CarriedIn.Amount, rest)
			}
		}
	}
	h.same(month+"finishing it", []int64{closing.OverTotal.Amount.Amount, closing.Left.Amount.Amount}, []int64{over, max(left-over, 0)}) // what one is over is gone for the others
	said := p.Opening.Amount.Amount.Amount
	if p.Opening.Case == budgets.PastOver {
		said = -said
	}
	if len(p.Budgets) > 0 && p.Opening.Case != budgets.OnlySaving {
		h.same(month+"the sentence", said, left-over)
	}
}

// pool checks one amount for everyday spending.
func (h *randomHome) pool(month string, p budgets.Page) {
	spent, _, _ := h.sum(p.From, p.To, "food", "fun")
	h.same(month+"everyday spending", p.Pool.Spent, usd(spent))
	h.same(month+"left for everyday", p.Pool.Left.Amount, p.Pool.Target.Amount-spent)
	for _, cost := range p.Pool.Fixed {
		own, paid, insurance := h.sum(p.From, p.To, cost.CategoryID)
		h.same(month+"paid for "+cost.Name, cost.Paid, usd(own+paid+insurance))
	}
}

// year checks the view of a year against the months.
func (h *randomHome) year(pages []budgets.Page) {
	got, err := h.api.Year(h.t.Context(), 2026, "")
	if err != nil {
		h.t.Fatal(err)
	}
	for _, p := range pages[:3] {
		month, name := got.Months[p.From.Month()-1], p.From.Format("January in the year")
		if off := month.Planned.Amount - p.Planned.Amount.Amount; off < -6 || off > 6 || h.monthly && off != 0 {
			h.same(name+": planned", month.Planned, p.Planned.Amount) // other periods are a twelfth of a year, a cent off at most
		}
		var in []string
		for _, l := range p.Budgets {
			if !l.Saving {
				in = append(in, l.CategoryIDs...)
			}
		}
		// The insurance counts by what each month that is over puts aside for it, not in the month in which it is paid.
		spent, paid, _ := h.sum(p.From, p.To, in...)
		if h.sets && slices.Contains(in, "rent") && p.To.Before(randomToday) {
			spent += 10000
		}
		h.same(name+": spent", month.Spent, usd(spent+paid))
	}
}

// run changes the budgets a few times and returns how many changes were made.
func (h *randomHome) run() (made int) {
	h.check()
	for range 7 {
		dump, before := h.f.Store.Dump(), h.pages()
		receipt, done := h.change()
		if !done || reflect.DeepEqual(dump, h.f.Store.Dump()) {
			continue
		}
		made++
		after, then := h.f.Store.Dump(), h.pages()
		back, err := h.f.Undo(h.t.Context(), receipt)
		if err != nil {
			h.t.Fatalf("seed %d, Undo of %s: %v", h.seed, h.last, err)
		}
		h.same("Undo: the records", h.f.Store.Dump(), dump)
		h.same("Undo: the pages", h.pages(), before)
		if _, err := h.f.Undo(h.t.Context(), back); err != nil {
			h.t.Fatalf("seed %d, Redo of %s: %v", h.seed, h.last, err)
		}
		h.same("Redo: the records", h.f.Store.Dump(), after)
		h.same("Redo: the pages", h.pages(), then)
		h.check()
	}
	return made
}

// change does one thing to a budget, now or in January. What is refused changes nothing.
func (h *randomHome) change() (kernel.Receipt, bool) {
	ctx, day, view := h.t.Context(), in2026(time.December, 27), h.views[2]
	if h.random.IntN(2) == 0 {
		day, view = h.views[3].From, h.views[3]
	}
	id, amount := "b-"+randomCategories[h.random.IntN(4)], usd(1+h.random.Int64N(20000))
	forGood := h.random.IntN(2) == 0
	what := h.random.IntN(8)
	if what < 2 {
		return h.plan(day, view, id)
	}
	form, err := h.api.Form(ctx, id, day)
	if err != nil {
		return kernel.Receipt{}, false // it was removed
	}
	var receipt kernel.Receipt
	switch what {
	case 2:
		h.last = fmt.Sprintf("%s changed to %v on %s", id, amount, day.Format(time.DateOnly))
		form.Draft.Amount, form.Draft.Day = amount, day
		receipt, err = h.api.Edit(ctx, budgets.Edit{Draft: form.Draft, Stamp: form.Stamp})
	case 3:
		h.last = fmt.Sprintf("%s raised by %v on %s, for good: %v", id, amount, day.Format(time.DateOnly), forGood)
		receipt, err = h.api.Raise(ctx, budgets.Raise{ID: id, Stamp: form.Stamp, Day: day, Amount: amount, ForGood: forGood})
	case 4:
		h.last = "covered on " + day.Format(time.DateOnly)
		offer, offerErr := h.api.CoverOffer(ctx, budgets.CoverAsk{Day: day})
		if offerErr != nil || len(offer.Moves) == 0 {
			return kernel.Receipt{}, false
		}
		receipt, err = h.api.Cover(ctx, budgets.Cover{Day: day, Moves: offer.Moves, ForGood: forGood})
	case 5:
		h.last = "removed " + id
		receipt, err = h.api.Remove(ctx, id, form.Stamp)
	case 6:
		h.last = "started now"
		receipt, err = h.api.StartNow(ctx, in2026(time.October, 1))
	case 7:
		h.last = fmt.Sprintf("%s lowered to what is spent on %s", id, day.Format(time.DateOnly))
		receipt, err = h.api.Release(ctx, id, form.Stamp, day)
	}
	return receipt, err == nil
}

// plan saves a random plan and checks that the page then says what the plan promised.
func (h *randomHome) plan(day time.Time, view budgets.View, id string) (kernel.Receipt, bool) {
	ask := budgets.PlanAsk{Day: day, Start: []budgets.PlanStart{budgets.StartNow, budgets.StartUsual, budgets.StartSplit}[h.random.IntN(3)]}
	if h.random.IntN(2) == 0 {
		ask.RestID = id
	}
	if h.random.IntN(3) == 0 {
		most := usd(h.random.Int64N(600000))
		ask.Max = &most
	}
	h.last = fmt.Sprintf("planned %s from %q, the rest to %q, at most %v", day.Format("January"), ask.Start, ask.RestID, ask.Max)
	proposal, err := h.api.Proposal(h.t.Context(), ask)
	if err != nil {
		h.t.Fatalf("seed %d, %s: %v", h.seed, h.last, err)
	}
	receipt, err := h.api.SavePlan(h.t.Context(), proposal.Plan)
	if err != nil {
		return receipt, false
	}
	saved := h.page(view)
	h.same("what the plan promised to give out", saved.Planned.Amount.Amount+saved.Saved.Amount.Amount, proposal.Total.Amount.Amount)
	h.same("what the plan promised to leave", saved.Unassigned, proposal.Unassigned)
	return receipt, true
}
