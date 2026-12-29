// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package networth_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestWhatThisCounts(t *testing.T) {
	app, api := household(t)
	s := open(t, app, api, "/networth?open=counts")
	sees(t, s, "What this counts", "4 of 5 accounts, of the whole household.", "Need confirming", "Last confirmed Mar 1, 2025",
		"Not counted", "Old boat", "You left it out", "Maple Street house is 75% of what you own, so its value matters most.",
		"Amounts in EUR are converted at the rates you saved.")
	linksTo(t, s, "Update balances", "/accounts?open=confirm")
	linksTo(t, s, "Exchange rates", "/settings?view=currencies")
	s.Press("link", "Old boat")
	sees(t, s, "It holds $400. You left it out, so it is in no figure on this page.")
}

// A person follows a figure down: the change, the reason, the account, its transactions.
func TestFollowingAReasonDown(t *testing.T) {
	app, api := household(t)
	s := open(t, app, api, "/networth?months=1")
	s.WaitFor("the first figure, two steps and the last figure", func() bool { return len(s.QueryAll(`[data-showpiece="changes"] li`)) == 4 })
	s.User.Click(s.QueryAll(`[data-showpiece="changes"] li button`)[0])
	sees(t, s, "$890 more came into your cash and assets than left them. What you bought with a card is new debt. This is about the time since Mar 1.")
	linksTo(t, s, "Transactions", "/transactions?from=2026-03-01&to=2026-03-18")
	s.Press("link", "Checking")
	sees(t, s, "It holds $1,590, $890 more than on Mar 1.", "On Mar 1", "$700.00", "+$890.00", "$1,590.00", "Its transactions")
	if has(s, "New values entered")() {
		t.Error("the path has a line for what did not move the account")
	}
	linksTo(t, s, "Transactions", "/transactions?account=checking&from=2026-03-01&to=2026-03-18")
	linksTo(t, s, "Open account", "/accounts?open=checking")
	s.Press("button", "Close")
	s.WaitFor("the drawer to close", func() bool { return len(s.QueryAll(`[role="dialog"]`)) == 0 })
}

func TestEveryDrawerOpensFromItsAddress(t *testing.T) {
	app, api := household(t)
	kerneltest.Seed(t, app.Fixture, kernel.Accounts,
		owned("short", "Second checking", domain.TypeChecking, usd(0)), owed("card", "Visa", domain.TypeCreditCard, usd(0)))
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		entry("before", "short", on(2, 1), usd(5000)), entry("dinner", "short", on(3, 5), usd(-8000)), entry("shoes", "card", on(3, 5), usd(2000)))
	for address, want := range map[string]string{
		"paid":     "Payments and refunds made your debts $100 smaller.",
		"borrowed": "New charges, loans and interest made your debts $20 larger.",
		"market":   "Nothing in the time shown.",
		"rounding": "Nothing in the time shown.",
		"cash":     "$30, 2% of what you owe.",
		"property": "$5,000, 75% of what you own.",
		"loans":    "$100 less than on Mar 1",
		"invested": "Nothing here right now.",
		"short":    "You owe $30. On Mar 1 it held $50.",
		"loan":     "You owe $1,900, $100 less than on Mar 1.",
		"card":     "You owe $20, $20 more than on Mar 1.",
		"euros":    "It holds $100, the same as on Mar 1.",
		"nothing":  "This no longer exists",
	} {
		s := open(t, app, api, "/networth?months=1&open="+address)
		sees(t, s, want)
	}
}

func TestViewersOnlyLook(t *testing.T) {
	app, api := household(t)
	kerneltest.Seed(t, app.Fixture, kernel.Accounts, owned("yen", "Tokyo", domain.TypeSavings, usd(0)))
	app.Identity.Become(domain.RoleViewer)
	s := open(t, app, api, "/networth")
	sees(t, s, "You can look at this page, but not change it.")
	if has(s, "Confirm 1 balance")() {
		t.Error("a viewer is asked to confirm a balance")
	}
	s.WaitFor("the time shown", func() bool { return len(s.QueryAll("select")) == 1 })
	s.QueryAll("select")[0].Change("12")
	s.WaitFor("the choice", func() bool {
		choice, err := api.Choice(t.Context())
		return err == nil && choice.Months == 12
	})
	s = open(t, app, api, "/networth?open=counts")
	sees(t, s, "Need confirming")
	if has(s, "Update balances")() {
		t.Error("a viewer is offered to update balances")
	}
	if has(s, "Exchange rates")() {
		t.Error("a viewer is offered Exchange rates button")
	}
}

