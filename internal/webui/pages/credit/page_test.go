// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package credit_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/observers"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/credit"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/language"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/credit"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

const note = "This is not a credit score."

// fake answers with one page, or fails.
type fake struct {
	page credit.Page
	err  error
}

func (f fake) Page(context.Context, credit.View) (credit.Page, error) { return f.page, f.err }

// changed is the page of the examples for a member, with something else in it.
func changed(t *testing.T, member string, change func(*credit.Page)) credit.API {
	t.Helper()
	p, err := page.Example().Page(t.Context(), credit.View{MemberID: member})
	if err != nil {
		t.Fatal(err)
	}
	change(&p)
	return fake{page: p}
}

func open(t *testing.T, area credit.API, query string) *webuitest.Screen {
	t.Helper()
	view := func(ctx context.Context, rc *router.Context) h.Node { return page.View(ctx, rc, area) }
	return webuitest.New(t).Open(t, "/debt", "/debt?view=credit"+query, view, page.Copy)
}

// has reports whether the page shows all of these texts.
func has(s *webuitest.Screen, texts ...string) func() bool {
	return func() bool {
		shown := s.Text()
		return !slices.ContainsFunc(texts, func(text string) bool { return !strings.Contains(shown, text) })
	}
}

func usd(cents int64) money.Money { return money.New(cents, "USD") }

func TestAnswers(t *testing.T) {
	everybody := func(p *credit.Page) { p.Member = "" }
	for _, test := range []struct {
		name, member string
		change       func(*credit.Page)
		want         string
	}{
		{"a currency without a rate", "", func(*credit.Page) {},
			"Your cards use 10% of their limits. That leaves out cards in CHF, which have no exchange rate."},
		{"one card without a limit", "", func(p *credit.Page) { p.Answer.Missing = nil },
			"Your cards use 10% of their limits. Store Card has no limit yet, so it is not counted."},
		{"several cards without a limit", "", func(p *credit.Page) { p.Answer.Missing, p.Answer.NoLimit = nil, 2 },
			"2 cards have no limit yet, so they are not counted."},
		{"several cards above the target", "", func(p *credit.Page) { p.Answer.Missing, p.Answer.NoLimit = nil, 0 },
			"Paying $6,980 in all brings every card to 30%."},
		{"one card above the target", "robin", everybody, "Your cards use 49% of their limits. Paying $3,360 on Everyday Card brings that card to 30%."},
		{"the same for a member", "robin", func(*credit.Page) {}, "The cards of Robin use 49% of their limits."},
		{"all within the target", "kim", everybody, "Your cards use 2% of their limits. That is within the 30% many lenders like to see."},
		{"nothing owed", "kim", func(p *credit.Page) { p.Answer = credit.Answer{Case: credit.Nothing} }, "Kim owes nothing on their cards."},
		{"no limits", "kim", func(p *credit.Page) {
			p.Member, p.Answer = "", credit.Answer{Case: credit.NoLimits, Owed: kernel.Total{Amount: usd(85_00)}, NoLimit: 2}
		}, "You owe $85 on your cards. Add their limits to see how much of them you use."},
		{"no limits and no rate", "kim", func(p *credit.Page) {
			p.Answer = credit.Answer{Case: credit.NoLimits, Owed: kernel.Total{Amount: usd(85_00), Missing: []string{"CHF"}}, NoLimit: 2}
		}, "Kim owes $85 on their cards. That leaves out cards in CHF, which have no exchange rate."},
		{"nothing can be counted", "kim", func(p *credit.Page) {
			p.Member, p.Answer = "", credit.Answer{Case: credit.NeedsRate, Missing: []string{"CHF", "JPY"}}
		}, "Add an exchange rate for CHF and JPY to see how much of your limits you use."},
		{"a damaged balance", "alex", func(*credit.Page) {}, "The balance of Old Card cannot be worked out."},
	} {
		t.Run(test.name, func(t *testing.T) {
			s := open(t, changed(t, test.member, test.change), "")
			s.WaitFor("the answer", has(s, test.want))
			if !strings.Contains(s.Text(), note) {
				t.Error("the view does not say that this is no credit score")
			}
		})
	}
}

