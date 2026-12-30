// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package transactions_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/testkit"
	"github.com/monstercameron/GoWebFrameWerks/web/observers"

	"github.com/monstercameron/GoWebFrameWidgets/ds"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/transactions"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// fake answers like the examples, with something different about the page or a record, and
// remembers what it was asked and told to change.
type fake struct {
	transactions.API
	page   func(*transactions.Page)
	review func(*transactions.Review)
	record func(*transactions.Details)

	mu        sync.Mutex
	asked     []transactions.View
	drafts    []transactions.Draft
	gone      []transactions.Ref
	chosen    []transactions.Categorized
	previewed []transactions.Change
	change    []transactions.Change
	refuse    error
}

func examples() *fake { return &fake{API: page.Example()} }

func (f *fake) Page(ctx context.Context, view transactions.View) (transactions.Page, error) {
	f.mu.Lock()
	f.asked = append(f.asked, view)
	f.mu.Unlock()
	out, err := f.API.Page(ctx, view)
	if f.page != nil {
		f.page(&out)
	}
	return out, err
}

func (f *fake) Review(ctx context.Context, view transactions.View) (transactions.Review, error) {
	out, err := f.API.Review(ctx, view)
	if f.review != nil {
		f.review(&out)
	}
	return out, err
}

func (f *fake) Transaction(ctx context.Context, id string) (transactions.Details, error) {
	out, err := f.API.Transaction(ctx, id)
	if f.record != nil {
		f.record(&out)
	}
	return out, err
}

// remember keeps what a command was told, or refuses it.
func remember[T any](f *fake, list *[]T, told ...T) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.refuse == nil {
		*list = append(*list, told...)
	}
	return f.refuse
}

func (f *fake) Add(ctx context.Context, d transactions.Draft) (kernel.Receipt, error) {
	if err := remember(f, &f.drafts, d); err != nil {
		return kernel.Receipt{}, err
	}
	return f.API.Add(ctx, d)
}

func (f *fake) Edit(ctx context.Context, e transactions.Edit) (kernel.Receipt, error) {
	if err := remember(f, &f.drafts, e.Draft); err != nil {
		return kernel.Receipt{}, err
	}
	return f.API.Edit(ctx, e)
}

func (f *fake) Remove(ctx context.Context, refs []transactions.Ref) (kernel.Receipt, error) {
	if err := remember(f, &f.gone, refs...); err != nil {
		return kernel.Receipt{}, err
	}
	return f.API.Remove(ctx, refs)
}

func (f *fake) Categorize(ctx context.Context, c transactions.Categorized) (kernel.Receipt, error) {
	if err := remember(f, &f.chosen, c); err != nil {
		return kernel.Receipt{}, err
	}
	return f.API.Categorize(ctx, c)
}

func (f *fake) CategorizeAll(ctx context.Context, all []transactions.Categorized) (kernel.Receipt, error) {
	if err := remember(f, &f.chosen, all...); err != nil {
		return kernel.Receipt{}, err
	}
	return f.API.CategorizeAll(ctx, all)
}

func (f *fake) PreviewChange(ctx context.Context, change transactions.Change) (transactions.ChangePreview, error) {
	f.mu.Lock()
	f.previewed = append(f.previewed, change)
	f.mu.Unlock()
	return f.API.PreviewChange(ctx, change)
}

func (f *fake) Change(ctx context.Context, c transactions.Change) (kernel.Receipt, error) {
	if err := remember(f, &f.change, c); err != nil {
		return kernel.Receipt{}, err
	}
	return f.API.Change(ctx, c)
}

// told reads what the fake remembers.
func told[T any](f *fake, list *[]T) []T {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(*list)
}

func open(t *testing.T, area transactions.API, address string) *webuitest.Screen {
	t.Helper()
	return webuitest.New(t).Open(t, "/transactions", address, page.Page(area), page.Copy)
}

