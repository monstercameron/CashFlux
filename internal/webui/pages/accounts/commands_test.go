// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package accounts_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// choose picks an entry of the menu in the open drawer.
func choose(s *webuitest.Screen, entry string) {
	inDrawer(s, "More")
	s.Press("menuitem", entry)
}

func TestAddAccount(t *testing.T) {
	app, api := household(t, checking())
	s := open(t, app, api, "/accounts?open=new")
	enter(s, "Name", "Holiday Fund")
	inDrawer(s, "Add account")
	s.WaitFor("the refusal", has(s, "How much is in it now?"))
	if n := len(kerneltest.All(t, app.Fixture, kernel.Accounts)); n != 1 {
		t.Fatalf("%d accounts after a refused form", n)
	}
	enter(s, "How much is in it now?", "1,250.50")
	inDrawer(s, "Add account")
	s.WaitFor("the message", has(s, "Account added"))
	s.WaitFor("the drawer to close", closed(s))
	s.WaitFor("the total", has(s, "You have $3,681.68 in cash and savings."))
	s.Press("button", "Undo")
	s.WaitFor("the total before", has(s, "You have $2,431.18 in cash and savings."))
}

// The form asks what is in the account now, so older payments, such as those of the first file of the bank, were in it.
func TestTheAmountOfANewAccountIsTheOneOfToday(t *testing.T) {
	app, api := household(t, checking())
	for _, c := range []struct {
		kind, asks string
		want       int64
	}{{"cash", "How much is in it now?", 50_00}, {"credit_card", "How much do you owe now?", -50_00}} {
		s := open(t, app, api, "/accounts?open=new")
		enter(s, "Name", "New "+c.kind)
		s.Find("combobox", "Kind").Change(c.kind)
		enter(s, c.asks, "50")
		inDrawer(s, "Add account")
		s.WaitFor("the message", has(s, "Account added"))
		all := kerneltest.All(t, app.Fixture, kernel.Accounts)
		at := slices.IndexFunc(all, func(a domain.Account) bool { return a.Name == "New "+c.kind })
		if at < 0 {
			t.Fatalf("no new %s", c.kind)
		}
		if got := all[at].SaidBalances; len(got) != 1 || got[0].Minor != c.want || got[0].Text != "Balance correction" {
			t.Errorf("of a new %s it was said: %+v, want %d", c.kind, got, c.want)
		}
	}
}

func TestAddDebt(t *testing.T) {
	app, api := household(t, checking())
	s := open(t, app, api, "/accounts?open=new")
	enter(s, "Name", "Blue Card")
	s.Find("combobox", "Kind").Change("credit_card")
	enter(s, "How much do you owe now?", "100")
	enter(s, "Credit limit", "2000")
	enter(s, "Interest per year (%)", "19.125")
	inDrawer(s, "Add account")
	s.WaitFor("the debt", has(s, "owe $100 on cards"))
	for _, a := range kerneltest.All(t, app.Fixture, kernel.Accounts) {
		if a.Name != "Blue Card" {
			continue
		}
		if rate, ok := a.RateAPR(); a.CreditLimit != usd(2_000_00) || !ok || rate != 19.125 || today(t, api, a.ID) != usd(-100_00) {
			t.Errorf("stored %+v", a)
		}
	}
}

func TestEditAccount(t *testing.T) {
	app, api := household(t, checking(), sapphire())
	s := open(t, app, api, "/accounts?edit=checking")
	enter(s, "Name", "Shared Checking")
	s.Press("button", "Save changes")
	s.WaitFor("the message", has(s, "Changes saved"))
	s.WaitFor("the account", has(s, "Shared Checking holds $2,431.18."))
	if got := stored(t, app, "checking"); got.OpeningBalance != usd(2_431_18) || got.Type != domain.TypeChecking {
		t.Errorf("editing the name changed more: %+v", got)
	}
	s.Press("button", "Undo")
	s.WaitFor("the name before", has(s, "Everyday Checking holds"))
}

func TestEditConflict(t *testing.T) {
	app, api := household(t, checking())
	s := open(t, app, api, "/accounts?edit=checking")
	enter(s, "Name", "Mine")
	theirs := checking()
	theirs.Name = "Theirs"
	kerneltest.Seed(t, app.Fixture, kernel.Accounts, theirs)
	s.Press("button", "Save changes")
	s.Press("button", "Use mine")
	s.WaitFor("the message", has(s, "Changes saved"))
	if got := stored(t, app, "checking").Name; got != "Mine" {
		t.Errorf("the name is %q", got)
	}
}

