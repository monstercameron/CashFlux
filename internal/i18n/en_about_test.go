// SPDX-License-Identifier: MIT

// C290/C293 — unit guard for the About & Privacy screen i18n keys.
//
// Asserts that every key used by internal/screens/about.go is present in the
// default English bundle and resolves to a non-empty, non-raw-key value.
// A missing or blank key would render the raw key string in the UI.
package i18n

import (
	"strings"
	"testing"
)

func TestAboutI18NKeys(t *testing.T) {
	b := DefaultBundle()

	keys := []struct {
		key  string
		desc string
	}{
		// Identity card.
		{"about.headingIdentity", "app name heading"},
		{"about.tagline", "app tagline"},

		// Privacy card (C290, C293).
		{"about.headingPrivacy", "privacy section heading"},
		{"about.privacyLocalFirst", "local-first data statement"},
		{"about.privacyExport", "data export assurance"},
		{"about.privacyNoTracking", "no-tracking statement"},

		// Cloud-sync card (C291).
		{"about.headingCloudSync", "cloud sync section heading"},
		{"about.cloudSyncOff", "cloud sync off by default"},
		{"about.cloudSyncOn", "what syncs when on"},
		{"about.cloudSyncControl", "user control statement"},

		// AI card (C292).
		{"about.headingAI", "AI section heading"},
		{"about.aiKeyOwnKey", "bring-your-own-key statement"},
		{"about.aiKeyStorage", "key stored locally statement"},
		{"about.aiKeyUsage", "when data goes to OpenAI"},
		{"about.aiKeySettings", "link to AI settings"},

		// Version card.
		{"about.headingVersion", "version section heading"},
		{"about.versionLabel", "version label"},
		{"about.changelogLink", "changelog link label"},
		{"about.changelogHref", "changelog URL"},
		{"about.sourceLink", "GitHub source link label"},
		{"about.sourceHref", "GitHub source URL"},
		{"about.licenseNote", "license note"},
		{"about.licenseLink", "license link label"},
		{"about.licenseHref", "license URL"},
	}

	for _, tc := range keys {
		t.Run(tc.key, func(t *testing.T) {
			got := b.T(English, tc.key)
			if got == "" || got == tc.key {
				t.Errorf("i18n key %q (%s): got %q — missing or falls back to raw key", tc.key, tc.desc, got)
			}
		})
	}
}

func TestPrivacyCopyStatesDefaultAndExceptions(t *testing.T) {
	b := DefaultBundle()
	checkedKeys := []string{
		"trust.localFooter",
		"help.aboutTagline",
		"help.aboutPrivacy",
		"help.privacyBody1",
		"help.whatsNewPrivacy",
		"about.tagline",
		"about.privacyLocalFirst",
		"about.privacyExport",
		"about.privacyNoTracking",
		"about.cloudSyncOff",
		"about.cloudSyncOn",
		"about.aiKeyOwnKey",
		"about.aiKeyStorage",
		"about.aiKeyUsage",
		"assistant.keyPrivacy",
		"health.privacy",
		"settings.aiKeyTrust",
		"settings.aiNoKey",
		"settings.cloudDataDisclosure",
		"settings.cloudPlanNote",
		"statementimport.saveDocHint",
		"statementimport.privacy",
		"accounts.firstRunHint",
		"sync.intro",
		"sync.offHint",
		"sync.encOff",
		"sync.remoteTrustDisclosure",
		"ai1.heroDirectSubtitle",
		"ai1.modeOnHint",
		"help.worksOfflineBody",
		"about.chipStorageVal",
		"smart.onboard",
		"bench.localOnly",
		"method.exclNotBureau",
	}
	forbidden := []string{
		"never uploaded or shared",
		"all without sending anything to a server",
		"stored on this device only",
		"no server that sees your transactions",
		"no financial data ever leaves your device",
		"runs no shared sync server",
		"not raw transactions",
		"does not provide or proxy an API key",
		"never sent to a CashFlux server",
		"Your transactions stay on this device",
		"stored on the server as readable JSON",
		"everything you sync — transactions, balances, everything — is visible",
		"CashFlux never sees it",
		"Everything here works offline",
		"no data leaves this device",
		"nothing leaves your device unless you enable an AI feature",
	}
	for _, key := range checkedKeys {
		got := b.T(English, key)
		if got == "" || got == key {
			t.Fatalf("key %q missing", key)
		}
		lower := strings.ToLower(got)
		for _, bad := range forbidden {
			if strings.Contains(lower, strings.ToLower(bad)) {
				t.Errorf("key %q still contains outdated claim %q: %q", key, bad, got)
			}
		}
	}
	for _, key := range []string{"help.aboutPrivacy", "help.privacyBody1", "about.privacyLocalFirst"} {
		got := b.T(English, key)
		if !strings.Contains(got, "on this device") || !strings.Contains(got, "Cloud sync") || !strings.Contains(got, "AI feature") {
			t.Errorf("key %q should state on-device default and Cloud sync / AI exceptions: %q", key, got)
		}
	}
	if got := b.T(English, "trust.localFooter"); !strings.Contains(got, "by default") {
		t.Errorf("trust.localFooter should qualify on-device storage with default: %q", got)
	}
	if got := b.T(English, "health.privacy"); !strings.Contains(got, "Calculated on your device") {
		t.Errorf("health.privacy should keep on-device calculation note: %q", got)
	}
	for _, key := range []string{"sync.encOff", "about.cloudSyncOn"} {
		got := b.T(English, key)
		if !strings.Contains(got, "readable") || !strings.Contains(got, "replace") {
			t.Errorf("%s should note that older pre-passcode server copies stay readable until replaced or deleted: %q", key, got)
		}
	}
	if got := b.T(English, "about.chipStorageVal"); !strings.Contains(got, "by default") {
		t.Errorf("about.chipStorageVal should qualify on-device storage with default: %q", got)
	}
	if got := b.T(English, "ai1.heroDirectSubtitle"); strings.Contains(got, "OpenAI") {
		t.Errorf("ai1.heroDirectSubtitle should not name only OpenAI: %q", got)
	}
	if got := b.T(English, "ai1.modeOnHint"); strings.Contains(got, "OpenAI") {
		t.Errorf("ai1.modeOnHint should not name only OpenAI: %q", got)
	}
	if got := b.T(English, "bench.localOnly"); !strings.Contains(got, "Cloud sync") {
		t.Errorf("bench.localOnly should note the Cloud sync exception: %q", got)
	}
	if got := b.T(English, "help.worksOfflineBody"); !strings.Contains(got, "Cloud sync") || !strings.Contains(got, "AI") {
		t.Errorf("help.worksOfflineBody should note features that need a connection: %q", got)
	}
	if got := b.T(English, "sync.remoteTrustDisclosure"); !strings.Contains(got, "encrypt") {
		t.Errorf("sync.remoteTrustDisclosure should state that CashFlux encrypts synced household data: %q", got)
	}
	if got := b.T(English, "about.aiKeyUsage"); !strings.Contains(got, "exchange rates") || !strings.Contains(got, "currency codes") {
		t.Errorf("about.aiKeyUsage should state that looking up exchange rates sends currency codes: %q", got)
	}
}
