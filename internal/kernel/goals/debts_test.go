// SPDX-License-Identifier: MIT

package goals

import (
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/payoff"
)

func loan(id, name string, owed int64) domain.Account {
	return domain.Account{ID: id, Name: name, Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD",
		LiabilitySign: domain.LiabilityNegativeOwed, OpeningBalance: usd(-owed)}
}

// owing is the household with a car loan of $1,200, a card, and one goal more, called "Pay off the car loan".
func owing(t *testing.T, change ...func(*domain.Goal)) (*kerneltest.Fixture, service) {
	t.Helper()
	goal := wish("payoff", on(2026, 6, 30))
	goal.Name, goal.CreatedAt = "Pay off the car loan", on(2026, 3, 1)
	for _, c := range change {
		c(&goal)
	}
	f, area := household(t, goal, wish("trip", on(2026, 6, 30)))
	kerneltest.Seed(t, f, kernel.Accounts, loan("car", "Car loan", 120000), loan("visa", "Visa", 5000))
	return f, area
}

func linked(g *domain.Goal) { g.AccountID = "car" }

func rowOf(t *testing.T, area service, id string) Row {
	t.Helper()
	page, err := area.Page(t.Context(), View{Finished: true})
	ok(t, err)
	row, there := rowsOf(page)[id]
	if !there {
		t.Fatalf("%s is not on the page", id)
	}
	return row
}

func openForm(t *testing.T, area service) Form {
	t.Helper()
	goal, err := area.Goal(t.Context(), "payoff")
	ok(t, err)
	return goal.Form
}

func proposed(t *testing.T, area service, id string) Proposed {
	t.Helper()
	for _, row := range propose(t, area, ProposalAsk{}).Rows {
		if row.GoalID == id {
			return row
		}
	}
	t.Fatalf("nothing is said about %s", id)
	return Proposed{}
}

// A goal that looks like a debt asks, and gets nothing suggested before somebody answers. Yes is one step
// and one Undo, and No is remembered (#734).
func TestAGoalThatLooksLikeADebtAsksOnce(t *testing.T) {
	want := &Debt{AccountID: "car", Name: "Car loan", Owed: usd(120000)}
	f, area := owing(t, func(g *domain.Goal) { g.Allocations = []domain.GoalAllocation{at("savings", 20000)} })
	row := rowOf(t, area, "payoff")
	if !reflect.DeepEqual(row.Asks, want) || row.Pays != nil || rowOf(t, area, "trip").Asks != nil {
		t.Fatalf("got %+v", row)
	}
	if p := proposed(t, area, "payoff"); p.Amount != nil || p.AccountID != "" || !reflect.DeepEqual(p.Asks, want) {
		t.Errorf("it is proposed all the same: %+v", p)
	}
	if p := proposed(t, area, "trip"); p.Amount == nil || *p.Amount != usd(30000) {
		t.Errorf("the other goal: %+v", p)
	}

	before := f.Store.Dump()
	yes, err := area.AnswerDebt(t.Context(), "payoff", "car", true)
	ok(t, err)
	if yes.Amount == nil || yes.Amount.Amount != usd(20000) {
		t.Errorf("free again: %+v", yes.Amount)
	}
	row = rowOf(t, area, "payoff")
	if !reflect.DeepEqual(row.Pays, want) || row.Asks != nil || row.Have == nil || !row.Have.IsZero() {
		t.Errorf("it pays the loan off: %+v", row)
	}
	if _, err := f.Undo(t.Context(), yes.Receipt); err != nil || !reflect.DeepEqual(f.Store.Dump(), before) {
		t.Errorf("one undo does not take the answer back: %v", err)
	}

	_, err = area.AnswerDebt(t.Context(), "payoff", "car", false)
	ok(t, err)
	if row := rowOf(t, area, "payoff"); row.Asks != nil || row.Pays != nil || *row.Have != usd(20000) {
		t.Errorf("after a no: %+v", row)
	}
	if p := proposed(t, area, "payoff"); p.Amount == nil || p.Asks != nil {
		t.Errorf("after a no: %+v", p)
	}
	again, err := area.AnswerDebt(t.Context(), "payoff", "car", false)
	if err != nil || again.Changed() {
		t.Errorf("the same answer twice: %+v, %v", again, err)
	}
}

