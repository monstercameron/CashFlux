// SPDX-License-Identifier: MIT

package accounts_test

import (
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

// sweeping is a household with a rule that keeps 50.00 of the 86.00 in checking and moves the rest
// to savings. 6.00 is set aside for a goal and 1.00 for another plan.
func sweeping(t *testing.T) (*kerneltest.Fixture, accounts.API) {
	t.Helper()
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.SweepRules, domain.SweepRule{ID: "rest", SourceAccountID: "checking", DestAccountID: "savings",
		KeepMinor: 50_00, Cadence: domain.SweepMonthly, Enabled: true})
	kerneltest.Seed(t, f, kernel.Goals, domain.Goal{ID: "trip", Name: "Trip", TargetAmount: usd(500_00), CurrentAmount: usd(6_00),
		Allocations: []domain.GoalAllocation{{AccountID: "checking", Amount: usd(6_00)}}})
	kerneltest.Seed(t, f, kernel.Earmarks, domain.Earmark{ID: "plan", DestinationID: "checking", DestinationKind: domain.EarmarkKindAccount, Amount: usd(1_00), Currency: "USD"})
	return f, api
}

func sweeps(t *testing.T, api accounts.API) accounts.Sweeps {
	t.Helper()
	out, err := api.Sweeps(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestSweepsSuggestWhatCanLeave(t *testing.T) {
	f, api := sweeping(t)
	kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: "salary", AccountID: "checking", Date: kerneltest.Now.AddDate(0, 0, 3), Amount: usd(900_00), Desc: "Next salary"})
	got := sweeps(t, api)
	if len(got.Suggestions) != 1 || !got.CanEdit {
		t.Fatalf("got %+v", got)
	}
	want := accounts.SweepSuggestion{ID: got.Suggestions[0].ID, RuleID: "rest", FromAccountID: "checking", From: "Checking",
		ToAccountID: "savings", To: "savings", Amount: usd(29_00), Balance: usd(86_00), Keep: usd(50_00), Reserved: usd(7_00), Coming: usd(0)}
	if got.Suggestions[0] != want {
		t.Errorf("suggested %+v\nwant      %+v", got.Suggestions[0], want)
	}
	rule := accounts.SweepRule{ID: "rest", From: "Checking", To: "savings", Keep: usd(50_00), Cadence: domain.SweepMonthly}
	if !reflect.DeepEqual(got.Rules, []accounts.SweepRule{rule}) {
		t.Errorf("rules %+v", got.Rules)
	}
}

// Two rules for one account made two messages with the same key, and the page showed the smaller amount alone. Of the
// 86.00 the first rule moves 29.00 and the second another 30.00, down to its 20.00 and the 7.00 set aside.
func TestAnAccountHasSpareMoneyOnce(t *testing.T) {
	f, api := sweeping(t)
	kerneltest.Seed(t, f, kernel.SweepRules, domain.SweepRule{ID: "rest too", SourceAccountID: "checking", DestAccountID: "spare",
		KeepMinor: 20_00, Cadence: domain.SweepMonthly, Enabled: true})
	if n := len(sweeps(t, api).Suggestions); n != 2 {
		t.Fatalf("%d suggestions", n)
	}
	page, err := api.Page(t.Context(), accounts.View{})
	if err != nil {
		t.Fatal(err)
	}
	details, err := api.Details(t.Context(), "checking", 0)
	if err != nil {
		t.Fatal(err)
	}
	for where, concerns := range map[string][]accounts.Concern{"page": page.Concerns, "account": details.Concerns} {
		var spare []accounts.Concern
		for _, c := range concerns {
			if c.Kind == accounts.Spare {
				spare = append(spare, c)
			}
		}
		if len(spare) != 1 || spare[0].Amount != usd(59_00) {
			t.Errorf("%s: %+v", where, spare)
		}
	}
}

// Of 2,000.00 with 500.00 to keep, 600.00 is for the card and only waits for the transfer. The sweep
// offered 1,500.00, so that paying the card took what was to be kept (#690).
func TestSweepsLeaveWhatIsMeantForAnotherAccount(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: "salary", AccountID: "checking", Date: day(5), Amount: usd(1914_00), Desc: "Salary"})
	kerneltest.Seed(t, f, kernel.SweepRules, domain.SweepRule{ID: "rest", SourceAccountID: "checking", DestAccountID: "savings", KeepMinor: 500_00, Enabled: true})
	kerneltest.Seed(t, f, kernel.Earmarks, domain.Earmark{ID: "plan", FromID: "checking", DestinationID: "card", DestinationKind: domain.EarmarkKindDebt, Amount: usd(600_00), Currency: "USD"})
	got := sweeps(t, api).Suggestions
	if len(got) != 1 || got[0].Balance != usd(2000_00) || got[0].Coming != usd(600_00) || got[0].Amount != usd(900_00) {
		t.Errorf("suggested %+v, want 900.00", got)
	}
}

