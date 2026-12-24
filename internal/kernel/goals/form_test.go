// SPDX-License-Identifier: MIT

package goals

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/customfields"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/roundups"
	"github.com/monstercameron/CashFlux/internal/smoothing"
)

func draft() Draft {
	return Draft{ID: "new", Name: " Japan ", Measure: Money, Currency: "USD", Target: some(120000), Day: on(2026, 6, 30), OwnerID: Shared}
}

func TestAddingAGoal(t *testing.T) {
	f, area := household(t, wish("later", on(2027, 1, 31)))
	kerneltest.Seed(t, f, kernel.CustomFields, customfields.Def{ID: "f", EntityType: "goal", Key: "with", Label: "With whom", Type: customfields.TypeText})
	d := draft()
	growth := 250
	d.Monthly, d.Growth, d.AccountID, d.CategoryID, d.Note, d.OwnerID = some(20000), &growth, "savings", "car", "soon", "ben"
	d.Custom, d.Idea = map[string]any{"with": "Ann"}, IdeaEmergency
	_, err := area.Add(t.Context(), d)
	ok(t, err)
	goal := stored(t, f, "new")
	if goal.Name != "Japan" || !goal.IsSinkingFund || goal.FundingOrder != 2 || goal.Scope != domain.ScopeIndividual || !goal.CurrentAmount.IsZero() || goal.Contributions != nil {
		t.Errorf("got %+v", goal)
	}
	again, err := area.Add(t.Context(), d)
	if err != nil || again.Changed() {
		t.Errorf("sent twice: %+v, %v", again, err)
	}
	got, err := area.Goal(t.Context(), "new")
	ok(t, err)
	d.Name = "Japan"
	same(t, "the form shows what was typed", got.Form.Draft, d)

	edit := Edit{Draft: got.Form.Draft, Stamp: got.Form.Stamp}
	edit.Name, edit.CategoryID, edit.Monthly, edit.Custom = "Kyoto", "", nil, nil
	_, err = area.Edit(t.Context(), edit)
	ok(t, err)
	if goal = stored(t, f, "new"); goal.Name != "Kyoto" || goal.IsSinkingFund || goal.MonthlyContribution.Amount != 0 || goal.Custom != nil || goal.FundingOrder != 2 {
		t.Errorf("got %+v", goal)
	}
	if _, err = area.Edit(t.Context(), edit); !errors.Is(err, kernel.ErrConflict) {
		t.Errorf("an old form was saved: %v", err)
	}
}

func TestWhatAFormMayNotSay(t *testing.T) {
	_, area := household(t)
	zero, much := 0, 3001
	for want, change := range map[string]func(*Draft){
		"name " + ProblemName:         func(d *Draft) { d.Name = " " },
		"measure " + ProblemMeasure:   func(d *Draft) { d.Measure = "luck" },
		"target " + ProblemTarget:     func(d *Draft) { d.Target = some(0) },
		"monthly " + ProblemMonthly:   func(d *Draft) { d.Monthly = some(0) },
		"currency " + ProblemCurrency: func(d *Draft) { d.Currency, d.Target = "JPY", ptr(money.New(1, "JPY")) },
		"day " + ProblemPast:          func(d *Draft) { d.Day = on(2026, 3, 17) },
		"owner " + ProblemOwner:       func(d *Draft) { d.OwnerID = "gone" },
		"growth " + ProblemGrowth:     func(d *Draft) { d.Growth = &much },
		"category " + ProblemCategory: func(d *Draft) { d.CategoryID = "pay" },
		"count " + ProblemCount:       func(d *Draft) { d.Measure, d.Count, d.Rhythm = Checks, &zero, Weekly },
		"rhythm " + ProblemRhythm:     func(d *Draft) { d.Measure, d.Count, d.Rhythm = Checks, ptr(3), "daily" },
	} {
		d := draft()
		change(&d)
		_, err := area.Add(t.Context(), d)
		refused(t, err, want)
	}
	d := draft()
	d.AccountID = "gone"
	if _, err := area.Add(t.Context(), d); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("got %v", err)
	}
}

