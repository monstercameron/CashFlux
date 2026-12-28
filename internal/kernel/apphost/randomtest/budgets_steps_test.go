// SPDX-License-Identifier: MIT

package randomtest

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"math/rand/v2"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/money"
)

// TestRandomBudgetStepsKeepWhatIsPast makes households of two people with budgets for weeks, half months, months,
// quarters and years, their own and shared ones, some of which bought something in francs, for which there is no rate. It
// changes the method, saves plans, adjusts all amounts, changes single ones, and how often a budget starts again,
// several times and there and back. Each change is made from the page of the running month, of the one before or of
// one to come. Some budgets carry over what a few periods had at most, some plans have a maximum and a budget that
// takes the rest, and some households have a budget without a rate or no known income. After every step no figure of a
// month before the page is another one, each concern is gone after its own button, and Budgets, Why, the year, Home,
// Health and Notifications say the same.
//
// CASHFLUX_BUDGETS_SEED and CASHFLUX_BUDGETS_SEEDS work as in TestRandomHouseholdsAddUp.
func TestRandomBudgetStepsKeepWhatIsPast(t *testing.T) {
	seen := map[string]int{}
	first, count := stepSeeds(1, 32)
	for seed := first; seed < first+count && !t.Failed(); seed++ {
		t.Run(fmt.Sprint("seed=", seed), func(t *testing.T) { newStepHome(t, seed, seen).run() })
	}
	// The households have what they are for, or this test would find nothing.
	for _, what := range []string{"step: method", "step: plan", "step: adjust", "step: raise", "step: edit", "step: rhythm", "step: rhythm undone", "step: rhythm there and back", "step: cover", "step: everyday amount", "no rate", "a budget without a rate", "no income", "carries a few periods", "carried into a cut period", "a maximum that holds", "a maximum without a rest", "from the month before", "from the month to come", "from the middle of a quarter to come", "in euros", "Health judges this month",
		string(budgets.IsOver), string(budgets.SeveralOver), string(budgets.BillsShort), string(budgets.RateMissing), string(budgets.PlanTooBig), string(budgets.IncomeLate), string(budgets.LeftoverWaits)} {
		if !t.Failed() && first == 1 && count >= 32 && seen[what] == 0 {
			t.Errorf("no household had: %s", what)
		}
	}
	t.Log(seen)
}

// stepSeeds are the first household and how many there are.
func stepSeeds(usualFirst, usualCount int) (first, count int) {
	number := func(key string, usual int) int {
		if n, err := strconv.Atoi(os.Getenv(key)); err == nil {
			return n
		}
		return usual
	}
	return number("CASHFLUX_BUDGETS_SEED", usualFirst), number("CASHFLUX_BUDGETS_SEEDS", usualCount)
}

// stepHome is a household that is changed step by step.
type stepHome struct {
	t      *testing.T
	f      *kerneltest.Fixture
	api    budgets.API
	random *rand.Rand
	seed   int
	today  time.Time
	method budgets.Method
	francs bool
	last   string // the steps so far

	settings settings.API // only of a household that changes its weeks too, see TestRandomWeeksKeepWhatIsPast
	week     time.Weekday // the first day of the week
	payday   time.Time    // or zero for none

	changed string // the one budget that a step changed, or empty when it was several
	seen    map[string]int
}

var allMethods = []budgets.Method{budgets.ZeroBased, budgets.Simple, budgets.Envelope, budgets.Flex}

func newStepHome(t *testing.T, seed int, seen map[string]int) *stepHome {
	h := &stepHome{t: t, f: kerneltest.New(t), random: rand.New(rand.NewPCG(uint64(seed), 13)), seed: seed, francs: seed%4 == 0, seen: seen}
	h.today = in2026(time.December, 1+h.random.IntN(28))
	h.f.Clock.Set(h.today.Add(12 * time.Hour))
	h.api = budgets.New(h.f.Kernel)
	h.rates(map[string]float64{"EUR": 1.25})
	h.method = allMethods[h.random.IntN(4)]
	if h.random.IntN(2) == 0 {
		h.method = budgets.ZeroBased
	}
	h.must(h.api.SetMethod(t.Context(), h.method))
	kerneltest.Seed(t, h.f, kernel.Categories, domain.Category{ID: "gifts", Name: "gifts", Kind: domain.KindIncome})
	h.must(h.api.SetIncome(t.Context(), h.income()))
	h.must(h.api.SetPoolLeftover(t.Context(), h.random.IntN(2) == 0))
	h.must(h.api.SetFlexAmount(t.Context(), budgets.FlexAmount{Day: in2026(time.October, 1), Amount: usd(200_00 + 100_00*h.random.Int64N(12)), ForGood: true}))
	h.records()
	h.payments()
	if h.random.IntN(3) > 0 {
		h.must(h.api.SetLeftoverRule(t.Context(), budgets.LeftoverRule{On: true, GoalID: "roof", BudgetIDs: []string{"b-food", "b-fun"}}))
	}
	return h
}

