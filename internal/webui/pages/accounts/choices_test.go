// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package accounts_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

// What somebody says a balance is for counts: a card on which the household has money is not a debt, in the round, in the
// form for one account and in the statement.
func TestADebtInYourFavorIsSavedAsSaid(t *testing.T) {
	for address, press := range map[string]string{
		"?open=confirm": "Save Sapphire Card", "?confirm=sapphire": "Save", "?match=sapphire": "Next",
	} {
		for way, want := range map[string]int64{"You owe": -30_00, "In your favor": 30_00} {
			app, api := household(t, checking(), sapphire())
			s := open(t, app, api, "/accounts"+address)
			amount := map[string]string{"?open=confirm": "Sapphire Card", "?confirm=sapphire": "Balance of Sapphire Card", "?match=sapphire": "Balance on that day"}[address]
			enter(s, amount, "30")
			for _, choice := range s.QueryAll(`[role="dialog"] button, [role="dialog"] label`) {
				if strings.TrimSpace(choice.Text()) == way {
					s.User.Click(choice)
					break
				}
			}
			s.Press("button", press)
			if address == "?match=sapphire" {
				s.WaitFor("the next step", has(s, "It does not add up"))
				now, err := api.Reconciliation(t.Context(), "sapphire", nil)
				if err != nil || now.Statement.Balance == nil || now.Statement.Balance.Amount != want {
					t.Errorf("%s %q: the statement has %v, %v", address, way, now.Statement.Balance, err)
				}
				// Back on the first step the form says the same again.
				inDrawer(s, "Back")
				if way := s.Find("radio", way); !way.Checked() {
					t.Errorf("the statement was kept with another answer: %s", s.Text())
				}
				continue
			}
			s.WaitFor("the message", has(s, "Sapphire Card updated"))
			if got := today(t, api, "sapphire"); got != usd(want) {
				t.Errorf("%s %q: the card stands at %v, want %v", address, way, got, usd(want))
			}
		}
	}
}

// After one balance the caret goes on to the next that waits, and after the last to the end of the round.
func TestTheRoundLeadsFromLineToLine(t *testing.T) {
	app, api := household(t, old(checking()), savings(), sapphire())
	s := open(t, app, api, "/accounts?open=confirm")
	focused := func(id string) func() bool { return func() bool { return s.FocusedID() == id } }
	enter(s, "Everyday Checking", "2,400")
	s.Press("button", "Save Everyday Checking")
	s.WaitFor("the caret in the next line", focused("check-savings"))
	s.Press("button", "Rainy Day Savings is still right")
	s.WaitFor("the caret at the end", focused("round-done"))
}

// The balances that were confirmed lately are folded away while others wait, and open when there is nothing else.
func TestLatelyConfirmedIsOpenWhenNothingWaits(t *testing.T) {
	for waits, list := range map[bool][]domain.Account{true: {checking(), savings()}, false: {checking()}} {
		app, api := household(t, list...)
		s := open(t, app, api, "/accounts?open=confirm")
		s.WaitFor("the round", has(s, "Confirmed lately (1)"))
		_, unfolded := s.QueryAll("#lately")[0].Attr("open")
		if unfolded == waits {
			t.Errorf("another waits %v: open %v", waits, unfolded)
		}
	}
}