func TestChangingHowAGoalIsMeasured(t *testing.T) {
	f, area := household(t, wish("trip", time.Time{}, at("savings", 100)), wish("empty", time.Time{}))
	kerneltest.Seed(t, f, kernel.CustomFields, customfields.Def{ID: "f", EntityType: "goal", Key: "rank", Label: "Rank", Type: customfields.TypeNumber})
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "card", Name: "Card", Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD", OpeningBalance: usd(0)})
	form := func(id string) Edit {
		got, err := area.Goal(t.Context(), id)
		ok(t, err)
		return Edit{Draft: got.Form.Draft, Stamp: got.Form.Stamp}
	}
	edit := form("trip")
	edit.Measure = Steps
	_, err := area.Edit(t.Context(), edit)
	refused(t, err, "measure "+ProblemMeasure)
	edit = form("trip")
	edit.Currency, edit.AccountID, edit.Custom = "EUR", "card", map[string]any{"rank": "high"}
	_, err = area.Edit(t.Context(), edit)
	refused(t, err, "currency "+ProblemCurrency, "target "+ProblemTarget, "account "+ProblemFreeFirst, "custom.rank "+ProblemCustom)
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "cabin", Name: "Cabin", Class: domain.ClassAsset, Type: domain.TypeProperty, Currency: "USD", OpeningBalance: usd(5)})
	edit = form("trip")
	edit.AccountID = "cabin"
	_, err = area.Edit(t.Context(), edit)
	refused(t, err, "account "+ProblemAccount)
	edit = form("empty")
	edit.Measure, edit.Count, edit.Rhythm = Checks, ptr(12), Monthly
	_, err = area.Edit(t.Context(), edit)
	ok(t, err)
	got := form("empty")
	if got.Measure != Checks || *got.Count != 12 || got.Rhythm != Monthly || got.Target != nil {
		t.Errorf("got %+v", got)
	}
}

func bill() domain.Goal {
	g := wish("bill", on(2026, 6, 30))
	g.Custom = map[string]any{smoothing.GoalCustomKey: "insurance"}
	return g
}

func TestTheGoalOfABillChangesOverThere(t *testing.T) {
	_, area := household(t, bill())
	got, err := area.Goal(t.Context(), "bill")
	ok(t, err)
	if got.Bill == nil || got.Bill.ID != "insurance" {
		t.Fatalf("got %+v", got.Bill)
	}
	for name, change := range map[string]func() error{
		"edit": func() error {
			_, err := area.Edit(t.Context(), Edit{Draft: got.Form.Draft, Stamp: got.Form.Stamp})
			return err
		},
		"remove": func() error { _, err := area.Remove(t.Context(), "bill"); return err },
		"plan":   func() error { _, err := area.SetPlan(t.Context(), "bill", nil); return err },
		"day":    func() error { _, err := area.SetDay(t.Context(), "bill", time.Time{}); return err },
	} {
		t.Run(name, func(t *testing.T) { refused(t, change(), "goal "+ProblemBill) })
	}
}

