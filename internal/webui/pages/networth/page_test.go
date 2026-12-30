// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package networth_test

import (
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/testkit"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/networth"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/networth"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

func on(month time.Month, day int) time.Time {
	return time.Date(2026, month, day, 0, 0, 0, 0, time.UTC)
}

func usd(amount int64) money.Money { return money.New(amount, "USD") }

func owned(id, name string, kind domain.AccountType, opening money.Money) domain.Account {
	return domain.Account{
		ID: id, Name: name, Class: domain.ClassAsset, Type: kind, Currency: opening.Currency, OpeningBalance: opening, BalanceAsOf: on(3, 17),
	}
}

func owed(id, name string, kind domain.AccountType, opening money.Money) domain.Account {
	account := owned(id, name, kind, opening)
	account.Class = domain.ClassLiability
	return account
}

func entry(id, account string, date time.Time, amount money.Money) domain.Transaction {
	return domain.Transaction{ID: id, AccountID: account, Date: date, Payee: id, Amount: amount}
}

// app is an empty household on 18 March 2026 in which a euro is two dollars.
func app(t *testing.T) (*webuitest.App, networth.API) {
	t.Helper()
	app := webuitest.New(t)
	if _, err := app.Do(t.Context(), kernel.Command{Name: "test.settings", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.PutSettings(tx, settings.Settings{BaseCurrency: "USD", FXRates: currency.Quotes(map[string]float64{"EUR": 2})})
	}}); err != nil {
		t.Fatal(err)
	}
	return app, networth.New(app.Kernel)
}

// household owns a house, cash and euros and owes a loan. In March it kept $890 and paid off $100.
func household(t *testing.T) (*webuitest.App, networth.API) {
	t.Helper()
	app, api := app(t)
	home := owned("home", "Maple Street house", domain.TypeProperty, usd(500000))
	home.BalanceAsOf = on(3, 1).AddDate(-1, 0, 0)
	boat := owned("boat", "Old boat", domain.TypeVehicle, usd(40000))
	boat.ExcludeFromNetWorth = true
	kerneltest.Seed(t, app.Fixture, kernel.Accounts, home, boat,
		owned("checking", "Checking", domain.TypeChecking, usd(100000)), owned("euros", "Lisbon savings", domain.TypeSavings, money.New(5000, "EUR")),
		owed("loan", "Car loan", domain.TypeLoan, usd(200000)))
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		entry("rent", "checking", on(2, 1), usd(-30000)), entry("pay", "checking", on(3, 2), usd(89000)),
		entry("payment", "loan", on(3, 3), usd(-10000)))
	return app, api
}

func open(t *testing.T, app *webuitest.App, api networth.API, address string) *webuitest.Screen {
	t.Helper()
	return app.Open(t, "/networth", address, page.Page(api), page.Copy)
}

func has(s *webuitest.Screen, text string) func() bool {
	return func() bool { return strings.Contains(s.Text(), text) }
}

// sees waits for each text and says which one does not come.
func sees(t *testing.T, s *webuitest.Screen, texts ...string) {
	t.Helper()
	for _, text := range texts {
		s.WaitFor(text, has(s, text))
	}
}

func linksTo(t *testing.T, s *webuitest.Screen, name, address string) {
	t.Helper()
	if href, _ := s.Find("link", name).Attr("href"); href != address {
		t.Errorf("%s leads to %q, want %q", name, href, address)
	}
}

func TestTheAnswerAndItsReasons(t *testing.T) {
	app, api := household(t)
	s := open(t, app, api, "/networth?months=1")
	sees(t, s, "Your net worth is $4,790, $990 more than on Mar 1.", "More is left after debts than on Mar 1",
		"The biggest reason: $890 more came into your cash and assets than left them", "$3,800.00", "Cash and assets up", "+$890.00", "Debt paid off", "+$100.00", "Today $4,790.00",
		"Accounts that changed", "From $700 to $1,590", "From \u2212$2,000 to \u2212$1,900",
		"You own $6,690.", "Property and vehicles: $5,000, 75%", "You owe $1,900, 28% of what you own.", "Loans: $1,900, 100%",
		"would cover about 5.6 months of usual spending")
	if s.Title() != "Net worth" {
		t.Errorf("title %q", s.Title())
	}
	linksTo(t, s, "Counts 4 of 5 accounts", "/networth?months=1&open=counts")
	linksTo(t, s, "Confirm 1 balance", "/accounts?open=confirm")
	linksTo(t, s, "Checking", "/networth?months=1&open=checking")
	linksTo(t, s, "Debts", "/debt")
}

