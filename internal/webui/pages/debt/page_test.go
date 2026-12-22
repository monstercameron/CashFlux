// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package debt_test

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/debt"
	"github.com/monstercameron/CashFlux/internal/money"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/debt"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// books answers with the examples, and keeps what the commands change in a kernel, so that Undo and
// the rights of a member are the real ones.
type books struct {
	debt.API
	app     *webuitest.App
	frame   func(*debt.Frame)
	change  func(*debt.Page)
	refuse  atomic.Bool
	queries atomic.Int32
}

func household(t *testing.T) *books {
	t.Helper()
	return &books{API: page.Example(), app: webuitest.New(t)}
}

func (b *books) canEdit() bool { return b.app.Kernel.Allows(kernel.EditRecords) }

func (b *books) Frame(ctx context.Context) (debt.Frame, error) {
	f, err := b.API.Frame(ctx)
	f.CanEdit = b.canEdit()
	if b.frame != nil {
		b.frame(&f)
	}
	return f, err
}

func (b *books) Page(ctx context.Context, view debt.View) (debt.Page, error) {
	b.queries.Add(1)
	saved, err := kernel.Query(ctx, b.app.Kernel, func(r kernel.Reader) (map[string]string, error) {
		out := map[string]string{}
		for _, name := range []string{"extra", "by", "in"} {
			value, _, err := kernel.Value(r, kernel.Values, name)
			if err != nil {
				return nil, err
			}
			out[name] = value
		}
		return out, nil
	})
	if err != nil {
		return debt.Page{}, err
	}
	now := page.Example()
	if saved["extra"] != "" {
		extra, err := money.ParseMinor(saved["extra"], 2)
		if err != nil {
			return debt.Page{}, err
		}
		if _, err := now.SetPlan(ctx, debt.PlanEdit{Extra: money.New(extra, "USD"), By: debt.Order(saved["by"]), Stamp: "0"}); err != nil {
			return debt.Page{}, err
		}
	}
	if saved["in"] != "" {
		if _, err := now.SetInPlan(ctx, saved["in"], true); err != nil {
			return debt.Page{}, err
		}
	}
	p, err := now.Page(ctx, view)
	p.CanEdit = b.canEdit()
	if b.change != nil {
		b.change(&p)
	}
	return p, err
}

func (b *books) set(ctx context.Context, values map[string]string) (kernel.Receipt, error) {
	if b.refuse.Load() {
		return kernel.Receipt{}, kernel.ErrConflict
	}
	return b.app.Kernel.Do(ctx, kernel.Command{Name: "debt.set", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		for name, value := range values {
			if err := kernel.SetValue(tx, kernel.Values, name, value); err != nil {
				return err
			}
		}
		return nil
	}})
}

func (b *books) SetPlan(ctx context.Context, edit debt.PlanEdit) (kernel.Receipt, error) {
	return b.set(ctx, map[string]string{"extra": edit.Extra.Format(2), "by": string(edit.By)})
}

func (b *books) SetInPlan(ctx context.Context, accountID string, _ bool) (kernel.Receipt, error) {
	return b.set(ctx, map[string]string{"in": accountID})
}

func (b *books) open(t *testing.T, address string) *webuitest.Screen {
	t.Helper()
	return b.app.Open(t, "/debt", address, page.Page(b), page.Copy)
}

func says(t *testing.T, s *webuitest.Screen, texts ...string) {
	t.Helper()
	for _, text := range texts {
		s.WaitFor(text, func() bool { return strings.Contains(s.Text(), text) })
	}
}

const (
	savedAnswer = "Pay $290 on Sapphire Card by Jan 5, 2027, and the minimum on the others."
	savedResult = "With $200 extra a month you are done in April 2030, 4 years and 3 months sooner than with only the minimums, and pay $4,800.27 less interest."
	triedResult = "With $300 extra a month you are done in February 2030, 4 years and 5 months sooner than with only the minimums, and pay $5,285.04 less interest."
)

