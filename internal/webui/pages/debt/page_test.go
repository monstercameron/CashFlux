// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package debt_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/testkit"
	"github.com/monstercameron/GoWebFrameWerks/web/observers"

	"github.com/monstercameron/GoWebFrameWidgets/ds"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/debt"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/debt"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

func says(t *testing.T, s *webuitest.Screen, texts ...string) {
	t.Helper()
	for _, text := range texts {
		s.WaitFor(text, func() bool { return strings.Contains(s.Text(), text) })
	}
}

const (
	savedAnswer = "The 5 debts in your plan are paid off in April 2030."
	savedResult = "With $200 extra a month you are done in April 2030: 7 months sooner, with $1,834 less interest."
	triedResult = "With $300 extra a month you are done in February 2030: 9 months sooner, with $2,319 less interest."
)

func TestThePlan(t *testing.T) {
	s := household(t).open(t, "/debt")
	says(t, s, savedAnswer, "Next, pay $290 on Sapphire Card by Jan 5, 2027, and the minimum on the others.", "Keep paying $1,555 a month.", savedResult,
		"Everyday Card is gone first, in November 2027", "April 2030, $5,702 interest", "April 2030, $5,820 interest", "$307 of the next $1,555 is interest.",
		"Pay $290 by Jan 5", "Done in December 2027", "24.99% a year", "No interest", "Pay $200 this month", "Mortgages start outside the plan", "No exchange rate for CHF")
	if s.Title() != "Debt" {
		t.Errorf("title %q", s.Title())
	}
	if n := len(s.QueryAll("[data-showpiece]")); n != 1 {
		t.Errorf("%d pictures, want one", n)
	}
	for name, want := range map[string]string{
		"Add rate for Travel Card":                  "/accounts?edit=travel",
		"Add exchange rate for Loan in Switzerland": "/settings?view=currencies",
		"Move money for Joint checking":             "/accounts?open=transfer&to=checking&amount=64.10",
		"Sapphire Card":                             "/debt?open=sapphire",
	} {
		if href, _ := s.Find("link", name).Attr("href"); href != want {
			t.Errorf("%s goes to %q, want %q", name, href, want)
		}
	}
}

func TestAnswers(t *testing.T) {
	done := time.Date(2028, time.March, 15, 0, 0, 0, 0, time.UTC)
	ends := debt.End{Ends: true, Done: done.AddDate(2, 0, 0)}
	car := debt.Next{AccountID: "car", Name: "Car loan", Amount: usd(620_00)}
	for name, c := range map[string]struct {
		answer debt.Answer
		want   string
	}{
		"last payment":    {debt.Answer{Case: debt.PayOff, Next: car, Monthly: usd(620_00), Done: done, Count: 1, MinimumsOnly: ends}, "Your debt is paid off in March 2028. Next, pay $620 on Car loan this month. That pays it off."},
		"one":             {debt.Answer{Case: debt.One, Next: car, Monthly: usd(620_00), Done: done, Count: 1, MinimumsOnly: ends}, "Car loan is paid off in March 2028. Next, pay $620 this month. Keep paying $620 a month."},
		"one, never":      {debt.Answer{Case: debt.One, Next: car, Monthly: usd(620_00), Done: done, Count: 1}, "Keep paying $620 a month. With only the minimum it is never paid off."},
		"minimums":        {debt.Answer{Case: debt.Minimums, Monthly: usd(1_355_00), Done: done, MinimumsOnly: ends, Count: 5}, "Your 5 debts are paid off in March 2028. Keep paying $1,355 a month. When a debt is gone, its payment goes to the next one."},
		"minimums, never": {debt.Answer{Case: debt.Minimums, Monthly: usd(1_640_00), Done: done, Count: 4, Others: true}, "its payment goes to the next one. With only the minimums they are never paid off."},
		"never":           {debt.Answer{Case: debt.Never, Monthly: usd(400_00), Needed: usd(451_20)}, "At $400 a month, your debts are never paid off. It takes more than $451.20 a month."},
		"never, one":      {debt.Answer{Case: debt.Never, Debt: "Car loan", Monthly: usd(40_00), Needed: usd(99_90)}, "At $40 a month, Car loan is never paid off."},
		"rate":            {debt.Answer{Case: debt.NeedsRate, Debt: "Car loan"}, "Add the interest rate of Car loan"},
		"minimum":         {debt.Answer{Case: debt.NeedsMinimum, Debt: "Car loan"}, "Add the minimum payment of Car loan"},
		"details":         {debt.Answer{Case: debt.NeedsDetails}, "Add what is missing to see when your debts are paid off."},
		"none planned":    {debt.Answer{Case: debt.NonePlanned, Owed: kernel.Total{Amount: usd(213_480_00)}}, "You owe $213,480, and none of it is in your plan."},
		"nothing":         {debt.Answer{Case: debt.Nothing}, "You owe nothing."},
		"unknown":         {debt.Answer{Case: debt.Unknown, Debt: "Car loan"}, "The balance of Car loan cannot be worked out, so there is no plan."},
		"growing, first":  {debt.Answer{Case: debt.Nothing}, "Car loan grows: its minimum is $90, and the interest is $99.90 a month."},
	} {
		t.Run(name, func(t *testing.T) {
			b := household(t)
			b.change = func(p *debt.Page) {
				p.Answer, p.Plan = c.answer, nil
				p.Planned, p.Outside = debt.Group{}, debt.Group{}
				p.Concerns = []debt.Concern{
					{Kind: debt.Grows, AccountID: "car", Debt: "Car loan", Minimum: usd(90_00), Interest: usd(99_90)},
				}
			}
			says(t, b.open(t, "/debt"), c.want)
		})
	}
}