func TestAnOldBalanceThatDecidesTheAnswer(t *testing.T) {
	app, api := household(t)
	s := open(t, app, api, "/networth")
	sees(t, s, "Maple Street house is 75% of what you own and was last confirmed Mar 1, 2025, so this may be off.")

	home := kerneltest.All(t, app.Fixture, kernel.Accounts)[3]
	home.BalanceAsOf = time.Time{}
	kerneltest.Seed(t, app.Fixture, kernel.Accounts, home)
	s = open(t, app, api, "/networth")
	sees(t, s, "was never confirmed, so this may be off.")
}

// Every way net worth can go has its own sentence.
func TestEveryAnswer(t *testing.T) {
	for name, tt := range map[string]struct {
		before, now int64
		want        string
	}{
		"less":           {300000, 100000, "Your net worth is $1,000, $2,000 less than on Mar 1."},
		"same":           {100000, 100000, "Your net worth is $1,000, the same as on Mar 1."},
		"cents":          {100000, 100040, "Your net worth is $1,000, $0.40 more than on Mar 1."},
		"better":         {-300000, -100000, "You owe $1,000 more than you own. That is $2,000 better than on Mar 1."},
		"worse":          {-100000, -300000, "You owe $3,000 more than you own. That is $2,000 worse than on Mar 1."},
		"still the same": {-100000, -100000, "You owe $1,000 more than you own, the same as on Mar 1."},
	} {
		t.Run(name, func(t *testing.T) {
			app, api := app(t)
			kerneltest.Seed(t, app.Fixture, kernel.Accounts, owned("a", "Checking", domain.TypeChecking, usd(0)))
			kerneltest.Seed(t, app.Fixture, kernel.Transactions, entry("before", "a", on(1, 3), usd(tt.before)))
			if tt.now != tt.before {
				kerneltest.Seed(t, app.Fixture, kernel.Transactions, entry("now", "a", on(3, 3), usd(tt.now-tt.before)))
			}
			s := open(t, app, api, "/networth?months=1")
			sees(t, s, tt.want)
			if tt.now == tt.before {
				sees(t, s, "Nothing changed. This is about the time since Mar 1.")
				if has(s, "Accounts that changed")() {
					t.Error("accounts are listed that did not change")
				}
			}
		})
	}
}

func TestTheFirstDay(t *testing.T) {
	for name, tt := range map[string]struct {
		opening int64
		want    string
	}{
		"above zero": {100000, "Your net worth is $1,000. There is nothing to compare it with yet."},
		"below zero": {-100000, "You owe $1,000 more than you own. There is nothing to compare that with yet."},
	} {
		t.Run(name, func(t *testing.T) {
			app, api := app(t)
			account := owned("a", "Checking", domain.TypeChecking, usd(tt.opening))
			account.BalanceAsOf = app.Today()
			kerneltest.Seed(t, app.Fixture, kernel.Accounts, account)
			s := open(t, app, api, "/networth")
			sees(t, s, tt.want, "Nothing changed yet.")
		})
	}
}

func TestAMissingRate(t *testing.T) {
	app, api := household(t)
	kerneltest.Seed(t, app.Fixture, kernel.Accounts, owned("yen", "Tokyo", domain.TypeSavings, money.New(300, "JPY")))
	s := open(t, app, api, "/networth?months=1")
	sees(t, s, "more than on Mar 1.", "It leaves out amounts in JPY, which have no exchange rate.", "You own $6,690. That leaves out amounts in JPY.")
	linksTo(t, s, "Add rate for JPY", "/settings?view=currencies")
	s = open(t, app, api, "/networth?open=yen")
	sees(t, s, "It is in no figure on this page, because JPY has no exchange rate.")
	linksTo(t, s, "Open account", "/accounts?open=yen")
}

