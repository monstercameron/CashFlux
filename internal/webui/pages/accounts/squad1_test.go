// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package accounts_test

import (
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

func TestUpdateOneClearsStalePreviewOnInvalidInput(t *testing.T) {
	app, api := household(t, checking())
	s := open(t, app, api, "/accounts?confirm=checking")
	enter(s, "Balance of Everyday Checking", "2,541.18")
	s.WaitFor("preview shown", has(s, "That is $110 more than CashFlux had."))
	enter(s, "Balance of Everyday Checking", "abc")
	s.WaitFor("stale preview cleared", lacks(s, "That is $110 more than CashFlux had."))
}

func TestUpdateDebtConfirmedUsesLowercaseYouOwe(t *testing.T) {
	app, api := household(t, sapphire())
	s := open(t, app, api, "/accounts?open=confirm")
	s.Press("button", "Sapphire Card is still right")
	s.WaitFor("lowercase you owe", has(s, "Sapphire Card: now you owe $612.40"))
	if strings.Contains(s.Text(), "now You owe") {
		t.Errorf("unexpected capitalized 'now You owe' in %s", s.Text())
	}
}

func TestMatchStepperMarksCompletedSteps(t *testing.T) {
	app, api := household(t, checking())
	spend(t, app, "Rent", "checking", -1_000_00, 3)
	s := open(t, app, api, "/accounts?match=checking")
	s.Field("Last day").Change("2026-03-10")
	enter(s, "Balance on that day", "1,400")
	s.Press("button", "Next")
	s.WaitFor("step 2 shown", has(s, "Step 2 of 3: Tick 1 of 3 completed"))
	if strings.Contains(s.Text(), "0 of 3 completed") {
		t.Errorf("stepper stayed at 0 of 3 completed on step 2: %s", s.Text())
	}
}

func TestSpareButtonsUseQuietVariant(t *testing.T) {
	app, api := household(t, checking(), savings())
	s := open(t, app, api, "/accounts?open=spare")
	s.Press("button", "Add rule")
	s.Field("Account").Change("checking")
	enter(s, "Keep in it", "1,000")
	s.Field("Move the rest to").Change("savings")
	s.Press("button", "Add rule")
	s.WaitFor("suggestion shown", has(s, "Not this time"))
	for _, label := range []string{"Not this time: Everyday Checking to Rainy Day Savings", "Remove rule from Everyday Checking to Rainy Day Savings"} {
		btn := s.Find("button", label)
		if btn == nil {
			t.Fatalf("button %q not found", label)
		}
		moveBtn := s.Find("button", "Move $1,431.18 from Everyday Checking to Rainy Day Savings")
		if cls, _ := btn.Attr("class"); cls == "" {
			t.Errorf("button %q has no class attribute", label)
		} else if moveCls, _ := moveBtn.Attr("class"); cls == moveCls {
			t.Errorf("button %q shares primary/default class %q with Move button", label, cls)
		}
	}
}

func TestAccountDrawerShowsOverLimitAndLateBillBeforeChart(t *testing.T) {
	card := sapphire()
	card.OpeningBalance = usd(-12_000_00)
	card.CreditLimit = usd(10_000_00)
	app, api := household(t, checking(), card)
	s := open(t, app, api, "/accounts?open=sapphire")
	s.WaitFor("over limit and chart", has(s, "over its limit of $10,000", "Balance over time"))
	drawer := s.QueryAll(`[role="dialog"]`)[0].Text()
	alertPos := strings.Index(drawer, "over its limit of $10,000")
	chartPos := strings.Index(drawer, "Balance over time")
	if alertPos < 0 || chartPos < 0 || alertPos > chartPos {
		t.Fatalf("over-limit alert (pos %d) should appear before Balance over time chart (pos %d)", alertPos, chartPos)
	}
}

func TestMemberAnswerNamesSharedAccounts(t *testing.T) {
	shared := checking()
	shared.ID, shared.Name, shared.OwnerID, shared.OpeningBalance = "joint", "Joint Checking", domain.GroupOwnerID, usd(35_723_34)
	own := checking()
	own.ID, own.Name, own.OwnerID, own.Scope, own.OpeningBalance = "marcus-cash", "Marcus Checking", "m-marcus", domain.ScopeIndividual, usd(4_350_00)

	t.Run("with shared accounts", func(t *testing.T) {
		app, api := household(t, shared, own)
		kerneltest.Seed(t, app.Fixture, kernel.Members, domain.Member{ID: "m-marcus", Name: "Marcus Hartley"})
		s := open(t, app, api, "/accounts?member=m-marcus")
		s.WaitFor("shared wording", has(s, "Marcus Hartley and the household have $40,073.34 in cash and savings."))
	})

	t.Run("only own accounts", func(t *testing.T) {
		app, api := household(t, own)
		kerneltest.Seed(t, app.Fixture, kernel.Members, domain.Member{ID: "m-marcus", Name: "Marcus Hartley"})
		s := open(t, app, api, "/accounts?member=m-marcus")
		s.WaitFor("own wording", has(s, "Marcus Hartley has $4,350 in cash and savings."))
	})

	t.Run("own cash with shared card", func(t *testing.T) {
		card := sapphire()
		card.OwnerID = domain.GroupOwnerID
		app, api := household(t, own, card)
		kerneltest.Seed(t, app.Fixture, kernel.Members, domain.Member{ID: "m-marcus", Name: "Marcus Hartley"})
		s := open(t, app, api, "/accounts?member=m-marcus")
		s.WaitFor("shared card wording", has(s, "Marcus Hartley and the household have $4,350 in cash and savings and owe $612.40 on cards."))
	})
}

func TestOversizedAmountsSayTooLarge(t *testing.T) {
	const want = "That amount is too large. Enter a smaller amount."
	const huge = "92233720368547758.07"

	t.Run("add account", func(t *testing.T) {
		app, api := household(t, checking())
		s := open(t, app, api, "/accounts?open=new")
		s.Field("Name").Input("Huge Account")
		enter(s, "How much is in it now?", huge)
		s.Press("button", "Save account")
		s.WaitFor("too large message", has(s, want))
	})

	t.Run("move money", func(t *testing.T) {
		app, api := household(t, checking(), savings())
		s := open(t, app, api, "/accounts?open=transfer&from=checking&to=savings")
		enter(s, "Amount", huge)
		s.Press("button", "Move money")
		s.WaitFor("too large message", has(s, want))
	})

	t.Run("update balances", func(t *testing.T) {
		loan := domain.Account{
			ID: "priya-loan", Name: "Priya's Student Loan", Type: domain.TypeLoan, Class: domain.ClassLiability,
			OwnerID: domain.GroupOwnerID, Currency: "USD", OpeningBalance: usd(-14_000_00), LiabilitySign: domain.LiabilityNegativeOwed,
		}
		app, api := household(t, checking(), loan)
		s := open(t, app, api, "/accounts?open=confirm")
		enter(s, "Priya's Student Loan", huge)
		s.Press("button", "Save Priya's Student Loan")
		s.WaitFor("too large message", has(s, want))
	})
}

func TestAccountDrawerDoesNotRepeatAlertButtons(t *testing.T) {
	countLabel := func(s *webuitest.Screen, label string) int {
		n := 0
		for _, el := range s.QueryAll(`[role="dialog"] button, [role="dialog"] a`) {
			if strings.TrimSpace(el.Text()) == label {
				n++
			}
		}
		return n
	}

	t.Run("overdrawn checking has one Move money", func(t *testing.T) {
		over := checking()
		over.OpeningBalance = usd(-1_820_00)
		app, api := household(t, over, savings())
		s := open(t, app, api, "/accounts?open=checking")
		s.WaitFor("overdrawn alert", has(s, "Everyday Checking is overdrawn by $1,820."))
		if got := countLabel(s, "Move money"); got != 1 {
			t.Errorf("drawer has %d 'Move money' actions, want 1", got)
		}
		if got := countLabel(s, "Update balance"); got != 1 {
			t.Errorf("drawer has %d 'Update balance' actions, want 1", got)
		}
		if got := countLabel(s, "Transactions"); got != 1 {
			t.Errorf("drawer has %d 'Transactions' actions, want 1", got)
		}
	})

	t.Run("over-limit card has one Pay", func(t *testing.T) {
		over := sapphire()
		over.OpeningBalance = usd(-12_000_00)
		over.CreditLimit = usd(10_000_00)
		app, api := household(t, checking(), over)
		s := open(t, app, api, "/accounts?open=sapphire")
		s.WaitFor("over-limit alert", has(s, "over its limit of $10,000"))
		if got := countLabel(s, "Pay"); got != 1 {
			t.Errorf("drawer has %d 'Pay' actions, want 1", got)
		}
		if got := countLabel(s, "Update balance"); got != 1 {
			t.Errorf("drawer has %d 'Update balance' actions, want 1", got)
		}
		if got := countLabel(s, "Transactions"); got != 1 {
			t.Errorf("drawer has %d 'Transactions' actions, want 1", got)
		}
	})

	t.Run("normal checking keeps Move money in bar", func(t *testing.T) {
		app, api := household(t, checking(), savings())
		s := open(t, app, api, "/accounts?open=checking")
		s.WaitFor("drawer loaded", has(s, "Balance over time"))
		if got := countLabel(s, "Move money"); got != 1 {
			t.Errorf("drawer has %d 'Move money' actions, want 1", got)
		}
	})
}

func TestAccountDrawerShowsUrgentAlertBeforeActionBar(t *testing.T) {
	t.Run("overdrawn checking", func(t *testing.T) {
		over := checking()
		over.OpeningBalance = usd(-1_820_00)
		app, api := household(t, over, savings())
		s := open(t, app, api, "/accounts?open=checking")
		s.WaitFor("overdrawn alert and update button", has(s, "Move at least $1,820 into Everyday Checking to cover it.", "Update balance"))
		drawer := s.QueryAll(`[role="dialog"]`)[0].Text()
		alertPos := strings.Index(drawer, "Move at least $1,820")
		barPos := strings.Index(drawer, "Update balance")
		if alertPos < 0 || barPos < 0 || alertPos > barPos {
			t.Fatalf("urgent alert (pos %d) should appear before Update balance (pos %d):\n%s", alertPos, barPos, drawer)
		}
	})

	t.Run("over-limit card", func(t *testing.T) {
		over := sapphire()
		over.OpeningBalance = usd(-12_000_00)
		over.CreditLimit = usd(10_000_00)
		app, api := household(t, checking(), over)
		s := open(t, app, api, "/accounts?open=sapphire")
		s.WaitFor("over-limit alert and update button", has(s, "over its limit of $10,000", "Update balance"))
		drawer := s.QueryAll(`[role="dialog"]`)[0].Text()
		alertPos := strings.Index(drawer, "over its limit of $10,000")
		barPos := strings.Index(drawer, "Update balance")
		if alertPos < 0 || barPos < 0 || alertPos > barPos {
			t.Fatalf("over-limit alert (pos %d) should appear before Update balance (pos %d):\n%s", alertPos, barPos, drawer)
		}
	})
}

func TestAddAccountPrefillsKindFromQuery(t *testing.T) {
	app, api := household(t)
	s := open(t, app, api, "/accounts?open=new&kind=investment")
	s.WaitFor("add account form", has(s, "Add account"))
	if got := s.Field("Kind").Value(); got != "investment" {
		t.Fatalf("Kind select value = %q, want %q", got, "investment")
	}

	// Unknown kind falls back to the default type.
	s = open(t, app, api, "/accounts?open=new&kind=bogus")
	s.WaitFor("add account form with unknown kind", has(s, "Add account"))
	if got := s.Field("Kind").Value(); got != "checking" {
		t.Fatalf("Kind select value for unknown kind = %q, want %q", got, "checking")
	}
}