// Older versions let a goal name a debt and have money set aside in an account. That money may not
// disappear from the page, so it is asked about first.
func TestAnOldGoalThatNamesADebtAndHoldsMoney(t *testing.T) {
	old := func(g *domain.Goal) {
		g.Name, g.AccountID, g.Allocations = "Freedom", "car", []domain.GoalAllocation{at("savings", 20000)}
	}
	_, area := owing(t, old)
	if row := rowOf(t, area, "payoff"); row.Asks == nil || row.Asks.AccountID != "car" || *row.Have != usd(20000) {
		t.Errorf("got %+v", row)
	}
	_, err := area.AnswerDebt(t.Context(), "payoff", "car", false)
	ok(t, err)
	if row := rowOf(t, area, "payoff"); row.Asks != nil || row.Pays != nil || *row.Have != usd(20000) {
		t.Errorf("after a no: %+v", row)
	}
}

// Paying the debt is what makes the goal grow, once.
func TestAPaymentMakesTheGoalGrow(t *testing.T) {
	f, area := owing(t, linked)
	put(t, f, domain.Transaction{ID: "in", AccountID: "car", TransferAccountID: "checking", Payee: "Car bank", Date: f.Today(), Amount: usd(30000)},
		domain.Transaction{ID: "out", AccountID: "checking", TransferAccountID: "car", Date: f.Today(), Amount: usd(-30000)})
	goal, err := area.Goal(t.Context(), "payoff")
	ok(t, err)
	if goal.Pays == nil || goal.Pays.Owed != usd(90000) || *goal.Have != usd(30000) {
		t.Fatalf("got %+v", goal.Row)
	}
	if len(goal.Entries) != 1 || goal.Entries[0].Kind != EntryPaid || goal.Entries[0].Payee != "Car bank" || goal.Entries[0].Amount != usd(30000) || goal.Entries[0].CanTakeBack {
		t.Errorf("entries: %+v", goal.Entries)
	}
	put(t, f, domain.Transaction{ID: "fee", AccountID: "car", Date: f.Today().AddDate(0, 0, -1), Amount: usd(-1000)})
	goal, err = area.Goal(t.Context(), "payoff")
	ok(t, err)
	kinds := []EntryKind{}
	for _, e := range goal.Entries {
		kinds = append(kinds, e.Kind)
	}
	// It owed $1,200, then $1,210, then $910. The goal is for $1,200.
	if *goal.Have != usd(29000) || !reflect.DeepEqual(kinds, []EntryKind{EntryPaid}) {
		t.Errorf("after a fee it has %v and %+v", goal.Have, goal.Entries)
	}
	// This month's part is paid.
	if p := proposed(t, area, "payoff"); p.Pays == nil || p.Amount != nil {
		t.Errorf("proposed %+v", p)
	}
}

func TestWhatAGoalForADebtRefuses(t *testing.T) {
	_, area := owing(t, linked)
	aside := move(1000)
	aside.GoalID = "payoff"
	_, err := area.Save(t.Context(), aside)
	refused(t, err, "goal "+ProblemPaysDebt)
	_, err = area.Locate(t.Context(), Locate{ID: "l", GoalID: "payoff", AccountID: "savings", Amount: some(100)})
	refused(t, err, "goal "+ProblemPaysDebt)
	_, err = area.AnswerDebt(t.Context(), "trip", "car", true)
	refused(t, err, "account "+ProblemDebtTaken)
	_, err = area.AnswerDebt(t.Context(), "trip", "savings", true)
	refused(t, err, "account "+ProblemNoDebt)
	if _, err = area.AnswerDebt(t.Context(), "trip", "gone", true); err == nil {
		t.Error("an account that is not there was taken")
	}

	_, area = owing(t, func(g *domain.Goal) { g.Allocations = []domain.GoalAllocation{at("savings", 20000)} })
	form := openForm(t, area)
	form.AccountID = "car"
	_, err = area.Edit(t.Context(), Edit{Draft: form.Draft, Stamp: form.Stamp})
	refused(t, err, "account "+ProblemFreeFirst)
}