func has(s *webuitest.Screen, texts ...string) func() bool {
	return func() bool {
		return !slices.ContainsFunc(texts, func(text string) bool { return !strings.Contains(s.Text(), text) })
	}
}

func without(s *webuitest.Screen, texts ...string) func() bool {
	return func() bool {
		return !slices.ContainsFunc(texts, func(text string) bool { return strings.Contains(s.Text(), text) })
	}
}

// press presses a button of the drawer as soon as it can be pressed. The page below may have one with the same name.
func press(t *testing.T, s *webuitest.Screen, name string) {
	t.Helper()
	find := func() *testkit.TestEl {
		for _, button := range s.QueryAll("[role=dialog] button") {
			_, off := button.Attr("disabled")
			disabled, _ := button.Attr("aria-disabled")
			busy, _ := button.Attr("aria-busy")
			if strings.TrimSpace(button.Text()) == name && !off && disabled != "true" && busy != "true" {
				return button
			}
		}
		return nil
	}
	s.WaitFor("the button "+name, func() bool { return find() != nil })
	s.User.Click(find())
}

func total(cents int64) kernel.Total { return kernel.Total{Amount: money.New(cents, "USD")} }

func TestAnswer(t *testing.T) {
	balance := money.New(120000, "USD")
	about := func(kind transactions.AboutKind) *transactions.About {
		return &transactions.About{Kind: kind, ID: "one", Name: "Lisbon"}
	}
	for name, c := range map[string]struct {
		answer transactions.Answer
		about  *transactions.About
		says   []string
	}{
		"both":      {transactions.Answer{Case: transactions.SpentAndIn, Spent: total(5000), In: total(9000)}, nil, []string{"So far in December, you spent $50 and $90 came in."}},
		"out":       {transactions.Answer{Case: transactions.OnlySpent, Spent: total(5000)}, nil, []string{"you spent $50."}},
		"in":        {transactions.Answer{Case: transactions.OnlyIn, In: total(9000)}, nil, []string{"$90 came in, and you spent nothing."}},
		"back":      {transactions.Answer{Case: transactions.CameBack, Back: total(700)}, nil, []string{"more came back than you spent, $7 in all."}},
		"moved":     {transactions.Answer{Case: transactions.OnlyMoved, Moved: total(700)}, nil, []string{"you only moved money between your own accounts, $7 in all."}},
		"all dates": {transactions.Answer{Case: transactions.OnlySpent, Span: transactions.Always, Spent: total(5000)}, nil, []string{"In all, you spent $50."}},
		"account":   {transactions.Answer{Case: transactions.OneAccount, Balance: &balance, In: total(700), Out: total(300)}, about(transactions.AboutAccount), []string{"Lisbon holds $1,200 today. In this time $7 went in and $3 went out.", "About this account"}},
		"debt":      {transactions.Answer{Case: transactions.OneAccount, Balance: &balance, Owed: true, In: total(700), Out: total(300)}, about(transactions.AboutAccount), []string{"You owe $1,200 on Lisbon today."}},
		"favor":     {transactions.Answer{Case: transactions.OneAccount, Balance: &balance, Favor: true, In: total(700), Out: total(300)}, about(transactions.AboutAccount), []string{"You have $1,200 in your favor on Lisbon today. In this time $7 went in and $3 went out."}},
		"budget":    {transactions.Answer{Case: transactions.OneBudget, Count: 1, Spent: total(300)}, about(transactions.AboutBudget), []string{"1 transaction counts toward Lisbon, $3 in all.", "About this budget"}},
		"event":     {transactions.Answer{Case: transactions.OneEvent, Count: 2, Spent: total(300)}, about(transactions.AboutEvent), []string{"2 transactions belong to Lisbon, $3 in all."}},
		"found one": {transactions.Answer{Case: transactions.FoundSpent, Count: 1, Spent: total(300)}, nil, []string{"1 transaction matches.", "You spent $3 on it."}},
		"found":     {transactions.Answer{Case: transactions.FoundBoth, Count: 4, Spent: total(300), In: total(100)}, nil, []string{"4 transactions match.", "$3 went out and $1 came in."}},
		"no rate":   {transactions.Answer{Case: transactions.OnlySpent, Spent: total(5000), Also: transactions.AlsoNoRate, Missing: []string{"CHF", "SEK"}}, nil, []string{"That leaves out amounts in CHF and SEK, which have no exchange rate."}},
		"later":     {transactions.Answer{Case: transactions.OnlySpent, Spent: total(5000), Also: transactions.AlsoLater, AlsoCount: 2}, nil, []string{"2 more are dated later and not counted yet."}},
		"left out":  {transactions.Answer{Case: transactions.OnlySpent, Spent: total(5000), Also: transactions.AlsoLeftOut, AlsoCount: 1}, nil, []string{"1 more is listed but left out of your reports."}},
	} {
		t.Run(name, func(t *testing.T) {
			f := examples()
			f.page = func(p *transactions.Page) {
				p.Concerns = nil
				answer := c.answer // the page may ask twice at the same time
				answer.From, answer.To = p.Answer.From, p.Answer.To
				if answer.Span == "" {
					answer.Span = transactions.SoFar
				}
				p.Answer, p.About = answer, c.about
			}
			s := open(t, f, "/transactions")
			s.WaitFor("the answer", has(s, c.says...))
		})
	}
}

