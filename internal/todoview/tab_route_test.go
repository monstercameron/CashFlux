// SPDX-License-Identifier: MIT

package todoview

import "testing"

func TestNormalizeTodoTabAndPath(t *testing.T) {
	cases := []struct {
		in       string
		wantTab  string
		wantPath string
	}{
		{"", TabList, "/todo/list"},
		{"list", TabList, "/todo/list"},
		{"  BOARD ", TabBoard, "/todo/board"},
		{"calendar", TabCalendar, "/todo/calendar"},
		{"unknown", TabList, "/todo/list"},
	}
	for _, tc := range cases {
		if got := NormalizeTodoTab(tc.in); got != tc.wantTab {
			t.Errorf("NormalizeTodoTab(%q) = %q, want %q", tc.in, got, tc.wantTab)
		}
		if got := TodoTabPath(tc.in); got != tc.wantPath {
			t.Errorf("TodoTabPath(%q) = %q, want %q", tc.in, got, tc.wantPath)
		}
	}
}

func TestParseTodoTabPath(t *testing.T) {
	cases := []struct {
		path         string
		wantTab      string
		wantExplicit bool
	}{
		{"/todo", TabList, false},
		{"/todo/", TabList, false},
		{"/todo/list", TabList, true},
		{"/todo/board", TabBoard, true},
		{"/todo/calendar?m=1", TabCalendar, true},
		{"/todo/bogus", TabList, false},
		{"/notifications/needs", TabList, false},
	}
	for _, tc := range cases {
		gotTab, gotExp := ParseTodoTabPath(tc.path)
		if gotTab != tc.wantTab || gotExp != tc.wantExplicit {
			t.Errorf("ParseTodoTabPath(%q) = (%q, %v), want (%q, %v)",
				tc.path, gotTab, gotExp, tc.wantTab, tc.wantExplicit)
		}
	}
}

func TestDefaultTodoTabRedirect(t *testing.T) {
	cases := []struct {
		path     string
		wantNav  string
		shouldGo bool
	}{
		{"/todo", "/todo/list", true},
		{"/todo/", "/todo/list", true},
		{"/todo/unknown", "/todo/list", true},
		{"/todo/list", "", false},
		{"/todo/board", "", false},
		{"/todo/calendar", "", false},
		{"/dashboard", "", false},
	}
	for _, tc := range cases {
		var navigated string
		effect := DefaultTodoTabRedirect(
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
