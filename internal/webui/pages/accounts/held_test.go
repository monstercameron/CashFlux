// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package accounts_test

import (
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestPictureOpensAnAccount(t *testing.T) {
	apart := asset("boat", "Boat", domain.TypeVehicle, 9_000_00)
	apart.ExcludeFromNetWorth = true
	iceland := asset("iceland", "Iceland", domain.TypeSavings, 0)
	iceland.Currency, iceland.OpeningBalance = "ISK", money.New(84_000, "ISK")
	app, api := household(t, checking(), savings(), sapphire(), apart, iceland)
	s := open(t, app, api, "/accounts?view=bank")
	// 9,310 of 11,741.18 dollars.
	const title = "Rainy Day Savings is 79% of what you own"
	for _, want := range []string{
		title, "You own $11,741.18", "You owe $612.40",
		"Striped, because the balance needs confirming: Rainy Day Savings.", "Open Rainy Day Savings",
		"Not in the picture, because there is no exchange rate: Iceland.",
		"Not in the picture, because you keep it out of the totals: Boat.",
	} {
		s.WaitFor(want, has(s, want))
	}
	slider := s.Find("slider", title)
	// At rest the picture had the card chosen, beside a title about the savings.
	if got, _ := slider.Attr("aria-valuetext"); got != "Rainy Day Savings: $9,310.00, 79% of what you own, needs confirming" {
		t.Errorf("at rest it says %q", got)
	}
	slider.KeyDown("End")
	s.Flush()
	if got, _ := slider.Attr("aria-valuetext"); got != "Sapphire Card: $612.40, 100% of what you owe" {
		t.Errorf("the last part says %q", got)
	}
	s.WaitFor("the button to follow", has(s, "Open Sapphire Card"))
	slider.KeyDown("Enter")
	s.WaitFor("the account", has(s, "You owe $612.40 on Sapphire Card."))
}

// The picture says what is missing in it, and nothing when nothing is.
func TestAPictureOfEverythingNamesNothingThatIsMissing(t *testing.T) {
	app, api := household(t, checking(), savings())
	s := open(t, app, api, "/accounts")
	s.WaitFor("the picture", has(s, "Rainy Day Savings is 79% of what you own"))
	if has(s, "Not in the picture")() {
		t.Errorf("something is missing: %s", s.Text())
	}
}

func TestOneAccountNeedsNoPicture(t *testing.T) {
	app, api := household(t, checking())
	s := open(t, app, api, "/accounts")
	s.WaitFor("the account", has(s, "Everyday Checking"))
	if len(s.QueryAll(`[data-showpiece]`)) > 0 {
		t.Error("a single account is compared with itself")
	}
}

// With Ana chosen the page still said "You own" and "of what you own" to Ben, who had chosen her.
func TestThePictureOfAMemberDoesNotSayYou(t *testing.T) {
	mine, debt := savings(), sapphire()
	mine.OwnerID, mine.Scope = "ana", domain.ScopeIndividual
	debt.OwnerID, debt.Scope = "ana", domain.ScopeIndividual
	app, api := household(t, checking(), mine, debt)
	s := open(t, app, api, "/accounts")
	s.WaitFor("everybody's", has(s, "You own $11,741.18", "You owe $612.40"))
	s.Find("combobox", "Whose").Change("ana")
	s.WaitFor("those of Ana and the shared one", has(s, "Owned: $11,741.18", "Debts: $612.40", "Rainy Day Savings is 79% of what is owned"))
	for _, not := range []string{"You own", "You owe", "of what you"} {
		if !lacks(s, not)() {
			t.Errorf("the page about Ana says %q: %s", not, s.Text())
		}
	}
}

// The title says "79% of what you own", and the line beside it said the same again. At rest it has the name and the
// amount, and the share comes with every other account that is pointed at.
func TestThePictureDoesNotRepeatItsTitle(t *testing.T) {
	app, api := household(t, checking(), savings(), sapphire())
	s := open(t, app, api, "/accounts")
	s.WaitFor("the picture", has(s, "Rainy Day Savings is 79% of what you own"))
	beside := func() string { return s.QueryAll("[data-reads]")[0].Text() }
	if got := beside(); !strings.Contains(got, "Rainy Day Savings") || !strings.Contains(got, "$9,310.00") || strings.Contains(got, "%") {
		t.Errorf("at rest it reads %q, want the name and the amount", got)
	}
	s.Find("slider", "Rainy Day Savings is 79% of what you own").KeyDown("End")
	s.Flush()
	if got := beside(); !strings.Contains(got, "100% of what you owe") {
		t.Errorf("on the card it reads %q, want its share", got)
	}
}
