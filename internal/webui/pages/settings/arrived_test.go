// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package settings_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel/settings"
)

func TestSyncArrivedStatusLineAndActivityLink(t *testing.T) {
	today := time.Date(2026, time.December, 21, 0, 0, 0, 0, time.UTC)
	cases := []struct {
		name     string
		arrived  int
		wantLine string
	}{
		{"none arrived", 0, ""},
		{"one arrived", 1, "1 change from another device was added."},
		{"three arrived", 3, "3 changes from another device were added."},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s, _ := open(t, "/settings?view=cloud", func(f *fake) {
				f.setStatus(&settings.SyncStatus{
					Today:   today,
					State:   settings.SyncDone,
					Last:    today,
					Arrived: tc.arrived,
				})
			})
			if tc.wantLine == "" {
				s.WaitFor("synced state", has(s, "Everything is synced."))
				if has(s, "from another device was added")() || has(s, "from another device were added")() {
					t.Errorf("unexpected arrived line in:\n%s", s.Text())
				}
				return
			}
			s.WaitFor(tc.wantLine, has(s, tc.wantLine))
			s.Find("link", "View activity")
		})
	}
}

func TestSyncReplacedStatusLineAndCopiesLink(t *testing.T) {
	today := time.Date(2026, time.December, 21, 0, 0, 0, 0, time.UTC)
	cases := []struct {
		name     string
		replaced int
		wantLine string
	}{
		{"none replaced", 0, ""},
		{"one replaced", 1, "An older copy from another device replaced 1 entry. A safety copy is saved under Backup and files."},
		{"two replaced", 2, "An older copy from another device replaced 2 entries. A safety copy is saved under Backup and files."},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s, _ := open(t, "/settings?view=cloud", func(f *fake) {
				f.setStatus(&settings.SyncStatus{
					Today:    today,
					State:    settings.SyncDone,
					Last:     today,
					Replaced: tc.replaced,
				})
			})
			if tc.wantLine == "" {
				s.WaitFor("synced state", has(s, "Everything is synced."))
				if has(s, "An older copy from another device replaced")() {
					t.Errorf("unexpected replaced line in:\n%s", s.Text())
				}
				return
			}
			s.WaitFor(tc.wantLine, has(s, tc.wantLine))
			s.Find("link", "View saved copies")
		})
	}
}
