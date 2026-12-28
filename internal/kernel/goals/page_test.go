// SPDX-License-Identifier: MIT

package goals

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread/saving"
	"github.com/monstercameron/CashFlux/internal/money"
)

func on(year int, month time.Month, day int) time.Time {
	return time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
}

// household has $3,000 coming in and $2,000 going out each month, so $1,000 is left. Checking holds
// $5,000 and savings $5,000. It is March 18, 2026.
func household(t *testing.T, all ...domain.Goal) (*kerneltest.Fixture, service) {
	t.Helper()
	f := fixture(t, all...)
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "pay", Name: "Pay", Kind: domain.KindIncome},
		domain.Category{ID: "home", Name: "Home", Kind: domain.KindExpense, CategoryClass: domain.ClassFixed},
		domain.Category{ID: "car", Name: "Car repairs", Kind: domain.KindExpense, ParentID: "home"})
	kerneltest.Seed(t, f, kernel.Members, domain.Member{ID: "ann", Name: "Ann"}, domain.Member{ID: "ben", Name: "Ben"})
	var rows []domain.Transaction
	for i, month := range []time.Time{on(2025, 12, 1), on(2026, 1, 1), on(2026, 2, 1)} {
		id := string(rune('a' + i))
		rows = append(rows,
			domain.Transaction{ID: "pay-" + id, AccountID: "checking", CategoryID: "pay", Date: month, Amount: usd(300000)},
			domain.Transaction{ID: "rent-" + id, AccountID: "checking", CategoryID: "home", Date: month.AddDate(0, 0, 4), Amount: usd(-200000)})
	}
	kerneltest.Seed(t, f, kernel.Transactions, rows...)
	return f, service{f.Kernel}
}

