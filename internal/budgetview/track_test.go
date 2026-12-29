package budgetview

import (
	"github.com/monstercameron/CashFlux/internal/untracked"
	"testing"
)

func TestResolveTrackRowsForPeriodOnlyPreselectsActiveMonth(t *testing.T) {
	cands := []untracked.Candidate{
		{CategoryID: "this-month", Name: "Dining", LastSeen: day(2026, 12, 3), SuggestMinor: 5000},
		{CategoryID: "old-month", Name: "Taxes", LastSeen: day(2026, 4, 15), SuggestMinor: 20000},
	}
	rows := ResolveTrackRowsForPeriod(cands, nil, day(2026, 12, 1))
	if !rows[0].Include {
		t.Fatal("expected current-month candidate to be preselected")
	}
	if rows[1].Include {
		t.Fatal("expected historical candidate outside selected month NOT to be preselected")
	}
}
