// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package investments_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/investments"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/investments"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

func lacks(s *webuitest.Screen, text string) func() bool {
	return func() bool { return !strings.Contains(s.Text(), text) }
}

func TestAddingAHolding(t *testing.T) {
	s := at(t, "/investments?open=new&account=broker")
	s.Fill("How many", "0.00012")
	press(s, inDrawer, "Add holding")
	s.WaitFor("the refusal", func() bool { return len(s.QueryAll(`[role="dialog"] [role="alert"]`)) > 0 })
	s.Fill("Name", "Tiny Fund")
	s.Fill("What you paid in all", "7.50")
	s.Fill("Price of one", "95000.125")
	press(s, inDrawer, "Add holding")
	s.WaitFor("the drawer to close", closed(s))
	sees(t, s, "Tiny Fund", "0.00012", "at $95,000.125", "as of today", "$11.40")
}

// A holding belongs to an account. Without one the forms could never be saved, so the way to an account
// stands in their place.
func TestAHoldingNeedsAnAccount(t *testing.T) {
	for _, address := range []string{"/investments?open=new", "/investments?open=import"} {
		app := webuitest.New(t)
		s := app.Open(t, "/investments", address, page.Page(investments.New(app.Kernel)), page.Copy)
		sees(t, s, "Add an account first")
		if n := len(s.QueryAll(`[role="dialog"] form`)); n > 0 {
			t.Errorf("%s: %d forms nobody can save", address, n)
		}
		if n := len(s.QueryAll(`[role="dialog"] a[href="/accounts?open=new&kind=investment"]`)); n != 1 {
			t.Errorf("%s: %d ways to an account, want 1", address, n)
		}
	}
}

func TestEditingAHolding(t *testing.T) {
	s := at(t, "/investments?edit=tsla")
	if got := s.Field("How many").Value(); got != "6" {
		t.Errorf("the form opens with %q", got)
	}
	s.Fill("How many", "7.5")
	press(s, inDrawer, "Save changes")
	sees(t, s, "Tesla", "Update price")
	s.WaitFor("the doubt to go", lacks(s, "but the purchases add up to"))
}

func TestBuying(t *testing.T) {
	s := at(t, "/investments?buy=vti")
	s.Fill("How many", "5")
	s.Fill("What you paid in all", "1500")
	sees(t, s, "You will hold 24.6 for which you paid $5,920.")
	press(s, inDrawer, "Add purchase")
	sees(t, s, "5 bought", "$1,500.00")
}

func TestEditingAPurchase(t *testing.T) {
	s := at(t, "/investments?open=vti&purchase=vti-1")
	if got := s.Field("What you paid in all").Value(); got != "1600.00" && got != "1,600.00" {
		t.Errorf("the form opens with %q", got)
	}
	s.Fill("How many", "9")
	sees(t, s, "You will hold 20.6 for which you paid")
	press(s, inDrawer, "Save changes")
	sees(t, s, "9 bought")

	s = at(t, "/investments?open=vti&purchase=gone")
	sees(t, s, "This no longer exists")
}

func TestSelling(t *testing.T) {
	s := at(t, "/investments?sell=vti")
	s.Fill("How many", "9.8")
	s.Fill("What you received", "2900")
	sees(t, s, "You gain $650.", "You keep 9.8.", "The money stays in Brokerage as cash.")
	press(s, inDrawer, "Sell")
	sees(t, s, "Update price", "9.8")
}

// Who sells everything does not have to type a number with eight decimals, and does not end up in
// front of a holding that is gone.
func TestSellingEverything(t *testing.T) {
	s := at(t, "/investments?sell=gme")
	s.Press("switch", "Sell all 15")
	s.Fill("What you received", "400")
	sees(t, s, "You lose $240.", "You keep none.")
	press(s, inDrawer, "Sell")
	s.WaitFor("the drawer to close", closed(s))
	s.WaitFor("GameStop to go", lacks(s, "GameStop"))
	s.Press("button", "Undo")
	sees(t, s, "GameStop", "at $27.70", "Old, from Nov 2")
}

