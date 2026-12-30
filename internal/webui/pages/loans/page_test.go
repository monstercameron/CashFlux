// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package loans_test

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/testkit"
	"github.com/monstercameron/GoWebFrameWerks/web/observers"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/loans"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/language"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/loans"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// open shows the view at an address of the Debt page. The address of the moment stands below it.
func open(t *testing.T, area loans.API, query string) *webuitest.Screen {
	t.Helper()
	view := func(ctx context.Context, rc *router.Context) h.Node {
		return h.Div(h.H1(h.T("Debt")), page.View(ctx, rc, area),
			h.P(h.ID("address"), h.Text(func(t *rx.Track) string { return rc.Location(t).RawQuery })))
	}
	return webuitest.New(t).Open(t, "/debt", "/debt?view=loans"+query, view, page.Copy)
}

func has(s *webuitest.Screen, text string) func() bool {
	return func() bool { return strings.Contains(s.Text(), text) }
}

func says(t *testing.T, s *webuitest.Screen, texts ...string) {
	t.Helper()
	for _, text := range texts {
		s.WaitFor(text, has(s, text))
	}
}

// at compares the words of the address, in whatever order they stand.
func at(s *webuitest.Screen, query string) func() bool {
	return func() bool {
		now, err := url.ParseQuery(s.QueryAll("#address")[0].Text())
		return err == nil && now.Encode() == query
	}
}

// fake changes what the examples answer.
type fake struct {
	loans.API
	mu      sync.Mutex
	change  func(*loans.Page) error
	save    func(loans.Edit) error
	form    func(*loans.Form)
	preview func(loans.Terms) (loans.TermsPreview, error)
}

func (f *fake) PreviewTerms(ctx context.Context, terms loans.Terms) (loans.TermsPreview, error) {
	f.mu.Lock()
	fn := f.preview
	f.mu.Unlock()
	if fn != nil {
		return fn(terms)
	}
	return f.API.PreviewTerms(ctx, terms)
}

func (f *fake) Page(ctx context.Context, view loans.View) (loans.Page, error) {
	p, err := f.API.Page(ctx, view)
	f.mu.Lock()
	defer f.mu.Unlock()
	if err == nil && f.change != nil {
		err = f.change(&p)
	}
	return p, err
}

func (f *fake) Form(ctx context.Context, id string) (loans.Form, error) {
	form, err := f.API.Form(ctx, id)
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.form != nil {
		f.form(&form)
	}
	return form, err
}

func (f *fake) SetTerms(ctx context.Context, edit loans.Edit) (kernel.Receipt, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.save != nil {
		if err := f.save(edit); err != nil {
			return kernel.Receipt{}, err
		}
	}
	return f.API.SetTerms(ctx, edit)
}

func changing(change func(*loans.Page) error) loans.API {
	return &fake{API: page.Example(), change: change}
}

func TestAnswers(t *testing.T) {
	for query, want := range map[string]string{
		"&account=car":     "Car loan is paid off in May 2029. Until then it costs $1,520 in interest.",
		"&account=family":  "Family loan is paid off in April 2029. It costs no interest.",
		"&account=store":   "At $45 a month, Furniture store is never paid off. The interest alone is $49.83 a month.",
		"&account=aunt":    "Add the interest rate of Loan from an aunt to see when it is paid off.",
		"&account=course":  "Add what you pay each month for Evening course to see when it is paid off.",
		"&account=first":   "First car is paid off.",
		"&account=kitchen": "Kitchen is paid off, with $50 in your favor.",
		"&account=old":     "The balance of Loan from before the move cannot be worked out, so there is no date.",
		"&member=maya":     "Your last loan is paid off in August 2043. Until then your 4 loans cost $89,630 in interest.",
		"&member=robin":    "Your loans are paid off.",
		"&member=jonas":    "Car loan is paid off in May 2029.",
		"":                 "of your 11 loans are paid off by",
	} {
		t.Run(query, func(t *testing.T) { says(t, open(t, page.Example(), query), want) })
	}
}

func TestAnswersTheExamplesDoNotHave(t *testing.T) {
	for want, answer := range map[string]loans.Answer{
		"Add what is missing to see when your loans are paid off.":                    {Case: loans.NoneEnd, Count: 2},
		"They cost no interest.":                                                      {Case: loans.AllEnd, Count: 2, Known: 2},
		"Until then your 1 loan costs $12 in interest.":                               {Case: loans.AllEnd, Count: 1, Known: 1, Interest: kernel.Total{Amount: money.New(12_00, "USD")}},
		"That leaves out interest in CHF and ISK, because there is no exchange rate.": {Case: loans.SomeEnd, Count: 3, Known: 2, Interest: kernel.Total{Missing: []string{"CHF", "ISK"}}},
	} {
		t.Run(want, func(t *testing.T) {
			says(t, open(t, changing(func(p *loans.Page) error { p.Answer = answer; return nil }), ""), want)
		})
	}
}

