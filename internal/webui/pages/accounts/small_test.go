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
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

func TestGroups(t *testing.T) {
	app, api := household(t, checking(), savings())
	s := open(t, app, api, "/accounts?open=groups")
	s.Press("button", "Add group")
	s.WaitFor("the form", has(s, "Name"))
	inDrawer(s, "Add group")
	s.WaitFor("the refusal", func() bool { return len(s.QueryAll(`[aria-invalid="true"]`)) > 0 })
	enter(s, "Name", "Family")
	s.Press("checkbox", "Rainy Day Savings")
	inDrawer(s, "Add group")
	s.WaitFor("the message", has(s, "Group added"))
	s.WaitFor("the list", has(s, "Family1 account"))
	groups := kerneltest.All(t, app.Fixture, kernel.AccountGroups)
	if len(groups) != 1 || !slices.Equal(groups[0].AccountIDs, []string{"savings"}) {
		t.Fatalf("stored %+v", groups)
	}
	inDrawer(s, "Edit")
	s.Press("button", "Delete group")
	s.WaitFor("the message", has(s, "Group deleted."))
	s.Press("button", "Undo")
	s.WaitFor("the group to return", has(s, "Family1 account"))
}

func TestBanks(t *testing.T) {
	app, api := household(t, checking())
	s := open(t, app, api, "/accounts?open=banks")
	s.Press("button", "Add bank")
	enter(s, "Name", "Northern Bank")
	enter(s, "Support phone", "555 0100")
	inDrawer(s, "Add bank")
	s.WaitFor("the message", has(s, "Bank added"))
	s.WaitFor("the list", has(s, "Northern BankNo accounts"))
	inDrawer(s, "Edit")
	enter(s, "Website", "northern.example")
	inDrawer(s, "Save changes")
	s.WaitFor("the message", has(s, "Changes saved"))
	s.WaitFor("it to be stored", func() bool { return kerneltest.All(t, app.Fixture, kernel.Institutions)[0].SupportURL != "" })
	s.WaitFor("the list", has(s, "Northern BankNo accounts"))
	banks := kerneltest.All(t, app.Fixture, kernel.Institutions)
	if len(banks) != 1 || banks[0].SupportURL != "northern.example" || banks[0].SupportPhone != "555 0100" {
		t.Errorf("stored %+v", banks)
	}
}

// The bank that somebody typed on an account was on the page and not in this list.
func TestABankTypedOnAnAccountIsInTheList(t *testing.T) {
	typed := checking()
	typed.Institution = "Harbor Bank"
	app, api := household(t, typed, savings())
	s := open(t, app, api, "/accounts?open=banks")
	s.WaitFor("the list", has(s, "Harbor Bank1 account"))
	inDrawer(s, "Edit")
	s.WaitFor("its form", func() bool { return s.Field("Name").Value() == "Harbor Bank" })
	if has(s, "Delete bank")() {
		t.Error("a name on an account cannot be deleted here")
	}
	enter(s, "Support phone", "555 0100")
	inDrawer(s, "Save changes")
	s.WaitFor("the message", has(s, "Changes saved"))
	s.WaitFor("the list", has(s, "Harbor Bank1 account"))
	bank := kerneltest.All(t, app.Fixture, kernel.Institutions)[0]
	s = open(t, app, api, "/accounts?open=checking")
	s.WaitFor("what is known about it", has(s, "Harbor Bank", "555 0100"))
	for _, account := range kerneltest.All(t, app.Fixture, kernel.Accounts) {
		if want := map[string]string{"checking": bank.ID}[account.ID]; account.InstitutionID != want {
			t.Errorf("%s is held at %q, want %q", account.ID, account.InstitutionID, want)
		}
	}
}

// "Its accounts are still here" and "Its accounts keep the name" were said of groups and banks that had none.
func TestWhatWasDeletedSpeaksOfItsAccountsWhenItHadAny(t *testing.T) {
	banked := checking()
	banked.InstitutionID = "north"
	for _, c := range []struct{ address, press, says, more string }{
		{"?open=groups&group=full", "Delete group", "Group deleted", ". Its accounts are still here."},
		{"?open=groups&group=empty", "Delete group", "Group deleted", ""},
		{"?open=banks&bank=north", "Delete bank", "The bank's details are deleted", ". Its accounts keep the name."},
		{"?open=banks&bank=south", "Delete bank", "Bank deleted", ""},
	} {
		app, api := household(t, banked, savings())
		kerneltest.Seed(t, app.Fixture, kernel.Institutions, domain.Institution{ID: "north", Name: "Northern Bank"}, domain.Institution{ID: "south", Name: "Southern Bank"})
		kerneltest.Seed(t, app.Fixture, kernel.AccountGroups, domain.AccountGroup{ID: "full", Name: "Family", AccountIDs: []string{"savings"}}, domain.AccountGroup{ID: "empty", Name: "Later"})
		s := open(t, app, api, "/accounts"+c.address)
		inDrawer(s, c.press)
		s.WaitFor(c.says, has(s, c.says+c.more))
		if c.more == "" && has(s, "Its accounts")() {
			t.Errorf("%s speaks of accounts that it had not", c.address)
		}
	}
}

