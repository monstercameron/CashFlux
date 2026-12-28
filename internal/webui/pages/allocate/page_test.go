// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package allocate_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/testkit"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/allocation"
	"github.com/monstercameron/CashFlux/internal/kernel/events"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/money"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/allocate"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// fake is the example whose commands also commit something real, so that a test can undo them. It
// remembers what it was asked to do.
type fake struct {
	ask atomic.Value
	allocation.API
	events events.API

	mu     sync.Mutex
	calls  []string
	shares []allocation.Share
	rules  []allocation.Rules
	mixes  []allocation.Mix
	refuse error                  // what the next command answers
	edit   func(*allocation.Plan) // changes what Plan returns
}

func newFake(app *webuitest.App) *fake {
	return &fake{API: page.MadeUp(), events: events.New(app.Kernel)}
}

// lastAsk is what the page asked for last.
func (f *fake) lastAsk() allocation.Ask {
	ask, _ := f.ask.Load().(allocation.Ask)
	return ask
}

func (f *fake) Plan(ctx context.Context, ask allocation.Ask) (allocation.Plan, error) {
	f.ask.Store(ask)
	plan, err := f.API.Plan(ctx, ask)
	plan.Places = slices.Clone(plan.Places)
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.edit != nil {
		f.edit(&plan)
	}
	return plan, err
}

// command notes a call and answers with a receipt that the kernel can undo.
func (f *fake) command(ctx context.Context, call string, do func() (kernel.Receipt, error)) (kernel.Receipt, error) {
	f.mu.Lock()
	refuse := f.refuse
	f.calls, f.refuse = append(f.calls, call), nil
	f.mu.Unlock()
	if refuse != nil {
		return kernel.Receipt{}, refuse
	}
	if _, err := do(); err != nil {
		return kernel.Receipt{}, err
	}
	added, err := f.events.Add(ctx, events.Draft{ID: kernel.NewID(), Name: call, FirstDay: time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)})
	return added.Receipt, err
}

func (f *fake) Share(ctx context.Context, share allocation.Share) (kernel.Receipt, error) {
	f.mu.Lock()
	f.shares = append(f.shares, share)
	f.mu.Unlock()
	return f.command(ctx, "share", func() (kernel.Receipt, error) { return f.API.Share(ctx, share) })
}

func (f *fake) Transferred(ctx context.Context, id string, stamp kernel.Stamp) (kernel.Receipt, error) {
	return f.command(ctx, "transferred "+id, func() (kernel.Receipt, error) { return f.API.Transferred(ctx, id, stamp) })
}

func (f *fake) Forget(ctx context.Context, id string, stamp kernel.Stamp) (kernel.Receipt, error) {
	return f.command(ctx, "forget "+id, func() (kernel.Receipt, error) { return f.API.Forget(ctx, id, stamp) })
}

func (f *fake) LeaveOut(ctx context.Context, id string, out bool) (kernel.Receipt, error) {
	call := "back " + id
	if out {
		call = "out " + id
	}
	return f.command(ctx, call, func() (kernel.Receipt, error) { return f.API.LeaveOut(ctx, id, out) })
}

func (f *fake) SetRules(ctx context.Context, rules allocation.Rules) (kernel.Receipt, error) {
	f.mu.Lock()
	f.rules = append(f.rules, rules)
	f.mu.Unlock()
	return f.command(ctx, "rules", func() (kernel.Receipt, error) { return f.API.SetRules(ctx, rules) })
}

// Rules has the mixes that somebody saved, as those of the kernel have.
func (f *fake) Rules(ctx context.Context) (allocation.RulesForm, error) {
	form, err := f.API.Rules(ctx)
	f.mu.Lock()
	defer f.mu.Unlock()
	form.Mixes = append(slices.Clone(form.Mixes), f.mixes...)
	return form, err
}

func (f *fake) AddMix(ctx context.Context, mix allocation.Mix) (kernel.Receipt, error) {
	f.mu.Lock()
	f.mixes = append(f.mixes, mix)
	f.mu.Unlock()
	return f.command(ctx, "mix", func() (kernel.Receipt, error) { return f.API.AddMix(ctx, mix) })
}

func (f *fake) refuseNext(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.refuse = err
}

func (f *fake) called(call string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Contains(f.calls, call)
}

func open(t *testing.T, app *webuitest.App, api allocation.API, address string) *webuitest.Screen {
	t.Helper()
	return app.Open(t, "/allocate", address, page.Page(api, goals.New(app.Kernel)), page.Copy)
}

func has(s *webuitest.Screen, text string) func() bool {
	return func() bool { return strings.Contains(s.Text(), text) }
}

func hasNot(s *webuitest.Screen, text string) func() bool {
	return func() bool { return !strings.Contains(s.Text(), text) }
}