// A rate that is saved and begins later is said with the answer, in the details and in the form.
func TestARateThatBeginsLater(t *testing.T) {
	july := time.Date(2027, 7, 1, 0, 0, 0, 0, time.UTC)
	rate, err := money.Percent(6.5)
	if err != nil {
		t.Fatal(err)
	}
	next := &loans.NextRate{Rate: rate, From: july}
	area := &fake{API: page.Example(), form: func(f *loans.Form) { f.Next = next },
		change: func(p *loans.Page) error {
			p.Answer.Next = next
			if p.Loan != nil {
				p.Loan.Facts.Next = next
			}
			return nil
		}}
	says(t, open(t, area, "&account=car"), "Car loan is paid off in May 2029.", "Starting Jul 1, 2027, the rate is 6.5%.")
	says(t, open(t, area, "&account=car&details=car"), "New rate", "6.5%, starting Jul 1, 2027")
	says(t, open(t, area, "&account=car&edit=car"), "Saved already: starting Jul 1, 2027, the rate is 6.5%.")

	never := changing(func(p *loans.Page) error {
		p.Answer = loans.Answer{Case: loans.NeverEnds, Loan: "Home", Payment: money.New(1000_00, "USD"), MonthInterest: money.New(1078_00, "USD"), Short: july.AddDate(0, 0, 9),
			Next: &loans.NextRate{Rate: rate, From: july, Payment: new(money.New(1100_00, "USD"))}}
		return nil
	})
	says(t, open(t, never, ""), "At $1,000 a month, Home is never paid off. Starting July 2027, the interest alone is $1,078 a month.",
		"Starting Jul 1, 2027, the rate is 6.5% and the payment $1,100.")
}

func TestConcernsAboutOneLoan(t *testing.T) {
	for query, want := range map[string][3]string{
		"&account=student": {"Student loan ends in January 2033, with about", "button", "See details"},
		"&account=house":   {"Mortgage seems to end 6 years early. If the $1,480 includes taxes or insurance, enter how much.", "button", "Check payment"},
		"&account=tools":   {"Payments on Workshop tools took off their interest too, about $84", "link", "Update balance"},
	} {
		t.Run(query, func(t *testing.T) {
			s := open(t, page.Example(), query)
			says(t, s, want[0])
			s.Find(want[1], want[2])
		})
	}
}

func TestListOpensALoanAndBack(t *testing.T) {
	s := open(t, page.Example(), "&member=maya")
	says(t, s, "You still owe", "$266,430.00", "Paid off in April 2029", "No interest", "$81,107 interest to go")
	s.Press("link", "Car loan")
	s.WaitFor("the address of the loan", at(s, "account=car&member=maya&view=loans"))
	says(t, s, "Until then it costs $1,520 in interest.")
	s.Press("button", "All loans")
	says(t, s, "Until then your 4 loans cost")
	s.WaitFor("the address of the list", at(s, "member=maya&view=loans"))
}

func TestLoansFocusOnOpenAndAllLoans(t *testing.T) {
	s := open(t, page.Example(), "")
	says(t, s, "You still owe")
	focusedText := func() string {
		id := s.FocusedID()
		if id == "" {
			return ""
		}
		if els := s.QueryAll("#" + id); len(els) > 0 {
			return els[0].Text()
		}
		return ""
	}
	s.Press("link", "Car loan")
	says(t, s, "Until then it costs $1,520 in interest.")
	s.WaitFor("opening a single loan focuses All loans", func() bool {
		return focusedText() == "All loans"
	})
	s.Press("button", "All loans")
	says(t, s, "You still owe")
	s.WaitFor("returning via All loans focuses the loan row", func() bool {
		return focusedText() == "Car loan"
	})
}

func TestPaidOffLoansAreFolded(t *testing.T) {
	s := open(t, page.Example(), "")
	s.Find("button", "Paid off 2")
	if strings.Contains(s.Text(), "First car") {
		t.Error("the loans that are paid off are in the way")
	}
	s.Press("button", "Paid off 2")
	says(t, s, "First car", "$50 in your favor")
}