// A move is remembered under what somebody wrote about it, and else as what it is. A bill counts as paid unless the
// link said that this is an extra payment.
func TestWhatIsRememberedOfAMove(t *testing.T) {
	for note, want := range map[string]string{"": "Transfer", "For the roof": "For the roof"} {
		app, api := household(t, checking(), savings())
		s := open(t, app, api, "/accounts?open=transfer&account=checking&to=savings&amount=10.00")
		inDrawer(s, "More choices")
		enter(s, "Note", note)
		s.Press("button", "Move money")
		s.WaitFor("the message", has(s, "Money moved"))
		for _, row := range kerneltest.All(t, app.Fixture, kernel.Transactions) {
			if row.Desc != want {
				t.Errorf("%q is remembered as %q", note, row.Desc)
			}
		}
	}
	for _, extra := range []bool{false, true} {
		owed := sapphire()
		owed.DueDayOfMonth, owed.MinPayment = 25, usd(200_00)
		app, api := household(t, checking(), owed)
		address := "/accounts?open=transfer&account=checking&to=sapphire&amount=200.00"
		if extra {
			address += "&extra=1"
		}
		s := open(t, app, api, address)
		s.WaitFor("the switch", has(s, "This pays the bill due"))
		s.Press("button", "Move money")
		s.WaitFor("the message", has(s, "Money moved"))
		if paid := strings.Contains(fmt.Sprint(app.Store.Dump()), "occurrences:paid"); paid == extra {
			t.Errorf("extra %v: the bill is marked as paid: %v", extra, paid)
		}
	}
}

// A rule that waits says so.
func TestARuleThatIsPausedSaysSo(t *testing.T) {
	for _, enabled := range []bool{true, false} {
		app, api := household(t, checking(), savings())
		kerneltest.Seed(t, app.Fixture, kernel.SweepRules, domain.SweepRule{ID: "rest", SourceAccountID: "checking", DestAccountID: "savings", KeepMinor: 1_000_00, Cadence: domain.SweepMonthly, Enabled: enabled})
		s := open(t, app, api, "/accounts?open=spare")
		s.WaitFor("the rule", has(s, "Keep $1,000 in Everyday Checking"))
		if paused := has(s, "Paused")(); paused == enabled {
			t.Errorf("enabled %v: it is called paused: %v", enabled, paused)
		}
	}
}

