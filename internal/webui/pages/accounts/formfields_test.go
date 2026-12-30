// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package accounts_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/testkit"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// asked are the names of the fields in the open drawer, in their order. The answers to choose from are no fields.
func asked(s *webuitest.Screen) []string {
	var out []string
	for _, label := range s.QueryAll(`[role="dialog"] label, [role="dialog"] legend`) {
		name, _, _ := strings.Cut(label.Text(), " *")
		if id, _ := label.Attr("for"); id != "" && len(s.QueryAll(`[id="`+id+`"][type="radio"]`)) > 0 {
			continue
		}
		out = append(out, strings.TrimSpace(name))
	}
	return slices.DeleteFunc(out, func(name string) bool {
		return slices.Contains([]string{"Everyone's", "Ana", "Ben", "You owe", "In your favor"}, name)
	})
}

// The form asks only for what says something about the account: a house has no statement day, and a card is not locked.
// What somebody has filled in once is shown whatever the kind is, or nobody could take it away again.
func TestTheFormAsksWhatFitsTheAccount(t *testing.T) {
	first, always := []string{"Name", "Kind"}, []string{"Days between checks of the balance", "Who inherits it", "Notes"}
	split := []string{"Share of Ana (%)", "Share of Ben (%)"}
	with := func(a domain.Account, change func(*domain.Account)) domain.Account { change(&a); return a }
	house, other := asset("house", "House", domain.TypeProperty, 5_00), asset("other", "Coins", domain.TypeOther, 5_00)
	for name, c := range map[string]struct {
		account domain.Account
		want    [][]string
	}{
		"money in the bank": {checking(), [][]string{first, {"Bank", "Whose", "Currency", "Interest earned per year (%)", "Starting balance"}, split, always}},
		"savings":           {savings(), [][]string{first, {"Bank", "Whose", "Currency", "Interest earned per year (%)", "Locked until", "Starting balance"}, split, always}},
		"a card": {sapphire(), [][]string{first, {"Bank", "Whose", "Credit limit", "Interest per year (%)", "Minimum payment", "Payment day", "Currency",
			"Statement day", "Starting balance", "At the start"}, split, always}},
		"a card that started with nothing": {card("new", "New card", 0), [][]string{first, {"Bank", "Whose", "Credit limit", "Interest per year (%)", "Minimum payment",
			"Payment day", "Currency", "Statement day", "Starting balance"}, split, always}},
		"a debt with a lender": {with(sapphire(), func(a *domain.Account) { a.Lender = "Apex Auto Finance" }), [][]string{first, {"Bank", "Whose", "Credit limit", "Interest per year (%)", "Minimum payment",
			"Payment day", "Currency", "Statement day", "Lender", "Starting balance", "At the start"}, split, always}},
		"a house": {house, [][]string{first, {"Whose", "Currency", "Expected growth per year (%)", "Starting balance"}, split, always}},
		"a house with everything": {with(house, func(a *domain.Account) {
			a.Institution, a.APY, a.LockUntil = "Harbor Bank", 2, day(30)
		}), [][]string{first, {"Bank", "Whose", "Currency", "Interest earned per year (%)", "Expected growth per year (%)", "Locked until", "Starting balance"}, split, always}},
		"what can be owned or owed": {other, [][]string{first, {"Bank", "Whose", "Currency", "Interest earned per year (%)",
			"Expected growth per year (%)", "Locked until", "Starting balance"}, split, always}},
		"of one person": {with(checking(), func(a *domain.Account) { a.OwnerID, a.Scope = "ana", domain.ScopeIndividual }),
			[][]string{first, {"Bank", "Whose", "Currency", "Interest earned per year (%)", "Starting balance"}, always}},
		"never asked about": {with(checking(), func(a *domain.Account) { a.FreshnessExempt = true }),
			[][]string{first, {"Bank", "Whose", "Currency", "Interest earned per year (%)", "Starting balance"}, split, always[1:]}},
	} {
		t.Run(name, func(t *testing.T) {
			app, api := household(t, c.account)
			s := open(t, app, api, "/accounts?edit="+c.account.ID)
			s.Field("Kind")
			if len(s.QueryAll(`[role="dialog"] textarea`)) == 0 { // nothing in it is filled in, so it opens closed
				inDrawer(s, "More choices")
			}
			s.Field("Notes")
			if asks := has(s, "I owe this money")(); asks != (c.account.Type == domain.TypeOther) {
				t.Errorf("it asks whether it is owed: %v", asks)
			}
			if got, want := asked(s), slices.Concat(c.want...); !slices.Equal(got, want) {
				t.Errorf("got  %q\nwant %q", got, want)
			}
		})
	}
}

