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
		"Not in the picture: Iceland.",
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

// The answer, the picture, the heading and the group each explained that a rate is missing, beside the warning that leads
// to the rates. Somebody who can only look has no such warning, and reads it in the answer.
func TestAMissingRateIsExplainedOnce(t *testing.T) {
	iceland := asset("iceland", "Iceland", domain.TypeSavings, 0)
	iceland.Currency, iceland.OpeningBalance = "ISK", money.New(84_000, "ISK")
	condo := asset("condo", "Condo", domain.TypeProperty, 300_000_00)
	condo.Currency, condo.OpeningBalance = "CHF", money.New(300_000_00, "CHF")
	const warns, answers = "There is no exchange rate for", "which have no exchange rate"
	for _, c := range []struct {
		name  string
		role  domain.MemberRole
		list  []domain.Account
		says  []string
		once  []string
		lacks []string
	}{
		{"who can change it", domain.RoleOwner, []domain.Account{checking(), savings(), iceland},
			[]string{"That leaves out amounts in ISK.", "Without ISK", "Not in the picture: Iceland."}, []string{warns}, []string{answers, "because there is no", "which has no"}},
		{"who can look", domain.RoleViewer, []domain.Account{checking(), savings(), iceland},
			[]string{"Without ISK", "Not in the picture: Iceland."}, []string{answers}, []string{warns, "because there is no", "which has no", "Add"}},
		{"what the answer does not count", domain.RoleViewer, []domain.Account{checking(), savings(), condo},
			[]string{"Without CHF, which has no exchange rate", "Not in the picture, because there is no exchange rate: Condo."}, nil, []string{warns, answers}},
		{"nothing can be added up", domain.RoleOwner, []domain.Account{iceland}, []string{"These accounts cannot be added up yet."}, []string{warns}, []string{answers, "because there is no"}},
		{"nothing can be added up, to look at", domain.RoleViewer, []domain.Account{iceland},
			nil, []string{"These accounts cannot be added up, because there is no exchange rate for ISK."}, []string{warns, "Add"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			app, api := household(t, c.list...)
			app.Identity.Become(c.role)
			s := open(t, app, api, "/accounts")
			for _, want := range c.says {
				s.WaitFor(want, has(s, want))
			}
			for _, want := range c.once {
				s.WaitFor(want, has(s, want))
				if n := strings.Count(s.Text(), want); n != 1 {
					t.Errorf("%q is there %d times: %s", want, n, s.Text())
				}
			}
			for _, not := range c.lacks {
				if has(s, not)() {
					t.Errorf("%q is there: %s", not, s.Text())
				}
			}
		})
	}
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

func TestSearchHidesThePictureAndToolsComeAboveIt(t *testing.T) {
	main := asset("main", "Primary Checking", domain.TypeChecking, 2_000_00)
	main.Institution = "Harbor Bank"
	reserve := asset("reserve", "Reserve Savings", domain.TypeSavings, 8_000_00)
	app, api := household(t, main, reserve)

	s := open(t, app, api, "/accounts")
	s.WaitFor("the picture and tools", has(s, "Reserve Savings is 80% of what you own", "Bank"))
	text := s.Text()
	toolsAt := strings.Index(text, "Bank")
	pictureAt := strings.Index(text, "Reserve Savings is 80% of what you own")
	if toolsAt < 0 || pictureAt < 0 || toolsAt >= pictureAt {
		t.Fatalf("tools (at %d) should appear above ownership picture (at %d) in %q", toolsAt, pictureAt, text)
	}
	if len(s.QueryAll(`[data-showpiece]`)) != 1 {
		t.Fatalf("want 1 ownership picture before searching, got %d", len(s.QueryAll(`[data-showpiece]`)))
	}

	// Whitespace-only search is not an active filter, so the picture stays visible.
	s = open(t, app, api, "/accounts?q=%20%20")
	s.WaitFor("the picture", has(s, "Reserve Savings is 80% of what you own"))
	if len(s.QueryAll(`[data-showpiece]`)) != 1 {
		t.Fatalf("whitespace-only query hid the ownership picture")
	}

	// Active search collapses the ownership picture so matching accounts sit at the top.
	s = open(t, app, api, "/accounts?q=reserve")
	s.WaitFor("the matching account", has(s, "Reserve Savings"))
	if len(s.QueryAll(`[data-showpiece]`)) != 0 {
		t.Fatalf("ownership picture stayed visible while searching: %s", s.Text())
	}
}