func TestGoingThroughThePrices(t *testing.T) {
	s := at(t, "/investments?open=prices")
	s.Fill("Vanguard Total Market, price of one in USD", "296.10")
	s.Press("button", "Save the price of Vanguard Total Market")
	sees(t, s, "Vanguard Total Market: now $296.10")
	press(s, inDrawer, "All are still right")
	sees(t, s, "Tesla: now $251.50", "GameStop: now $27.70")
	press(s, inDrawer, "Done")
	s.WaitFor("the drawer to close", closed(s))
	sees(t, s, "1 of 9 prices needs a look")
}

func TestOnePrice(t *testing.T) {
	s := at(t, "/investments?price=plan")
	s.Press("button", "Save the price of Employee stock plan")
	sees(t, s, "Enter a price.")
	hides(t, s, "Vanguard Total Market, price of one")
}

// meanwhile is an area in which somebody else is always faster.
type meanwhile struct {
	*fake
	price investments.Price
}

func (m meanwhile) Prices(context.Context) (investments.Prices, error) {
	return investments.Prices{Today: day(2026, 12, 22), CanEdit: true, Rows: []investments.Quote{{SecurityID: "vti", Name: "Vanguard", Currency: "USD", HoldingIDs: []string{"vti"}, Price: &m.price, Priced: day(2026, 12, 1), Old: true}}}, nil
}

func (m meanwhile) SetPrices(_ context.Context, _ time.Time, _ ...investments.NewPrice) (kernel.Receipt, error) {
	return kernel.Receipt{}, kernel.ErrConflict
}

func TestAPriceThatChangedMeanwhile(t *testing.T) {
	s := open(t, meanwhile{&fake{page: investments.Page{Today: day(2026, 12, 22), CanEdit: true}}, investments.Price{Units: 294_10_000000, Currency: "USD"}}, "/investments?open=prices")
	s.Fill("Vanguard, price of one in USD", "300")
	s.Press("button", "Save the price of Vanguard")
	sees(t, s, "This changed meanwhile and is now $294.10. Save again to use yours.")
	if got := s.Field("Vanguard, price of one in USD").Value(); got != "300" {
		t.Errorf("what was typed is now %q", got)
	}
}

func TestPricesFutureDateShowsLiveError(t *testing.T) {
	s := at(t, "/investments?open=prices")
	s.Field("Prices of").Input("2026-12-29")
	sees(t, s, "Enter today or an earlier date.")
}

func TestTheIndex(t *testing.T) {
	s := at(t, "/investments?open=index")
	s.Fill("Name of the index", "World")
	s.Fill("Days and values", "2026-12-17, 5870.20\n2026-12-18, 5880")
	sees(t, s, "2 days, Dec 17 to Dec 18.")
	press(s, inDrawer, "Save index")
	s.WaitFor("the drawer to close", closed(s))
	s.Find("button", "World")

	s = at(t, "/investments?open=index")
	press(s, inDrawer, "Remove index")
	s.WaitFor("no index", lacks(s, "S&P 500"))
}

func TestImporting(t *testing.T) {
	s := at(t, "/investments?open=import")
	s.Fill("Or paste the table here", "Symbol,Description,Quantity,Last price,Cost basis\nVTI,Vanguard Total Market,24.6,296.10,\"5,920.00\"\nBND,Bond Market Fund,10,72.50,700.00\nTotal,,,,6620.00")
	press(s, inDrawer, "Check the file")

	sees(t, s, "Bond Market Fund", "19.6 held becomes 24.6 held", "$293.50 becomes $296.10", "$4,420 paid becomes $5,920 paid",
		"Not in this file", "Employee stock plan", "Left out", "This line adds up the others.", "Import 2 holdings")
	hides(t, s, "Say what these columns are")
	s.Press("switch", "I no longer have Employee stock plan. Delete it.")
	press(s, inDrawer, "Import 3 holdings")
	s.WaitFor("the drawer to close", closed(s))
	s.WaitFor("the plan to go", lacks(s, "Employee stock plan"))
	sees(t, s, "Bond Market Fund", "24.6", "at $296.10")
}