// wish is a goal of $1,200 by a day. Until June 30 it needs $300 a month.
func wish(id string, day time.Time, set ...domain.GoalAllocation) domain.Goal {
	return domain.Goal{ID: id, Name: id, TargetAmount: usd(120000), CurrentAmount: usd(0), TargetDate: day, Allocations: set, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared}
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

func rowsOf(page Page) map[string]Row {
	out := map[string]Row{}
	for _, group := range page.Groups {
		for _, row := range group.Rows {
			out[row.ID] = row
		}
	}
	return out
}

func TestEveryStandingHasOneMeaning(t *testing.T) {
	june := on(2026, 6, 30)
	late := wish("late", on(2026, 3, 17), at("savings", 100000))
	small := wish("small", june)
	small.MonthlyContribution = usd(1000)
	paused := wish("paused", june)
	paused.PausedUntil = on(2026, 5, 10)
	done := wish("done", june, at("savings", 120000))
	away := wish("away", june)
	away.Archived, away.FinishedOn = true, on(2026, 2, 2)
	open := wish("open", time.Time{})
	yen := wish("yen", june)
	yen.TargetAmount, yen.CurrentAmount = money.New(9000, "JPY"), money.New(100, "JPY")
	today := wish("today", on(2026, 3, 18), at("savings", 119900))
	_, area := household(t, late, small, paused, done, away, open, yen, today, wish("trip", june))

	page, err := area.Page(t.Context(), View{Finished: true})
	ok(t, err)
	want := map[string]Standing{"late": Late, "small": Behind, "paused": Paused, "done": Reached, "away": Finished,
		"open": NoDay, "yen": Unknown, "today": OnTrack, "trip": OnTrack}
	readings := map[string]Reading{
		"late": {Kind: ReadsShort, Amount: usd(20000)}, "small": {Kind: ReadsLacks, Amount: usd(29000)},
		"paused": {Kind: ReadsUntil, Day: on(2026, 5, 10)}, "done": {Kind: ReadsReached}, "away": {Kind: ReadsFinished, Day: on(2026, 2, 2)},
		"open": {Kind: ReadsToGo, Amount: usd(120000)}, "yen": {Kind: ReadsOpen}, "today": {Kind: ReadsMonth, Amount: usd(100)},
		"trip": {Kind: ReadsMonth, Amount: usd(30000)}}
	rows := rowsOf(page)
	for id, standing := range want {
		same(t, id, rows[id].Standing, standing)
		same(t, id+" reads", rows[id].Reading, readings[id])
	}
	var kinds []GroupKind
	for _, group := range page.Groups {
		kinds = append(kinds, group.Kind)
	}
	same(t, "groups", kinds, []GroupKind{LookGroup, TrackGroup, NoDayGroup, PausedGroup, ReachedGroup, FinishedGroup})
	same(t, "the late one comes first", page.Groups[0].Rows[0].ID, "late")
	same(t, "concerns", []ConcernKind{page.Concerns[0].Kind, page.Concerns[1].Kind, page.Concerns[2].Kind}, []ConcernKind{ConcernLate, ConcernBehind, ConcernUnrated})
	same(t, "the late one can have this month as its day", page.Concerns[0].NewDay, on(2026, 3, 31))
	same(t, "yen", page.Concerns[2].Currencies, []string{"JPY"})
	same(t, "the sum names what it leaves out", page.Opening.Amount, kernel.Total{Amount: usd(51100), Missing: []string{"JPY"}})
	same(t, "case", page.Opening.Case, Open)
	if !page.CanOrder || !page.CanSetAside || !page.HasFinished || !page.CanEdit {
		t.Errorf("got %+v", page)
	}
	if row := rows["late"]; row.Percent != 83 || row.Expected != 0 || *row.Have != usd(100000) {
		t.Errorf("got %+v", row)
	}
}

func TestTheOpeningAnswersThePage(t *testing.T) {
	june := on(2026, 6, 30)
	entry := func(g domain.Goal, amount int64) domain.Goal {
		g.Contributions = append(g.Contributions, domain.GoalContribution{ID: "e-" + g.ID, AccountID: "savings", Amount: usd(amount), At: on(2026, 3, 2)})
		return g
	}
	steps := domain.Goal{ID: "steps", Name: "Papers", Kind: domain.GoalKindMilestone, TargetAmount: usd(0), CurrentAmount: usd(0)}
	paused := wish("trip", june)
	paused.PausedUntil = on(2026, 5, 1)
	yen := wish("yen", june)
	yen.TargetAmount, yen.CurrentAmount = money.New(9000, "JPY"), money.New(100, "JPY")
	huge := wish("huge", june)
	huge.TargetAmount = usd(4 * 1200000)
	for name, c := range map[string]struct {
		goals  []domain.Goal
		want   Case
		amount int64
	}{
		"nothing yet":       {[]domain.Goal{wish("trip", june)}, Open, 30000},
		"some of it":        {[]domain.Goal{entry(wish("trip", june, at("savings", 10000)), 10000)}, Partly, 20000},
		"all of it":         {[]domain.Goal{entry(wish("trip", june, at("savings", 30000)), 30000)}, Done, 30000},
		"without a plan":    {[]domain.Goal{wish("trip", time.Time{}, at("savings", 5000))}, NoPlan, 5000},
		"reached":           {[]domain.Goal{wish("trip", june, at("savings", 120000))}, AllReached, 0},
		"paused":            {[]domain.Goal{paused}, AllPaused, 0},
		"no rate":           {[]domain.Goal{yen}, NoRate, 0},
		"more than is free": {[]domain.Goal{huge}, Lacking, 1200000 - 1000000},
		"not about money":   {[]domain.Goal{steps}, OtherKinds, 0},
	} {
		_, area := household(t, c.goals...)
		page, err := area.Page(t.Context(), View{})
		ok(t, err)
		if page.Opening.Case != c.want || page.Opening.Amount.Amount.Amount != c.amount {
			t.Errorf("%s: got %+v", name, page.Opening)
		}
		if free := map[Case]int64{Open: 1000000, Partly: 990000, Lacking: 1000000}[c.want]; page.Opening.Free.Amount != free {
			t.Errorf("%s: %v is free, want %d", name, page.Opening.Free, free)
		}
		// $10,000 less the $300 the goal asks for, whether they are set aside yet or not.
		if left := map[Case]int64{Open: 970000, Partly: 970000, Done: 970000}[c.want]; page.Opening.Spendable.Amount != left {
			t.Errorf("%s: %v can be spent, want %d", name, page.Opening.Spendable, left)
		}
	}
	_, area := household(t)
	page, err := area.Page(t.Context(), View{})
	if err != nil || page.Opening != nil || page.Groups != nil {
		t.Errorf("without goals: %+v, %v", page, err)
	}
}

// A bill that names no account has to be paid all the same. The page says the same is free as Home,
// proposes no more than that, and never more than the accounts have (#712).
func TestFreeIsWhatHomeSays(t *testing.T) {
	june := on(2026, 6, 30)
	big := inSavings(wish("big", june), 1)
	big.TargetAmount = usd(4 * 490000)
	small := inSavings(wish("small", june), 2)
	small.AccountID = "checking"
	f, area := household(t, big, small)
	kerneltest.Seed(t, f, kernel.Recurring, domain.Recurring{ID: "gym", Label: "Gym", Amount: usd(-22000), Cadence: domain.CadenceMonthly, NextDue: on(2026, 3, 25)})
	page, err := area.Page(t.Context(), View{})
	ok(t, err)
	spend, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (saving.ToSpend, error) {
		b, err := saving.Read(r, f.Kernel.Now())
		if err != nil {
			return saving.ToSpend{}, err
		}
		return b.ToSpend(saving.View{})
	})
	ok(t, err)
	if page.Opening.Spendable != spend.Left.Amount || page.Opening.Spendable != usd(1000000-22000-490000-30000) {
		t.Errorf("Goals says %v can be spent, Home %v", page.Opening.Spendable, spend.Left.Amount)
	}
	home := spend.Left.Amount.Amount + spend.Goals.Amount.Amount
	if page.Opening.Case != Open || page.Opening.Free.Amount != home || home != 1000000-22000 {
		t.Errorf("Goals says %v is free, Home %d", page.Opening.Free, home)
	}
	got := propose(t, area, ProposalAsk{})
	same(t, "enough", amountsIn(got), map[string]int64{"big": 490000, "small": 30000})
	same(t, "free", got.Free, kernel.Total{Amount: usd(home)})
	// $700 left in checking and $4,900 in savings make $5,380 after the gym, and the first goal takes $4,900.
	put(t, f, domain.Transaction{ID: "roof", AccountID: "checking", CategoryID: "home", Date: f.Today(), Amount: usd(-430000)},
		domain.Transaction{ID: "tiles", AccountID: "savings", CategoryID: "home", Date: f.Today(), Amount: usd(-10000)})
	got = propose(t, area, ProposalAsk{})
	same(t, "less than the accounts have", amountsIn(got), map[string]int64{"big": 490000, "small": 30000})
	put(t, f, domain.Transaction{ID: "door", AccountID: "checking", CategoryID: "home", Date: f.Today(), Amount: usd(-40000)})
	got = propose(t, area, ProposalAsk{})
	same(t, "what is left after the bill", amountsIn(got), map[string]int64{"big": 490000, "small": 8000})
	if got.Case != ProposalLacking || got.Total.Amount != got.Free.Amount || got.Lacking.Amount != usd(22000) {
		t.Errorf("got %+v", got)
	}
	got = propose(t, area, ProposalAsk{Amounts: map[string]*money.Money{"small": some(20000)}})
	same(t, "what is typed stays", amountsIn(got), map[string]int64{"big": 478000, "small": 20000})
}

