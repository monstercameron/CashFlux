// SPDX-License-Identifier: MIT

package safespend

import (
	"errors"
	"math"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func usd(minor int64) money.Money { return money.New(minor, "USD") }

func in(code string, minor int64) money.Money { return money.New(minor, code) }

func holds(id string, kind domain.AccountType, opening money.Money) domain.Account {
	return domain.Account{ID: id, Name: id, Type: kind, Class: domain.ClassAsset, Currency: opening.Currency, OpeningBalance: opening}
}

func aim(id string, target int64, day time.Time, places ...domain.GoalAllocation) domain.Goal {
	return domain.Goal{ID: id, Name: id, TargetAmount: usd(target), CurrentAmount: usd(0), TargetDate: day, Allocations: places}
}

func there(account string, amount money.Money) domain.GoalAllocation {
	return domain.GoalAllocation{AccountID: account, Amount: amount}
}

// household has $2,000 in checking and $5,000 in savings on March 18. A euro is worth $1.25.
func household() Household {
	return Household{
		Accounts: []domain.Account{holds("checking", domain.TypeChecking, usd(200000)), holds("savings", domain.TypeSavings, usd(500000)), holds("fund", domain.TypeInvestment, usd(900000))},
		Rates:    currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 1.25})}, Today: march(18),
	}
}

func answer(t *testing.T, h Household) Answer {
	t.Helper()
	a, err := h.Answer()
	if err != nil {
		t.Fatal(err)
	}
	if a.Left+a.Kept+a.Overdrawn+a.Late+a.Bills+a.Aside+a.Goals+a.Planned != a.Cash {
		t.Errorf("%+v does not add up", a)
	}
	return a
}

// Overdrawn cash accounts are not part of Cash, and come off first (R7-14-1).
func TestOverdrawnAccountsComeOffFirst(t *testing.T) {
	h := household()
	h.Accounts = append(h.Accounts, holds("over", domain.TypeChecking, usd(-182000)))
	a := answer(t, h)
	if a.Cash != 700000 || a.Overdrawn != 182000 || a.Left != 700000-182000 || a.Verdict != Free {
		t.Errorf("got %+v", a)
	}
	// An overdrawn account in a currency without an exchange rate fails loudly.
	h.Accounts = append(h.Accounts, holds("over-chf", domain.TypeChecking, in("CHF", -500)))
	if _, err := h.Answer(); !errors.Is(err, currency.ErrUnknownRate) {
		t.Errorf("unrated overdrawn account: got %v", err)
	}
	// An overdrawn balance at MinInt64 cannot be negated and fails cleanly.
	h = household()
	h.Accounts = append(h.Accounts, holds("min", domain.TypeChecking, usd(math.MinInt64)))
	if _, err := h.Answer(); err == nil {
		t.Error("MinInt64 overdrawn balance was not refused")
	}
}

// Money that is set aside for a goal is not money to spend (#584).
func TestAsideIsNotFree(t *testing.T) {
	put := aim("trip", 100000000, time.Time{})
	finished := put
	finished.Archived = true
	paused := put
	paused.PausedUntil = march(28)
	for name, c := range map[string]struct {
		goals []domain.Goal
		want  int64
	}{
		"a trip in checking":                  {[]domain.Goal{aim("trip", 150000, time.Time{}, there("checking", usd(150000)))}, 150000},
		"two goals in one account":            {[]domain.Goal{aim("a", 1e9, time.Time{}, there("checking", usd(70000))), aim("b", 1e9, time.Time{}, there("checking", usd(80001)))}, 150001},
		"in two accounts":                     {[]domain.Goal{aim("a", 1e9, time.Time{}, there("checking", usd(70000)), there("savings", usd(1)))}, 70001},
		"more than the account holds":         {[]domain.Goal{aim("a", 1e9, time.Time{}, there("checking", usd(250000)))}, 200000},
		"in euros":                            {[]domain.Goal{aim("a", 1e9, time.Time{}, there("checking", in("EUR", 10000)))}, 12500},
		"in an account that holds no cash":    {[]domain.Goal{aim("a", 1e9, time.Time{}, there("fund", usd(70000)))}, 0},
		"in an account that is gone":          {[]domain.Goal{aim("a", 1e9, time.Time{}, there("old", usd(70000)))}, 0},
		"a paused goal keeps what it has":     {[]domain.Goal{withPlace(paused)}, 40000},
		"a finished goal that still holds it": {[]domain.Goal{withPlace(finished)}, 40000},
		"nobody said where the money is":      {[]domain.Goal{{ID: "house", TargetAmount: usd(1e9), CurrentAmount: usd(750000), AccountID: "savings"}}, 0},
	} {
		t.Run(name, func(t *testing.T) {
			h := household()
			h.Goals = c.goals
			if a := answer(t, h); a.Aside != c.want || a.Goals != 0 || a.Left != 700000-c.want {
				t.Errorf("%+v", a)
			}
		})
	}
}

