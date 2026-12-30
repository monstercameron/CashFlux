// SPDX-License-Identifier: MIT

package budgets_test

import (
	"fmt"
	"math/rand/v2"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

// handedOn holds the end of a month against the page of that month and against the income of the next one, and returns
// what the month hands on. Left is what Budgets says is left, with a minus when it says that more is gone.
func handedOn(t *testing.T, api budgets.API, month time.Month) (left int64, closing budgets.Closing) {
	t.Helper()
	p, next := page(t, api, monthView(month, "")), page(t, api, monthView(month+1, ""))
	closing, err := api.Closing(t.Context(), date(month, 1), "")
	if err != nil {
		t.Fatal(err)
	}
	switch {
	case p.Pool != nil:
		left = closing.Left.Amount.Amount // With one amount for everything no page shows the budgets.
	case p.Whole != nil:
		left = p.Whole.LeftAfterTransfer().Amount
	case p.Opening.Case == budgets.PastOver:
		left = -p.Opening.Amount.Amount.Amount
	default:
		left = p.Opening.Amount.Amount.Amount
	}
	if closing.Left.Amount != usd(max(left, 0)) {
		t.Errorf("%v: Budgets says %d is left, finishing it %v", month, left, closing.Left.Amount)
	}
	if closing.Goes.Amount != next.CarriedIn.Amount {
		t.Errorf("%v hands on %v, and the next month counts %v", month, closing.Goes.Amount, next.CarriedIn.Amount)
	}
	if p.Pool == nil && left >= 0 && closing.Stays.Amount.Amount+closing.Goes.Amount.Amount+closing.Added.Amount.Amount != left && closing.Stays.Amount.Amount+closing.Added.Amount.Amount <= left {
		t.Errorf("%v: %d is left, but %v stays, %v goes, and %v came from nowhere", month, left, closing.Stays.Amount, closing.Goes.Amount, closing.Added.Amount)
	}
	return left, closing
}

// What one budget spent too much is gone for the others: finishing a month said and handed on $335.84 where Budgets
// said $295.84, and after the $40 was covered it was $295.84 all the same.
func TestAMonthHandsOnWhatBudgetsSaysIsLeft(t *testing.T) {
	f, api := small(t, limit("housing", 150000), limit("shopping", 6000))
	savePrefs(t, f, `{"budgetIncomeMode":"fixed","monthlyIncomeMinor":300000,"budgetRolloverLeftover":true}`)
	if _, err := api.SetMethod(t.Context(), budgets.ZeroBased); err != nil {
		t.Fatal(err)
	}
	kerneltest.Seed(t, f, kernel.Transactions, spend("1", "housing", date(3, 2), 116416), spend("2", "shopping", date(3, 3), 10000))
	left, closing := handedOn(t, api, time.March)
	if left != 29584 || closing.Goes.Amount != usd(29584) || closing.OverTotal.Amount != usd(4000) {
		t.Errorf("before the cover %d is left, %v goes, %v is over", left, closing.Goes.Amount, closing.OverTotal.Amount)
	}
	if _, err := api.Cover(t.Context(), budgets.Cover{Day: date(3, 18), Moves: []budgets.Move{{ToID: "shopping", Stamp: stamps(t, api)["shopping"], From: map[string]money.Money{"housing": usd(4000)}}}}); err != nil {
		t.Fatal(err)
	}
	if left, closing = handedOn(t, api, time.March); left != 29584 || closing.Goes.Amount != usd(29584) || len(closing.Over) != 0 {
		t.Errorf("after the cover %d is left, and %v goes", left, closing.Goes.Amount)
	}
}

// A purchase that two budgets track is gone once, also when they are in two currencies. Finishing the month took it off
// both and handed on $318.38 where Budgets said $408.76.
func TestAMonthHandsOnAPurchaseOfTwoBudgetsOnce(t *testing.T) {
	f, api := small(t, limit("groceries", 40000))
	setRate(t, f, "KWD", 3.25)
	savePrefs(t, f, `{"budgetIncomeMode":"fixed","monthlyIncomeMinor":300000,"budgetRolloverLeftover":true}`)
	kerneltest.Seed(t, f, kernel.Budgets, domain.Budget{ID: "dinars", Name: "Groceries", CategoryID: "groceries", OwnerID: budgets.Shared, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: money.New(30500, "KWD")})
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "dinars", Name: "Dinars", Currency: "KWD"})
	for _, month := range []time.Month{time.February, time.March} {
		abroad := spend(fmt.Sprint("kwd", month), "groceries", date(month, 4), 0)
		abroad.AccountID, abroad.Amount = "dinars", money.New(-12345, "KWD")
		kerneltest.Seed(t, f, kernel.Transactions, spend(fmt.Sprint("usd", month), "groceries", date(month, 3), 5025), abroad)
		if left, closing := handedOn(t, api, month); left != 40876 || closing.Goes.Amount != usd(40876) {
			t.Errorf("%v: %d is left, and %v goes", month, left, closing.Goes.Amount)
		}
	}
}

