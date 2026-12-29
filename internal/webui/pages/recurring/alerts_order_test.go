// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package recurring_test

import (
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// R7-14-2: three late bills ($2,010) with Joint Checking at $485.64 must not push
// "Joint Checking may be short by $1,524.36 today" off Bills. With only one account,
// it offers "Transactions" instead of dead-end "Move money" (use F3, numbers F13).
func TestShortAccountStaysVisibleWithThreeLateBills(t *testing.T) {
	app := webuitest.New(t)
	app.Clock.Set(time.Date(2026, time.December, 27, 12, 0, 0, 0, time.UTC))
	kerneltest.Seed(t, app.Fixture, kernel.Accounts, domain.Account{
		ID: "acct-checking", Name: "Joint Checking", Type: domain.TypeChecking, Class: domain.ClassAsset,
		OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Currency: "USD", OpeningBalance: usd(485_64),
	})
	kerneltest.Seed(t, app.Fixture, kernel.Recurring,
		domain.Recurring{ID: "b1", Label: "Rent", Amount: usd(-1_500_00), Cadence: domain.CadenceMonthly, NextDue: time.Date(2026, time.December, 1, 0, 0, 0, 0, time.UTC), AccountID: "acct-checking"},
		domain.Recurring{ID: "b2", Label: "Power", Amount: usd(-310_00), Cadence: domain.CadenceMonthly, NextDue: time.Date(2026, time.December, 10, 0, 0, 0, 0, time.UTC), AccountID: "acct-checking"},
		domain.Recurring{ID: "b3", Label: "Internet", Amount: usd(-200_00), Cadence: domain.CadenceMonthly, NextDue: time.Date(2026, time.December, 15, 0, 0, 0, 0, time.UTC), AccountID: "acct-checking"},
	)

	s := open(t, app, "/recurring")
	s.WaitFor("short account alert", has(s, "Joint Checking may be short by $1,524.36 today", "Transactions"))
}

// R7-14-5: an overdrawn account that pays a bill must be surfaced first on Bills with "Move money".
func TestOverdrawnPayingAccountShownFirstWithMoveMoney(t *testing.T) {
	app := webuitest.New(t)
	app.Clock.Set(time.Date(2026, time.December, 27, 12, 0, 0, 0, time.UTC))
	kerneltest.Seed(t, app.Fixture, kernel.Accounts,
		domain.Account{
			ID: "acct-checking", Name: "Joint Checking", Type: domain.TypeChecking, Class: domain.ClassAsset,
			OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Currency: "USD", OpeningBalance: usd(-1_820_00),
		},
		domain.Account{
			ID: "acct-savings", Name: "Savings", Type: domain.TypeSavings, Class: domain.ClassAsset,
			OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Currency: "USD", OpeningBalance: usd(12_000_00),
		},
	)
	kerneltest.Seed(t, app.Fixture, kernel.Recurring,
		domain.Recurring{ID: "gym", Label: "Gym", Amount: usd(-50_00), Cadence: domain.CadenceMonthly, NextDue: time.Date(2026, time.December, 3, 0, 0, 0, 0, time.UTC), AccountID: "acct-checking"},
	)

	s := open(t, app, "/recurring")
	s.WaitFor("overdrawn alert", has(s, "Joint Checking is overdrawn by $1,820.", "Move money"))
	text := s.Text()
	overPos := strings.Index(text, "Joint Checking is overdrawn by $1,820.")
	latePos := strings.Index(text, "Gym of $50 was due Dec 3.")
	if overPos < 0 || latePos < 0 || overPos > latePos {
		t.Fatalf("overdrawn alert (pos %d) should come before late bill (pos %d)", overPos, latePos)
	}
	move := s.Find("link", "Move money")
	if href, _ := move.Attr("href"); href != "/accounts?open=transfer&to=acct-checking&amount=1820.00" {
		t.Errorf("Move money href = %q", href)
	}
}

// Two payments of the gym are late: the first one stands above the next ones, with its own amount from before the price
// rose, and says that another is open.
func TestTheDrawerOfALateBillBeginsWithTheLatePayment(t *testing.T) {
	app := webuitest.New(t)
	app.Clock.Set(time.Date(2026, time.December, 27, 12, 0, 0, 0, time.UTC))
	late := time.Date(2026, time.November, 3, 0, 0, 0, 0, time.UTC)
	kerneltest.Seed(t, app.Fixture, kernel.Recurring, domain.Recurring{ID: "gym", Label: "Gym", Amount: usd(-50_00), Cadence: domain.CadenceMonthly, NextDue: late,
		PastAmounts: []domain.PastAmount{{Until: late, Amount: usd(-45_00)}}})
	s := open(t, app, "/recurring?open=gym")
	s.WaitFor("the drawer", has(s, "Coming up"))
	text := s.QueryAll("[role=dialog]")[0].Text()
	_, coming, _ := strings.Cut(text, "Coming up")
	was, next := strings.Index(coming, "$45.00"), strings.Index(coming, "$50.00")
	if was < 0 || next < was || !strings.HasPrefix(coming, "Was due") || !strings.Contains(coming[:was], "1 more since then") {
		t.Errorf("the late payment does not come first: %s", coming)
	}
}

// Pay was due on December 4 and 18 and nothing came in. Bills says so in one line, and asks about each day in the drawer
// behind it. "Leave it out this time" is how a day without pay is settled.
func TestPayThatDidNotComeIsOneLine(t *testing.T) {
	app := webuitest.New(t)
	app.Clock.Set(time.Date(2026, time.December, 27, 12, 0, 0, 0, time.UTC))
	kerneltest.Seed(t, app.Fixture, kernel.Accounts, domain.Account{ID: "chk", Name: "Checking", Type: domain.TypeChecking, Class: domain.ClassAsset,
		OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Currency: "USD", OpeningBalance: usd(3_000_00)})
	kerneltest.Seed(t, app.Fixture, kernel.Recurring, domain.Recurring{ID: "job", Label: "Paycheck", Amount: usd(2_150_00), Cadence: domain.CadenceBiweekly,
		NextDue: time.Date(2026, time.December, 4, 0, 0, 0, 0, time.UTC), AccountID: "chk"})

	s := open(t, app, "/recurring")
	s.WaitFor("one line for both", has(s, "2 payments to you have not come in yet, $4,300 together."))
	s.Press("button", "Review")
	s.WaitFor("a question for each", has(s, "Has not come in yet", "Was due Dec 4", "Was due Dec 18", "It has arrived", "It did not come"))
	s.User.Click(s.QueryAll("[role=dialog] [aria-label='It did not come: Paycheck']")[0])
	s.WaitFor("the first is settled", lacks(s, "Was due Dec 4"))
	s.WaitFor("the line names the other", has(s, "Paycheck of $2,150 was due Dec 18 and has not come in yet."))
	s.User.Click(s.QueryAll("[role=dialog] [aria-label='It has arrived: Paycheck']")[0])
	s.WaitFor("nothing is missing", lacks(s, "not come in yet"))
}

// The drawer of the income itself begins with the day that is missing and has both answers.
func TestTheDrawerOfPayThatDidNotCome(t *testing.T) {
	app := webuitest.New(t)
	app.Clock.Set(time.Date(2026, time.December, 27, 12, 0, 0, 0, time.UTC))
	kerneltest.Seed(t, app.Fixture, kernel.Recurring, domain.Recurring{ID: "job", Label: "Paycheck", Amount: usd(2_150_00), Cadence: domain.CadenceBiweekly,
		NextDue: time.Date(2026, time.December, 4, 0, 0, 0, 0, time.UTC)})
	s := open(t, app, "/recurring?open=job")
	s.WaitFor("the day that is missing", has(s, "It was due on Dec 4.", "Was due Dec 4", "1 more since then"))
	fromMenu(s, "It did not come")
	s.WaitFor("the next one", has(s, "It was due on Dec 18."))
}