func withPlace(g domain.Goal) domain.Goal {
	g.Allocations = []domain.GoalAllocation{there("savings", usd(40000))}
	return g
}

// Setting aside what a goal asks for changes nothing about what can be spent, and buying what the goal
// was for does not either.
func TestAGoalFromTheStartToThePurchase(t *testing.T) {
	h := household()
	trip := aim("trip", 180000, time.Date(2026, 9, 18, 0, 0, 0, 0, time.UTC), there("checking", usd(20000)))
	h.Goals = []domain.Goal{trip}
	before := answer(t, h)
	if before.Aside != 20000 || before.Goals == 0 {
		t.Fatalf("%+v", before)
	}
	asked := before.Goals

	trip.Allocations = []domain.GoalAllocation{there("checking", usd(20000+asked))}
	trip.Contributions = []domain.GoalContribution{{ID: "c", At: march(18), Amount: usd(asked), AccountID: "checking"}}
	h.Goals = []domain.Goal{trip}
	after := answer(t, h)
	if after.Left != before.Left || after.Goals != 0 || after.Aside != 20000+asked {
		t.Errorf("setting it aside changed %+v to %+v", before, after)
	}

	trip.Allocations = []domain.GoalAllocation{there("checking", usd(5000))}
	trip.Spent = []domain.GoalSpending{{TransactionID: "flight", Amount: usd(15000 + asked)}}
	h.Goals = []domain.Goal{trip}
	h.Transactions = []domain.Transaction{{ID: "flight", AccountID: "checking", Date: march(18), Amount: usd(-15000 - asked)}}
	if bought := answer(t, h); bought.Left+bought.Goals != after.Left || bought.Aside != 5000 {
		t.Errorf("the purchase changed %+v to %+v", after, bought)
	}
}

// Bills that can only be paid with money that is set aside say how much of it they need.
func TestBillsThatNeedWhatIsSetAside(t *testing.T) {
	h := household()
	h.Goals = []domain.Goal{aim("trip", 1e9, time.Time{}, there("savings", usd(450000)))}
	h.Recurring = []domain.Recurring{{ID: "roof", Label: "Roof", Amount: usd(-300000), Cadence: domain.CadenceMonthly, NextDue: march(25), AccountID: "checking"}}
	if a := answer(t, h); a.Verdict != AsideShort || a.Lacking != 50000 || a.Left != -50000 {
		t.Errorf("%+v", a)
	}
}

// The amount to keep stays once bills and goals have theirs, in the household's currency.
func TestWhatStays(t *testing.T) {
	for name, c := range map[string]struct {
		keep, left, kept, lacking int64
		verdict                   Verdict
	}{
		"none":         {0, 250000, 0, 0, Free},
		"some":         {160000, 50000, 200000, 0, Free},
		"to the cent":  {200000, 0, 250000, 0, Spent},
		"not enough":   {200008, 0, 250000, 10, KeepShort},
		"a wrong sign": {-5, 250000, 0, 0, Free},
	} {
		h := household()
		h.Goals = []domain.Goal{aim("trip", 1e9, time.Time{}, there("savings", usd(450000)))}
		h.Keep = in("EUR", c.keep)
		if a := answer(t, h); a.Left != c.left || a.Kept != c.kept || a.Lacking != c.lacking || a.Verdict != c.verdict || a.Aside != 450000 {
			t.Errorf("%s: %+v", name, a)
		}
	}
	// Households that never chose a currency have amounts without one.
	h := household()
	h.Keep = in("", 60000)
	if a := answer(t, h); a.Kept != 60000 || a.Left != 640000 {
		t.Errorf("without a currency: %+v", a)
	}
}