func (h *stepHome) must(receipt kernel.Receipt, err error) kernel.Receipt {
	h.t.Helper()
	if err != nil {
		h.t.Fatalf("seed %d, on %s, %s: %v", h.seed, day(h.today), h.last, err)
	}
	return receipt
}

func (h *stepHome) fail(format string, args ...any) {
	h.t.Helper()
	h.t.Errorf("seed %d, on %s (%s)%s:\n%s", h.seed, day(h.today), h.method, h.last, fmt.Sprintf(format, args...))
}

func (h *stepHome) records() {
	kerneltest.Seed(h.t, h.f, kernel.Members, domain.Member{ID: "ana", Name: "Ana"}, domain.Member{ID: "ben", Name: "Ben"})
	account := func(id, owner, code string, kind domain.AccountType, opening int64) domain.Account {
		scope := domain.ScopeIndividual
		if owner == budgets.Shared {
			scope = domain.ScopeShared
		}
		return domain.Account{ID: id, Name: id, Type: kind, Class: domain.ClassAsset, Currency: code, OwnerID: owner, Scope: scope, OpeningBalance: money.New(opening, code)}
	}
	kerneltest.Seed(h.t, h.f, kernel.Accounts, account("checking", budgets.Shared, "USD", domain.TypeChecking, 40_000_00), account("ana's", "ana", "USD", domain.TypeChecking, 5_000_00),
		account("ben's", "ben", "USD", domain.TypeChecking, 5_000_00), account("savings", budgets.Shared, "USD", domain.TypeSavings, 9_000_00), account("francs", budgets.Shared, "CHF", domain.TypeChecking, 9_000_00))
	kerneltest.Seed(h.t, h.f, kernel.Goals, domain.Goal{ID: "roof", Name: "Roof", TargetAmount: usd(90_000_00), OwnerID: budgets.Shared, Scope: domain.ScopeShared, AccountID: "savings"})
	kerneltest.Seed(h.t, h.f, kernel.Categories, domain.Category{ID: "pay", Name: "pay", Kind: domain.KindIncome})
	periods := []domain.Period{domain.PeriodWeekly, domain.PeriodBiweekly, domain.PeriodSemimonthly, domain.PeriodMonthly, domain.PeriodMonthly, domain.PeriodQuarterly, domain.PeriodYearly}
	for i, id := range stepCategories {
		class := domain.ClassFlex
		if id == "rent" {
			class = domain.ClassFixed
		}
		kerneltest.Seed(h.t, h.f, kernel.Categories, domain.Category{ID: id, Name: id, Kind: domain.KindExpense, CategoryClass: class})
		b := domain.Budget{ID: "b-" + id, Name: id, CategoryID: id, OwnerID: budgets.Shared, Scope: domain.ScopeShared, Period: periods[h.random.IntN(len(periods))],
			Limit: usd(20_00 * (2 + h.random.Int64N(40))), EffectiveFrom: in2026(time.September, 1)}
		if id == "fun" && h.random.IntN(3) == 0 {
			b.Limit.Currency = "EUR"
			h.seen["in euros"]++
		}
		if id == "rent" {
			b.Period, b.Limit = domain.PeriodMonthly, usd(700_00+100_00*h.random.Int64N(4))
		}
		b = budgeting.MendFirstDay(b, budgeting.Grid{}) // As every budget that the app saves.
		if i < 2 {                                      // what Ana buys, and what Ben buys
			b.OwnerID, b.Scope = []string{"ana", "ben"}[i], domain.ScopeIndividual
		}
		if h.random.IntN(3) == 0 {
			b.Rollover, b.RolloverStart = true, b.EffectiveFrom
			if b.RolloverCapPeriods = h.random.IntN(4); b.RolloverCapPeriods > 0 {
				h.seen["carries a few periods"]++
			}
		}
		kerneltest.Seed(h.t, h.f, kernel.Budgets, b)
	}
	if h.francs && h.random.IntN(2) == 0 {
		h.seen["a budget without a rate"]++
		kerneltest.Seed(h.t, h.f, kernel.Categories, domain.Category{ID: "alps", Name: "alps", Kind: domain.KindExpense, CategoryClass: domain.ClassFlex})
		kerneltest.Seed(h.t, h.f, kernel.Budgets, domain.Budget{ID: "b-alps", Name: "alps", CategoryID: "alps", OwnerID: budgets.Shared, Scope: domain.ScopeShared, Period: domain.PeriodMonthly,
			Limit: money.New(80_00, "CHF"), EffectiveFrom: in2026(time.September, 1)})
	}
	kerneltest.Seed(h.t, h.f, kernel.Recurring,
		domain.Recurring{ID: "rent-bill", Label: "Rent", Amount: usd(-800_00), Cadence: domain.CadenceMonthly, NextDue: in2026(time.September, 25), AccountID: "checking", CategoryID: "rent"})
}