// What was paid off stays with a goal that is finished or that saves for something else from then on,
// and is not money in an account.
func TestAGoalThatLeavesItsDebt(t *testing.T) {
	paid := func(t *testing.T) (*kerneltest.Fixture, service) {
		f, area := owing(t, linked)
		put(t, f, domain.Transaction{ID: "in", AccountID: "car", Date: f.Today(), Amount: usd(30000)})
		return f, area
	}
	f, area := paid(t)
	_, err := area.Finish(t.Context(), "payoff")
	ok(t, err)
	put(t, f, domain.Transaction{ID: "later", AccountID: "car", Date: f.Today(), Amount: usd(50000)})
	if row := rowOf(t, area, "payoff"); row.Pays != nil || *row.Have != usd(30000) {
		t.Errorf("finished: %+v", row)
	}

	for to, has := range map[string]money.Money{"": usd(30000), "savings": usd(0)} {
		_, area := paid(t)
		form := openForm(t, area)
		form.AccountID = to
		_, err := area.Edit(t.Context(), Edit{Draft: form.Draft, Stamp: form.Stamp})
		ok(t, err)
		if row := rowOf(t, area, "payoff"); row.Pays != nil || *row.Have != has {
			t.Errorf("moved to %q it has %v, want %v", to, row.Have, has)
		}
	}
}

func TestTheFormOffersDebts(t *testing.T) {
	_, area := owing(t)
	choices, err := area.Choices(t.Context())
	ok(t, err)
	same(t, "debts", choices.Debts, []Choice{{ID: "car", Name: "Car loan"}, {ID: "visa", Name: "Visa"}})
	for _, a := range choices.Accounts {
		if a.ID == "car" {
			t.Error("a debt holds money for goals")
		}
	}
}

// What a goal asks for a debt is not set aside, so the page may not ask for it to be, and says the same
// amount as the proposal under it.
func TestTheOpeningKeepsDebtsApart(t *testing.T) {
	for name, change := range map[string]func(*domain.Goal){"it pays the loan off": linked, "nobody has said so yet": func(*domain.Goal) {}} {
		_, area := owing(t, change)
		opening := func() Opening {
			page, err := area.Page(t.Context(), View{})
			ok(t, err)
			return *page.Opening
		}
		// Both want $1,200.00 in four months. $10,000.00 are free before the goals.
		got, p := opening(), propose(t, area, ProposalAsk{})
		if got.Case != Open || got.Amount.Amount != usd(30000) || got.Debts.Amount != usd(30000) || got.Free != usd(1000000) || got.Spendable != usd(940000) {
			t.Errorf("%s: %+v", name, got)
		}
		if p.Total.Amount != got.Amount.Amount || p.Free.Amount != got.Free || p.Debts.Amount != got.Debts.Amount || p.Case != ProposalFree {
			t.Errorf("%s: the proposal sets aside %v of %v, and the page says %v", name, p.Total.Amount, p.Free.Amount, got.Amount.Amount)
		}
		_, err := area.SetAsideAll(t.Context(), p.Plan)
		ok(t, err)
		if got = opening(); got.Case != Done || got.Amount.Amount != usd(30000) || got.Debts.Amount != usd(30000) {
			t.Errorf("%s: all is set aside, and it says %+v", name, got)
		}
		if p = propose(t, area, ProposalAsk{}); p.Case != ProposalNothing || !p.Total.Amount.IsZero() {
			t.Errorf("%s: there is nothing left to set aside: %+v", name, p)
		}

		// $300.00 for the trip and $300.00 for the loan are $200.00 more than the $400.00 that are free.
		f, area := owing(t, change)
		put(t, f, domain.Transaction{ID: "roof", AccountID: "savings", CategoryID: "home", Date: on(2026, 3, 2), Amount: usd(-500000)},
			domain.Transaction{ID: "car", AccountID: "checking", CategoryID: "home", Date: on(2026, 3, 2), Amount: usd(-460000)})
		page, err := area.Page(t.Context(), View{})
		ok(t, err)
		p = propose(t, area, ProposalAsk{})
		if o := page.Opening; o.Case != Lacking || o.Amount.Amount != usd(20000) || o.Free != usd(40000) || o.Debts.Amount != usd(30000) || p.Lacking.Amount != o.Amount.Amount || p.Free.Amount != o.Free {
			t.Errorf("%s: more than is free: %+v, and the proposal says %+v", name, o, p)
		}
	}
}

