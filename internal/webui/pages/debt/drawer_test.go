// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package debt_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/observers"

	"github.com/monstercameron/GoWebFrameWidgets/ds"

	"github.com/monstercameron/CashFlux/internal/kernel/debt"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/language"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/debt"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

func TestOneDebt(t *testing.T) {
	canPay := func(s *webuitest.Screen) bool {
		for _, button := range s.QueryAll(`[role="dialog"] button`) {
			if button.Text() == "Pay" {
				return true
			}
		}
		return false
	}
	s := household(t).open(t, "/debt?open=sapphire")
	says(t, s, "Sapphire Card is paid off in December 2027.", "in interest until then.", "$290 by Jan 5", "24.99%", "Year by year", "2027")
	if !canPay(s) {
		t.Error("the next payment cannot be made")
	}
	s = household(t).open(t, "/debt?extra=300&open=sapphire")
	says(t, s, "Sapphire Card is paid off in September 2027.", "$390 by Jan 5", "2 debts gone")
	if canPay(s) {
		t.Error("a payment of a plan that is only tried can be made")
	}
}

func TestOneDebtShowsPayWhenQueryMatchesSavedPlan(t *testing.T) {
	canPay := func(s *webuitest.Screen) bool {
		for _, button := range s.QueryAll(`[role="dialog"] button`) {
			if button.Text() == "Pay" {
				return true
			}
		}
		return false
	}
	// Example's saved plan is extra=$200 and by=rate.
	for _, query := range []string{"?extra=200.00&open=sapphire", "?by=rate&open=sapphire", "?extra=200.00&by=rate&open=sapphire"} {
		t.Run(query, func(t *testing.T) {
			s := household(t).open(t, "/debt"+query)
			says(t, s, "Sapphire Card is paid off in December 2027.")
			if !canPay(s) {
				t.Errorf("Pay button hidden when query %q matches saved plan", query)
			}
		})
	}
}

func TestADebtThatIsNotThere(t *testing.T) {
	s := household(t).open(t, "/debt?open=nobody")
	s.WaitFor("the drawer", func() bool { return len(s.QueryAll(`[role="dialog"]`)) > 0 })
}

func TestViewsOfOtherPages(t *testing.T) {
	b := household(t)
	window := observers.NewMocks()
	window.SetMediaQuery("(min-width: "+ds.Value("--fw-bp-split")+")", true)
	view := func(says, answer string) func(context.Context, *router.Context, func(*design.Opening)) h.Node {
		return func(ctx context.Context, _ *router.Context, onOpening func(*design.Opening)) h.Node {
			onOpening(&design.Opening{Answer: []design.Sentence{design.Written(design.Word("text", answer))}})
			rx.OnCleanup(ctx, func() { onOpening(nil) })
			return h.P(h.T(says))
		}
	}
	base := page.With(b, page.Views{
		Loans: view("the loans", "Loans answer."),
		Cards: view("the cards", "Cards answer."),
	})
	wrapped := func(ctx context.Context, rc *router.Context) h.Node {
		return base(observers.WithMocks(ctx, window), rc)
	}
	s := b.app.Open(t, "/debt", "/debt?view=loans&open=nobody", wrapped, page.Copy)
	says(t, s, "the loans", "Plan", "Loans", "Cards", "Loans answer.")
	if got := s.QueryAll("header[data-opening-head]"); len(got) != 0 {
		t.Fatalf("tabbed Debt page must not use unified header, got %d", len(got))
	}
	if inPanel, all := len(s.QueryAll(`[role="tabpanel"][data-active="true"] [data-answer]`)), len(s.QueryAll("[data-answer]")); inPanel != 1 || all != 1 {
		t.Fatalf("loans: panel answers=%d total answers=%d, want 1/1", inPanel, all)
	}
	s.Press("tab", "Cards")
	says(t, s, "the cards", "Cards answer.")
	if inPanel, all := len(s.QueryAll(`[role="tabpanel"][data-active="true"] [data-answer]`)), len(s.QueryAll("[data-answer]")); inPanel != 1 || all != 1 {
		t.Fatalf("cards: panel answers=%d total answers=%d, want 1/1", inPanel, all)
	}
	s.Press("tab", "Plan")
	says(t, s, savedAnswer)
	if inPanel, all := len(s.QueryAll(`[role="tabpanel"][data-active="true"] [data-answer]`)), len(s.QueryAll("[data-answer]")); inPanel != 1 || all != 1 {
		t.Fatalf("plan: panel answers=%d total answers=%d, want 1/1", inPanel, all)
	}
}