func TestArchiveRestoreRemove(t *testing.T) {
	app, api := household(t, checking(), savings())
	s := open(t, app, api, "/accounts?open=savings")
	choose(s, "Archive")
	s.WaitFor("the message", has(s, "Account archived"))
	s.WaitFor("the drawer to close", closed(s))
	s = open(t, app, api, "/accounts?open=savings")
	inDrawer(s, "Restore")
	s.WaitFor("the message", has(s, "Account restored"))
	s = open(t, app, api, "/accounts?open=savings")
	choose(s, "Delete account")
	s.WaitFor("the message", has(s, "Account deleted"))
	s.Press("button", "Undo")
	s.WaitFor("the account to return", has(s, "Rainy Day Savings"))
}

// "Delete account" was missing without a word when the account had transactions.
func TestDeleteSaysWhyItCannot(t *testing.T) {
	app, api := household(t, checking(), savings())
	kerneltest.Seed(t, app.Fixture, kernel.Transactions, domain.Transaction{ID: "rent", AccountID: "savings", Date: day(2), Amount: usd(-5_00), Desc: "Fee"})
	s := open(t, app, api, "/accounts?open=savings")
	choose(s, "Delete account")
	s.WaitFor("the reason", has(s, "This account still has transactions. An archived account keeps them."))
	if strings.Contains(s.Text(), "%!") {
		t.Errorf("the refusal has a value too many: %s", s.Text())
	}
	stored(t, app, "savings")
}

func TestMoveMoney(t *testing.T) {
	app, api := household(t, checking(), savings(), sapphire())
	s := open(t, app, api, "/accounts?open=transfer&account=checking&to=savings")
	enter(s, "Amount", "500")
	s.WaitFor("what it does", has(s, "Everyday Checking: $2,431.18 becomes $1,931.18"))
	s.WaitFor("what it does there", has(s, "Rainy Day Savings: $9,310 becomes $9,810"))
	s.Press("button", "Move money")
	s.WaitFor("the message", has(s, "Money moved"))
	if from, to := today(t, api, "checking"), today(t, api, "savings"); from != usd(1_931_18) || to != usd(9_810_00) {
		t.Errorf("the accounts hold %v and %v", from, to)
	}
	s.Press("button", "Undo")
	s.WaitFor("the money to return", func() bool { return today(t, api, "checking") == usd(2_431_18) })
}

// Other pages link to a move with its amount and its day.
func TestMoveFromAnotherPage(t *testing.T) {
	app, api := household(t, checking(), savings())
	s := open(t, app, api, "/accounts?open=transfer&account=checking&to=savings&amount=250.5&day=2026-03-20")
	s.WaitFor("what it does", has(s, "Everyday Checking: $2,431.18 becomes $2,180.68"))
	if day := s.Field("Day").Value(); day != "2026-03-20" {
		t.Errorf("the day is %q", day)
	}
	s = open(t, app, api, "/accounts?open=transfer&account=checking&amount=lots&day=soon")
	if amount := s.Field("Amount").Value(); amount != "" {
		t.Errorf("the amount is %q", amount)
	}
}

func TestMoveToDebtDeepLinkPreservesAmountAndDefaultsCashSource(t *testing.T) {
	app, api := household(t, checking(), savings(), sapphire())
	s := open(t, app, api, "/accounts?open=transfer&to=sapphire&amount=9101.35")
	if got := s.Field("From").Value(); got != "savings" {
		t.Errorf("From = %q, want savings", got)
	}
	if got := s.Field("To").Value(); got != "sapphire" {
		t.Errorf("To = %q, want sapphire", got)
	}
	if got := s.Field("Amount").Value(); got != "9,101.35" {
		t.Errorf("Amount = %q, want 9,101.35", got)
	}
}

// The way out of an overdraft proposed the largest cash account as it was: the next one that is overdrawn.
func TestMoveMoneyDoesNotOverdrawAnotherAccount(t *testing.T) {
	app, api := household(t, checking(), savings(), sapphire())
	for asked, want := range map[string]string{"2431.18": "savings", "9000000.00": "", "9000000.00&account=savings": "savings"} {
		amount, _, _ := strings.Cut(asked, "&")
		s := open(t, app, api, "/accounts?open=transfer&to=checking&amount="+asked)
		if got := s.Field("From").Value(); got != want {
			t.Errorf("$%s comes from %q, want %q", amount, got, want)
		}
		if says := "None of your cash accounts has $"; strings.Contains(s.Text(), says) != (want == "") {
			t.Errorf("$%s from %q: %s", amount, want, s.Text())
		}
	}
}