func TestNothingToCount(t *testing.T) {
	yen := owned("yen", "Tokyo", domain.TypeSavings, money.New(300, "JPY"))
	boat := owned("boat", "Old boat", domain.TypeVehicle, usd(40000))
	boat.ExcludeFromNetWorth = true
	for want, account := range map[string]domain.Account{
		"Add an exchange rate for JPY to see your net worth.": yen,
		"None of your accounts count toward net worth.":       boat,
	} {
		app, api := app(t)
		kerneltest.Seed(t, app.Fixture, kernel.Accounts, account)
		s := open(t, app, api, "/networth")
		sees(t, s, want)
		if has(s, "What changed")() || len(s.QueryAll("select")) != 0 {
			t.Errorf("%s: figures or a filter without an account that counts", want)
		}
	}
}

func TestEmpty(t *testing.T) {
	app, api := app(t)
	s := open(t, app, api, "/networth")
	sees(t, s, "See where you stand")
	linksTo(t, s, "Add account", "/accounts?open=new")
	app.Identity.Become(domain.RoleViewer)
	s = open(t, app, api, "/networth")
	sees(t, s, "See where you stand")
	if has(s, "Add account")() {
		t.Error("a viewer is offered to add an account")
	}
}

// The time shown is in the address and is still there on the next visit.
func TestTimeShown(t *testing.T) {
	app, api := household(t)
	s := open(t, app, api, "/networth?months=7")
	sees(t, s, "more than on Oct 1, 2025.")
	s.WaitFor("the picker", func() bool { return len(s.QueryAll("select")) > 0 })
	picker := s.QueryAll("select")[0]
	if picker.Value() != "6" {
		t.Errorf("an unknown number of months shows %q", picker.Value())
	}
	picker.Change("1")
	sees(t, s, "more than on Mar 1.")
	s.WaitFor("the choice", func() bool {
		choice, err := api.Choice(t.Context())
		return err == nil && choice.Months == 1
	})
	s = open(t, app, api, "/networth")
	sees(t, s, "more than on Mar 1.")
	s = open(t, app, api, "/networth?months=all")
	sees(t, s, "more than on Mar 1, 2025.")
}

// The picture names what moved net worth most, and a stretch can be chosen on it with the keyboard.
func TestTheHistory(t *testing.T) {
	app, api := household(t)
	s := open(t, app, api, "/networth?months=1")
	slider := s.Find("slider", "More is left after debts than on Mar 1")
	says := func(text string) func() bool {
		return func() bool { value, _ := slider.Attr("aria-valuetext"); return strings.Contains(value, text) }
	}
	slider.KeyDown("Home")
	s.WaitFor("the first day", says("$3,800.00"))
	slider.KeyDown("ArrowRight")
	slider.KeyDown("ArrowRight")
	s.WaitFor("why it moved", says("More in than out: $890"))
	if says("You own")() {
		t.Error("net worth alone also says what is owned")
	}
	slider.DispatchEventData("keydown", testkit.EventData{Key: "ArrowRight", ShiftKey: true})
	sees(t, s, "What changed from Mar 3 to Mar 4", "$4,690.00", "+$100.00", "$4,790.00")
	slider.KeyDown("Escape")
	s.Press("button", "What you own and owe")
	for _, key := range []string{"Home", "ArrowRight", "ArrowRight"} {
		slider.KeyDown(key)
	}
	s.WaitFor("both sides", says("More in than out: $890, You own $6,690.00, You owe $2,000.00"))
	sees(t, s, "The biggest reason: $890 more came into your cash and assets than left them")
}

// What was paid off is not praised without the debt that was taken on beside it.
func TestDebtPaidAndTakenOn(t *testing.T) {
	for name, tt := range map[string]struct {
		paid, spent int64
		want        string
	}{
		"more paid off": {90000, 20000, "The biggest reason: you paid off $900 of debt and took on $200 of new debt"},
		"more taken on": {20000, 90000, "The biggest reason: you took on $900 of new debt and paid off $200"},
	} {
		t.Run(name, func(t *testing.T) {
			app, api := app(t)
			kerneltest.Seed(t, app.Fixture, kernel.Accounts, owned("cash", "Checking", domain.TypeChecking, usd(500000)), owed("card", "Visa", domain.TypeCreditCard, usd(200000)))
			kerneltest.Seed(t, app.Fixture, kernel.Transactions, entry("old", "cash", on(1, 5), usd(100)),
				entry("payment", "card", on(3, 5), usd(-tt.paid)), entry("shoes", "card", on(3, 6), usd(tt.spent)))
			sees(t, open(t, app, api, "/networth?months=1"), tt.want)
		})
	}
}