func TestPicture(t *testing.T) {
	for _, test := range []struct {
		name, member string
		change       func(*credit.Page)
		want         string
	}{
		{"less", "", func(*credit.Page) {}, "You owe $2,427.60 less than on Dec 31, 2024"},
		{"cards that are not in it", "", func(*credit.Page) {}, "2 cards are not in this picture"},
		{"more, for a member", "robin", func(*credit.Page) {}, "Robin owes $1,860 more than on Jun 30, 2025"},
		{"the same", "robin", func(p *credit.Page) { p.Member, p.History.Way = "", credit.Same }, "You owe as much as on Jun 30, 2025"},
		{"nothing to compare", "kim", func(*credit.Page) {}, "No months to compare yet"},
	} {
		t.Run(test.name, func(t *testing.T) {
			s := open(t, changed(t, test.member, test.change), "")
			s.WaitFor(test.want, has(s, test.want))
		})
	}
}

func TestCardsAppearBeforeTwelveMonthChart(t *testing.T) {
	s := open(t, page.Example(), "")
	s.WaitFor("cards and chart", has(s, "Everyday Card", "You owe $2,427.60 less than on Dec 31, 2024"))
	text := s.Text()
	cardsPos := strings.Index(text, "Everyday Card")
	chartPos := strings.Index(text, "You owe $2,427.60 less than on Dec 31, 2024")
	if cardsPos < 0 || chartPos < 0 || cardsPos > chartPos {
		t.Fatalf("cards list (pos %d) should appear before 12-month chart (pos %d)", cardsPos, chartPos)
	}
}

func TestCards(t *testing.T) {
	s := open(t, page.Example(), "")
	s.WaitFor("the cards", has(s, "How much you use"))
	for _, want := range []string{
		"102% used", "$5,120 of $5,000", "$120 over the limit. Pay $3,620 to reach 30%", "Statement closes Jan 14, 2026",
		"At least $154 due Jan 8, 2026", "Next payment due Jan 5, 2026", "Paid Dec 12, due Wednesday",
		"58% used", "Pay $3,360 to reach 30%", "Statement closes Friday",
		"€1,000 of €4,000", "0% used", "$38.15 in your favor",
		"You owe $240", "Needs an exchange rate for CHF", "You owe $85", "No limit yet",
	} {
		if !strings.Contains(s.Text(), want) {
			t.Errorf("the cards do not say %q", want)
		}
	}
	if meters := s.QueryAll(`[role="meter"]`); len(meters) != 5 {
		t.Errorf("%d bars, want one for each of the 5 cards that have a use", len(meters))
	}
	for _, href := range []string{
		"/accounts?open=transfer&to=sapphire&amount=3620.00", "/accounts?open=transfer&to=everyday&amount=3360.00",
		"/accounts?edit=store", "/settings?view=currencies", "/accounts?open=transfer&to=everyday&amount=140.00",
	} {
		if !leadsTo(s, href) {
			t.Errorf("nothing leads to %s", href)
		}
	}
}

func leadsTo(s *webuitest.Screen, href string) bool {
	for _, link := range s.QueryAll("a") {
		if to, _ := link.Attr("href"); to == href {
			return true
		}
	}
	return false
}

func TestCardOpensOverTheView(t *testing.T) {
	s := open(t, page.Example(), "&member=robin")
	if to, _ := s.Find("link", "Everyday Card").Attr("href"); to != "/debt?member=robin&open=everyday&view=credit" {
		t.Errorf("the card leads to %q", to)
	}
}