func TestPayingMore(t *testing.T) {
	s := open(t, page.Example(), "&account=car")
	says(t, s, "See what paying a little more would save.")
	slider := s.Find("slider", "On top of $620")
	slider.Input("3") // the thumb is still down
	says(t, s, "With $100 more a month it is paid off in January 2029, 4 months sooner, and costs $225 less interest. You pay $720 a month instead of $620.")
	s.WaitFor("the address to wait for the thumb", at(s, "account=car&view=loans"))
	slider.Change("3")
	s.WaitFor("the amount in the address", at(s, "account=car&extra=100.00&view=loans"))
	says(t, s, "Interest by year, with $100 more a month", "$1,294.19", "$8,501.16 left at the end")
	link := s.Find("link", "Pay extra")
	if href, _ := link.Attr("href"); href != "/accounts?open=transfer&to=car&amount=100.00" {
		t.Errorf("Pay extra leads to %q", href)
	}

	field := s.Field("Another amount a month ($)")
	field.Input("51.67")
	field.Change("51.67")
	s.WaitFor("the typed amount in the address", at(s, "account=car&extra=51.67&view=loans"))
	says(t, s, "With $51.67 more a month it is paid off in March 2029, 2 months sooner, and costs $126 less interest.", "+ $51.67")
	field = s.Field("Another amount a month ($)")
	field.Input("0,125") // not $125
	field.Change("0,125")
	says(t, s, "Enter an amount such as 75 or 51.67.", "With $51.67 more a month")
	s.WaitFor("the amount before it", at(s, "account=car&extra=51.67&view=loans"))
	field.Input("")
	s.WaitFor("nothing extra", at(s, "account=car&view=loans"))
	s.WaitFor("an empty field", func() bool { return s.Field("Another amount a month ($)").Value() == "" })
	says(t, s, "See what paying a little more would save.")
}

func TestPayingMoreRefusesNegativeAmount(t *testing.T) {
	s := open(t, page.Example(), "&account=car&extra=51.67")
	says(t, s, "With $51.67 more a month")
	for _, bad := range []string{"-50", "99999999999999"} {
		field := s.Field("Another amount a month ($)")
		field.Input(bad)
		field.Change(bad)
		says(t, s, "Enter an amount such as 75 or 51.67.", "With $51.67 more a month")
		s.WaitFor("the invalid field", func() bool {
			invalid, _ := s.Field("Another amount a month ($)").Attr("aria-invalid")
			return invalid == "true"
		})
		s.WaitFor("the previous amount in the address", at(s, "account=car&extra=51.67&view=loans"))
	}
}

func TestYearsOpenToMonths(t *testing.T) {
	s := open(t, page.Example(), "&account=car")
	says(t, s, "$982.70", "$9,742.70 left at the end", "$520.10 off the loan", "$15,679.90 left", "Paid off in May 2029")
	if len(s.QueryAll(`[data-row="2029-05"]`)) > 0 {
		t.Error("the last year is open")
	}
	s.Press("button", "2029")
	s.WaitFor("the last payment", func() bool { return len(s.QueryAll(`[data-row="2029-05"]`)) == 1 })
	s.Press("button", "2027")
	s.WaitFor("the first year to fold", func() bool { return len(s.QueryAll(`[data-row="2027-01"]`)) == 0 })
}

func TestDetails(t *testing.T) {
	s := open(t, page.Example(), "&account=car")
	s.Press("button", "Details")
	s.WaitFor("the address of the sheet", at(s, "account=car&details=car&view=loans"))
	says(t, s, "Interest per year7.4%", "You pay each month$620", "Payments left29", "Still to pay$17,719.67", "LenderRedwood Credit Union",
		"The last payment is $359.67, because that is all that is left by then.")
	s.Press("button", "Edit")
	s.WaitFor("the form in its place", at(s, "account=car&edit=car&view=loans"))
	says(t, open(t, page.Example(), "&account=roof&details=roof"), "6.875%", "$390.17, worked out from the term", "Its term endsFebruary 2029",
		"The last payment is $390.06, because the payments before it are rounded.")
}

func TestChangeDetails(t *testing.T) {
	s := open(t, page.Example(), "&account=course")
	s.Press("link", "Add details")
	s.Fill("Payment day", "40")
	s.Press("button", "Save details")
	s.WaitFor("the refused day", func() bool { return len(s.QueryAll(`[aria-invalid="true"]`)) == 1 })
	s.Fill("Payment day", "5")
	s.Fill("What you pay each month", "92")
	s.Press("button", "Save details")
	says(t, s, "Evening course is paid off in September 2028.", "of your next payment")
	s.WaitFor("the drawer to close", at(s, "account=course&view=loans"))
}

func TestSomebodyElseChangedIt(t *testing.T) {
	changed := false
	area := &fake{API: page.Example()}
	area.save = func(loans.Edit) error {
		if !changed {
			changed = true
			return kernel.ErrConflict
		}
		return nil
	}
	area.form = func(form *loans.Form) {
		if changed {
			form.Payment = new(money.New(700_00, "USD"))
		}
	}
	s := open(t, area, "&account=car&edit=car")
	s.Fill("What you pay each month", "650")
	s.Press("button", "Save details")
	s.Press("button", "Use mine") // that saves it too
	says(t, s, "On top of $650")
}

func TestViewersOnlyLook(t *testing.T) {
	area := changing(func(p *loans.Page) error { p.CanEdit, p.CanPay = false, false; return nil })
	s := open(t, area, "&account=house&extra=100")
	says(t, s, "With $100 more a month")
	for _, name := range []string{"Edit", "Pay extra", "Check payment"} {
		if strings.Contains(s.Text(), name) {
			t.Errorf("a viewer is offered %q", name)
		}
	}
	form := &fake{API: page.Example(), form: func(f *loans.Form) { f.CanEdit = false }}
	s = open(t, form, "&account=house&edit=house")
	s.WaitFor("the refusal", func() bool { return len(s.QueryAll(`[role="dialog"]`)) == 1 })
	if len(s.QueryAll("form")) != 0 {
		t.Error("a viewer can fill in the form")
	}
}

