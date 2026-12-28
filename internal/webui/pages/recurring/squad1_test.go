// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package recurring_test

import (
	"context"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/recurring"
)

type dupFindingsAPI struct {
	recurring.API
	rev recurring.Review
}

func (d dupFindingsAPI) Review(context.Context) (recurring.Review, error) { return d.rev, nil }

func TestDuplicateSignaturesInCheckDrawer(t *testing.T) {
	app := household(t, 2_380_00, bills()...)
	base := recurring.New(app.Kernel)
	shared := "sig-shared"
	api := dupFindingsAPI{
		API: base,
		rev: recurring.Review{
			Weak: []recurring.Found{
				{
					Signature: shared, Name: "Cloud Plan", Certainty: recurring.Unlikely,
					Amount: usd(-9_99), Low: usd(-9_99), High: usd(-9_99), Rhythm: "monthly", Day: 5, Count: 3,
					AccountID: "checking", First: day(1, 5), Last: day(3, 5),
					Charges: []recurring.Seen{{TransactionID: "c1", Payee: "Cloud Plan", Day: day(3, 5), Amount: usd(-9_99)}},
				},
				{
					Signature: shared, Name: "Cloud Plan", Certainty: recurring.Unlikely,
					Amount: usd(-19_99), Low: usd(-19_99), High: usd(-19_99), Rhythm: "monthly", Day: 5, Count: 3,
					AccountID: "card", First: day(1, 5), Last: day(3, 5),
					Charges: []recurring.Seen{{TransactionID: "c2", Payee: "Cloud Plan", Day: day(3, 5), Amount: usd(-19_99)}},
				},
				{
					Signature: shared, Name: "Cloud Plan", Certainty: recurring.Unlikely,
					Amount: usd(-19_99), Low: usd(-19_99), High: usd(-19_99), Rhythm: "monthly", Day: 5, Count: 3,
					AccountID: "card", First: day(1, 5), Last: day(3, 5),
					Charges: []recurring.Seen{{TransactionID: "c3", Payee: "Cloud Plan", Day: day(3, 5), Amount: usd(-19_99)}},
				},
			},
		},
	}
	s := app.Open(t, "/recurring", "/recurring?open=check", page.Page(api), page.Copy)
	s.WaitFor("weak group", has(s, "Less sure"))
	s.Press("button", "Less sure 3")
	s.WaitFor("findings shown", has(s, "Cloud Plan"))
	seen := map[string]bool{}
	for _, el := range s.QueryAll("[role=dialog] [id]") {
		id, _ := el.Attr("id")
		if seen[id] {
			t.Fatalf("duplicate id in check drawer: %q", id)
		}
		seen[id] = true
	}
	// Open the second finding specifically and confirm it renders the $19.99 charge.
	links := s.QueryAll(`[role="dialog"] a[href*="found="]`)
	if len(links) != 3 {
		t.Fatalf("expected 3 finding links, got %d", len(links))
	}
	s.User.Click(links[1])
	s.WaitFor("exact second finding", has(s, "$19.99"))
}

func TestRecordPaymentRejectsZeroAndUsesExpectedTense(t *testing.T) {
	app := household(t, 2_380_00, bills()...)
	// Past due bill says "was expected".
	s := open(t, app, "/recurring?pay=power")
	s.WaitFor("past due tense", has(s, "$96 was expected, due Mar 14."))
	s.Fill("Amount", "0")
	s.Press("button", "Record payment")
	s.WaitFor("refuses zero", has(s, "Enter an amount above zero."))
	if rows := kerneltest.All(t, app.Fixture, kernel.Transactions); len(rows) != 0 {
		t.Fatalf("recording 0 booked transactions: %+v", rows)
	}
	// Future due bill says "is expected".
	s = open(t, app, "/recurring?pay=rent")
	s.WaitFor("future tense", has(s, "$1,400 is expected, due Apr 1."))
}