func usd(minor int64) money.Money { return money.New(minor, "USD") }

func fill(s *webuitest.Screen, values ...string) {
	for i := 0; i < len(values); i += 2 {
		s.Fill(values[i], values[i+1])
		s.Field(values[i]).Change(values[i+1])
	}
}

func TestOneNewLoan(t *testing.T) {
	done := time.Date(2030, time.March, 15, 0, 0, 0, 0, time.UTC)
	loan := debt.Combined{Ready: true, Names: []string{"Sapphire Card", "Everyday Card"}, Borrowed: usd(3_240_00), Payment: usd(76_12), Now: usd(115_00), Above: usd(0), Done: done, Ends: true, SavedEnds: true}
	for want, change := range map[string]func(*debt.Combined){
		"Combining these 2 debts costs $435 less, the fee included.You are done in March 2030, 1 month sooner.The new loan is $3,240, in 48 payments of $76.12.The minimums of these debts are $115 a month now.": func(c *debt.Combined) {
			c.Cost, c.Difference, c.Time, c.By = debt.Less, usd(435_00), debt.Less, debt.Span{Months: 1}
		},
		"costs $80 more, the fee included.You are done in March 2030, 2 months later.": func(c *debt.Combined) {
			c.Cost, c.Difference, c.Time, c.By = debt.More, usd(80_00), debt.More, debt.Span{Months: 2}
		},
		"costs the same, the fee included.You are done in March 2030, as with your plan.": func(c *debt.Combined) { c.Cost, c.Time = debt.Equal, debt.Equal },
		"You would pay $20 a month more than in your plan.":                               func(c *debt.Combined) { c.Above = usd(20_00) },
		"With this loan your debts are never paid off.":                                   func(c *debt.Combined) { c.Ends = false },
		"With this loan you are done in March 2030. With your plan you never are.":        func(c *debt.Combined) { c.SavedEnds = false },
	} {
		t.Run(want, func(t *testing.T) {
			b := household(t)
			b.combined = loan
			b.combined.Cost, b.combined.Time = debt.Equal, debt.Equal
			change(&b.combined)
			s := b.open(t, "/debt?open=combine")
			says(t, s, "Compare one new loan", "enter what the lender offers", "Check first:")
			fill(s, "Interest a year", "9.9", "Number of monthly payments", "48")
			says(t, s, want)
		})
	}
}

func TestAnotherDebt(t *testing.T) {
	for want, answer := range map[string]debt.Estimate{
		"At $150 a month it is paid off in January 2030.That is 37 payments, with $1,531 in interest.": {Ready: true, Ends: true, Done: time.Date(2030, time.January, 22, 0, 0, 0, 0, time.UTC), Interest: usd(1_531_00), Count: 37},
		"At $150 a month it is never paid off.It takes more than $173 a month.":                        {Ready: true, Needed: usd(173_00)},
	} {
		t.Run(want, func(t *testing.T) {
			b := household(t)
			b.estimated = answer
			s := b.open(t, "/debt?open=estimate")
			says(t, s, "Work out another debt", "Nothing is saved.")
			fill(s, "You owe", "4000", "Interest a year", "22", "You pay a month", "150")
			says(t, s, want)
		})
	}
}

func TestDebtDrawerYearByYearWordingWhenInterestExceedsPaid(t *testing.T) {
	b := household(t)
	api := detailOverride{books: b, edit: func(d *debt.Detail) {
		*d = debt.Detail{
			Row:     debt.Row{AccountID: "card", Name: "Growing Card"},
			Today:   time.Date(2026, time.December, 29, 0, 0, 0, 0, time.UTC),
			State:   debt.Endless,
			CanEdit: true,
			IsCard:  true,
			Years: []debt.Year{{
				Year: 2027, Paid: usd(2640_00), Interest: usd(3911_00), Left: usd(15000_00),
				Months: []debt.Month{{Day: time.Date(2027, time.January, 15, 0, 0, 0, 0, time.UTC), Paid: usd(220_00), Interest: usd(293_00), Left: usd(13764_00)}},
			}},
		}
	}}
	s := b.app.Open(t, "/debt", "/debt?open=card", page.Page(api), page.Copy)
	says(t, s, "$2,640 paid; $3,911 in interest")
	if strings.Contains(s.Text(), "of it interest") {
		t.Errorf("growing year must not say 'of it interest': %s", s.Text())
	}
	s.Press("button", "2027")
	says(t, s, "$220 paid; $293 in interest")
	if strings.Contains(s.Text(), "of it interest") {
		t.Errorf("growing month must not say 'of it interest': %s", s.Text())
	}

	// Verify Spanish translation key avoids "de ellos" when interest exceeds paid.
	es, err := language.Read("es")
	if err != nil {
		t.Fatal(err)
	}
	esBundle := i18n.NewBundle("es")
	esBundle.AddCatalog("es", i18n.Catalog{Messages: es.Messages})
	esCtx := i18n.WithLocale(i18n.WithBundle(t.Context(), esBundle), "es")
	got := i18n.T(esCtx, "web.debt.one.paid.grows", i18n.Str("paid", "$2,640"), i18n.Str("interest", "$3,911"))
	if got != "$2,640 pagados; $3,911 de intereses" {
		t.Errorf("es web.debt.one.paid.grows = %q", got)
	}
}