func TestAttention(t *testing.T) {
	s := open(t, page.Example(), "")
	s.WaitFor("the card above its limit", has(s, "Sapphire Card is $120 over its limit of $5,000."))
	s.WaitFor("the payment that is missing", has(s, "$140 on Everyday Card was due Dec 5."))
	// The form had what brings the card down to 30%, $3,620, while Home and Notifications had the $120 of the warning.
	if !leadsTo(s, "/accounts?open=transfer&to=sapphire&amount=120.00") {
		t.Error("the warning does not lead to the amount it names")
	}
}

// The page said "No payment for Everyday Card was found", also about one that Bills had as paid, and "At least $140 due
// Dec 20" two days after that day.
func TestADayThatHasPassed(t *testing.T) {
	s := open(t, page.Example(), "")
	s.WaitFor("the late payment on its row", has(s, "Late: $140 was due Dec 5"))
	passed := changed(t, "", func(p *credit.Page) {
		for i := range p.Cards {
			p.Cards[i].Late, p.Cards[i].Due = nil, p.Today.AddDate(0, 0, -2)
		}
	})
	s = open(t, passed, "")
	s.WaitFor("the cards", has(s, "At least $154, due since Dec 20", "Payment due since Dec 20", "Paid Dec 12, was due Dec 20"))
	late := changed(t, "", func(p *credit.Page) { p.Cards[1].Due = p.Cards[1].Late[0].Day })
	s = open(t, late, "")
	s.WaitFor("the late payment", has(s, "Late: $140 was due Dec 5"))
	if strings.Contains(s.Text(), "due since") {
		t.Error("says on one row twice that the payment is late")
	}
}

func TestPayments(t *testing.T) {
	s := open(t, page.Example(), "")
	s.WaitFor("the title", has(s, "Payments found for 42 of 45 due dates"))
	for _, want := range []string{
		"In the last 12 months. We can't tell for 1 more due date", "11 of 11", "12 of 12",
		"We can't tell if this was a payment or a refund: Corner Shop, $50, Nov 3", "Paid for Dec 2, recorded 3 days after the due date", "10 of 12", "No payment found for 2 dates, the last on Dec 5",
		"No payment found for Nov 18", "No due dates to check yet", "No payment day entered",
	} {
		if !strings.Contains(s.Text(), want) {
			t.Errorf("the payments do not say %q", want)
		}
	}
	for _, href := range []string{"/transactions?account=cascade&from=2025-10-29&to=2025-11-23", "/transactions?open=credit-sapphire"} {
		if !leadsTo(s, href) {
			t.Errorf("nothing leads to %s", href)
		}
	}
	if strings.Contains(s.Text(), "payments on time") {
		t.Error("says that payments were on time, which the records do not show")
	}
}

func TestNoPaymentsToJudge(t *testing.T) {
	s := open(t, page.Example(), "&member=alex")
	s.WaitFor("the title", has(s, "Payments found"))
	if text := s.Text(); strings.Contains(text, "0 of 0") {
		t.Error("counts payments that cannot be judged")
	}
}

func TestWhatLendersLookAt(t *testing.T) {
	s := open(t, page.Example(), "")
	s.WaitFor("the explanation", has(s, "What lenders look at"))
	s.WaitFor("where to get the real score", has(s, "For your real score, ask your bank or a credit bureau."))
}

func TestEmpty(t *testing.T) {
	s := open(t, fake{page: credit.Page{CanEdit: true}}, "")
	s.WaitFor("the empty view", has(s, "No credit cards yet"))
	if to, _ := s.Find("link", "Add account").Attr("href"); to != "/accounts?open=new" {
		t.Errorf("the button leads to %q", to)
	}
	if strings.Contains(s.Text(), note) {
		t.Error("the note stands there without a figure")
	}
}

func TestMemberWithoutCards(t *testing.T) {
	s := open(t, page.Example(), "&member=sam")
	s.WaitFor("the empty view", has(s, "Sam has no credit cards"))
	s.Press("button", "Show everyone")
	s.WaitFor("everybody's cards", has(s, "Your cards use 10% of their limits."))
}

