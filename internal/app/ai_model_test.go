// SPDX-License-Identifier: MIT

package app

import "testing"

func TestDeriveAndApplyAIMode(t *testing.T) {
	deriveCases := []struct {
		name                                  string
		aiDisabled, proxyDisabled, serverConn bool
		want                                  string
	}{
		{"explicit off overrides server", true, false, true, aiModeOff},
		{"explicit off standalone", true, true, false, aiModeOff},
		{"connected defaults to server", false, false, true, aiModeServer},
		{"connected with proxy disabled uses on", false, true, true, aiModeOn},
		{"standalone defaults to on", false, false, false, aiModeOn},
	}
	for _, tc := range deriveCases {
		t.Run(tc.name, func(t *testing.T) {
			if got := deriveAIMode(tc.aiDisabled, tc.proxyDisabled, tc.serverConn); got != tc.want {
				t.Fatalf("deriveAIMode(%t,%t,%t) = %q, want %q", tc.aiDisabled, tc.proxyDisabled, tc.serverConn, got, tc.want)
			}
		})
	}

	applyCases := []struct {
		mode                        string
		inDisabled, inProxyDisabled bool
		wantDis, wantProxyDis       bool
	}{
		{aiModeOff, false, false, true, false},
		{aiModeOff, false, true, true, true},
		{aiModeOn, true, false, false, true},
		{aiModeServer, true, true, false, false},
		{"unknown", true, false, true, false},
	}
	for _, tc := range applyCases {
		t.Run("apply_"+tc.mode, func(t *testing.T) {
			gotDis, gotProxyDis := applyAIMode(tc.mode, tc.inDisabled, tc.inProxyDisabled)
			if gotDis != tc.wantDis || gotProxyDis != tc.wantProxyDis {
				t.Fatalf("applyAIMode(%q,%t,%t) = (%t,%t), want (%t,%t)", tc.mode, tc.inDisabled, tc.inProxyDisabled, gotDis, gotProxyDis, tc.wantDis, tc.wantProxyDis)
			}
		})
	}
}

func TestAIHeroState(t *testing.T) {
	cases := []struct {
		name                         string
		mode                         string
		hasKey, localEP              bool
		wantTone, wantTitle, wantPil string
	}{
		{"explicit off", aiModeOff, true, true, "neutral", "ai1.heroDisabledTitle", "ai1.routeDisabledPill"},
		{"server route wins", aiModeServer, false, false, "positive", "ai1.heroServerTitle", "ai1.routeServerPill"},
		{"local endpoint", aiModeOn, false, true, "positive", "ai1.heroLocalTitle", "ai1.routeLocalPill"},
		{"direct with key", aiModeOn, true, false, "positive", "ai1.heroDirectTitle", "ai1.routeDirectPill"},
		{"on without key", aiModeOn, false, false, "neutral", "ai1.heroOffTitle", "ai1.routeOffPill"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tone, title, sub, pill := aiHeroState(tc.mode, tc.hasKey, tc.localEP)
			if tone != tc.wantTone || title != tc.wantTitle || pill != tc.wantPil || sub == "" {
				t.Fatalf("aiHeroState(%q,%t,%t) = (%q,%q,%q,%q)", tc.mode, tc.hasKey, tc.localEP, tone, title, sub, pill)
			}
		})
	}
}