func usd(cents int64) money.Money { return money.New(cents, "USD") }

func pointer[T any](v T) *T { return &v }

func TestAnswers(t *testing.T) {
	rate, err := money.NewRate(687_5, 100_00_0)
	if err != nil {
		t.Fatal(err)
	}
	debt := allocation.Place{ID: "account:loan", Name: "Loan", Kind: allocation.Debt, Does: allocation.Transfer, Rate: &rate, Gets: pointer(usd(500_00))}
	bank := allocation.Place{ID: "account:bank", Name: "Bank", Kind: allocation.Cash, Does: allocation.Transfer, Rate: &rate, Gets: pointer(usd(500_00))}
	plain := allocation.Place{ID: "account:bank", Name: "Bank", Kind: allocation.Cash, Does: allocation.Transfer, Gets: pointer(usd(500_00))}
	goal := allocation.Place{ID: "goal:trip", Name: "Trip", Kind: allocation.Goal, Does: allocation.SetAside, Lacks: pointer(usd(900_00)), Gets: pointer(usd(190_00))}
	dated := goal
	dated.Day = time.Date(2026, time.June, 30, 0, 0, 0, 0, time.UTC)
	stays := func(p allocation.Place) allocation.Place { p.Does = allocation.Stay; return p }
	part := debt
	part.Gets = pointer(usd(310_00))

	for name, test := range map[string]struct {
		opening allocation.Opening
		rest    int64
		want    string
	}{
		"next debt":          {allocation.Opening{Case: allocation.CaseNext, First: &debt}, 0, "Your next money does most on Loan, which costs you 6.875% a year."},
		"next account":       {allocation.Opening{Case: allocation.CaseNext, First: &bank}, 0, "Your next money does most in Bank, where it earns 6.875% a year."},
		"next without rate":  {allocation.Opening{Case: allocation.CaseNext, First: &plain}, 0, "Your next money does most in Bank."},
		"next goal":          {allocation.Opening{Case: allocation.CaseNext, First: &dated}, 0, "Your next money does most for Trip, which needs $900 more by Jun 30"},
		"next open goal":     {allocation.Opening{Case: allocation.CaseNext, First: &goal}, 0, "Your next money does most for Trip, which needs $900 more."},
		"one debt":           {allocation.Opening{Case: allocation.CaseOne, First: &debt}, 0, "Put all $500 towards Loan."},
		"one account":        {allocation.Opening{Case: allocation.CaseOne, First: &bank}, 0, "Put all $500 into Bank."},
		"one goal":           {allocation.Opening{Case: allocation.CaseOne, First: &goal}, 0, "Set all $190 aside for Trip."},
		"one stays":          {allocation.Opening{Case: allocation.CaseOne, First: pointer(stays(bank))}, 0, "Leave the $500 in Bank, where it earns 6.875% a year."},
		"one stays, no rate": {allocation.Opening{Case: allocation.CaseOne, First: pointer(stays(plain))}, 0, "Leave the $500 in Bank."},
		"two":                {allocation.Opening{Case: allocation.CaseTwo, First: &part, Second: &goal}, 0, "Loan comes first with $310 of $500, then Trip with $190."},
		"many":               {allocation.Opening{Case: allocation.CaseMany, First: &part, Second: &goal, More: 3}, 0, "Loan comes first with $310 of $500. 3 more places share the rest."},
		"rest":               {allocation.Opening{Case: allocation.CaseOne, First: &part}, 190_00, "$190 stays where it is."},
		"none":               {allocation.Opening{Case: allocation.CaseNone}, 500_00, "Nothing needs the $500 right now. Leave it where it is."},
		"all left out":       {allocation.Opening{Case: allocation.CaseLeftOut}, 0, "You left out every place."},
		"all left out rates": {allocation.Opening{Case: allocation.CaseLeftOut, Missing: []string{"JPY"}}, 0, "No place can be used right now because exchange rates are missing."},
		"no exchange rate":   {allocation.Opening{Case: allocation.CaseNext, First: &debt, Missing: []string{"CHF", "SEK"}}, 0, "Places in CHF and SEK are left out for want of an exchange rate."},
	} {
		t.Run(name, func(t *testing.T) {
			app := webuitest.New(t)
			api := newFake(app)
			api.edit = func(p *allocation.Plan) {
				p.Opening, p.Rest, p.Amount = test.opening, usd(test.rest), pointer(usd(500_00))
				if test.opening.Case == allocation.CaseNext {
					p.Source = nil // with money to share out from, the amount comes first
				}
			}
			s := open(t, app, api, "/allocate?amount=500.00")
			s.WaitFor("the answer", has(s, test.want))
		})
	}
}

