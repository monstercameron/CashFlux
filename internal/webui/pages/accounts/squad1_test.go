// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package accounts_test

import (
	"strings"
	"testing"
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
