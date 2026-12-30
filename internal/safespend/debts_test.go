// SPDX-License-Identifier: MIT

package safespend

import (
	"math"
	"math/rand/v2"
	"testing"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/goalplan"
	"github.com/monstercameron/CashFlux/internal/money"
)

// owingCar is the household with a car loan of $1,200, and a goal to pay it off by the end of June.
// That is $300 a month.
func owingCar(minimum int64) Household {
	h := household()
	h.Accounts = append(h.Accounts, domain.Account{ID: "car", Name: "Car loan", Type: domain.TypeLoan, Class: domain.ClassLiability, Currency: "USD",
		LiabilitySign: domain.LiabilityNegativeOwed, OpeningBalance: usd(-120000), DueDayOfMonth: 25, MinPayment: usd(minimum)})
	h.Goals = []domain.Goal{carGoal("payoff")}
	return h
}

func carGoal(id string) domain.Goal {
	goal := aim(id, 120000, march(18).AddDate(0, 3, 12))
	goal.AccountID, goal.CreatedAt = "car", march(1)
	return goal
}

// A payment to a debt is not asked for once as a bill, once as a transfer and once more for the goal
// that pays the same debt off (#734).
func TestAGoalForADebtAsksForThePaymentOnce(t *testing.T) {
	transfer := func(amount int64) []domain.Earmark {
		return []domain.Earmark{entry("e", "checking", "car", amount)}
	}
	other := carGoal("another")
	other.TargetDate = march(18).AddDate(0, 0, 30) // two months: $600
	paid := []domain.Transaction{{ID: "p", AccountID: "car", Date: march(10), Amount: usd(30000)}, {ID: "q", AccountID: "checking", Date: march(10), Amount: usd(-30000)}}
	for name, c := range map[string]struct {
		change              func(*Household)
		minimum             int64
		bills, goals, waits int64
	}{
		"no bill":                       {nil, 0, 0, 30000, 0},
		"the bill pays some of it":      {nil, 20000, 20000, 10000, 0},
		"the bill pays all of it":       {nil, 45000, 45000, 0, 0},
		"a transfer was decided on":     {func(h *Household) { h.Earmarks = transfer(25000) }, 0, 0, 5000, 25000},
		"two goals for the same debt":   {func(h *Household) { h.Goals = append(h.Goals, other) }, 0, 0, 60000, 0},
		"the payment was made":          {func(h *Household) { h.Transactions = paid }, 0, 0, 0, 0},
		"a goal that was put away":      {func(h *Household) { h.Goals[0].Archived = true }, 0, 0, 0, 0},
		"it is the goal of nobody here": {func(h *Household) { h.Asks = func(domain.Goal) bool { return false } }, 0, 0, 0, 0},
	} {
		h := owingCar(c.minimum)
		if c.change != nil {
			c.change(&h)
		}
		a := answer(t, h)
		if a.Bills+a.Late != c.bills || a.Goals != c.goals || a.Planned != c.waits || a.Aside != 0 {
			t.Errorf("%s: bills %d, goals %d, transfers %d; want %d, %d, %d", name, a.Bills+a.Late, a.Goals, a.Planned, c.bills, c.goals, c.waits)
		}
	}
}

func TestPaymentsToADebtThatCannotBeCounted(t *testing.T) {
	h := owingCar(0)
	francs := entry("e", "checking", "car", 0)
	francs.Amount = in("CHF", 25000)
	h.Earmarks = []domain.Earmark{francs}
	all, err := h.Saving(Owed{})
	if err != nil || all[0].Needs != usd(30000) {
		t.Errorf("what has no rate is left out: %+v, %v", all, err)
	}
	h.Earmarks = []domain.Earmark{entry("e", "checking", "car", math.MaxInt64), entry("f", "checking", "car", 1)}
	if _, err := h.Saving(Owed{}); err == nil {
		t.Error("more than fits was added up")
	}
	h = owingCar(0)
	h.Goals[0].TargetAmount = money.New(math.MaxInt64, "EUR")
	h.Goals[0].MonthlyContribution = usd(1)
	if all, err := h.Saving(Owed{}); err != nil || all[0].Part != nil && all[0].Part.Currency != "EUR" {
		t.Errorf("a monthly amount in another currency was taken: %+v, %v", all, err)
	}
}

