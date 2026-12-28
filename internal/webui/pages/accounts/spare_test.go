// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package accounts_test

import (
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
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