func TestPlansDaysAndPauses(t *testing.T) {
	f, area := household(t, wish("trip", on(2026, 6, 30)))
	change := func(receipt kernel.Receipt, err error) domain.Goal {
		t.Helper()
		ok(t, err)
		return stored(t, f, "trip")
	}
	if g := change(area.SetPlan(t.Context(), "trip", some(5000))); g.MonthlyContribution != usd(5000) {
		t.Errorf("got %v", g.MonthlyContribution)
	}
	if g := change(area.SetPlan(t.Context(), "trip", nil)); g.MonthlyContribution.Amount != 0 {
		t.Errorf("got %v", g.MonthlyContribution)
	}
	_, err := area.SetPlan(t.Context(), "trip", some(0))
	refused(t, err, "monthly "+ProblemMonthly)
	_, err = area.SetPlan(t.Context(), "trip", euros(4))
	refused(t, err, "monthly "+ProblemCurrency)
	if g := change(area.SetDay(t.Context(), "trip", f.Today())); !g.TargetDate.Equal(f.Today()) {
		t.Errorf("got %v", g.TargetDate)
	}
	_, err = area.SetDay(t.Context(), "trip", on(2026, 3, 17))
	refused(t, err, "day "+ProblemPast)
	if g := change(area.SetDay(t.Context(), "trip", time.Time{})); !g.TargetDate.IsZero() {
		t.Errorf("got %v", g.TargetDate)
	}
	_, err = area.Pause(t.Context(), "trip", f.Today())
	refused(t, err, "until "+ProblemPause)
	if g := change(area.Pause(t.Context(), "trip", on(2026, 9, 1))); !g.PausedUntil.Equal(on(2026, 9, 1)) || len(g.Pauses) != 1 {
		t.Errorf("got %+v", g)
	}
	if g := change(area.Resume(t.Context(), "trip")); !g.PausedUntil.IsZero() {
		t.Errorf("got %+v", g)
	}
	if again, err := area.Resume(t.Context(), "trip"); err != nil || again.Changed() {
		t.Errorf("got %+v, %v", again, err)
	}
	if _, err := area.SetPhoto(t.Context(), "trip", "gone"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("got %v", err)
	}
	kerneltest.Seed(t, f, kernel.Artifacts, domain.Artifact{ID: "photo", Name: "Beach", MIME: "image/jpeg"})
	if g := change(area.SetPhoto(t.Context(), "trip", "photo")); g.GoalImageArtifactID != "photo" {
		t.Errorf("got %v", g.GoalImageArtifactID)
	}
	if g := change(area.SetPhoto(t.Context(), "trip", "")); g.GoalImageArtifactID != "" {
		t.Errorf("got %v", g.GoalImageArtifactID)
	}
}

// Money of a goal that is put away is free again (#592).
func TestPuttingAGoalAwayFreesItsMoney(t *testing.T) {
	old := wish("old", time.Time{}, at("savings", 7000))
	old.Archived = true
	loose := wish("loose", time.Time{})
	loose.CurrentAmount = usd(300)
	f, area := household(t, wish("trip", on(2026, 6, 30), at("savings", 40000), at("checking", 100)), old, loose)
	freed, err := area.Finish(t.Context(), "trip")
	ok(t, err)
	same(t, "freed", freed.Amount, &kernel.Total{Amount: usd(40100)})
	goal := stored(t, f, "trip")
	if !goal.Archived || len(goal.Allocations) != 0 || !goal.FinishedOn.Equal(f.Today()) || len(goal.Moves) != 2 {
		t.Errorf("got %+v", goal)
	}
	_, err = area.SetPlan(t.Context(), "trip", nil)
	refused(t, err, "goal "+ProblemFinished)
	_, err = area.Reopen(t.Context(), "trip")
	ok(t, err)
	if goal = stored(t, f, "trip"); goal.Archived || !goal.FinishedOn.IsZero() || goal.Allocations != nil {
		t.Errorf("got %+v", goal)
	}
	if freed, err = area.Finish(t.Context(), "old"); err != nil || freed.Amount.Amount != usd(7000) || len(stored(t, f, "old").Allocations) != 0 {
		t.Errorf("one of an older version: %+v, %v", freed, err)
	}
	if freed, err = area.Finish(t.Context(), "loose"); err != nil || freed.Amount != nil || stored(t, f, "loose").CurrentAmount != usd(300) {
		t.Errorf("got %+v, %v", freed, err)
	}
	if _, err := area.Finish(t.Context(), "gone"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("got %v", err)
	}
}