func TestPlacesAndViews(t *testing.T) {
	june := on(2026, 6, 30)
	ann := wish("ann's", june, at("savings", 40000))
	ann.OwnerID, ann.Scope = "ann", domain.ScopeIndividual
	both := wish("ours", june, at("savings", 10000), at("checking", 20000))
	both.CurrentAmount, both.AccountID = usd(700), "savings"
	// What was paid off a loan is no money that is anywhere, and nobody knows where that of a goal
	// without an account is.
	loan, cash := wish("loan", june), wish("cash", june)
	loan.CurrentAmount, loan.AccountID, loan.OwnerID = usd(90000), "car loan", "ben"
	cash.CurrentAmount, cash.OwnerID = usd(80000), "ben"
	f, area := household(t, ann, both, loan, cash)
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "car loan", Name: "Car loan", Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD", OpeningBalance: usd(-100000)})
	page, err := area.Page(t.Context(), View{})
	ok(t, err)
	same(t, "members", page.Members, []Choice{{ID: "ann", Name: "Ann"}, {ID: "ben", Name: "Ben"}})
	same(t, "places", page.Places, []Place{
		{AccountID: "checking", Account: "Checking", Amount: kernel.Total{Amount: usd(20000)}, Free: some(480000), Goals: []Share{{"ours", "ours", usd(20000)}}},
		{AccountID: "savings", Account: "Savings", Amount: kernel.Total{Amount: usd(50000)}, Free: some(450000), Goals: []Share{{"ann's", "ann's", usd(40000)}, {"ours", "ours", usd(10000)}}},
		{Amount: kernel.Total{Amount: usd(700)}, Goals: []Share{{"ours", "ours", usd(700)}}},
	})
	for view, want := range map[View][]string{
		{MemberID: "ann"}: {"ann's", "ours"}, {MemberID: Household}: {"ours"}, {AccountID: "checking"}: {"ours"}, {MemberID: "ben"}: {"loan", "cash", "ours"},
	} {
		page, err := area.Page(t.Context(), view)
		ok(t, err)
		if rows := rowsOf(page); len(rows) != len(want) || (len(want) > 0 && rows[want[0]].ID == "") {
			t.Errorf("%+v shows %v, want %v", view, rows, want)
		}
	}
	page, err = area.Page(t.Context(), View{AccountID: "savings"})
	ok(t, err)
	if o := page.Opening; o.Case != InAccount || o.Amount.Amount != usd(50000) || o.Free != usd(450000) || o.Account != "Savings" {
		t.Errorf("got %+v", o)
	}
	// The savings account pays a bill larger than what is not set aside there.
	f.Broken("more is set aside in savings than there is", integrity.CheckReserved)
	put(t, f, domain.Transaction{ID: "roof", AccountID: "savings", CategoryID: "home", Date: f.Today(), Amount: usd(-470000)})
	page, err = area.Page(t.Context(), View{AccountID: "savings"})
	ok(t, err)
	if page.Opening.Case != OverAccount || page.Opening.Balance != usd(30000) || *page.Places[0].Over != usd(20000) || page.Places[0].Free.Amount != 0 {
		t.Errorf("got %+v and %+v", page.Opening, page.Places)
	}
	same(t, "concern", page.Concerns[0].Kind, ConcernOverbooked)
	page, err = area.Page(t.Context(), View{MemberID: "ann"})
	ok(t, err)
	same(t, "named", page.Opening.Member, "Ann")
}

