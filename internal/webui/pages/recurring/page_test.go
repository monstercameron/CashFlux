// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package recurring_test

import (
	"context"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/testkit"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/kernelcopy"
	"github.com/monstercameron/CashFlux/internal/kerneltext"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/recurring"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// day is a day of 2026. Today is March 18 in every test, a Wednesday.
func day(month time.Month, n int) time.Time { return time.Date(2026, month, n, 0, 0, 0, 0, time.UTC) }

func usd(minor int64) money.Money { return money.New(minor, "USD") }

func item(id, name string, amount int64, due time.Time, change ...func(*domain.Recurring)) domain.Recurring {
	out := domain.Recurring{ID: id, Label: name, Amount: usd(amount), Cadence: domain.CadenceMonthly, NextDue: due, AccountID: "checking"}
	for _, c := range change {
		c(&out)
	}
	return out
}

// bills has one late bill, one that the biller collects, a subscription, rent and pay.
func bills() []domain.Recurring {
	return []domain.Recurring{
		item("power", "City Power", -96_00, day(3, 14)),
		item("phone", "Phone", -45_00, day(3, 19), func(r *domain.Recurring) { r.Autopay = true }),
		item("netflix", "Netflix", -17_99, day(3, 23), func(r *domain.Recurring) { r.CategoryID = "subscriptions" }),
		item("rent", "Rent", -1_400_00, day(4, 1)),
		item("pay", "Paycheck", 2_150_00, day(3, 27), func(r *domain.Recurring) { r.Cadence = domain.CadenceBiweekly }),
	}
}

// household has cash in one account, a card with a minimum payment, and these items.
func household(t *testing.T, cash int64, items ...domain.Recurring) *webuitest.App {
	t.Helper()
	app := webuitest.New(t)
	checking := domain.Account{
		ID: "checking", Name: "Everyday Checking", Type: domain.TypeChecking, Class: domain.ClassAsset, OwnerID: domain.GroupOwnerID,
		Scope: domain.ScopeShared, Currency: "USD", OpeningBalance: usd(cash),
	}
	card := domain.Account{
		ID: "card", Name: "Sapphire Card", Type: domain.TypeCreditCard, Class: domain.ClassLiability, LiabilitySign: domain.LiabilityNegativeOwed,
		OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Currency: "USD", OpeningBalance: usd(-612_40), MinPayment: usd(35_00), DueDayOfMonth: 5,
	}
	kerneltest.Seed(t, app.Fixture, kernel.Accounts, checking, card)
	kerneltest.Seed(t, app.Fixture, kernel.Categories, domain.Category{ID: "subscriptions", Name: "Subscriptions", Kind: domain.KindExpense})
	kerneltest.Seed(t, app.Fixture, kernel.Recurring, items...)
	return app
}

func open(t *testing.T, app *webuitest.App, address string) *webuitest.Screen {
	t.Helper()
	return app.Open(t, "/recurring", address, page.Page(recurring.New(app.Kernel)), page.Copy)
}

// has reports whether the page shows all of these texts.
func has(s *webuitest.Screen, texts ...string) func() bool {
	return func() bool {
		shown := s.Text()
		return !slices.ContainsFunc(texts, func(text string) bool { return !strings.Contains(shown, text) })
	}
}

func lacks(s *webuitest.Screen, text string) func() bool {
	return func() bool { return !strings.Contains(s.Text(), text) }
}

func saved(t *testing.T, app *webuitest.App, id string) domain.Recurring {
	t.Helper()
	all := kerneltest.All(t, app.Fixture, kernel.Recurring)
	i := slices.IndexFunc(all, func(r domain.Recurring) bool { return r.ID == id })
	if i < 0 {
		t.Fatalf("no item %q", id)
	}
	return all[i]
}

// fromMenu presses an entry of the menu in the drawer. The page has a menu of the same name.
func fromMenu(s *webuitest.Screen, entry string) {
	var button *testkit.TestEl
	s.WaitFor("the menu of the drawer", func() bool {
		for _, b := range s.QueryAll(`[role="dialog"] button[aria-haspopup="menu"]`) {
			button = b
		}
		return button != nil
	})
	s.User.Click(button)
	s.Press("menuitem", entry)
}

func TestTheAnswer(t *testing.T) {
	for name, test := range map[string]struct {
		cash  int64
		items []domain.Recurring
		want  string
	}{
		"enough, one late":  {2_380_00, bills(), "1 bill is late: $96. You have enough for it and for everything due until Apr 18."},
		"enough":            {2_380_00, bills()[1:], "Everything due until Apr 18 is covered, with at least $2,317.01 left."},
		"tight":             {200_00, bills()[1:], "Everything due until Apr 18 is covered, but only $137.01 is left on Monday."},
		"not enough":        {50_00, bills()[1:], "You will be $12.99 short on Monday, after Netflix."},
		"late and too much": {100_00, bills(), "1 bill is late: $96. You will be $41 short tomorrow, after Phone. It gets down to $58.99 below zero on Monday."},
	} {
		t.Run(name, func(t *testing.T) {
			s := open(t, household(t, test.cash, test.items...), "/recurring")
			s.WaitFor("the answer", has(s, test.want))
		})
	}
}

func TestAnAmountWithoutARateIsNamed(t *testing.T) {
	yen := item("cloud", "Tokyo Cloud", 0, day(3, 22), func(r *domain.Recurring) { r.Amount = money.New(-1200, "JPY") })
	s := open(t, household(t, 2_380_00, append(bills()[1:], yen)...), "/recurring")
	s.WaitFor("the currency", has(s, "That leaves out amounts in JPY, which have no exchange rate."))
	s.WaitFor("the bill all the same", has(s, "Tokyo Cloud"))
	s.WaitFor("why the line ends", has(s, "The line ends on Sunday, because Tokyo Cloud is in JPY, which has no exchange rate."))
	_, list, _ := strings.Cut(s.Text(), "Until Paycheck, Mar 27")
	before, after, _ := strings.Cut(list, "Tokyo Cloud")
	if !strings.Contains(before, "$2,335 left") {
		t.Error("the balance of the days before is gone")
	}
	if strings.Contains(after, " left") {
		t.Error("a balance is shown that does not count every bill")
	}
}

func TestComingUp(t *testing.T) {
	s := open(t, household(t, 2_380_00, bills()...), "/recurring")
	for _, text := range []string{"Late 1", "Was due Mar 14", "Until Paycheck, Mar 27", "2 payments, 1 of them you make yourself", "They collect it", "$2,221.01 left", "From Mar 27 to Apr 18", "Minimum payment"} {
		s.WaitFor(text, has(s, text))
	}
}

// Only the last bill of a day says what is left, and that it counts all of them.
func TestTwoBillsOnOneDay(t *testing.T) {
	gas := item("gas", "Gas", -10_00, day(3, 23))
	s := open(t, household(t, 2_380_00, append(bills()[1:], gas)...), "/recurring")
	s.WaitFor("what both leave", has(s, "$2,307.01 left after these 2"))
	if n := strings.Count(s.Text(), "left after these"); n != 1 {
		t.Errorf("the balance of the day stands on %d rows", n)
	}
	for _, between := range []string{"$2,317.01 left", "$2,325 left"} {
		if strings.Contains(s.Text(), between) {
			t.Errorf("a row says %q in the middle of the day", between)
		}
	}
}

// R7-squad-1-4: a day with 3 bills where 1 is left out says "left after these 2", not "these 3".
func TestLeftAfterDayExcludesSkippedAndCardBills(t *testing.T) {
	jan5 := time.Date(2027, time.January, 5, 0, 0, 0, 0, time.UTC)
	app := household(t, 45_200_20,
		item("shop", "Shop software", -49_00, jan5),
		item("water", "Water", -120_00, jan5),
		item("power", "Power", -80_00, jan5),
	)
	app.Clock.Set(time.Date(2026, time.December, 27, 12, 0, 0, 0, time.UTC))
	if _, err := recurring.New(app.Kernel).Skip(t.Context(), "shop", jan5); err != nil {
		t.Fatal(err)
	}
	s := open(t, app, "/recurring?view=calendar&month=2027-01&day=2027-01-05")
	s.WaitFor("count excludes skipped bill", has(s, "$44,965.20 left after these 3"))
	// Wait: Sapphire Card minimum ($35) is also due on Jan 5, so 2 cash bills + card min = 3 taken off,
	// whereas Shop software was left out (4 rows total, 3 taken off -> "these 3", not "these 4").
	if strings.Contains(s.Text(), "left after these 4") {
		t.Fatalf("counted skipped bill in day summary: %s", s.Text())
	}

	// Without the card minimum on that day (3 bills on Jan 6, 1 left out): says "these 2".
	jan6 := time.Date(2027, time.January, 6, 0, 0, 0, 0, time.UTC)
	app2 := household(t, 45_200_20,
		item("shop", "Shop software", -49_00, jan6),
		item("water", "Water", -120_00, jan6),
		item("power", "Power", -80_00, jan6),
	)
	app2.Clock.Set(time.Date(2026, time.December, 27, 12, 0, 0, 0, time.UTC))
	if _, err := recurring.New(app2.Kernel).Skip(t.Context(), "shop", jan6); err != nil {
		t.Fatal(err)
	}
	s2 := open(t, app2, "/recurring?view=calendar&month=2027-01&day=2027-01-06")
	s2.WaitFor("3 bills with 1 skipped says these 2", has(s2, "$44,965.20 left after these 2"))
	if strings.Contains(s2.Text(), "left after these 3") {
		t.Fatalf("counted skipped bill on Jan 6: %s", s2.Text())
	}
}

// The picture has a day for each day up to the last one, and says the bill after which least is left.
func TestTheLineOfCash(t *testing.T) {
	s := open(t, household(t, 2_380_00, bills()[1:]...), "/recurring")
	s.WaitFor("its message", has(s, "Lowest point: $2,317.01 on Monday, after Netflix"))
	if paid, came := len(s.QueryAll(`[data-comes="false"]`)), len(s.QueryAll(`[data-comes="true"]`)); paid != 4 || came != 2 {
		t.Errorf("%d days with bills, not those of Phone, Netflix, Rent and Sapphire Card, and %d paydays, not Mar 27 and Apr 10", paid, came)
	}
	s.Press("button", "Open Monday")
	s.WaitFor("the day", has(s, "$2,317.01 is left at the end of the day."))
	s.WaitFor("its title", has(s, "Monday, March 23"))
}

func TestADayBooksItsBills(t *testing.T) {
	app := household(t, 2_380_00, bills()...)
	s := open(t, app, "/recurring?open=day&due=2026-03-18")
	s.WaitFor("what is late, on today", has(s, "$2,284 is left at the end of the day."))
	var pay *testkit.TestEl
	for _, button := range s.QueryAll(`[role="dialog"] button`) {
		if strings.TrimSpace(button.Text()) == "Record $96" {
			pay = button
		}
	}
	if pay == nil {
		t.Fatal("no button to pay it")
	}
	s.User.Click(pay)
	s.WaitFor("the message", has(s, "City Power marked as paid, $96 recorded from Everyday Checking"))
	s.WaitFor("nothing left on that day", has(s, "Nothing is due that day"))
}

// Netflix on Mar 28 comes after the pay of the day before, so the lowest point is what Phone leaves.
func TestAPaymentOnAnotherDay(t *testing.T) {
	app := household(t, 2_380_00, bills()[1:]...)
	s := open(t, app, "/recurring?open=day&due=2026-03-23")
	var menu *testkit.TestEl
	s.WaitFor("its menu", func() bool {
		if all := s.QueryAll(`[role="dialog"] li button[aria-haspopup="menu"]`); len(all) > 0 {
			menu = all[0]
		}
		return menu != nil
	})
	s.User.Click(menu)
	s.Press("menuitem", "Move to another day")
	s.WaitFor("how it is planned", has(s, "Nothing changes until you say so."))
	slider := s.Find("slider", "When to pay Netflix")
	slider.Input("10")
	slider.Change("10")
	s.WaitFor("what the other day does", has(s, "Your lowest point is $17.99 higher: $2,335 tomorrow."))
	s.WaitFor("that it is a trial", has(s, "Nothing is changed yet."))
	s.WaitFor("that it is late", has(s, "It is due Monday, so paying then is late."))
	s.WaitFor("the message of the picture", has(s, "Netflix on another day"))
	if moved := saved(t, app, "netflix"); !moved.NextDue.Equal(day(3, 23)) {
		t.Errorf("trying moved it to %s", moved.NextDue)
	}
	s.Press("button", "Move it")
	s.WaitFor("the message", has(s, "Netflix moved to Mar 28"))
	s.WaitFor("where it was", has(s, "Moved from Monday"))
	s.WaitFor("the plan as it is now", has(s, "Lowest point: $2,335 tomorrow, after Phone"))
	s.Press("button", "Undo")
	s.WaitFor("the plan as it was", has(s, "Lowest point: $2,317.01 on Monday, after Netflix"))
}

func TestADayThatIsTooEarlyRunsOut(t *testing.T) {
	s := open(t, household(t, 1_000_00, bills()[1:]...), "/recurring?try=recurring:rent&was=2026-04-01&on=2026-03-20")
	s.WaitFor("that it does not reach", has(s, "You would go below zero."))
	s.Press("button", "Back")
	s.WaitFor("the plan", lacks(s, "You would go below zero."))
}

// What is charged to a card moves no cash, so a form asks for its day.
func TestMoveWhatIsChargedToACard(t *testing.T) {
	news := item("news", "Newspaper", -12_00, day(3, 24), func(r *domain.Recurring) { r.AccountID = "card" })
	s := open(t, household(t, 2_380_00, append(bills()[1:], news)...), "/recurring?move=news")
	s.WaitFor("the day", has(s, "The next payment is due Tuesday."))
	s.Fill("New day", "2026-03-30")
	s.Press("button", "Move payment")
	s.WaitFor("the message", has(s, "Newspaper moved"))
	s.WaitFor("where it was", has(s, "Moved from Tuesday"))
}

func TestLeaveOutOnce(t *testing.T) {
	app := household(t, 2_380_00, bills()[1:]...)
	s := open(t, app, "/recurring?open=netflix")
	fromMenu(s, "Leave it out this time")
	s.WaitFor("the message", has(s, "Netflix is left out this time."))
	s.WaitFor("that it is known", has(s, "Left out Monday"))
	s.WaitFor("the lowest point without it", has(s, "$2,335"))
	if booked := kerneltest.All(t, app.Fixture, kernel.Transactions); len(booked) != 0 {
		t.Errorf("booked %+v", booked)
	}
}

func TestLateBillsAreThreeAtFirst(t *testing.T) {
	all := bills()
	for _, name := range []string{"Water", "Gas", "Trash", "Internet"} {
		all = append(all, item(strings.ToLower(name), name, -10_00, day(3, 15)))
	}
	s := open(t, household(t, 2_380_00, all...), "/recurring")
	s.WaitFor("the answer", has(s, "5 bills are late, $136 together."))
	s.WaitFor("three of them", func() bool { return strings.Count(s.Text(), "Was due") == 3 })
	s.Press("button", "Show 2 more late payments")
	s.WaitFor("all of them", func() bool { return strings.Count(s.Text(), "Was due") == 5 })
}

func TestMarkAsPaidAndUndo(t *testing.T) {
	app := household(t, 2_380_00, bills()...)
	s := open(t, app, "/recurring")
	s.Press("button", "Record $96: City Power")
	s.WaitFor("the message", has(s, "City Power marked as paid, $96 recorded from Everyday Checking"))
	s.WaitFor("the late group to go", lacks(s, "Was due"))
	booked := kerneltest.All(t, app.Fixture, kernel.Transactions)
	if len(booked) != 1 || booked[0].Amount != usd(-96_00) || booked[0].Note != "Due Mar 14, 2026" {
		t.Errorf("booked %+v", booked)
	}
	s.Press("button", "Undo")
	s.WaitFor("the bill to be late again", has(s, "Was due Mar 14"))
	if left := kerneltest.All(t, app.Fixture, kernel.Transactions); len(left) != 0 {
		t.Errorf("undo left %d transactions", len(left))
	}
}

func TestAlreadyPaidBooksNothing(t *testing.T) {
	app := household(t, 2_380_00, bills()...)
	s := open(t, app, "/recurring?open=power")
	s.WaitFor("the item", has(s, "City Power is $96 every month. It was due on Mar 14."))
	fromMenu(s, "Mark paid (no transaction)")
	s.WaitFor("the message", has(s, "City Power marked as paid"))
	if booked := kerneltest.All(t, app.Fixture, kernel.Transactions); len(booked) != 0 {
		t.Errorf("booked %+v", booked)
	}
}

func TestEmptyThenAdd(t *testing.T) {
	app := webuitest.New(t)
	s := open(t, app, "/recurring")
	s.WaitFor("the empty page", has(s, "See what is due before it leaves your account"))
	s.Press("button", "Add bill")
	s.PressInDrawer("Add bill")
	s.WaitFor("the missing name and amount", func() bool { return len(s.QueryAll(`[aria-invalid="true"]`)) == 2 })
	s.Fill("Name", "Rent")
	s.Fill("Amount", "1400")
	s.Fill("Next on", "2026-04-01")
	s.PressInDrawer("Add bill")
	s.WaitFor("the new bill", has(s, "Rent"))
	all := kerneltest.All(t, app.Fixture, kernel.Recurring)
	if len(all) != 1 || all[0].Amount != usd(-1_400_00) || !all[0].NextDue.Equal(day(4, 1)) || all[0].Cadence != domain.CadenceMonthly {
		t.Errorf("saved %+v", all)
	}
	s.WaitFor("the message", has(s, "Bill added"))
	s.Press("button", "Undo")
	s.WaitFor("the empty page again", has(s, "See what is due before it leaves your account"))
}

func TestEditAndDelete(t *testing.T) {
	app := household(t, 2_380_00, bills()...)
	s := open(t, app, "/recurring?edit=rent")
	s.Fill("Amount", "1450.50")
	s.Press("button", "Save changes")
	s.WaitFor("the message", has(s, "Changes saved"))
	if got := saved(t, app, "rent"); got.Amount != usd(-1_450_50) || got.AccountID != "checking" {
		t.Errorf("saved %+v", got)
	}
	s = open(t, app, "/recurring?edit=rent")
	s.Press("button", "Delete")
	s.WaitFor("the message", has(s, "Rent deleted. Its transactions are still here."))
	s.Press("button", "Undo")
	s.WaitFor("the bill to return", has(s, "Undone"))
	saved(t, app, "rent")
}

func TestSomebodyElseChangedIt(t *testing.T) {
	app := household(t, 2_380_00, bills()...)
	api := recurring.New(app.Kernel)
	s := open(t, app, "/recurring?edit=rent")
	s.Fill("Name", "Flat")
	form, err := api.Form(t.Context(), "rent")
	if err != nil {
		t.Fatal(err)
	}
	form.Name = "House"
	if _, err := api.Edit(t.Context(), form); err != nil {
		t.Fatal(err)
	}
	s.Press("button", "Save changes")
	s.WaitFor("the question", func() bool { return s.User != nil && strings.Contains(s.Text(), "Use mine") })
	if got := saved(t, app, "rent").Label; got != "House" {
		t.Errorf("the other change was overwritten: %q", got)
	}
}

// What is entered for a later day has no bill, but is not income because of that. What a card is
// charged for moves no cash on its day.
func TestEnteredAheadAndChargedToACard(t *testing.T) {
	music := item("music", "Music", -11_00, day(3, 21), func(r *domain.Recurring) { r.AccountID = "card" })
	app := household(t, 2_380_00, append(bills()[1:], music)...)
	kerneltest.Seed(t, app.Fixture, kernel.Transactions, domain.Transaction{
		ID: "dentist", AccountID: "checking", Date: day(3, 20), Desc: "Dentist", Amount: usd(-80_00),
	})
	s := open(t, app, "/recurring")
	s.WaitFor("the entered payment", has(s, "Entered for Friday"))
	text := s.Text()
	before, after, _ := strings.Cut(text, "From Mar 27")
	if !strings.Contains(before, "Dentist") || !strings.Contains(before, "Netflix") {
		t.Error("an entered payment counts as the next income")
	}
	if strings.Contains(after, "Dentist") {
		t.Error("an entered payment comes twice")
	}
	if !strings.Contains(before, "Charged to Sapphire Card$2,255 left") {
		t.Errorf("the bill on the card: %q", before)
	}
	if !strings.Contains(text, "with at least $2,237.01 left.") {
		t.Errorf("2380 - 45 - 80 - 17.99 is not in %q", text)
	}
}

func TestCancelledItem(t *testing.T) {
	app := household(t, 2_380_00, bills()...)
	if _, err := recurring.New(app.Kernel).Cancel(t.Context(), "Netflix"); err != nil {
		t.Fatal(err)
	}
	s := open(t, app, "/recurring?view=all")
	s.WaitFor("its group", has(s, "Cancelled 1"))
	s = open(t, app, "/recurring?open=netflix")
	s.WaitFor("what is known", has(s, "You cancelled it "))
	if strings.Contains(s.Text(), "Record $17.99") && !strings.Contains(s.Text(), "City Power") {
		t.Error("a cancelled item can be paid")
	}
}

func TestAllItems(t *testing.T) {
	paused := item("gym", "Gym", -30_00, day(3, 20), func(r *domain.Recurring) { r.Paused = true })
	s := open(t, household(t, 2_380_00, append(bills(), paused)...), "/recurring?view=all")
	for _, text := range []string{"Bills", "Subscriptions", "Income", "Paused 1", "$2,150 every two weeks", "$215.88 a year", "goes out and"} {
		s.WaitFor(text, has(s, text))
	}
	if strings.Contains(s.Text(), "Gym") {
		t.Error("what is paused starts folded")
	}
	s = open(t, household(t, 2_380_00, bills()...), "/recurring?view=all&kind=subscription")
	s.WaitFor("the cost of subscriptions", has(s, "1 subscription costs you $17.99 a month, $215.88 a year."))
	if strings.Contains(s.Text(), "Rent") {
		t.Error("the filter shows bills too")
	}
}

func TestCalendar(t *testing.T) {
	s := open(t, household(t, 2_380_00, bills()...), "/recurring?view=calendar&day=2026-03-19")
	s.WaitFor("the bill of the day", has(s, "Phone"))
	s.WaitFor("the sums", has(s, "$158.99 still to pay and $2,150 to come in March 2026."))
	s = open(t, household(t, 2_380_00, bills()...), "/recurring?view=calendar")
	s.WaitFor("today without a day in the address", has(s, "still to pay"))
	s = open(t, household(t, 2_380_00, bills()...), "/recurring?view=calendar&month=2026-04")
	s.WaitFor("the whole month", has(s, "Due Apr 1"))
	s = open(t, household(t, 2_380_00, item("rent", "Rent", -1_640_00, day(3, 20))), "/recurring?view=calendar")
	s.WaitFor("only what is still open", has(s, "$1,640 still to pay in March 2026."))
}

func TestPauseFromTheDrawer(t *testing.T) {
	app := household(t, 2_380_00, bills()...)
	s := open(t, app, "/recurring?open=netflix")
	s.WaitFor("the item", has(s, "Netflix is $17.99 every month. It is due on Monday."))
	fromMenu(s, "Pause")
	s.WaitFor("the new state", has(s, "It is paused."))
	if !saved(t, app, "netflix").Paused {
		t.Error("it is not paused")
	}
}

func TestMinimumPayment(t *testing.T) {
	s := open(t, household(t, 2_380_00, bills()...), "/recurring?open=card")
	s.WaitFor("the answer", has(s, "At least $35 on Sapphire Card is due Apr 5."))
	if href, _ := s.Find("link", "Pay").Attr("href"); href != "/accounts?open=transfer&to=card&amount=35.00" {
		t.Errorf("Pay leads to %q", href)
	}
}

func TestTheLowestDayIsToday(t *testing.T) {
	items := bills()
	s := open(t, household(t, 2_380_00, items[0], items[3], items[4]), "/recurring")
	s.WaitFor("what lifts the line", has(s, "Lowest point: today. Paycheck comes in"))
}

func TestPayThatIsNotOnTheListComesIn(t *testing.T) {
	app := household(t, 2_380_00, bills()...)
	for i, when := range []time.Time{day(1, 2), day(2, 2), day(3, 2)} {
		kerneltest.Seed(t, app.Fixture, kernel.Transactions, domain.Transaction{
			ID: "library" + string(rune('1'+i)), Payee: "Lakeside Library", Desc: "Lakeside Library", Date: when, Amount: usd(400_00), AccountID: "checking",
		})
	}
	s := open(t, app, "/recurring?open=check")
	s.WaitFor("money that comes in is no payment", has(s, "Came in 3 times, every month around day 2, about $400. Last on Mar 2."))
}

func TestThingsToCheck(t *testing.T) {
	app := household(t, 2_380_00, bills()...)
	for i, when := range []time.Time{day(1, 7), day(2, 7), day(3, 7)} {
		kerneltest.Seed(t, app.Fixture, kernel.Transactions, domain.Transaction{
			ID: "hulu" + string(rune('1'+i)), Payee: "HULU", Desc: "HULU", Date: when, Amount: usd(-15_99), AccountID: "checking",
		})
	}
	s := open(t, app, "/recurring?open=check")
	s.WaitFor("the finding", has(s, "3 payments, every month around day 7, about $15.99. Last on Mar 7."))
	s.Press("button", "Does not repeat: Hulu")
	s.WaitFor("the message", has(s, "will not be suggested again"))
	s.WaitFor("the finding to go", lacks(s, "about $15.99"))
	s.Press("button", "Undo")
	s.WaitFor("the finding again", has(s, "about $15.99"))
	s.Press("button", "Add: Hulu")
	s.WaitFor("the message", has(s, " added"))
	if all := kerneltest.All(t, app.Fixture, kernel.Recurring); len(all) != len(bills())+1 {
		t.Errorf("%d items", len(all))
	}
}

func TestHowItAddsUp(t *testing.T) {
	s := open(t, household(t, 2_380_00, bills()...), "/recurring?open=sum")
	for _, text := range []string{"In your accounts today", "$2,380.00", "Still to come in", "$4,300.00", "Still to pay", "$1,689.99", "Then left", "$4,990.01"} {
		s.WaitFor(text, has(s, text))
	}
}

func TestViewersOnlyLook(t *testing.T) {
	app := household(t, 2_380_00, bills()...)
	app.Identity.Become(domain.RoleViewer)
	s := open(t, app, "/recurring")
	s.WaitFor("the note", has(s, "You can look at this page, but not change it."))
	s.WaitFor("the bills", has(s, "City Power"))
	for _, name := range []string{"Record $96", "Add bill"} {
		if strings.Contains(s.Text(), name) {
			t.Errorf("a viewer is offered %q", name)
		}
	}
}

func TestGoneItem(t *testing.T) {
	s := open(t, household(t, 2_380_00, bills()...), "/recurring?open=nothing")
	s.WaitFor("the explanation", has(s, "This no longer exists"))
}

func TestRecordAPaymentThatWasNotAsExpected(t *testing.T) {
	app := household(t, 2_380_00, bills()...)
	s := open(t, app, "/recurring?pay=power&due=2026-03-14")
	s.WaitFor("what was expected", has(s, "$96 was expected, due Mar 14."))
	s.Fill("Amount", "101.50")
	s.Fill("Paid on", "2026-03-16")
	s.Press("button", "Record payment")
	s.WaitFor("the message", has(s, "City Power marked as paid"))
	booked := kerneltest.All(t, app.Fixture, kernel.Transactions)
	if len(booked) != 1 || booked[0].Amount != usd(-101_50) || !booked[0].Date.Equal(day(3, 16)) {
		t.Fatalf("booked %+v", booked)
	}

	s = open(t, app, "/recurring?open=power")
	s.WaitFor("the payment", has(s, "$5.50 more than expected"))
	if n := len(s.QueryAll(`[role="dialog"] li button[aria-haspopup="menu"]`)); n != 0 {
		t.Error("what the app booked itself can be taken off the bill")
	}
}

func TestNotThisPayment(t *testing.T) {
	app := household(t, 2_380_00, bills()...)
	kerneltest.Seed(t, app.Fixture, kernel.Transactions, domain.Transaction{
		ID: "bank", AccountID: "checking", Date: day(3, 14), Payee: "City Power", Desc: "City Power", Amount: usd(-96_00),
	})
	if _, err := recurring.New(app.Kernel).Match(t.Context()); err != nil {
		t.Fatal(err)
	}
	s := open(t, app, "/recurring?open=power")
	s.WaitFor("the payment", has(s, "Paid Mar 14"))
	menus := s.QueryAll(`[role="dialog"] li button[aria-haspopup="menu"]`)
	if len(menus) != 1 {
		t.Fatalf("%d payments have a menu", len(menus))
	}
	s.User.Click(menus[0])
	s.Press("menuitem", "Not this payment")
	s.WaitFor("the bill to be late again", has(s, "It was due on Mar 14."))
	if left := kerneltest.All(t, app.Fixture, kernel.Transactions); len(left) != 1 {
		t.Errorf("%d transactions are left", len(left))
	}
}

// "Not this payment" on one due date leaves the payment on the others that it was matched to.
func TestNotThisPaymentIsAboutOneDay(t *testing.T) {
	app := household(t, 2_380_00, bills()...)
	app.Broken("the payment is matched to two due dates", integrity.CheckPaysTwoDates)
	kerneltest.Seed(t, app.Fixture, kernel.Transactions, domain.Transaction{
		ID: "bank", AccountID: "checking", Date: day(3, 14), Payee: "City Power", Desc: "City Power", Amount: usd(-96_00),
	})
	kerneltest.Seed(t, app.Fixture, kernel.TxnLinks, domain.BillLink("power", day(2, 14), "bank", kerneltest.Now), domain.BillLink("power", day(3, 14), "bank", kerneltest.Now),
		domain.BillLink("water", day(3, 14), "bank", kerneltest.Now))
	s := open(t, app, "/recurring?open=power")
	// One payment is shown for one due date only, the first here. The other one says that it is paid.
	s.WaitFor("both due dates", has(s, "Paid Mar 14", "Paid (due Mar 14)"))
	menus := s.QueryAll(`[role="dialog"] li button[aria-haspopup="menu"]`)
	if len(menus) != 1 {
		t.Fatalf("%d payments have a menu", len(menus))
	}
	s.User.Click(menus[0])
	s.Press("menuitem", "Not this payment")
	s.WaitFor("the message", has(s, "has no payment for that day any more"))
	var left []string
	for _, link := range kerneltest.All(t, app.Fixture, kernel.TxnLinks) {
		left = append(left, link.ID)
	}
	slices.Sort(left)
	if want := []string{"billmatch-power|2026-03-14", "billmatch-water|2026-03-14"}; !slices.Equal(left, want) {
		t.Errorf("left are %v, want %v", left, want)
	}
}

func TestRecordWithoutBooking(t *testing.T) {
	app := household(t, 2_380_00, bills()...)
	s := open(t, app, "/recurring?pay=power")
	s.WaitFor("the form", has(s, "Add it to your transactions"))
	s.Press("switch", "Add it to your transactions")
	s.Press("button", "Mark paid (no transaction)")
	s.WaitFor("the message", has(s, "City Power marked as paid"))
	if booked := kerneltest.All(t, app.Fixture, kernel.Transactions); len(booked) != 0 {
		t.Errorf("booked %+v", booked)
	}
}

func TestSeveralLateBillsAtOnce(t *testing.T) {
	water := item("water", "Water", -30_00, day(3, 12))
	app := household(t, 2_380_00, append(bills(), water)...)
	s := open(t, app, "/recurring")
	s.WaitFor("both", has(s, "Late 2"))
	s.Press("button", "Mark all 2 paid (no transactions)")
	s.WaitFor("the message", has(s, "2 bills marked as paid"))
	s.WaitFor("the late group to go", lacks(s, "Was due"))
	if booked := kerneltest.All(t, app.Fixture, kernel.Transactions); len(booked) != 0 {
		t.Errorf("booked %+v", booked)
	}
}

func TestWhatToKeep(t *testing.T) {
	app := household(t, 2_380_00, bills()[1:]...)
	s := open(t, app, "/recurring?open=keep")
	s.Fill("Keep at least", "2350")
	s.Press("button", "Save amount")
	s.WaitFor("the new answer", has(s, "Everything due until Apr 18 is covered, but only $2,317.01 is left on Monday. You want to keep $2,350."))
	s = open(t, app, "/recurring?open=sum")
	s.WaitFor("the amount in the sum", has(s, "You want to keep at least $2,350."))
}

func TestWhatCouldHelp(t *testing.T) {
	s := open(t, household(t, 50_00, bills()[1:]...), "/recurring?open=help")
	for _, text := range []string{"Ask Netflix for ", " higher.", "Subscriptions, $17.99 a month", "Make a plan"} {
		s.WaitFor(text, has(s, text))
	}
}

func TestFiltersAreInTheAddress(t *testing.T) {
	app := household(t, 2_380_00, bills()...)
	s := open(t, app, "/recurring?kind=subscription")
	s.WaitFor("the subscription", has(s, "Netflix"))
	s.WaitFor("what the line counts", has(s, "This line counts everything, also what the filters leave out."))
	if _, list, _ := strings.Cut(s.Text(), "Until Paycheck, Mar 27"); strings.Contains(list, "City Power") || strings.Contains(list, " left") {
		t.Errorf("the filter lets too much through: %q", list)
	}
	s = open(t, app, "/recurring?q=nothing+like+it")
	s.WaitFor("that nothing matches", has(s, "Nothing here matches"))
	s.Press("button", "Clear filters")
	s.WaitFor("everything again", has(s, "Netflix"))
}

func TestIncomeFromTheAddress(t *testing.T) {
	s := open(t, household(t, 2_380_00, bills()...), "/recurring?open=new&way=in")
	s.WaitFor("the account it goes to", has(s, "Goes to"))
}

func TestRecurringSkipReviewAndOpenLeave(t *testing.T) {
	hApp := household(t, 2_380_00, bills()...)
	area := recurring.New(hApp.Kernel)
	fast, err := area.Page(t.Context(), recurring.View{SkipReview: true})
	if err != nil {
		t.Fatalf("Page(SkipReview): %v", err)
	}
	if fast.Review.Count != 0 || len(fast.Review.Found) != 0 || len(fast.Review.Prices) != 0 {
		t.Fatalf("SkipReview returned non-empty review: %+v", fast.Review)
	}

	commits := design.NewCommits()
	mux := router.New(router.WithA11yFocus())
	mux.Layout(func(ctx context.Context, _ *router.Context, outlet h.Node) h.Node {
		return h.Div(h.Main(outlet), design.Messages(ctx), h.Div(h.ID("modal-root")))
	}, func(mux *router.Mux) {
		mux.Handle("/about", func(context.Context, *router.Context) h.Node {
			return h.H1(h.T("About"))
		})
		mux.Handle("/recurring", page.Page(area))
	})
	translate := kerneltext.Say
	ui := app.New(mux,
		app.WithI18n(i18n.Config{DefaultLocale: "en", Supported: []string{"en"}, Bundle: design.Bundle(page.Copy)}),
		app.WithSetup(func(ctx context.Context) context.Context {
			return design.Provide(ctx, &design.Runtime{
				Kernel: hApp.Kernel, Commits: commits.Version(),
				Problem: func(err error) string { return kernelcopy.Problem(err, translate) },
				Notices: func(notices []kernel.Notice) string { return kernelcopy.Notices(notices, translate) },
			})
		}),
	)
	env := testkit.New(t, testkit.WithApp(ui), testkit.InitialURL("/about"))
	env.SetReducedMotion(true)
	dom := env.MountApp()
	nav := dom.Router()
	env.Flush()

	waitFor := func(what string, ok func() bool) {
		t.Helper()
		end := time.Now().Add(5 * time.Second)
		for time.Now().Before(end) {
			env.Flush()
			if ok() {
				return
			}
			time.Sleep(time.Millisecond)
		}
		t.Fatalf("timed out waiting for %s; text=%q", what, dom.Text())
	}

	var firstBytes uint64
	var lastBytes uint64
	var firstG int
	const cycles = 10
	for i := range cycles {
		nav.Navigate("/recurring")
		waitFor("recurring page", func() bool { return strings.Contains(dom.Text(), "City Power") })
		nav.Navigate("/about")
		waitFor("about page", func() bool { return strings.Contains(dom.Text(), "About") })
		time.Sleep(15 * time.Millisecond)
		env.Flush()
		runtime.GC()
		runtime.GC()
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		if i == 1 {
			firstBytes, firstG = m.HeapAlloc, runtime.NumGoroutine()
		}
		lastBytes = m.HeapAlloc
	}
	if growth := int64(lastBytes) - int64(firstBytes); growth > 512*1024 {
		t.Fatalf("heap grew %d bytes across %d visits", growth, cycles-2)
	}
	if g := runtime.NumGoroutine(); g > firstG+2 {
		t.Fatalf("goroutines grew from %d to %d", firstG, g)
	}
}

func TestLeaveOutFromListAndUndo(t *testing.T) {
	app := household(t, 2_380_00, bills()[1:]...)
	s := open(t, app, "/recurring")
	s.WaitFor("netflix row", has(s, "Netflix"))
	s.Press("button", "More for Netflix")
	s.Press("menuitem", "Leave it out this time")
	s.WaitFor("skip message", has(s, "Netflix is left out this time."))
	s.WaitFor("lowest point updated", has(s, "$2,335"))
	s.Press("button", "Undo")
	s.WaitFor("netflix restored", func() bool {
		return strings.Contains(s.Text(), "Netflix") && strings.Contains(s.Text(), "$2,317.01")
	})
	if booked := kerneltest.All(t, app.Fixture, kernel.Transactions); len(booked) != 0 {
		t.Errorf("booked %+v", booked)
	}
}

func TestCalendarMissingFXDoesNotClaimPaid(t *testing.T) {
	app := household(t, 2_380_00, domain.Recurring{
		ID: "jpy-bill", Label: "Tokyo Hosting", Amount: money.New(-5000, "JPY"),
		Cadence: domain.CadenceMonthly, NextDue: day(3, 25), AccountID: "checking",
	})
	s := open(t, app, "/recurring?view=calendar")
	s.WaitFor("missing FX notice", has(s, "Amounts in JPY have no exchange rate."))
	if strings.Contains(s.Text(), "Nothing is left to pay in") {
		t.Errorf("calendar falsely claimed nothing is left to pay when JPY has no FX rate:\n%s", s.Text())
	}
}

func TestCadenceSelectHasNoChoosePlaceholder(t *testing.T) {
	s := open(t, household(t, 2_380_00, bills()...), "/recurring?open=new")
	s.WaitFor("how often field", has(s, "How often"))
	if strings.Contains(s.Text(), "Choose one") {
		t.Errorf("cadence select showed redundant placeholder:\n%s", s.Text())
	}
}

func TestBillCategoryLinkAndNewBillPrefill(t *testing.T) {
	app := household(t, 2_380_00, bills()...)
	s := open(t, app, "/recurring?open=netflix")
	s.WaitFor("category", has(s, "Subscriptions"))
	if links := s.QueryAll(`[role="dialog"] a[href="/categories?open=subscriptions"]`); len(links) != 1 {
		t.Errorf("expected 1 category link in bill drawer, got %d", len(links))
	}
	s = open(t, app, "/recurring?open=new&title=Gym&amount=45.00&day=2026-04-05&account=checking&category=subscriptions&way=out")
	s.WaitFor("prefilled bill", has(s, "Name"))
	if got := s.Field("Name").Value(); got != "Gym" {
		t.Errorf("name = %q, want Gym", got)
	}
	if got := s.Field("Amount").Value(); got != "45.00" {
		t.Errorf("amount = %q, want 45.00", got)
	}
}

// The form of a bill says which loan or card it pays, lets a person choose or clear it, and keeps it when
// the amount changes. A household without a debt is not asked.
func TestWhichDebtABillPays(t *testing.T) {
	app := household(t, 2_380_00, item("card-bill", "Card", -60_00, day(3, 28), func(r *domain.Recurring) { r.PaysAccountID = "card" }), bills()[0])
	s := open(t, app, "/recurring?edit=card-bill")
	s.WaitFor("what it means", has(s, "Pays off", "Each payment lowers what you owe on Sapphire Card, whatever the amount."))
	s.Fill("Amount", "75")
	s.Press("button", "Save changes")
	s.WaitFor("the new amount", func() bool { return saved(t, app, "card-bill").Amount == usd(-75_00) })
	if got := saved(t, app, "card-bill"); got.PaysAccountID != "card" {
		t.Errorf("it pays %q now", got.PaysAccountID)
	}

	s = open(t, app, "/recurring?edit=card-bill")
	s.WaitFor("the choice", has(s, "Pays off"))
	s.Field("Pays off").Change("none")
	s.WaitFor("that it lowers nothing", lacks(s, "whatever the amount"))
	s.Press("button", "Save changes")
	s.WaitFor("the choice is saved", func() bool { return saved(t, app, "card-bill").PaysNoDebt })
	if got := saved(t, app, "card-bill"); got.PaysAccountID != "" {
		t.Errorf("it still pays %q", got.PaysAccountID)
	}

	s = open(t, app, "/recurring?edit=power")
	s.WaitFor("the question", has(s, "Not chosen", "Choose the loan or card if this bill pays one."))
	s.Field("Pays off").Change("card")
	s.WaitFor("what it means", has(s, "what you owe on Sapphire Card"))
	s.Press("button", "Save changes")
	s.WaitFor("the link", func() bool { return saved(t, app, "power").PaysAccountID == "card" })

	kerneltest.Seed(t, app.Fixture, kernel.Accounts, domain.Account{ID: "card", Name: "Sapphire Card", Type: domain.TypeCreditCard, Class: domain.ClassLiability,
		OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Currency: "USD", OpeningBalance: usd(0), Archived: true})
	s = open(t, app, "/recurring?edit=power")
	s.WaitFor("the form", has(s, "How is it paid?"))
	if strings.Contains(s.Text(), "Pays off") {
		t.Error("there is no debt, and the form asks for one")
	}
}