// The way out of an overdraft in euros said that no account has that much, beside one with thousands of dollars, and the
// amount was emptied when that one was chosen.
func TestMoveMoneyExchangesWhatCoversAnAccount(t *testing.T) {
	euro := asset("euro", "Girokonto", domain.TypeChecking, 0)
	euro.Currency, euro.OpeningBalance = "EUR", money.New(-24_90, "EUR")
	app, api := household(t, checking(), euro)
	address, says := "/accounts?open=transfer&to=euro&amount=24.90", "None of your cash accounts has €"
	s := open(t, app, api, address)
	if from := s.Field("From").Value(); from != "" || has(s, says)() {
		t.Errorf("without a rate nobody knows whether %q has as much: %s", from, s.Text())
	}
	if _, err := app.Fixture.Do(t.Context(), kernel.Command{Name: "test.rates", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.PutSettings(tx, settings.Settings{BaseCurrency: "USD", FXRates: currency.Quotes(map[string]float64{"EUR": 1.08})})
	}}); err != nil {
		t.Fatal(err)
	}
	s = open(t, app, api, address)
	s.WaitFor("what arrives", has(s, "$2,431.18 becomes $2,404.28", "Girokonto: −€24.90 becomes €0.01"))
	if from, amount := s.Field("From").Value(), s.Field("Amount").Value(); from != "checking" || amount != "26.90" {
		t.Errorf("%q sends %q, want 26.90 from checking", from, amount)
	}
}

// "Money moved" was said about money that stays where it is until its day, and nothing in the form spoke of that day.
func TestMoveMoneyOnALaterDay(t *testing.T) {
	app, api := household(t, checking(), savings())
	s := open(t, app, api, "/accounts?open=transfer&account=checking&to=savings")
	enter(s, "Amount", "100")
	s.WaitFor("what it does", has(s, "$2,431.18 becomes $2,331.18"))
	if has(s, "Nothing moves before")() {
		t.Error("a move of today waits for no day")
	}
	s.Field("Day").Change("2026-04-05")
	s.WaitFor("when it does it", has(s, "Nothing moves before Apr 5."))
	s.Field("Day").Change("2026-03-19") // the day after today
	s.WaitFor("when it does it", has(s, "Nothing moves before tomorrow."))
	s.PressInDrawer("Move money")
	s.WaitFor("the message", has(s, "Money will move tomorrow"))
	if got := today(t, api, "checking"); got != usd(2_431_18) {
		t.Errorf("the account holds %v today", got)
	}
}

func TestPayACard(t *testing.T) {
	app, api := household(t, checking(), sapphire())
	s := open(t, app, api, "/accounts?open=sapphire")
	inDrawer(s, "Pay")
	s.Field("From").Change("checking")
	enter(s, "Amount", "112.40")
	s.WaitFor("what is owed then", has(s, "Sapphire Card: you owe $500 instead of $612.40"))
	s.Press("button", "Move money")
	s.WaitFor("the message", has(s, "Money moved"))
	if got := today(t, api, "sapphire"); got != usd(-500_00) {
		t.Errorf("the card stands at %v", got)
	}
}

// Moving money to or from a card in credit or across zero says so in words, never with a minus sign.
func TestMoveMoneyPreviewForCardInCreditAndCrossingZero(t *testing.T) {
	for _, tc := range []struct {
		name     string
		owed     int64
		from, to string
		amount   string
		want     string
	}{
		{"credit to more credit", -100_00, "checking", "sapphire", "50", "Sapphire Card: you have $150 in your favor instead of $100"},
		{"owed across zero to credit", 100_00, "checking", "sapphire", "250", "Sapphire Card: you have $150 in your favor instead of owing $100"},
		{"credit across zero to owed", -100_00, "sapphire", "checking", "250", "Sapphire Card: you owe $150 instead of having $100 in your favor"},
		{"credit back to zero", -100_00, "sapphire", "checking", "100", "Sapphire Card: you have $0 in your favor instead of $100"},
		{"zero to credit", 0, "checking", "sapphire", "50", "Sapphire Card: you have $50 in your favor instead of $0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app, api := household(t, checking(), card("sapphire", "Sapphire Card", tc.owed))
			s := open(t, app, api, "/accounts?open=transfer&account="+tc.from+"&to="+tc.to)
			enter(s, "Amount", tc.amount)
			s.WaitFor("preview", has(s, tc.want))
			if has(s, "Sapphire Card: −")() || has(s, "becomes −")() {
				t.Errorf("preview showed a minus sign on a debt: %s", s.Text())
			}
		})
	}
}