// Of two accounts that hold less than what is set aside there, the one that lacks the most is said first, whatever the
// accounts are called.
func TestTheAccountThatLacksTheMostIsFirst(t *testing.T) {
	f, area := household(t, wish("trip", on(2026, 12, 1), at("checking", 50000), at("savings", 50000)))
	f.Broken("more is set aside than there is", integrity.CheckReserved)
	page, err := area.Page(t.Context(), View{})
	ok(t, err)
	for _, place := range page.Places {
		left := int64(45000)
		if place.AccountID == "savings" {
			left = 30000
		}
		put(t, f, domain.Transaction{ID: "out-" + place.AccountID, AccountID: place.AccountID, CategoryID: "home", Date: f.Today(), Amount: usd(left - 50000 - place.Free.Amount)})
	}
	page, err = area.Page(t.Context(), View{})
	ok(t, err)
	var over []string
	for _, c := range page.Concerns {
		if c.Kind == ConcernOverbooked {
			over = append(over, c.AccountID+" "+c.Free.String())
		}
	}
	same(t, "the accounts", over, []string{"savings " + usd(30000).String(), "checking " + usd(45000).String()})
}

func TestOneGoal(t *testing.T) {
	june := on(2026, 6, 30)
	goal := wish("trip", june, at("savings", 65000))
	goal.CreatedAt, goal.OwnerID, goal.Scope, goal.AccountID, goal.CategoryID, goal.IsSinkingFund = on(2025, 12, 1), "ann", domain.ScopeIndividual, "savings", "car", true
	goal.CurrentAmount = usd(5000)
	goal.Contributions = []domain.GoalContribution{
		{Amount: usd(5000), At: on(2025, 12, 5)},
		{ID: "one", AccountID: "savings", Amount: usd(40000), At: on(2026, 1, 9)},
		{ID: "two", AccountID: "savings", Amount: usd(35000), At: on(2026, 3, 3), RoundUp: true},
	}
	goal.Moves = []domain.GoalMove{
		{Kind: domain.GoalMoveSpent, Day: on(2026, 2, 5), AccountID: "savings", Amount: usd(10000), TransactionID: "t", Payee: "Garage"},
		{ID: "loc", Kind: domain.GoalMoveLocated, Day: on(2026, 2, 6), AccountID: "savings", Amount: usd(1)}}
	f, area := household(t, goal, wish("other", june))
	kerneltest.Seed(t, f, kernel.Tasks,
		domain.Task{ID: "book", Title: "Book", Status: domain.StatusOpen, RelatedType: domain.RelatedGoal, RelatedID: "trip"})
	got, err := area.Goal(t.Context(), "trip")
	ok(t, err)
	if got.Owner != "Ann" || got.Account != "Savings" || got.Category != "Car repairs" || got.OpenSteps != 1 || got.Steps != nil {
		t.Errorf("names: %+v", got)
	}
	// It had $350 when March began, so it needs $850 in four months: $212.50, which it has.
	same(t, "part", got.Monthly, some(21250))
	same(t, "reading", got.Reading, Reading{Kind: ReadsDone})
	same(t, "lacks", got.Left, some(50000))
	same(t, "finish", got.Finish, on(2026, 6, 1))
	same(t, "past", got.Past, []DayAmount{{on(2025, 12, 31), usd(5000)}, {on(2026, 1, 31), usd(45000)}, {on(2026, 2, 28), usd(35000)}, {on(2026, 3, 18), usd(70000)}})
	same(t, "ahead", got.Ahead, []DayAmount{{on(2026, 3, 18), usd(70000)}, {on(2026, 3, 31), usd(70000)}, {on(2026, 4, 30), usd(91250)}, {on(2026, 5, 31), usd(112500)}, {on(2026, 6, 30), usd(120000)}})
	// December asked for $1,200 in 7 months and got $50. January asked for $1,150 in 6. February got nothing.
	if got.MonthsMet != 1 || got.Months != 3 {
		t.Errorf("met %d of %d", got.MonthsMet, got.Months)
	}
	var kinds []EntryKind
	for _, e := range got.Entries {
		kinds = append(kinds, e.Kind)
	}
	same(t, "entries", kinds, []EntryKind{EntryRoundUp, EntrySpent, EntryAside, EntryBefore})
	if e := got.Entries[1]; e.Amount != usd(-10000) || e.Payee != "Garage" || e.CanTakeBack || !got.Entries[0].CanTakeBack {
		t.Errorf("got %+v", e)
	}
	same(t, "places", got.Places, []Held{{"savings", "Savings", usd(65000)}, {Amount: usd(5000)}})
	same(t, "loose", got.Loose, some(5000))
	same(t, "holders", got.Holders, []Holder{
		{AccountID: "savings", Account: "Savings", Free: usd(435000), Left: some(50000)},
		{AccountID: "checking", Account: "Checking", Free: usd(500000), Left: some(50000)}})
	if _, err := area.Goal(t.Context(), "gone"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("got %v", err)
	}
	form := got.Form
	receipt, err := area.Edit(t.Context(), Edit{Draft: form.Draft, Stamp: form.Stamp})
	if err != nil || receipt.Changed() {
		t.Errorf("saving a form as it is changed %+v, %v", receipt, err)
	}
}

