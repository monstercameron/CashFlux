// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package accounts_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// old makes an account one of those that are asked about.
func old(a domain.Account) domain.Account {
	a.BalanceAsOf = time.Date(2025, time.November, 9, 16, 0, 0, 0, time.UTC)
	return a
}

func TestUpdateOneBalance(t *testing.T) {
	app, api := household(t, checking())
	s := open(t, app, api, "/accounts?confirm=checking")
	enter(s, "Balance of Everyday Checking", "2,541.18")
	s.WaitFor("what it does", has(s, "That is $110 more than CashFlux had."))
	s.Press("button", "Save")
	s.WaitFor("the message", has(s, "Everyday Checking updated"))
	s.WaitFor("the drawer to close", closed(s))
	if got := today(t, api, "checking"); got != usd(2_541_18) {
		t.Errorf("the account holds %v", got)
	}
	s.Press("button", "Undo")
	s.WaitFor("the balance before", has(s, "You have $2,431.18 in cash"))
}

func TestUpdateADebt(t *testing.T) {
	app, api := household(t, checking(), sapphire())
	s := open(t, app, api, "/accounts?confirm=sapphire")
	s.WaitFor("what is owed", has(s, "You owe $612.40 now. Last confirmed Mar 16."))
	enter(s, "Balance of Sapphire Card", "700")
	s.WaitFor("what it does", has(s, "You owe $87.60 more than CashFlux had."))
	s.Press("button", "Save")
	s.WaitFor("the message", has(s, "Sapphire Card updated"))
	if got := today(t, api, "sapphire"); got != usd(-700_00) {
		t.Errorf("the card stands at %v", got)
	}
}

func TestUpdateRefusesADayToCome(t *testing.T) {
	app, api := household(t, checking())
	s := open(t, app, api, "/accounts?confirm=checking")
	enter(s, "Balance of Everyday Checking", "1")
	s.Field("Day").Change("2026-03-20")
	s.Press("button", "Save")
	s.WaitFor("the refusal", has(s, "Pick today or an earlier day."))
	if got := today(t, api, "checking"); got != usd(2_431_18) {
		t.Errorf("the account holds %v", got)
	}
}

// "Still right" is about the balance on the screen, and that is the one of today. With another day it confirmed today
// all the same.
func TestAnotherDayNeedsItsBalance(t *testing.T) {
	app, api := household(t, old(checking()))
	s := open(t, app, api, "/accounts?confirm=checking")
	s.Field("Day").Change("2026-03-10")
	s.WaitFor("the button", lacks(s, "Still right"))
	s.PressInDrawer("Save")
	s.WaitFor("what is missing", has(s, "Fill this in."))
	if got := stored(t, app, "checking").BalanceAsOf; !got.Equal(old(checking()).BalanceAsOf) {
		t.Errorf("the balance of today was confirmed at %v", got)
	}
	s.Field("Day").Change("2026-03-18")
	s.WaitFor("the button", has(s, "Still right"))
}

// The button said "Still right" while the field held text that is no amount, and a day that was emptied counted as today.
func TestTheButtonOfABalanceSaysWhatItDoes(t *testing.T) {
	app, api := household(t, old(checking()))
	s := open(t, app, api, "/accounts?confirm=checking")
	enter(s, "Balance of Everyday Checking", "abc")
	s.WaitFor("the button", lacks(s, "Still right"))
	enter(s, "Balance of Everyday Checking", "")
	s.WaitFor("the button", has(s, "Still right"))

	enter(s, "Balance of Everyday Checking", "2,500")
	s.Field("Day").Change("")
	s.WaitFor("no word about today", lacks(s, "than CashFlux had"))
	s.PressInDrawer("Save")
	s.WaitFor("the refusal", has(s, "Choose the day this balance is for."))
	if got := today(t, api, "checking"); got != usd(2_431_18) {
		t.Errorf("the account holds %v", got)
	}
}