// Twice the shares at the same cost look like a split. The page asks, and shows what comes of the answer.
func TestImportingAfterASplit(t *testing.T) {
	s := at(t, "/investments?open=import")
	s.Fill("Or paste the table here", "Symbol,Description,Quantity,Last price,Cost basis\nVTI,Vanguard Total Market,39.2,146.75,\"4,420.00\"")
	press(s, inDrawer, "Check the file")
	sees(t, s, "19.6 held becomes 39.2 held", "That is what a split of shares looks like: every purchase keeps its day and its cost.")
	hides(t, s, "$4,420 paid becomes")
	s.Press("switch", "The shares of Vanguard Total Market were split")
	s.WaitFor("the answer", func() bool {
		on, _ := s.Find("switch", "The shares of Vanguard Total Market were split").Attr("aria-checked")
		return on == "false"
	})
	s.Press("switch", "The shares of Vanguard Total Market were split")
	press(s, inDrawer, "Import 1 holding")
	s.WaitFor("the drawer to close", closed(s))
	sees(t, s, "39.2", "at $146.75")
}

// A column nobody can be sure about is asked for, and nothing is guessed.
func TestImportingAnUnsureColumn(t *testing.T) {
	s := at(t, "/investments?open=import")
	s.Fill("Or paste the table here", "Symbol,Description,Quantity,Last price,Cost\nBND,Bond Market Fund,10,72.50,700.00")
	press(s, inDrawer, "Check the file")
	sees(t, s, "Say what these columns are", "What is this column? It starts with 700.00.")
	s.Find("combobox", "Cost").Change("cost")
	sees(t, s, "$700 paid", "Import 1 holding")
}

// A form that opens on something the kernel cannot answer says so and offers to try again.
func TestAFormThatCannotOpen(t *testing.T) {
	s := at(t, "/investments?buy=nobody")
	sees(t, s, "This no longer exists")
	s = open(t, failing{&fake{page: investments.Page{Today: day(2026, 12, 22), CanEdit: true}}}, "/investments?open=new")
	s.Find("button", "Try again")
}

type failing struct{ *fake }

func (failing) Form(context.Context, string) (investments.Form, error) {
	return investments.Form{}, errors.New("the disk is full")
}

// Nobody guesses a currency: until somebody says it, the holding has no value and can only be deleted.
func TestSayingTheCurrency(t *testing.T) {
	s := at(t, "/investments?open=older")
	sees(t, s, "Say which currency this is in, then you see what it is worth.", "Currency not known", "Depot Frankfurt has older entries that do not say their currency.")
	hides(t, s, "Buy", "You paid for one")
	press(s, inDrawer, "Say the currency")
	sees(t, s, "Each answer shows what the amounts are with it.", "US Dollar (USD): cost $60.00, value $72.00")
	s.Press("radio", "Euro (EUR): cost €60.00, value €72.00")
	press(s, inDrawer, "Save currency")
	s.WaitFor("the drawer to close", closed(s))
	s.WaitFor("the question to go", lacks(s, "Currency not known"))
	sees(t, s, "at €24.00", "as of Dec 18", "€72.00")
}

// Any other currency can be chosen as well, and says what it would make of the amounts: six thousand cents are 60 yen.
func TestSayingAnotherCurrency(t *testing.T) {
	s := at(t, "/investments?currency=euro")
	s.Press("radio", "Another currency")
	s.User.Press(s.Field("Which currency"), "ArrowDown")
	s.WaitFor("the list", func() bool { return len(s.QueryAll(`[role="option"]`)) > 0 })
	const yen = "Japanese Yen (JPY): cost ¥60, value ¥72"
	s.Fill("Which currency", yen)
	s.User.Tab()
	s.WaitFor("the yen", func() bool { return s.Field("Which currency").Value() == yen })
	press(s, inDrawer, "Save currency")
	s.WaitFor("the question to go", lacks(s, "Currency not known"))
}

// contested is an area in which somebody else has just changed the purchase that is being edited.
type contested struct {
	*fake
	edits []investments.PurchaseEdit
}

func (c *contested) EditPurchase(_ context.Context, edit investments.PurchaseEdit) (kernel.Receipt, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.edits = append(c.edits, edit)
	if edit.Stamp != "2" {
		bought := c.holding.Purchases[0]
		bought.Note, bought.Stamp = "Somebody else's note", "2"
		c.holding.Purchases = []investments.Bought{bought}
		return kernel.Receipt{}, kernel.ErrConflict
	}
	return kernel.Receipt{}, nil
}