func TestConcerns(t *testing.T) {
	for name, test := range map[string]struct {
		concern      allocation.Concern
		text, action string
	}{
		"short":  {allocation.Concern{Kind: allocation.ConcernShort, Amount: usd(120_00), Use: pointer(usd(380_00))}, "Everyday Checking has $1,980 free, $120 less than that.", "Use $380"},
		"spoken": {allocation.Concern{Kind: allocation.ConcernSpoken, Amount: usd(140_00), Until: time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC), Use: pointer(usd(360_00))}, "Bills and goals need $140 of this by Dec 31.", "Use $360"},
		"savings": {allocation.Concern{Kind: allocation.ConcernSpoken, Amount: usd(140_00), Savings: pointer(usd(140_00)), Until: time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC), Use: pointer(usd(360_00))},
			"$140 of this is set aside to be moved to savings. It stays yours, but it is more than you can spend until Dec 31.", "Use $360"},
		"both": {allocation.Concern{Kind: allocation.ConcernSpoken, Amount: usd(140_00), Savings: pointer(usd(40_00)), Until: time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC), Use: pointer(usd(360_00))},
			"Bills and goals need $100 of this by Dec 31. Another $40 is set aside to be moved to savings.", "Use $360"},
		"keep": {allocation.Concern{Kind: allocation.ConcernKeep, Amount: usd(410_00), Use: pointer(usd(410_00))}, "You want to keep $500 in cash. After bills and goals this would leave $410.", "Use $410"},
	} {
		t.Run(name, func(t *testing.T) {
			app := webuitest.New(t)
			api := newFake(app)
			api.edit = func(p *allocation.Plan) { p.Concern = &test.concern }
			s := open(t, app, api, "/allocate?amount=500.00")
			s.WaitFor("the concern", has(s, test.text))
			s.Press("button", test.action)
			used, _ := strings.CutPrefix(test.action, "Use $")
			s.WaitFor("the amount in the field", func() bool { return s.Field("How much?").Value() == used+".00" })
		})
	}
	t.Run("goals", func(t *testing.T) {
		app := webuitest.New(t)
		api := newFake(app)
		api.edit = func(p *allocation.Plan) {
			p.Concern = &allocation.Concern{Kind: allocation.ConcernGoals, Amount: usd(350_00)}
		}
		s := open(t, app, api, "/allocate")
		s.WaitFor("the concern", has(s, "Your goals still need $350 this month. That is already kept back."))
		if href, _ := s.Find("link", "Set aside").Attr("href"); href != "/goals?open=aside" {
			t.Errorf("the way to Goals goes to %q", href)
		}
	})
}

// An amount that was worked out without the chosen parts drops them, or the next warning is about them.
func TestTheSuggestedAmountDropsPartsThatDoNotFit(t *testing.T) {
	for _, anew := range []bool{false, true} {
		app := webuitest.New(t)
		api := newFake(app)
		var last allocation.Ask
		api.edit = func(p *allocation.Plan) {
			p.Concern = &allocation.Concern{Kind: allocation.ConcernShort, Amount: usd(120_00), Use: pointer(usd(380_00)), Anew: anew}
		}
		s := open(t, app, api, "/allocate?amount=500.00&set=goal%253Atrip%3D150.00")
		s.Press("button", "Use $380")
		s.WaitFor("the amount in the field", func() bool { return s.Field("How much?").Value() == "380.00" })
		s.WaitFor("the plan for it", func() bool {
			last = api.lastAsk()
			return last.Amount != nil && *last.Amount == usd(380_00)
		})
		if kept := len(last.Fixed) > 0; kept == anew {
			t.Errorf("worked out anew %t, and the chosen parts are %v", anew, last.Fixed)
		}
	}
}

// The rules say what they do with the money: the next step of Fix my finances is served before the
// way to split counts.
func TestWhatTheSplitDoes(t *testing.T) {
	for _, test := range []struct {
		split allocation.Split
		step  bool
		want  string
	}{
		{allocation.Each, false, "Every place gets a part, and what comes first the most."},
		{allocation.Order, false, "Each place gets all it can take before the next one gets anything."},
		{allocation.Each, true, "Your next step gets all it can take first. The other places each get a part of what is left."},
		{allocation.Order, true, "Your next step gets all it can take first, then each other place in turn."},
	} {
		app := webuitest.New(t)
		api := newFake(app)
		api.edit = func(p *allocation.Plan) {
			p.Rules.Split = test.split
			for i := range p.Places {
				p.Places[i].InPlan = test.step && i == 0
			}
		}
		s := open(t, app, api, "/allocate")
		s.WaitFor("what the split does", has(s, test.want))
	}
}