func TestViewersOnlyLook(t *testing.T) {
	s := open(t, changed(t, "", func(p *credit.Page) { p.CanEdit, p.CanPay = false, false }), "")
	s.WaitFor("the cards", has(s, "$120 over the limit"))
	for _, name := range []string{"/accounts", "/settings"} {
		for _, link := range s.QueryAll("a") {
			if to, _ := link.Attr("href"); strings.HasPrefix(to, name) {
				t.Errorf("a viewer is offered %q", link.Text())
			}
		}
	}
	empty := open(t, fake{}, "")
	empty.WaitFor("the empty view", has(empty, "No credit cards yet"))
	if len(empty.QueryAll("a")) > 0 {
		t.Error("a viewer is offered to add an account")
	}
}

func TestCreditAttentionStaysWithoutButtonForViewer(t *testing.T) {
	s := open(t, changed(t, "", func(p *credit.Page) { p.CanEdit, p.CanPay = false, false }), "")
	s.WaitFor("over-limit attention stays visible for viewer", has(s, "Sapphire Card is $120 over its limit of $5,000."))
	s.WaitFor("late attention stays visible for viewer", has(s, "$140 on Everyday Card was due Dec 5."))
	for _, link := range s.QueryAll("a, button") {
		if text := link.Text(); text == "Pay" {
			t.Errorf("a viewer must not see a Pay button on attention banners")
		}
	}
}

func TestCreditOffersAskTheAssistant(t *testing.T) {
	s := open(t, page.Example(), "")
	s.WaitFor("Ask the assistant link", has(s, "Ask the assistant"))
	if !leadsTo(s, "/assistant?about=credit") {
		t.Error("Cards does not link 'Ask the assistant' to /assistant?about=credit")
	}
}

func TestCreditCopyHasNoBookedWording(t *testing.T) {
	for k, v := range page.Copy.Messages {
		if strings.Contains(v, "booked") || strings.Contains(v, " book ") {
			t.Errorf("credit copy %q uses bookkeeper word 'book/booked': %q", k, v)
		}
	}
	for k, forms := range page.Copy.Plurals {
		for _, v := range []string{forms.One, forms.Other} {
			if strings.Contains(v, "booked") || strings.Contains(v, " book ") {
				t.Errorf("credit plural %q uses bookkeeper word 'book/booked': %q", k, v)
			}
		}
	}
}

func TestLoadingFails(t *testing.T) {
	s := open(t, fake{err: errors.New("broken")}, "")
	s.Find("button", "Try again")
}

func TestLiftedOpening(t *testing.T) {
	openLifted := func(area credit.API) *webuitest.Screen {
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
		return webuitest.New(t).Open(t, "/debt", "/debt?view=credit", view, page.Copy)
	}
	s := openLifted(page.Example())
	s.WaitFor("the lifted answer", has(s, "Your cards use 10% of their limits."))
	if len(s.QueryAll(`header[data-opening-head="true"]`)) != 1 {
		t.Fatal("expected desktop unified header")
	}
	if len(s.QueryAll("header [data-lead] [data-answer]")) != 1 || len(s.QueryAll("[data-answer]")) != 1 {
		t.Fatalf("header answers=%d total=%d, want 1/1", len(s.QueryAll("header [data-lead] [data-answer]")), len(s.QueryAll("[data-answer]")))
	}
	if !strings.Contains(s.QueryAll("header [data-lead] [data-answer]")[0].Text(), note) {
		t.Error("lifted opening must include the non-score note")
	}
	if len(s.QueryAll("header ul")) != 0 || len(s.QueryAll("[data-page] ul li [data-tone]")) == 0 {
		t.Error("attention must render below the header, not inside it")
	}

	empty := openLifted(fake{page: credit.Page{CanEdit: true}})
	empty.WaitFor("the empty view", has(empty, "No credit cards yet"))
	if len(empty.QueryAll("[data-answer], header [data-lead]")) != 0 {
		t.Error("empty cards view must clear the lifted opening")
	}

	// While loading, onOpening receives Pending: true so the header reserves its height immediately.
	release := make(chan struct{})
	var sawPending bool
	slow := slowAPI{API: page.Example(), wait: release}
	view := func(ctx context.Context, rc *router.Context) h.Node {
		lifted := rx.New[*design.Opening](nil)
		return page.ViewWith(ctx, rc, slow, func(o *design.Opening) {
			if o != nil && o.Pending {
				sawPending = true
			}
			lifted.Set(o)
		})
	}
	sc := webuitest.New(t).Open(t, "/debt", "/debt?view=credit", view, page.Copy)
	if !sawPending {
		t.Error("Cards lifted opening must set Pending: true while loading to prevent CLS")
	}
	close(release)
	sc.WaitFor("cards loaded after pending", has(sc, "How much you use"))
}

