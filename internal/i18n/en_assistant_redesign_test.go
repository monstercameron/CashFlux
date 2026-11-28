// SPDX-License-Identifier: MIT

package i18n

import (
	"strings"
	"testing"
)

func TestAssistantRedesignAndGoalDetailCopy(t *testing.T) {
	bundle := DefaultBundle()
	cases := []struct {
		name string
		key  string
		args []any
		want string
	}{
		{
			"goal detail base",
			"smart.g1.detail",
			[]any{"$250", "Emergency", "Dec 2026"},
			"Saving $250/mo reaches Emergency by Dec 2026.",
		},
		{
			"goal detail watch",
			"smart.g1.detailWatch",
			[]any{"$639", "Car loan", "May 2030", "$474", "$900"},
			"Saving $639/mo reaches Car loan by May 2030. That's more than its roughly $474/mo fair share of your $900/mo slack — it would crowd your other goals, so consider a later date.",
		},
		{
			"automations hero findings",
			"auto.heroTitleFindings",
			[]any{22},
			"22 items need a look",
		},
		{
			"automations pipeline watching",
			"auto.pipelineWatchingV",
			[]any{76},
			"76 rules",
		},
		{
			"ask notes count",
			"ask1.notesCount",
			[]any{25},
			"Notes & chats (25)",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := bundle.T(English, tc.key, tc.args...)
			if strings.Contains(got, "%!") || got != tc.want {
				t.Errorf("T(%q) = %q, want %q", tc.key, got, tc.want)
			}
		})
	}
}