func TestRemovingAGoalLeavesNoTrace(t *testing.T) {
	f, area := household(t, wish("trip", on(2026, 6, 30), at("savings", 40000)))
	kerneltest.Seed(t, f, kernel.Tasks, domain.Task{ID: "t", Title: "Book", RelatedType: domain.RelatedGoal, RelatedID: "trip"}, domain.Task{ID: "u", Title: "Other"})
	kerneltest.Seed(t, f, kernel.Budgets, domain.Budget{ID: "b", Name: "Trips", CategoryID: "car", Limit: usd(100), LinkedGoalID: "trip", TargetKind: domain.TargetByDate})
	marked := bought(f, "x", 1, 100)
	marked.GoalID = "trip"
	put(t, f, marked)
	_, err := area.SetRoundUps(t.Context(), RoundUpRule{On: true, GoalID: "trip"})
	ok(t, err)
	freed, err := area.Remove(t.Context(), "trip")
	ok(t, err)
	same(t, "freed", freed.Amount, &kernel.Total{Amount: usd(40000)})
	for _, txn := range kerneltest.All(t, f, kernel.Transactions) {
		if txn.GoalID != "" {
			t.Errorf("%s still names it", txn.ID)
		}
	}
	if task := kerneltest.All(t, f, kernel.Tasks)[0]; task.RelatedID != "" {
		t.Errorf("got %+v", task)
	}
	if b := kerneltest.All(t, f, kernel.Budgets)[0]; b.LinkedGoalID != "" || b.TargetKind != domain.TargetNone {
		t.Errorf("got %+v", b)
	}
	if got, err := area.RoundUps(t.Context()); err != nil || got.Rule.On || got.Rule.GoalID != "" {
		t.Errorf("got %+v, %v", got, err)
	}
	if _, err := area.Remove(t.Context(), "trip"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("got %v", err)
	}
	if _, err := f.Undo(t.Context(), freed.Receipt); err != nil || len(kerneltest.All(t, f, kernel.Goals)) != 1 {
		t.Errorf("undo: %v", err)
	}
}

func TestAViewerChangesNothing(t *testing.T) {
	f, area := household(t, wish("trip", on(2026, 6, 30)))
	f.Identity.Become(domain.RoleViewer)
	for name, change := range map[string]func() error{
		"add":       func() error { _, err := area.Add(t.Context(), draft()); return err },
		"finish":    func() error { _, err := area.Finish(t.Context(), "trip"); return err },
		"remove":    func() error { _, err := area.Remove(t.Context(), "trip"); return err },
		"order":     func() error { _, err := area.SetOrder(t.Context(), []string{"trip"}); return err },
		"round-ups": func() error { _, err := area.SetRoundUps(t.Context(), RoundUpRule{}); return err },
		"all":       func() error { _, err := area.SetAsideAll(t.Context(), Plan{ID: "x"}); return err },
	} {
		if err := change(); !errors.Is(err, kernel.ErrForbidden) {
			t.Errorf("%s: %v", name, err)
		}
	}
	page, err := area.Page(t.Context(), View{})
	if err != nil || page.CanEdit {
		t.Errorf("got %+v, %v", page, err)
	}
}

func TestChoices(t *testing.T) {
	f, area := household(t)
	withEuroAccount(t, f, 1.1)
	got, err := area.Choices(t.Context())
	ok(t, err)
	same(t, "currencies", got.Currencies, []string{"USD", "EUR"})
	same(t, "members", got.Members, []Choice{{"ann", "Ann"}, {"ben", "Ben"}})
	same(t, "accounts", got.Accounts, []Choice{{"checking", "Checking"}, {"euro", "Euro"}, {"savings", "Savings"}})
	same(t, "categories", got.Categories, []Choice{{"home", "Home"}, {"car", "Home > Car repairs"}})
	if len(got.Ideas) != 9 || !got.Ideas[0].Day.IsZero() || !got.Ideas[1].Day.Equal(on(2026, 9, 30)) || got.Ideas[4].CategoryID != "car" {
		t.Errorf("got %+v", got.Ideas)
	}
}

