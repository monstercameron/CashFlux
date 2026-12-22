// SPDX-License-Identifier: MIT

package retirement

import "testing"

func parse(t *testing.T, raw string) Plan {
	t.Helper()
	p, err := ParsePlan(raw)
	if err != nil {
		t.Fatalf("%s: %v", raw, err)
	}
	return p
}

// Somebody who expects no growth must not be shown the growth of 7%.
func TestNoGrowthIsAnAnswer(t *testing.T) {
	zero := 0.0
	raw, err := Plan{Year: 2036, ReturnPct: &zero}.Encode()
	if err != nil {
		t.Fatal(err)
	}
	if got := parse(t, raw).Growth(); got != 0 {
		t.Errorf("0%% came back as %v%%", got)
	}
	for _, raw := range []string{"", "{}", `{"years":10}`} {
		if got := parse(t, raw).Growth(); got != DefaultReturnPct {
			t.Errorf("%q assumes %v%%", raw, got)
		}
	}
	if got := parse(t, `{"returnPct":6.5}`).Growth(); got != 6.5 {
		t.Errorf("6.5%% came back as %v%%", got)
	}
}

// The last working year comes closer as time passes.
func TestYearsLeftCountDown(t *testing.T) {
	p := Plan{Year: 2056}
	for year, want := range map[int]int{2026: 30, 2031: 25, 2056: 0, 2060: 0} {
		if got := p.YearsLeft(year); got != want {
			t.Errorf("in %d there are %d years left, want %d", year, got, want)
		}
	}
	// An older plan does not say when it was saved. It is shown as it is.
	old := parse(t, `{"years":30}`)
	if old.Year != 0 || old.YearsLeft(2026) != 30 || old.YearsLeft(2031) != 30 {
		t.Errorf("an older plan was changed: %+v", old)
	}
	if got := (Plan{Years: -3}).YearsLeft(2026); got != 0 {
		t.Errorf("%d years left", got)
	}
}

func TestAPlanIsStoredWithoutLoss(t *testing.T) {
	growth := 4.25
	for _, p := range []Plan{{}, {Years: 12, SpendMinor: 9007199254740993}, {Year: 2040, ContributionMinor: 600000, SpendMinor: 4000000, ReturnPct: &growth}} {
		raw, err := p.Encode()
		if err != nil {
			t.Fatal(err)
		}
		got := parse(t, raw)
		if again, err := got.Encode(); err != nil || again != raw {
			t.Errorf("%s became %s, %v", raw, again, err)
		}
	}
}

func TestAStoredPlanThatCannotBeReadIsRefused(t *testing.T) {
	for _, raw := range []string{"{broken", " ", "null", "[]", "true", `"{}"`, `{"years":"ten"}`} {
		if p, err := ParsePlan(raw); err == nil {
			t.Errorf("%q was read as %+v", raw, p)
		}
	}
}