// A week, a quarter and a year hand on what they left once, in the month after the one in which they ended. What a week
// was over is taken off the others.
func TestAPeriodHandsOnOnceWhenItHasEnded(t *testing.T) {
	for _, tt := range []struct {
		period domain.Period
		amount int64
		spent  time.Time
		cost   int64
		want   map[time.Month]int64
	}{
		{domain.PeriodWeekly, 2500, date(2, 10), 8900, map[time.Month]int64{2: 1100, 3: 10000}}, // Four weeks end in February, and four in March.
		{domain.PeriodQuarterly, 60000, date(2, 15), 40000, map[time.Month]int64{2: 0, 3: 20000, 4: 0}},
		{domain.PeriodYearly, 120000, date(2, 15), 20000, map[time.Month]int64{1: 0, 2: 0, 3: 0, 12: 100000}},
	} {
		b := limit("food", tt.amount)
		b.Period = tt.period
		f, api := small(t, b)
		savePrefs(t, f, `{"budgetIncomeMode":"fixed","monthlyIncomeMinor":300000,"budgetRolloverLeftover":true}`)
		kerneltest.Seed(t, f, kernel.Transactions, spend("1", "food", tt.spent, tt.cost))
		for month, want := range tt.want {
			closing, err := api.Closing(t.Context(), date(month, 1), "")
			if next := page(t, api, monthView(month+1, "")); err != nil || closing.Goes.Amount != usd(want) || next.CarriedIn.Amount != usd(want) {
				t.Errorf("%s, %v: %v goes, the next month counts %v, want %d (%v)", tt.period, month, closing.Goes.Amount, next.CarriedIn.Amount, want, err)
			}
		}
	}
}

// A budget whose purchases have no exchange rate leaves nobody knows what, and both sides name the currency.
func TestAMonthNamesTheCurrencyThatKeepsItFromHandingOn(t *testing.T) {
	f, api := small(t, limit("food", 10000), limit("fun", 5000))
	savePrefs(t, f, `{"budgetIncomeMode":"fixed","monthlyIncomeMinor":300000,"budgetRolloverLeftover":true}`)
	abroad := spend("1", "fun", date(2, 3), 0)
	abroad.Amount = money.New(-100, "PLN")
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "zloty", Name: "Zloty", Currency: "PLN"})
	abroad.AccountID = "zloty"
	kerneltest.Seed(t, f, kernel.Transactions, abroad)
	_, closing := handedOn(t, api, time.February)
	if next := page(t, api, monthView(time.March, "")); !slices.Equal(closing.Goes.Missing, []string{"PLN"}) || !slices.Equal(next.CarriedIn.Missing, []string{"PLN"}) || closing.Goes.Amount != usd(10000) {
		t.Errorf("February hands on %+v, March counts %+v", closing.Goes, next.CarriedIn)
	}
}

// What was moved to a goal is not more than the month hands on: a budget that the rule leaves out was over.
func TestALeftoverForAGoalIsNotMoreThanTheMonthHasLeft(t *testing.T) {
	f, api := withLeftover(t, 100000)
	kerneltest.Seed(t, f, kernel.Transactions, spend("much", "dining", date(time.February, 20), 65000))
	closing, err := api.Closing(t.Context(), date(time.February, 1), "")
	if err != nil {
		t.Fatal(err)
	}
	if now := leftover(t, api, ""); now.Found != closing.Goes.Amount || now.Found != usd(4900) {
		t.Errorf("%v can go to the goal, and the month has %v left", now.Found, closing.Goes.Amount)
	}
	kerneltest.Seed(t, f, kernel.Transactions, spend("more", "dining", date(time.February, 21), 5000))
	if now := leftover(t, api, ""); now.Due || !now.Found.IsZero() {
		t.Errorf("nothing is left, but %v can go to the goal", now.Found)
	}
}