// What was paid off lies in no account, and nobody can take it out.
func TestWhatWasPaidOffIsInNoPlace(t *testing.T) {
	f, area := owing(t, linked)
	put(t, f, domain.Transaction{ID: "in", AccountID: "car", Date: f.Today(), Amount: usd(20000)})
	goal, err := area.Goal(t.Context(), "payoff")
	ok(t, err)
	if *goal.Have != usd(20000) || goal.Places != nil || goal.Loose != nil {
		t.Errorf("it has %v, in %+v and %v", goal.Have, goal.Places, goal.Loose)
	}
}

// The bill pays $200 of the $300 that the goal for the car loan needs a month. Another goal takes all that
// is left, so the goal lacks $100 and not $300, and the bill alone pays the loan off in six months (#780).
func TestABillPaysMostOfAGoal(t *testing.T) {
	first := wish("first", on(2036, 3, 1))
	first.TargetAmount, first.FundingOrder = usd(12000000), 1 // $1,000 a month
	goal := wish("payoff", on(2026, 6, 30))
	goal.AccountID, goal.CreatedAt, goal.FundingOrder = "car", on(2026, 3, 1), 2
	f, area := household(t, first, goal)
	car := loan("car", "Car loan", 120000)
	car.DueDayOfMonth, car.MinPayment = 25, usd(20000)
	kerneltest.Seed(t, f, kernel.Accounts, car)
	row := rowOf(t, area, "payoff")
	same(t, "part", row.Monthly, some(30000))
	same(t, "bills", row.Bills, some(20000))
	same(t, "reading", row.Reading, Reading{Kind: ReadsLacks, Amount: usd(10000)})
	same(t, "finish", row.Finish, on(2026, 8, 1))
	page, err := area.Page(t.Context(), View{})
	ok(t, err)
	if len(page.Concerns) != 1 || page.Concerns[0].Amount != usd(10000) || !page.Concerns[0].Free.IsZero() {
		t.Errorf("concerns: %+v", page.Concerns)
	}
	trial, err := area.Trial(t.Context(), "payoff")
	ok(t, err)
	// With nothing of its own the bill goes on, and more than the bill has to be found.
	same(t, "nothing", trial.Stops[0].Monthly, usd(0))
	same(t, "nothing", trial.Stops[0].Outcome.Finish, on(2026, 8, 1))
	for _, stop := range trial.Stops[1:] {
		over := stop.Monthly.Amount - 20000
		if tooMuch := stop.Outcome.TooMuch; (tooMuch != nil) != (over > 0) || over > 0 && tooMuch.Amount != over {
			t.Errorf("%v a month is too much by %v", stop.Monthly, tooMuch)
		}
		if ends := stop.Ends["payoff"]; !ends.Equal(on(2026, 8, 1)) {
			t.Errorf("%v a month: it ends %s, and only the bill pays", stop.Monthly, ends)
		}
	}
}