type slowAPI struct {
	credit.API
	wait <-chan struct{}
}

func (s slowAPI) Page(ctx context.Context, v credit.View) (credit.Page, error) {
	<-s.wait
	return s.API.Page(ctx, v)
}

func TestCreditHidesPayWithoutFundingAccount(t *testing.T) {
	s := open(t, changed(t, "", func(p *credit.Page) {
		p.CanEdit, p.CanPay = true, false
	}), "")
	s.WaitFor("cards loaded", has(s, "Sapphire Card"))
	for _, el := range s.QueryAll("a, button") {
		if el.Text() == "Pay" || el.Text() == "Record payment" {
			t.Errorf("Cards must not offer %q when CanEdit=true and CanPay=false", el.Text())
		}
	}
}

func TestCardMissingMinimumShowsWarningAndAction(t *testing.T) {
	area := changed(t, "", func(p *credit.Page) {
		for i := range p.Cards {
			if p.Cards[i].AccountID == "everyday" {
				p.Cards[i].MissingMinimum = true
			}
		}
	})
	s := open(t, area, "")
	s.WaitFor("missing minimum warning", has(s, "Minimum payment missing"))
	if href, _ := s.Find("link", "Add minimum").Attr("href"); href != "/accounts?edit=everyday" {
		t.Errorf("Add minimum link = %q, want /accounts?edit=everyday", href)
	}

	// Viewer sees the warning without the edit button.
	viewer := changed(t, "", func(p *credit.Page) {
		p.CanEdit, p.CanPay = false, false
		for i := range p.Cards {
			if p.Cards[i].AccountID == "everyday" {
				p.Cards[i].MissingMinimum = true
			}
		}
	})
	sv := open(t, viewer, "")
	sv.WaitFor("viewer missing minimum warning", has(sv, "Minimum payment missing"))
	if strings.Contains(sv.Text(), "Add minimum") {
		t.Errorf("viewer must not see Add minimum action")
	}

	es, err := language.Read("es")
	if err != nil {
		t.Fatal(err)
	}
	bundle := i18n.NewBundle("es")
	bundle.AddCatalog("es", i18n.Catalog{Messages: es.Messages})
	esCtx := i18n.WithLocale(i18n.WithBundle(t.Context(), bundle), "es")
	if got := i18n.T(esCtx, "web.credit.missingMinimum"); got != "Falta el pago mínimo" {
		t.Errorf("es web.credit.missingMinimum = %q", got)
	}
	if got := i18n.T(esCtx, "web.credit.addMinimum"); got != "Añadir el mínimo" {
		t.Errorf("es web.credit.addMinimum = %q", got)
	}
}

func TestSharedOnlyEmptyCards(t *testing.T) {
	area := fake{page: credit.Page{CanEdit: true, SharedOnly: true}}
	s := open(t, area, "?member=none")
	s.WaitFor("shared empty state", has(s, "No shared credit cards"))
	if strings.Contains(s.Text(), "No credit cards yet") {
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
	if got := i18n.T(esCtx, "web.credit.empty.shared"); got != "No hay tarjetas de crédito compartidas" {
		t.Errorf("es web.credit.empty.shared = %q", got)
	}
}