func TestList(t *testing.T) {
	s := open(t, page.Example(), "/transactions")
	s.WaitFor("the days", has(s, "Today", "Yesterday", "Later", "Sunday, not counted yet", "Greenleaf Foods", "−$42.10", "Everyday Checking to Rainy Day Savings", "Moved $500.00", "3 categories", "Left out of reports", "$30 of it came back"))
	s.WaitFor("what needs a person", has(s, "1 transaction can be filed now.", "1 transaction was probably entered more than once.", "Use Groceries"))
}

// Whom a payment is for is said only where it says something.
func TestForWhomOnlyWhenItSaysSomething(t *testing.T) {
	s := open(t, page.Example(), "/transactions")
	s.WaitFor("the list", has(s, "Hotel Praça do Comércio", "For Maya"))
	if strings.Contains(s.Text(), "For Maya, Theo") {
		t.Error("a payment for the owners of the account says whom it is for")
	}
}

func TestAddresses(t *testing.T) {
	for address, says := range map[string][]string{
		"/transactions?month=2026-11":                                {"In November, you spent $184,250."},
		"/transactions?month=2026-10":                                {"Nothing in October"},
		"/transactions?month=2027-01":                                {"Nothing in January 2027 yet"},
		"/transactions?months=all&category=home":                     {"3 transactions match.", "Lakeside Title and Escrow Company"},
		"/transactions?from=2026-12-01&to=2026-12-05":                {"to", "Northgate Property Management"},
		"/transactions?from=2022-01-12&to=2026-12-04":                {"Jan 12, 2022", "Dec 4, 2026"},
		"/transactions?from=2022-01-12&to=2026-12-22":                {"Jan 12, 2022 to today"},
		"/transactions?account=savings&months=all":                   {"1 transaction matches."},
		"/transactions?q=nobody":                                     {"Nothing found for “nobody” in December", "Clear search"},
		"/transactions?q=nobody&category=home":                       {"Nothing found for “nobody” in December with these filters", "Clear filters"},
		"/transactions?category=travel&month=2026-11":                {"No transaction in November fits these filters", "Show all dates", "Clear filters"},
		"/transactions?category=travel&account=savings&months=all":   {"No transaction fits these filters", "Clear filters"},
		"/transactions?q=lakeside":                                   {"Search all dates (1 more)"},
		"/transactions?by=category":                                  {"Eating out", "−$11.50"},
		"/transactions?by=amount":                                    {"Most spent first", "Sunday"},
		"/transactions?view=calendar":                                {"Choose a day to see what is on it"},
		"/transactions?view=calendar&day=2026-12-22":                 {"Corner Market"},
		"/transactions?review=waiting":                               {"3 transactions of any date need a look.", "Suggestions we are sure of", "Groceries, because you filed it there 6 times", "One at a time"},
		"/transactions?open=foods":                                   {"You spent $42.10 at Greenleaf Foods today.", "For the party on Saturday", "You usually pay $38 to $55 here."},
		"/transactions?open=rainy":                                   {"You moved $500 from Everyday Checking to Rainy Day Savings yesterday."},
		"/transactions?open=nothing-like-it":                         {"This no longer exists"},
		"/transactions?categorize=corner&review=waiting":             {"You spent $31.75", "Save category", "Not now"},
		"/transactions?transfer=lost":                                {"Likely the same money", "Same amount, 1 day apart"},
		"/transactions?link=power":                                   {"What does it belong to?", "Pays a bill"},
		"/transactions?open=templates":                               {"Lunch at work"},
		"/transactions?open=line":                                    {"Add several in a row"},
		"/transactions?month=nonsense&flow=sideways&state=x&show=-3": {"So far in December"},
	} {
		t.Run(address, func(t *testing.T) {
			s := open(t, page.Example(), address)
			s.WaitFor(strings.Join(says, ", "), has(s, says...))
		})
	}
}