func TestEmpty(t *testing.T) {
	app := webuitest.New(t)
	s := open(t, app, newFake(app), "/allocate?member=sam")
	s.WaitFor("the empty page", has(s, "Add a place for your money"))
	s.Find("link", "Add account")
	s.Find("link", "Add goal")
}

func TestNothingToShareFrom(t *testing.T) {
	app := webuitest.New(t)
	s := open(t, app, newFake(app), "/allocate?member=kim&amount=500")
	s.WaitFor("what is missing", has(s, "Add a cash or savings account to share out money from it."))
	if strings.Contains(s.Text(), "Share out $") {
		t.Error("money from nowhere can be shared out")
	}
}

const free = "You have $1,412 free, and Sapphire Card comes first."

// Whoever opens the page finds all that is free shared out already.
func TestThePageBeginsWithWhatIsFree(t *testing.T) {
	app := webuitest.New(t)
	s := open(t, app, newFake(app), "/allocate")
	s.WaitFor("the answer", has(s, free))
	s.WaitFor("the picture", has(s, "All of $1,412 finds a place"))
	s.WaitFor("the amount in the field", func() bool { return s.Field("How much?").Value() == "1412.00" })
	s.Find("button", "Share out $1,412")
	if strings.Contains(s.Text(), "of it is in") {
		t.Error("the page tells how much of all is in the account that has all of it")
	}
	s.Field("Where is it now?").Change("rainy")
	s.WaitFor("what this account has of it", has(s, "$1,200 of it is in Rainy Day Savings."))
	s.Find("button", "Share out $1,200")
	s.Field("Where is it now?").Change("reise")
	s.WaitFor("what is shared out in euros", has(s, "This page shares out €340 from Reisekonto."))
}

func TestNothingFree(t *testing.T) {
	for kind, want := range map[allocation.ShortKind]string{
		allocation.ShortBills: "Nothing is free. Your bills need $80 more than you have.",
		allocation.ShortAside: "Nothing is free. Your bills need $80 of what is set aside for goals.",
		allocation.ShortGoals: "Nothing is free. Your goals still need $80 more this month.",
		allocation.ShortKeep:  "Nothing is free. You are $80 short of the cash you want to keep.",
		"":                    "Nothing is free to share out right now.",
	} {
		app := webuitest.New(t)
		api := newFake(app)
		api.edit = func(p *allocation.Plan) {
			p.Available, p.Spendable, p.Amount = usd(0), usd(0), nil
			p.Opening.Case = allocation.CaseNext
			p.Concern = &allocation.Concern{Kind: allocation.ConcernGoals, Amount: usd(80_00)}
			if kind != "" {
				p.Short = &allocation.Short{Kind: kind, Amount: usd(80_00)}
			}
		}
		s := open(t, app, api, "/allocate")
		s.WaitFor("the answer", has(s, want))
		s.WaitFor("what comes first", has(s, "When there is money again, Sapphire Card comes first."))
		if strings.Contains(s.Text(), "Share out $") {
			t.Errorf("%q: something can be shared out", kind)
		}
		if said := strings.Contains(s.Text(), "Your goals still need $80 this month."); said != (kind == "") {
			t.Errorf("%q: what the goals need stands there: %v", kind, said)
		}
	}
}

func TestTypingAnAmount(t *testing.T) {
	app := webuitest.New(t)
	s := open(t, app, newFake(app), "/allocate")
	s.WaitFor("what is free", has(s, free))
	s.Fill("How much?", "1,000")
	s.WaitFor("the split", has(s, "of $1,000. 6 more places share the rest."))
	if got := s.Field("How much?").Value(); got != "1,000" {
		t.Errorf("what was typed became %q", got)
	}
	for _, wrong := range []string{"1,5,0", "0,125", "-3", "0", "ten"} {
		s.Fill("How much?", wrong)
		s.WaitFor("the message about "+wrong, has(s, "Enter an amount above zero, such as 500."))
		if !has(s, "of $1,000.")() {
			t.Errorf("%q took the last split away", wrong)
		}
	}
	// The comma of a phone keypad stands before the decimals.
	s.Fill("How much?", "750,50")
	s.WaitFor("the split of an amount with a comma", has(s, "of $750.50."))
	s.Fill("How much?", "800")
	s.WaitFor("the split of another amount", has(s, "of $800."))
	s.Press("button", "Use $1,412 from Everyday Checking")
	s.WaitFor("all that is free", has(s, free))
	s.WaitFor("the amount in the field", func() bool { return s.Field("How much?").Value() == "1412.00" })
}

// parts are the amounts in the picture, the whole first.
func parts(s *webuitest.Screen) []string {
	var out []string
	for _, end := range s.QueryAll(`[data-showpiece="split"] li`) {
		out = append(out, end.Text())
	}
	return out
}