// The bills for a debt pay some of the part of its goal in every month, and not in this one only (#780).
func TestBillsPayAPartInEveryMonth(t *testing.T) {
	item := func(amount money.Money, day int, account string) []domain.Recurring {
		return []domain.Recurring{{ID: "a", Label: "Car payment", Amount: amount.Neg(), Cadence: domain.CadenceMonthly, NextDue: march(day), AccountID: account}}
	}
	for name, c := range map[string]struct {
		minimum money.Money
		items   []domain.Recurring
		each    int64
	}{
		"none":                             {usd(0), nil, 0},
		"a minimum":                        {usd(20000), nil, 20000},
		"a recurring payment for the same": {usd(20000), item(usd(20000), 25, "checking"), 20000},
		"a payment for something else":     {usd(20000), item(usd(9000), 12, "checking"), 20000},
		"charged to the card":              {usd(20000), item(usd(20000), 25, "card"), 0},
		"in euros":                         {in("EUR", 10000), nil, 12500},
		"in francs, without a rate":        {in("CHF", 10000), nil, 0},
	} {
		h := owingCar(0)
		h.Accounts[len(h.Accounts)-1].MinPayment = c.minimum
		h.Rates = currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 1.25})}
		h.Accounts = append(h.Accounts, domain.Account{ID: "card", Type: domain.TypeCreditCard, Class: domain.ClassLiability, Currency: "USD"})
		h.Recurring = c.items
		each, err := h.EachMonth()
		if err != nil || each["car"].Amount != c.each || len(each) > 1 {
			t.Errorf("%s: %v, %v; want %d", name, each, err, c.each)
		}
	}
	h := owingCar(math.MaxInt64 / 4)
	if _, err := h.EachMonth(); err == nil {
		t.Error("more than fits was added up")
	}
}

// A bill pays $200 of the $600 a month that the goal with the sooner day needs. The other one needs $300 for
// the same debt, and both of them bring more than that.
func TestWhatAGoalForADebtAsksForLater(t *testing.T) {
	h := owingCar(20000)
	other := carGoal("another")
	other.TargetDate = march(18).AddDate(0, 0, 30)
	h.Goals = append(h.Goals, other)
	owed, err := h.Owed()
	if err == nil {
		owed.Each, err = h.EachMonth()
	}
	if err != nil {
		t.Fatal(err)
	}
	all, err := h.Saving(owed)
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []struct{ part, others, asks int64 }{{60000, 0, 40000}, {30000, 40000, 0}} {
		if g := all[i]; *g.Part != usd(want.part) || g.Bills != usd(20000) || g.Due != usd(20000) || g.Others != usd(want.others) || g.DebtID != "car" || *g.Asks() != usd(want.asks) || *g.Next() != usd(want.asks) || g.Needs != usd(want.asks) {
			t.Errorf("%s: part %v, bills %v and %v, others %v, asks for %v, needs %v", g.ID, g.Part, g.Bills, g.Due, g.Others, g.Asks(), g.Needs)
		}
	}
	saver, err := all[0].Saver(60000)
	if err != nil || saver.Due != 20000 || saver.Bills != 20000 || saver.First != 40000 || saver.Monthly != 40000 {
		t.Errorf("%+v, %v", saver, err)
	}
}

// Over random households: what the goals for a debt ask for in a month and the bills for it together are
// never more than the largest part, or than the bills when they pay more. The first goal alone never asks
// for more than its part leaves.
func TestGoalsForADebtNeverAskForMoreThanTheirPart(t *testing.T) {
	r := rand.New(rand.NewPCG(780, 1))
	some := func(most int64) int64 { return r.Int64N(most+1) * r.Int64N(2) }
	for range 500 {
		h := owingCar(some(60000))
		h.Goals = nil
		for i := range 1 + r.IntN(3) {
			g := carGoal(string(rune('a' + i)))
			g.TargetDate = march(18).AddDate(0, 1+r.IntN(30), 0)
			g.MonthlyContribution = usd(some(50000))
			h.Goals = append(h.Goals, g)
		}
		if paid := some(90000); paid > 0 {
			h.Transactions = []domain.Transaction{{ID: "p", AccountID: "car", Date: march(10), Amount: usd(paid)}}
		}
		owed, err := h.Owed()
		if err == nil {
			owed.Each, err = h.EachMonth()
		}
		if err != nil {
			t.Fatal(err)
		}
		all, err := h.Saving(owed)
		if err != nil {
			t.Fatal(err)
		}
		bills := owed.Each["car"].Amount
		most, together := bills, bills
		for i, g := range all {
			asks := g.Asks().Amount
			most, together = max(most, g.Part.Amount), together+asks
			if asks < 0 || i == 0 && asks+min(bills, g.Part.Amount) != g.Part.Amount {
				t.Fatalf("%s asks for %d of %d, and bills pay %d", g.ID, asks, g.Part.Amount, bills)
			}
		}
		if together != most {
			t.Fatalf("%d go to the debt each month, and %d are needed: %+v", together, most, all)
		}
	}
}