func (c *contested) PreviewBuy(context.Context, investments.Purchase) (investments.Outcome, error) {
	return investments.Outcome{Left: 100_000_000}, nil
}

func TestAPurchaseThatChangedMeanwhile(t *testing.T) {
	area := &contested{fake: &fake{page: investments.Page{Today: day(2026, 12, 22), CanEdit: true}, holding: investments.Holding{
		Row: investments.Row{ID: "vti", Name: "Vanguard", Shares: 100_000_000}, Today: day(2026, 12, 22), CanEdit: true, Paid: investments.Payouts{Year: usd(0)},
		Purchases: []investments.Bought{{Purchase: investments.Purchase{ID: "first", HoldingID: "vti", Day: day(2026, 3, 4), Shares: 100_000_000, Paid: usd(1000)}, Stamp: "1"}},
	}}}
	s := open(t, area, "/investments?open=vti&purchase=first")
	s.Fill("Note", "Mine")
	press(s, inDrawer, "Save changes")
	sees(t, s, "Somebody else's note")
	s.Press("button", "Use mine")
	s.WaitFor("the second save", func() bool {
		saved := false
		area.look(func() { saved = len(area.edits) == 2 && area.edits[1].Note == "Mine" && area.edits[1].Stamp == "2" })
		return saved
	})
}

func TestMovingAHolding(t *testing.T) {
	app, api := household(t)
	// Give VTI one recorded sale so the move preview reports it moving along.
	if _, err := api.Sell(t.Context(), investments.Order{
		ID: "sale-vti", HoldingID: "vti", Day: day(2026, 12, 10), Shares: 2 * one, Received: usd(58700),
		Pick: investments.OldestFirst, Stamp: stampOf(t, api, "vti"),
	}); err != nil {
		t.Fatal(err)
	}
	s := app.Open(t, "/investments", "/investments?edit=vti", page.Page(api), page.Copy)
	// Choosing another currency is refused in the preview and on save.
	s.Press("radio", "Depot Frankfurt (EUR)")
	sees(t, s, "Choose an account in USD. Moving a holding converts nothing.")
	press(s, inDrawer, "Save changes")
	s.WaitFor("the refusal", func() bool {
		return strings.Contains(s.Text(), "Choose an account in USD. Moving a holding converts nothing.") &&
			len(s.QueryAll(`[role="dialog"] [role="alert"]`)) > 0
	})

	// Choosing a same-currency account previews balances, before/after worth and Behind, and explains that past sales stay put.
	s.Press("radio", "Fidelity 401(k)")
	sees(t, s,
		"Moving this changes no balances and books nothing. Past sales and dividends stay in Brokerage.",
		"Brokerage: holdings from $10,544.90 (1 without a value) to $5,379.30 (1 without a value). Balance $11,500.",
		"Fidelity 401(k): holdings from $16,999.12 to $22,164.72. Balance $17,800.",
		"Fidelity 401(k) says $17,800, but its holdings would be worth $22,164.72.",
	)
	press(s, inDrawer, "Save changes")
	sees(t, s, "Vanguard Total Market", "Update price", "Fidelity 401(k)")

	// Verify the sale stayed in Brokerage, account balances did not change, and Undo restores the holding.
	if sale, err := api.Sale(t.Context(), "sale-vti"); err != nil || sale.AccountID != "broker" {
		t.Fatalf("sale after move: %+v, %v", sale, err)
	}
	if pg, err := api.Page(t.Context(), investments.View{Months: 12}); err != nil {
		t.Fatal(err)
	} else {
		for _, a := range pg.Accounts {
			if a.ID == "broker" && a.Balance != usd(1150000) || a.ID == "k401" && a.Balance != usd(1780000) {
				t.Fatalf("account balance changed after move: %+v", a)
			}
		}
	}
	s.Press("button", "Undo")
	s.WaitFor("holding back in Brokerage", func() bool {
		h, err := api.Holding(t.Context(), "vti")
		return err == nil && h.AccountID == "broker"
	})
	if sale, err := api.Sale(t.Context(), "sale-vti"); err != nil || sale.AccountID != "broker" {
		t.Fatalf("sale after undo: %+v, %v", sale, err)
	}
}