// The strip has every day of the month. A press on one shows that day, and a press on it again the
// month.
func TestStrip(t *testing.T) {
	s := open(t, page.Example(), "/transactions")
	s.WaitFor("the strip", func() bool { return len(s.QueryAll("[data-day]")) == 31 })
	s.WaitFor("the initial peak day button", has(s, "Show only Dec 1"))
	if strings.Contains(s.Text(), "Show only this day") {
		t.Fatal("strip button still says \"Show only this day\" before pointer interaction")
	}
	s.Find("slider", "What you spent on each day").KeyDown("End")
	for range 9 { // from Dec 31 to Dec 22
		s.Flush()
		s.Find("slider", "What you spent on each day").KeyDown("ArrowLeft")
	}
	s.Press("button", "Show only today")
	s.WaitFor("that day alone", has(s, "Today, you spent"))
	if n := len(s.QueryAll("[data-day]")); n != 31 {
		t.Errorf("the strip has %d days left", n)
	}
	s.WaitFor("a list without the other days", func() bool { return !strings.Contains(s.Text(), "Everyday Checking to Rainy Day Savings") })
	s.Press("button", "Show the whole month")
	s.WaitFor("the month", has(s, "So far in December", "Everyday Checking to Rainy Day Savings"))
	for _, address := range []string{"/transactions?q=foods", "/transactions?months=all", "/transactions?from=2026-12-01&to=2026-12-05", "/transactions?review=waiting"} {
		s = open(t, page.Example(), address)
		s.WaitFor("the page", func() bool { return len(s.QueryAll("[data-answer]")) > 0 })
		if len(s.QueryAll("[data-day]")) > 0 {
			t.Errorf("%s has a strip", address)
		}
	}
}

// A cell of the calendar shows how many transactions the day has, and its name what they came to.
func TestCalendarSaysWhatADayCameTo(t *testing.T) {
	s := open(t, page.Example(), "/transactions?view=calendar&day=2026-12-22")
	s.WaitFor("the day", func() bool {
		return slices.ContainsFunc(s.QueryAll("[aria-label]"), func(el *testkit.TestEl) bool {
			name, _ := el.Attr("aria-label")
			return strings.Contains(webuitest.PlainText(name), "December 22, 2 transactions, −$73.85 in all")
		})
	})
	s.WaitFor("its list with the sum", has(s, "Corner Market", "−$73.85"))
}