func TestUpdateBalancesInARound(t *testing.T) {
	app, api := household(t, old(checking()), savings(), old(sapphire()))
	s := open(t, app, api, "/accounts?open=confirm")
	enter(s, "Rainy Day Savings", "9,420")
	s.Press("button", "Save Rainy Day Savings")
	s.WaitFor("the line to close", has(s, "Rainy Day Savings: now $9,420"))
	s.Press("button", "Everyday Checking is still right")
	s.WaitFor("the message", has(s, "1 balance confirmed"))
	s.WaitFor("the line to close", has(s, "Everyday Checking: now $2,431.18"))
	if got := today(t, api, "savings"); got != usd(9_420_00) {
		t.Errorf("the savings are %v", got)
	}
	s.WaitFor("one to be left", has(s, "1 of 3 balances needs confirming."))
	s.Press("button", "Done")
	s.WaitFor("the drawer to close", closed(s))
}

// The kernel puts what was confirmed last at the end. In the open drawer the line stays where it is, so nothing
// moves under the thumb and the list it is in does not fold.
func TestALineKeepsItsPlaceWhenItIsConfirmed(t *testing.T) {
	first := savings()
	first.BalanceAsOf = noon(15)
	app, api := household(t, checking(), first)
	s := open(t, app, api, "/accounts?open=confirm")
	inOrder := func() bool {
		text := s.Text()
		text = text[max(0, strings.LastIndex(text, "Confirmed lately")):]
		first, second := strings.Index(text, "Rainy Day Savings"), strings.Index(text, "Everyday Checking")
		return 0 <= first && first < second
	}
	s.WaitFor("the balance that waits longest to be the first", inOrder)
	s.Press("button", "Rainy Day Savings is still right")
	s.WaitFor("the line to close", has(s, "Rainy Day Savings: now $9,310"))
	s.WaitFor("the message", has(s, "1 balance confirmed"))
	s.WaitFor("the line that was confirmed to be where it was", inOrder)
}

// The list named the bank of each account, or said that there is none, only when some account has a bank.
func TestBanksAreNamedWhenThereAreAny(t *testing.T) {
	banked := checking()
	banked.Institution = "First Bank"
	for want, list := range map[string][]domain.Account{"First Bank": {banked, savings()}, "": {checking(), savings()}} {
		app, api := household(t, list...)
		s := open(t, app, api, "/accounts?open=confirm")
		s.WaitFor("the lines", has(s, "Rainy Day Savings"))
		var banks []string
		for _, name := range s.QueryAll(`[role="dialog"] h3`) {
			banks = append(banks, name.Text())
		}
		if named := len(banks) == 2 && slices.Contains(banks, want); named != (want != "") {
			t.Errorf("the banks are %q, want %q", banks, want)
		}
	}
}

func TestAllAreStillRight(t *testing.T) {
	app, api := household(t, old(checking()), savings())
	s := open(t, app, api, "/accounts")
	s.Press("button", "Update balances")
	s.Press("button", "All are still right")
	s.WaitFor("the message", has(s, "2 balances confirmed"))
	s.WaitFor("the answer", has(s, "Every balance is confirmed."))
	s.Press("button", "Undo")
	s.WaitFor("the answer before", has(s, "so the real amounts may be different"))
}

// Whoever types looks at the field. That the line shows the other balance by now does not mean that somebody saw it.
func TestABalanceThatChangedMeanwhile(t *testing.T) {
	for _, shown := range []bool{false, true} {
		app, api := household(t, old(checking()))
		s := open(t, app, api, "/accounts?open=confirm")
		enter(s, "Everyday Checking", "2,500")
		spend(t, app, "lunch", "checking", -10_00, 18)
		if shown {
			app.Tell(t.Context(), "sync.changed")
			s.WaitFor("the other balance", has(s, "$2,421.18 now."))
		}
		s.Press("button", "Save Everyday Checking")
		s.WaitFor("the warning", has(s, "This changed meanwhile and is now $2,421.18. Save again to use yours."))
		s.Press("button", "Save Everyday Checking")
		s.WaitFor("the line to close", has(s, "Everyday Checking: now $2,500"))
		if got := today(t, api, "checking"); got != usd(2_500_00) {
			t.Errorf("shown %v: the account holds %v", shown, got)
		}
	}
}