func entry(id, from, to string, minor int64) domain.Earmark {
	return domain.Earmark{ID: id, FromID: from, DestinationID: to, DestinationKind: domain.EarmarkKindAccount, Amount: usd(minor), Currency: "USD", CreatedAt: march(17)}
}

// Money that was shared out is gone before its transfer is made, and making it changes nothing (#537).
func TestPlannedTransfers(t *testing.T) {
	h := household()
	visa := domain.Account{ID: "visa", Type: domain.TypeCreditCard, Class: domain.ClassLiability, Currency: "USD", OpeningBalance: usd(-90000), DueDayOfMonth: 28, MinPayment: usd(3500)}
	h.Accounts = append(h.Accounts, visa)
	euros := entry("d", "savings", "fund", 12500)
	euros.Arrives = &money.Money{Amount: 10000, Currency: "EUR"}
	for name, c := range map[string]struct {
		all            []domain.Earmark
		bills, planned int64
	}{
		"to a fund":                    {[]domain.Earmark{entry("a", "checking", "fund", 30000)}, 3500, 30000},
		"to a card, with its minimum":  {[]domain.Earmark{entry("b", "checking", "visa", 10000)}, 3500, 6500},
		"to a card, below its minimum": {[]domain.Earmark{entry("b", "checking", "visa", 1000)}, 3500, 0},
		"between two cash accounts":    {[]domain.Earmark{entry("c", "checking", "savings", 30000)}, 3500, 0},
		"out of a fund":                {[]domain.Earmark{entry("c", "fund", "visa", 30000)}, 3500, 0},
		"nobody said from where":       {[]domain.Earmark{entry("c", "", "fund", 30000)}, 3500, 0},
		"arrives in euros":             {[]domain.Earmark{euros}, 3500, 12500},
	} {
		t.Run(name, func(t *testing.T) {
			h := h
			h.Earmarks = c.all
			if a := answer(t, h); a.Bills != c.bills || a.Planned != c.planned {
				t.Errorf("%+v", a)
			}
		})
	}
	h.Earmarks = []domain.Earmark{entry("a", "checking", "fund", 30000)}
	before := answer(t, h).Left
	h.Earmarks = nil
	h.Transactions = []domain.Transaction{{ID: "out", AccountID: "checking", Date: march(18), Amount: usd(-30000), TransferAccountID: "fund"},
		{ID: "in", AccountID: "fund", Date: march(18), Amount: usd(30000), TransferAccountID: "checking"}}
	if after := answer(t, h).Left; after != before {
		t.Errorf("the transfer changed %d to %d", before, after)
	}
}

// One person's cash counts with everything that is set aside in it, and only their goals ask.
func TestWhoAsks(t *testing.T) {
	h := household()
	h.Accounts = h.Accounts[:1]
	mine, theirs := aim("mine", 60000, march(30), there("checking", usd(10000))), aim("theirs", 60000, march(30), there("checking", usd(20000)), there("savings", usd(30000)))
	h.Goals = []domain.Goal{mine, theirs}
	h.Asks = func(g domain.Goal) bool { return g.ID == "mine" }
	if a := answer(t, h); a.Aside != 30000 || a.Goals != 50000 || a.Cash != 200000 {
		t.Errorf("%+v", a)
	}
}

func TestMissingRates(t *testing.T) {
	h := household()
	h.Goals = []domain.Goal{aim("trip", 1e9, time.Time{}, there("checking", in("CHF", 1)), there("checking", in("EUR", 100)))}
	cash, err := h.Cash()
	if err != nil {
		t.Fatal(err)
	}
	if part := h.Aside(cash); !slices.Equal(part.Unrated, []string{"CHF"}) || !slices.Contains(part.Amounts, in("EUR", 100)) {
		t.Errorf("%+v", part)
	}
	if _, err := h.Answer(); !errors.Is(err, currency.ErrUnknownRate) {
		t.Errorf("got %v", err)
	}
	abroad := aim("abroad", 0, march(30))
	abroad.TargetAmount, abroad.CurrentAmount = in("CHF", 5000), in("CHF", 0)
	h.Goals = []domain.Goal{abroad}
	if part, err := h.Asked(Owed{}); err != nil || !reflect.DeepEqual(part, Part{Unrated: []string{"CHF"}}) {
		t.Errorf("%+v, %v", part, err)
	}
}