func TestNoLoans(t *testing.T) {
	s := open(t, page.Example(), "&member=sam")
	says(t, s, "Sam has no loans")
	s.Press("button", "Show everyone")
	says(t, s, "You still owe")
	s = open(t, changing(func(p *loans.Page) error { *p = loans.Page{CanEdit: true}; return nil }), "")
	says(t, s, "No loans yet")
	s.Find("link", "Add account")
}

func TestSharedOnlyEmptyLoans(t *testing.T) {
	area := changing(func(p *loans.Page) error {
		*p = loans.Page{CanEdit: true, SharedOnly: true}
		return nil
	})
	s := open(t, area, "&member=none")
	says(t, s, "No shared loans")
	if strings.Contains(s.Text(), "No loans yet") {
		t.Errorf("shared-only empty view must not show household-empty title: %s", s.Text())
	}
	s.Find("button", "Show everyone")

	es, err := language.Read("es")
	if err != nil {
		t.Fatal(err)
	}
	bundle := i18n.NewBundle("es")
	bundle.AddCatalog("es", i18n.Catalog{Messages: es.Messages})
	esCtx := i18n.WithLocale(i18n.WithBundle(t.Context(), bundle), "es")
	if got := i18n.T(esCtx, "web.loans.empty.shared"); got != "No hay préstamos compartidos" {
		t.Errorf("es web.loans.empty.shared = %q", got)
	}
}

func TestInterestByYearNegativePrincipalAndBiweeklyRowIDs(t *testing.T) {
	usd := func(c int64) money.Money { return money.New(c, "USD") }
	apr3 := time.Date(2026, time.April, 3, 0, 0, 0, 0, time.UTC)
	apr17 := time.Date(2026, time.April, 17, 0, 0, 0, 0, time.UTC)
	owed := usd(19700_00)
	area := changing(func(p *loans.Page) error {
		row := loans.Row{AccountID: "missed", Name: "Missed Loan", State: loans.Ends, Owed: &owed, Ends: apr17}
		*p = loans.Page{
			Today:  time.Date(2026, time.April, 1, 0, 0, 0, 0, time.UTC),
			Loans:  []loans.Row{row},
			Answer: loans.Answer{Case: loans.Ends, Loan: "Missed Loan", Last: apr17, Interest: kernel.Total{Amount: usd(394_00)}},
			Loan: &loans.Loan{
				Row:   row,
				Stops: []loans.Stop{{Extra: usd(0), Pays: usd(300_00), Effect: loans.EndsNow, Ends: apr17, Interest: usd(394_00)}},
				Years: []loans.Year{{
					Year: 2026, Interest: usd(394_00), Left: usd(0),
					Months: []loans.Month{
						{Day: apr3, Payment: usd(300_00), Interest: usd(394_00), Principal: usd(-94_00), Left: usd(19794_00)},
						{Day: apr17, Payment: usd(300_00), Interest: usd(0), Principal: usd(300_00), Left: usd(0)},
					},
				}},
			},
		}
		return nil
	})
	s := open(t, area, "&account=missed")
	says(t, s, "$94 added to the loan", "Apr 3", "Apr 17")
	if strings.Contains(s.Text(), "-$94 off the loan") {
		t.Errorf("must not say '-$94 off the loan': %s", s.Text())
	}
	seen := map[string]bool{}
	for _, row := range s.QueryAll("li[data-row]") {
		id, _ := row.Attr("data-row")
		if seen[id] {
			t.Errorf("duplicate data-row ID %q", id)
		}
		seen[id] = true
	}
	if !seen["2026-04-03"] || !seen["2026-04-17"] {
		t.Errorf("missing biweekly row IDs 2026-04-03 and 2026-04-17; got %v", seen)
	}

	es, err := language.Read("es")
	if err != nil {
		t.Fatal(err)
	}
	bundle := i18n.NewBundle("es")
	bundle.AddCatalog("es", i18n.Catalog{Messages: es.Messages})
	esCtx := i18n.WithLocale(i18n.WithBundle(t.Context(), bundle), "es")
	if got := i18n.T(esCtx, "web.loans.month.added", i18n.Str("amount", "$94")); got != "$94 añadidos al préstamo" {
		t.Errorf("es web.loans.month.added = %q", got)
	}
	if got := i18n.T(esCtx, "web.loans.month.none"); got != "Nada menos del préstamo" {
		t.Errorf("es web.loans.month.none = %q", got)
	}

	apr15 := time.Date(2026, time.April, 15, 0, 0, 0, 0, time.UTC)
	sameDay := changing(func(p *loans.Page) error {
		row := loans.Row{AccountID: "sameday", Name: "Same Day Loan", State: loans.Ends, Owed: &owed, Ends: apr15}
		*p = loans.Page{
			Today:  time.Date(2026, time.April, 1, 0, 0, 0, 0, time.UTC),
			Loans:  []loans.Row{row},
			Answer: loans.Answer{Case: loans.Ends, Loan: "Same Day Loan", Last: apr15, Interest: kernel.Total{Amount: usd(50_00)}},
			Loan: &loans.Loan{
				Row:   row,
				Stops: []loans.Stop{{Extra: usd(0), Pays: usd(500_00), Effect: loans.EndsNow, Ends: apr15, Interest: usd(50_00)}},
				Years: []loans.Year{{
					Year: 2026, Interest: usd(50_00), Left: usd(9550_00),
					Months: []loans.Month{
						{Day: apr15, Payment: usd(250_00), Interest: usd(50_00), Principal: usd(200_00), Left: usd(9800_00)},
						{Day: apr15, Payment: usd(250_00), Interest: usd(0), Principal: usd(250_00), Left: usd(9550_00)},
					},
				}},
			},
		}
		return nil
	})
	ss := open(t, sameDay, "&account=sameday")
	says(t, ss, "Apr 15")
	sameRows := ss.QueryAll("li[data-row]")
	if len(sameRows) != 2 {
		t.Fatalf("expected 2 same-day rows in loans, got %d", len(sameRows))
	}
	sid0, _ := sameRows[0].Attr("data-row")
	sid1, _ := sameRows[1].Attr("data-row")
	if sid0 != "2026-04-15" || sid1 != "2026-04-15#2" {
		t.Errorf("loans same-day row IDs = (%q, %q), want (2026-04-15, 2026-04-15#2)", sid0, sid1)
	}
}

