// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package investments_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/investments"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

func lacks(s *webuitest.Screen, text string) func() bool {
	return func() bool { return !strings.Contains(s.Text(), text) }
}

func TestAddingAHolding(t *testing.T) {
	s := at(t, "/investments?open=new&account=broker")
	s.Fill("How many", "0.00012")
	press(s, inDrawer, "Save holding")
	s.WaitFor("the refusal", func() bool { return len(s.QueryAll(`[role="dialog"] [role="alert"]`)) > 0 })
	s.Fill("Name", "Tiny Fund")
	s.Fill("What you paid in all", "7.50")
	s.Fill("Price of one", "95000.125")
	press(s, inDrawer, "Save holding")
	s.WaitFor("the drawer to close", closed(s))
	sees(t, s, "Tiny Fund", "0.00012", "at $95,000.125", "as of today", "$11.40")
}

func TestEditingAHolding(t *testing.T) {
	s := at(t, "/investments?edit=tsla")
	if got := s.Field("How many").Value(); got != "6" {
		t.Errorf("the form opens with %q", got)
	}
	s.Fill("How many", "7.5")
	press(s, inDrawer, "Save holding")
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
	press(s, inDrawer, "Save purchase")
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
	sees(t, s, "Say which currency this is in, then you see what it is worth.", "Currency not known", "Depot Frankfurt has older entries that do not say whether they are in USD or EUR.")
	hides(t, s, "Buy", "You paid for one")
	press(s, inDrawer, "Say the currency")
	s.Press("radio", "EUR")
	press(s, inDrawer, "Save currency")
	s.WaitFor("the drawer to close", closed(s))
	s.WaitFor("the question to go", lacks(s, "Currency not known"))
	sees(t, s, "at €24.00", "as of Dec 18", "€72.00")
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
	press(s, inDrawer, "Save purchase")
	sees(t, s, "Somebody else's note")
	s.Press("button", "Use mine")
	s.WaitFor("the second save", func() bool {
		saved := false
		area.look(func() { saved = len(area.edits) == 2 && area.edits[1].Note == "Mine" && area.edits[1].Stamp == "2" })
		return saved
	})
}