func TestBillFormRejectsNegativeAndZeroAndExplainsSemimonthly(t *testing.T) {
	app := household(t, 2_380_00, bills()...)
	s := open(t, app, "/recurring?open=new")
	s.Fill("Name", "Bad Bill")
	s.Fill("Amount", "-60")
	s.Press("button", "Save")
	s.WaitFor("refuses negative add", has(s, "Enter an amount above zero."))
	if all := kerneltest.All(t, app.Fixture, kernel.Recurring); len(all) != len(bills()) {
		t.Fatalf("negative bill was saved: %+v", all)
	}
	s.Field("How often").Change("semimonthly")
	s.WaitFor("semimonthly help", has(s, "Twice-a-month bills repeat on the 1st and 15th."))

	s = open(t, app, "/recurring?edit=power")
	s.Fill("Amount", "-60")
	s.Press("button", "Save")
	s.WaitFor("refuses negative edit", has(s, "Enter an amount above zero."))
	if got := saved(t, app, "power"); got.Amount != usd(-96_00) {
		t.Fatalf("negative edit changed power amount to %v", got.Amount)
	}
	s.Fill("Amount", "0")
	s.Press("button", "Save")
	s.WaitFor("refuses zero edit", has(s, "Enter an amount above zero."))
	if got := saved(t, app, "power"); got.Amount != usd(-96_00) {
		t.Fatalf("zero edit changed power amount to %v", got.Amount)
	}
}

func TestRecurringCalendarOutOfMonthAndTodayLabel(t *testing.T) {
	app := household(t, 2_380_00, bills()...)
	s := open(t, app, "/recurring?view=calendar")
	s.WaitFor("calendar mounted", func() bool { return len(s.QueryAll(`td[data-date="2026-03-18"]`)) == 1 })
	todayLabel, _ := s.QueryAll(`td[data-date="2026-03-18"]`)[0].Attr("aria-label")
	if strings.Contains(strings.ToLower(todayLabel), "today, today") {
		t.Errorf("today aria-label duplicated 'today': %q", todayLabel)
	}
	if !strings.Contains(todayLabel, "Mar 18, 2026") {
		t.Errorf("today aria-label = %q, want full date", todayLabel)
	}
	s.WaitFor("april 1 cell", func() bool { return len(s.QueryAll(`td[data-date="2026-04-01"]`)) == 1 })
	s.QueryAll(`td[data-date="2026-04-01"]`)[0].Click()
	s.Flush()
	s.WaitFor("switches to april with Apr 1 selected", has(s, "Rent"))
	if month, day := s.Router().PeekQuery("month"), s.Router().PeekQuery("day"); month != "2026-04" || day != "2026-04-01" {
		t.Errorf("query = month=%q day=%q, want month=2026-04 and day=2026-04-01", month, day)
	}
	_ = domain.Recurring{}
}

func TestLateBillsSurfacedAboveCashChartWithPayButton(t *testing.T) {
	app := household(t, 2_380_00, bills()...)
	s := open(t, app, "/recurring")
	s.WaitFor("late attention and chart", has(s, "City Power of $96 was due Mar 14.", "Lowest point:"))
	text := s.Text()
	latePos := strings.Index(text, "City Power of $96 was due Mar 14.")
	chartPos := strings.Index(text, "Lowest point:")
	if latePos < 0 || chartPos < 0 || latePos > chartPos {
		t.Fatalf("late bill attention (pos %d) should appear before cash chart (pos %d)", latePos, chartPos)
	}
	if len(s.QueryAll(`[id^="late-pay-"]`)) == 0 {
		t.Fatalf("expected immediate pay action button in opening for late bill")
	}
}

func TestCalendarDayLinkOpensItsMonth(t *testing.T) {
	app := household(t, 2_380_00, bills()...)
	s := open(t, app, "/recurring?view=calendar&day=2026-04-01")
	s.WaitFor("april calendar heading", has(s, "April 2026"))
	s.WaitFor("rent on Apr 1", has(s, "Due Apr 1", "Rent"))
	if strings.Contains(s.Text(), "March 2026") || strings.Contains(s.Text(), "Due Mar 1") {
		t.Errorf("calendar for day=2026-04-01 showed March 2026:\n%s", s.Text())
	}
}

// The form names every rhythm a bill can have, also those that only setup offered once.
func TestTheFormNamesEveryRhythm(t *testing.T) {
	for _, rhythm := range domain.Cadences() {
		item := bills()[0]
		item.Cadence = rhythm
		app := household(t, 2_380_00, item)
		s := app.Open(t, "/recurring", "/recurring?edit="+item.ID, page.Page(recurring.New(app.Kernel)), page.Copy)
		s.WaitFor("how often field", has(s, "How often"))
		if text := s.Text(); strings.Contains(text, "web.recurring.") {
			t.Errorf("%s: the form shows a key: %s", rhythm, text)
		}
		if got := s.Field("How often").Value(); got != string(rhythm) {
			t.Errorf("%s: the form has chosen %q", rhythm, got)
		}
	}
}