// stepCategories are what the household spends on: Ana, Ben, and then both.
var stepCategories = []string{"books", "games", "food", "trips", "fun", "rent"}

func (h *stepHome) payments() {
	add := func(id, account, category string, at time.Time, amount money.Money) {
		member := map[string]string{"ana's": "ana", "ben's": "ben"}[account]
		kerneltest.Seed(h.t, h.f, kernel.Transactions, domain.Transaction{ID: id, AccountID: account, CategoryID: category, Desc: category, Payee: category, Date: at, Amount: amount, MemberID: member})
	}
	for m := time.September; m <= time.December; m++ {
		on := func() time.Time { return in2026(m, 1+h.random.IntN(28)) }
		if m < time.December || h.random.IntN(3) == 0 {
			add(fmt.Sprint("pay", m), "checking", "pay", in2026(m, 2), usd(4000_00))
		} else {
			add(fmt.Sprint("pay", m), "checking", "pay", in2026(m, 2), usd(900_00))
		}
		if at := in2026(m, 25); m < time.December || !at.After(h.today) {
			add(fmt.Sprint("rent", m), "checking", "rent", at, usd(-800_00))
		}
		for i := range 12 {
			category := stepCategories[h.random.IntN(5)]
			account := map[string]string{"books": "ana's", "games": "ben's"}[category]
			if account == "" {
				account = "checking"
			}
			add(fmt.Sprint(m, "-", i), account, category, on(), usd(-5_00*(1+h.random.Int64N(30))))
		}
	}
	if h.francs {
		add("chalet", "francs", "trips", in2026(time.December, 1), money.New(-90_00, "CHF"))
	}
}

// view is a month as a member sees it, or everyone.
func (h *stepHome) view(m time.Month, member string) budgets.View {
	return budgets.View{From: in2026(m, 1), To: in2026(m+1, 0), MemberID: member}
}

func (h *stepHome) page(m time.Month, member string) budgets.Page {
	h.t.Helper()
	got, err := h.api.Page(h.t.Context(), h.view(m, member))
	h.must(kernel.Receipt{}, err)
	return got
}

// samePast compares the figures of the months before another one.
func (h *stepHome) samePast(what string, before, after map[figure]string, until time.Month) {
	h.t.Helper()
	for _, key := range slices.SortedFunc(maps.Keys(before), func(a, b figure) int {
		return cmp.Or(cmp.Compare(a.month, b.month), strings.Compare(a.what, b.what))
	}) {
		if key.month >= until {
			continue
		}
		if name := strings.Fields(key.what); name[0] == "why" && (len(name) == 2 || after[key] == "" && (after[figure{what: "why " + name[1]}] == "6" || h.francs)) {
			continue // Only the last six periods are listed, and none before one that has francs without a rate.
		}
		if after[key] != before[key] {
			h.fail("%s, month %d, %s:\nwas %s\nis  %s", what, key.month, key.what, before[key], after[key])
			return
		}
	}
}

