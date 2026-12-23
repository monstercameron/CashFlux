// SPDX-License-Identifier: MIT

package app

import (
	"strings"

	"github.com/monstercameron/CashFlux/internal/prefs"
)

// cloudStep describes the next setup task, never a successful upload.
type cloudStep string

const (
	cloudOff     cloudStep = "off"
	cloudWhere   cloudStep = "where"
	cloudSignIn  cloudStep = "signin"
	cloudProtect cloudStep = "protect"
	cloudFirst   cloudStep = "first"
	cloudDone    cloudStep = "done"
)

type cloudFacts struct {
	Disabled, SignedIn, Protected bool
	Hosted                        bool
	Setup                         string
	State                         string
	Pending                       int
}

// cloudNextStep derives progress from capabilities rather than trusting a saved
// step to authorize a write. Signing out or removing protection reopens setup.
func cloudNextStep(f cloudFacts) cloudStep {
	// A hosted site already selected its own server and admitted the account
	// through HostedAuthGate. Never send that account through another connection
	// chooser or sign-in wizard in Settings.
	if f.Hosted {
		if !f.SignedIn {
			return cloudSignIn
		}
		if !f.Protected {
			return cloudProtect
		}
		if f.Disabled || f.Setup != "" || f.State == "" || f.State == "local" {
			return cloudFirst
		}
		return cloudDone
	}
	if f.Setup == string(cloudWhere) {
		return cloudWhere
	}
	if f.Disabled && f.Setup == "" {
		return cloudOff
	}
	if !f.SignedIn {
		return cloudSignIn
	}
	if !f.Protected {
		return cloudProtect
	}
	if f.Disabled || f.Setup != "" || f.State == "" || f.State == "local" {
		return cloudFirst
	}
	return cloudDone
}

// cloudFace is a presentation decision. It never chooses a data copy or alters
// sync state; unknown transport states deliberately cannot claim success.
func cloudFace(f cloudFacts, step cloudStep) (title, hint string) {
	if step == cloudOff {
		return "cloud1.off", "cloud1.offHint"
	}
	if !f.Protected && f.SignedIn {
		return "cloud1.attention", "cloud1.protectHint"
	}
	if f.State == "conflict" {
		return "cloud1.attention", "cloud1.conflictHint"
	}
	switch f.State {
	case "locked":
		return "cloud1.attention", "cloud1.protectHint"
	case "needs-data-protection":
		return "cloud1.attention", "cloud1.protectHint"
	case "locked-different-passcode":
		return "cloud1.attention", "cloud1.differentPasscode"
	case "needs-rebind", "rebind":
		return "cloud1.attention", "cloud1.rebindHint"
	case "identity-unknown":
		return "cloud1.attention", "cloud1.identityHint"
	case "sample-data":
		return "cloud1.attention", "cloud1.sampleHint"
	case "newer-app":
		return "cloud1.attention", "cloud1.newerAppHint"
	case "error":
		return "cloud1.attention", "cloud1.attentionHint"
	}
	if step != cloudDone {
		return "cloud1.settingUp", "cloud1.setupHint"
	}
	switch f.State {
	case "synced":
		if f.Pending == 0 {
			return "cloud1.synced", "cloud1.syncedHint"
		}
		return "cloud1.syncing", "cloud1.pendingHint"
	case "syncing":
		return "cloud1.syncing", "cloud1.syncingHint"
	case "offline":
		return "cloud1.paused", "cloud1.pausedHint"
	default:
		return "cloud1.attention", "cloud1.attentionHint"
	}
}

func cloudCanSync(f cloudFacts) bool { return !f.Disabled && f.SignedIn && f.Protected }

// cloudAuthDisablesSync prevents authentication from skipping protected setup.
func cloudAuthDisablesSync(alreadyDisabled, setupPending, encryptionReady bool) bool {
	return alreadyDisabled || setupPending || !encryptionReady
}

func cloudSetupFinished(saved string, disabled, busy bool, state string, pending int) bool {
	return saved == string(cloudFirst) && !disabled && !busy && state == "synced" && pending == 0
}

// cloudStepIndex maps a setup step to its 0-based position in the 4-step
// progression (where, signin, protect, first), with cloudDone=4 and cloudOff=-1.
func cloudStepIndex(step cloudStep) int {
	switch step {
	case cloudWhere:
		return 0
	case cloudSignIn:
		return 1
	case cloudProtect:
		return 2
	case cloudFirst:
		return 3
	case cloudDone:
		return 4
	default:
		return -1
	}
}

// cloudHeroTone returns the semantic visual tone for the Cloud status hero
// ("positive", "warn", "danger", "accent", or "neutral").
func cloudHeroTone(f cloudFacts, step cloudStep) string {
	if step == cloudOff {
		return "neutral"
	}
	switch f.State {
	case "error", "conflict", "locked-different-passcode", "needs-rebind", "rebind", "identity-unknown":
		return "danger"
	case "locked", "needs-data-protection", "offline", "sample-data", "newer-app":
		return "warn"
	}
	if !f.Protected && f.SignedIn {
		return "warn"
	}
	if step != cloudDone {
		return "accent"
	}
	switch f.State {
	case "synced":
		if f.Pending == 0 {
			return "positive"
		}
		return "accent"
	case "syncing":
		return "accent"
	default:
		return "warn"
	}
}

// cloudShowDetailCallout reports whether a transport status message should be
// surfaced inline inside the status hero instead of only inside Advanced.
// Rebind states already render RebindCard with full context and must not echo
// raw "workspace not found" text inside sync-status-card.
func cloudShowDetailCallout(f cloudFacts, step cloudStep, message string) bool {
	if strings.TrimSpace(message) == "" || step == cloudOff {
		return false
	}
	if f.State == "needs-rebind" || f.State == "rebind" || f.State == "newer-app" {
		return false
	}
	tone := cloudHeroTone(f, step)
	return tone == "danger" || tone == "warn"
}

// cloudConnectionChanged reports whether testing a server address would store a
// different connection from the one already saved.
func cloudConnectionChanged(saved, next prefs.Prefs) bool {
	return saved.ServerURL != next.ServerURL || saved.ServerMode != next.ServerMode ||
		saved.ConnectionSegment != next.ConnectionSegment || saved.ServerToken != next.ServerToken ||
		saved.ServerCSRF != next.ServerCSRF
}