// Somebody set $100 a month. The bill pays $200, the day asks for $300, and so $100 are missing each month.
func TestABillAndAnAmountOfItsOwn(t *testing.T) {
	f, area := owing(t, linked, func(g *domain.Goal) { g.MonthlyContribution = usd(10000) })
	card := loan("store", "Store", 120000)
	card.DueDayOfMonth, card.MinPayment = 25, usd(20000)
	goal := wish("store goal", on(2026, 6, 30))
	goal.AccountID, goal.CreatedAt, goal.MonthlyContribution = "store", on(2026, 3, 1), usd(10000)
	kerneltest.Seed(t, f, kernel.Accounts, card)
	kerneltest.Seed(t, f, kernel.Goals, goal)
	row := rowOf(t, area, "store goal")
	same(t, "standing", row.Standing, Behind)
	same(t, "reading", row.Reading, Reading{Kind: ReadsLacks, Amount: usd(10000)})
	same(t, "finish", row.Finish, on(2026, 8, 1))
	same(t, "without a bill", rowOf(t, area, "payoff").Reading, Reading{Kind: ReadsLacks, Amount: usd(20000)})
}

// Nobody said what the goal gets or by when. The bill of $200 pays the $1,200 off all the same, from March to
// August, and also while the goal is paused (#780).
func TestABillPaysAGoalWithoutAPart(t *testing.T) {
	billed := func(t *testing.T, change func(*domain.Goal)) service {
		goal := wish("payoff", time.Time{})
		goal.AccountID, goal.CreatedAt = "car", on(2026, 3, 1)
		change(&goal)
		f, area := household(t, goal)
		car := loan("car", "Car loan", 120000)
		car.DueDayOfMonth, car.MinPayment = 25, usd(20000)
		kerneltest.Seed(t, f, kernel.Accounts, car)
		return area
	}
	area := billed(t, func(*domain.Goal) {})
	row := rowOf(t, area, "payoff")
	if row.Monthly != nil {
		t.Errorf("part: %v", row.Monthly)
	}
	same(t, "bills", row.Bills, some(20000))
	same(t, "standing", row.Standing, NoDay)
	same(t, "reading", row.Reading, Reading{Kind: ReadsToGo, Amount: usd(120000)})
	same(t, "finish", row.Finish, on(2026, 8, 1))
	trial, err := area.Trial(t.Context(), "payoff")
	ok(t, err)
	same(t, "nothing of its own", trial.Stops[trial.Now].Ends, map[string]time.Time{"payoff": on(2026, 8, 1)})
	same(t, "nothing of its own", trial.Stops[trial.Now].Outcome.Kind, Same)
	sooner, err := area.Outcome(t.Context(), OutcomeAsk{GoalID: "payoff", Monthly: some(40000)})
	ok(t, err)
	same(t, "with $400", sooner, Outcome{Kind: Sooner, Months: 3, Before: on(2026, 8, 1), Finish: on(2026, 5, 1)})
	order, err := area.Order(t.Context(), nil)
	ok(t, err)
	same(t, "in the order", order[0].Finish, on(2026, 8, 1))

	pause := func(g *domain.Goal) { g.PausedUntil = on(2026, 5, 1) }
	same(t, "paused", rowOf(t, billed(t, pause), "payoff").Finish, on(2026, 8, 1))
	// $200 in March and in April, and then $400: $400, $800, $1,200 at the end of April, May and June.
	paused := billed(t, func(g *domain.Goal) { pause(g); g.MonthlyContribution = usd(40000) })
	same(t, "paused, with $400 after it", rowOf(t, paused, "payoff").Finish, on(2026, 6, 1))
}