func TestAGoalThatIsBehind(t *testing.T) {
	june := on(2026, 6, 30)
	first := wish("first", june)
	first.TargetAmount, first.FundingOrder = usd(320000), 1 // $800 a month
	second := wish("second", june)
	second.FundingOrder = 2 // $300 a month, and $200 is left
	_, area := household(t, first, second)
	got, err := area.Goal(t.Context(), "second")
	ok(t, err)
	same(t, "standing", got.Standing, Behind)
	same(t, "left for it", got.Free, some(20000))
	same(t, "concern", got.Concern, &Concern{Kind: ConcernBehind, GoalID: "second", Goal: "second", Amount: usd(30000), Free: usd(20000), Day: june})
	same(t, "with $200", got.Finish, on(2026, 8, 1))
	same(t, "with what it needs", got.Needed[len(got.Needed)-1], DayAmount{june, usd(120000)})
	if got, err = area.Goal(t.Context(), "first"); err != nil || got.Standing != OnTrack || got.Needed != nil {
		t.Errorf("got %+v, %v", got, err)
	}
	page, err := area.Page(t.Context(), View{})
	ok(t, err)
	if page.Opening == nil || page.Opening.Behind != 1 {
		t.Errorf("Opening.Behind = %+v, want 1", page.Opening)
	}
}

