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

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/loans"
	"github.com/monstercameron/CashFlux/internal/money"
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
	mu     sync.Mutex
	change func(*loans.Page) error
	save   func(loans.Edit) error
	form   func(*loans.Form)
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
		"Add what is missing to see when your loans are paid off.":          {Case: loans.NoneEnd, Count: 2},
		"They cost no interest.":                                            {Case: loans.AllEnd, Count: 2, Known: 2},
		"Until then your 1 loan costs $12 in interest.":                     {Case: loans.AllEnd, Count: 1, Known: 1, Interest: kernel.Total{Amount: money.New(12_00, "USD")}},
		"That leaves out interest in CHF, ISK, which has no exchange rate.": {Case: loans.SomeEnd, Count: 3, Known: 2, Interest: kernel.Total{Missing: []string{"CHF", "ISK"}}},
	} {
		t.Run(want, func(t *testing.T) {
			says(t, open(t, changing(func(p *loans.Page) error { p.Answer = answer; return nil }), ""), want)
		})
	}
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

func TestPictureOfAllLoans(t *testing.T) {
	s := open(t, page.Example(), "&member=maya")
	says(t, s, "Family loan is gone first, in April 2029", "$5,600 to go", "$1,520 interest", "May 2029")
	s.QueryAll(`[data-way="car"] button`)[0].Click()
	s.WaitFor("the address of the loan", at(s, "account=car&member=maya&view=loans"))
	s = open(t, page.Example(), "")
	says(t, s, "You owe about $84 more than this", "Never paid off", "1 more is in the list below.", "not drawn here, because their end cannot be worked out yet.")
}

func TestLoansThatAreGoneTogether(t *testing.T) {
	for want, count := range map[string]int{
		"Loan A and Loan B are gone first, in April 2029": 2,
		"The first ones are gone in April 2029":           3,
	} {
		t.Run(want, func(t *testing.T) {
			area := changing(func(p *loans.Page) error {
				p.Loans = nil
				for i := range 4 {
					row := loans.Row{AccountID: string(rune('A' + i)), Name: "Loan " + string(rune('A'+i)), State: loans.Ends, Interest: money.New(0, "USD"), Ends: p.Today.AddDate(4, 0, 0)}
					if i < count {
						row.Ends = time.Date(2029, time.April, 1+i, 0, 0, 0, 0, time.UTC)
					}
					p.Loans = append(p.Loans, row)
				}
				return nil
			})
			says(t, open(t, area, ""), want)
		})
	}
}

func TestPictureOfALoan(t *testing.T) {
	for query, want := range map[string]string{
		"&account=car":             "Interest takes $99.90 of your next payment",
		"&account=family":          "All of your next payment comes off the loan",
		"&account=store":           "At $45 a month there is always something left",
		"&account=store&extra=5":   "At $50 a month it is gone in",
		"&account=car&extra=100":   "Your next payment is $620, due Jan 1, 2027. $520.10 of it comes off the loan.",
		"&account=store&extra=1":   "No end to draw yet",
		"&account=house&extra=200": "As now",
	} {
		t.Run(query, func(t *testing.T) { says(t, open(t, page.Example(), query), want) })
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
	if href, _ := link.Attr("href"); href != "/accounts?amount=100.00&open=transfer&to=car" {
		t.Errorf("Pay extra leads to %q", href)
	}

	field := s.Field("Another amount ($)")
	field.Input("51.67")
	field.Change("51.67")
	s.WaitFor("the typed amount in the address", at(s, "account=car&extra=51.67&view=loans"))
	says(t, s, "With $51.67 more a month it is paid off in March 2029, 2 months sooner, and costs $126 less interest.", "+ $51.67")
	field = s.Field("Another amount ($)")
	field.Input("")
	s.WaitFor("nothing extra", at(s, "account=car&view=loans"))
	says(t, s, "See what paying a little more would save.")
}

func TestHalfEveryTwoWeeks(t *testing.T) {
	s := open(t, page.Example(), "&account=car")
	says(t, s, "Paying half, $310, every two weeks ends it 2 months sooner and saves $126. That is $620 more a year.")
	s.Press("button", "Try")
	s.WaitFor("the amount in the address", at(s, "account=car&extra=51.67&view=loans"))
}

func TestWhatMoreDoesForOtherLoans(t *testing.T) {
	for query, want := range map[string]string{
		"&account=store&extra=5":        "With $5 more a month it is paid off in",
		"&account=store&extra=1":        "Even with $1 more a month it is never paid off.",
		"&account=family&extra=100":     "With $100 more a month it is paid off in July 2028, 9 months sooner. You pay",
		"&account=car&extra=1":          "With $1 more a month it is paid off in the same month, and costs $3 less interest.",
		"&account=car&extra=a%20little": "See what paying a little more would save.",
	} {
		t.Run(query, func(t *testing.T) { says(t, open(t, page.Example(), query), want) })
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
