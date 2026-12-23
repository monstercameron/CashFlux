// SPDX-License-Identifier: MIT

package app

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/prefs"
)

func TestCloudProgressRequiresIdentityAndEncryption(t *testing.T) {
	for _, tc := range []struct {
		name  string
		facts cloudFacts
		want  cloudStep
	}{
		{"off", cloudFacts{Disabled: true}, cloudOff},
		{"choose", cloudFacts{Disabled: true, Setup: "where"}, cloudWhere},
		{"sign in", cloudFacts{Disabled: true, Setup: "signin"}, cloudSignIn},
		{"protect", cloudFacts{Disabled: true, SignedIn: true, Setup: "signin"}, cloudProtect},
		{"ready", cloudFacts{Disabled: true, SignedIn: true, Protected: true, Setup: "protect"}, cloudFirst},
		{"first upload", cloudFacts{SignedIn: true, Protected: true, Setup: "first", State: "syncing"}, cloudFirst},
		{"synced", cloudFacts{SignedIn: true, Protected: true, State: "synced"}, cloudDone},
		{"removed protection", cloudFacts{SignedIn: true, State: "synced"}, cloudProtect},
		{"expired identity", cloudFacts{Protected: true, State: "synced"}, cloudSignIn},
		{"hosted account needs protection", cloudFacts{Hosted: true, Disabled: true, SignedIn: true}, cloudProtect},
		{"hosted protected account starts sync", cloudFacts{Hosted: true, Disabled: true, SignedIn: true, Protected: true}, cloudFirst},
		{"hosted account is synced", cloudFacts{Hosted: true, SignedIn: true, Protected: true, State: "synced"}, cloudDone},
		{"hosted account never chooses a server", cloudFacts{Hosted: true, Disabled: true, SignedIn: true, Setup: "where"}, cloudProtect},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := cloudNextStep(tc.facts); got != tc.want {
				t.Fatalf("step = %q, want %q", got, tc.want)
			}
		})
	}
	for mask := 0; mask < 8; mask++ {
		f := cloudFacts{Disabled: mask&1 != 0, SignedIn: mask&2 != 0, Protected: mask&4 != 0}
		if cloudCanSync(f) != (mask == 6) {
			t.Fatalf("unsafe sync authorization: %#v", f)
		}
	}
}

func TestCloudStatusNeverInventsSuccess(t *testing.T) {
	for _, tc := range []struct {
		state   string
		pending int
		want    string
	}{
		{"synced", 0, "cloud1.synced"}, {"synced", 2, "cloud1.syncing"},
		{"syncing", 0, "cloud1.syncing"}, {"offline", 1, "cloud1.paused"},
		{"error", 0, "cloud1.attention"}, {"conflict", 0, "cloud1.attention"},
		{"rebind", 0, "cloud1.attention"}, {"future-state", 0, "cloud1.attention"}, {"sample-data", 0, "cloud1.attention"}, {"newer-app", 0, "cloud1.attention"},
	} {
		f := cloudFacts{SignedIn: true, Protected: true, State: tc.state, Pending: tc.pending}
		if title, _ := cloudFace(f, cloudDone); title != tc.want {
			t.Errorf("%s: title = %s, want %s", tc.state, title, tc.want)
		}
	}
}

func TestCloudSignInDoesNotEnableUnprotectedSync(t *testing.T) {
	for _, paused := range []bool{false, true} {
		for _, setup := range []bool{false, true} {
			for _, protected := range []bool{false, true} {
				if disabled := cloudAuthDisablesSync(paused, setup, protected); disabled != (paused || setup || !protected) {
					t.Fatalf("authentication bypassed protection, pause or unfinished setup: paused=%t, setup=%t, protected=%t", paused, setup, protected)
				}
			}
		}
	}
}

func TestCloudSetupFinishesOnlyAfterCommittedSuccessfulFirstSync(t *testing.T) {
	for _, tc := range []struct {
		saved, state   string
		disabled, busy bool
		pending        int
		done           bool
	}{
		{saved: "first", state: "synced", done: true},
		{saved: "first", state: "synced", busy: true},
		{saved: "first", state: "synced", disabled: true},
		{saved: "first", state: "synced", pending: 1},
		{saved: "first", state: "syncing"},
		{saved: "first", state: "error"},
		{saved: "signin", state: "synced"},
	} {
		if got := cloudSetupFinished(tc.saved, tc.disabled, tc.busy, tc.state, tc.pending); got != tc.done {
			t.Fatalf("premature setup completion: %#v, got %t", tc, got)
		}
	}
}