// The days above the list count what the list shows, also when it is filtered by amount.
func TestStripFollowsTheAmounts(t *testing.T) {
	area := &asked{API: page.Example()}
	s := open(t, area, "/transactions?min=20&max=50")
	s.WaitFor("the chips", has(s, "$20 to $50"))
	s.WaitFor("the days", func() bool { return area.calendar.Load() != nil })
	view := area.calendar.Load()
	if view.Min == nil || view.Max == nil || view.Min.Amount != 20_00 || view.Max.Amount != 50_00 {
		t.Errorf("the days are asked for between %v and %v", view.Min, view.Max)
	}
}

type asked struct {
	transactions.API
	calendar atomic.Pointer[transactions.View]
}

func (f *asked) Calendar(ctx context.Context, view transactions.View) (transactions.Calendar, error) {
	f.calendar.Store(&view)
	return f.API.Calendar(ctx, view)
}

// A list by category or by shop puts transfers under their own name, and not among what lacks a category.
func TestTransfersHaveTheirOwnGroup(t *testing.T) {
	for _, by := range []string{"category", "shop"} {
		s := open(t, page.Example(), "/transactions?months=all&by="+by)
		s.WaitFor("the group of the transfers", has(s, "Transfers"))
	}
}

// Somebody who always pays the same is not told a range from that amount to itself.
func TestTheUsualAmountOfAShop(t *testing.T) {
	s := open(t, &steady{API: page.Example()}, "/transactions?open=foods")
	s.WaitFor("one amount", has(s, "You usually pay $38 here."))
}

type steady struct{ transactions.API }

func (f *steady) Transaction(ctx context.Context, id string) (transactions.Details, error) {
	d, err := f.API.Transaction(ctx, id)
	if d.Usual != nil {
		usual := *d.Usual
		usual.High = usual.Low
		d.Usual = &usual
	}
	return d, err
}

// What the app filed by itself says so, and its category comes off in one step.
func TestFiledByItself(t *testing.T) {
	f := examples()
	f.record = func(d *transactions.Details) {
		d.ByItself = d.Category != ""
		d.CanAccept, d.CanUnfile = d.ByItself, d.ByItself
	}
	s := open(t, f, "/transactions?open=foods")
	s.WaitFor("the record", has(s, "Chosen by", "CashFlux, and nobody has checked it yet"))
	// The menu of the record is the last to say More; those of the rows have names of their own.
	more := slices.DeleteFunc(s.QueryAll("button"), func(el *testkit.TestEl) bool {
		_, named := el.Attr("aria-label")
		return named || !strings.HasPrefix(strings.TrimSpace(el.Text()), "More")
	})
	s.User.Click(more[len(more)-1])
	s.WaitFor("the menu", has(s, "Looks right", "Take the category off"))
	s.Press("menuitem", "Take the category off")
	s.WaitFor("the change", has(s, "Category taken off"))
}

// A split with a part without a category leads to its parts, wherever it is seen.
func TestPartWithoutACategory(t *testing.T) {
	f := examples()
	f.page = func(p *transactions.Page) {
		for _, group := range p.Groups {
			for i := range group.Rows {
				if row := &group.Rows[i]; row.ID == "warehouse" {
					row.Waiting, row.NoCategory = true, true
				}
			}
		}
	}
	f.record = func(d *transactions.Details) { d.Waiting, d.NoCategory = true, true }
	f.review = func(r *transactions.Review) {
		r.Tiers = []transactions.Tier{{Kind: transactions.TierBroken, Count: 1, Merchants: []transactions.Merchant{{
			ID: "one", Payee: "Harbor Warehouse Club", Transactions: []transactions.Ref{{ID: "warehouse", Stamp: "1"}}, Total: total(-184_60), Unfiled: true,
		}}}}
	}
	s := open(t, f, "/transactions?open=warehouse")
	s.WaitFor("the record", has(s, "A part of it needs a category.", "Choose category"))
	s = open(t, f, "/transactions?review=waiting")
	s.WaitFor("the review", has(s, "A part of it needs a category", "Choose category"))
	s.Press("button", "Choose category: Harbor Warehouse Club")
	s.WaitFor("the parts", has(s, "$184.60 in all at Harbor Warehouse Club."))
}