func TestLoanThatIsGone(t *testing.T) {
	s := open(t, page.Example(), "&account=nothing")
	says(t, s, "This no longer exists")
	s.Press("button", "Close")
	says(t, s, "You still owe")
}

func TestFailedThenAgain(t *testing.T) {
	area := &fake{API: page.Example(), change: func(*loans.Page) error { return errors.New("the disk is full") }}
	s := open(t, area, "")
	s.Find("button", "Try again")
	area.mu.Lock()
	area.change = nil
	area.mu.Unlock()
	s.Press("button", "Try again")
	says(t, s, "You still owe")
}

// The Debt page draws its own drawer for ?open=.
func TestOneDrawerAtATime(t *testing.T) {
	s := open(t, page.Example(), "&account=car&edit=car&open=car")
	says(t, s, "Car loan is paid off")
	if len(s.QueryAll(`[role="dialog"]`)) != 0 {
		t.Error("the form is open over the drawer of the Debt page")
	}
}

func TestLiftedOpening(t *testing.T) {
	openLifted := func(area loans.API, query string) *webuitest.Screen {
		window := observers.NewMocks()
		window.SetMediaQuery("(min-width: "+ds.Value("--fw-bp-split")+")", true)
		view := func(ctx context.Context, rc *router.Context) h.Node {
			lifted := rx.New[*design.Opening](nil)
			return design.Page(observers.WithMocks(ctx, window), design.PageOpts{
				Title:   kit.Lit("Debt"),
				Scope:   func(context.Context) h.Node { return h.Span(h.T("Everyone")) },
				Opening: lifted.Get,
				Body:    func(ctx context.Context) h.Node { return page.ViewWith(ctx, rc, area, lifted.Set) },
			})
		}
		return webuitest.New(t).Open(t, "/debt", "/debt?view=loans"+query, view, page.Copy)
	}
	s := openLifted(page.Example(), "&account=student")
	says(t, s, "Student loan ends in January 2033, with about")
	if len(s.QueryAll(`header[data-opening-head="true"]`)) != 1 {
		t.Fatal("expected desktop unified header")
	}
	if len(s.QueryAll("header [data-lead] [data-answer]")) != 1 || len(s.QueryAll("[data-answer]")) != 1 {
		t.Fatalf("header answers=%d total=%d, want 1/1", len(s.QueryAll("header [data-lead] [data-answer]")), len(s.QueryAll("[data-answer]")))
	}
	if len(s.QueryAll("header [data-subrow] [data-links] button")) < 2 {
		t.Error("expected single-loan opening links in desktop sub-row")
	}
	if len(s.QueryAll("header ul")) != 0 || len(s.QueryAll("[data-page] ul li [data-tone]")) == 0 {
		t.Error("attention must render below the header, not inside it")
	}
	s.Press("button", "All loans")
	says(t, s, "of your 11 loans are paid off by")
	if len(s.QueryAll("header [data-lead] [data-answer]")) != 1 || len(s.QueryAll("[data-answer]")) != 1 {
		t.Fatalf("after leaving loan: header answers=%d total=%d, want 1/1", len(s.QueryAll("header [data-lead] [data-answer]")), len(s.QueryAll("[data-answer]")))
	}

	empty := openLifted(changing(func(p *loans.Page) error { *p = loans.Page{CanEdit: true}; return nil }), "")
	says(t, empty, "No loans yet")
	if len(empty.QueryAll("[data-answer], header [data-lead]")) != 0 {
		t.Error("empty loans view must clear the lifted opening")
	}

	gone := openLifted(page.Example(), "&account=nothing")
	says(t, gone, "This no longer exists")
	if len(gone.QueryAll("[data-answer], header [data-lead]")) != 0 {
		t.Error("gone loan view must clear the lifted opening")
	}
}