func TestPreviewingATransfer(t *testing.T) {
	f, area := household(t, wish("trip", on(2026, 6, 30)))
	withEuroAccount(t, f, 1.1)
	got, err := area.PreviewSetAside(t.Context(), SetAside{FromID: "checking", AccountID: "euro", Amount: euros(10000)})
	ok(t, err)
	same(t, "balances", got, []AccountAfter{{"Checking", usd(500000), usd(489000)}, {"Euro", *euros(50000), *euros(60000)}})
	for name, aside := range map[string]SetAside{
		"no transfer":        {AccountID: "savings", Amount: some(1)},
		"no amount":          {FromID: "checking", AccountID: "savings"},
		"the same account":   {FromID: "savings", AccountID: "savings", Amount: some(1)},
		"the other currency": {FromID: "checking", AccountID: "savings", Amount: euros(1)},
	} {
		if got, err := area.PreviewSetAside(t.Context(), aside); got != nil || err != nil {
			t.Errorf("%s: %v, %v", name, got, err)
		}
	}
	if _, err := area.PreviewSetAside(t.Context(), SetAside{FromID: "gone", AccountID: "savings", Amount: some(1)}); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("got %v", err)
	}
}

func TestOutcomes(t *testing.T) {
	june := on(2026, 6, 30)
	f, area := household(t, wish("trip", june), wish("open", time.Time{}))
	outcome := func(asked OutcomeAsk) Outcome {
		t.Helper()
		got, err := area.Outcome(t.Context(), asked)
		ok(t, err)
		return got
	}
	june1 := on(2026, 6, 1)
	same(t, "sooner", outcome(OutcomeAsk{GoalID: "trip", Monthly: some(60000)}),
		Outcome{Kind: Sooner, Monthly: some(30000), Finish: on(2026, 4, 1), Before: june1, Months: 2})
	same(t, "later", outcome(OutcomeAsk{GoalID: "trip", Monthly: some(20000)}),
		Outcome{Kind: Later, Monthly: some(30000), Finish: on(2026, 8, 1), Before: june1, Months: 2})
	same(t, "same", outcome(OutcomeAsk{GoalID: "trip", Monthly: some(31000)}).Kind, Same)
	same(t, "too much", outcome(OutcomeAsk{GoalID: "trip", Monthly: some(110000)}).TooMuch, some(10000))
	same(t, "a pause", outcome(OutcomeAsk{GoalID: "trip", PausedUntil: on(2026, 5, 1)}).Kind, Same)
	same(t, "a pause that is over", outcome(OutcomeAsk{GoalID: "trip", PausedUntil: f.Today()}), Outcome{})
	same(t, "nothing", outcome(OutcomeAsk{GoalID: "trip"}), Outcome{})
	same(t, "zero", outcome(OutcomeAsk{GoalID: "trip", Monthly: some(0)}).Kind, Never)
	same(t, "a cent a month", outcome(OutcomeAsk{GoalID: "open", Monthly: some(1)}).Kind, Never)
	same(t, "nothing to compare", outcome(OutcomeAsk{GoalID: "open", Monthly: some(60000)}).Kind, ReachedIn)
	if _, err := area.Outcome(t.Context(), OutcomeAsk{GoalID: "gone"}); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("got %v", err)
	}
	d := draft()
	same(t, "a new goal", outcome(OutcomeAsk{Draft: &d}), Outcome{Kind: ReachedIn, Monthly: some(30000), Finish: june1})
	for day, risky := range map[time.Time]bool{{}: false, june: true, on(2029, 3, 17): true, on(2029, 3, 18): false} {
		grows := draft()
		grows.Day, grows.Growth = day, ptr(500)
		if got := outcome(OutcomeAsk{Draft: &grows}).GrowthRisky; got != risky {
			t.Errorf("growth until %v is risky: %t", day, got)
		}
		grows.Growth = ptr(0)
		if outcome(OutcomeAsk{Draft: &grows}).GrowthRisky {
			t.Errorf("no growth until %v is risky", day)
		}
	}
	d.Idea, d.Target = IdeaEmergency, nil
	same(t, "basics", outcome(OutcomeAsk{Draft: &d}), Outcome{Basics: &Basics{usd(200000), usd(600000), usd(1200000)}})
	d.Currency = "JPY"
	same(t, "without a rate", outcome(OutcomeAsk{Draft: &d}), Outcome{})
	d.Measure = Once
	same(t, "not about money", outcome(OutcomeAsk{Draft: &d}), Outcome{})
	d = draft()
	d.ID, d.Target = "trip", some(240000)
	same(t, "a changed goal", outcome(OutcomeAsk{Draft: &d}), Outcome{Kind: Same, Monthly: some(60000), Finish: june1, Before: june1})
}