func TestABalanceThatIsTooLow(t *testing.T) {
	b := household(t)
	b.change = func(p *debt.Page) {
		amount := money.New(165_51, "USD")
		for i := range p.Planned.Rows {
			if p.Planned.Rows[i].AccountID == "car" {
				p.Planned.Rows[i].WrongBalance = &amount
			}
		}
		// Simulate the 3-concern cap dropping this row's WrongBalance from p.Concerns.
		p.Concerns = []debt.Concern{
			{Kind: debt.Grows, AccountID: "other1", Debt: "Other 1"},
			{Kind: debt.Grows, AccountID: "other2", Debt: "Other 2"},
			{Kind: debt.Grows, AccountID: "other3", Debt: "Other 3"},
		}
	}
	s := b.open(t, "/debt")
	says(t, s, "You owe about $166 more than this")
	if href, _ := s.Find("link", "Update balance for Car loan").Attr("href"); href != "/accounts?confirm=car" {
		t.Errorf("the button goes to %q", href)
	}
}

func TestADebtThatGetsMoreLater(t *testing.T) {
	from := time.Date(2031, time.February, 15, 0, 0, 0, 0, time.UTC)
	for want, of := range map[string][]string{
		"Gets more from February 2031, when Car loan is gone":               {"Car loan"},
		"Gets more from February 2031, when Car loan and Old loan are gone": {"Car loan", "Old loan"},
		"Gets more from February 2031, when 3 other debts are gone":         {"Car loan", "Old loan", "Boat"},
	} {
		t.Run(want, func(t *testing.T) {
			b := household(t)
			b.change = func(p *debt.Page) {
				row := &p.Planned.Rows[1]
				row.More = &debt.Handover{From: from, Of: of}
				p.Concerns = []debt.Concern{{Kind: debt.Grows, AccountID: row.AccountID, Debt: "Rewards", Minimum: usd(220_00), Interest: usd(250_26)}}
			}
			grows := "Rewards grows: its minimum is $220, and the interest is $250.26 a month."
			s := b.open(t, "/debt")
			says(t, s, grows, want)
			if strings.Contains(s.Text(), grows+" "+want) {
				t.Error("the line at the top would change while another amount is tried")
			}
		})
	}
}