func TestRateChangeQuestionAndPreview(t *testing.T) {
	// Without booked interest, changing the rate asks no question.
	noBooked := open(t, page.Example(), "&account=car&edit=car")
	noBooked.Fill("Interest per year", "7")
	if strings.Contains(noBooked.Text(), "Was the old rate wrong") {
		t.Fatal("rate-change question appeared when no interest is booked")
	}

	// With booked interest, changing the rate asks the question with no default, previews impact
	// before saving, and sends RateKind + RateFrom on Save.
	var saved loans.Edit
	area := &fake{
		API: page.Example(),
		form: func(f *loans.Form) {
			f.HasBookedInterest = true
			f.Today = time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
		},
		preview: func(terms loans.Terms) (loans.TermsPreview, error) {
			switch terms.RateKind {
			case loans.RateWasWrong:
				return loans.TermsPreview{Months: 11, OwedChange: money.New(2_817_41, "USD")}, nil
			case loans.RateChanged:
				return loans.TermsPreview{Months: 0, OwedChange: money.Zero("USD")}, nil
			default:
				return loans.TermsPreview{NeedsRateChoice: true, OwedChange: money.Zero("USD")}, nil
			}
		},
		save: func(edit loans.Edit) error {
			if edit.RateKind == loans.RateUnchosen {
				var p kernel.Problems
				p.Add("rateKind", loans.ProblemRateKind)
				return p.Err()
			}
			saved = edit
			return nil
		},
	}
	s := open(t, area, "&account=car&edit=car")
	if strings.Contains(s.Text(), "Was the old rate wrong") {
		t.Fatal("rate-change question appeared before the rate was changed")
	}

	s.Fill("Interest per year", "7")
	says(t, s, "Was the old rate wrong, or did the rate change?", "The old rate was wrong", "The rate changed")

	// Submitting without picking an option is refused.
	s.Press("button", "Save details")
	says(t, s, "Choose whether the old rate was wrong or the rate changed.")

	// Choosing "The old rate was wrong" shows how many months and how much owed changes.
	s.Press("radio", "The old rate was wrong")
	says(t, s, "11 recorded months change. What you owe rises by $2,817.41.")

	// Choosing "The rate changed" shows the first-day input defaulted to today and 0-month preview.
	s.Press("radio", "The rate changed")
	says(t, s, "First day of the new rate", "No recorded months change. What you owe stays the same.")
	if got := s.Field("First day of the new rate").Value(); got != "2026-12-20" {
		t.Fatalf("First day defaulted to %q, want 2026-12-20", got)
	}
	s.Fill("First day of the new rate", "2026-12-01")
	s.Press("button", "Save details")
	s.WaitFor("drawer closed", at(s, "account=car&view=loans"))
	if saved.RateKind != loans.RateChanged || !saved.RateFrom.Equal(time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("saved = %+v, want RateChanged from 2026-12-01", saved)
	}

	// Lowering the rate shows "drops by", and 0 owed change with changed months shows "stays the same".
	for _, tc := range []struct {
		name string
		prev loans.TermsPreview
		want string
	}{
		{"drops", loans.TermsPreview{Months: 1, OwedChange: money.New(-18_29, "USD")}, "1 recorded month changes. What you owe drops by $18.29."},
		{"same", loans.TermsPreview{Months: 2, OwedChange: money.Zero("USD")}, "2 recorded months change. What you owe stays the same."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := &fake{
				API:     page.Example(),
				form:    func(f *loans.Form) { f.HasBookedInterest = true },
				preview: func(loans.Terms) (loans.TermsPreview, error) { return tc.prev, nil },
			}
			scr := open(t, a, "&account=car&edit=car")
			scr.Fill("Interest per year", "6")
			scr.Press("radio", "The old rate was wrong")
			says(t, scr, tc.want)
		})
	}
}

// A loan that was paid while it was free of interest offers to say since when its new rate counts, and what that changes.
func TestALoanPaidAtZeroOffersTheDayOfItsRate(t *testing.T) {
	area := &fake{
		API:  page.Example(),
		form: func(f *loans.Form) { f.HasBookedInterest, f.PaidAtZero = false, true },
		preview: func(terms loans.Terms) (loans.TermsPreview, error) {
			if terms.RateKind != loans.RateChanged {
				return loans.TermsPreview{OwedChange: money.Zero("USD")}, nil
			}
			return loans.TermsPreview{Months: 1, OwedChange: money.New(40_00, "USD")}, nil
		},
	}
	s := open(t, area, "&account=car&edit=car")
	s.Fill("Interest per year", "6")
	says(t, s, "Was the old rate wrong, or did the rate change?", "No recorded months change. What you owe stays the same.")
	s.Press("radio", "The rate changed")
	says(t, s, "First day of the new rate", "1 recorded month changes. What you owe rises by $40.00.")
}