// Whose an account is is no question to a household of one. Three can be seen at once, and more are a list.
func TestWhoseAnAccountIs(t *testing.T) {
	for members, want := range map[int]string{1: "", 3: "radio", 4: "select"} {
		app := webuitest.New(t)
		for _, name := range []string{"Ana", "Ben", "Cleo", "Dan"}[:members] {
			kerneltest.Seed(t, app.Fixture, kernel.Members, domain.Member{ID: strings.ToLower(name), Name: name})
		}
		kerneltest.Seed(t, app.Fixture, kernel.Accounts, checking())
		s := open(t, app, accounts.New(app.Kernel), "/accounts?edit=checking")
		s.Field("Notes")
		got := ""
		switch {
		case !has(s, "Whose")():
		case len(s.QueryAll(`[role="dialog"] input[type="radio"]`)) == members+1:
			got = "radio"
		case slices.ContainsFunc(s.QueryAll(`[role="dialog"] option`), func(one *testkit.TestEl) bool { return one.Text() == "Everyone's" }):
			got = "select"
		}
		if got != want || has(s, "Share of")() != (want != "") {
			t.Errorf("%d members: %q, want %q, and shares %v", members, got, want, has(s, "Share of")())
		}
	}
}

// What transactions fix can be seen in the form before saving refuses it, and a debt of a kind that can also be owned
// stays a debt.
func TestTheFormSaysWhatCannotChange(t *testing.T) {
	loan := card("lent", "Lent by Sam", 300_00)
	loan.Type, loan.CreditLimit = domain.TypeOther, usd(0)
	app, api := household(t, loan)
	for _, fixed := range []bool{false, true} {
		if fixed {
			spend(t, app, "part", "lent", 20_00, 4)
		}
		s := open(t, app, api, "/accounts?edit=lent")
		_, disabled := s.Field("Currency").Attr("disabled")
		if disabled != fixed || has(s, "It has transactions, so it stays something you own or something you owe.")() != fixed || has(s, "I owe this money")() == fixed {
			t.Errorf("with a transaction %v: the currency is fixed %v: %s", fixed, disabled, s.Text())
		}
		if !fixed {
			continue
		}
		enter(s, "Name", "Lent by Samira")
		s.Press("button", "Save changes")
		s.WaitFor("the message", has(s, "Changes saved"))
		if got := stored(t, app, "lent"); !got.IsLiability() || got.Name != "Lent by Samira" {
			t.Errorf("it became %+v", got)
		}
	}
}

// A card that began with money of the household on it says so in its form, and saving the form keeps it.
func TestACardThatBeganInYourFavor(t *testing.T) {
	app, api := household(t, card("card", "Blue card", -25_00))
	s := open(t, app, api, "/accounts?edit=card")
	if way, amount := s.Find("radio", "In your favor"), s.Field("Starting balance").Value(); !way.Checked() || amount != "25.00" {
		t.Errorf("it began with %s, in your favor %v", amount, way.Checked())
	}
	enter(s, "Name", "Green card")
	s.Press("button", "Save changes")
	s.WaitFor("the message", has(s, "Changes saved"))
	if got := today(t, api, "card"); got != usd(25_00) {
		t.Errorf("the card holds %v", got)
	}
}

// A new minimum payment does not change those that were made. The form says so where there is one to change.
func TestTheMinimumPaymentSaysSinceWhenItCounts(t *testing.T) {
	for _, amount := range []int64{0, 35_00} {
		paid := sapphire()
		paid.MinPayment = usd(amount)
		app, api := household(t, paid)
		s := open(t, app, api, "/accounts?edit=sapphire")
		s.Field("Notes")
		if says := has(s, "A new amount counts from the next payment on.")(); says != (amount > 0) {
			t.Errorf("with a minimum of %v it says so: %v", usd(amount), says)
		}
	}
}