// The menu of the page has what can be done now, and no heading or line above nothing.
func TestTheMenuOfThePage(t *testing.T) {
	away := asset("old", "Old Checking", domain.TypeChecking, 0)
	away.Archived = true
	for name, c := range map[string]struct {
		list []domain.Account
		role domain.MemberRole
		want []string
	}{
		"one account":      {[]domain.Account{checking()}, "", []string{"Groups", "Banks"}},
		"two":              {[]domain.Account{checking(), savings()}, "", []string{"Move money", "Groups", "Banks", "Spare money"}},
		"an archived one":  {[]domain.Account{checking(), away}, "", []string{"Groups", "Banks", "|", "Show archived accounts"}},
		"only an archived": {[]domain.Account{away}, "", []string{"Add account", "Groups", "Banks", "|", "Show archived accounts"}},
		"a viewer":         {[]domain.Account{checking(), away}, domain.RoleViewer, []string{"Show archived accounts"}},
	} {
		t.Run(name, func(t *testing.T) {
			app, api := household(t, c.list...)
			if c.role != "" {
				app.Identity.Become(c.role)
			}
			s := open(t, app, api, "/accounts")
			trigger := func() bool { return len(s.QueryAll("header button[aria-haspopup=menu]")) > 0 }
			s.WaitFor("the menu", trigger)
			s.User.Click(s.QueryAll("header button[aria-haspopup=menu]")[0])
			var got []string
			for _, entry := range s.QueryAll(`[role=menuitem], [role=menuitemcheckbox], [role=separator]`) {
				if text := strings.TrimSpace(entry.Text()); text != "" {
					got = append(got, text)
				} else {
					got = append(got, "|")
				}
			}
			if !slices.Equal(got, c.want) {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
}

// A group held in one other currency shows that currency, one in several shows what it is made of, and one without a
// rate shows its amounts and no total.
func TestWhatAGroupIsMadeOf(t *testing.T) {
	in := func(id, code string, minor int64) domain.Account {
		out := asset(id, "Account "+id, domain.TypeChecking, 0)
		out.Currency, out.OpeningBalance = code, money.New(minor, code)
		return out
	}
	for name, c := range map[string]struct {
		list  []domain.Account
		has   string
		lacks string
	}{
		"the currency of the household": {[]domain.Account{checking()}, "Cash and savings$2,431.18Everyday", "about"},
		"another one without a rate":    {[]domain.Account{in("euro", "EUR", 90_00)}, "€90, no exchange rate", "Cash and savings$"},
		"both without a rate":           {[]domain.Account{checking(), in("euro", "EUR", 90_00)}, "$2,431.18", "about"},
	} {
		app, api := household(t, c.list...)
		s := open(t, app, api, "/accounts?view=kind")
		s.WaitFor("the group", has(s, "Cash and savings"))
		if !has(s, c.has)() || !lacks(s, c.lacks)() {
			t.Errorf("%s: %s", name, s.Text())
		}
	}
}

// Somebody who can only look sees the documents of an account, and no way to add or delete one.
func TestAViewerOnlyLooksAtDocuments(t *testing.T) {
	account := checking()
	account.DocRefs = []domain.AccountDocRef{{ArtifactID: "policy", Label: "Car policy", AttachedAt: noon(2)}}
	for role, may := range map[domain.MemberRole]bool{domain.RoleOwner: true, domain.RoleViewer: false} {
		app, api := household(t, account)
		app.Identity.Become(role)
		s := open(t, app, api, "/accounts?open=checking")
		s.WaitFor("the document", has(s, "Car policy"))
		if n := len(s.QueryAll(`[id="attach-document"]`)); (n > 0) != may || slices.Contains(texts(s, `[role="dialog"] button`), "Delete") != may {
			t.Errorf("%s may change documents: %v, want %v", role, !may, may)
		}
	}
}

// Statements before are listed with how far off they were, and only the latest can be taken back into work.
func TestTheStatementsBefore(t *testing.T) {
	account := checking()
	account.Reconciliations = []domain.Reconciliation{
		{At: noon(5), StatementDate: day(4), StatementBalance: usd(2_431_18)},
		{At: noon(12), StatementDate: day(11), StatementBalance: usd(2_400_00), DifferenceMinor: -31_18, Forced: true},
	}
	app, api := household(t, account)
	s := open(t, app, api, "/accounts?match=checking")
	s.WaitFor("the statements", has(s, "Past statements"))
	s.WaitFor("the statements", has(s, "Mar 11, 2026", "Mar 4, 2026"))
	if n, off := len(s.QueryAll(`[role="dialog"] [data-control="action-reopen"]`)), strings.Count(s.Text(), "Off by $31.18"); n != 1 || off != 1 || strings.Count(s.Text(), "Off by") != 1 {
		t.Errorf("%d can be taken back, %d are off: %s", n, off, s.Text())
	}
}

// Past statements on a debt say whether you owed or had money in your favor, never a raw minus sign.
func TestPastStatementsOnADebtShowWordsNotMinus(t *testing.T) {
	account := card("sapphire", "Sapphire Card", 500_00)
	account.Reconciliations = []domain.Reconciliation{
		{At: noon(5), StatementDate: day(4), StatementBalance: usd(-500_00)},
		{At: noon(12), StatementDate: day(11), StatementBalance: usd(0)},
		{At: noon(16), StatementDate: day(15), StatementBalance: usd(100_00)},
	}
	app, api := household(t, account)
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		domain.Transaction{ID: "pay-1", AccountID: "sapphire", Date: day(10), Payee: "Payment", Amount: usd(500_00), Cleared: true},
		domain.Transaction{ID: "refund-1", AccountID: "sapphire", Date: day(14), Payee: "Refund", Amount: usd(100_00), Cleared: true},
	)
	s := open(t, app, api, "/accounts?match=sapphire")
	s.WaitFor("the statements", has(s, "Past statements", "Mar 15, 2026", "Mar 11, 2026", "Mar 4, 2026"))
	past := s.QueryAll(`[id="past"]`)[0].Text()
	if !strings.Contains(past, "You owe") || !strings.Contains(past, "$500.00") || strings.Contains(past, "−") {
		t.Errorf("owed past statement was wrong: %q", past)
	}
	if !strings.Contains(past, "In your favor") || !strings.Contains(past, "$100.00") {
		t.Errorf("in-favor past statement was wrong: %q", past)
	}
}