func TestOpeningCountsBehindGoalsWhenDone(t *testing.T) {
	june := on(2026, 6, 30)
	funded := func(g domain.Goal, amount int64) domain.Goal {
		g.Contributions = append(g.Contributions, domain.GoalContribution{ID: "e-" + g.ID, AccountID: "savings", Amount: usd(amount), At: on(2026, 3, 2)})
		return g
	}
	first := funded(wish("first", june, at("savings", 80000)), 80000)
	first.TargetAmount, first.FundingOrder = usd(320000), 1 // $800 a month, funded this month
	second := funded(wish("second", june, at("savings", 30000)), 30000)
	second.FundingOrder = 2 // $300 a month, funded this month, yet only $200 left in a usual month
	_, area := household(t, first, second)
	page, err := area.Page(t.Context(), View{})
	ok(t, err)
	if page.Opening == nil || page.Opening.Case != Done || page.Opening.Behind != 1 || !page.Opening.Spendable.IsPositive() {
		t.Fatalf("got Opening %+v, want Case=Done Behind=1 Spendable>0", page.Opening)
	}
}

func TestGoalsThatAreNotAboutMoney(t *testing.T) {
	zero := usd(0)
	steps := domain.Goal{ID: "steps", Name: "Papers", Kind: domain.GoalKindChecklist, TargetAmount: zero, CurrentAmount: zero, TargetDate: on(2026, 3, 1)}
	once := domain.Goal{ID: "once", Name: "Will", Kind: domain.GoalKindMilestone, TargetAmount: zero, CurrentAmount: zero}
	often := domain.Goal{ID: "often", Name: "Quiet days", Kind: domain.GoalKindHabit, HabitTarget: 5, HabitCadence: domain.CadenceWeekly, TargetAmount: zero, CurrentAmount: zero,
		CheckIns: []time.Time{on(2026, 3, 3), on(2026, 3, 10), on(2026, 3, 17)}}
	f, area := household(t, steps, once, often)
	kerneltest.Seed(t, f, kernel.Tasks,
		domain.Task{ID: "a", Title: "Find them", Status: domain.StatusDone, RelatedType: domain.RelatedGoal, RelatedID: "steps"},
		domain.Task{ID: "b", Title: "Copy them", Status: domain.StatusOpen, RelatedType: domain.RelatedGoal, RelatedID: "steps"})
	got, err := area.Goal(t.Context(), "steps")
	ok(t, err)
	if got.Standing != Late || got.Done != 1 || got.Count != 2 || len(got.Steps) != 2 || got.Steps[0].Done {
		t.Errorf("got %+v", got)
	}
	got, err = area.Goal(t.Context(), "often")
	ok(t, err)
	same(t, "streak", got.Reading, Reading{Kind: ReadsStreak, Count: 3})
	_, err = area.CheckIn(t.Context(), "often")
	ok(t, err)
	again, err := area.CheckIn(t.Context(), "often")
	if err != nil || again.Changed() || len(stored(t, f, "often").CheckIns) != 4 {
		t.Errorf("a second one the same day: %+v, %v", again, err)
	}
	_, err = area.SetDone(t.Context(), "once", true)
	ok(t, err)
	if got, err = area.Goal(t.Context(), "once"); err != nil || got.Standing != Reached {
		t.Errorf("got %v, %v", got.Standing, err)
	}
	_, err = area.SetDone(t.Context(), "once", false)
	ok(t, err)
	_, err = area.SetDone(t.Context(), "often", true)
	refused(t, err, "goal "+ProblemKind)
	_, err = area.CheckIn(t.Context(), "once")
	refused(t, err, "goal "+ProblemKind)
	page, err := area.Page(t.Context(), View{})
	ok(t, err)
	if page.Opening.Case != OtherKinds || page.Opening.Count != 3 || page.Opening.Done != 0 || page.CanSetAside {
		t.Errorf("got %+v", page.Opening)
	}
}

