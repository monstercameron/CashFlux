// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package investments_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/testkit"
	"github.com/monstercameron/GoWebFrameWerks/web/observers"

	"github.com/monstercameron/GoWebFrameWidgets/ds"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/investments"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/investments"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

func open(t *testing.T, area investments.API, address string) *webuitest.Screen {
	t.Helper()
	return webuitest.New(t).Open(t, "/investments", address, page.Page(area), page.Copy)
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

func hides(t *testing.T, s *webuitest.Screen, texts ...string) {
	t.Helper()
	for _, text := range texts {
		if strings.Contains(s.Text(), text) {
			t.Errorf("%q is on the page", text)
		}
	}
}

func linksTo(t *testing.T, s *webuitest.Screen, name, address string) {
	t.Helper()
	if href, _ := s.Find("link", name).Attr("href"); href != address {
		t.Errorf("%s leads to %q, want %q", name, href, address)
	}
}

// The page and the drawer over it can have a button of the same name.
const (
	inPage   = "header button"
	inDrawer = `[role="dialog"] button`
)

// press presses the button with this name in a part of the page. It must be free to press.
func press(s *webuitest.Screen, where, name string) {
	find := func() *testkit.TestEl {
		for _, button := range s.QueryAll(where) {
			if strings.Trim(button.Text(), "▾› \u00a0") == name {
				return button
			}
		}
		return nil
	}
	s.WaitFor("the button "+name, func() bool { return find() != nil })
	s.User.Click(find())
}

func closed(s *webuitest.Screen) func() bool {
	return func() bool { return len(s.QueryAll(`[role="dialog"]`)) == 0 }
}

func usd(cents int64) money.Money { return money.New(cents, "USD") }

func day(year int, month time.Month, day int) time.Time {
	return time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
}

// fake answers with what a test puts in it, and keeps what the page asked for.
type fake struct {
	investments.API
	mu      sync.Mutex
	page    investments.Page
	holding investments.Holding
	sale    investments.Sale
	fail    error // of every command and of the page
	views   []investments.View
	income  []investments.Income
	targets [][]investments.Target
	undone  []string
}

func (f *fake) Page(_ context.Context, view investments.View) (investments.Page, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.views = append(f.views, view)
	return f.page, nil
}

func (f *fake) Holding(_ context.Context, id string) (investments.Holding, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.holding.ID != id {
		return investments.Holding{}, kernel.ErrNotFound
	}
	return f.holding, nil
}

func (f *fake) Sale(_ context.Context, id string) (investments.Sale, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.sale.ID != id {
		return investments.Sale{}, kernel.ErrNotFound
	}
	return f.sale, nil
}

func (f *fake) keep(do func()) (kernel.Receipt, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail != nil {
		return kernel.Receipt{}, f.fail
	}
	do()
	return kernel.Receipt{}, nil
}

func (f *fake) RecordIncome(_ context.Context, income investments.Income) (kernel.Receipt, error) {
	return f.keep(func() { f.income = append(f.income, income) })
}

func (f *fake) SetTargets(_ context.Context, targets []investments.Target) (kernel.Receipt, error) {
	return f.keep(func() { f.targets = append(f.targets, targets) })
}

func (f *fake) TakeBack(_ context.Context, id string) (kernel.Receipt, error) {
	return f.keep(func() { f.undone = append(f.undone, id) })
}

func (f *fake) look(do func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	do()
}

func TestTheAnswerAndItsReasons(t *testing.T) {
	s := at(t, "/investments")
	sees(t, s, "Your investments are worth $31,951.", "Since you bought it, what you hold has gained $6,471. That leaves out 3 holdings whose cost or price is missing.",
		"Since Dec 22, 2025, you paid in $5,800, took out $1,000, and gained $4,500", "What you hold", "Fidelity 401(k)", "$17,800.00", "Target 2050 fund", "412.6", "at $41.20", "as of Dec 18", "at $293.50", "Old, from Nov 2",
		"Up $3,899.12, 30% since you bought it", "Down $291, 16% since you bought it", "Up $1,440, 120% since you bought it", "Cash and other", "$800.88", "Not in the totals", "About $2,651",
		"No price yet", "You have not said what you paid", "Got for free",
		"What the money is in", "Mixed funds", "What it costs", "a year in fund fees.", "holdings have no fee entered.", "Sold")
	if s.Title() != "Investments" {
		t.Errorf("title %q", s.Title())
	}
	linksTo(t, s, "4 balances need confirming", "/accounts?open=confirm")
	linksTo(t, s, "4 of 9 prices need a look", "/investments?open=prices")
}

// Every way the answer can go has its own sentence. What is missing is said, and never shown as zero.
func TestEveryAnswer(t *testing.T) {
	total := func(cents int64, missing ...string) kernel.Total {
		return kernel.Total{Amount: usd(cents), Missing: missing}
	}
	year := usd(260000)
	lost := usd(-260000)
	for name, tt := range map[string]struct {
		opening investments.Opening
		who     string
		want    []string
	}{
		"up":           {investments.Opening{Way: investments.Up, Worth: total(2930000), Gain: total(647102)}, "", []string{"Your investments are worth $29,300. Since you bought it, what you hold has gained $6,471."}},
		"down":         {investments.Opening{Way: investments.Down, Worth: total(2930000), Gain: total(647102)}, "Brokerage", []string{"Brokerage: worth $29,300. Since you bought it, what you hold has lost $6,471."}},
		"same":         {investments.Opening{Way: investments.Same, Worth: total(100000), Gain: total(0)}, "", []string{"What you hold is worth what you paid."}},
		"one unknown":  {investments.Opening{Way: investments.Up, Worth: total(100000), Gain: total(1000), Unknown: 1}, "", []string{"Since you bought it, what you hold has gained $10. That leaves out 1 holding whose cost or price is missing."}},
		"no cost":      {investments.Opening{Way: investments.NoCost, Worth: total(100000)}, "", []string{"Your investments are worth $1,000. Say what you paid to see what you gained."}},
		"no holdings":  {investments.Opening{Way: investments.NoHoldings, Worth: total(100000), LastYear: &year, Months: 12}, "", []string{"In the last 12 months they earned $2,600."}},
		"lost":         {investments.Opening{Way: investments.NoHoldings, Worth: total(100000), LastYear: &lost, Months: 1}, "", []string{"In the last month they lost $2,600."}},
		"a rate less":  {investments.Opening{Way: investments.Up, Worth: total(100000, "CHF"), Gain: total(1000)}, "", []string{"That leaves out amounts in CHF, which have no exchange rate.", "Add rate for CHF"}},
		"no rates":     {investments.Opening{Way: investments.NoRates, Worth: total(0, "CHF", "SEK")}, "", []string{"Add an exchange rate for CHF and SEK to see what your investments are worth."}},
		"none counted": {investments.Opening{Way: investments.NoneCounted, Worth: total(0)}, "", []string{"None of these accounts count in your totals."}},
	} {
		t.Run(name, func(t *testing.T) {
			s := open(t, &fake{page: investments.Page{Today: day(2026, 12, 22), CanEdit: true, Name: tt.who, Opening: tt.opening, Total: tt.opening.Worth}}, "/investments")
			sees(t, s, tt.want...)
		})
	}
}

// What a fund without a price takes is not known. The page says so and names it.
func TestAFeeWithoutAPrice(t *testing.T) {
	fund := investments.Fee{HoldingID: "fund", Name: "World index", Percent: 100_000_000}
	index := investments.Fee{HoldingID: "index", Name: "Bond index", Percent: 50_000_000, Yearly: usd(2500)}
	show := func(rows ...investments.Fee) *webuitest.Screen {
		return open(t, &fake{page: investments.Page{Today: day(2026, 12, 22), CanEdit: true, Opening: investments.Opening{Way: investments.NoCost, Worth: kernel.Total{Amount: usd(0)}},
			Fees: investments.Fees{Yearly: kernel.Total{Amount: usd(2500)}, Rows: rows, Unpriced: []investments.Fee{fund}}}}, "/investments")
	}
	s := show()
	sees(t, s, "World index", "1% a year", "No price yet", "1 holding has a fee and no price, so nobody knows what it takes.")
	hides(t, s, "No fees entered", "a year in fund fees")
	sees(t, show(index), "Bond index", "World index", "About $25 a year in fund fees.", "1 holding has a fee and no price")
}

func TestHowTheyDid(t *testing.T) {
	result := func(in, out, earned int64) *investments.Result {
		return &investments.Result{Start: usd(0), In: usd(in), Out: usd(out), Earned: usd(earned), Income: usd(0), Prices: usd(earned), Fees: usd(0), Now: usd(in - out + earned), Days: 40}
	}
	for name, tt := range map[string]struct {
		result  *investments.Result
		missing []string
		want    string
	}{
		"in":      {result(60000, 0, 10000), nil, "Since Nov 12, you paid in $600 and gained $100"},
		"out":     {result(0, 60000, -10000), nil, "Since Nov 12, you took out $600 and lost $100"},
		"both":    {result(60000, 20000, 0), nil, "Since Nov 12, you paid in $600, took out $200, and neither gained nor lost"},
		"neither": {result(0, 0, 10000), nil, "Since Nov 12, you gained $100"},
		"new":     {nil, nil, "There is nothing to compare with yet"},
		"no rate": {nil, []string{"CHF"}, "Add an exchange rate for CHF to see how they did."},
	} {
		t.Run(name, func(t *testing.T) {
			s := open(t, &fake{page: investments.Page{Today: day(2026, 12, 22), From: day(2026, 11, 12), Result: tt.result, ResultMissing: tt.missing,
				Opening: investments.Opening{Way: investments.Up, Worth: kernel.Total{Amount: usd(100)}, Gain: kernel.Total{Amount: usd(100)}}}}, "/investments")
			sees(t, s, tt.want)
		})
	}
}

// On a phone the time shown is a list, the filter is in the menu of the page, and holdings come
// right after portfolio value (before allocation mix and lower-priority panels).
func TestOnAPhone(t *testing.T) {
	window := observers.NewMocks()
	window.SetMediaQuery(ds.BelowMD, true)
	window.SetMediaQuery(ds.BelowLG, true)
	app, api := household(t)
	build := page.Page(api)
	s := app.Open(t, "/investments", "/investments", func(ctx context.Context, rc *router.Context) h.Node {
		return build(observers.WithMocks(ctx, window), rc)
	}, page.Copy)
	sees(t, s, "Your investments are worth $31,951.", "412.6 at $41.20, as of Dec 18", "19.6 at $293.50, as of Nov 2", "Old price")
	s.Find("combobox", "Time shown")
	if len(s.QueryAll("select#show")) > 0 {
		t.Error("the filter takes a line of its own")
	}
	if text := s.Text(); strings.Index(text, "What you hold") > strings.Index(text, "What the money is in") {
		t.Error("holdings should appear before allocation mix")
	}
	s.User.Click(s.QueryAll("header button[aria-haspopup=menu]")[0])
	press(s, `[role="menuitem"]`, "Choose what to show")
	s.Press("menuitemradio", "Brokerage")
	sees(t, s, "Brokerage: worth $")
}

func TestSetTargetsLinkTargetsInvestmentsRoute(t *testing.T) {
	s := at(t, "/investments")
	sees(t, s, "What the money is in")
	linksTo(t, s, "Set targets", "/investments?open=targets")
}

// A loss of the time shown beside a gain since each purchase says that the two count from different days.
func TestTwoResultsThatPointDifferentWays(t *testing.T) {
	for name, tt := range map[string]struct {
		way    investments.Way
		earned int64
		want   string
	}{
		"up and down": {investments.Up, -40000, "The gain of $6,471 at the top counts from the day you bought each holding, so it can be from before Dec 22, 2025."},
		"down and up": {investments.Down, 40000, "The loss of $6,471 at the top counts from the day you bought each holding, so it can be from before Dec 22, 2025."},
		"both up":     {investments.Up, 40000, ""},
	} {
		t.Run(name, func(t *testing.T) {
			point := func(day time.Time) investments.Point {
				return investments.Point{Day: day, Worth: usd(100000), PaidIn: usd(100000 - tt.earned)}
			}
			s := open(t, &fake{page: investments.Page{Today: day(2026, 12, 22), From: day(2025, 12, 22),
				Points:  []investments.Point{point(day(2025, 12, 22)), point(day(2026, 12, 22))},
				Result:  &investments.Result{Start: usd(0), In: usd(0), Out: usd(0), Earned: usd(tt.earned), Income: usd(0), Prices: usd(tt.earned), Fees: usd(0), Now: usd(100000)},
				Opening: investments.Opening{Way: tt.way, Worth: kernel.Total{Amount: usd(100000)}, Gain: kernel.Total{Amount: usd(647100)}}}}, "/investments")
			sees(t, s, "Above the dotted line is a gain, below it a loss.")
			if tt.want != "" {
				sees(t, s, tt.want)
			} else {
				hides(t, s, "at the top counts from")
			}
		})
	}
}

// Each day of the picture says how far the two lines are apart. An index that ends early says until when
// it compares.
func TestADayOfThePicture(t *testing.T) {
	app, api := household(t)
	build := page.Page(api)
	reads := func(address, title string, want ...string) {
		t.Helper()
		s := app.Open(t, "/investments", address, build, page.Copy)
		sees(t, s, title)
		sliders := s.QueryAll(`[data-showpiece="value"] [role="slider"]`)
		if len(sliders) != 1 {
			t.Fatalf("%s has %d pictures over time", address, len(sliders))
		}
		got, _ := sliders[0].Attr("aria-valuetext")
		for _, part := range want {
			if !strings.Contains(got, part) {
				t.Errorf("%s reads out %q, without %q", address, got, part)
			}
		}
	}
	reads("/investments", "you paid in $5,800, took out $1,000, and gained $4,500", "Dec 22, 2026: $31,951.00, Gained $4,500.00, Without gains $27,451.00")
	reads("/investments?view=compare", "The same money in S&P 500 would be worth $33,238", "Dec 22, 2026: $31,951.00, $1,28", " less than in S&P 500, S&P 500 $33,23")
	if _, err := api.SetIndex(t.Context(), investments.Index{Name: "S&P 500", Table: "2025-12-01, 100\n2026-06-30, 50"}); err != nil {
		t.Fatal(err)
	}
	reads("/investments?view=compare", "On Jun 30, the same money in S&P 500 would have been worth", "Jun 30, 2026: ", " more than in S&P 500")
	s := app.Open(t, "/investments", "/investments?view=compare", build, page.Copy)
	press(s, "#sum button", "How this adds up")
	sees(t, s, "S&P 500 has no values after Jun 30.")
}

func TestHowItAddsUp(t *testing.T) {
	s := at(t, "/investments?view=compare")
	sees(t, s, "The same money in S&P 500 would be worth $33,238, which is $1,287 more", "The dotted line is the same money in S&P 500")
	press(s, "#sum button", "How this adds up")
	sees(t, s, "On Dec 22, 2025", "Paid in", "Dividends", "Price changes", "Fees taken", "−$2.40", "+$5,800.00", "−$1,000.00", "+$74.10", "+$4,428.30", "a year since Dec 22, 2025.")
}

// What the page shows is in its address, and the kernel gets only the narrowest filter.
func TestTheAddressSaysWhatIsShown(t *testing.T) {
	for address, want := range map[string]investments.View{
		"/investments":                                 {Months: 12},
		"/investments?months=all&member=none":          {Months: investments.AllTime, MemberID: investments.Household},
		"/investments?months=7&account=broker&group=g": {Months: 12, AccountID: "broker"},
		"/investments?months=60&group=g&member=ana":    {Months: 60, GroupID: "g"},
	} {
		area := &fake{page: investments.Page{Empty: true}}
		s := open(t, area, address)
		sees(t, s, "See how your investments are doing")
		area.look(func() {
			want.Adjustment = "Balance adjustment"
			if area.views[0] != want {
				t.Errorf("%s asks for %+v, want %+v", address, area.views[0], want)
			}
		})
	}
}

func TestNothingToShow(t *testing.T) {
	s := open(t, &fake{page: investments.Page{Empty: true, CanEdit: true}}, "/investments")
	sees(t, s, "See how your investments are doing", "Add the account your shares, funds or coins are in.")
	linksTo(t, s, "Add account", "/accounts?open=new&kind=investment")

	s = at(t, "/investments?account=sold-long-ago")
	s.Press("button", "Show everything")
	sees(t, s, "Your investments are worth $")

	s = at(t, "/investments?open=nobody")
	sees(t, s, "Your investments are worth $")
	sees(t, s, "This no longer exists")
}

func TestByGain(t *testing.T) {
	s := at(t, "/investments?by=gain")
	sees(t, s, "Largest gain first", "Nvidia")
	text := s.Text()[strings.Index(s.Text(), "Largest gain first"):]
	if strings.Index(text, "Target 2050 fund") > strings.Index(text, "Tesla") {
		t.Error("the largest loss comes before the largest gain")
	}
	hides(t, s, "Bitcoin") // its account is not in the totals
}

func TestAHolding(t *testing.T) {
	s := at(t, "/investments?open=vti")
	sees(t, s, "It is worth $5,753, $1,333 more than you paid.", "You paid for one", "About $225.51", "Ticker", "VTI", "Stocks", "0.03%", "United States",
		"8 bought", "Held for more than a year", "Reinvested dividend", "Held for a year or less", "Without a date", "$74 in the last 12 months.")
	press(s, inDrawer, "More")
	s.Press("menuitem", "Record dividend")
	sees(t, s, "This adds a transaction and raises the balance of Brokerage.")

	s = at(t, "/investments?open=tsla")
	sees(t, s, "You hold 6, but the purchases add up to 7.5.")
	s = at(t, "/investments?open=plan")
	sees(t, s, "It has no price yet, so nobody knows what it is worth.")
}

func TestDeletingAHolding(t *testing.T) {
	s := at(t, "/investments?open=gme")
	sees(t, s, "It is worth $416, $225 less than you paid.")
	press(s, inDrawer, "More")
	s.Press("menuitem", "Delete holding")
	s.WaitFor("GameStop to go", func() bool {
		pages := s.QueryAll("[data-page]")
		return closed(s)() && len(pages) > 0 && !strings.Contains(pages[0].Text(), "GameStop")
	})
}

func TestRecordingADividend(t *testing.T) {
	area := &fake{page: investments.Page{Today: day(2026, 12, 22), CanEdit: true}, holding: investments.Holding{
		Row:   investments.Row{ID: "vti", Name: "Vanguard", Account: "Brokerage", Shares: 100_000_000},
		Today: day(2026, 12, 22), CanEdit: true,
		Paid: investments.Payouts{
			Year: usd(0), LastCategoryID: "div",
			Categories: []investments.Choice{{ID: "div", Name: "Dividends"}, {ID: "int", Name: "Interest"}},
		},
		Stamp: "1",
	}}
	s := open(t, area, "/investments?income=vti")
	if got := s.Field("Category").Value(); got != "Dividends" {
		t.Errorf("suggested category opened with %q, want Dividends", got)
	}
	s.Fill("Amount", "19.20")
	s.Fill("Note", "Quarterly")
	s.Press("button", "Record dividend")
	s.WaitFor("the dividend", func() bool {
		found := false
		area.look(func() { found = len(area.income) == 1 })
		return found
	})
	area.look(func() {
		got := area.income[0]
		if got.HoldingID != "vti" || got.Amount != usd(1920) || !got.Day.Equal(day(2026, 12, 22)) || got.CategoryID != "div" || got.Note != "Quarterly" || got.Description != "Dividend from Vanguard" || got.ID == "" {
			t.Errorf("recorded %+v", got)
		}
	})
}

// What was typed stays when the kernel refuses it.
func TestARefusedDividend(t *testing.T) {
	area := &fake{page: investments.Page{Today: day(2026, 12, 22), CanEdit: true}, fail: errors.New("the disk is full"), holding: investments.Holding{
		Row: investments.Row{ID: "vti", Name: "Vanguard"}, Today: day(2026, 12, 22), CanEdit: true,
		Paid: investments.Payouts{Year: usd(0), Categories: []investments.Choice{{ID: "div", Name: "Dividends"}}},
	}}
	s := open(t, area, "/investments?income=vti")
	s.Fill("Amount", "19.20")
	s.Press("button", "Record dividend")
	s.Find("alert", "")
	if got := s.Field("Amount").Value(); got != "19.20" {
		t.Errorf("the amount is now %q", got)
	}
}

// The holdings without a fee are named, the largest first, and each leads to its form.
func TestHoldingsWithoutAFee(t *testing.T) {
	s := at(t, "/investments")
	sees(t, s, "holdings have no fee entered.")
	s.QueryAll("#fees summary")[0].Click()
	sees(t, s, "Only funds take one. For anything else, enter 0.")
	var links []*testkit.TestEl
	for _, link := range s.QueryAll("#fees a") {
		if href, _ := link.Attr("href"); strings.Contains(href, "edit=") {
			links = append(links, link)
		}
	}
	if len(links) != 7 || links[0].Text() != "Nvidia" {
		t.Fatalf("%d links to a form, or Nvidia is not the first", len(links))
	}
	s.User.Click(links[0])
	s.Field("Yearly fee (%)")
}

func TestTargets(t *testing.T) {
	s := at(t, "/investments?open=targets")
	s.Fill("Stocks", "60")
	s.Fill("Mixed funds", "40")
	s.Press("button", "Save targets")
	sees(t, s, "You want 60%", "points less than you want, about $", "points more than you want, about $")

	s.WaitFor("the drawer to close", closed(s))
	s.User.Click(s.QueryAll("header button[aria-haspopup=menu]")[0])
	s.Press("menuitem", "Targets")
	s.Press("button", "Remove targets")
	s.WaitFor("no targets", func() bool { return !strings.Contains(s.Text(), "than you want") })
}

func TestASale(t *testing.T) {
	s := at(t, "/investments?open=sale-aapl")
	sees(t, s, "You sold 12 for $2,880, $480 more than they cost.", "Held for more than a year", "+$500.00", "−$20.00", "10 sold", "Bought Jan 10, 2024")
	s.Press("button", "Take back this sale")
	sees(t, s, "Apple", "It is worth $")

	s = at(t, "/investments?open=sale-intc")
	sees(t, s, "$1,204 less than they cost.", "Nobody wrote down which ones these were.")
	hides(t, s, "Take back this sale")
}

// Somebody who may only look sees every figure and nothing to press that would change one.
func TestSomebodyWhoMayOnlyLook(t *testing.T) {
	area := &fake{
		page: investments.Page{Today: day(2026, 12, 22), Opening: investments.Opening{Way: investments.Up, Worth: kernel.Total{Amount: usd(100000)}, Gain: kernel.Total{Amount: usd(100)}, OldBalances: 2},
			Behind: []investments.Behind{{AccountID: "a", Account: "Brokerage", Balance: usd(100), Holdings: usd(200)}}},
		holding: investments.Holding{Row: investments.Row{ID: "vti", Name: "Vanguard", Shares: 100_000_000}, Today: day(2026, 12, 22), Paid: investments.Payouts{Year: usd(0)}},
	}
	s := open(t, area, "/investments?open=vti")
	sees(t, s, "Your investments are worth $1,000.", "It has no price yet")
	hides(t, s, "need confirming", "Update price", "Update balance", "Buy", "Sell", "Delete holding")
}

func TestAnAccountBehindItsHoldings(t *testing.T) {
	s := open(t, &fake{page: investments.Page{Today: day(2026, 12, 22), CanEdit: true, Opening: investments.Opening{Way: investments.NoneCounted},
		Behind: []investments.Behind{{AccountID: "a b", Account: "Brokerage", Balance: usd(100), Holdings: usd(20050)}}}}, "/investments")
	sees(t, s, "Brokerage says $1, but its holdings are worth $200.50.")
	linksTo(t, s, "Update balance for Brokerage", "/accounts?confirm=a+b")
}

type viewerFake struct{ fake }

func (*viewerFake) Form(context.Context, string) (investments.Form, error) {
	return investments.Form{Today: day(2026, 12, 22), Accounts: []investments.FormAccount{{ID: "a", Name: "Broker", Currency: "USD"}}}, nil
}

func TestViewerBlockedFromMutationDrawers(t *testing.T) {
	area := &viewerFake{fake: fake{
		page: investments.Page{Today: day(2026, 12, 22), CanEdit: false, Opening: investments.Opening{Way: investments.NoneCounted}},
		holding: investments.Holding{
			Row:   investments.Row{ID: "vti", Name: "Vanguard", Shares: 100_000_000},
			Today: day(2026, 12, 22), CanEdit: false, Paid: investments.Payouts{Year: usd(0)},
		},
	}}
	for _, path := range []string{"/investments?open=new", "/investments?open=import", "/investments?open=index", "/investments?open=targets", "/investments?income=vti", "/investments?edit=vti", "/investments?buy=vti", "/investments?sell=vti"} {
		s := open(t, area, path)
		sees(t, s, "You can look at this page, but not change it.")
	}
}

// A holding whose numbers cannot be right is named above the list, because the totals are without it.
func TestAHoldingWithImpossibleNumbersIsNamed(t *testing.T) {
	area := webuitest.New(t)
	kerneltest.Seed(t, area.Fixture, kernel.Accounts, domain.Account{ID: "b", Name: "Broker", OwnerID: domain.GroupOwnerID, Class: domain.ClassAsset, Type: domain.TypeInvestment, Currency: "USD", OpeningBalance: usd(1000_00)})
	kerneltest.Seed(t, area.Fixture, kernel.Holdings,
		domain.Holding{ID: "good", AccountID: "b", Name: "World fund", Shares: 10, CostBasisMinor: 400_00, CurrentPriceMinorPerShare: 50_00},
		domain.Holding{ID: "wrong", AccountID: "b", Name: "Odd fund", Shares: -3, CostBasisMinor: 1, CurrentPriceMinorPerShare: 50_00})
	s := area.Open(t, "/investments", "/investments", page.Page(investments.New(area.Kernel)), page.Copy)
	sees(t, s, "World fund", "Odd fund has numbers that cannot be right, so it counts in no total here.", "Numbers cannot be right")
}