func TestThePlan(t *testing.T) {
	s := household(t).open(t, "/debt")
	says(t, s, savedAnswer, "At $1,555 a month, the 5 debts in your plan are paid off in April 2030.", savedResult,
		"April 2030, $5,701.91 interest", "April 2030, $5,820.46 interest", "$307.06 of the next $1,555 is interest.",
		"Pay $290 by Jan 5", "Done in December 2027", "24.99% a year", "No interest", "Pay $200 this month", "Mortgages start outside it", "No exchange rate for CHF")
	if s.Title() != "Debt" {
		t.Errorf("title %q", s.Title())
	}
	for name, want := range map[string]string{
		"Add rate": "/accounts?edit=travel", "Add exchange rate": "/settings?view=currencies", "Move money": "/accounts?open=transfer&to=checking",
		"Sapphire Card": "/accounts?open=sapphire",
	} {
		if href, _ := s.Find("link", name).Attr("href"); href != want {
			t.Errorf("%s goes to %q, want %q", name, href, want)
		}
	}
}

func TestAnswers(t *testing.T) {
	usd := func(minor int64) money.Money { return money.New(minor, "USD") }
	done := time.Date(2028, time.March, 15, 0, 0, 0, 0, time.UTC)
	car := debt.Next{AccountID: "car", Name: "Car loan", Amount: usd(620_00)}
	for name, c := range map[string]struct {
		answer debt.Answer
		want   string
	}{
		"last payment":   {debt.Answer{Case: debt.PayOff, Next: car, Monthly: usd(620_00), Done: done, Count: 1}, "Pay $620 on Car loan this month. That pays it off. At $620 a month, your 1 debt is paid off in March 2028."},
		"one":            {debt.Answer{Case: debt.One, Next: car, Monthly: usd(620_00), Done: done}, "At $620 a month it is paid off in March 2028."},
		"minimums":       {debt.Answer{Case: debt.Minimums, Monthly: usd(1_355_00), Done: done, Count: 5}, "Pay the minimum on each debt, $1,355 a month in all. Your 5 debts are paid off in March 2028."},
		"never":          {debt.Answer{Case: debt.Never, Monthly: usd(400_00), Needed: usd(451_20)}, "At $400 a month, your debts are never paid off. It takes more than $451.20 a month."},
		"never, one":     {debt.Answer{Case: debt.Never, Debt: "Car loan", Monthly: usd(40_00), Needed: usd(99_90)}, "At $40 a month, Car loan is never paid off."},
		"rate":           {debt.Answer{Case: debt.NeedsRate, Debt: "Car loan"}, "Add the interest rate of Car loan"},
		"minimum":        {debt.Answer{Case: debt.NeedsMinimum, Debt: "Car loan"}, "Add the minimum payment of Car loan"},
		"details":        {debt.Answer{Case: debt.NeedsDetails}, "Add what is missing to see when your debts are paid off."},
		"none planned":   {debt.Answer{Case: debt.NonePlanned, Owed: kernel.Total{Amount: usd(213_480_00)}}, "You owe $213,480, and none of it is in your plan."},
		"nothing":        {debt.Answer{Case: debt.Nothing}, "You owe nothing."},
		"unknown":        {debt.Answer{Case: debt.Unknown, Debt: "Car loan"}, "The balance of Car loan cannot be worked out, so there is no plan."},
		"growing, first": {debt.Answer{Case: debt.Nothing}, "Car loan grows: its minimum is $90, and the interest is $99.90 a month."},
	} {
		t.Run(name, func(t *testing.T) {
			b := household(t)
			b.change = func(p *debt.Page) {
				p.Answer, p.Plan = c.answer, nil
				p.Planned, p.Outside = debt.Group{}, debt.Group{}
				p.Concerns = []debt.Concern{{Kind: debt.Grows, AccountID: "car", Debt: "Car loan", Minimum: usd(90_00), Interest: usd(99_90)}}
			}
			says(t, b.open(t, "/debt"), c.want)
		})
	}
}

