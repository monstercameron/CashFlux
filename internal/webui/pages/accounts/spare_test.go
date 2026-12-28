// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package accounts_test

import (
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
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