func spend(t *testing.T, app *webuitest.App, id, account string, minor int64, on int) {
	t.Helper()
	kerneltest.Seed(t, app.Fixture, kernel.Transactions, domain.Transaction{ID: id, AccountID: account, Date: day(on), Payee: id, Amount: usd(minor)})
}

func TestMatchAStatement(t *testing.T) {
	app, api := household(t, checking())
	spend(t, app, "Rent", "checking", -1_000_00, 3)
	spend(t, app, "Groceries", "checking", -31_18, 5)
	spend(t, app, "Lunch", "checking", -20_00, 17)
	s := open(t, app, api, "/accounts?match=checking")
	s.Field("Last day").Change("2026-03-10")
	enter(s, "Balance on that day", "1,400")
	s.Press("button", "Next")
	s.WaitFor("the difference", has(s, "$1,031.18 still to explain. The statement has less than you ticked."))
	s.WaitFor("the later one", has(s, "1 later transaction left out"))
	s.Press("button", "Tick all 2: that makes it match")
	s.WaitFor("the match", has(s, "Everyday Checking matches the statement of Mar 10, 2026."))
	s.Press("button", "Next")
	s.Press("button", "Finish")
	s.WaitFor("the message", has(s, "Everyday Checking matched through Mar 10, 2026"))
	s.WaitFor("the drawer to close", closed(s))
	s = open(t, app, api, "/accounts?match=checking")
	s.WaitFor("the day", has(s, "Matched through Mar 10, 2026."))
}

func TestMatchWithACorrection(t *testing.T) {
	app, api := household(t, checking())
	spend(t, app, "Rent", "checking", -1_000_00, 3)
	s := open(t, app, api, "/accounts?match=checking")
	s.Field("Last day").Change("2026-03-10")
	enter(s, "Balance on that day", "1,400")
	s.Press("button", "Next")
	s.WaitFor("the list", has(s, "Rent"))
	s.User.Click(s.QueryAll(`#ticks [role="option"]`)[0])
	s.WaitFor("the difference", has(s, "$31.18 still to explain."))
	s.Press("button", "It does not add up")
	s.WaitFor("the sentence", has(s, "The statement has $31.18 less than you ticked."))
	s.Press("button", "Add correction")
	s.WaitFor("the match", has(s, "Everyday Checking matches the statement of Mar 10, 2026."))
	s.Press("button", "Back")
	s.Press("button", "Start over")
	s.WaitFor("the message", has(s, "Ticks and corrections taken back"))
	if n := len(kerneltest.All(t, app.Fixture, kernel.Transactions)); n != 1 {
		t.Errorf("%d transactions are left", n)
	}
}

// Whoever was ticking when somebody else finished the statement, or took it back, sat before an empty sentence and buttons
// that led nowhere.
func TestAStatementFinishedElsewhereIsAskedForAgain(t *testing.T) {
	left := usd(-1_031_18)
	for name, elsewhere := range map[string]func(*webuitest.App, accounts.API, kernel.Receipt) error{
		"finished": func(_ *webuitest.App, api accounts.API, _ kernel.Receipt) error {
			now, err := api.Reconciliation(t.Context(), "checking", nil)
			if err == nil {
				_, err = api.FinishReconciliation(t.Context(), "checking", accounts.Finish{Statement: now.Statement, Accepted: &left})
			}
			return err
		},
		"taken back": func(app *webuitest.App, _ accounts.API, kept kernel.Receipt) error {
			_, err := app.Kernel.Undo(t.Context(), kept)
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			app, api := household(t, checking())
			spend(t, app, "Rent", "checking", -1_000_00, 3)
			balance := usd(1_400_00)
			kept, err := api.KeepStatement(t.Context(), "checking", accounts.Statement{Balance: &balance, Day: day(18)})
			if err != nil {
				t.Fatal(err)
			}
			s := open(t, app, api, "/accounts?match=checking")
			s.WaitFor("the list", has(s, "Rent", "still to explain"))
			if err := elsewhere(app, api, kept); err != nil {
				t.Fatal(err)
			}
			s.WaitFor("the statement to be asked for", has(s, "Balance on that day", "Last day"))
			enter(s, "Balance on that day", "1,431.18")
			s.Press("button", "Next")
			s.WaitFor("the list", has(s, "Rent"))
		})
	}
}