// The picture ends with the figure of the answer, also when something was booked today.
func TestThePictureEndsNow(t *testing.T) {
	app, api := household(t)
	kerneltest.Seed(t, app.Fixture, kernel.Transactions, entry("bonus", "checking", on(3, 18), usd(12300)))
	s := open(t, app, api, "/networth?months=1")
	sees(t, s, "Your net worth is $4,913, $1,113 more than on Mar 1.")
	if says, _ := s.Find("slider", "More is left after debts than on Mar 1").Attr("aria-valuetext"); !strings.Contains(says, "$4,913.00") {
		t.Errorf("the picture ends with %q", says)
	}
}

// A household that began yesterday is compared with a date: nobody says "on yesterday".
func TestTheSecondDay(t *testing.T) {
	app, api := app(t)
	kerneltest.Seed(t, app.Fixture, kernel.Accounts, owned("a", "Checking", domain.TypeChecking, usd(0)))
	kerneltest.Seed(t, app.Fixture, kernel.Transactions, entry("first", "a", on(3, 17), usd(10000)), entry("second", "a", on(3, 18), usd(5000)))
	s := open(t, app, api, "/networth")
	sees(t, s, "Your net worth is $150,", "more than on Mar 17.", "Yesterday")
	if has(s, "on yesterday")() {
		t.Error("the page says \"on yesterday\"")
	}
}

func TestLongListsStartShort(t *testing.T) {
	app, api := app(t)
	for i, name := range strings.Fields("One Two Three Four Five Six Seven") {
		kerneltest.Seed(t, app.Fixture, kernel.Accounts, owned(name, name, domain.TypeChecking, usd(0)))
		kerneltest.Seed(t, app.Fixture, kernel.Transactions, entry("early "+name, name, on(1, 5), usd(100)), entry(name, name, on(3, 5), usd(int64(700-i))))
	}
	s := open(t, app, api, "/networth?months=1")
	sees(t, s, "Five", "Show 2 more")
	if has(s, "Seven")() {
		t.Error("the whole list is there at once")
	}
	s.Press("button", "Show 2 more")
	sees(t, s, "Seven", "Show fewer")
}

func TestMilestones(t *testing.T) {
	app, api := app(t)
	kerneltest.Seed(t, app.Fixture, kernel.Accounts, owned("a", "Checking", domain.TypeChecking, usd(0)))
	for month := time.January; month <= time.March; month++ {
		kerneltest.Seed(t, app.Fixture, kernel.Transactions, entry(month.String(), "a", on(month, 2), usd(600000)))
	}
	s := open(t, app, api, "/networth")
	sees(t, s, "Next: $")
	if has(s, "Passed $10,000")() {
		t.Error("the milestones start open")
	}
	s.User.Click(s.QueryAll("#milestones button")[0]) // not by name: monstercameron/GoWebFrameWerks#220
	sees(t, s, "Passed $10,000", "The pace is the average change")
}

// The page of one member, where Home leads from the net worth of the same one.
func TestOneMember(t *testing.T) {
	app, api := household(t)
	anas := owned("anas", "Ana checking", domain.TypeChecking, usd(30000))
	anas.OwnerID, anas.Scope = "ana", domain.ScopeIndividual
	kerneltest.Seed(t, app.Fixture, kernel.Members, domain.Member{ID: "ana", Name: "Ana"}, domain.Member{ID: "ben", Name: "Ben"})
	kerneltest.Seed(t, app.Fixture, kernel.Accounts, anas)
	for address, want := range map[string]string{
		"/networth?months=1":            "Your net worth is $",
		"/networth?months=1&member=ana": "The accounts of Ana and the household come to $",
		"/networth?months=1&member=ben": "The accounts of Ben and the household come to $",
	} {
		s := open(t, app, api, address)
		s.WaitFor("the answer", func() bool { return strings.Contains(s.Text(), want) })
		own := "You own $6,990."
		if strings.Contains(address, "ben") {
			own = "You own $6,690." // without the $300 of Ana
		}
		sees(t, s, own)
		accounts, debts := "/accounts", "Debts"
		if _, member, ok := strings.Cut(address, "&member="); ok {
			accounts, debts = "/accounts?member="+member, "Debts of the household"
		}
		linksTo(t, s, "All accounts", accounts)
		linksTo(t, s, debts, "/debt")
	}
}