func TestSpareMoney(t *testing.T) {
	app, api := household(t, checking(), savings())
	s := open(t, app, api, "/accounts?open=spare")
	s.Press("button", "Add rule")
	s.Field("Account").Change("checking")
	enter(s, "Keep in it", "1,000")
	s.Field("Move the rest to").Change("savings")
	s.Press("button", "Add rule")
	s.WaitFor("the message", has(s, "Rule added"))
	s.WaitFor("the rule", has(s, "Keep $1,000 in Everyday Checking and move the rest to Rainy Day Savings every month"))
	s.Press("button", "Move $1,431.18 from Everyday Checking to Rainy Day Savings")
	s.WaitFor("the message", has(s, "$1,431.18 moved to Rainy Day Savings"))
	if from, to := today(t, api, "checking"), today(t, api, "savings"); from != usd(1_000_00) || to != usd(10_741_18) {
		t.Errorf("the accounts hold %v and %v", from, to)
	}
	s.Press("button", "Undo")
	s.WaitFor("the message", has(s, "Undone"))
	s.WaitFor("the suggestion to return", has(s, "Move $1,431.18"))
	s.Press("button", "Not this time: Everyday Checking to Rainy Day Savings")
	s.WaitFor("the message", has(s, "Skipped until next time"))
	s.WaitFor("the suggestion to go", lacks(s, "Move $1,431.18"))
	s.Press("button", "Delete rule from Everyday Checking to Rainy Day Savings")
	s.WaitFor("the message", has(s, "Rule deleted"))
}

func TestAPaymentThatHasNotComeIsLate(t *testing.T) {
	app, api := household(t, checking())
	kerneltest.Seed(t, app.Fixture, kernel.Recurring,
		domain.Recurring{ID: "gym", Label: "Gym", Amount: usd(-50_00), Cadence: domain.CadenceMonthly, NextDue: day(3), AccountID: "checking"},
		domain.Recurring{ID: "pay", Label: "Salary", Amount: usd(2_000_00), Cadence: domain.CadenceMonthly, NextDue: day(30), AccountID: "checking"})
	s := open(t, app, api, "/accounts?open=checking")
	s.WaitFor("the late payment", has(s, "Was due Mar 3"))
	s.WaitFor("the next one", has(s, "Mar 30"))
	if strings.Contains(s.Text(), "Was due Mar 30") {
		t.Error("a payment that is still to come is said to be late")
	}
}

func TestDetailsShowWhatIsFilledIn(t *testing.T) {
	held := checking()
	held.APY, held.Notes, held.LockUntil = 4.125, "The joint one\nSpare card: top drawer", time.Date(2027, time.May, 1, 0, 0, 0, 0, time.UTC)
	app, api := household(t, held)
	s := open(t, app, api, "/accounts?open=checking")
	for _, want := range []string{"4.125%", "The joint one", "Locked untilMay 1, 2027"} {
		s.WaitFor(want, has(s, want))
	}
	// A note of two lines was drawn as one.
	if len(s.QueryAll("dd br")) != 1 {
		t.Error("the note lost its line break")
	}
	if strings.Contains(s.Text(), "Who inherits it") {
		t.Error("the details list something that is not filled in")
	}
}

// "I owe this money" was folded away under the question that it changes.
func TestOtherAsksWhetherItIsOwed(t *testing.T) {
	app, api := household(t, checking())
	s := open(t, app, api, "/accounts?open=new")
	s.WaitFor("the form", has(s, "How much is in it now?"))
	s.Field("Kind").Change("other")
	s.WaitFor("the choice", has(s, "I owe this money"))
	if text := s.Text(); strings.Index(text, "I owe this money") > strings.Index(text, "How much is in it now?") {
		t.Errorf("the choice comes after the question it changes: %s", text)
	}
	s.Press("switch", "I owe this money")
	s.WaitFor("the question about a debt", has(s, "How much do you owe now?"))
}

// A house was asked how much is in it, which bank it is at, what interest it earns and until when it is locked.
func TestAHouseIsAskedWhatItIsWorth(t *testing.T) {
	app, api := household(t, asset("house", "Lake House", domain.TypeProperty, 300_000_00))
	s := open(t, app, api, "/accounts?open=new")
	s.WaitFor("the form", has(s, "How much is in it now?"))
	s.Field("Kind").Change("savings")
	s.Press("button", "More choices")
	s.WaitFor("the rare fields", has(s, "Interest earned per year (%)", "Locked until", "Pick one or type a new name."))
	s.Field("Kind").Change("property")
	s.WaitFor("the question about a house", has(s, "What is it worth now?", "Expected growth per year (%)"))
	for _, not := range []string{"How much is in it", "Interest earned", "Locked until", "Pick one or type a new name."} {
		if !lacks(s, not)() {
			t.Errorf("a house is asked %q", not)
		}
	}
	s = open(t, app, api, "/accounts?open=house")
	s.WaitFor("what it is worth", has(s, "Lake House is worth $300,000."))
}

// The details showed the growth of a checking account that the form had no field for, so nobody could change it.
func TestWhatIsFilledInCanBeChanged(t *testing.T) {
	grows := checking()
	grows.ExpectedReturnAPR = 0.1
	app, api := household(t, grows, savings())
	for id, want := range map[string]bool{"checking": true, "savings": false} {
		s := open(t, app, api, "/accounts?edit="+id)
		s.WaitFor("the form", has(s, "Interest earned per year (%)"))
		if has(s, "Expected growth per year (%)")() != want {
			t.Errorf("%s: asks for the expected growth, want %v", id, want)
		}
	}
}

// A car that loses value was written with a hyphen for a minus, and a rate of a few digits more than anywhere else.
func TestAYearlyRateIsWrittenLikeEveryOther(t *testing.T) {
	falls := checking()
	falls.ExpectedReturnAPR, falls.APY = -12.5, 4.123456
	app, api := household(t, falls)
	s := open(t, app, api, "/accounts?open=checking")
	s.WaitFor("the rates", has(s, "−12.5%", "4.1235%"))
}