func TestDoneOpeningKeepsMissingCurrenciesAndMonthOfRejectsMalformed(t *testing.T) {
	if got := monthOf(domain.GoalMonthTotal{Month: "bad"}); !got.IsZero() {
		t.Errorf("monthOf(bad) = %v, want zero", got)
	}
	done := wish("done", on(2026, 6, 30), at("savings", 30000))
	done.Contributions = []domain.GoalContribution{{ID: "c1", AccountID: "savings", At: on(2026, 3, 18), Amount: usd(30000)}}
	unrated := wish("unrated", on(2026, 6, 30))
	unrated.TargetAmount = money.New(10000, "JPY")
	unrated.CurrentAmount = money.New(1000, "JPY")
	f, area := household(t, done, unrated)
	f.Unreadable("goal in JPY has no exchange rate")
	page, err := area.Page(t.Context(), View{})
	ok(t, err)
	if page.Opening.Case != Done {
		t.Fatalf("case = %v, want done", page.Opening.Case)
	}
	same(t, "missing", page.Opening.Amount.Missing, []string{"JPY"})
}

func TestRoundUpProposalSurfacesMissingCurrency(t *testing.T) {
	goal := wish("trip", on(2026, 6, 30))
	f, area := household(t, goal)
	f.Unreadable("transaction in CHF has no exchange rate")
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "chfcard", Name: "Swiss Card", Currency: "CHF"})
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "coffee", AccountID: "checking", Date: on(2026, 3, 18), Amount: money.New(-325, "USD")},
		domain.Transaction{ID: "lunch", AccountID: "chfcard", Date: on(2026, 3, 18), Amount: money.New(-950, "CHF")},
	)
	_, err := area.SetRoundUps(t.Context(), RoundUpRule{On: true, GoalID: "trip"})
	ok(t, err)
	prop, err := area.Proposal(t.Context(), ProposalAsk{ID: "p1"})
	ok(t, err)
	if prop.RoundUp == nil {
		t.Fatal("expected RoundUp in proposal")
	}
	same(t, "roundup missing", prop.RoundUp.Missing, []string{"CHF"})
}

func TestMinInt64MoveDoesNotPanic(t *testing.T) {
	minMove := domain.GoalMove{Kind: domain.GoalMoveOut, Day: on(2026, 3, 18), Amount: money.New(-1<<63, "USD")}
	goal := wish("edge", on(2026, 6, 30))
	goal.Moves = []domain.GoalMove{minMove}
	if _, err := flows(goal); !errors.Is(err, money.ErrOverflow) {
		t.Errorf("flows(MinInt64) err = %v, want ErrOverflow", err)
	}
}