func TestApprovedSweepWaitsForItsNextTurn(t *testing.T) {
	f, api := sweeping(t)
	asked := sweeps(t, api).Suggestions[0]
	done, err := api.ApproveSweep(t.Context(), asked, "Extra to savings")
	if err != nil {
		t.Fatal(err)
	}
	out := record(t, f, kernel.Transactions, done.OutID)
	if out.Amount != usd(-29_00) || out.Desc != "Extra to savings" || record(t, f, kernel.Transactions, done.InID).AccountID != "savings" {
		t.Errorf("booked %+v", out)
	}
	if again, err := api.ApproveSweep(t.Context(), asked, "Extra to savings"); err != nil || again.Changed() || again.OutID != done.OutID {
		t.Errorf("approving it twice: %+v, %v", again, err)
	}
	if late, err := api.DismissSweep(t.Context(), asked); err != nil || late.Changed() {
		t.Errorf("dismissing it afterwards: %v, %v", late.Changed(), err)
	}
	kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: "bonus", AccountID: "checking", Date: kerneltest.Now, Amount: usd(40_00), Desc: "Bonus"})
	if left := sweeps(t, api).Suggestions; len(left) != 0 {
		t.Errorf("suggested again at once: %+v", left)
	}
	f.Clock.Set(kerneltest.Now.AddDate(0, 0, 30))
	next := sweeps(t, api).Suggestions
	if len(next) != 1 || next[0].ID == asked.ID || next[0].Amount != usd(40_00) {
		t.Errorf("a month later: %+v", next)
	}
}

func TestSweepIsRefusedWhenSomethingElseWouldHappen(t *testing.T) {
	for name, change := range map[string]func(t *testing.T, f *kerneltest.Fixture){
		"money was spent": func(t *testing.T, f *kerneltest.Fixture) {
			kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: "rent", AccountID: "checking", Date: day(5), Amount: usd(-1_00), Desc: "Rent"})
		},
		"the rule keeps more": func(t *testing.T, f *kerneltest.Fixture) {
			kerneltest.Seed(t, f, kernel.SweepRules, domain.SweepRule{ID: "rest", SourceAccountID: "checking", DestAccountID: "savings", KeepMinor: 60_00, Enabled: true})
		},
		"the rule is paused": func(t *testing.T, f *kerneltest.Fixture) {
			kerneltest.Seed(t, f, kernel.SweepRules, domain.SweepRule{ID: "rest", SourceAccountID: "checking", DestAccountID: "savings", KeepMinor: 50_00})
		},
	} {
		t.Run(name, func(t *testing.T) {
			f, api := sweeping(t)
			asked := sweeps(t, api).Suggestions[0]
			change(t, f)
			before := f.Store.Dump()
			if _, err := api.ApproveSweep(t.Context(), asked, ""); !errors.Is(err, kernel.ErrConflict) {
				t.Errorf("got %v", err)
			}
			if !reflect.DeepEqual(before, f.Store.Dump()) {
				t.Error("something was written")
			}
		})
	}
}

func TestRulesOfOneAccountShareItsMoney(t *testing.T) {
	f, api := sweeping(t)
	kerneltest.Seed(t, f, kernel.SweepRules,
		domain.SweepRule{ID: "second", SourceAccountID: "checking", DestAccountID: "card", KeepMinor: 20_00, Enabled: true},
		domain.SweepRule{ID: "small", SourceAccountID: "checking", DestAccountID: "spare", KeepMinor: 0, MinSweepMinor: 100_00, Enabled: true})
	got := sweeps(t, api).Suggestions
	if len(got) != 2 || got[0].Amount != usd(29_00) || got[1].Balance != usd(57_00) || got[1].Amount != usd(30_00) {
		t.Fatalf("suggested %+v", got)
	}
	for _, s := range got {
		if _, err := api.ApproveSweep(t.Context(), s, ""); err != nil {
			t.Fatal(err)
		}
	}
	if left, err := api.Balance(t.Context(), "checking"); err != nil || left.Now != usd(27_00) {
		t.Errorf("left %v, %v", left.Now, err)
	}
}