func TestEffects(t *testing.T) {
	done := time.Date(2028, time.March, 15, 0, 0, 0, 0, time.UTC)
	month := debt.Span{Months: 1}
	for want, stop := range map[string]debt.Stop{
		"Without anything extra you are done in March 2028. Move the slider": {Extra: usd(0), Effect: debt.Ends, Done: done, Less: usd(0)},
		"Without anything extra your debts are never paid off.":              {Extra: usd(0), Effect: debt.Still, Less: usd(0)},
		"you are done in March 2028: 1 month sooner, with $5 less interest.": {Extra: usd(50_00), Effect: debt.Ends, Done: done, Sooner: month, Less: usd(5_00)},
		"you are done in March 2028: 1 month sooner.":                        {Extra: usd(50_00), Effect: debt.Sooner, Done: done, Sooner: month, Less: usd(0)},
		"you are done in the same month, with $5 less interest.":             {Extra: usd(50_00), Effect: debt.Cheaper, Done: done, Less: usd(5_00)},
		"With $50 extra a month nothing changes.":                            {Extra: usd(50_00), Effect: debt.Same, Done: done, Less: usd(0)},
		"you are done in March 2028. Without it you never are.":              {Extra: usd(50_00), Effect: debt.Ends, Done: done, Rescues: true, Less: usd(0)},
		"Even with $50 extra a month your debts are never paid off.":         {Extra: usd(50_00), Effect: debt.Still, Less: usd(0)},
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

func TestDebtsThatAreGoneTogether(t *testing.T) {
	at := func(month time.Month) time.Time { return time.Date(2031, month, 15, 0, 0, 0, 0, time.UTC) }
	for want, months := range map[string][]time.Month{
		"Debt A is gone first, in February 2031":             {time.February, time.March, time.March},
		"Debt A and Debt B are gone first, in February 2031": {time.February, time.February, time.March},
		"3 debts are gone first, in February 2031":           {time.February, time.February, time.February, time.March},
		"Debt A and Debt B are gone in February 2031":        {time.February, time.February},
		"Debt A is gone in February 2031":                    {time.February},
	} {
		t.Run(want, func(t *testing.T) {
			b := household(t)
			b.change = func(p *debt.Page) {
				road := debt.Road{Days: []time.Time{p.Today, at(time.February), at(time.March)}, Left: []money.Money{usd(900_00), usd(100_00), usd(0)}}
				for i, month := range months {
					left := []money.Money{usd(300_00), usd(0), usd(0)}
					if month == time.March {
						left[1] = usd(100_00)
					}
					name := string(rune('A' + i))
					road.Debts = append(road.Debts, debt.RoadDebt{AccountID: name, Name: "Debt " + name, Left: left, Done: at(month)})
				}
				p.Plan.Chosen.Road = road
			}
			says(t, b.open(t, "/debt"), want)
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
	says(t, s, "Plan saved", "Pay in this order", "Keep paying $1,655 a month.")
	s.Press("button", "Undo")
	says(t, s, savedAnswer, savedResult)
}

func TestAnotherAmount(t *testing.T) {
	s := household(t).open(t, "/debt?extra=300")
	says(t, s, triedResult)
	fill(s, "Another amount a month ($)", "51.67")
	says(t, s, "With $51.67 extra a month")
	field := s.Field("Another amount a month ($)")
	for _, wrong := range []string{"-20", "0,125"} {
		field.Input("40")
		field.Input(wrong)
		field.Change(wrong)
		s.WaitFor("invalid error stays visible on blur", func() bool {
			invalid, _ := s.Field("Another amount a month ($)").Attr("aria-invalid")
			return invalid == "true" && strings.Contains(s.Text(), "Enter an amount of zero or more")
		})
	}
	s.Press("button", "Back to your plan")
	says(t, s, savedResult, "Pay in this order")
	fill(s, "Another amount a month ($)", "75")
	says(t, s, "With $75 extra a month")
	s.Field("Another amount a month ($)").Input("")
	says(t, s, "Without anything extra you are done in")
	s.WaitFor("an empty field", func() bool { return s.Field("Another amount a month ($)").Value() == "" })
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
	s.Press("button", "Add to plan for Mortgage")
	says(t, s, "Mortgage is in your plan", "The 6 debts in your plan")
	s.Press("button", "Undo")
	says(t, s, "The 5 debts in your plan")
}

func TestEmpty(t *testing.T) {
	b := household(t)
	b.frame = func(f *debt.Frame) { *f = debt.Frame{CanEdit: f.CanEdit} }
	s := b.open(t, "/debt")
	says(t, s, "No debts")
	if href, _ := s.Find("link", "Add account").Attr("href"); href != "/accounts?open=new" {
		t.Errorf("the button goes to %q", href)
	}
	if s.Find("button", "Work out another debt") == nil {
		t.Error("empty Debt page should offer 'Work out another debt'")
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

// TestTabsKeepOpeningInsideActivePanel pins that Debt places its Plan/Loans/Cards tab strip
// directly below the classic header with each tab's opening answer and member filter inside the
// active tabpanel, so loading and switching tabs never shifts the tab strip.
func TestTabsKeepOpeningInsideActivePanel(t *testing.T) {
	b := household(t)
	b.change = func(p *debt.Page) {
		p.Concerns = []debt.Concern{{Kind: debt.Grows, AccountID: "car", Debt: "Car loan", Minimum: usd(90_00), Interest: usd(99_90)}}
	}
	window := observers.NewMocks()
	window.SetMediaQuery("(min-width: "+ds.Value("--fw-bp-split")+")", true)
	stub := func(label, text string) func(context.Context, *router.Context, func(*design.Opening)) h.Node {
		return func(ctx context.Context, _ *router.Context, onOpening func(*design.Opening)) h.Node {
			onOpening(&design.Opening{Answer: []design.Sentence{design.Written(design.Word("text", text))}})
			rx.OnCleanup(ctx, func() { onOpening(nil) })
			return h.P(h.T(label))
		}
	}
	base := page.With(b, page.Views{Loans: stub("loans body", "Loans headline."), Cards: stub("cards body", "Cards headline.")})
	wrapped := func(ctx context.Context, rc *router.Context) h.Node {
		return base(observers.WithMocks(ctx, window), rc)
	}
	s := b.app.Open(t, "/debt", "/debt", wrapped, page.Copy)
	says(t, s, savedAnswer)
	if len(s.QueryAll("header[data-opening-head]")) != 0 {
		t.Fatal("tabbed Debt page must not use unified opening header")
	}
	if len(s.QueryAll("header [data-lead], header [data-answer], header [data-scope]")) != 0 {
		t.Fatal("opening and member scope must not sit above the tab strip in the header")
	}
	if len(s.QueryAll(`[role="tabpanel"][data-active="true"] [data-answer]`)) != 1 || len(s.QueryAll("[data-answer]")) != 1 {
		t.Fatal("expected exactly one Plan answer inside the active tabpanel")
	}
	if len(s.QueryAll("header [data-actions] button")) == 0 {
		t.Error("expected actions inside top-right header area")
	}
	if len(s.QueryAll("header #grows-car")) != 0 || len(s.QueryAll(`[role="tabpanel"][data-active="true"] ul #grows-car`)) != 1 {
		t.Error("attention must render inside the active tabpanel, not inside header")
	}
	if len(s.QueryAll("select#member")) != 0 {
		t.Error("member filter should be hidden on Plan")
	}
	s.Press("tab", "Loans")
	says(t, s, "Loans headline.")
	if len(s.QueryAll(`[role="tabpanel"][data-active="true"] [data-answer]`)) != 1 || len(s.QueryAll("[data-answer]")) != 1 {
		t.Fatal("expected Loans answer inside the active tabpanel without duplicate")
	}
	if len(s.QueryAll(`[role="tabpanel"][data-active="true"] select#member`)) != 1 || len(s.QueryAll("select#member")) != 1 {
		t.Error("expected exactly one member filter inside Loans tabpanel")
	}
	s.Press("tab", "Cards")
	says(t, s, "Cards headline.")
	if len(s.QueryAll(`[role="tabpanel"][data-active="true"] [data-answer]`)) != 1 || len(s.QueryAll("[data-answer]")) != 1 {
		t.Fatal("expected Cards answer inside the active tabpanel without duplicate")
	}
	if len(s.QueryAll(`[role="tabpanel"][data-active="true"] select#member`)) != 1 || len(s.QueryAll("select#member")) != 1 {
		t.Error("expected exactly one member filter inside Cards tabpanel")
	}
	if len(s.QueryAll(`[role="tabpanel"][data-active="true"] [data-scope] select#member`)) != 1 {
		t.Error("member filter must sit inside [data-scope] so print hides it")
	}

	empty := household(t)
	empty.frame = func(f *debt.Frame) { *f = debt.Frame{CanEdit: f.CanEdit} }
	emptyBase := page.With(empty, page.Views{Loans: stub("loans body", "Loans headline.")})
	emptyScreen := empty.app.Open(t, "/debt", "/debt", func(ctx context.Context, rc *router.Context) h.Node {
		return emptyBase(observers.WithMocks(ctx, window), rc)
	}, page.Copy)
	says(t, emptyScreen, "No debts")
	if len(emptyScreen.QueryAll("[data-answer], header [data-lead]")) != 0 {
		t.Error("empty Debt page must not render a stale or empty opening")
	}
}

func TestDebtKeyboardShortcutAndKeepFocus(t *testing.T) {
	b := household(t)
	var at *router.Context
	wrapped := func(ctx context.Context, rc *router.Context) h.Node {
		at = rc
		return page.Page(b)(ctx, rc)
	}
	s := b.app.Open(t, "/debt", "/debt", wrapped, page.Copy)
	says(t, s, savedResult)

	// Pressing 'n' on /debt opens Add account for an editor.
	s.DispatchDocumentEventData("keydown", testkit.EventData{Key: design.KeyAdd})
	s.WaitFor("n shortcut navigates to Add account", func() bool {
		return at != nil && at.Location(rx.Untracked()).Path == "/accounts"
	})

	// After Keep this plan, focus returns to #amount instead of falling to /allocate.
	b2 := household(t)
	s2 := b2.open(t, "/debt?extra=300")
	says(t, s2, triedResult)
	s2.Press("button", "Keep this plan")
	says(t, s2, "Plan saved")
	s2.WaitFor("focus returns to #amount after Keep", func() bool {
		return s2.FocusedID() == "amount"
	})
}