// Two goals for the same loan in different currencies share what the first one pays toward the loan (#855).
func TestTwoGoalsForOneDebtInDifferentCurrencies(t *testing.T) {
	first := wish("first", on(2026, 6, 30))
	first.AccountID, first.CreatedAt, first.FundingOrder = "car", on(2026, 3, 1), 1
	second := wish("second", time.Time{})
	second.AccountID, second.CreatedAt, second.FundingOrder = "car", on(2026, 3, 1), 2
	second.TargetAmount, second.CurrentAmount = money.New(96000, "EUR"), money.New(0, "EUR")
	f, area := household(t, first, second)
	if _, err := f.Do(t.Context(), kernel.Command{Name: "test.fx", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		h, err := kernel.Settings(tx)
		if err != nil {
			return err
		}
		h.FXRates = currency.Quotes(map[string]float64{"EUR": 1.25})
		return kernel.PutSettings(tx, h)
	}}); err != nil {
		t.Fatal(err)
	}
	car := loan("car", "Car loan", 120000)
	car.DueDayOfMonth, car.MinPayment = 25, usd(10000)
	kerneltest.Seed(t, f, kernel.Accounts, car)
	same(t, "first USD finish", rowOf(t, area, "first").Finish, on(2026, 6, 1))
	same(t, "second EUR finish", rowOf(t, area, "second").Finish, on(2026, 6, 1))
}

// Report Part A L2: on a debt goal paid by monthly bills ($620), OutcomeAsk.Extra
// adds the bill to the typed extra amount ($107.33 -> $727.33) and Goal.Extra reports
// the extra portion above bills.
func TestDebtGoalOutcomeWithExtraAboveBills(t *testing.T) {
	apr := 7.4
	car := loan("car", "Marcus's Car Loan", 2622000)
	car.InterestRateAPR, car.DueDayOfMonth, car.MinPayment = &apr, 15, usd(62000)
	goal := wish("payoff", time.Time{})
	goal.AccountID, goal.CreatedAt = "car", on(2025, 1, 10)
	goal.TargetAmount = usd(2622000)
	f, area := household(t, goal)
	kerneltest.Seed(t, f, kernel.Accounts, car)

	g, err := area.Goal(t.Context(), "payoff")
	ok(t, err)
	if g.Bills == nil || *g.Bills != usd(62000) || g.Extra != nil {
		t.Fatalf("before: Bills=%v Extra=%v, want $620 / nil", g.Bills, g.Extra)
	}
	extra := usd(10733)
	out, err := area.Outcome(t.Context(), OutcomeAsk{GoalID: "payoff", Extra: &extra})
	ok(t, err)
	if out.Total == nil || *out.Total != usd(72733) {
		t.Fatalf("Outcome Total = %v, want $727.33", out.Total)
	}
	if out.Kind != Sooner || !out.Finish.Before(out.Before) {
		t.Fatalf("Outcome with +$107.33 = %+v, want Sooner than %v", out, out.Before)
	}
	if _, err := area.SetPlan(t.Context(), "payoff", out.Total); err != nil {
		t.Fatal(err)
	}
	after, err := area.Goal(t.Context(), "payoff")
	ok(t, err)
	if after.Extra == nil || *after.Extra != usd(10733) {
		t.Errorf("after SetPlan Extra = %v, want $107.33", after.Extra)
	}
}