// Checking, debit and cash accounts cannot be locked (accountedit clears LockUntil for them), so the
// form must not offer "Locked until" on those kinds and silently discard what the person typed.
func TestLockedUntilIsOnlyOfferedWhereSavingKeepsIt(t *testing.T) {
	app, api := household(t, checking())
	s := open(t, app, api, "/accounts?open=new")
	s.WaitFor("the form", has(s, "More choices"))
	inDrawer(s, "More choices")
	for _, nonLockable := range []string{"checking", "debit", "cash"} {
		s.Field("Kind").Change(nonLockable)
		if has(s, "Locked until")() {
			t.Errorf("%s offered Locked until even though saving discards it", nonLockable)
		}
	}
	s.Field("Kind").Change("savings")
	s.WaitFor("savings lock field", has(s, "Locked until"))
	enter(s, "Name", "Term CD")
	enter(s, "How much is in it now?", "500")
	s.Field("Locked until").Change("2027-06-01")
	inDrawer(s, "Add account")
	s.WaitFor("account added", has(s, "Account added"))
	var found bool
	for _, a := range kerneltest.All(t, app.Fixture, kernel.Accounts) {
		if a.Name == "Term CD" {
			found = true
			if a.LockUntil.Format("2006-01-02") != "2027-06-01" {
				t.Errorf("savings LockUntil = %v, want 2027-06-01", a.LockUntil)
			}
		}
	}
	if !found {
		t.Fatal("Term CD was not saved")
	}
}

// Changing a card with transactions to Other keeps its debt fields visible in the form and drops its credit limit.
func TestChangingACardWithTransactionsToOtherKeepsDebtFieldsAndDropsLimit(t *testing.T) {
	c := card("card", "Family Card", 150_00)
	c = c.WithRateAPR(20)
	c.CreditLimit, c.MinPayment, c.DueDayOfMonth = usd(5_000_00), usd(50_00), 20
	app, api := household(t, c)
	spend(t, app, "groceries", "card", 50_00, 4)

	s := open(t, app, api, "/accounts?edit=card")
	s.Field("Credit limit")
	s.Field("Kind").Change(string(domain.TypeOther))
	s.WaitFor("credit limit hidden", func() bool { return !has(s, "Credit limit")() })
	for _, label := range []string{"Interest per year (%)", "Minimum payment", "Payment day"} {
		if !has(s, label)() {
			t.Errorf("debt field %q disappeared after switching Kind to Other", label)
		}
	}
	if has(s, "Interest earned per year (%)")() {
		t.Error("asset field appeared for a debt switched to Other")
	}

	s.Press("button", "Save changes")
	s.WaitFor("saved", has(s, "Changes saved"))
	got := stored(t, app, "card")
	if got.Type != domain.TypeOther || !got.IsLiability() {
		t.Fatalf("saved account = %+v, want Other liability", got)
	}
	if !got.CreditLimit.IsZero() {
		t.Errorf("CreditLimit = %v, want zero after switching to Other", got.CreditLimit)
	}
	if rate, ok := got.RateAPR(); !ok || rate != 20 || got.MinPayment != usd(50_00) || got.DueDayOfMonth != 20 {
		t.Errorf("debt terms lost: apr=(%v,%v) min=%v due=%d", rate, ok, got.MinPayment, got.DueDayOfMonth)
	}
}

// An Other account that counts as a debt reports monthly cash flow (not asset valuation change)
// and offers "Match with a statement" in its More menu.
func TestOtherDebtDrawerShowsMonthlyFlowAndMatchMenu(t *testing.T) {
	c := card("other-debt", "Private Debt", 0)
	c.Type = domain.TypeOther
	app, api := household(t, checking(), c)
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		domain.Transaction{ID: "old", AccountID: "other-debt", Date: day(-25), Amount: usd(-100_00), Desc: "Earlier"},
		domain.Transaction{ID: "buy", AccountID: "other-debt", Date: day(5), Amount: usd(-300_00), Desc: "Charge"},
		domain.Transaction{ID: "pay-out", AccountID: "checking", Date: day(10), Amount: usd(-300_00), TransferAccountID: "other-debt", Desc: "Payment"},
		domain.Transaction{ID: "pay", AccountID: "other-debt", Date: day(10), Amount: usd(300_00), TransferAccountID: "checking", Desc: "Payment"},
	)

	s := open(t, app, api, "/accounts?open=other-debt")
	s.WaitFor("monthly flow shown", has(s, "In $0 and out $300 this month, without transfers. Transfers brought $300 this month."))
	if has(s, "No change this month.")() {
		t.Errorf("Other debt drawer showed valuation text instead of debt flow: %s", s.Text())
	}
	inDrawer(s, "More")
	if !has(s, "Match with a statement")() {
		t.Errorf("Other debt More menu hid Match with a statement: %s", s.Text())
	}
}