// A split whose parts do not add up says by how much, wherever it is seen, and leads to its parts.
func TestPartsThatDoNotAddUp(t *testing.T) {
	short := money.New(50_00, "USD")
	f := examples()
	f.page = func(p *transactions.Page) {
		p.Choices.Uneven = true
		for _, group := range p.Groups {
			for i := range group.Rows {
				if group.Rows[i].ID == "warehouse" {
					group.Rows[i].Mark, group.Rows[i].Loose = transactions.MarkUneven, &short
				}
			}
		}
	}
	f.record = func(d *transactions.Details) { d.Excess = &short }
	s := open(t, f, "/transactions")
	s.WaitFor("the row", has(s, "Its parts are $50.00 short"))
	s.Press("button", "File the rest: Harbor Warehouse Club")
	s.WaitFor("the parts", has(s, "$184.60 in all at Harbor Warehouse Club."))
	s = open(t, f, "/transactions?open=warehouse")
	s.WaitFor("the record", has(s, "Its parts are $50.00 more than the payment.", "Correct the parts"))
	f.review = func(r *transactions.Review) {
		r.Tiers = []transactions.Tier{{Kind: transactions.TierBroken, Count: 1, Merchants: []transactions.Merchant{{
			ID: "one", Payee: "Harbor Warehouse Club", Transactions: []transactions.Ref{{ID: "warehouse", Stamp: "1"}}, Total: total(-184_60), Unbalanced: true, Loose: &short,
		}}}}
	}
	s = open(t, f, "/transactions?review=waiting")
	s.WaitFor("the review", has(s, "Something does not fit", "Its parts are $50.00 short", "File the rest"))
	s = open(t, f, "/transactions?state=uneven&open=filters")
	s.WaitFor("the filter", has(s, "Parts that do not add up"))
}

func TestEmpty(t *testing.T) {
	f := examples()
	f.page = func(p *transactions.Page) { *p = transactions.Page{Today: p.Today, CanEdit: true, Empty: true} }
	s := open(t, f, "/transactions")
	s.WaitFor("the invitation", has(s, "Add what you paid last", "Import from your bank"))
	s.Press("button", "Add transaction")
	s.Field("Amount")
}

// Only what came from a file is what the bank wrote.
func TestTheBankWroteOnlyWhatCameFromAFile(t *testing.T) {
	s := open(t, page.Example(), "/transactions?open=foods")
	s.WaitFor("the bank's text", has(s, "What the bank wrote", "GREENLEAF FOODS 0412"))
	f := examples()
	f.record = func(d *transactions.Details) {
		d.Source, d.ImportID, d.BankText = transactions.SourceManual, "", "Fruit for the party"
	}
	s = open(t, f, "/transactions?open=foods")
	s.WaitFor("the description", has(s, "Description", "Fruit for the party", "Added by hand"))
	if strings.Contains(s.Text(), "What the bank wrote") {
		t.Error("the bank is said to have written what a person typed")
	}
}

// A payment the assistant proposed says who agreed to it, when that is known.
func TestWhoAgreedToThePaymentOfTheAssistant(t *testing.T) {
	for name, says := range map[string]string{"Maya": "Added by the assistant after Maya agreed", "": "Added by the assistant"} {
		f := examples()
		f.record = func(d *transactions.Details) {
			d.Source, d.ImportID, d.AgreedBy = transactions.SourceAssistant, "", name
		}
		s := open(t, f, "/transactions?open=foods")
		s.WaitFor("where it came from", has(s, says))
		if name == "" && strings.Contains(s.Text(), "agreed") {
			t.Error("somebody is said to have agreed whom the kernel does not know")
		}
	}
}