func TestMovePreviewNamesUnknown(t *testing.T) {
	app := webuitest.New(t)
	app.Clock.Set(time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC))
	f := app.Fixture
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "a", Name: "Account A", OwnerID: domain.GroupOwnerID, Class: domain.ClassAsset, Type: domain.TypeInvestment, Currency: "USD", OpeningBalance: usd(5000), BalanceAsOf: day(2026, 1, 1)},
		domain.Account{ID: "b", Name: "Account B", OwnerID: domain.GroupOwnerID, Class: domain.ClassAsset, Type: domain.TypeInvestment, Currency: "USD", OpeningBalance: usd(5000), BalanceAsOf: day(2026, 1, 1)},
	)
	kerneltest.Seed(t, f, kernel.Holdings,
		domain.Holding{ID: "yen", AccountID: "a", Name: "Tokyo Fund", Currency: "JPY", Shares: 1, CurrentPriceMinorPerShare: 500},
		domain.Holding{ID: "unpriced", AccountID: "a", Name: "Private Note", Shares: 1},
		domain.Holding{ID: "plain", AccountID: "b", Name: "Plain Fund", Shares: 1, CurrentPriceMinorPerShare: 300},
	)
	s := app.Open(t, "/investments", "/investments?edit=yen", page.Page(investments.New(app.Kernel)), page.Copy)
	s.Press("radio", "Account B")
	sees(t, s, "no rate for JPY", "1 without a value", "$3 to $3 (no rate for JPY)")
	hides(t, s, "holdings from $0")
}

func TestEditingFeeEnterChangeAndEmpty(t *testing.T) {
	app, api := household(t)
	// Employee stock plan is unsorted with no fee/industry/region, so More starts closed.
	s := app.Open(t, "/investments", "/investments?edit=plan", page.Page(api), page.Copy)
	press(s, inDrawer, "More choices")
	s.Fill("Yearly fee (%)", "0.015")
	press(s, inDrawer, "Save changes")
	sees(t, s, "Employee stock plan", "0.015%")
	if h, err := api.Holding(t.Context(), "plan"); err != nil || h.Details.Fee == nil || *h.Details.Fee != 1_500_000 {
		t.Fatalf("after entering 0.015%%: %+v, %v", h.Details.Fee, err)
	}

	s = app.Open(t, "/investments", "/investments?edit=plan", page.Page(api), page.Copy)
	if got := s.Field("Yearly fee (%)").Value(); got != "0.015" {
		t.Fatalf("fee field opened with %q, want 0.015", got)
	}
	s.Fill("Yearly fee (%)", "0")
	press(s, inDrawer, "Save changes")
	sees(t, s, "Employee stock plan", "0%")
	if h, err := api.Holding(t.Context(), "plan"); err != nil || h.Details.Fee == nil || *h.Details.Fee != 0 {
		t.Fatalf("after changing to 0%%: %+v, %v", h.Details.Fee, err)
	}

	s = app.Open(t, "/investments", "/investments?edit=plan", page.Page(api), page.Copy)
	if got := s.Field("Yearly fee (%)").Value(); got != "0" {
		t.Fatalf("fee field opened with %q, want 0", got)
	}
	s.Fill("Yearly fee (%)", "")
	press(s, inDrawer, "Save changes")
	sees(t, s, "Employee stock plan", "Update price")
	if h, err := api.Holding(t.Context(), "plan"); err != nil || h.Details.Fee != nil {
		t.Fatalf("after emptying fee: %+v, %v", h.Details.Fee, err)
	}
}