func TestOrders(t *testing.T) {
	june := on(2026, 6, 30)
	first, second := wish("first", june), wish("second", june)
	first.TargetAmount = usd(320000) // $800 a month of the $1,000 that is left
	yen := wish("yen", time.Time{})
	yen.TargetAmount, yen.CurrentAmount = money.New(9000, "JPY"), money.New(0, "JPY")
	f, area := household(t, first, second, yen, wish("done", june, at("savings", 120000)))
	_, err := area.SetOrder(t.Context(), []string{"first", "second", "first"})
	ok(t, err)
	got, err := area.Order(t.Context(), nil)
	ok(t, err)
	same(t, "today", got, []Ordered{
		{GoalID: "first", Goal: "first", ToGo: some(320000), Monthly: some(80000), Finish: on(2026, 6, 1), Was: on(2026, 6, 1)},
		{GoalID: "second", Goal: "second", ToGo: some(120000), Monthly: some(30000), Finish: on(2026, 8, 1), Was: on(2026, 8, 1)},
		{GoalID: "yen", Goal: "yen"}})
	got, err = area.Order(t.Context(), []string{"second", "gone", "done"})
	ok(t, err)
	same(t, "tried", got[:2], []Ordered{
		{GoalID: "second", Goal: "second", ToGo: some(120000), Monthly: some(30000), Finish: on(2026, 6, 1), Changed: true, Was: on(2026, 8, 1)},
		{GoalID: "first", Goal: "first", ToGo: some(320000), Monthly: some(80000), Finish: on(2026, 7, 1), Changed: true, Was: on(2026, 6, 1)}})
	receipt, err := area.SetOrder(t.Context(), []string{"second"})
	ok(t, err)
	if stored(t, f, "second").FundingOrder != 1 || stored(t, f, "first").FundingOrder != 2 {
		t.Errorf("got %+v", receipt)
	}
	if again, err := area.SetOrder(t.Context(), []string{"second"}); err != nil || again.Changed() {
		t.Errorf("got %+v, %v", again, err)
	}
}

func TestTheRuleIsKeptAsOlderVersionsReadIt(t *testing.T) {
	f, area := household(t, wish("trip", on(2026, 6, 30)))
	_, err := do(t, f, func(tx *kernel.Tx) error {
		return kernel.SetValue(tx, kernel.Values, roundups.RuleKey, `{"enabled":true,"targetGoalId":"trip","cadence":"weekly","accountIds":["checking"],"lastSweepStamp":"2026-03-10T10:00:00Z"}`)
	})
	ok(t, err)
	put(t, f, bought(f, "old", 8, 150), bought(f, "new", 7, 150))
	got, err := area.RoundUps(t.Context())
	if err != nil || got.Amount.Amount != usd(50) || !got.Since.Equal(on(2026, 3, 11)) || !reflect.DeepEqual(got.Rule.AccountIDs, []string{"checking"}) {
		t.Errorf("got %+v, %v", got, err)
	}
}