func TestWhatCannotBeWorkedOutIsAnError(t *testing.T) {
	pays := func(id string, minor money.Money) domain.Account {
		return domain.Account{ID: id, Type: domain.TypeCreditCard, Class: domain.ClassLiability, Currency: "USD", DueDayOfMonth: 25, MinPayment: minor}
	}
	item := func(amount money.Money) []domain.Recurring {
		return []domain.Recurring{{ID: "r", Label: "r", Amount: amount, Cadence: domain.CadenceMonthly, NextDue: march(20)}}
	}
	many := aim("many", math.MaxInt64, march(30))
	mixed := aim("mixed", 100, march(30))
	mixed.MonthlyContribution = in("EUR", 5)
	for name, change := range map[string]func(h *Household){
		"a bill without a rate":            func(h *Household) { h.Recurring = item(in("CHF", -100)) },
		"bills that do not fit":            func(h *Household) { h.Accounts = append(h.Accounts, pays("a", usd(math.MaxInt64)), pays("b", usd(1))) },
		"a minimum without opposite":       func(h *Household) { h.Accounts = append(h.Accounts, pays("a", usd(math.MinInt64))) },
		"an item without opposite":         func(h *Household) { h.Recurring = item(usd(math.MinInt64)) },
		"goals that do not fit":            func(h *Household) { h.Goals = []domain.Goal{many, many} },
		"a goal in two currencies":         func(h *Household) { h.Goals = []domain.Goal{mixed} },
		"cash without a balance":           func(h *Household) { h.Balances = map[string]money.Money{} },
		"cash without a rate":              func(h *Household) { h.Accounts = append(h.Accounts, holds("chf", domain.TypeSavings, in("CHF", 5))) },
		"an amount to keep without a rate": func(h *Household) { h.Keep = in("CHF", 5) },
		"transfers that do not fit": func(h *Household) {
			h.Earmarks = []domain.Earmark{entry("a", "checking", "fund", math.MaxInt64), entry("b", "checking", "fund", 1)}
		},
	} {
		h := household()
		change(&h)
		if a, err := h.Answer(); err == nil {
			t.Errorf("%s: %+v", name, a)
		}
	}
	h := household()
	h.Balances = map[string]money.Money{}
	if _, err := h.CashTotal(); err == nil {
		t.Error("the missing balance was counted as zero")
	}
}

// Two bills that pay one debt convert into the waiting transfer's arrival currency via Rates;
// unrated currencies are skipped and sums that do not fit are refused.
func TestBillsThatPayTheSameDebt(t *testing.T) {
	owed := Owed{Late: []bills.Bill{{AccountID: "recurring:a", TransferAccountID: "visa", Amount: usd(500)}, {AccountID: "recurring:b", AnchorAccountID: "visa", Amount: usd(20)}},
		Open: []bills.Bill{{AccountID: "visa", Amount: usd(7)}, {AccountID: "visa", Amount: in("EUR", 8)}, {AccountID: "visa", Amount: in("CHF", 9)}, {AccountID: "loan", Amount: usd(11)}}}
	shared := []domain.Earmark{entry("a", "checking", "visa", 5)}
	h := household()
	if got, err := h.paidInto("visa", shared, owed); err != nil || got != usd(537) {
		t.Errorf("with EUR rate: got %v, %v; want 537 USD", got, err)
	}
	if got, err := (Household{}).paidInto("visa", shared, owed); err != nil || got != usd(527) {
		t.Errorf("without rates: got %v, %v; want 527 USD", got, err)
	}
	owed.Open[0].Amount = usd(math.MaxInt64)
	h.Earmarks = shared
	if _, err := h.Planned(owed); err == nil {
		t.Error("a sum that does not fit was not refused")
	}
}