// Report Part A L1: Goals and Debt must name the same payoff month for a loan whose
// monthly payment for this month has already gone out (Marcus's car loan on Dec 27, 2026:
// +$400 May 2029, +$500 Feb 2029, +$1,000 Jun 2028, +$2,000 Nov 2027).
func TestDebtGoalAndDebtPageNameSamePayoffMonth(t *testing.T) {
	apr := 7.4
	// Balance after the Dec 15 payment of $620: $26,220 owed on Dec 27, 2026.
	car := loan("car", "Marcus's Car Loan", 2684000)
	car.InterestRateAPR, car.DueDayOfMonth, car.MinPayment = &apr, 15, usd(62000)
	goal := wish("payoff", time.Time{})
	goal.AccountID, goal.CreatedAt = "car", on(2025, 1, 10)
	goal.TargetAmount = usd(3800000)
	f := kerneltest.New(t)
	f.Clock.Set(on(2026, 12, 27))
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "checking", Name: "Checking", Type: domain.TypeChecking, Currency: "USD", OpeningBalance: usd(500000)},
		car,
	)
	kerneltest.Seed(t, f, kernel.Goals, goal)
	kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{
		ID: "dec-pay", AccountID: "car", Date: on(2026, 12, 15), Amount: usd(62000),
	})
	area := New(f.Kernel)
	for _, tc := range []struct {
		extra int64
		want  time.Time
	}{
		{0, on(2031, 2, 1)},
		{40000, on(2029, 5, 1)},
		{50000, on(2029, 2, 1)},
		{100000, on(2028, 6, 1)},
		{200000, on(2027, 11, 1)},
	} {
		extra := usd(tc.extra)
		out, err := area.Outcome(t.Context(), OutcomeAsk{GoalID: "payoff", Extra: &extra})
		ok(t, err)
		if !out.Finish.Equal(tc.want) {
			t.Errorf("+$%d: Goals finish = %s, want %s (matching Debt)", tc.extra/100, out.Finish.Format("Jan 2006"), tc.want.Format("Jan 2006"))
		}
	}
}

// A new rate that is saved and begins later counts from its day, for a goal as on Loans and Debt: the goal
// ends in the month of the schedule, and what a goal with a day asks for is enough for that day.
func TestADebtGoalCountsWithARateThatBeginsLater(t *testing.T) {
	apr := 4.0
	home := loan("home", "Home loan", 20000000)
	home.InterestRateAPR, home.DueDayOfMonth, home.MinPayment = &apr, 10, usd(120000)
	home = home.WithRateChange(6.5, on(2026, 7, 1))
	goal := wish("payoff", time.Time{})
	goal.AccountID, goal.CreatedAt, goal.TargetAmount = "home", on(2025, 1, 10), usd(20120000)
	f := kerneltest.New(t)
	f.Clock.Set(on(2026, 3, 20))
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "checking", Name: "Checking", Type: domain.TypeChecking, Currency: "USD", OpeningBalance: usd(500000)}, home)
	kerneltest.Seed(t, f, kernel.Goals, goal)
	kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: "pay", AccountID: "home", TransferAccountID: "checking", Date: on(2026, 3, 10), Amount: usd(120000)},
		domain.Transaction{ID: "paid", AccountID: "checking", TransferAccountID: "home", Date: on(2026, 3, 10), Amount: usd(-120000)})
	schedule, err := payoff.Amortize(payoff.Loan{Balance: 19880000, APRPercent: 4, Payment: 120000, First: on(2026, 4, 10), DueDay: 10,
		Later: []payoff.RateStep{{Payment: 4, APRPercent: 6.5}}})
	ok(t, err)
	last := schedule.Rows[len(schedule.Rows)-1].Date
	got, err := New(f.Kernel).Goal(t.Context(), "payoff")
	ok(t, err)
	if want := on(last.Year(), last.Month(), 1); !got.Finish.Equal(want) || last.Year() < 2058 {
		t.Errorf("the goal ends %s, the loan %s", got.Finish.Format("Jan 2006"), last.Format("Jan 2006"))
	}

	goal.TargetDate = on(2031, 3, 1)
	kerneltest.Seed(t, f, kernel.Goals, goal)
	got, err = New(f.Kernel).Goal(t.Context(), "payoff")
	ok(t, err)
	if got.Finish.After(on(2031, 3, 1)) || got.Finish.Before(on(2031, 1, 1)) {
		t.Errorf("it asks for %v a month and ends %s", got.Monthly, got.Finish.Format("Jan 2006"))
	}
}