func TestSweepRulesThatCannotWorkSayWhy(t *testing.T) {
	f, api := household(t)
	euro := asset("euro", "Euro", domain.TypeSavings)
	euro.Currency, euro.OpeningBalance = "EUR", money.New(5_00, "EUR")
	broken := asset("broken", "Broken", domain.TypeChecking)
	broken.OpeningBalance = money.New(5_00, "EUR")
	house, pension := asset("house", "House", domain.TypeProperty), asset("pension", "Pension", domain.TypeRetirement)
	f.Broken("a rule says when nobody can tell what is in the account", integrity.CheckBalance)
	kerneltest.Seed(t, f, kernel.Accounts, euro, broken, house, pension)
	kerneltest.Seed(t, f, kernel.Goals, domain.Goal{ID: "g", Name: "G", TargetAmount: usd(500_00), Allocations: []domain.GoalAllocation{{AccountID: "spare", Amount: money.New(1, "JPY")}}})
	for _, c := range []struct{ id, from, to, want string }{
		{"1", "gone", "savings", accounts.ProblemAccountGone},
		{"2", "savings", "savings", accounts.ProblemSameAccount},
		{"3", "old", "savings", accounts.ProblemArchived},
		{"4", "savings", "old", accounts.ProblemArchived},
		{"5", "pension", "savings", accounts.ProblemNotSpendable},
		{"6", "savings", "house", accounts.ProblemNoCash},
		{"7", "savings", "euro", accounts.ProblemOtherCurrency},
		{"8", "broken", "savings", accounts.ProblemBalanceUnknown},
		{"9", "spare", "savings", accounts.ProblemReservedUnknown},
	} {
		kerneltest.Seed(t, f, kernel.SweepRules, domain.SweepRule{ID: c.id, SourceAccountID: c.from, DestAccountID: c.to, Enabled: true})
		for _, rule := range sweeps(t, api).Rules {
			if rule.ID == c.id && (rule.Problem == nil || rule.Problem.Code != c.want) {
				t.Errorf("from %s to %s: %+v, want %s", c.from, c.to, rule.Problem, c.want)
			}
		}
	}
	if got := sweeps(t, api).Suggestions; len(got) != 0 {
		t.Errorf("suggested %+v", got)
	}
}

