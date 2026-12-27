// SPDX-License-Identifier: MIT

package domain

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestRateHistoryLookupAndRoundTrip(t *testing.T) {
	day := func(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }

	// Legacy JSON without rateHistory loads cleanly and uses interestRateApr for all dates.
	var legacy Account
	if err := json.Unmarshal([]byte(`{"id":"loan","interestRateApr":6}`), &legacy); err != nil {
		t.Fatal(err)
	}
	if len(legacy.RateHistory) != 0 {
		t.Fatalf("legacy RateHistory = %+v, want empty", legacy.RateHistory)
	}
	if r, ok := legacy.RateAPROn(day(2026, 5, 5)); !ok || r != 6 {
		t.Fatalf("legacy RateAPROn = %v (%v), want 6", r, ok)
	}

	// Rate changes from 6% to 7% on Dec 1, 2026.
	changed := legacy.WithRateChange(7, day(2026, 12, 1))
	for _, tc := range []struct {
		on   time.Time
		want float64
	}{
		{day(2026, 1, 5), 6},
		{day(2026, 11, 30), 6},
		{day(2026, 12, 1), 7},
		{day(2026, 12, 20), 7},
		{day(2027, 1, 5), 7},
	} {
		if got, ok := changed.RateAPROn(tc.on); !ok || got != tc.want {
			t.Errorf("RateAPROn(%s) = %v (%v), want %v", tc.on.Format(time.DateOnly), got, ok, tc.want)
		}
	}

	// FirstRateDiffDay pinpoints Dec 1, 2026 (not fromStart).
	diffDay, fromStart, hasDiff := FirstRateDiffDay(legacy, changed)
	if !hasDiff || fromStart || !diffDay.Equal(day(2026, 12, 1)) {
		t.Errorf("FirstRateDiffDay = (%s, fromStart=%v, changed=%v), want (2026-12-01, false, true)", diffDay, fromStart, hasDiff)
	}

	// JSON round-trip preserves RateHistory.
	raw, err := json.Marshal(changed)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"rateHistory"`) {
		t.Fatalf("expected rateHistory in JSON: %s", raw)
	}
	var decoded Account
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	if r, ok := decoded.RateAPROn(day(2026, 11, 5)); !ok || r != 6 {
		t.Errorf("decoded Nov rate = %v (%v), want 6", r, ok)
	}
	if r, ok := decoded.RateAPROn(day(2026, 12, 5)); !ok || r != 7 {
		t.Errorf("decoded Dec rate = %v (%v), want 7", r, ok)
	}

	// Second change on same day replaces Dec 1; correcting rate clears history.
	fixedDec := changed.WithRateChange(7.25, day(2026, 12, 1))
	if len(fixedDec.RateHistory) != 2 {
		t.Fatalf("same-day replace left %d entries: %+v", len(fixedDec.RateHistory), fixedDec.RateHistory)
	}
	r65 := 6.5
	corrected := fixedDec.WithCorrectedRate(&r65)
	if len(corrected.RateHistory) != 0 {
		t.Errorf("WithCorrectedRate kept history: %+v", corrected.RateHistory)
	}
	_, fromStart, hasDiff = FirstRateDiffDay(fixedDec, corrected)
	if !hasDiff || !fromStart {
		t.Errorf("corrected diff: fromStart=%v changed=%v, want true/true", fromStart, hasDiff)
	}
}

func TestRateHistoryWithoutInitialRateStaysUnratedBeforeChange(t *testing.T) {
	day := func(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }

	// A loan created without a rate whose rate "changed" on June 1 must have NO rate before June 1.
	unrated := Account{ID: "loan-nil", Class: ClassLiability, Type: TypeLoan, Currency: "USD"}
	june1 := day(2026, time.June, 1)
	changed := unrated.WithRateChange(7.0, june1)

	if r, ok := changed.RateAPROn(day(2026, time.March, 10)); ok || r != 0 {
		t.Errorf("RateAPROn(2026-03-10) = (%v, %v), want (0, false)", r, ok)
	}
	if r, ok := changed.RateAPROn(day(2026, time.May, 31)); ok || r != 0 {
		t.Errorf("RateAPROn(2026-05-31) = (%v, %v), want (0, false)", r, ok)
	}
	if r, ok := changed.RateAPROn(june1); !ok || r != 7.0 {
		t.Errorf("RateAPROn(2026-06-01) = (%v, %v), want (7, true)", r, ok)
	}
	if r, ok := changed.RateAPROn(day(2026, time.July, 15)); !ok || r != 7.0 {
		t.Errorf("RateAPROn(2026-07-15) = (%v, %v), want (7, true)", r, ok)
	}

	// FirstRateDiffDay must pinpoint June 1, not fromStart.
	diffDay, fromStart, hasDiff := FirstRateDiffDay(unrated, changed)
	if !hasDiff || fromStart || !diffDay.Equal(june1) {
		t.Errorf("FirstRateDiffDay(unrated, changed) = (%s, fromStart=%v, changed=%v), want (2026-06-01, false, true)",
			diffDay.Format(time.DateOnly), fromStart, hasDiff)
	}

	// Already-saved record loaded from JSON with a dated history and no initial zero-From entry.
	var saved Account
	if err := json.Unmarshal([]byte(`{"id":"saved","interestRateApr":7,"rateHistory":[{"from":"2026-06-01T00:00:00Z","apr":7}]}`), &saved); err != nil {
		t.Fatal(err)
	}
	if r, ok := saved.RateAPROn(day(2026, time.April, 10)); ok || r != 0 {
		t.Errorf("saved RateAPROn(2026-04-10) = (%v, %v), want (0, false)", r, ok)
	}
	if r, ok := saved.RateAPROn(june1); !ok || r != 7.0 {
		t.Errorf("saved RateAPROn(2026-06-01) = (%v, %v), want (7, true)", r, ok)
	}

	// Clearing the rate with WithoutRateAPR and later adding a dated change does not resurrect old history.
	cleared := Account{ID: "loan-clear"}.WithRateAPR(5.0).WithRateChange(6.0, day(2026, time.February, 1)).WithoutRateAPR()
	restarted := cleared.WithRateChange(7.0, june1)
	if r, ok := restarted.RateAPROn(day(2026, time.March, 10)); ok || r != 0 {
		t.Errorf("restarted RateAPROn(2026-03-10) = (%v, %v), want (0, false)", r, ok)
	}
	if r, ok := restarted.RateAPROn(june1); !ok || r != 7.0 {
		t.Errorf("restarted RateAPROn(2026-06-01) = (%v, %v), want (7, true)", r, ok)
	}
}
