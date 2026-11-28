// SPDX-License-Identifier: MIT

package assistantview

import "testing"

func TestParseAssistantTabPath(t *testing.T) {
	cases := []struct {
		path         string
		wantTab      string
		wantExplicit bool
	}{
		{"/assistant", TabAsk, false},
		{"/assistant/", TabAsk, false},
		{"/assistant/ask", TabAsk, true},
		{"/assistant/insights", TabInsights, true},
		{"/assistant/automations", TabAutomations, true},
		{"/assistant/AUTOMATIONS/", TabAutomations, true},
		{"/assistant/smart", TabAutomations, false},
		{"/assistant/unknown", TabAsk, false},
		{"/insights", TabInsights, false},
		{"/smart", TabAutomations, false},
		{"/settings/ai", TabAsk, false},
	}
	for _, tc := range cases {
		tab, explicit := ParseAssistantTabPath(tc.path)
		if tab != tc.wantTab || explicit != tc.wantExplicit {
			t.Errorf("ParseAssistantTabPath(%q) = (%q, %v), want (%q, %v)",
				tc.path, tab, explicit, tc.wantTab, tc.wantExplicit)
		}
	}
}

func TestAssistantTabPath(t *testing.T) {
	if got := AssistantTabPath("insights"); got != "/assistant/insights" {
		t.Fatalf("AssistantTabPath(insights) = %q", got)
	}
	if got := AssistantTabPath("smart"); got != "/assistant/automations" {
		t.Fatalf("AssistantTabPath(smart) = %q", got)
	}
	if got := AssistantTabPath("bogus"); got != "/assistant/ask" {
		t.Fatalf("AssistantTabPath(bogus) = %q", got)
	}
}

func TestDefaultAssistantTabRedirect(t *testing.T) {
	cases := []struct {
		name   string
		latest string
		want   string
	}{
		{"bare assistant", "/assistant", "/assistant/ask"},
		{"trailing slash", "/assistant/", "/assistant/ask"},
		{"legacy insights", "/insights", "/assistant/insights"},
		{"legacy smart", "/smart", "/assistant/automations"},
		{"legacy assistant smart", "/assistant/smart", "/assistant/automations"},
		{"unknown assistant segment", "/assistant/nope", "/assistant/ask"},
		{"already canonical ask", "/assistant/ask", ""},
		{"already canonical insights", "/assistant/insights", ""},
		{"already canonical automations", "/assistant/automations", ""},
		{"navigated away to budgets", "/budgets", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var got []string
			eff := DefaultAssistantTabRedirect(func() string { return tc.latest }, func(dst string) {
				got = append(got, dst)
			})
			if cleanup := eff(); cleanup != nil {
				t.Fatal("expected nil cleanup")
			}
			if tc.want == "" {
				if len(got) != 0 {
					t.Fatalf("unexpected redirects: %v", got)
				}
				return
			}
			if len(got) != 1 || got[0] != tc.want {
				t.Fatalf("redirects = %v, want [%s]", got, tc.want)
			}
		})
	}
}