func TestDebtDrawerActionsIncludeTransactionsEditAndBillAndSkipSelfCardLink(t *testing.T) {
	b := household(t)
	api := detailOverride{books: b, edit: func(d *debt.Detail) {
		d.HasBill = true
		d.IsCard = true
	}}
	// Helper to collect hrefs across visible buttons/links inside the drawer (and its More menu if overflowed).
	drawerLinks := func(s *webuitest.Screen) map[string]string {
		out := map[string]string{}
		for _, el := range s.QueryAll(`[role="dialog"] a`) {
			if href, ok := el.Attr("href"); ok {
				out[el.Text()] = href
			}
		}
		return out
	}
	base := page.With(api, page.Views{Cards: func(context.Context, *router.Context, func(*design.Opening)) h.Node { return h.P(h.T("cards")) }})
	s := b.app.Open(t, "/debt", "/debt?open=sapphire", base, page.Copy)
	says(t, s, "Sapphire Card is paid off in December 2027.")
	links := drawerLinks(s)
	for label, want := range map[string]string{
		"See account":      "/accounts?open=sapphire",
		"See transactions": "/transactions?account=sapphire",
		"Edit":             "/accounts?edit=sapphire",
		"See bill":         "/recurring?account=sapphire",
		"See cards":        "/debt?view=credit",
	} {
		if got, ok := links[label]; !ok || got != want {
			t.Errorf("drawer link %q = %q (present=%t), want %q (all=%v)", label, got, ok, want, links)
		}
	}

	// When opened from the Cards view, "See cards" must not be shown as a self-link.
	sCards := b.app.Open(t, "/debt", "/debt?view=credit&open=sapphire", base, page.Copy)
	says(t, sCards, "Sapphire Card is paid off in December 2027.")
	if _, ok := drawerLinks(sCards)["See cards"]; ok {
		t.Errorf("drawer opened from Cards view must not show self-link 'See cards'")
	}
}

func TestOneAccountHidesPayAndMoveMoney(t *testing.T) {
	b := household(t)
	b.change = func(p *debt.Page) {
		p.CanPay, p.CanMove = false, false
	}
	s := b.open(t, "/debt")
	says(t, s, "Joint checking")
	if strings.Contains(s.Text(), "Move money") {
		t.Errorf("overdrawn row must not offer 'Move money' when !CanMove: %s", s.Text())
	}
	if href, _ := s.Find("link", "See transactions for Joint checking").Attr("href"); href != "/transactions?account=checking" {
		t.Errorf("overdrawn fallback link = %q, want /transactions?account=checking", href)
	}
	for _, btn := range s.QueryAll("header button") {
		if btn.Text() == "Pay" {
			t.Errorf("header must not offer Pay when !CanPay")
		}
	}

	api := detailOverride{books: b, edit: func(d *debt.Detail) { d.CanPay = false }}
	sd := b.app.Open(t, "/debt", "/debt?open=sapphire", page.Page(api), page.Copy)
	says(t, sd, "Sapphire Card is paid off in December 2027.")
	for _, btn := range sd.QueryAll(`[role="dialog"] button`) {
		if btn.Text() == "Pay" {
			t.Errorf("drawer must not offer Pay when !CanPay")
		}
	}
}