func TestEditDrawerOpensImmediatelyAsForm(t *testing.T) {
	s := open(t, page.Example(), "&account=car&edit=car")
	s.WaitFor("form drawer", has(s, "Save details"))
	if len(s.QueryAll("[data-drawer-hold]")) != 1 {
		t.Fatal("loan edit drawer opened as a deferred record drawer (missing [data-drawer-hold]); Space can hit Close and early keys are lost")
	}
}

func TestWrongBalanceRowActionNamesLoan(t *testing.T) {
	s := open(t, page.Example(), "")
	s.WaitFor("loans list", has(s, "Workshop tools"))
	link := s.Find("link", "Update balance for Workshop tools")
	if href, _ := link.Attr("href"); href != "/accounts?confirm=tools" {
		t.Fatalf("href = %q, want /accounts?confirm=tools", href)
	}
}

// The next payment is named with the taxes and insurance in it, also when nothing of it comes off the loan.
func TestTheNextPaymentHasItsTaxes(t *testing.T) {
	next := func(payment, interest, includes int64) loans.API {
		return changing(func(p *loans.Page) error {
			if p.Loan != nil && p.Loan.Next != nil {
				usd := func(minor int64) money.Money { return money.New(minor, "USD") }
				p.Loan.Next.Payment, p.Loan.Next.Interest, p.Loan.Next.Includes, p.Loan.Next.Principal = usd(payment), usd(interest), usd(includes), usd(payment-interest)
			}
			return nil
		})
	}
	says(t, open(t, next(1_300_00, 500_00, 200_00), "&account=car"), "Your next payment is $1,500, due", "$800 of it comes off the loan.")
	says(t, open(t, next(100_00, 500_00, 200_00), "&account=car"), "Your next payment is $300, due", "None of it comes off the loan.")
}

func TestTwoWeeksDoesNotClaimSavesZero(t *testing.T) {
	area := changing(func(p *loans.Page) error {
		if p.Loan != nil {
			p.Loan.TwoWeeks = &loans.TwoWeeks{
				Half:      money.New(25_00, "USD"),
				Extra:     money.New(4_17, "USD"),
				MoreAYear: money.New(50_00, "USD"),
				Sooner:    loans.Span{Months: 1},
				Saves:     money.New(21, "USD"), // rounds to $0 with design.Whole
			}
		}
		return nil
	})
	s := open(t, area, "&account=car")
	says(t, s, "Paying half, $25, every two weeks ends it 1 month sooner and saves $0.21.")
	if strings.Contains(s.Text(), "saves $0. ") {
		t.Errorf("two-weeks suggestion must not say 'saves $0': %s", s.Text())
	}
}

func TestLoanDetailsCapitalizesToday(t *testing.T) {
	area := changing(func(p *loans.Page) error {
		if p.Loan != nil {
			p.Loan.Checked = p.Today
		}
		return nil
	})
	s := open(t, area, "&account=car&details=car")
	says(t, s, "Last confirmedToday")
}

func TestLoanDetailsFollowsLiveLanguageSwitch(t *testing.T) {
	prevLang := design.Language()
	t.Cleanup(func() { design.SetLanguage(prevLang) })

	esTexts, err := language.Read("es")
	if err != nil {
		t.Fatal(err)
	}
	bundle := design.Bundle(page.Copy)
	bundle.AddCatalog("es", esTexts.Catalog())

	commits := design.NewCommits()
	started := rx.New(false)
	var capturedCtx context.Context
	rt := &design.Runtime{Commits: commits.Version()}
	window := observers.NewMocks()
	window.SetMediaQuery(ds.BelowMD, false)
	area := page.Example()

	mux := router.New()
	mux.Layout(func(ctx context.Context, _ *router.Context, outlet h.Node) h.Node {
		capturedCtx = ctx
		return h.Div(h.If(started.Get, func(ctx context.Context) h.Node { return outlet }), h.Div(h.ID("modal-root")))
	}, func(mux *router.Mux) {
		mux.Handle("/debt", func(ctx context.Context, rc *router.Context) h.Node {
			return page.View(observers.WithMocks(ctx, window), rc, area)
		})
	})

	design.SetLanguage("en")
	ui := app.New(mux,
		app.WithI18n(i18n.Config{DefaultLocale: "en", Supported: []string{"en", "es"}, Bundle: bundle}),
		app.WithSetup(func(ctx context.Context) context.Context { return design.Provide(ctx, rt) }),
	)
	env := testkit.New(t, testkit.WithApp(ui))
	env.SetReducedMotion(true)
	dom := env.HydrateSSR("/debt?view=loans&account=car&details=car")
	started.Set(true)

	waitFor := func(want string) string {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			dom.Flush()
			txt := webuitest.PlainText(dom.Text())
			if strings.Contains(txt, want) {
				return txt
			}
			time.Sleep(10 * time.Millisecond)
		}
		dom.Flush()
		return webuitest.PlainText(dom.Text())
	}

	if got := waitFor("Last confirmed"); !strings.Contains(got, "Interest per year") {
		t.Fatalf("expected English loan details before switch, got: %s", got)
	}

	switchTo := func(lang string) {
		design.SetLanguage(lang)
		i18n.SetLocale(capturedCtx, lang)
		commits.Version().Update(func(n uint64) uint64 { return n + 1 })
	}

	switchTo("es")
	if got := waitFor("Última confirmación"); !strings.Contains(got, "Interés al año") {
		t.Errorf("loan details stayed in English after live switch to es: %q", got)
	}
	switchTo("en")
	if got := waitFor("Last confirmed"); !strings.Contains(got, "Interest per year") {
		t.Errorf("loan details did not return to English after live switch to en: %q", got)
	}
}