// With nothing left to tick the form spoke of "what you ticked", and it offered no way to look for what is wrong.
func TestMatchWithNothingToTick(t *testing.T) {
	app, api := household(t, checking())
	s := open(t, app, api, "/accounts?match=checking")
	enter(s, "Balance on that day", "2,400")
	s.Press("button", "Next")
	s.WaitFor("the difference", has(s, "The statement has $31.18 less than CashFlux.", "There is nothing left to tick up to this day."))
	s.Press("button", "It does not add up")
	s.WaitFor("the ways out", has(s, "Something in CashFlux is wrong, or there twice."))
	leadsTo(t, s, "#look", "/transactions?account=checking&to=2026-03-18")
}

// The message of a match that does not add up was the one of a match that does.
func TestWhatStaysUnexplainedIsSaid(t *testing.T) {
	app, api := household(t, checking())
	s := open(t, app, api, "/accounts?match=checking")
	s.Field("Last day").Change("2026-03-10")
	enter(s, "Balance on that day", "2,400")
	s.Press("button", "Next")
	s.Press("button", "It does not add up")
	s.Press("button", "Finish anyway")
	s.WaitFor("the message", has(s, "Everyday Checking matched through Mar 10, 2026. $31.18 stayed unexplained."))
}

func leadsTo(t *testing.T, s *webuitest.Screen, control, want string) {
	t.Helper()
	s.WaitFor(control+" to lead to "+want, func() bool {
		found := s.QueryAll(control)
		if len(found) == 0 {
			return false
		}
		got, _ := found[0].Attr("href")
		return got == want
	})
}

// Both ways out are about the days of the statement. They led to the transactions of this month and to a new one of
// today, which does not count for the statement.
func TestTheWaysOutKeepTheDaysOfTheStatement(t *testing.T) {
	app, api := household(t, checking())
	s := open(t, app, api, "/accounts?match=checking")
	s.Field("Last day").Change("2026-02-28")
	enter(s, "Balance on that day", "2,431.18")
	s.Press("button", "Next")
	s.Press("button", "Finish")
	s.WaitFor("the drawer to close", closed(s))
	s = open(t, app, api, "/accounts?match=checking")
	s.Field("Last day").Change("2026-03-10")
	enter(s, "Balance on that day", "2,400")
	s.Press("button", "Next")
	s.Press("button", "It does not add up")
	s.WaitFor("the ways out", has(s, "Something in CashFlux is wrong, or there twice."))
	leadsTo(t, s, "#look", "/transactions?account=checking&from=2026-03-01&to=2026-03-10")
	leadsTo(t, s, `[role="dialog"] #add`, "/transactions?account=checking&day=2026-03-10&open=new")

	// Matching the same day again must not invert the range (from=2026-03-11&to=2026-03-10).
	s.Press("button", "Back")
	s.Press("button", "Back")
	enter(s, "Balance on that day", "2,431.18")
	s.Press("button", "Next")
	s.Press("button", "Finish")
	s.WaitFor("the drawer to close", closed(s))
	s = open(t, app, api, "/accounts?match=checking")
	s.Field("Last day").Change("2026-03-10")
	enter(s, "Balance on that day", "2,400")
	s.Press("button", "Next")
	s.Press("button", "It does not add up")
	s.WaitFor("the ways out on the same day", has(s, "Something in CashFlux is wrong, or there twice."))
	leadsTo(t, s, "#look", "/transactions?account=checking&from=2026-03-01&to=2026-03-10")
}

