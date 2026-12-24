// SPDX-License-Identifier: MIT

package i18n

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// TestPlansAndCloudCopyMatchesWhatTheAppDoes ties every Plans and Cloud promise
// in the current app to the code that keeps it, and forbids the unbuilt promises
// tracked in #640 until the server and UI keep them.
func TestPlansAndCloudCopyMatchesWhatTheAppDoes(t *testing.T) {
	b := DefaultBundle()

	// Verify the server still lacks bundled AI and snapshot-history restore so
	// removed promises stay out until those features are built (#640).
	aiSrc := readRepoFile(t, "internal/server/ai.go")
	if !strings.Contains(aiSrc, "GetAIKey(") || !strings.Contains(aiSrc, `"openai key is not configured"`) {
		t.Error("internal/server/ai.go changed AI key handling; re-check Plans AI copy (#640)")
	}
	httpSrc := readRepoFile(t, "internal/server/http.go")
	syncGRPCSrc := readRepoFile(t, "internal/server/sync_grpc.go")
	syncSrc := readRepoFile(t, "internal/server/sync.go")
	if strings.Contains(httpSrc, "SnapshotHistory(") || strings.Contains(syncGRPCSrc, "SnapshotHistory(") || strings.Contains(syncSrc, "SnapshotHistory(") {
		t.Error("server now exposes SnapshotHistory; re-check Plans backup copy (#640)")
	}

	// Verify the things that DO keep the remaining promises still exist.
	for _, check := range []struct {
		promise string
		file    string
		marker  string
	}{
		{"multi-device sync", "internal/server/sync_grpc.go", "RegisterSyncServiceServer"},
		{"sync encryption guard", "internal/server/sync_grpc.go", "errWorkspaceEncryptionDowngrade"},
		{"cancel keeps paid period", "internal/server/entitlements.go", `case "past_due", "canceled":`},
		{"local app budgeting", "internal/screens/screens.go", `"/budgets"`},
		{"local app goals", "internal/screens/screens.go", `"/goals"`},
		{"local app reports", "internal/screens/screens.go", `"/reports"`},
		{"local app planning", "internal/screens/screens.go", `"/planning"`},
		{"local app debt payoff", "internal/screens/screens.go", `"/loans"`},
		{"local app insights", "internal/screens/screens.go", `"/insights"`},
		{"self-host server", "cmd/cashflux-server/main.go", "func main("},
	} {
		src := readRepoFile(t, check.file)
		if !strings.Contains(src, check.marker) {
			t.Errorf("promise %q lost its keeper %q in %s", check.promise, check.marker, check.file)
		}
	}

	// Untrue or unqualified Cloud promises must not appear in Plans, UpgradeSheet,
	// Cloud mention, rail row tooltip, or Settings Cloud intro.
	checkedKeys := []string{
		"plans.cloudTagline",
		"plans.cloudFeature1",
		"plans.cloudFeature2",
		"plans.cloudTrust",
		"cloud.benefitSync",
		"cloud.upgradeTrust",
		"cloud.mentionBody",
		"cloud.rowTitle",
		"settings.cloudSectionIntro",
	}
	forbidden := []string{
		"bundled ai",
		"bundled",
		"no separate key",
		"automatic encrypted backup",
		"backup",
		"end-to-end encrypted",
	}
	for _, key := range checkedKeys {
		got := b.T(English, key)
		if got == "" || got == key {
			t.Fatalf("i18n key %q missing", key)
		}
		lower := strings.ToLower(got)
		for _, bad := range forbidden {
			if strings.Contains(lower, bad) {
				t.Errorf("key %q promises %q, which CashFlux Cloud does not keep (#640): %q", key, bad, got)
			}
		}
	}

	// Removed unbuilt-promise keys must not be rendered by Plans or UpgradeSheet,
	// and must not remain defined as dangling promises.
	removedKeys := []string{
		"plans.cloudFeature3",
		"plans.cloudFeature4",
		"cloud.benefitBackup",
		"cloud.benefitAI",
	}
	for _, key := range removedKeys {
		if _, ok := english[key]; ok {
			t.Errorf("removed promise key %q is still defined in English catalog (#640)", key)
		}
	}
	for _, file := range []string{"internal/screens/plans.go", "internal/app/upgradesheet.go"} {
		src := readRepoFile(t, file)
		for _, key := range removedKeys {
			if strings.Contains(src, key) {
				t.Errorf("%s still references removed promise key %q (#640)", file, key)
			}
		}
	}

	// Encryption trust lines must qualify what is encrypted.
	for _, key := range []string{"plans.cloudTrust", "cloud.upgradeTrust"} {
		got := strings.ToLower(b.T(English, key))
		if !strings.Contains(got, "records and files") || !strings.Contains(got, "encrypted before upload") {
			t.Errorf("key %q should qualify encryption scope as records and files encrypted before upload: %q", key, b.T(English, key))
		}
	}

	// Every plans.* key rendered by internal/screens/plans.go must be listed here
	// so no unreviewed promise can be added silently.
	plansKeyRe := regexp.MustCompile(`uistate\.T\("(plans\.[^"]+)"`)
	knownPlansKeys := map[string]string{
		"plans.pageTitle":      "page heading",
		"plans.currentPlan":    "free/local state label",
		"plans.currentCloud":   "active subscription state label",
		"plans.freeTitle":      "free tier heading",
		"plans.freeTagline":    "local-first app summary",
		"plans.freePrice":      "free tier price ($0)",
		"plans.freeFeature1":   "budgets, goals, and reports routes",
		"plans.freeFeature2":   "planning, debt payoff, and insights routes",
		"plans.freeFeature3":   "client-side BYOK OpenAI setting",
		"plans.freeFeature4":   "no account required on device",
		"plans.cloudTitle":     "cloud tier heading",
		"plans.cloudTagline":   "multi-device sync (checked above)",
		"plans.cloudFeature1":  "everything in free",
		"plans.cloudFeature2":  "multi-device sync of encrypted records and files (checked above)",
		"plans.cloudTrust":     "cancellation, export, qualified encryption, local app (checked above)",
		"plans.orSelfHost":     "self-host server (cmd/cashflux-server/main.go)",
		"plans.manageSub":      "billing portal for active subscribers",
		"plans.startTrial":     "checkout CTA gated on billing.Offer and TrialDays > 0 (#638/#639)",
		"plans.cloudTrialDays": "trial note formatted from server Offer.TrialDays (#638)",
		"plans.priceAnnual":    "annual price formatted from server Offer.Year (#638)",
		"plans.priceMonthly":   "monthly price formatted from server Offer.Month (#638)",
		"plans.orMonthly":      "monthly price label gated on billing.Offer (#638)",
	}
	plansSrc := readRepoFile(t, "internal/screens/plans.go")
	for _, m := range plansKeyRe.FindAllStringSubmatch(plansSrc, -1) {
		if _, ok := knownPlansKeys[m[1]]; !ok {
			t.Errorf("internal/screens/plans.go renders %q without a keeper entry in TestPlansAndCloudCopyMatchesWhatTheAppDoes", m[1])
		}
	}

	// Prices and trial lengths come only from the server offer, never hardcoded in copy (#638).
	hardcodedOffer := []string{"$34.99", "$3.99", "14-day", "14 days"}
	for key, val := range english {
		if !strings.HasPrefix(key, "plans.") && !strings.HasPrefix(key, "cloud.") && !strings.HasPrefix(key, "settings.cloud") {
			continue
		}
		lower := strings.ToLower(val)
		for _, bad := range hardcodedOffer {
			if strings.Contains(lower, bad) {
				t.Errorf("copy key %q hardcodes offer value %q: %q", key, bad, val)
			}
		}
	}
}

func readRepoFile(t *testing.T, rel string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", filepath.FromSlash(rel)))
	if err != nil {
		t.Fatalf("read %s: %v", rel, err)
	}
	return string(data)
}