func TestTargetsEnterChangeAndEmpty(t *testing.T) {
	app, api := household(t)
	s := app.Open(t, "/investments", "/investments?open=targets", page.Page(api), page.Copy)
	s.Fill("Stocks", "60")
	s.Fill("Mixed funds", "40")
	press(s, inDrawer, "Save targets")
	s.WaitFor("the drawer to close", closed(s))
	sees(t, s, "You want 60", "You want 40")

	s = app.Open(t, "/investments", "/investments?open=targets", page.Page(api), page.Copy)
	if got := s.Field("Stocks").Value(); got != "60" {
		t.Fatalf("Stocks opened with %q, want 60", got)
	}
	s.Fill("Stocks", "50")
	s.Fill("Bonds", "10")
	press(s, inDrawer, "Save targets")
	s.WaitFor("the drawer to close", closed(s))
	sees(t, s, "You want 50", "You want 10", "You want 40")

	// Emptying every target field and saving removes the targets.
	s = app.Open(t, "/investments", "/investments?open=targets", page.Page(api), page.Copy)
	s.Fill("Stocks", "")
	s.Fill("Bonds", "")
	s.Fill("Mixed funds", "")
	press(s, inDrawer, "Save targets")
	s.WaitFor("the drawer to close", closed(s))
	s.WaitFor("no targets", lacks(s, "than you want"))
}

func TestSellClearsStalePreviewOnInvalidAmount(t *testing.T) {
	s := at(t, "/investments?sell=gme")
	s.Press("switch", "Sell all 15")
	s.Fill("What you received", "400")
	sees(t, s, "You lose $240.")
	s.Fill("What you received", "abc")
	s.WaitFor("stale preview cleared", lacks(s, "You lose $240."))
}

func TestPricesDateValidationAttachesToDateField(t *testing.T) {
	s := at(t, "/investments?open=prices")
	s.Fill("Prices of", "")
	s.Fill("Vanguard Total Market, price of one in USD", "296.10")
	s.Press("button", "Save the price of Vanguard Total Market")
	sees(t, s, "Enter a date for the prices.")
	if inv, _ := s.Field("Prices of").Attr("aria-invalid"); inv != "true" {
		t.Errorf("prices-day aria-invalid = %q, want true", inv)
	}

	s.Fill("Prices of", "2099-01-01")
	s.Press("button", "Save the price of Vanguard Total Market")
	sees(t, s, "Enter today or an earlier date.")
}

func TestForeignCurrencyHoldingUsesHoldingCurrency(t *testing.T) {
	app := webuitest.New(t)
	app.Clock.Set(time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC))
	f := app.Fixture
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "broker", Name: "Brokerage", OwnerID: domain.GroupOwnerID, Class: domain.ClassAsset, Type: domain.TypeInvestment, Currency: "USD", OpeningBalance: usd(500000), BalanceAsOf: day(2026, 1, 1)},
	)
	kerneltest.Seed(t, f, kernel.Holdings,
		domain.Holding{ID: "euro-nocost", AccountID: "broker", Name: "Euro Priced", Currency: "EUR", Shares: 10, CurrentPriceMinorPerShare: 2500},
		domain.Holding{ID: "euro-bare", AccountID: "broker", Name: "Euro Bare", Currency: "EUR", Shares: 10},
	)
	api := investments.New(app.Kernel)

	// Editing a foreign-currency holding without a recorded cost must enter Paid in the holding's currency.
	s := app.Open(t, "/investments", "/investments?edit=euro-nocost", page.Page(api), page.Copy)
	s.Fill("What you paid in all", "200")
	press(s, inDrawer, "Save changes")
	sees(t, s, "Euro Priced", "€200.00")
	if h, err := api.Holding(t.Context(), "euro-nocost"); err != nil || h.Cost == nil || h.Cost.Currency != "EUR" || h.Cost.Amount != 20000 {
		t.Fatalf("after edit: cost=%+v, err=%v", h.Cost, err)
	}

	// Buying and selling a foreign-currency holding without cost or price must use the holding's currency.
	s = app.Open(t, "/investments", "/investments?buy=euro-bare", page.Page(api), page.Copy)
	s.Fill("How many", "5")
	s.Fill("What you paid in all", "500")
	sees(t, s, "You will hold 15.")
	press(s, inDrawer, "Add purchase")
	sees(t, s, "5 bought", "€500.00")

	s = app.Open(t, "/investments", "/investments?sell=euro-bare", page.Page(api), page.Copy)
	s.Fill("How many", "4")
	s.Fill("What you received", "400")
	sees(t, s, "You keep 11.")
	press(s, inDrawer, "Sell")
	sees(t, s, "Update price", "11")
}