func TestFutureStartingLoanNotPaidOff(t *testing.T) {
	b := household(t)
	api := detailOverride{books: b, edit: func(d *debt.Detail) {
		*d = debt.Detail{
			Row:     debt.Row{AccountID: "future", Name: "Future car loan"},
			Today:   time.Date(2026, time.December, 29, 0, 0, 0, 0, time.UTC),
			State:   debt.NotStarted,
			CanEdit: true,
			IsLoan:  true,
		}
	}}
	s := b.app.Open(t, "/debt", "/debt?open=future", page.Page(api), page.Copy)
	says(t, s, "Future car loan has not started yet.")
	dialog := s.QueryAll(`[role="dialog"]`)[0].Text()
	if strings.Contains(strings.ToLower(dialog), "paid off") {
		t.Errorf("future-starting debt drawer must not say 'paid off': %s", dialog)
	}

	es, err := language.Read("es")
	if err != nil {
		t.Fatal(err)
	}
	bundle := i18n.NewBundle("es")
	bundle.AddCatalog("es", i18n.Catalog{Messages: es.Messages})
	esCtx := i18n.WithLocale(i18n.WithBundle(t.Context(), bundle), "es")
	if got := i18n.T(esCtx, "web.debt.one.notStarted", i18n.Str("debt", "Préstamo")); got != "Préstamo todavía no ha empezado." {
		t.Errorf("es web.debt.one.notStarted = %q", got)
	}
}

func TestDebtDrawerBiweeklyRowIDsAreUnique(t *testing.T) {
	b := household(t)
	apr3 := time.Date(2026, time.April, 3, 0, 0, 0, 0, time.UTC)
	apr17 := time.Date(2026, time.April, 17, 0, 0, 0, 0, time.UTC)
	api := detailOverride{books: b, edit: func(d *debt.Detail) {
		*d = debt.Detail{
			Row:     debt.Row{AccountID: "biweekly", Name: "Biweekly Loan"},
			Today:   time.Date(2026, time.April, 1, 0, 0, 0, 0, time.UTC),
			State:   debt.InPlan,
			CanEdit: true,
			IsLoan:  true,
			Years: []debt.Year{{
				Year: 2026, Paid: usd(300_00), Interest: usd(50_00), Left: usd(4750_00),
				Months: []debt.Month{
					{Day: apr3, Paid: usd(150_00), Interest: usd(50_00), Left: usd(4900_00)},
					{Day: apr17, Paid: usd(150_00), Interest: usd(0), Left: usd(4750_00)},
				},
			}},
		}
	}}
	s := b.app.Open(t, "/debt", "/debt?open=biweekly", page.Page(api), page.Copy)
	s.Press("button", "2026")
	says(t, s, "Apr 3", "Apr 17")
	rows := s.QueryAll(`[role="dialog"] li[data-row]`)
	if len(rows) != 2 {
		t.Fatalf("expected 2 month rows in drawer, got %d", len(rows))
	}
	id0, _ := rows[0].Attr("data-row")
	id1, _ := rows[1].Attr("data-row")
	if id0 == id1 || id0 != "2026-04-03" || id1 != "2026-04-17" {
		t.Errorf("drawer biweekly row IDs = (%q, %q), want (2026-04-03, 2026-04-17)", id0, id1)
	}

	apr15 := time.Date(2026, time.April, 15, 0, 0, 0, 0, time.UTC)
	sameAPI := detailOverride{books: b, edit: func(d *debt.Detail) {
		*d = debt.Detail{
			Row:     debt.Row{AccountID: "sameday", Name: "Same Day Loan"},
			Today:   time.Date(2026, time.April, 1, 0, 0, 0, 0, time.UTC),
			State:   debt.InPlan,
			CanEdit: true,
			IsLoan:  true,
			Years: []debt.Year{{
				Year: 2026, Paid: usd(500_00), Interest: usd(50_00), Left: usd(9550_00),
				Months: []debt.Month{
					{Day: apr15, Paid: usd(250_00), Interest: usd(50_00), Left: usd(9800_00)},
					{Day: apr15, Paid: usd(250_00), Interest: usd(0), Left: usd(9550_00)},
				},
			}},
		}
	}}
	ss := b.app.Open(t, "/debt", "/debt?open=sameday", page.Page(sameAPI), page.Copy)
	ss.Press("button", "2026")
	says(t, ss, "Apr 15")
	sameRows := ss.QueryAll(`[role="dialog"] li[data-row]`)
	if len(sameRows) != 2 {
		t.Fatalf("expected 2 same-day rows in drawer, got %d", len(sameRows))
	}
	sid0, _ := sameRows[0].Attr("data-row")
	sid1, _ := sameRows[1].Attr("data-row")
	if sid0 != "2026-04-15" || sid1 != "2026-04-15#2" {
		t.Errorf("drawer same-day row IDs = (%q, %q), want (2026-04-15, 2026-04-15#2)", sid0, sid1)
	}
}
