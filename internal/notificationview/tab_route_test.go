// SPDX-License-Identifier: MIT

package notificationview

import "testing"

func TestNormalizeNotifyTabAndPath(t *testing.T) {
	cases := []struct {
		in       string
		wantTab  string
		wantPath string
	}{
		{"", ViewNeeds, "/notifications/needs"},
		{"needs", ViewNeeds, "/notifications/needs"},
		{"live", ViewNeeds, "/notifications/needs"},
		{"  LIVE ", ViewNeeds, "/notifications/needs"},
		{"watching", ViewWatching, "/notifications/watching"},
		{"history", ViewHistory, "/notifications/history"},
		{"unknown", ViewNeeds, "/notifications/needs"},
	}
	for _, tc := range cases {
		if got := NormalizeNotifyTab(tc.in); got != tc.wantTab {
			t.Errorf("NormalizeNotifyTab(%q) = %q, want %q", tc.in, got, tc.wantTab)
		}
		if got := NotifyTabPath(tc.in); got != tc.wantPath {
			t.Errorf("NotifyTabPath(%q) = %q, want %q", tc.in, got, tc.wantPath)
		}
	}
}

func TestParseNotifyTabPath(t *testing.T) {
	cases := []struct {
		path         string
		wantTab      string
		wantExplicit bool
	}{
		{"/notifications", ViewNeeds, false},
		{"/notifications/", ViewNeeds, false},
		{"/notifications/needs", ViewNeeds, true},
		{"/notifications/needs?foo=1", ViewNeeds, true},
		{"/notifications/live", ViewNeeds, false},
		{"/notifications/watching", ViewWatching, true},
		{"/notifications/history", ViewHistory, true},
		{"/notifications/bogus", ViewNeeds, false},
		{"/dashboard", ViewNeeds, false},
	}
	for _, tc := range cases {
		gotTab, gotExp := ParseNotifyTabPath(tc.path)
		if gotTab != tc.wantTab || gotExp != tc.wantExplicit {
			t.Errorf("ParseNotifyTabPath(%q) = (%q, %v), want (%q, %v)",
				tc.path, gotTab, gotExp, tc.wantTab, tc.wantExplicit)
		}
	}
}

func TestDefaultNotifyTabRedirect(t *testing.T) {
	cases := []struct {
		path     string
		wantNav  string
		shouldGo bool
	}{
		{"/notifications", "/notifications/needs", true},
		{"/notifications/", "/notifications/needs", true},
		{"/notifications/live", "/notifications/needs", true},
		{"/notifications/unknown", "/notifications/needs", true},
		{"/notifications/needs", "", false},
		{"/notifications/watching", "", false},
		{"/notifications/history", "", false},
		{"/settings/general", "", false},
	}
	for _, tc := range cases {
		var navigated string
		effect := DefaultNotifyTabRedirect(
			func() string { return tc.path },
			func(p string) { navigated = p },
		)
		effect()
		if tc.shouldGo && navigated != tc.wantNav {
			t.Errorf("path %q navigated to %q, want %q", tc.path, navigated, tc.wantNav)
		}
		if !tc.shouldGo && navigated != "" {
			t.Errorf("path %q unexpectedly navigated to %q", tc.path, navigated)
		}
	}
}