func TestSweepRuleIsChecked(t *testing.T) {
	_, api := household(t)
	good := accounts.SweepDraft{ID: "new", FromAccountID: "checking", ToAccountID: "savings", Keep: usd(1_00)}
	for name, c := range map[string]struct {
		change func(*accounts.SweepDraft)
		want   []string
	}{
		"no id":             {func(d *accounts.SweepDraft) { d.ID = "" }, []string{accounts.ProblemMissing}},
		"one account":       {func(d *accounts.SweepDraft) { d.ToAccountID = "checking" }, []string{accounts.ProblemSameAccount}},
		"other money":       {func(d *accounts.SweepDraft) { d.Keep = money.New(1, "EUR") }, []string{accounts.ProblemUnusable}},
		"less than nothing": {func(d *accounts.SweepDraft) { d.Keep = usd(-1) }, []string{accounts.ProblemNegative}},
		"an odd rhythm":     {func(d *accounts.SweepDraft) { d.Cadence = "hourly" }, []string{accounts.ProblemUnusable}},
	} {
		draft := good
		c.change(&draft)
		if _, err := api.AddSweepRule(t.Context(), draft); !reflect.DeepEqual(problems(t, err), c.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	for _, change := range []func(*accounts.SweepDraft){
		func(d *accounts.SweepDraft) { d.FromAccountID = "gone" }, func(d *accounts.SweepDraft) { d.ToAccountID = "gone" },
	} {
		draft := good
		change(&draft)
		if _, err := api.AddSweepRule(t.Context(), draft); !errors.Is(err, kernel.ErrNotFound) {
			t.Errorf("a missing account: %v", err)
		}
	}
	if _, err := api.AddSweepRule(t.Context(), good); err != nil {
		t.Fatal(err)
	}
	if rules := sweeps(t, api).Rules; len(rules) != 1 || rules[0].Cadence != domain.SweepMonthly || rules[0].Paused {
		t.Errorf("rules %+v", rules)
	}
}

// The form for a new rule offered mortgages, cards and houses, and refused every one of them when it was saved. What
// it offers now is what a rule accepts, no more and no less.
func TestTheSweepFormOffersWhatARuleAccepts(t *testing.T) {
	f, api := wealthy(t)
	kerneltest.Seed(t, f, kernel.Accounts, in("USD", asset("house", "House", domain.TypeProperty), 300_000_00))
	form, err := api.SweepForm(t.Context())
	if err != nil || !form.CanEdit || len(form.Cadences) != 4 {
		t.Fatalf("got %+v, %v", form, err)
	}
	for i, cadence := range form.Cadences {
		draft := accounts.SweepDraft{ID: string(cadence), FromAccountID: "checking", ToAccountID: "savings", Keep: usd(1_00), Cadence: cadence}
		if _, err := api.AddSweepRule(t.Context(), draft); err != nil || i > 0 && cadence.CadenceDays() <= form.Cadences[i-1].CadenceDays() {
			t.Errorf("%s is number %d: %v", cadence, i, err)
		}
	}
	list := kerneltest.All(t, f, kernel.Accounts)
	from, to := map[string]bool{}, map[string]bool{}
	for _, a := range list {
		for _, b := range list {
			receipt, err := api.AddSweepRule(t.Context(), accounts.SweepDraft{ID: "try", FromAccountID: a.ID, ToAccountID: b.ID, Keep: money.Zero(a.Currency)})
			if err != nil {
				continue
			}
			from[a.ID], to[b.ID] = true, true
			if _, err := f.Undo(t.Context(), receipt); err != nil {
				t.Fatal(err)
			}
		}
	}
	offered := func(choices []accounts.TransferChoice) map[string]bool {
		out := map[string]bool{}
		for _, choice := range choices {
			out[choice.AccountID] = true
		}
		return out
	}
	if got := offered(form.From); !reflect.DeepEqual(got, from) || from["card"] || !from["checking"] {
		t.Errorf("offers to move from %v, and accepts %v", got, from)
	}
	if got := offered(form.To); !reflect.DeepEqual(got, to) || to["house"] || !to["card"] {
		t.Errorf("offers to move to %v, and accepts %v", got, to)
	}
	f.Identity.Become(domain.RoleViewer)
	if form, err := api.SweepForm(t.Context()); err != nil || form.CanEdit {
		t.Errorf("a viewer: %+v, %v", form, err)
	}
}

// Two accounts asked for the same money: one that is overdrawn, and a rule that wanted to move it to savings.
func TestSpareMoneyWaitsForAnOverdrawnAccount(t *testing.T) {
	f, api := sweeping(t)
	spare := func() bool {
		return slices.ContainsFunc(page(t, api, accounts.View{}).Concerns, func(c accounts.Concern) bool { return c.Kind == accounts.Spare })
	}
	if !spare() || len(sweeps(t, api).Overdrawn) != 0 {
		t.Fatal("nothing is overdrawn, and the page does not speak of spare money")
	}
	gone := in("USD", asset("gone", "Gone", domain.TypeChecking), -9_00)
	gone.Archived = true
	kerneltest.Seed(t, f, kernel.Accounts, gone,
		in("USD", asset("less", "Less", domain.TypeChecking), -1_00), in("USD", asset("most", "Most", domain.TypeCash), -30_00))
	got := sweeps(t, api)
	want := []accounts.Overdraft{{AccountID: "most", Account: "Most", Amount: usd(30_00)}, {AccountID: "less", Account: "Less", Amount: usd(1_00)}}
	if !reflect.DeepEqual(got.Overdrawn, want) || len(got.Suggestions) != 1 {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
	if spare() {
		t.Error("the page asks to put money elsewhere while an account is overdrawn")
	}
}

// The view of one person said nothing about spare money because of an overdrawn account of somebody else, which that
// view does not show.
func TestAnOverdrawnAccountOfSomebodyElseHidesNothing(t *testing.T) {
	f, api := sweeping(t)
	kerneltest.Seed(t, f, kernel.Members, domain.Member{ID: "ben", Name: "Ben"})
	checking := record(t, f, kernel.Accounts, "checking")
	checking.OwnerID = "ana"
	red := in("USD", asset("red", "Red", domain.TypeCash), -30_00)
	red.OwnerID, red.Scope = "ben", domain.ScopeIndividual
	kerneltest.Seed(t, f, kernel.Accounts, checking, red)
	for view, want := range map[string][]accounts.ConcernKind{
		"ana": {accounts.Spare}, "ben": {accounts.Overdrawn}, "": {accounts.Overdrawn},
	} {
		var got []accounts.ConcernKind
		for _, c := range page(t, api, accounts.View{MemberID: view}).Concerns {
			got = append(got, c.Kind)
		}
		if !slices.Equal(got, want) {
			t.Errorf("the view of %q says %v, not %v", view, got, want)
		}
	}
}

// The page said that an account runs short after its next bill, and asked in the same list to move money out of it.
func TestAnAccountThatRunsShortHasNothingToSpare(t *testing.T) {
	f, api := sweeping(t)
	bill := domain.Recurring{ID: "roof", Label: "Roof", Amount: usd(-86_00), Cadence: domain.CadenceYearly, NextDue: day(27), AccountID: "checking"}
	for _, c := range []struct {
		bill int64
		want []accounts.ConcernKind
	}{{-28_99, []accounts.ConcernKind{accounts.Spare}}, {-29_00, nil}, {-86_00, nil}, {-86_01, []accounts.ConcernKind{accounts.WillRunShort}}} {
		bill.Amount.Amount = c.bill
		kerneltest.Seed(t, f, kernel.Recurring, bill)
		var got []accounts.ConcernKind
		for _, concern := range page(t, api, accounts.View{}).Concerns {
			if concern.AccountID == "checking" {
				got = append(got, concern.Kind)
			}
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("with a bill of %d the page says %v, not %v", c.bill, got, c.want)
		}
	}
}
