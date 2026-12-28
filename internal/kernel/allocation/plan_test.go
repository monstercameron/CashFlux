// SPDX-License-Identifier: MIT

package allocation

import (
	"encoding/json"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread/fixstep"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

func on(month time.Month, day int) time.Time {
	return time.Date(2026, month, day, 0, 0, 0, 0, time.UTC)
}

func usd(amount int64) money.Money   { return money.New(amount, "USD") }
func some(amount int64) *money.Money { m := usd(amount); return &m }

func rate(t *testing.T, percent float64) *money.Rate {
	t.Helper()
	r, err := money.Percent(percent)
	ok(t, err)
	return &r
}

func ok(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func same(t *testing.T, what string, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s: got %+v, want %+v", what, got, want)
	}
}

func holds(id string, kind domain.AccountType, amount money.Money, change ...func(*domain.Account)) domain.Account {
	a := domain.Account{ID: id, Name: "The " + id, Class: domain.ClassAsset, Type: kind, Currency: amount.Currency, OpeningBalance: amount,
		OwnerID: domain.GroupOwnerID, BalanceAsOf: on(3, 17)}
	for _, c := range change {
		c(&a)
	}
	return a
}

func owes(id string, amount money.Money, percent float64) domain.Account {
	a := holds(id, domain.TypeCreditCard, amount)
	a.Class, a.LiabilitySign, a.InterestRateAPR = domain.ClassLiability, domain.LiabilityNegativeOwed, domain.APR(percent)
	return a
}

func earns(percent float64) func(*domain.Account) {
	return func(a *domain.Account) { a.APY = percent }
}

func owned(by string) func(*domain.Account) { return func(a *domain.Account) { a.OwnerID = by } }

func wish(id string, target money.Money) domain.Goal {
	return domain.Goal{ID: id, Name: "The " + id, TargetAmount: target, CurrentAmount: money.Zero(target.Currency), OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared}
}

type home struct {
	*kerneltest.Fixture
	service
}

// household holds dollars. A euro is two of them, and yen have no rate.
func household(t *testing.T, accounts []domain.Account, goals ...domain.Goal) home {
	t.Helper()
	f := kerneltest.New(t, func(c *kernel.Config) { c.Reactions, c.Invariants = Reactions(), Invariants() })
	do(t, f, func(tx *kernel.Tx) error {
		return kernel.PutSettings(tx, settings.Settings{BaseCurrency: "USD", FXRates: currency.Quotes(map[string]float64{"EUR": 2})})
	})
	kerneltest.Seed(t, f, kernel.Accounts, accounts...)
	kerneltest.Seed(t, f, kernel.Goals, goals...)
	return home{f, service{f.Kernel}}
}

func do(t *testing.T, f *kerneltest.Fixture, plan func(*kernel.Tx) error) {
	t.Helper()
	_, err := f.Do(t.Context(), kernel.Command{Name: "test.do", Needs: kernel.EditRecords, Plan: plan})
	ok(t, err)
}

func (h home) set(t *testing.T, name string, value any) {
	t.Helper()
	raw, err := json.Marshal(value)
	ok(t, err)
	do(t, h.Fixture, func(tx *kernel.Tx) error { return kernel.SetValue(tx, kernel.Values, name, string(raw)) })
}

// rule changes the rules. Tests about scores use MixBalanced, so that no step comes first.
func (h home) rule(t *testing.T, change func(*Rules)) {
	t.Helper()
	form, err := h.Rules(t.Context())
	ok(t, err)
	form.Rules.MixID = MixBalanced
	change(&form.Rules)
	_, err = h.SetRules(t.Context(), form.Rules)
	ok(t, err)
}

func (h home) plan(t *testing.T, ask Ask) Plan {
	t.Helper()
	p, err := h.Plan(t.Context(), ask)
	ok(t, err)
	if p.Amount != nil {
		total := p.Rest
		for _, place := range p.Places {
			var err error
			total, err = total.Add(*place.Gets)
			ok(t, err)
			if place.Gets.IsNegative() || place.Most != nil && !place.Fixed && place.Gets.Amount > place.Most.Amount {
				t.Errorf("%s gets %v of at most %v", place.ID, place.Gets, place.Most)
			}
		}
		if p.Over == nil && total != *p.Amount {
			t.Errorf("the parts and the rest are %v, not %v", total, p.Amount)
		}
	}
	return p
}

func parts(p Plan) map[string]int64 {
	out := map[string]int64{}
	for _, place := range p.Places {
		out[place.ID] = place.Gets.Amount
	}
	return out
}

func order(p Plan) []string {
	var out []string
	for _, place := range p.Places {
		out = append(out, place.ID)
	}
	return out
}

func find(t *testing.T, p Plan, id string) Place {
	t.Helper()
	i := slices.IndexFunc(p.Places, func(place Place) bool { return place.ID == id })
	if i < 0 {
		t.Fatalf("%s is no place of %v", id, order(p))
	}
	return p.Places[i]
}

func TestScoresSayWhatComesFirst(t *testing.T) {
	trip := wish("trip", usd(100000))
	trip.Allocations = []domain.GoalAllocation{{AccountID: "checking", Amount: usd(25900)}}
	trip.TargetDate = on(6, 30)
	h := household(t, []domain.Account{holds("checking", domain.TypeChecking, usd(500000)), holds("fund", domain.TypeInvestment, usd(100), earns(8)),
		holds("saver", domain.TypeSavings, usd(0), earns(4)), owes("visa", usd(-30000), 22), owes("loan", usd(-900000), 16)}, trip)
	h.rule(t, func(*Rules) {})
	p := h.plan(t, Ask{})
	// Balanced: interest, safe, access, debt and goal count once each.
	want := map[string]int{"account:visa": 60, "account:loan": 55, "account:saver": 44, "account:fund": 29, "goal:trip": 33}
	for _, place := range p.Places {
		if place.Score != want[place.ID] {
			t.Errorf("%s has %d points, want %d: %+v", place.ID, place.Score, want[place.ID], place.Lines)
		}
	}
	same(t, "order", order(p), []string{"account:visa", "account:loan", "account:saver", "goal:trip", "account:fund"})
	visa, goal := find(t, p, "account:visa"), find(t, p, "goal:trip")
	if !visa.Highest || visa.Kind != Debt || visa.Does != Transfer || *visa.Lacks != usd(30000) || visa.Rate.Cmp(*rate(t, 22)) != 0 || visa.Gets != nil {
		t.Errorf("visa is %+v", visa)
	}
	if goal.Does != SetAside || *goal.Lacks != usd(74100) || !goal.Day.Equal(on(6, 30)) || goal.Monthly == nil || goal.Rate != nil {
		t.Errorf("trip is %+v", goal)
	}
	same(t, "goal's lines", goal.Lines, []Line{{ByInterest, 0, 10}, {BySafe, 80, 10}, {ByAccess, 60, 10}, {ByDebt, 0, 10}, {ByGoal, 25, 10}})
	if o := p.Opening; o.Case != CaseNext || o.First.ID != "account:visa" || o.Second.ID != "account:loan" || o.More != 0 {
		t.Errorf("opening %+v", o)
	}
	if p.Amount != nil || p.Compare != nil || p.Close != nil || p.CanShare || !p.CanEdit || !p.Today.Equal(on(3, 18)) || p.Step != nil {
		t.Errorf("without an amount: %+v", p)
	}
}

// Rates above 15% used to be all the same, and what a savings account pays was not looked at (#569).
func TestAHigherRateAlwaysComesFirst(t *testing.T) {
	h := household(t, []domain.Account{holds("checking", domain.TypeChecking, usd(500000)), owes("a", usd(-30000), 29.9), owes("b", usd(-30000), 30),
		holds("c", domain.TypeSavings, usd(0), func(a *domain.Account) { a.ExpectedReturnAPR = 5 }), holds("d", domain.TypeSavings, usd(0), earns(5.01), func(a *domain.Account) { a.ExpectedReturnAPR = 1 })})
	h.rule(t, func(*Rules) {})
	same(t, "order", order(h.plan(t, Ask{})), []string{"account:b", "account:a", "account:d", "account:c"})
}

// A place never gets more than it needs, and the cents and what a full place leaves go to the others
// (#568).
func TestNothingIsLeftWhileSomebodyCanTakeIt(t *testing.T) {
	trip := wish("trip", usd(5000))
	h := household(t, []domain.Account{holds("checking", domain.TypeChecking, usd(500000)), holds("jar", domain.TypeChecking, usd(0)), owes("visa", usd(-2000), 20), owes("paid", usd(0), 25)}, trip)
	h.rule(t, func(*Rules) {})
	p := h.plan(t, Ask{Amount: some(10001)})
	visa, goal := find(t, p, "account:visa"), find(t, p, "goal:trip")
	if visa.Gets.Amount != 2000 || visa.Full != PaysOff || goal.Gets.Amount != 3295 || goal.Full != "" || p.Rest.Amount != 0 {
		t.Errorf("got %v, rest %v", parts(p), p.Rest)
	}
	if o := p.Opening; o.Case != CaseMany || o.First.ID != "account:visa" || o.More != 2 {
		t.Errorf("opening %+v", o)
	}
	if len(p.LeftOut) != 0 {
		t.Errorf("a debt that is paid off is mentioned: %+v", p.LeftOut)
	}

	_, err := h.LeaveOut(t.Context(), "account:jar", true)
	ok(t, err)
	p = h.plan(t, Ask{Amount: some(10001)})
	if p.Rest.Amount != 3001 || find(t, p, "goal:trip").Full != Reaches || p.Opening.Case != CaseTwo {
		t.Errorf("both are full: %v, rest %v", parts(p), p.Rest)
	}
	same(t, "left out", p.LeftOut, []LeftOut{{ID: "account:jar", RecordID: "jar", Name: "The jar", Kind: Cash, Why: Chosen}})

	h.rule(t, func(r *Rules) { r.Most, r.Split = some(1500), Order })
	p = h.plan(t, Ask{Amount: some(2000)})
	visa, goal = find(t, p, "account:visa"), find(t, p, "goal:trip")
	if visa.Gets.Amount != 1500 || visa.Full != AtTheMost || goal.Gets.Amount != 500 || goal.Most.Amount != 1500 {
		t.Errorf("one after the other: %+v and %+v", visa, goal)
	}
}

func TestAPersonsAmountsComeFirst(t *testing.T) {
	h := household(t, []domain.Account{holds("checking", domain.TypeChecking, usd(500000)), owes("visa", usd(-2000), 20)}, wish("trip", usd(5000)))
	h.rule(t, func(*Rules) {})
	p := h.plan(t, Ask{Amount: some(4000), Fixed: map[string]money.Money{"goal:trip": usd(3000), "account:visa": usd(0)}})
	same(t, "parts", parts(p), map[string]int64{"goal:trip": 3000, "account:visa": 0})
	if !find(t, p, "goal:trip").Fixed || !p.CanShare || p.Rest != usd(1000) {
		t.Errorf("got %+v", p.Places)
	}
	p = h.plan(t, Ask{Amount: some(4000), Fixed: map[string]money.Money{"goal:trip": usd(3000), "account:visa": usd(1500)}})
	if p.Over == nil || *p.Over != usd(500) || p.CanShare || !p.Rest.IsZero() {
		t.Errorf("over %v, %v", p.Over, parts(p))
	}
	for name, fixed := range map[string]map[string]money.Money{
		"more than it needs": {"account:visa": usd(2001)}, "unknown": {"account:gone": usd(1)}, "below zero": {"account:visa": usd(-1)}, "euros": {"account:visa": money.New(1, "EUR")}} {
		if p := h.plan(t, Ask{Amount: some(4000), Fixed: fixed}); p.CanShare {
			t.Errorf("%s can be shared out: %v", name, parts(p))
		}
	}
}

func TestInterestOverAYear(t *testing.T) {
	h := household(t, []domain.Account{holds("checking", domain.TypeChecking, usd(500000)), owes("visa", usd(-10000), 22), holds("saver", domain.TypeSavings, usd(0), earns(4)),
		holds("other", domain.TypeSavings, usd(0), earns(3.5))})
	h.rule(t, func(r *Rules) { r.Split = Order })
	p := h.plan(t, Ask{Amount: some(50000)})
	same(t, "parts", parts(p), map[string]int64{"account:visa": 10000, "account:saver": 40000, "account:other": 0})
	same(t, "what visa saves", *find(t, p, "account:visa").Yearly, usd(2200))
	same(t, "what the saver earns", *find(t, p, "account:saver").Yearly, usd(1600))
	if find(t, p, "account:other").Yearly != nil {
		t.Error("nothing earns nothing")
	}
	same(t, "compare", p.Compare, []Yearly{{"account:visa", "The visa", some(2200)}, {"account:saver", "The saver", some(2000)},
		{"account:other", "The other", some(1800)}})
	// 22.00 and 20.00 are 2.00 apart.
	if p.Close == nil || *p.Close != usd(200) {
		t.Errorf("close %v", p.Close)
	}
	if p := h.plan(t, Ask{Amount: some(100)}); find(t, p, "account:visa").Yearly != nil {
		t.Error("22 cents are named")
	}
	_, err := h.LeaveOut(t.Context(), "account:visa", true)
	ok(t, err)
	if p := h.plan(t, Ask{Amount: some(300000)}); p.Close != nil {
		t.Errorf("15.00 apart is not close: %v", p.Close)
	}
}

func TestWhatIsLeftOutAndWhy(t *testing.T) {
	never := owes("never", usd(-500), 5)
	never.InterestRateAPR = nil
	yen := wish("yen", money.New(9000, "JPY"))
	done := wish("done", usd(100))
	done.CurrentAmount = usd(100)
	paused := wish("paused", usd(100))
	paused.PausedUntil = on(5, 1)
	mixed := wish("mixed", usd(100))
	mixed.Allocations = []domain.GoalAllocation{{AccountID: "checking", Amount: money.New(5, "JPY")}}
	old := holds("old", domain.TypeSavings, usd(100))
	old.Archived = true
	power := owes("power", usd(-100), 5)
	power.Type = domain.TypeUtilities
	h := household(t, []domain.Account{holds("checking", domain.TypeChecking, usd(500000)), never, owes("free", usd(-500), 0),
		holds("cd", domain.TypeSavings, usd(100), func(a *domain.Account) { a.LockUntil = on(9, 1) }), holds("tokyo", domain.TypeChecking, money.New(100, "JPY")),
		holds("house", domain.TypeProperty, usd(100)), holds("jar", domain.TypeChecking, usd(0)), old, power}, yen, done, paused, mixed)
	h.Fixture.Unreadable("the household has records in yen without a rate")
	h.rule(t, func(*Rules) {})
	p := h.plan(t, Ask{})
	same(t, "places", order(p), []string{"account:jar"})
	want := []LeftOut{
		{ID: "account:cd", RecordID: "cd", Name: "The cd", Kind: Cash, Why: Locked, Until: on(8, 31)},
		{ID: "account:free", RecordID: "free", Name: "The free", Kind: Debt, Why: InterestFree},
		{ID: "goal:mixed", RecordID: "mixed", Name: "The mixed", Kind: Goal, Why: NoRate, Currency: "JPY"},
		{ID: "account:never", RecordID: "never", Name: "The never", Kind: Debt, Why: NoInterest},
		{ID: "account:tokyo", RecordID: "tokyo", Name: "The tokyo", Kind: Cash, Why: NoRate, Currency: "JPY"},
		{ID: "goal:yen", RecordID: "yen", Name: "The yen", Kind: Goal, Why: NoRate, Currency: "JPY"}}
	same(t, "left out", p.LeftOut, want)
	same(t, "currencies", p.Opening.Missing, []string{"JPY"})

	_, err := h.LeaveOut(t.Context(), "account:jar", true)
	ok(t, err)
	if o := h.plan(t, Ask{}).Opening; o.Case != CaseLeftOut || o.First != nil {
		t.Errorf("all are left out: %+v", o)
	}
	_, err = h.LeaveOut(t.Context(), "account:jar", false)
	ok(t, err)
	same(t, "it is back", order(h.plan(t, Ask{})), []string{"account:jar"})

	empty := household(t, nil)
	if p := empty.plan(t, Ask{Amount: some(100)}); p.Opening.Case != CaseEmpty || p.Source != nil || p.Amount != nil {
		t.Errorf("nothing at all: %+v", p)
	}
	full := household(t, []domain.Account{holds("checking", domain.TypeChecking, usd(500000))})
	full.rule(t, func(*Rules) {})
	if p := full.plan(t, Ask{Amount: some(100)}); p.Opening.Case != CaseEmpty || p.Rest != usd(100) || p.CanShare || p.Concern != nil {
		t.Errorf("there is only the source: %+v", p)
	}
	kerneltest.Seed(t, full.Fixture, kernel.Accounts, owes("visa", usd(-100), 5))
	p = full.plan(t, Ask{Amount: some(200), Fixed: map[string]money.Money{"account:visa": usd(0)}})
	if p.Opening.Case != CaseNone || p.CanShare {
		t.Errorf("nobody gets anything: %+v", p.Opening)
	}
	if o := full.plan(t, Ask{Amount: some(200)}).Opening; o.Case != CaseOne || o.First.ID != "account:visa" || o.Second != nil {
		t.Errorf("one: %+v", o)
	}
}

func TestOpeningMissingIncludesGoalNeedsWithoutRate(t *testing.T) {
	unrated := wish("tokyo", money.New(5000, "JPY"))
	unrated.Allocations = []domain.GoalAllocation{{AccountID: "checking", Amount: money.New(100, "CHF")}}
	h := household(t, []domain.Account{holds("checking", domain.TypeChecking, usd(500000))}, unrated)
	h.Fixture.Unreadable("goal in unrated JPY and CHF")
	h.rule(t, func(*Rules) {})
	p := h.plan(t, Ask{})
	same(t, "missing currencies", p.Opening.Missing, []string{"CHF", "JPY"})
}

func TestOnlyWhatAMemberSees(t *testing.T) {
	trip := wish("trip", usd(100))
	trip.OwnerID, trip.Scope = "ben", domain.ScopeIndividual
	h := household(t, []domain.Account{holds("anns", domain.TypeChecking, usd(500), owned("ann")), holds("bens", domain.TypeChecking, usd(900), owned("ben")), holds("ours", domain.TypeSavings, usd(100))}, trip)
	kerneltest.Seed(t, h.Fixture, kernel.Members, domain.Member{ID: "ben", Name: "Ben"}, domain.Member{ID: "ann", Name: "Ann"})
	h.rule(t, func(*Rules) {})
	names := func(member string) (out []string) {
		all, err := h.Sources(t.Context(), member)
		ok(t, err)
		for _, s := range all {
			out = append(out, s.AccountID)
		}
		return out
	}
	same(t, "all", names(""), []string{"bens", "anns", "ours"})
	same(t, "ann's", names("ann"), []string{"anns", "ours"})
	p := h.plan(t, Ask{MemberID: "ann", FromAccountID: "bens"})
	if p.Source.AccountID != "anns" || len(p.Places) != 1 {
		t.Errorf("ann sees %v from %v", order(p), p.Source)
	}
	same(t, "members", p.Members, []Choice{{"ann", "Ann"}, {"ben", "Ben"}})
	if p := h.plan(t, Ask{FromAccountID: "ours"}); p.Source.AccountID != "ours" || p.Source.Free != usd(100) {
		t.Errorf("from %v", p.Source)
	}
}

// Money in another currency used to be written down with the number of the first one (#566).
func TestPlacesInOtherCurrencies(t *testing.T) {
	h := household(t, []domain.Account{holds("checking", domain.TypeChecking, usd(500000)), owes("karte", money.New(-333, "EUR"), 20)}, wish("reise", money.New(1000, "EUR")))
	h.rule(t, func(*Rules) {})
	p := h.plan(t, Ask{Amount: some(2000)})
	card, goal := find(t, p, "account:karte"), find(t, p, "goal:reise")
	if *card.Gets != usd(666) || *card.Arrives != money.New(333, "EUR") || card.Full != PaysOff || *goal.Gets != usd(1334) || *goal.Arrives != money.New(667, "EUR") {
		t.Errorf("got %v and %v, %v and %v", card.Gets, card.Arrives, goal.Gets, goal.Arrives)
	}
	kerneltest.Seed(t, h.Fixture, kernel.Accounts, holds("konto", domain.TypeChecking, money.New(900000, "EUR")))
	amount := money.New(400, "EUR")
	p = h.plan(t, Ask{Amount: &amount})
	if p.Source.AccountID != "konto" || p.Rest.Currency != "EUR" || *find(t, p, "account:karte").Gets != money.New(114, "EUR") && p.Rest.Amount != 0 {
		t.Errorf("from euros: %v, rest %v", parts(p), p.Rest)
	}
	if p := h.plan(t, Ask{Amount: some(400)}); p.Amount != nil {
		t.Error("dollars were taken from a euro account")
	}
}

func TestEnoughReachesWhatIsLacking(t *testing.T) {
	h := household(t, nil)
	do(t, h.Fixture, func(tx *kernel.Tx) error {
		return kernel.PutSettings(tx, settings.Settings{BaseCurrency: "USD", FXRates: currency.Quotes(map[string]float64{"EUR": 1.087, "JPY": 0.0067, "KWD": 3.25})})
	})
	_, err := query(t.Context(), h.service, func(b *book) (int, error) {
		for _, from := range []string{"USD", "EUR", "JPY", "KWD"} {
			for _, to := range []string{"USD", "EUR", "JPY", "KWD"} {
				for _, lacks := range []int64{1, 2, 7, 99, 100, 101, 12345, 9999999} {
					need := money.New(lacks, from)
					got, err := b.enough(need, to)
					ok(t, err)
					there, err := b.Rates.Convert(money.New(got, to), from)
					ok(t, err)
					less, err := b.Rates.Convert(money.New(got-1, to), from)
					ok(t, err)
					about, err := b.Rates.Convert(need, to)
					ok(t, err)
					if there.Amount < lacks || got != about.Amount && less.Amount >= lacks {
						t.Errorf("%v in %s is %d, which comes to %v", need, to, got, there)
					}
				}
			}
		}
		return 0, nil
	})
	ok(t, err)
}

func TestTheStepOfFixMyFinancesComesFirst(t *testing.T) {
	small, large := owes("small", usd(-1000), 8), owes("large", usd(-5000), 24)
	h := household(t, []domain.Account{holds("checking", domain.TypeChecking, usd(500000)), holds("saver", domain.TypeSavings, usd(0), earns(30)), small, large}, wish("trip", usd(5000)))
	p := h.plan(t, Ask{Amount: some(7000)})
	same(t, "step", p.Step, &Step{Kind: "debt", OpenQuestion: "deductibles"})
	same(t, "rules", p.Rules.MixID, MixPlan)
	same(t, "the dearest debt first, then the other", order(p)[:2], []string{"account:large", "account:small"})
	got := parts(p)
	if got["account:large"] != 5000 || got["account:small"] != 1000 || got["account:saver"] == 0 || got["goal:trip"] == 0 {
		t.Errorf("the plan first, then all by their scores: %v", got)
	}
	if !p.Places[0].InPlan || !p.Places[1].InPlan || p.Places[2].InPlan || p.Places[2].Score < p.Places[0].Score-60 {
		t.Errorf("in the plan: %+v", p.Places)
	}

	// Without debts the reserve is next, but nobody has said whether a pension comes before it.
	calm := household(t, []domain.Account{holds("checking", domain.TypeChecking, usd(500000)), holds("saver", domain.TypeSavings, usd(0), earns(3))}, wish("trip", usd(5000)))
	p = calm.plan(t, Ask{})
	if p.Step == nil || p.Step.Kind == "debt" || slices.ContainsFunc(p.Places, func(place Place) bool { return place.InPlan }) != !p.Step.Ask {
		t.Errorf("step %+v, places %+v", p.Step, p.Places)
	}
}

func TestAnOverdrawnAccountGetsWhatItLacksFirst(t *testing.T) {
	h := household(t, []domain.Account{holds("checking", domain.TypeChecking, usd(500000)), holds("low", domain.TypeChecking, usd(-700)), owes("visa", usd(-5000), 24)})
	p := h.plan(t, Ask{Amount: some(2000)})
	if low := find(t, p, "account:low"); low.Gets.Amount != 700 || !low.InPlan || low.Most != nil || find(t, p, "account:visa").Gets.Amount != 1300 {
		t.Errorf("got %v", parts(p))
	}
}

// What a decision already sends to an overdrawn account is not shared out a second time, and what only brings the
// account back to zero earns nothing there.
func TestAnOverdraftIsCoveredOnce(t *testing.T) {
	h := household(t, []domain.Account{holds("saver", domain.TypeSavings, usd(500000)), holds("low", domain.TypeChecking, usd(-70000), earns(10)), owes("visa", usd(-500000), 24)})
	ask := Ask{Amount: some(200000)}
	p := h.plan(t, ask)
	low := find(t, p, "account:low")
	same(t, "the parts", parts(p), map[string]int64{"account:low": 70000, "account:visa": 130000})
	same(t, "what the account lacks", low.Overdrawn, some(70000))
	same(t, "what covering it earns", low.Yearly, (*money.Money)(nil))
	for _, line := range p.Compare {
		if line.PlaceID == low.ID && *line.Amount != usd(13000) {
			t.Errorf("all of $2,000 there earns %v a year, want 10%% of the $1,300 above zero", line.Amount)
		}
	}
	same(t, "a year of $1,000 there", find(t, h.plan(t, Ask{Amount: some(200000), Fixed: map[string]money.Money{low.ID: usd(100000)}}), low.ID).Yearly, some(3000))

	_, err := h.Share(t.Context(), Share{ID: "one", Ask: ask, Stamp: p.Stamp})
	ok(t, err)
	p = h.plan(t, ask)
	same(t, "the parts while the transfer waits", parts(p), map[string]int64{"account:low": 0, "account:visa": 200000})
	if low := find(t, p, "account:low"); low.Overdrawn != nil || low.InPlan {
		t.Errorf("the account still lacks %v, in plan %v", low.Overdrawn, low.InPlan)
	}
}

func TestSavingForAReserveStaysInCash(t *testing.T) {
	h := household(t, []domain.Account{holds("checking", domain.TypeChecking, usd(30000)), holds("saver", domain.TypeSavings, usd(0), earns(4))}, wish("trip", usd(5000)))
	do(t, h.Fixture, func(tx *kernel.Tx) error {
		return kernel.SetValue(tx, kernel.Values, fixstep.PlanKey, string(fixstep.BabySteps))
	})
	p := h.plan(t, Ask{Amount: some(10000)})
	same(t, "step", p.Step, &Step{Kind: string(fixstep.Starter)})
	same(t, "order", order(p), []string{"account:saver", "goal:trip"})
	same(t, "all of it", parts(p), map[string]int64{"account:saver": 10000, "goal:trip": 0})
	fund := wish("fund", usd(4000))
	fund.EssentialBasisMinor = 100
	kerneltest.Seed(t, h.Fixture, kernel.Goals, fund)
	p = h.plan(t, Ask{Amount: some(10000)})
	same(t, "the emergency fund first", parts(p), map[string]int64{"goal:fund": 4000, "account:saver": 6000, "goal:trip": 0})
}

// Money that stays in the account it is in went nowhere, so the source is a place only when it earns
// something there, or when the step of Fix my finances is a reserve and nothing else can hold it.
func TestTheSourceIsAPlaceOnlyWhenStayingDoesSomething(t *testing.T) {
	trip := wish("trip", usd(5000))
	idle, earning := holds("checking", domain.TypeChecking, usd(30000)), holds("checking", domain.TypeChecking, usd(30000), earns(4))
	h := household(t, []domain.Account{idle}, trip)
	h.rule(t, func(*Rules) {})
	p := h.plan(t, Ask{Amount: some(8000), Fixed: map[string]money.Money{"account:checking": usd(3000)}})
	same(t, "all goes to the goal, and an amount for the source counts for nothing", parts(p), map[string]int64{"goal:trip": 5000})
	if p.Rest != usd(3000) || !p.CanShare || len(p.LeftOut) != 0 {
		t.Errorf("rest %v, can share %v, left out %+v", p.Rest, p.CanShare, p.LeftOut)
	}

	h = household(t, []domain.Account{earning}, trip)
	h.rule(t, func(*Rules) {})
	if p = h.plan(t, Ask{Amount: some(8000)}); find(t, p, "account:checking").Does != Stay || parts(p)["account:checking"] < 3000 || !p.Rest.IsZero() {
		t.Errorf("it earns interest: %v, rest %v", parts(p), p.Rest)
	}

	h = household(t, []domain.Account{idle}, trip)
	do(t, h.Fixture, func(tx *kernel.Tx) error {
		return kernel.SetValue(tx, kernel.Values, fixstep.PlanKey, string(fixstep.BabySteps))
	})
	p = h.plan(t, Ask{Amount: some(10000)})
	same(t, "step", p.Step, &Step{Kind: string(fixstep.Starter)})
	same(t, "the reserve stays where it is", parts(p), map[string]int64{"account:checking": 10000, "goal:trip": 0})
}

// A current account names a token rate, so interest alone does not make the source a place: it has to come
// first by the rules of the household. Otherwise it takes a part that the debts and goals should get.
func TestTheSourceIsAPlaceOnlyWhenItComesFirst(t *testing.T) {
	token := holds("checking", domain.TypeChecking, usd(30000), earns(0.1))
	for _, split := range []Split{Each, Order} {
		h := household(t, []domain.Account{token, owes("visa", usd(-5000), 24)}, wish("trip", usd(1000)))
		h.rule(t, func(r *Rules) { r.MixID, r.Split = MixBalanced, split })
		p := h.plan(t, Ask{Amount: some(8000)})
		same(t, string(split)+": the debt and the goal get all they can take", parts(p), map[string]int64{"account:visa": 5000, "goal:trip": 1000})
		if p.Rest != usd(2000) || len(p.LeftOut) != 0 {
			t.Errorf("%s: rest %v, left out %+v", split, p.Rest, p.LeftOut)
		}
	}

	// Another account earns more, so the source does not lead; when it earns the most, the money stays.
	better := holds("other", domain.TypeSavings, usd(0), earns(4))
	h := household(t, []domain.Account{token, better})
	h.rule(t, func(r *Rules) { r.MixID, r.Split = MixBalanced, Each })
	same(t, "the better account gets it", parts(h.plan(t, Ask{Amount: some(8000)})), map[string]int64{"account:other": 8000})

	// Two accounts that are just as good: whichever the money is in keeps it, whatever they are called.
	h = household(t, []domain.Account{holds("a", domain.TypeSavings, usd(9000), earns(4)), holds("b", domain.TypeSavings, usd(9000), earns(4))})
	h.rule(t, func(r *Rules) { r.MixID, r.Split = MixBalanced, Order })
	for from, other := range map[string]string{"a": "b", "b": "a"} {
		p := h.plan(t, Ask{FromAccountID: from, Amount: some(8000)})
		same(t, "money in "+from, parts(p), map[string]int64{"account:" + from: 8000, "account:" + other: 0})
	}
}

// An overdrawn account comes first in the step, and what is left stays where the rules want it most.
func TestTheSourceStillLeadsAfterAStep(t *testing.T) {
	h := household(t, []domain.Account{holds("saver", domain.TypeSavings, usd(500000), earns(30)), holds("low", domain.TypeChecking, usd(-700))})
	h.rule(t, func(r *Rules) { r.MixID, r.Split = MixPlan, Order })
	p := h.plan(t, Ask{FromAccountID: "saver", Amount: some(2000)})
	if low := find(t, p, "account:low"); !low.InPlan || low.Gets.Amount != 700 {
		t.Errorf("got %v", parts(p))
	}
	if saver := find(t, p, "account:saver"); saver.Does != Stay || saver.Gets.Amount != 1300 {
		t.Errorf("got %v", parts(p))
	}
}

func TestUseAvailableMatchesTwoCallPlan(t *testing.T) {
	h := household(t, []domain.Account{
		holds("checking", domain.TypeChecking, usd(500000)),
		holds("eur", domain.TypeSavings, money.New(20000, "EUR")),
		owes("visa", usd(-100000), 22),
	}, wish("trip", usd(80000)))
	sources, err := h.Sources(t.Context(), "")
	ok(t, err)

	first := h.plan(t, Ask{})
	same(t, "sources on plan", first.Sources, sources)
	want := h.plan(t, Ask{Amount: &first.Available})
	got := h.plan(t, Ask{UseAvailable: true})
	same(t, "UseAvailable matches two calls", got, want)

	// When Amount is explicitly provided, UseAvailable does not replace it.
	explicit := h.plan(t, Ask{Amount: some(5000), UseAvailable: true})
	same(t, "explicit amount wins", explicit, h.plan(t, Ask{Amount: some(5000)}))

	// When nothing is available (empty household), UseAvailable leaves Amount nil.
	empty := household(t, nil)
	if p := empty.plan(t, Ask{UseAvailable: true}); p.Amount != nil || len(p.Sources) != 0 {
		t.Errorf("empty UseAvailable: %+v", p)
	}
}