func TestChangingTheAmountOfAPlace(t *testing.T) {
	app := webuitest.New(t)
	api := newFake(app)
	s := open(t, app, api, "/allocate?amount=500.00")
	s.WaitFor("the slider of what comes first", func() bool { return len(s.QueryAll(`input[type="range"]`)) == 1 })
	s.WaitFor("its reason", has(s, "It costs you 22% a year, more than any other place earns."))
	before := parts(s)
	s.Press("button", "Give Sapphire Card more")
	s.WaitFor("the picture with more", func() bool { return !slices.Equal(parts(s), before) })
	s.WaitFor("the amount of the card", has(s, "$150.00"))
	s.Press("button", "Share out $500")
	s.WaitFor("the message", has(s, "Shared out $500"))
	api.mu.Lock()
	asked := api.shares[0].Ask.Fixed
	api.mu.Unlock()
	if len(asked) != 1 || !asked["account:sapphire"].Equal(usd(150_00)) {
		t.Errorf("shared out with %v", asked)
	}
}

func TestChoosingAnotherPlaceInThePicture(t *testing.T) {
	app := webuitest.New(t)
	s := open(t, app, newFake(app), "/allocate?amount=500.00")
	s.WaitFor("the places", func() bool { return len(s.QueryAll(`[data-end="goal:trip"]`)) == 1 })
	off := func() bool { _, off := s.Find("button", "Share it again").Attr("disabled"); return off }
	if !off() {
		t.Error("there is nothing to share again yet")
	}
	s.QueryAll(`[data-end="goal:trip"]`)[0].Click()
	s.WaitFor("its reason", has(s, "It needs $900 more by Jun 30"))
	s.Press("button", "Give Trip to Portugal less")
	s.WaitFor("the amount of the trip", has(s, "$50.00"))
	s.Press("button", "Share it again")
	s.WaitFor("the amount as it was", has(s, "$74.47"))
	s.WaitFor("no amount that was chosen", off)
}

func TestAmountsThatNoLongerFit(t *testing.T) {
	app := webuitest.New(t)
	s := open(t, app, newFake(app), "/allocate?amount=100.00&set=goal%253Atrip%3D150.00")
	s.WaitFor("the reason", has(s, "The amounts you chose no longer fit."))
	if _, off := s.Find("button", "Share out $100").Attr("disabled"); !off {
		t.Error("they can be shared out")
	}
	s.Press("button", "Share it again")
	s.WaitFor("the picture", has(s, "All of $100 finds a place"))
}

func TestAnotherAccount(t *testing.T) {
	app := webuitest.New(t)
	s := open(t, app, newFake(app), "/allocate?amount=100.00&account=reise")
	s.WaitFor("euros", has(s, "of €100."))
	s.Field("Where is it now?").Change("everyday")
	s.WaitFor("dollars", has(s, "of $100."))
}

func TestShareOut(t *testing.T) {
	app := webuitest.New(t)
	api := newFake(app)
	s := open(t, app, api, "/allocate?amount=500.00")
	s.WaitFor("what a person has to do", has(s, "You make the transfers yourself"))
	api.refuseNext(kernel.ErrConflict)
	s.Press("button", "Share out $500")
	s.WaitFor("the change", has(s, "Something changed. Look at the amounts again."))
	s.Press("button", "Share out $500")
	s.WaitFor("the message", has(s, "Shared out $500"))
	s.WaitFor("what is free now", has(s, free))
	s.Press("button", "Undo")
	s.WaitFor("the message of Undo", hasNot(s, "Shared out $500"))

	api.mu.Lock()
	defer api.mu.Unlock()
	if len(api.shares) != 2 {
		t.Fatalf("shared out %d times", len(api.shares))
	}
	first, second := api.shares[0], api.shares[1]
	if first.ID == "" || first.ID != second.ID {
		t.Errorf("the same split has the ids %q and %q", first.ID, second.ID)
	}
	if second.Ask.Amount == nil || !second.Ask.Amount.Equal(usd(500_00)) || second.Ask.FromAccountID != "everyday" || second.Stamp == "" {
		t.Errorf("asked for %+v", second)
	}
}

func TestTooMuchCannotBeSharedOut(t *testing.T) {
	app := webuitest.New(t)
	s := open(t, app, newFake(app), "/allocate?amount=5000.00")
	s.WaitFor("the reason", has(s, "Everyday Checking has $1,980 free, $3,020 less than that."))
	if _, off := s.Find("button", "Share out $5,000").Attr("disabled"); !off {
		t.Error("more than there is can be shared out")
	}
}

