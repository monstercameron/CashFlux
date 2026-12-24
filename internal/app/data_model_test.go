// SPDX-License-Identifier: MIT

package app

import "testing"

func TestDataHeroState(t *testing.T) {
	cases := []struct {
		name      string
		hasBackup bool
		findings  int
		wantTone  string
		wantKey   string
	}{
		{"backed up and clean", true, 0, "positive", "data1.heroBackedUp"},
		{"no backup yet", false, 0, "accent", "data1.heroNeedsBackup"},
		{"findings override backed up", true, 2, "warn", "data1.heroFindings"},
		{"findings without backup", false, 1, "warn", "data1.heroFindings"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tone, key := dataHeroState(tc.hasBackup, tc.findings)
			if tone != tc.wantTone || key != tc.wantKey {
				t.Fatalf("dataHeroState(%t, %d) = (%q, %q), want (%q, %q)", tc.hasBackup, tc.findings, tone, key, tc.wantTone, tc.wantKey)
			}
		})
	}
}

func TestDeviceOfflineKeys(t *testing.T) {
	cases := []struct {
		lasting, offline  string
		wantLast, wantOff string
	}{
		{"on", "yes", "data1.deviceLastingOn", "data1.deviceOfflineYes"},
		{"off", "notYet", "data1.deviceLastingOff", "data1.deviceOfflineNotYet"},
		{"refused", "never", "data1.deviceLastingRefused", "data1.deviceOfflineNever"},
		{"none", "", "data1.deviceLastingNone", "data1.deviceOfflineNever"},
	}
	for _, tc := range cases {
		gotLast, gotOff := deviceOfflineKeys(tc.lasting, tc.offline)
		if gotLast != tc.wantLast || gotOff != tc.wantOff {
			t.Fatalf("deviceOfflineKeys(%q, %q) = (%q, %q), want (%q, %q)", tc.lasting, tc.offline, gotLast, gotOff, tc.wantLast, tc.wantOff)
		}
	}
}
