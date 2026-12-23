// SPDX-License-Identifier: MIT

package app

import "testing"

func TestIsHostedPublicRoute(t *testing.T) {
	cases := []struct {
		path string
		want bool
	}{
		{"/about", true},
		{"/about/", true},
		{"/privacy", true},
		{"/privacy/", true},
		{"/", false},
		{"", false},
		{"/transactions", false},
		{"/accounts", false},
		{"/settings", false},
		{"/settings/cloud", false},
		{"/plans", false},
		{"/about/extra", false},
		{"/privacy/extra", false},
	}
	for _, tc := range cases {
		if got := isHostedPublicRoute(tc.path); got != tc.want {
			t.Errorf("isHostedPublicRoute(%q) = %v, want %v", tc.path, got, tc.want)
		}
	}
}