// For an earlier day the form said how far the amount was from what CashFlux had, and showed only what it has today.
func TestAnEarlierBalanceSaysWhatCashFluxHad(t *testing.T) {
	app, api := household(t, checking(), sapphire())
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		domain.Transaction{ID: "pay", AccountID: "checking", Date: day(12), Amount: usd(1_000_00), Desc: "Salary"},
		domain.Transaction{ID: "shoes", AccountID: "sapphire", Date: day(12), Amount: usd(-50_00), Desc: "Shoes"})
	s := open(t, app, api, "/accounts?confirm=checking")
	enter(s, "Balance of Everyday Checking", "2,500")
	s.WaitFor("only the difference for today", has(s, "That is $931.18 less than CashFlux had."))
	if has(s, "Every balance since then")() {
		t.Error("a balance of today changes no other")
	}
	s.Field("Day").Change("2026-03-10")
	s.WaitFor("that day and what follows", has(s, "CashFlux had $2,431.18 on Mar 10. That is $68.82 more than CashFlux had. It adds a correction. Every balance since then changes by as much."))
	s = open(t, app, api, "/accounts?confirm=sapphire")
	enter(s, "Balance of Sapphire Card", "600")
	s.Field("Day").Change("2026-03-10")
	s.WaitFor("what was owed", has(s, "In CashFlux you owed $612.40 on Mar 10. You owe $12.40 less than CashFlux had."))
}

// What saving does was still said about the amount before.
func TestAnUnreadableAmountTakesItsSentenceAway(t *testing.T) {
	app, api := household(t, checking())
	s := open(t, app, api, "/accounts?confirm=checking")
	enter(s, "Balance of Everyday Checking", "2,541.18")
	s.WaitFor("preview shown", has(s, "That is $110 more than CashFlux had."))
	enter(s, "Balance of Everyday Checking", "abc")
	s.WaitFor("stale preview cleared", lacks(s, "That is $110 more than CashFlux had."))
}

func TestAConfirmedDebtIsSaidInTheMiddleOfASentence(t *testing.T) {
	app, api := household(t, sapphire())
	s := open(t, app, api, "/accounts?open=confirm")
	s.Press("button", "Sapphire Card is still right")
	s.WaitFor("lowercase you owe", has(s, "Sapphire Card: now you owe $612.40"))
}

func TestTheStepsOfAMatchCount(t *testing.T) {
	app, api := household(t, checking())
	spend(t, app, "Rent", "checking", -1_000_00, 3)
	s := open(t, app, api, "/accounts?match=checking")
	s.Field("Last day").Change("2026-03-10")
	enter(s, "Balance on that day", "1,400")
	s.Press("button", "Next")
	s.WaitFor("the second step", has(s, "Step 2 of 3: Tick 1 of 3 completed"))
}