func TestLeaveOutAndBringBack(t *testing.T) {
	app := webuitest.New(t)
	api := newFake(app)
	s := open(t, app, api, "/allocate")
	s.Press("button", "More for Sapphire Card")
	s.Press("menuitem", "Leave it out")
	s.WaitFor("the message", has(s, "Sapphire Card left out"))
	s.WaitFor("the next place", has(s, "Trip to Portugal comes first."))
	s.WaitFor("the number", has(s, "Left out (5)"))
	s.Press("button", "Bring back Sapphire Card")
	s.WaitFor("the message", has(s, "Sapphire Card is back"))
	s.WaitFor("the place", has(s, free))
	if !api.called("out account:sapphire") || !api.called("back account:sapphire") {
		t.Errorf("the kernel was asked for %q", api.calls)
	}
}

func TestOnePlace(t *testing.T) {
	app := webuitest.New(t)
	api := newFake(app)
	s := open(t, app, api, "/allocate?amount=500.00&open=account:sapphire")
	s.WaitFor("the reason", has(s, "It costs you 22% a year, more than any other place earns."))
	s.WaitFor("the plan", has(s, "Fix my finances puts this step first for spare money."))
	s.WaitFor("the points", has(s, "What decides: 60 of 100"))
	s.WaitFor("the comparison", has(s, "If all $500 went there"))
	s.WaitFor("a year", has(s, "$110 a year"))
	if href, _ := s.Find("link", "Open the debt").Attr("href"); href != "/debt?open=sapphire" {
		t.Errorf("the debt is at %q", href)
	}
	s.Press("button", "Leave it out")
	s.WaitFor("the drawer to close", hasNot(s, "What decides"))
}

func TestPlaceThatIsGone(t *testing.T) {
	app := webuitest.New(t)
	s := open(t, app, newFake(app), "/allocate?open=goal:nobody")
	s.Press("button", "Close")
	s.WaitFor("the page", has(s, free))
}

func TestTransfersStillToMake(t *testing.T) {
	app := webuitest.New(t)
	api := newFake(app)
	s := open(t, app, api, "/allocate")
	s.WaitFor("where it comes from", has(s, "from Everyday Checking, since Dec 12"))
	s.WaitFor("the other currency", has(s, "Arrives as €138.89"))
	var links []string
	for _, link := range s.QueryAll("a") {
		if href, _ := link.Attr("href"); strings.Contains(href, "open=transfer") {
			links = append(links, href)
		}
	}
	if want := "/accounts?account=everyday&amount=200.00&extra=1&open=transfer&to=car"; !slices.Contains(links, want) {
		t.Errorf("the transfers lead to %q, not to %q", links, want)
	}
}

func TestTakingTransfersOffTheList(t *testing.T) {
	for entry, want := range map[string]struct{ said, call string }{
		"It is done":           {"Transfer to Car Loan done", "transferred w2"},
		"Take it off the list": {"Car Loan taken off the list", "forget w2"},
	} {
		app := webuitest.New(t)
		api := newFake(app)
		s := open(t, app, api, "/allocate")
		s.Press("button", "More for Car Loan")
		s.Press("menuitem", entry)
		s.WaitFor("the message", has(s, want.said))
		s.WaitFor("the row to go", hasNot(s, "since Dec 12"))
		if !api.called(want.call) {
			t.Errorf("the kernel was asked for %q", api.calls)
		}
	}
}

func TestChangeRules(t *testing.T) {
	app := webuitest.New(t)
	api := newFake(app)
	s := open(t, app, api, "/allocate?open=rules")
	s.WaitFor("the advice", has(s, "“Paying off debt” fits you: you owe money at 22% a year."))
	s.WaitFor("the cash", has(s, "You keep $500 in cash."))
	s.Field("What comes first").Change(allocation.MixDebt)
	s.Fill("No place gets more than", "0")
	api.refuseNext(&kernel.InvalidError{Problems: []kernel.Problem{{Field: "most", Code: allocation.ProblemMost}}})
	s.Press("button", "Save changes")
	s.WaitFor("the refused limit", func() bool { return len(s.QueryAll(`[aria-invalid="true"]`)) > 0 })
	s.Fill("No place gets more than", "250")
	s.Press("button", "Save changes")
	s.WaitFor("the message", has(s, "Changes saved"))
	s.WaitFor("the rules on the page", has(s, "Paying off debt"))
	api.mu.Lock()
	defer api.mu.Unlock()
	last := api.rules[len(api.rules)-1]
	if last.MixID != allocation.MixDebt || last.Most == nil || !last.Most.Equal(usd(250_00)) || last.Stamp == "" || len(last.Points) != 4 {
		t.Errorf("saved %+v", last)
	}
}