func TestABalanceNobodyCanWorkOut(t *testing.T) {
	app, api := household(t)
	broken := owned("mixed", "Mixed up", domain.TypeChecking, usd(100))
	broken.Currency = "EUR"
	app.Broken("the page has to say which account is damaged", integrity.CheckBalance)
	kerneltest.Seed(t, app.Fixture, kernel.Accounts, broken)
	s := open(t, app, api, "/networth")
	sees(t, s, "This could not be loaded", "Mixed up", "Try again")
}

// Everything below the picture is about the stretch that was chosen on it.
func TestAStretchOfTheTimeShown(t *testing.T) {
	app, api := household(t)
	s := open(t, app, api, "/networth?months=1&from=2026-03-03&to=2026-03-10")
	sees(t, s, "What changed from Mar 3 to Mar 10", "$4,690.00", "+$100.00", "$4,790.00", "Your net worth is $4,790, $990 more than on Mar 1.")
	if has(s, "Cash and assets up")() {
		t.Error("the steps are about more than the stretch")
	}
	s.Press("link", "Car loan")
	sees(t, s, "You owe $1,900.", "On Mar 3", "\u2212$2,000.00", "On Mar 10")
	linksTo(t, s, "Transactions", "/transactions?account=loan&from=2026-03-03&to=2026-03-09")
	s.Press("button", "Close")
	s.Press("button", "Show all of it")
	sees(t, s, "The biggest reason: $890 more came into your cash and assets than left them")

	for _, days := range []string{"from=2026-03-10&to=2026-03-03", "from=1999-01-01&to=2026-03-03", "from=soon&to=later"} {
		sees(t, open(t, app, api, "/networth?months=1&"+days), "The biggest reason: $890 more came into your cash and assets than left them")
	}
}

func TestDebtInFavorAndCrossing(t *testing.T) {
	app, api := household(t)
	debt := func(id, name string, kind domain.AccountType, opening money.Money) domain.Account {
		a := owed(id, name, kind, opening)
		a.LiabilitySign = domain.LiabilityNegativeOwed
		return a
	}
	unrated := debt("chfcard", "Swiss card", domain.TypeCreditCard, usd(0))
	unrated.Currency, unrated.OpeningBalance = "CHF", money.New(4000, "CHF")
	kerneltest.Seed(t, app.Fixture, kernel.Accounts,
		debt("favor-up", "Up card", domain.TypeCreditCard, usd(10000)),
		debt("favor-down", "Down card", domain.TypeCreditCard, usd(15000)),
		debt("favor-same", "Same card", domain.TypeCreditCard, usd(10000)),
		debt("to-favor", "Refund card", domain.TypeCreditCard, usd(-8000)),
		debt("to-owed", "Charge card", domain.TypeCreditCard, usd(4000)),
		debt("util", "Power bill", domain.TypeUtilities, usd(2500)),
		debt("zero", "Zero card", domain.TypeCreditCard, usd(0)),
		unrated,
	)
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		entry("up-pay", "favor-up", on(3, 5), usd(5000)),
		entry("down-buy", "favor-down", on(3, 5), usd(-5000)),
		entry("refund", "to-favor", on(3, 5), usd(12000)),
		entry("charge", "to-owed", on(3, 5), usd(-12000)),
	)
	for address, want := range map[string]string{
		"favor-up":   "You have $150 in your favor, $50 more than on Mar 1.",
		"favor-down": "You have $100 in your favor, $50 less than on Mar 1.",
		"favor-same": "You have $100 in your favor, the same as on Mar 1.",
		"to-favor":   "You have $40 in your favor. On Mar 1 you owed $80.",
		"to-owed":    "You owe $80. On Mar 1 you had $40 in your favor.",
		"util":       "You have $25 in your favor, the same as on Mar 1.",
		"chfcard":    "You have CHF 40 in your favor.",
		"zero":       "You owe $0, the same as on Mar 1.",
	} {
		t.Run(address, func(t *testing.T) {
			s := open(t, app, api, "/networth?months=1&open="+address)
			sees(t, s, want)
		})
	}
	t.Run("stretch now", func(t *testing.T) {
		s := open(t, app, api, "/networth?months=1&from=2026-03-03&to=2026-03-10&open=favor-up")
		sees(t, s, "You have $150 in your favor.")
	})
}