func (h *stepHome) run() {
	if h.francs {
		h.seen["no rate"]++
	}
	h.agree()
	for range 5 {
		m := []time.Month{time.November, time.December, time.December, time.December + 1, time.December + 2}[h.random.IntN(5)]
		before, method, records := h.past(m), h.method, h.budgets()
		h.changed = ""
		weeks := h.settings != nil && h.random.IntN(2) == 0
		if weeks {
			h.otherWeeks()
		} else {
			h.step(m)
		}
		if h.t.Failed() {
			return
		}
		if h.method == method && !weeks {
			h.samePast("the past", before, h.past(m), h.kept(m, records))
		}
		if h.t.Failed() {
			return
		}
		h.agree()
		for _, member := range []string{"", "ana"} {
			h.buttons(time.December, member)
			h.buttons(time.December+1, member)
		}
		if h.t.Failed() {
			return
		}
	}
}

// step changes one thing on the page of a month. What is refused changes nothing.
func (h *stepHome) step(m time.Month) {
	ctx, at := h.t.Context(), h.on(m)
	id, forGood := "b-"+stepCategories[h.random.IntN(len(stepCategories))], h.random.IntN(2) == 0
	member := []string{"", "", "ana"}[h.random.IntN(3)]
	form, err := h.api.Form(ctx, id, at)
	h.must(kernel.Receipt{}, err)
	did := func(what, format string, args ...any) {
		h.last += "\n- " + fmt.Sprintf(format, args...)
		h.seen["step: "+what]++
	}
	switch h.random.IntN(13) {
	case 0:
		next := allMethods[h.random.IntN(4)]
		if next == h.method {
			return
		}
		h.thereAndBack(next)
		did("method", "the method changed from %s to %s", h.method, next)
		h.must(h.api.SetMethod(ctx, next))
		h.method = next
	case 1, 2, 3:
		h.plan(m, at, member, did)
	case 4:
		if !h.page(m, member).Planned.Amount.IsPositive() {
			return // Nothing times anything is nothing, and the button says so.
		}
		change := budgets.Adjustment{Day: at, MemberID: member, Hundredths: 100 * (h.random.IntN(40) + 1), ForGood: forGood}
		if h.random.IntN(2) == 0 {
			change.Hundredths = -change.Hundredths
		}
		did("adjust", "all adjusted by %d hundredths of a percent on %s for %q, for good: %v", change.Hundredths, day(at), member, forGood)
		h.adjust(change)
	case 5:
		h.changed = id
		amount := money.New(5_00*(1+h.random.Int64N(60)), form.Draft.Amount.Currency)
		did("raise", "%s raised by %v on %s, for good: %v", id, amount, day(at), forGood)
		h.must(h.api.Raise(ctx, budgets.Raise{ID: id, Stamp: form.Stamp, Day: at, Amount: amount, ForGood: forGood}))
	case 6:
		h.changed = id
		form.Draft.Amount.Amount, form.Draft.Day = 5_00*(1+h.random.Int64N(150)), at
		did("edit", "%s changed to %v on %s", id, form.Draft.Amount, day(at))
		h.must(h.api.Edit(ctx, budgets.Edit{Draft: form.Draft, Stamp: form.Stamp}))
	case 7:
		offer, err := h.api.CoverOffer(ctx, budgets.CoverAsk{Day: at, MemberID: member})
		if err != nil || len(offer.Moves) == 0 {
			return
		}
		did("cover", "all covered on %s for %q, for good: %v", day(at), member, forGood)
		if _, err := h.api.Cover(ctx, budgets.Cover{Day: at, Moves: offer.Moves, ForGood: forGood}); err != nil {
			h.last += " (refused)"
		}
	case 9, 10, 11, 12:
		h.changed = id
		h.rhythm(id, form, at, did)
	case 8:
		amount := usd(100_00 * (1 + h.random.Int64N(20)))
		did("everyday amount", "%v for everyday spending on %s, for good: %v", amount, day(at), forGood)
		h.must(h.api.SetFlexAmount(ctx, budgets.FlexAmount{Day: at, Amount: amount, ForGood: forGood}))
	}
}