// What Budgets says is left is what finishing the month hands on and what the next month counts, for all kinds of
// budgets, with and without carrying over, with money that moves, and in two currencies. Undo of each step gives the
// answers back.
func TestRandomMonthsHandOnWhatBudgetsSays(t *testing.T) {
	methods := []budgets.Method{budgets.Simple, budgets.ZeroBased, budgets.Envelope, budgets.Flex}
	seen := map[string]int{}
	for seed := range uint64(120) {
		h := newHandOnHome(t, seed, methods[seed%4])
		h.check("the start")
		for range 5 {
			before := h.f.Store.Dump()
			receipt, what := h.step()
			if what == "" {
				continue
			}
			seen[what]++
			h.check(what)
			if h.roll.IntN(3) == 0 && receipt.Changed() {
				if _, err := h.f.Undo(t.Context(), receipt); err != nil {
					t.Fatalf("seed %d, undo of %s: %v", seed, what, err)
				}
				if !reflect.DeepEqual(h.f.Store.Dump(), before) {
					t.Fatalf("seed %d: undo of %s left something behind", seed, what)
				}
				seen["undo"]++
			}
		}
		for _, month := range []time.Month{time.February, time.March} {
			left, closing := handedOn(t, api(h), month)
			switch {
			case left < 0:
				seen["nothing is left"]++
			case len(closing.Over) > 0:
				seen["one is over, others have some left"]++
			}
			if closing.Added.Amount.IsPositive() {
				seen["money from nowhere"]++
			}
			if !closing.Stays.Amount.IsZero() && !closing.Goes.Amount.IsZero() {
				seen["some stays and some goes"]++
			}
		}
		if t.Failed() {
			t.Fatalf("seed %d", seed)
		}
	}
	for _, what := range []string{"spend", "raise", "cover", "goal", "undo", "nothing is left", "one is over, others have some left", "money from nowhere", "some stays and some goes"} {
		if seen[what] < 5 {
			t.Errorf("%q was seen %d times", what, seen[what])
		}
	}
}

func api(h *handOnHome) budgets.API { return h.api }

// handOnHome is a household with random budgets, some for the same category.
type handOnHome struct {
	t    *testing.T
	seed uint64
	roll *rand.Rand
	f    *kerneltest.Fixture
	api  budgets.API
	ids  []string
	next int
	// dear is how much a purchase costs at most.
	dear int64
	// carried are the budgets that keep what they have left, own the ones with a category for themselves.
	carried map[string]bool
}

func newHandOnHome(t *testing.T, seed uint64, method budgets.Method) *handOnHome {
	h := &handOnHome{t: t, seed: seed, dear: 9000 + 60000*int64(seed/4%3/2), roll: rand.New(rand.NewPCG(seed, 88)), carried: map[string]bool{}}
	h.f, h.api = small(t, limit("food", 10000+h.roll.Int64N(30000)), limit("fun", 5000+h.roll.Int64N(9000)), limit("rent", 20000))
	h.ids = []string{"food", "fun", "rent"}
	setRate(t, h.f, "KWD", 3.2517)
	savePrefs(t, h.f, `{"budgetIncomeMode":"fixed","monthlyIncomeMinor":300000,"budgetRolloverLeftover":true}`)
	kerneltest.Seed(t, h.f, kernel.Accounts, domain.Account{ID: "dinars", Name: "Dinars", Currency: "KWD"},
		domain.Account{ID: "savings", Name: "Savings", Type: domain.TypeSavings, Class: domain.ClassAsset, Currency: "USD", OpeningBalance: usd(900000)})
	kerneltest.Seed(t, h.f, kernel.Goals, domain.Goal{ID: "trip", Name: "Trip", AccountID: "savings", TargetAmount: usd(500000), CurrentAmount: usd(0)})
	for i := range h.roll.IntN(3) {
		id := fmt.Sprint("extra", i)
		b := domain.Budget{ID: id, Name: id, CategoryID: h.ids[h.roll.IntN(2)], OwnerID: budgets.Shared, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: usd(3000 + h.roll.Int64N(9000))}
		if h.roll.IntN(2) == 0 {
			b.Limit = money.New(30500+h.roll.Int64N(3000), "KWD")
		}
		kerneltest.Seed(t, h.f, kernel.Budgets, b)
		h.ids = append(h.ids, id)
	}
	for _, id := range h.ids {
		if h.roll.IntN(4) > 0 {
			continue
		}
		b := stored(t, h.f, id)
		b.Rollover, b.RolloverStart = true, date(time.February, 1)
		kerneltest.Seed(t, h.f, kernel.Budgets, b)
	}
	if _, err := h.api.SetMethod(t.Context(), method); err != nil {
		t.Fatal(err)
	}
	for range 6 {
		h.spend()
	}
	return h
}