func TestMoveBetweenCurrencies(t *testing.T) {
	euro := asset("euro", "Girokonto", domain.TypeChecking, 0)
	euro.Currency, euro.OpeningBalance = "EUR", money.New(90_00, "EUR")
	app, api := household(t, checking(), euro)
	s := open(t, app, api, "/accounts?open=transfer&account=checking&to=euro")
	s.WaitFor("the question", has(s, "There is no exchange rate between the two accounts"))
	enter(s, "Amount", "100")
	enter(s, "Arrives as", "92")
	s.WaitFor("what it does there", has(s, "Girokonto: €90 becomes €182"))
	s.Press("button", "Move money")
	s.WaitFor("the message", has(s, "Money moved"))
	if got := today(t, api, "euro"); got != money.New(182_00, "EUR") {
		t.Errorf("the account holds %v", got)
	}
}

// Somebody who can only look was told to finish a statement and to move spare money, with a button "Transactions" that
// had nothing to do with either.
func TestViewersAreNotGivenWork(t *testing.T) {
	app, api := household(t, checking(), savings(), asset("bills", "Bills Account", domain.TypeChecking, -120_00))
	if _, err := api.KeepStatement(t.Context(), "savings", accounts.Statement{Day: day(4), Balance: &money.Money{Amount: 1_00, Currency: "USD"}}); err != nil {
		t.Fatal(err)
	}
	s := open(t, app, api, "/accounts")
	s.WaitFor("the work", has(s, "Matching Rainy Day Savings with its statement of Mar 4, 2026 is not finished."))
	app.Identity.Become(domain.RoleViewer)
	for _, address := range []string{"", "?open=savings"} {
		s = open(t, app, api, "/accounts"+address)
		s.WaitFor("what everybody has to know", has(s, "Bills Account is overdrawn by $120.", "Rainy Day Savings"))
		if has(s, "Matching Rainy Day Savings")() {
			t.Errorf("%q: a viewer is asked to match a statement: %s", address, s.Text())
		}
	}
}

// A house was offered as the account for new transactions.
func TestAHouseIsNotForNewTransactions(t *testing.T) {
	app, api := household(t, checking(), asset("house", "Lake House", domain.TypeProperty, 300_000_00))
	kerneltest.Seed(t, app.Fixture, kernel.Members, domain.Member{ID: "member-owner", Name: "Sam"})
	for id, offered := range map[string]bool{"checking": true, "house": false} {
		s := open(t, app, api, "/accounts?open="+id)
		inDrawer(s, "More")
		s.WaitFor("the menu", has(s, "Saved sign-in"))
		if has(s, "Use for my new transactions")() != offered {
			t.Errorf("%s: offered for new transactions, want %v: %s", id, offered, s.Text())
		}
	}
}

func TestAnAddressChoosesTheKindOfANewAccount(t *testing.T) {
	app, api := household(t)
	s := open(t, app, api, "/accounts?open=new&kind=investment")
	s.WaitFor("add account form", has(s, "Add account"))
	if got := s.Field("Kind").Value(); got != "investment" {
		t.Fatalf("Kind select value = %q, want %q", got, "investment")
	}

	// Unknown kind falls back to the default type.
	s = open(t, app, api, "/accounts?open=new&kind=bogus")
	s.WaitFor("add account form with unknown kind", has(s, "Add account"))
	if got := s.Field("Kind").Value(); got != "checking" {
		t.Fatalf("Kind select value for unknown kind = %q, want %q", got, "checking")
	}
}

// Move money From/To choices describe debts in words ("you owe ...", "... in your favor") instead
// of a raw minus sign, including Other-kind liabilities.
func TestMoveMoneyChoicesSayDebtsInWords(t *testing.T) {
	owed := card("owed", "Rewards Credit Card", 1_840_00)
	credit := card("credit", "Travel Card", -200_00)
	zero := card("zero", "Zero Card", 0)
	otherDebt := card("other", "Family IOU", 350_00)
	otherDebt.Type, otherDebt.CreditLimit = domain.TypeOther, usd(0)

	app, api := household(t, checking(), owed, credit, zero, otherDebt)
	s := open(t, app, api, "/accounts?open=transfer")
	s.WaitFor("transfer form", has(s, "From", "To"))
	var labels []string
	for _, opt := range s.QueryAll(`[role="dialog"] option`) {
		labels = append(labels, strings.TrimSpace(opt.Text()))
	}
	joined := strings.Join(labels, " | ")
	for _, want := range []string{
		"Everyday Checking ($2,431.18)",
		"Rewards Credit Card (you owe $1,840)",
		"Travel Card ($200 in your favor)",
		"Zero Card ($0)",
		"Family IOU (you owe $350)",
	} {
		if !slices.ContainsFunc(labels, func(got string) bool { return strings.Contains(got, want) }) {
			t.Errorf("missing option %q in %q", want, joined)
		}
	}
	if strings.Contains(joined, "−") {
		t.Errorf("option showed a minus sign on a debt: %q", joined)
	}
}