// allPeriods are the ways in which a budget can start again.
var allPeriods = []budgets.Period{budgets.Weekly, budgets.EveryTwoWeeks, budgets.TwiceAMonth, budgets.Monthly, budgets.Quarterly, budgets.Yearly}

// storedBudgets are the budgets as they are stored.
func (h *stepHome) storedBudgets() string {
	h.t.Helper()
	raw, err := json.Marshal(h.budgets())
	h.must(kernel.Receipt{}, err)
	return string(raw)
}

// thereAndBack changes the method and changes it back, which leaves every figure as it was. Only envelopes begin
// anew with the running period, so that what was left long ago does not come back.
func (h *stepHome) thereAndBack(next budgets.Method) {
	if h.method == budgets.Envelope {
		return
	}
	before := h.past(time.December)
	h.must(h.api.SetMethod(h.t.Context(), next))
	h.must(h.api.SetMethod(h.t.Context(), h.method))
	h.samePast(fmt.Sprintf("after %s and back", next), before, h.past(time.December), time.December)
}

func (h *stepHome) adjust(change budgets.Adjustment) kernel.Receipt {
	h.t.Helper()
	preview, err := h.api.AdjustPreview(h.t.Context(), change)
	h.must(kernel.Receipt{}, err)
	change.Stamps = preview.Stamps
	done, err := h.api.AdjustAll(h.t.Context(), change)
	return h.must(done.Receipt, err)
}

// plan saves a random plan, and the page then says what the plan promised.
func (h *stepHome) plan(m time.Month, at time.Time, member string, did func(what, format string, args ...any)) {
	ask := budgets.PlanAsk{Day: at, MemberID: member, Start: []budgets.PlanStart{budgets.StartNow, budgets.StartUsual, budgets.StartSplit}[h.random.IntN(3)], IncludeIDs: []string{}}
	if h.random.IntN(2) == 0 {
		ask.RestID = "b-" + []string{"food", "fun", "trips"}[h.random.IntN(3)]
	}
	if h.random.IntN(3) == 0 {
		most := usd(500_00 * h.random.Int64N(12))
		ask.Max = &most
	}
	proposal, err := h.api.Proposal(h.t.Context(), ask)
	h.must(kernel.Receipt{}, err)
	did("plan", "%s planned for %q from %q, the rest to %q, at most %v", day(at), member, ask.Start, ask.RestID, ask.Max)
	h.maximum(ask, proposal)
	h.must(h.api.SavePlan(h.t.Context(), proposal.Plan))
	saved := h.page(m, member)
	total, err := kernelSum(saved.Planned, saved.Saved)
	h.must(kernel.Receipt{}, err)
	if total != proposal.Total.Amount || fmt.Sprint(saved.Unassigned) != fmt.Sprint(proposal.Unassigned) {
		h.fail("the plan promised to give out %v and leave %v, and the page says %v and %v", proposal.Total.Amount, proposal.Unassigned, total, saved.Unassigned)
	}
	again, err := h.api.Proposal(h.t.Context(), budgets.PlanAsk{Day: at, MemberID: member, Start: budgets.StartNow, IncludeIDs: []string{}})
	h.must(kernel.Receipt{}, err)
	if again.Total.Amount != proposal.Total.Amount || len(again.Plan.Changes)+len(again.Plan.New) > 0 {
		h.fail("opened again, the plan gives out %v with %+v, want %v and no changes", again.Total.Amount, again.Plan, proposal.Total.Amount)
	}
}

func kernelSum(a, b kernel.Total) (money.Money, error) { return a.Amount.Add(b.Amount) }

// addRate gives francs a rate.
func (h *stepHome) addRate() kernel.Receipt {
	return h.rates(map[string]float64{"EUR": 1.25, "CHF": 1.25})
}

func (h *stepHome) rates(quotes map[string]float64) kernel.Receipt {
	return h.must(h.f.Do(h.t.Context(), kernel.Command{Name: "rates", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		household, err := kernel.Settings(tx)
		if err != nil {
			return err
		}
		household.FXRates = currency.Quotes(quotes)
		return kernel.PutSettings(tx, household)
	}}))
}
