package recurringview

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestBillsDueTodayNotOverdueInNonUTCTimezone186(t *testing.T) {
	// America/New_York (UTC-5): 2026-12-05 14:00 EST.
	// A date-only bill stored at 2026-12-05T00:00:00Z is due TODAY, not overdue.
	est := time.FixedZone("EST", -5*3600)
	now := time.Date(2026, 12, 5, 14, 0, 0, 0, est)
	dueToday := time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)
	dueEarlier := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)

	flows := []domain.Recurring{
		{ID: "r1", Label: "Gym", Amount: money.New(-5000, "USD"), Cadence: domain.CadenceMonthly, NextDue: dueEarlier},
		{ID: "r2", Label: "Streaming", Amount: money.New(-3900, "USD"), Cadence: domain.CadenceMonthly, NextDue: dueToday},
	}
	model := Build(flows, now, "USD", currency.Rates{Base: "USD"})
	var gymOverdue, streamOverdue bool
	for _, occ := range model.Occurrences {
		if occ.Recurring.ID == "r1" && occ.Date.Equal(dueEarlier) {
			gymOverdue = occ.Overdue
		}
		if occ.Recurring.ID == "r2" && occ.Date.Equal(dueToday) {
			streamOverdue = occ.Overdue
		}
	}
	if !gymOverdue {
		t.Fatal("expected Dec 3 bill to be overdue on Dec 5")
	}
	if streamOverdue {
		t.Fatal("expected Dec 5 date-only bill NOT to be overdue on Dec 5 in EST")
	}

	// Verify ForwardAgenda includes due-today bill and marks Past=false.
	span := BuildAgendaSpan(AgendaSpanInput{
		Recurring: flows, Now: now, From: now, Until: now.AddDate(0, 0, 30), Base: "USD",
		Rates: currency.Rates{Base: "USD"},
	})
	fwd := ForwardAgenda(span, now)
	foundToday := false
	for _, occ := range fwd.Occurrences {
		if occ.RecurringID == "r2" && occ.Date.Format("2006-01-02") == "2026-12-05" {
			foundToday = true
			if occ.Past {
				t.Fatal("expected Dec 5 occurrence to have Past=false on Dec 5 in EST")
			}
		}
	}
	if !foundToday {
		t.Fatal("expected Dec 5 bill to appear in ForwardAgenda on Dec 5 in EST")
	}
}

func TestSummarizeSegmentMatchesSelectedTab191(t *testing.T) {
	subs := []FlowFact{
		{MonthlyAmount: -5000, MonthlyAvailable: true},
		{MonthlyAmount: -3900, MonthlyAvailable: true},
		{MonthlyAmount: -3800, MonthlyAvailable: true},
	}
	bills := []FlowFact{
		{MonthlyAmount: -148000, MonthlyAvailable: true},
	}
	income := []FlowFact{
		{MonthlyAmount: 470000, MonthlyAvailable: true},
	}
	all := append(append(append([]FlowFact{}, subs...), bills...), income...)

	sSub, err := SummarizeSegment("subs", subs)
	if err != nil || sSub.Label != "Subscriptions" || sSub.Monthly != 12700 || sSub.Annual != 152400 {
		t.Fatalf("subs summary = %+v, err=%v", sSub, err)
	}
	sBill, err := SummarizeSegment("bills", bills)
	if err != nil || sBill.Label != "Bills" || sBill.Monthly != 148000 || sBill.Annual != 1776000 {
		t.Fatalf("bills summary = %+v, err=%v", sBill, err)
	}
	sInc, err := SummarizeSegment("income", income)
	if err != nil || sInc.Label != "Income" || sInc.Monthly != 470000 || sInc.Annual != 5640000 {
		t.Fatalf("income summary = %+v, err=%v", sInc, err)
	}
	sAll, err := SummarizeSegment("all", all)
	if err != nil || sAll.Label != "Net" || sAll.Monthly != 309300 {
		t.Fatalf("all summary = %+v, err=%v", sAll, err)
	}
}