func TestViewer(t *testing.T) {
	f := examples()
	f.page = func(p *transactions.Page) { p.CanEdit = false }
	f.record = func(d *transactions.Details) { d.CanEdit = false }
	s := open(t, f, "/transactions?open=foods")
	s.WaitFor("the transaction", has(s, "You spent $42.10"))
	for _, button := range s.QueryAll("button") {
		if name := strings.TrimSpace(button.Text()); slices.Contains([]string{"Edit", "Add transaction", "Choose category", "Use Groceries", "Select"}, name) {
			t.Errorf("a viewer is offered %q", name)
		}
	}
	for _, address := range []string{"/transactions?edit=foods", "/transactions?open=new", "/transactions?categorize=corner"} {
		s = open(t, f, address)
		s.WaitFor("the list", has(s, "Greenleaf Foods"))
		if len(s.QueryAll("form")) > 0 {
			t.Errorf("a viewer gets the form of %s", address)
		}
	}
}

// On a phone the search and the filters take one line, and the menu of the page has the ways to
// arrange it and to select.
func TestOnAPhone(t *testing.T) {
	window := observers.NewMocks()
	window.SetMediaQuery(ds.BelowMD, true)
	build := page.Page(page.Example())
	s := webuitest.New(t).Open(t, "/transactions", "/transactions", func(ctx context.Context, rc *router.Context) h.Node {
		return build(observers.WithMocks(ctx, window), rc)
	}, page.Copy)
	s.WaitFor("the list", has(s, "Corner Market"))
	if len(s.QueryAll("#order")) > 0 {
		t.Error("the menu of the ways to arrange the page stands beside the filters")
	}
	s.Find("searchbox", "Search transactions")
	s.User.Click(s.QueryAll("header button[aria-haspopup=menu]")[0])
	s.Press("menuitem", "Select")
	s.WaitFor("the boxes", func() bool { return len(s.QueryAll("[role=checkbox], input[type=checkbox]")) > 0 })
	s.User.Click(s.QueryAll("header button[aria-haspopup=menu]")[0])
	s.Press("menuitemradio", "By shop")
	s.WaitFor("the shops", has(s, "$11.50"))
}

// R7B-6-9: transaction filing buttons give each row a distinct accessible name naming its payee.
func TestFilingActionsHaveDistinctAccessibleNames(t *testing.T) {
	f := examples()
	f.page = func(p *transactions.Page) {
		for i := range p.Groups {
			for _, r := range p.Groups[i].Rows {
				if r.ID == "corner" {
					second := r
					second.ID = "cafe"
					second.Payee = "Blue Bottle Coffee"
					p.Groups[i].Rows = append(p.Groups[i].Rows, second)
					return
				}
			}
		}
	}
	s := open(t, f, "/transactions")
	s.WaitFor("both suggested rows", has(s, "Corner Market", "Blue Bottle Coffee"))
	seen := map[string]bool{}
	for _, el := range s.QueryAll("button") {
		if strings.TrimSpace(el.Text()) == "Use Groceries" {
			label, _ := el.Attr("aria-label")
			if label == "" {
				t.Errorf("Use Groceries button missing distinct aria-label")
			}
			seen[label] = true
		}
	}
	for _, want := range []string{"Use Groceries: Corner Market", "Use Groceries: Blue Bottle Coffee"} {
		if !seen[want] {
			t.Errorf("missing accessible name %q among %v", want, seen)
		}
	}
}

type failingPageAPI struct {
	transactions.API
	err error
}

func (f failingPageAPI) Page(context.Context, transactions.View) (transactions.Page, error) {
	return transactions.Page{}, f.err
}

func TestLoadFailureDoesNotSayZeroTransactionsMatch(t *testing.T) {
	s := open(t, failingPageAPI{API: page.Example(), err: errors.New("boom")}, "/transactions")
	s.WaitFor("error alert", has(s, "Try again"))
	if strings.Contains(s.Text(), "0 transactions match") {
		t.Fatalf("initial load failure must not claim 0 transactions match, got: %s", s.Text())
	}
}