// A conflict while correcting an earlier day must show that day's new balance, not today's, and
// saving again must apply the typed balance for that day.
func TestAnEarlierBalanceThatChangedMeanwhile(t *testing.T) {
	for _, shown := range []bool{false, true} {
		t.Run(map[bool]string{false: "not reloaded", true: "reloaded"}[shown], func(t *testing.T) {
			app, api := household(t, old(checking()))
			// Today's balance is $3,431.18; Mar 10's balance is $2,431.18.
			spend(t, app, "pay", "checking", 1_000_00, 15)
			s := open(t, app, api, "/accounts?confirm=checking")
			s.Field("Day").Change("2026-03-10")
			enter(s, "Balance of Everyday Checking", "2,500")
			s.WaitFor("preview of earlier day", has(s, "CashFlux had $2,431.18 on Mar 10."))
			// Another change lands on Mar 9: Mar 10 becomes $2,381.18, while today becomes $3,381.18.
			spend(t, app, "groceries", "checking", -50_00, 9)
			if shown {
				app.Tell(t.Context(), "sync.changed")
				s.WaitFor("reloaded preview", has(s, "CashFlux had $2,381.18 on Mar 10."))
			}
			inDrawer(s, "Save")
			s.WaitFor("the warning with Mar 10's balance", has(s, "This changed meanwhile and is now $2,381.18. Save again to use yours."))
			inDrawer(s, "Save")
			s.WaitFor("saved", has(s, "Everyday Checking updated"))
			if got := today(t, api, "checking"); got != usd(3_500_00) {
				t.Errorf("shown %v: today's balance = %v, want $3,500.00", shown, got)
			}
		})
	}
}

// A conflict while updating a debt's balance says what you owe or have in your favor instead of
// showing a raw minus sign or an unqualified positive amount.
func TestDebtConflictMeanwhileSaysWordsNotMinus(t *testing.T) {
	for _, tc := range []struct {
		name     string
		start    int64 // owed (negative = in credit)
		delta    int64 // ledger-signed transaction added meanwhile
		wantText string
	}{
		{"owed", 500_00, -100_00, "This changed meanwhile and you now owe $600.00. Save again to use yours."},
		{"zero", 100_00, 100_00, "This changed meanwhile and is now $0.00. Save again to use yours."},
		{"in credit", 100_00, 300_00, "This changed meanwhile and you now have $200.00 in your favor. Save again to use yours."},
	} {
		for _, mode := range []struct {
			name, url, field, press string
		}{
			{"list", "/accounts?open=confirm", "Sapphire Card", "Save Sapphire Card"},
			{"one", "/accounts?confirm=sapphire", "Balance of Sapphire Card", "Save"},
		} {
			t.Run(tc.name+"/"+mode.name, func(t *testing.T) {
				app, api := household(t, old(card("sapphire", "Sapphire Card", tc.start)))
				s := open(t, app, api, mode.url)
				enter(s, mode.field, "700")
				spend(t, app, "late", "sapphire", tc.delta, 18)
				s.Press("button", mode.press)
				s.WaitFor("conflict message", has(s, tc.wantText))
				if strings.Contains(s.Text(), "now −") {
					t.Errorf("conflict message showed a minus sign: %s", s.Text())
				}
			})
		}
	}
}

// Updating balances with no accounts offers to add one instead of claiming every balance was confirmed.
func TestConfirmBalancesWithNoAccounts(t *testing.T) {
	dialogText := func(s *webuitest.Screen) string {
		dialogs := s.QueryAll(`[role="dialog"]`)
		if len(dialogs) == 0 {
			return ""
		}
		return dialogs[0].Text()
	}
	t.Run("empty", func(t *testing.T) {
		app, api := household(t)
		s := open(t, app, api, "/accounts?open=confirm")
		s.WaitFor("empty state", func() bool {
			text := dialogText(s)
			return strings.Contains(text, "Start with the account you use most") &&
				strings.Contains(text, "Give it a name and what is in it today. You can add the others later.") &&
				strings.Contains(text, "Add account")
		})
		if strings.Contains(dialogText(s), "Every balance was confirmed lately") {
			t.Errorf("claimed balances were confirmed with no accounts: %s", dialogText(s))
		}
	})
	t.Run("all archived", func(t *testing.T) {
		archived := checking()
		archived.Archived = true
		app, api := household(t, archived)
		s := open(t, app, api, "/accounts?open=confirm")
		s.WaitFor("all archived", func() bool {
			return strings.Contains(dialogText(s), "All accounts are archived")
		})
		if strings.Contains(dialogText(s), "Every balance was confirmed lately") {
			t.Errorf("claimed balances were confirmed when all accounts are archived: %s", dialogText(s))
		}
	})
}
