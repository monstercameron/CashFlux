// SPDX-License-Identifier: MIT

package bills

import "testing"

func TestParsePlan(t *testing.T) {
	for raw, want := range map[string]Plan{
		"": {PayFrequency: "biweekly"},
		`{"enabled":true,"viewSmart":true,"minKeepMinor":50000}`: {Enabled: true, ViewSmart: true, PayFrequency: "biweekly", MinKeepMinor: 50000},
		`{"payFrequency":"monthly"}`:                             {PayFrequency: "monthly"},
		`{"payFrequency":"now and then","minKeepMinor":-1}`:      {PayFrequency: "biweekly"},
	} {
		if got, err := ParsePlan(raw); err != nil || got != want {
			t.Errorf("%s: got %+v, %v", raw, got, err)
		}
	}
	for _, raw := range []string{" ", "{broken", "null", "[]", `{"minKeepMinor":"bad"}`} {
		if got, err := ParsePlan(raw); err == nil {
			t.Errorf("%s was read as %+v", raw, got)
		}
	}
}