// A new loan asks for Bank, not Lender, while an existing loan that already has a Lender keeps it
// editable so no saved data is lost.
func TestLenderIsOnlyAskedWhenAlreadyFilledIn(t *testing.T) {
	loan := card("car", "Car Loan", 10_000_00)
	loan.Type, loan.CreditLimit, loan.Lender = domain.TypeLoan, usd(0), "Apex Auto Finance"
	app, api := household(t, checking(), loan)

	// New loan form does not ask for Lender.
	s := open(t, app, api, "/accounts?open=new&kind=loan")
	s.WaitFor("add loan form", has(s, "More choices"))
	inDrawer(s, "More choices")
	s.Field("Notes")
	if has(s, "Lender")() {
		t.Error("new loan form asked for Lender beside Bank")
	}

	// Existing loan with Lender shows it and preserves changes.
	s = open(t, app, api, "/accounts?edit=car")
	s.WaitFor("lender shown", has(s, "Lender"))
	if got := s.Field("Lender").Value(); got != "Apex Auto Finance" {
		t.Fatalf("Lender value = %q, want Apex Auto Finance", got)
	}
	enter(s, "Lender", "Apex Servicing")
	s.Press("button", "Save changes")
	s.WaitFor("saved", has(s, "Changes saved"))
	if got := stored(t, app, "car").Lender; got != "Apex Servicing" {
		t.Errorf("saved Lender = %q, want Apex Servicing", got)
	}
}

// Typing a trailing "%" (such as "24.99%" pasted from a bank's website) into an account's yearly
// rate field is accepted, and an unreadable entry suggests "1234.50" rather than "1234.500000".
func TestRateFieldsAcceptTrailingPercentAndGiveReadableExample(t *testing.T) {
	app, api := household(t, checking())
	s := open(t, app, api, "/accounts?open=new&kind=credit_card")
	s.WaitFor("card form", has(s, "Interest per year (%)"))
	enter(s, "Name", "Visa")
	enter(s, "How much do you owe now?", "500")
	enter(s, "Interest per year (%)", "abc")
	inDrawer(s, "Add account")
	s.WaitFor("number error", has(s, "Type a number, such as"))
	if has(s, "1234.500000")() {
		t.Errorf("error message printed six decimal zeros: %s", s.Text())
	}
	if !has(s, "1234.50")() {
		t.Errorf("error message missing readable example 1234.50: %s", s.Text())
	}
	enter(s, "Interest per year (%)", "24.99%")
	inDrawer(s, "Add account")
	s.WaitFor("card added", has(s, "Account added"))
	var found bool
	for _, a := range kerneltest.All(t, app.Fixture, kernel.Accounts) {
		if a.Name == "Visa" {
			found = true
			if apr, ok := a.RateAPR(); !ok || apr != 24.99 {
				t.Errorf("Visa APR = (%v, %v), want (24.99, true)", apr, ok)
			}
		}
	}
	if !found {
		t.Fatal("Visa was not saved")
	}

	// Savings yield also accepts comma decimal with trailing "%" and multi-decimal point rates.
	s = open(t, app, api, "/accounts?open=new&kind=savings")
	s.WaitFor("savings form", has(s, "More choices"))
	inDrawer(s, "More choices")
	s.WaitFor("yield field", has(s, "Interest earned per year (%)"))
	enter(s, "Name", "HYSA")
	enter(s, "How much is in it now?", "1000")
	enter(s, "Interest earned per year (%)", "4,25%")
	inDrawer(s, "Add account")
	s.WaitFor("savings added", has(s, "Account added"))
	found = false
	for _, a := range kerneltest.All(t, app.Fixture, kernel.Accounts) {
		if a.Name == "HYSA" {
			found = true
			if a.APY != 4.25 {
				t.Errorf("HYSA APY = %v, want 4.25", a.APY)
			}
		}
	}
	if !found {
		t.Fatal("HYSA was not saved")
	}
}
