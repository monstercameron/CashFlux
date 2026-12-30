// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package accounts_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// With one member chosen the figures count what is shared as well, and the sentence has to say so.
func TestTheAnswerOfAMemberNamesWhatIsShared(t *testing.T) {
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
