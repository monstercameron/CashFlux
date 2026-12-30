// SPDX-License-Identifier: MIT

package budgeting

import (
	"math/rand/v2"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// waitingHome is a budget by the week for a card with a bill of $400.00 on a day of each month of 2026.
type waitingHome struct {
	budget domain.Budget
	in     ViewInput
}

func waitingHomeOf(kind domain.AccountType, period domain.Period, billDay int) *waitingHome {
	return &waitingHome{
		budget: domain.Budget{ID: "debts", CategoryID: "debt", Period: period, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Limit: money.New(1_000_00, "USD")},
		in: ViewInput{Base: "USD", Rates: currency.Rates{Base: "USD"}, Categories: []domain.Category{{ID: "debt", Name: "Debt", Kind: domain.KindExpense}},
			Accounts: []domain.Account{{ID: "chk", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD", OwnerID: domain.GroupOwnerID},
				{ID: "card", Name: "Card", Type: kind, Class: domain.ClassLiability, Currency: "USD", OwnerID: domain.GroupOwnerID}},
			Recurring: []domain.Recurring{{ID: "bill", Label: "Card", CategoryID: "debt", PaysAccountID: "card", AccountID: "chk", Amount: money.New(-400_00, "USD"),
				Cadence: domain.CadenceMonthly, NextDue: time.Date(2026, 1, billDay, 0, 0, 0, 0, time.UTC)}}},
	}
}

func (h *waitingHome) charge(month, day int, payee string, amount int64) {
	h.in.Transactions = append(h.in.Transactions, domain.Transaction{ID: payee + time.Month(month).String(), AccountID: "card", CategoryID: "debt",
		Date: time.Date(2026, time.Month(month), day, 0, 0, 0, 0, time.UTC), Payee: payee, Amount: money.New(-amount, "USD")})
}

func (h *waitingHome) pay(month, day int, amount int64) {
	h.in.Transactions = append(h.in.Transactions, domain.Transaction{ID: "paid" + time.Month(month).String(), AccountID: "chk", TransferAccountID: "card",
		Date: time.Date(2026, time.Month(month), day, 0, 0, 0, 0, time.UTC), Amount: money.New(-amount, "USD")})
}

// gone is what the budget counts in the period around a day, looked at on the day now: spent, and for the bill, paid or open.
func (h *waitingHome) gone(t *testing.T, day, now time.Time) (spent, bill int64, end time.Time) {
	t.Helper()
	h.in.Period = ViewPeriod{Anchor: day, Now: now}
	v := EvaluateViewBudget(h.budget, h.in)
	if v.Error != nil || v.CommitmentError != nil {
		t.Fatal(v.Error, v.CommitmentError)
	}
	return v.Status.Spent.Amount, v.Committed.PaidByTransfer.Amount + v.Committed.Required.Amount, v.End
}

// The interest of $10.00 is charged on Wednesday, June 3, and the bill of $400.00 is due on Wednesday, June 24. $400.00 leave
// the household, so the weeks together count $400.00: the week of June 24 has $390.00 for the bill, open or paid.
func TestInterestWaitsInAWeekForItsBill(t *testing.T) {
	june := func(d int) time.Time { return time.Date(2026, 6, d, 0, 0, 0, 0, time.UTC) }
	for name, c := range map[string]struct {
		period domain.Period
		change func(h *waitingHome)
		bill   int64
	}{
		"nothing is charged":                       {domain.PeriodWeekly, func(*waitingHome) {}, 400_00},
		"interest":                                 {domain.PeriodWeekly, func(h *waitingHome) { h.charge(6, 3, "Interest", 10_00) }, 390_00},
		"interest, two weeks":                      {domain.PeriodBiweekly, func(h *waitingHome) { h.charge(6, 3, "Interest", 10_00) }, 390_00},
		"interest and a fee of the same week":      {domain.PeriodWeekly, func(h *waitingHome) { h.charge(6, 3, "Interest", 10_00); h.charge(6, 22, "Late fee", 35_00) }, 355_00},
		"more than the bill":                       {domain.PeriodWeekly, func(h *waitingHome) { h.charge(6, 3, "Interest", 500_00) }, 0},
		"something was bought":                     {domain.PeriodWeekly, func(h *waitingHome) { h.charge(6, 3, "Shop", 10_00) }, 400_00},
		"the bill of May gave it back":             {domain.PeriodWeekly, func(h *waitingHome) { h.charge(5, 13, "Interest", 10_00); h.pay(5, 24, 400_00) }, 400_00},
		"nobody paid the bill of May":              {domain.PeriodWeekly, func(h *waitingHome) { h.charge(5, 13, "Interest", 10_00) }, 390_00},
		"the budget begins after it was charged":   {domain.PeriodWeekly, func(h *waitingHome) { h.charge(6, 3, "Interest", 10_00); h.budget.EffectiveFrom = june(5) }, 400_00},
		"the budget begins on the day of interest": {domain.PeriodWeekly, func(h *waitingHome) { h.charge(6, 3, "Interest", 10_00); h.budget.EffectiveFrom = june(3) }, 390_00},
		"a month has both":                         {domain.PeriodMonthly, func(h *waitingHome) { h.charge(6, 3, "Interest", 10_00) }, 390_00},
	} {
		h := waitingHomeOf(domain.TypeCreditCard, c.period, 24)
		c.change(h)
		if _, bill, _ := h.gone(t, june(24), june(24)); bill != c.bill {
			t.Errorf("%s: the bill counts %d while it is open, want %d", name, bill, c.bill)
		}
		h.pay(6, 24, 400_00)
		if _, bill, _ := h.gone(t, june(25), june(25)); bill != c.bill {
			t.Errorf("%s: the bill counts %d once it is paid, want %d", name, bill, c.bill)
		}
	}
}

// The bill of $400.00 is due on Wednesday, June 24. Whether it is paid in the week before or after, and in parts or with $300.00
// more for what was bought with the card, the weeks of June count $400.00 of it, each payment in its own week.
func TestACardIsPaidInAnotherWeekThanItsBill(t *testing.T) {
	june := func(d int) time.Time { return time.Date(2026, 6, d, 0, 0, 0, 0, time.UTC) }
	for name, c := range map[string]struct {
		pays map[int]int64
		want [3]int64 // in the weeks of June 17, 24 and 30
	}{
		"on its day":          {map[int]int64{24: 400_00}, [3]int64{0, 400_00, 0}},
		"a week before":       {map[int]int64{17: 400_00}, [3]int64{400_00, 0, 0}},
		"a week after":        {map[int]int64{30: 400_00}, [3]int64{0, 0, 400_00}},
		"in two weeks":        {map[int]int64{17: 100_00, 24: 300_00}, [3]int64{100_00, 300_00, 0}},
		"with what is bought": {map[int]int64{17: 300_00, 24: 400_00}, [3]int64{300_00, 100_00, 0}},
	} {
		h := waitingHomeOf(domain.TypeCreditCard, domain.PeriodWeekly, 24)
		for day, amount := range c.pays {
			h.pay(6, day, amount)
			h.in.Transactions[len(h.in.Transactions)-1].ID = june(day).String()
		}
		for i, day := range []int{17, 24, 30} {
			if _, bill, _ := h.gone(t, june(day), june(40)); bill != c.want[i] {
				t.Errorf("%s: the week of June %d has %d for the bill, want %d", name, day, bill, c.want[i])
			}
		}
	}
}

// Whatever the days of the interest and of the bill are, the weeks of half a year count together what was paid, and until then
// never less than what was paid so far, also when a bill is paid on another day of its month. The bills are due after the 14th, so that no period has one of July.
func TestTheWeeksTogetherCountWhatWasPaid(t *testing.T) {
	random := rand.New(rand.NewPCG(8, 28))
	for range 300 {
		kind := []domain.AccountType{domain.TypeCreditCard, domain.TypeLoan}[random.IntN(2)]
		period := []domain.Period{domain.PeriodWeekly, domain.PeriodBiweekly}[random.IntN(2)]
		charged, due := 1+random.IntN(28), 15+random.IntN(14)
		pays := due - 14 + random.IntN(28-due+15) // from two weeks before it to the 28th
		h := waitingHomeOf(kind, period, due)
		h.budget.EffectiveFrom = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC) // a bill of December is none of its bills
		for month := 1; month <= 6; month++ {
			if month < 6 || charged <= pays { // the bill of July pays for what comes after that of June
				h.charge(month, charged, "Interest", int64(random.IntN(150_00)))
			}
			h.pay(month, pays, 400_00)
		}
		counted, paid, month := int64(0), int64(0), 1
		for day := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC); day.Month() < time.July; {
			spent, bill, end := h.gone(t, day, time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC))
			for counted += spent + bill; month <= 6 && time.Date(2026, time.Month(month), pays, 0, 0, 0, 0, time.UTC).Before(end); month++ {
				paid += 400_00
			}
			if counted < paid {
				t.Fatalf("%s, %s, interest on day %d, paid on day %d: before %v they count %d of %d", kind, period, charged, pays, end, counted, paid)
			}
			day = end
		}
		if counted != 6*400_00 {
			t.Fatalf("%s, %s, interest on day %d, paid on day %d: they count %d, want %d", kind, period, charged, pays, counted, 6*400_00)
		}
	}
}

// Of the six weeks before June 29, two have a bill of $400.00 and one has $10.00 of interest, and each bill gives back the
// interest before it. Without the highest of $390.00 the five others come to $400.00, so a usual week has $80.00.
func TestTheUsualWeekHasInterestOnce(t *testing.T) {
	h := waitingHomeOf(domain.TypeCreditCard, domain.PeriodWeekly, 24)
	for month := 1; month <= 6; month++ {
		h.charge(month, 3, "Interest", 10_00)
		h.pay(month, 24, 400_00)
	}
	in := QuickFillInput{Now: time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC), WeekStart: time.Monday, Rates: h.in.Rates, Recurring: h.in.Recurring, Accounts: h.in.Accounts, Categories: h.in.Categories}
	if usual, err := UsualSpend(h.budget, NewNettedLedger(h.in.Transactions), in); err != nil || usual.Amount != 80_00 {
		t.Errorf("a usual week has %v, want $80.00: %v", usual, err)
	}
}
