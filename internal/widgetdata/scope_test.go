// SPDX-License-Identifier: MIT

package widgetdata

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/widgetspec"
)

func TestResolveAccountScope(t *testing.T) {
	accts := []domain.Account{
		{ID: "a1", Name: "Checking"},
		{ID: "a2", Name: "Side Hustle"},
	}
	txns := []domain.Transaction{
		{ID: "t1", AccountID: "a1"},
		{ID: "t2", AccountID: "a2"},
		{ID: "t3", AccountID: "a2"},
	}

	gotA, gotT := ResolveAccountScope(accts, txns, "")
	if len(gotA) != 2 || len(gotT) != 3 {
		t.Fatalf("empty scope = (%d, %d), want (2, 3)", len(gotA), len(gotT))
	}

	gotA, gotT = ResolveAccountScope(accts, txns, "a2")
	if len(gotA) != 1 || gotA[0].ID != "a2" || len(gotT) != 2 {
		t.Fatalf("a2 scope = (%+v, %d txns), want 1 acct + 2 txns", gotA, len(gotT))
	}

	// Deleted / unknown account never falls back to the whole household.
	gotA, gotT = ResolveAccountScope(accts, txns, "missing")
	if len(gotA) != 0 || len(gotT) != 0 {
		t.Fatalf("unknown scope = (%d, %d), want (0, 0)", len(gotA), len(gotT))
	}
	if AccountScopeMissing(accts, "") {
		t.Error("empty scope should not be missing")
	}
	if AccountScopeMissing(accts, "a2") {
		t.Error("existing account should not be missing")
	}
	if !AccountScopeMissing(accts, "missing") {
		t.Error("unknown account should be reported missing")
	}
}

func TestResolvePeriod(t *testing.T) {
	now := time.Date(2026, time.December, 2, 10, 0, 0, 0, time.UTC)
	gStart := time.Date(2026, time.October, 1, 0, 0, 0, 0, time.UTC)
	gEnd := time.Date(2026, time.November, 1, 0, 0, 0, 0, time.UTC)

	tests := []struct {
		override  string
		wantStart string
		wantEnd   string
		wantLabel string
	}{
		{PeriodFollow, "2026-10-01", "2026-11-01", "Oct 2026"},
		{PeriodThisMonth, "2026-12-01", "2027-01-01", "Dec 2026"},
		{PeriodLastMonth, "2026-11-01", "2026-12-01", "Nov 2026"},
		{PeriodThisYear, "2026-01-01", "2027-01-01", "2026"},
		{"unknown", "2026-10-01", "2026-11-01", "Oct 2026"},
	}
	for _, tc := range tests {
		s, e, lbl := ResolvePeriod(now, gStart, gEnd, "Oct 2026", tc.override)
		if s.Format("2006-01-02") != tc.wantStart || e.Format("2006-01-02") != tc.wantEnd || lbl != tc.wantLabel {
			t.Errorf("ResolvePeriod(%q) = (%s, %s, %q), want (%s, %s, %q)",
				tc.override, s.Format("2006-01-02"), e.Format("2006-01-02"), lbl, tc.wantStart, tc.wantEnd, tc.wantLabel)
		}
	}

	// West of UTC: period bounds must still be midnight UTC so a Dec 1 salary
	// is in December and a Jan 1 salary is excluded from December.
	ny := time.FixedZone("EST", -5*60*60)
	nowNY := time.Date(2026, time.December, 15, 20, 0, 0, 0, ny)
	dec1 := time.Date(2026, time.December, 1, 0, 0, 0, 0, time.UTC)
	jan1 := time.Date(2027, time.January, 1, 0, 0, 0, 0, time.UTC)
	s, e, _ := ResolvePeriod(nowNY, gStart, gEnd, "Oct 2026", PeriodThisMonth)
	if !s.Equal(dec1) || !e.Equal(jan1) || s.Location() != time.UTC || e.Location() != time.UTC {
		t.Errorf("ResolvePeriod west of UTC = (%v, %v), want midnight UTC [%v, %v)", s, e, dec1, jan1)
	}
}

func TestSourceRoute(t *testing.T) {
	cases := map[string]string{
		widgetspec.SourceTransactions: "/transactions",
		widgetspec.SourceAccounts:     "/accounts",
		widgetspec.SourceBudgets:      "/budgets",
		widgetspec.SourceGoals:        "/goals",
		widgetspec.SourceTasks:        "/todo",
		widgetspec.SourceBills:        "/recurring",
		"other":                       "",
	}
	for src, want := range cases {
		if got := SourceRoute(src); got != want {
			t.Errorf("SourceRoute(%q) = %q, want %q", src, got, want)
		}
	}
}