func (h *handOnHome) day() time.Time {
	if h.roll.IntN(2) == 0 {
		return date(time.February, 1+h.roll.IntN(28))
	}
	return date(time.March, 1+h.roll.IntN(18))
}

func (h *handOnHome) spend() {
	h.next++
	txn := spend(fmt.Sprint("t", h.next), h.ids[h.roll.IntN(3)], h.day(), 1+h.roll.Int64N(h.dear))
	if h.roll.IntN(3) == 0 {
		txn.AccountID, txn.Amount = "dinars", money.New(-1-h.roll.Int64N(25000), "KWD")
	}
	kerneltest.Seed(h.t, h.f, kernel.Transactions, txn)
}

// step does one thing a person can do, and says which.
func (h *handOnHome) step() (kernel.Receipt, string) {
	id, day := h.ids[h.roll.IntN(len(h.ids))], h.day()
	switch h.roll.IntN(4) {
	case 0:
		h.spend()
		return kernel.Receipt{}, "spend"
	case 1:
		b := stored(h.t, h.f, id)
		receipt, err := h.api.Raise(h.t.Context(), budgets.Raise{ID: id, Stamp: stamps(h.t, h.api)[id], Day: day, Amount: money.New(100+h.roll.Int64N(5000), b.Limit.Currency)})
		if err == nil {
			return receipt, "raise"
		}
	case 2:
		from := h.ids[h.roll.IntN(len(h.ids))]
		if from == id {
			break
		}
		amount := money.New(1+h.roll.Int64N(2000), stored(h.t, h.f, id).Limit.Currency)
		receipt, err := h.api.Cover(h.t.Context(), budgets.Cover{Day: day, Moves: []budgets.Move{{ToID: id, Stamp: stamps(h.t, h.api)[id], From: map[string]money.Money{from: amount}}}})
		if err == nil {
			return receipt, "cover"
		}
	case 3:
		return h.goal()
	}
	return kernel.Receipt{}, ""
}

// goal gives what February left to a goal, which can only be when it is not added to the income of March. It is never
// more than February hands on.
func (h *handOnHome) goal() (kernel.Receipt, string) {
	savePrefs(h.t, h.f, `{"budgetIncomeMode":"fixed","monthlyIncomeMinor":300000}`)
	defer savePrefs(h.t, h.f, `{"budgetIncomeMode":"fixed","monthlyIncomeMinor":300000,"budgetRolloverLeftover":true}`)
	if _, err := h.api.SetLeftoverRule(h.t.Context(), budgets.LeftoverRule{On: true, GoalID: "trip", BudgetIDs: h.ids}); err != nil {
		h.t.Fatal(err)
	}
	closing, err := h.api.Closing(h.t.Context(), date(time.February, 1), "")
	if err != nil {
		h.t.Fatal(err)
	}
	now := leftover(h.t, h.api, "")
	if now.Found.Amount > closing.Goes.Amount.Amount {
		h.t.Errorf("seed %d: %v can go to the goal of %v that February hands on", h.seed, now.Found, closing.Goes.Amount)
	}
	if !now.Due {
		return kernel.Receipt{}, ""
	}
	if now.Found != closing.Goes.Amount {
		h.t.Errorf("seed %d: all budgets give %v to the goal, February hands on %v", h.seed, now.Found, closing.Goes.Amount)
	}
	before := h.f.Store.Dump()
	receipt, err := h.api.MoveLeftover(h.t.Context(), budgets.MoveLeftover{Month: now.Month, Amount: now.Amount})
	if err != nil {
		h.t.Fatal(err)
	}
	if _, err := h.f.Undo(h.t.Context(), receipt); err != nil || !reflect.DeepEqual(h.f.Store.Dump(), before) {
		h.t.Fatalf("seed %d: undo of the end of the month: %v", h.seed, err)
	}
	return kernel.Receipt{}, "goal"
}

// check holds both months against each other.
func (h *handOnHome) check(what string) {
	h.t.Helper()
	for _, month := range []time.Month{time.February, time.March} {
		handedOn(h.t, h.api, month)
	}
	if h.t.Failed() {
		h.t.Fatalf("seed %d after %s", h.seed, what)
	}
}