func TestEffects(t *testing.T) {
	usd := func(minor int64) money.Money { return money.New(minor, "USD") }
	done := time.Date(2028, time.March, 15, 0, 0, 0, 0, time.UTC)
	year := debt.Span{Years: 1}
	for want, stop := range map[string]debt.Stop{
		"Without anything extra you are done in March 2028. When a debt is gone": {Extra: usd(0), Effect: debt.Sooner, Done: done, By: year, Saves: usd(5_00)},
		"That alone saves 1 year and $5 in interest.":                            {Extra: usd(0), Effect: debt.Sooner, Done: done, By: year, Saves: usd(5_00)},
		"See what a little more each month would save.":                          {Extra: usd(0), Effect: debt.Same, Done: done, Saves: usd(0)},
		"With only the minimums your debts are never paid off.":                  {Extra: usd(0), Effect: debt.Still, Saves: usd(0)},
		"done in March 2028, 1 month sooner than with only the minimums.":        {Extra: usd(50_00), Effect: debt.Sooner, Done: done, By: debt.Span{Months: 1}, Saves: usd(0)},
		"in the same month as with only the minimums, and pay $5 less interest.": {Extra: usd(50_00), Effect: debt.Cheaper, Done: done, Saves: usd(5_00)},
		"With $50 extra a month nothing changes.":                                {Extra: usd(50_00), Effect: debt.Same, Done: done, Saves: usd(0)},
		"With only the minimums you never are.":                                  {Extra: usd(50_00), Effect: debt.Ends, Done: done, Saves: usd(0)},
		"Even with $50 extra a month your debts are never paid off.":             {Extra: usd(50_00), Effect: debt.Still, Saves: usd(0)},
	} {
		t.Run(want, func(t *testing.T) {
			b := household(t)
			b.change = func(p *debt.Page) {
				p.Plan.Chosen = stop
				p.Plan.Orders[1] = debt.OrderResult{By: debt.ByBalance}
			}
			says(t, b.open(t, "/debt"), want, "Never paid off")
		})
	}
}

func TestTryAndKeep(t *testing.T) {
	b := household(t)
	s := b.open(t, "/debt")
	says(t, s, savedResult)
	asked := b.queries.Load()
	slider := s.Find("slider", "Extra a month, on top of $1,355")
	slider.Input("7") // the thumb is still down
	says(t, s, triedResult, "Pay in this order")
	if now := b.queries.Load(); now != asked {
		t.Errorf("moving the thumb asked %d times", now-asked)
	}
	slider.Change("7")
	says(t, s, "In this order, with $300 extra", triedResult, savedAnswer, "Pay $390 by Jan 5")
	s.User.Click(s.QueryAll(`input[value="balance"]`)[0]) // its name holds what it leads to
	says(t, s, "Pay $244 by Jan 12", "Pay $171 by Jan 5")
	s.Press("button", "Keep this plan")
	says(t, s, "Plan saved", "Pay in this order", "At $1,655 a month")
	s.Press("button", "Undo")
	says(t, s, savedAnswer, savedResult)
}

func TestAnotherAmount(t *testing.T) {
	s := household(t).open(t, "/debt?extra=300")
	says(t, s, triedResult)
	fill := func(text string) {
		s.Fill("Another amount", text)
		s.Field("Another amount").Change(text)
	}
	fill("51.67")
	says(t, s, "With $51.67 extra a month")
	fill("-20")
	s.WaitFor("the amount before it", func() bool { return strings.Contains(s.Field("Another amount").Value(), "51.67") })
	s.Press("button", "Back to your plan")
	says(t, s, savedResult, "Pay in this order")
}

func TestSomebodyElseChangedIt(t *testing.T) {
	b := household(t)
	s := b.open(t, "/debt?extra=300&by=balance")
	b.refuse.Store(true)
	s.Press("button", "Keep this plan")
	s.WaitFor("the explanation", func() bool { return len(s.QueryAll(`[role="alert"]`)) > 0 })
	says(t, s, "In this order, with $300 extra")
}

func TestPutTheMortgageIn(t *testing.T) {
	s := household(t).open(t, "/debt")
	s.Press("button", "Add to plan")
	says(t, s, "Mortgage is in your plan", "the 6 debts in your plan")
	s.Press("button", "Undo")
	says(t, s, "the 5 debts in your plan")
}

func TestEmpty(t *testing.T) {
	b := household(t)
	b.frame = func(f *debt.Frame) { *f = debt.Frame{CanEdit: f.CanEdit} }
	s := b.open(t, "/debt")
	says(t, s, "No debts")
	if href, _ := s.Find("link", "Add account").Attr("href"); href != "/accounts?open=new" {
		t.Errorf("the button goes to %q", href)
	}
}

func TestViewersOnlyLook(t *testing.T) {
	b := household(t)
	b.app.Identity.Become(domain.RoleViewer)
	s := b.open(t, "/debt?extra=300")
	says(t, s, "You can look at this page, but not change it.", triedResult, "Back to your plan")
	for _, name := range []string{"Pay", "Keep this plan", "Add to plan", "Add rate", "More"} {
		for _, control := range s.QueryAll("button, a") {
			if control.Text() == name {
				t.Errorf("a viewer is offered %q", name)
			}
		}
	}
}