// Partial and full debt payoff goals with APR populate DebtBalance and compute ByDay via LeastDebt
// so monthly ask and finish month agree to the exact minor unit, even with mid-month payments.
func TestDebtGoalMonthlyAskMatchesPathForFullAndPartialDebts(t *testing.T) {
	apr24 := 24.0
	h := household()
	h.Accounts = append(h.Accounts, domain.Account{
		ID: "card", Name: "Card", Type: domain.TypeCreditCard, Class: domain.ClassLiability, Currency: "USD",
		LiabilitySign: domain.LiabilityNegativeOwed, OpeningBalance: usd(-20000_00), InterestRateAPR: &apr24,
	})
	g := aim("partial", 5000_00, march(1).AddDate(1, 0, 0)) // 12 months: Mar 2026 .. Feb 2027
	g.AccountID, g.CreatedAt = "card", march(1)
	h.Goals = []domain.Goal{g}

	all, err := h.Saving(Owed{})
	if err != nil {
		t.Fatal(err)
	}
	got := all[0]
	if got.DebtBalance != usd(20000_00) {
		t.Fatalf("DebtBalance = %v, want $20,000.00", got.DebtBalance)
	}
	rate, err := goalplan.DebtMonthlyRate(apr24)
	if err != nil {
		t.Fatal(err)
	}
	wantAsk, err := goalplan.LeastDebt(20000_00, 5000_00, 12, rate)
	if err != nil {
		t.Fatal(err)
	}
	if got.ByDay == nil || got.ByDay.Amount != wantAsk {
		t.Fatalf("ByDay = %v, want %d", got.ByDay, wantAsk)
	}
	// Paying $300/mo on this $20k @ 24% debt never reaches the $5k goal.
	under, err := got.Saver(300_00)
	if err != nil {
		t.Fatal(err)
	}
	if _, reached, err := goalplan.Path(under); err != nil || reached {
		t.Errorf("underpaying partial debt goal: reached=%v, err=%v", reached, err)
	}
	// Paying ByDay reaches in 12 months; 1 cent less does not.
	exact, err := got.Saver(wantAsk)
	if err != nil {
		t.Fatal(err)
	}
	if path, reached, err := goalplan.Path(exact); err != nil || !reached || len(path) != 12 {
		t.Errorf("exact partial debt ask: reached=%v len=%d err=%v, want 12", reached, len(path), err)
	}
	short, err := got.Saver(wantAsk - 1)
	if err != nil {
		t.Fatal(err)
	}
	if path, reached, err := goalplan.Path(short); err != nil || (reached && len(path) <= 12) {
		t.Errorf("ask-1 reached too early: reached=%v len=%d err=%v", reached, len(path), err)
	}

	// After a $300 mid-month payment in March, ByDay stays the exact same and Saver still finishes in 12 months.
	h.Transactions = []domain.Transaction{{ID: "p1", AccountID: "card", Date: march(10), Amount: usd(300_00)}}
	allAfter, err := h.Saving(Owed{})
	if err != nil {
		t.Fatal(err)
	}
	gotAfter := allAfter[0]
	if gotAfter.DebtBalance != usd(19700_00) || gotAfter.ByDay == nil || gotAfter.ByDay.Amount != wantAsk {
		t.Fatalf("after mid-month payment: DebtBalance=%v ByDay=%v, want $19,700 and %d", gotAfter.DebtBalance, gotAfter.ByDay, wantAsk)
	}
	exactAfter, err := gotAfter.Saver(wantAsk)
	if err != nil {
		t.Fatal(err)
	}
	if path, reached, err := goalplan.Path(exactAfter); err != nil || !reached || len(path) != 12 {
		t.Errorf("after mid-month payment: reached=%v len=%d err=%v, want 12", reached, len(path), err)
	}
}
