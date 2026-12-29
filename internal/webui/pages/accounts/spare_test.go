// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package accounts_test

import (
	"context"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

func TestTheRuleFormOffersOnlyAccountsThatWork(t *testing.T) {
	house := asset("house", "Lake House", domain.TypeProperty, 300_000_00)
	app, api := household(t, checking(), savings(), sapphire(), house)
	s := open(t, app, api, "/accounts?open=spare&rule=new")
	s.WaitFor("the form", has(s, "Keep in it"))
	offered := func(field, account string) bool { return strings.Contains(s.Field(field).Text(), account) }
	if !offered("Account", "Everyday Checking") || offered("Account", "Sapphire Card") || offered("Account", "Lake House") {
		t.Errorf("money can come from %q", s.Field("Account").Text())
	}
	if !offered("Move the rest to", "Sapphire Card") || offered("Move the rest to", "Lake House") {
		t.Errorf("the rest can go to %q", s.Field("Move the rest to").Text())
	}
}

func TestARuleNeedsTwoAccountsThatFit(t *testing.T) {
	app, api := household(t, checking(), asset("house", "Lake House", domain.TypeProperty, 300_000_00))
	s := open(t, app, api, "/accounts?open=spare&rule=new")
	s.WaitFor("the reason", has(s, "Add another account first", "A rule needs an account for cash"))
}

// The currency of a field came with the balance, so nothing could be typed for an account without one.
func TestARuleForAnAccountWhoseBalanceIsNotKnown(t *testing.T) {
	app, api := household(t, asset("huge", "Huge Account", domain.TypeChecking, 1<<63-1), savings())
	app.Broken("a balance beyond counting", integrity.CheckBalance)
	spend(t, app, "More", "huge", 1, 3)
	s := open(t, app, api, "/accounts?open=spare&rule=new")
	s.Field("Account").Change("huge")
	enter(s, "Keep in it", "1,000")
	s.Field("Move the rest to").Change("savings")
	s.Press("button", "Add rule")
	s.WaitFor("the message", has(s, "Rule added"))
	if rules := kerneltest.All(t, app.Fixture, kernel.SweepRules); len(rules) != 1 || rules[0].KeepMinor != 1_000_00 {
		t.Errorf("rules %+v", rules)
	}
}

func TestAnOverdrawnAccountComesBeforeSpareMoney(t *testing.T) {
	app, api := household(t, checking(), savings(), asset("bills", "Bills Account", domain.TypeChecking, -120_00))
	kerneltest.Seed(t, app.Fixture, kernel.SweepRules, domain.SweepRule{ID: "rest", SourceAccountID: "checking", DestAccountID: "savings", KeepMinor: 1_000_00, Cadence: domain.SweepMonthly, Enabled: true})
	s := open(t, app, api, "/accounts?open=spare")
	s.WaitFor("what comes first", has(s, "Cover this first", "Bills Account is overdrawn by $120.", "To move now"))
	if text := s.Text(); strings.Index(text, "Cover this first") > strings.Index(text, "To move now") {
		t.Errorf("the overdrawn account is not first: %s", text)
	}
	s.Press("button", "Move money into Bills Account")
	s.WaitFor("the form", func() bool { return len(s.QueryAll(`[role="dialog"] input`)) > 0 })
	if to, amount := s.Field("To").Value(), s.Field("Amount").Value(); to != "bills" || amount != "120.00" {
		t.Errorf("%q go to %q", amount, to)
	}
}

// The suggestion says what stays: the amount to keep, money for goals and what is still to come.
func TestASuggestionSaysWhatStays(t *testing.T) {
	rule := domain.SweepRule{ID: "rest", SourceAccountID: "checking", DestAccountID: "savings", KeepMinor: 1_000_00, Cadence: domain.SweepMonthly, Enabled: true}
	goal := domain.Goal{ID: "trip", Name: "Trip", TargetAmount: usd(500_00), CurrentAmount: usd(60_00), Allocations: []domain.GoalAllocation{{AccountID: "checking", Amount: usd(60_00)}}}
	rent := domain.Recurring{ID: "rent", Label: "Rent", Amount: usd(-200_00), Cadence: domain.CadenceYearly, NextDue: kerneltest.Now, AccountID: "checking"}
	for want, c := range map[string]struct{ aside, due bool }{
		"You keep $1,000.": {}, "You keep $1,000, and $60 is set aside.": {aside: true},
		"You keep $1,000, and $200 stays for payments and transfers still to come.":                   {due: true},
		"You keep $1,000, $60 is set aside, and $200 stays for payments and transfers still to come.": {aside: true, due: true},
	} {
		app, api := household(t, checking(), savings())
		kerneltest.Seed(t, app.Fixture, kernel.SweepRules, rule)
		if c.aside {
			kerneltest.Seed(t, app.Fixture, kernel.Goals, goal)
		}
		if c.due {
			kerneltest.Seed(t, app.Fixture, kernel.Recurring, rent)
		}
		s := open(t, app, api, "/accounts?open=spare")
		s.WaitFor(want, has(s, want))
	}
}

// A file from elsewhere can name a cadence nobody knows. Such a rule counts by the month, and says so.
func TestARuleWithAnUnknownCadenceIsMonthly(t *testing.T) {
	for _, cadence := range []domain.SweepCadence{"", "yearly"} {
		app, api := household(t, checking(), savings())
		kerneltest.Seed(t, app.Fixture, kernel.SweepRules, domain.SweepRule{ID: "rest", SourceAccountID: "checking", DestAccountID: "savings", KeepMinor: 1_000_00, Cadence: cadence, Enabled: true})
		s := open(t, app, api, "/accounts?open=spare")
		s.WaitFor("the rule", has(s, "in Everyday Checking and move the rest to Rainy Day Savings every month"))
	}
}

// Leaving a suggestion out and deleting its rule looked as heavy as the transfer itself.
func TestOnlyTheTransferIsTheMainButton(t *testing.T) {
	app, api := household(t, checking(), savings())
	s := open(t, app, api, "/accounts?open=spare")
	s.Press("button", "Add rule")
	s.Field("Account").Change("checking")
	enter(s, "Keep in it", "1,000")
	s.Field("Move the rest to").Change("savings")
	s.Press("button", "Add rule")
	s.WaitFor("the suggestion", has(s, "Not this time"))
	look := func(label string) string {
		button := s.Find("button", label)
		if button == nil {
			t.Fatalf("no button %q", label)
		}
		class, _ := button.Attr("class")
		return class
	}
	main := look("Move $1,431.18 from Everyday Checking to Rainy Day Savings")
	for _, label := range []string{"Not this time: Everyday Checking to Rainy Day Savings", "Delete rule from Everyday Checking to Rainy Day Savings"} {
		if look(label) == main {
			t.Errorf("%q looks like the main button", label)
		}
	}
}

// Two rules for the same source account draw from one balance in order: the second suggestion
// must say that its starting balance is what remains after the move above, not what the account holds now.
func TestSecondRuleOnSameAccountSaysAfterWhatIsAbove(t *testing.T) {
	wallet := asset("wallet", "Cash Wallet", domain.TypeCash, 100_00)
	app, api := household(t, checking(), savings(), wallet)
	kerneltest.Seed(t, app.Fixture, kernel.SweepRules,
		domain.SweepRule{ID: "r1", SourceAccountID: "checking", DestAccountID: "savings", KeepMinor: 2_000_00, Cadence: domain.SweepMonthly, Enabled: true},
		domain.SweepRule{ID: "r2", SourceAccountID: "checking", DestAccountID: "wallet", KeepMinor: 1_000_00, Cadence: domain.SweepMonthly, Enabled: true},
	)
	s := open(t, app, api, "/accounts?open=spare")
	s.WaitFor("both suggestions", has(s,
		"Everyday Checking holds $2,431.18. You keep $2,000.",
		"After what is above, Everyday Checking holds $2,000. You keep $1,000.",
	))
	if has(s, "Everyday Checking holds $2,000.")() && !has(s, "After what is above, Everyday Checking holds $2,000.")() {
		t.Errorf("second suggestion claimed the account holds $2,000: %s", s.Text())
	}
}

type slowSweepAPI struct {
	accounts.API
	started chan struct{}
	release chan struct{}
	ctxErr  error
}

func (s *slowSweepAPI) ApproveSweep(ctx context.Context, suggestion accounts.SweepSuggestion, text string) (accounts.Transferred, error) {
	close(s.started)
	<-s.release
	s.ctxErr = ctx.Err()
	return s.API.ApproveSweep(ctx, suggestion, text)
}

// Closing the spare-money drawer while a move is running must not cancel ApproveSweep:
// the command runs with its own app context, not the drawer's render context.
func TestApprovingASweepUsesTheCommandContext(t *testing.T) {
	app, api := household(t, checking(), savings())
	kerneltest.Seed(t, app.Fixture, kernel.SweepRules,
		domain.SweepRule{ID: "rest", SourceAccountID: "checking", DestAccountID: "savings", KeepMinor: 1_000_00, Cadence: domain.SweepMonthly, Enabled: true},
	)
	slow := &slowSweepAPI{API: api, started: make(chan struct{}), release: make(chan struct{})}
	s := open(t, app, slow, "/accounts?open=spare")
	s.WaitFor("the suggestion", has(s, "Move $1,431.18"))
	s.Press("button", "Move $1,431.18 from Everyday Checking to Rainy Day Savings")
	<-slow.started
	s.Press("button", "Close")
	s.WaitFor("drawer closes", closed(s))
	close(slow.release)
	s.WaitFor("move succeeds", has(s, "$1,431.18 moved to Rainy Day Savings"))
	if slow.ctxErr != nil {
		t.Fatalf("ApproveSweep context was canceled when the drawer closed: %v", slow.ctxErr)
	}
}