func TestOwnMix(t *testing.T) {
	app := webuitest.New(t)
	api := newFake(app)
	s := open(t, app, api, "/allocate?open=rules")
	s.WaitFor("the form", has(s, "Never take money from"))
	if strings.Contains(s.Text(), "Clears a debt") {
		t.Error("the weights show although a mix is chosen")
	}
	s.Field("What comes first").Change("")
	s.WaitFor("the weights", has(s, "Clears a debt"))
	s.Find("combobox", "Clears a debt").Change("40")
	s.Press("button", "Save changes")
	s.WaitFor("the message", has(s, "Changes saved"))
	s.WaitFor("the rules on the page", has(s, "Your own mix"))

	s.Press("button", "Change")
	s.Press("button", "Save as my own")
	s.WaitFor("the missing name", has(s, "Give it a name."))
	s.Fill("Name your mix", "Card first")
	s.Press("button", "Save as my own")
	s.WaitFor("the message", has(s, "Card first saved"))

	api.mu.Lock()
	defer api.mu.Unlock()
	if got, want := api.rules[0].Weights, (allocation.Weights{Interest: 10, Safe: 10, Access: 10, Debt: 40, Goal: 10}); api.rules[0].MixID != "" || got != want {
		t.Errorf("saved %q with %+v", api.rules[0].MixID, got)
	}
	if mix := api.mixes[0]; mix.ID == "" || mix.Name != "Card first" || mix.Weights.Debt != 40 {
		t.Errorf("named %+v", mix)
	}
}

func TestPoints(t *testing.T) {
	app := webuitest.New(t)
	api := newFake(app)
	s := open(t, app, api, "/allocate?open=rules")
	s.Press("button", "Change how safe places are")
	var safe *testkit.TestEl // Screen.Field cannot find an id with points in it
	s.WaitFor("the field", func() bool {
		for _, input := range s.QueryAll("input") {
			if id, _ := input.Attr("id"); strings.HasSuffix(id, "points.investment.safe") {
				safe = input
			}
		}
		return safe != nil
	})
	s.User.Clear(safe)
	s.User.Type(safe, "55")
	s.Press("button", "Save changes")
	s.WaitFor("the message", has(s, "Changes saved"))
	api.mu.Lock()
	defer api.mu.Unlock()
	if got := api.rules[0].Points; got[1] != (allocation.Points{Kind: allocation.Investment, Safe: 55, Access: 70}) || got[0].Safe != 100 {
		t.Errorf("saved %+v", got)
	}
}

func TestSomebodyElseChangedTheRules(t *testing.T) {
	app := webuitest.New(t)
	api := newFake(app)
	s := open(t, app, api, "/allocate?open=rules")
	s.Fill("No place gets more than", "250")
	api.refuseNext(kernel.ErrConflict)
	s.Press("button", "Save changes")
	s.WaitFor("the explanation", func() bool { return len(s.QueryAll(`[role="alert"]`)) > 0 })
	if got := s.Field("No place gets more than").Value(); got != "250" {
		t.Errorf("the form lost what was typed: %q", got)
	}
}

func TestViewersOnlyLook(t *testing.T) {
	for _, address := range []string{"/allocate?member=maya&amount=500.00", "/allocate?member=maya&open=rules", "/allocate?member=maya&open=points"} {
		app := webuitest.New(t)
		app.Identity.Become(domain.RoleViewer)
		s := open(t, app, newFake(app), address)
		s.WaitFor("the note", has(s, "You can look at this page, but not change it."))
		for _, word := range []string{"Share out $", "Leave it out", "Enter transfer", "Add its interest rate", "Save changes"} {
			if strings.Contains(s.Text(), word) {
				t.Errorf("%s offers a viewer %q", address, word)
			}
		}
	}
}

func TestFailureKeepsTheAmount(t *testing.T) {
	app := webuitest.New(t)
	s := open(t, app, broken{page.MadeUp()}, "/allocate?amount=500.00")
	s.WaitFor("a way to try again", func() bool { return strings.Contains(s.Text(), "Try again") })
}

type broken struct{ allocation.API }

func (broken) Plan(context.Context, allocation.Ask) (allocation.Plan, error) {
	return allocation.Plan{}, errors.New("the disk is gone")
}

type counting struct {
	allocation.API
	mu      sync.Mutex
	sources int
	trials  int
	plans   []allocation.Ask
}

func (c *counting) Sources(ctx context.Context, memberID string) ([]allocation.Source, error) {
	c.mu.Lock()
	c.sources++
	c.mu.Unlock()
	return c.API.Sources(ctx, memberID)
}

func (c *counting) Plan(ctx context.Context, ask allocation.Ask) (allocation.Plan, error) {
	c.mu.Lock()
	c.plans = append(c.plans, ask)
	c.mu.Unlock()
	return c.API.Plan(ctx, ask)
}