func TestFutureStartingLoanNotPaidOff(t *testing.T) {
	zero := money.New(0, "USD")
	start := time.Date(2027, time.March, 1, 0, 0, 0, 0, time.UTC)
	row := loans.Row{AccountID: "future", Name: "Future car loan", State: loans.NotStarted, Owed: &zero}
	list := changing(func(p *loans.Page) error {
		*p = loans.Page{
			Today: time.Date(2026, time.December, 29, 0, 0, 0, 0, time.UTC),
			Loans: []loans.Row{row},
		}
		return nil
	})
	sl := open(t, list, "")
	says(t, sl, "Future car loan", "Not started yet")
	if strings.Contains(strings.ToLower(sl.Text()), "paid off") {
		t.Errorf("future-starting loan list must not say 'paid off': %s", sl.Text())
	}

	one := changing(func(p *loans.Page) error {
		*p = loans.Page{
			Today:  time.Date(2026, time.December, 29, 0, 0, 0, 0, time.UTC),
			Loans:  []loans.Row{row},
			Answer: loans.Answer{Case: loans.NotStarted, Loan: "Future car loan", Last: start},
			Loan:   &loans.Loan{Row: row},
		}
		return nil
	})
	so := open(t, one, "&account=future")
	says(t, so, "Future car loan starts in March 2027.")
	if strings.Contains(strings.ToLower(so.Text()), "paid off") {
		t.Errorf("future-starting loan answer must not say 'paid off': %s", so.Text())
	}

	es, err := language.Read("es")
	if err != nil {
		t.Fatal(err)
	}
	bundle := i18n.NewBundle("es")
	bundle.AddCatalog("es", i18n.Catalog{Messages: es.Messages})
	esCtx := i18n.WithLocale(i18n.WithBundle(t.Context(), bundle), "es")
	if got := i18n.T(esCtx, "web.loans.answer.notStarted", i18n.Str("loan", "Préstamo"), i18n.Str("month", "marzo de 2027")); got != "Préstamo empieza en marzo de 2027." {
		t.Errorf("es web.loans.answer.notStarted = %q", got)
	}
	if got := i18n.T(esCtx, "web.loans.row.notStarted"); got != "Todavía no ha empezado" {
		t.Errorf("es web.loans.row.notStarted = %q", got)
	}

	multi := changing(func(p *loans.Page) error {
		*p = loans.Page{
			Today:  time.Date(2026, time.December, 29, 0, 0, 0, 0, time.UTC),
			Loans:  []loans.Row{row, {AccountID: "future2", Name: "Later loan", State: loans.NotStarted, Owed: &zero}},
			Answer: loans.Answer{Case: loans.NotStarted, Last: start},
		}
		return nil
	})
	sm := open(t, multi, "")
	says(t, sm, "Your next loan starts in March 2027.")
	if got := i18n.T(esCtx, "web.loans.answer.allNotStarted", i18n.Str("month", "marzo de 2027")); got != "Tu próximo préstamo empieza en marzo de 2027." {
		t.Errorf("es web.loans.answer.allNotStarted = %q", got)
	}
	if got := i18n.T(esCtx, "web.loans.answer.allNotStarted.soon"); got != "Tus préstamos todavía no han empezado." {
		t.Errorf("es web.loans.answer.allNotStarted.soon = %q", got)
	}

	noDate := changing(func(p *loans.Page) error {
		*p = loans.Page{
			Today:  time.Date(2026, time.December, 29, 0, 0, 0, 0, time.UTC),
			Loans:  []loans.Row{row, {AccountID: "future2", Name: "Later loan", State: loans.NotStarted, Owed: &zero}},
			Answer: loans.Answer{Case: loans.NotStarted},
		}
		return nil
	})
	sn := open(t, noDate, "")
	says(t, sn, "Your loans have not started yet.")
}
