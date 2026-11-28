// SPDX-License-Identifier: MIT

package ui

import "testing"

func TestTabPanelClass(t *testing.T) {
	order := []string{"overview", "trends", "cashflow", "networth"}
	cases := []struct {
		name string
		prev string
		next string
		want string
	}{
		{"initial mount fades", "", "overview", "cf-tab-panel is-enter-fade"},
		{"same tab fades", "trends", "trends", "cf-tab-panel is-enter-fade"},
		{"forward glides next", "overview", "cashflow", "cf-tab-panel is-enter-next"},
		{"backward glides prev", "networth", "trends", "cf-tab-panel is-enter-prev"},
		{"case and space insensitive", " Trends ", "NETWORTH", "cf-tab-panel is-enter-next"},
		{"unknown tab fades", "overview", "mystery", "cf-tab-panel is-enter-fade"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := TabPanelClass(order, tc.prev, tc.next); got != tc.want {
				t.Errorf("TabPanelClass(%q, %q) = %q, want %q", tc.prev, tc.next, got, tc.want)
			}
		})
	}
}
