// SPDX-License-Identifier: MIT

package app

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/budgeting"
)

func TestHouseholdBudgetMethodKeys(t *testing.T) {
	cases := []struct {
		method   budgeting.Methodology
		wantKey  string
		wantDesc string
	}{
		{budgeting.MethodSimple, "household1.methodSimpleShort", "household1.methodSimpleDesc"},
		{budgeting.MethodZeroBased, "household1.methodZeroShort", "household1.methodZeroDesc"},
		{budgeting.MethodEnvelope, "household1.methodEnvelopeShort", "household1.methodEnvelopeDesc"},
		{budgeting.Methodology(""), "household1.methodSimpleShort", "household1.methodSimpleDesc"},
	}
	for _, tc := range cases {
		if got := householdBudgetMethodKey(tc.method); got != tc.wantKey {
			t.Errorf("householdBudgetMethodKey(%q) = %q, want %q", tc.method, got, tc.wantKey)
		}
		if got := householdBudgetMethodDescKey(tc.method); got != tc.wantDesc {
			t.Errorf("householdBudgetMethodDescKey(%q) = %q, want %q", tc.method, got, tc.wantDesc)
		}
	}
}

func TestHouseholdCurrencyName(t *testing.T) {
	if got := householdCurrencyName("eur"); got != "Euro" {
		t.Errorf("householdCurrencyName(eur) = %q, want Euro", got)
	}
	if got := householdCurrencyName(""); got != "US Dollar" {
		t.Errorf("householdCurrencyName('') = %q, want US Dollar", got)
	}
	if got := householdCurrencyName("xyz"); got != "XYZ" {
		t.Errorf("householdCurrencyName(xyz) = %q, want XYZ", got)
	}
}

func TestBuildHouseholdSummary(t *testing.T) {
	cases := []struct {
		name      string
		members   int
		vis       int
		total     int
		fxSet     int
		fxTotal   int
		fxStale   int
		base      string
		method    budgeting.Methodology
		wantTone  string
		wantBase  string
		wantHid   int
		wantStale bool
	}{
		{
			name:      "active household with fresh rates",
			members:   2,
			vis:       12,
			total:     14,
			fxSet:     3,
			fxTotal:   9,
			fxStale:   0,
			base:      "usd",
			method:    budgeting.MethodZeroBased,
			wantTone:  "accent",
			wantBase:  "USD",
			wantHid:   2,
			wantStale: false,
		},
		{
			name:      "stale FX elevates hero to warn",
			members:   2,
			vis:       14,
			total:     14,
			fxSet:     2,
			fxTotal:   9,
			fxStale:   1,
			base:      "CAD",
			method:    budgeting.MethodEnvelope,
			wantTone:  "warn",
			wantBase:  "CAD",
			wantHid:   0,
			wantStale: true,
		},
		{
			name:      "empty household clamps negatives and stays neutral",
			members:   -1,
			vis:       20,
			total:     14,
			fxSet:     -2,
			fxTotal:   9,
			fxStale:   0,
			base:      "",
			method:    budgeting.MethodSimple,
			wantTone:  "neutral",
			wantBase:  "USD",
			wantHid:   0,
			wantStale: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := buildHouseholdTabSummary(tc.members, tc.vis, tc.total, tc.fxSet, tc.fxTotal, tc.fxStale, tc.base, tc.method)
			if got.HeroTone != tc.wantTone {
				t.Errorf("HeroTone = %q, want %q", got.HeroTone, tc.wantTone)
			}
			if got.BaseCode != tc.wantBase {
				t.Errorf("BaseCode = %q, want %q", got.BaseCode, tc.wantBase)
			}
			if got.HiddenScreens != tc.wantHid {
				t.Errorf("HiddenScreens = %d, want %d", got.HiddenScreens, tc.wantHid)
			}
			if got.HasStaleFX != tc.wantStale {
				t.Errorf("HasStaleFX = %v, want %v", got.HasStaleFX, tc.wantStale)
			}
		})
	}
}