func (c *counting) Trial(ctx context.Context, ask allocation.Ask, placeID string) (allocation.Trial, error) {
	c.mu.Lock()
	c.trials++
	c.mu.Unlock()
	return c.API.Trial(ctx, ask, placeID)
}

func TestOpenUsesOnePlanCall(t *testing.T) {
	app := webuitest.New(t)
	api := &counting{API: newFake(app)}
	s := open(t, app, api, "/allocate")
	s.WaitFor("the answer", has(s, free))
	api.mu.Lock()
	defer api.mu.Unlock()
	if api.sources != 0 || len(api.plans) == 0 || api.trials != 0 {
		t.Errorf("opening /allocate called Sources=%d Plan=%d Trial=%d (%+v), want 0, >=1, 0", api.sources, len(api.plans), api.trials, api.plans)
	}
	t.Logf("opening /allocate called Sources=%d Plan=%d Trial=%d (%+v)", api.sources, len(api.plans), api.trials, api.plans)
}

func TestOpenDoesNotCallTrialUntilTouched(t *testing.T) {
	app := webuitest.New(t)
	api := &counting{API: newFake(app)}
	s := open(t, app, api, "/allocate?amount=500.00")
	s.WaitFor("the slider", func() bool { return len(s.QueryAll(`input[type="range"]`)) == 1 })
	api.mu.Lock()
	initialTrials := api.trials
	api.mu.Unlock()
	if initialTrials != 0 {
		t.Fatalf("expected 0 Trial calls before interaction, got %d", initialTrials)
	}
	s.Press("button", "Give Sapphire Card more")
	s.WaitFor("trial called and updated", func() bool {
		api.mu.Lock()
		n := api.trials
		api.mu.Unlock()
		return n > 0 && strings.Contains(s.Text(), "$150.00")
	})
}

func TestViewerEmptyStateHidesAddLinks(t *testing.T) {
	app := webuitest.New(t)
	api := newFake(app)
	api.edit = func(p *allocation.Plan) { p.CanEdit = false }
	s := open(t, app, api, "/allocate?member=sam")
	s.WaitFor("the empty page", has(s, "Add a place for your money"))
	for _, a := range s.QueryAll("a") {
		if text := strings.TrimSpace(a.Text()); text == "Add account" || text == "Add goal" {
			t.Errorf("empty state offers %q link to a viewer", text)
		}
	}
}

// Report Part A L4: a person who may only look is not offered "Set aside" on Allocate.
func TestViewerNotOfferedSetAsideOnConcernGoals(t *testing.T) {
	app := webuitest.New(t)
	api := newFake(app)
	api.edit = func(p *allocation.Plan) {
		p.CanEdit = false
		p.Short = nil
		p.Concern = &allocation.Concern{Kind: allocation.ConcernGoals, Amount: usd(250_00)}
	}
	s := open(t, app, api, "/allocate")
	s.WaitFor("goals concern notice", has(s, "$250"))
	for _, a := range s.QueryAll("a") {
		href, _ := a.Attr("href")
		if strings.TrimSpace(a.Text()) == "Set aside" || strings.Contains(href, "open=aside") {
			t.Errorf("viewer is offered Set aside link %q on Allocate", href)
		}
	}
}

func TestCustomWeightsHaveNoChooseOneAndSaveEditedValues(t *testing.T) {
	app := webuitest.New(t)
	api := newFake(app)
	s := open(t, app, api, "/allocate?open=rules")
	s.WaitFor("the rules drawer", has(s, "What comes first"))
	s.Field("What comes first").Change("")
	s.WaitFor("the weight dropdown", func() bool { return s.Find("combobox", "Interest") != nil })
	for _, opt := range s.QueryAll(`[role="dialog"] select option`) {
		if strings.TrimSpace(opt.Text()) == "Choose one" {
			t.Errorf("unexpected Choose one placeholder option in rules drawer")
		}
	}
	// Save custom mix mode once, then edit Interest without saving rules and click "Save as my own".
	s.Press("button", "Save changes")
	s.WaitFor("saved rules", has(s, "Changes saved"))
	s.Press("button", "Change")
	s.WaitFor("the weight dropdown", func() bool { return s.Find("combobox", "Interest") != nil })
	s.Find("combobox", "Interest").Change("40")
	s.Fill("Name your mix", "Custom test")
	s.Press("button", "Save as my own")
	s.WaitFor("saved mix", func() bool {
		api.mu.Lock()
		defer api.mu.Unlock()
		return len(api.mixes) == 1
	})
	api.mu.Lock()
	defer api.mu.Unlock()
	if got := api.mixes[0].Weights.Interest; got != 40 {
		t.Errorf("saved Interest weight = %d, want 40 (edited form value)", got)
	}
}