func TestCloudStepIndexAndHeroPresentation(t *testing.T) {
	stepCases := []struct {
		step cloudStep
		want int
	}{
		{cloudOff, -1},
		{cloudWhere, 0},
		{cloudSignIn, 1},
		{cloudProtect, 2},
		{cloudFirst, 3},
		{cloudDone, 4},
	}
	for _, tc := range stepCases {
		if got := cloudStepIndex(tc.step); got != tc.want {
			t.Errorf("cloudStepIndex(%q) = %d, want %d", tc.step, got, tc.want)
		}
	}

	toneCases := []struct {
		name  string
		facts cloudFacts
		step  cloudStep
		want  string
	}{
		{"off", cloudFacts{Disabled: true}, cloudOff, "neutral"},
		{"setup", cloudFacts{Disabled: true, Setup: "where"}, cloudWhere, "accent"},
		{"synced", cloudFacts{SignedIn: true, Protected: true, State: "synced"}, cloudDone, "positive"},
		{"syncing", cloudFacts{SignedIn: true, Protected: true, State: "syncing"}, cloudDone, "accent"},
		{"pending", cloudFacts{SignedIn: true, Protected: true, State: "synced", Pending: 2}, cloudDone, "accent"},
		{"offline", cloudFacts{SignedIn: true, Protected: true, State: "offline"}, cloudDone, "warn"},
		{"locked", cloudFacts{SignedIn: true, Protected: true, State: "locked"}, cloudDone, "warn"},
		{"newer-app", cloudFacts{SignedIn: true, Protected: true, State: "newer-app"}, cloudDone, "warn"},
		{"unprotected signed-in", cloudFacts{SignedIn: true, Protected: false, State: "synced"}, cloudProtect, "warn"},
		{"error", cloudFacts{SignedIn: true, Protected: true, State: "error"}, cloudDone, "danger"},
		{"conflict", cloudFacts{SignedIn: true, Protected: true, State: "conflict"}, cloudDone, "danger"},
		{"rebind", cloudFacts{SignedIn: true, Protected: true, State: "rebind"}, cloudDone, "danger"},
	}
	for _, tc := range toneCases {
		if got := cloudHeroTone(tc.facts, tc.step); got != tc.want {
			t.Errorf("cloudHeroTone(%s) = %q, want %q", tc.name, got, tc.want)
		}
	}

	detailCases := []struct {
		name  string
		facts cloudFacts
		step  cloudStep
		msg   string
		want  bool
	}{
		{"empty message", cloudFacts{SignedIn: true, Protected: true, State: "error"}, cloudDone, "", false},
		{"off hides detail", cloudFacts{Disabled: true, State: "error"}, cloudOff, "timeout", false},
		{"synced hides detail", cloudFacts{SignedIn: true, Protected: true, State: "synced"}, cloudDone, "ok", false},
		{"error surfaces detail", cloudFacts{SignedIn: true, Protected: true, State: "error"}, cloudDone, "network timeout", true},
		{"offline surfaces detail", cloudFacts{SignedIn: true, Protected: true, State: "offline"}, cloudDone, "offline", true},
		{"rebind defers to RebindCard", cloudFacts{SignedIn: true, Protected: true, State: "rebind"}, cloudDone, "workspace not found", false},
		{"needs-rebind defers to RebindCard", cloudFacts{SignedIn: true, Protected: true, State: "needs-rebind"}, cloudDone, "workspace not found", false},
	}
	for _, tc := range detailCases {
		if got := cloudShowDetailCallout(tc.facts, tc.step, tc.msg); got != tc.want {
			t.Errorf("cloudShowDetailCallout(%s) = %t, want %t", tc.name, got, tc.want)
		}
	}
}

func TestCloudConnectionChangedOnlyForADifferentSavedConnection(t *testing.T) {
	saved := prefs.Default()
	saved.ServerURL, saved.ServerMode = "http://127.0.0.1:9000/", prefs.ServerSelfHosted
	if cloudConnectionChanged(saved, saved) {
		t.Fatal("testing the saved connection again reads as a change")
	}
	for name, edit := range map[string]func(*prefs.Prefs){
		"address": func(p *prefs.Prefs) { p.ServerURL = "http://127.0.0.1:9001/" },
		"mode":    func(p *prefs.Prefs) { p.ServerMode = prefs.ServerCloud },
		"segment": func(p *prefs.Prefs) { p.ConnectionSegment += "-other" },
		"token":   func(p *prefs.Prefs) { p.ServerToken = "token" },
		"csrf":    func(p *prefs.Prefs) { p.ServerCSRF = "csrf" },
	} {
		next := saved
		edit(&next)
		if !cloudConnectionChanged(saved, next) {
			t.Errorf("%s: change not detected", name)
		}
	}
}
