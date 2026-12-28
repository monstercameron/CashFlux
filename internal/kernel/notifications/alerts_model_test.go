// SPDX-License-Identifier: MIT

package notifications_test

import (
	"encoding/json"
	"maps"
	"math/rand/v2"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/notifications"
	"github.com/monstercameron/CashFlux/internal/notifyfeed"
	"github.com/monstercameron/CashFlux/internal/settings"
)

// These tests walk formal/notifications/Alerts.tla alongside internal/kernel/notifications and
// internal/notifyfeed.Reconcile. They verify both randomized traces (including initial alerts from
// an older version standing in the feed without being in the delivered list) and every guard tested
// by Alerts.*.broken.cfg:
//   - LogCheck     (Alerts.no-list.broken.cfg)
//   - LogForgets   (Alerts.never-forgets.broken.cfg)
//   - LogDismissal (Alerts.unlisted-dismissal.broken.cfg)
//   - LogAnswers   (Alerts.forgets-answers.broken.cfg)
//   - LogFigure    (Alerts.any-figure.broken.cfg)

const (
	alertsFeedKey      = "cashflux:notify:feed"
	alertsDeliveredKey = "cashflux:notify:delivered"
)

// alertsFindings are the three independent, toggleable non-lasting findings matching
// Findings = {a, b, c} in formal/notifications/Alerts.tla.
var alertsFindings = []string{bill, call, low}

// alertsFixture builds a household whose only possible findings are alertsFindings, with each
// toggled according to initialHolds, with figure 1. If legacyAlert is non-empty, it is pre-seeded in the feed
// without being in delivered, matching Init of formal/notifications/Alerts.tla.
func alertsFixture(t *testing.T, initialHolds map[string]bool, legacyAlert string) (*kerneltest.Fixture, notifications.API) {
	t.Helper()
	f := kerneltest.New(t, func(c *kernel.Config) {
		c.Reactions, c.Invariants = notifications.Reactions(), notifications.Invariants()
	})
	f.Store.Write(t, "settings", "app", settings.Settings{BaseCurrency: "USD"})
	f.Store.Write(t, "settingskv", "cashflux:lastBackupAt", "2026-03-10T10:00:00Z")
	kerneltest.Seed(t, f, kernel.Members, domain.Member{ID: "ana", Name: "Ana"}, domain.Member{ID: "ben", Name: "Ben"})

	bal := usd(500000)
	if initialHolds[low] {
		bal = usd(5000)
	}
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "checking", Name: "Checking", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD", OpeningBalance: bal, BalanceAsOf: day(time.March, 18)},
		domain.Account{ID: "savings", Name: "Savings", Type: domain.TypeSavings, Class: domain.ClassAsset, Currency: "USD", OpeningBalance: usd(2000000), BalanceAsOf: day(time.March, 18)})

	if initialHolds[bill] {
		kerneltest.Seed(t, f, kernel.Recurring, domain.Recurring{
			ID: "rent", Label: "Rent", AccountID: "savings", Amount: usd(-90000),
			Cadence: domain.CadenceMonthly, NextDue: day(time.March, 20),
		})
	}
	taskStatus := domain.StatusDone
	if initialHolds[call] {
		taskStatus = domain.StatusOpen
	}
	kerneltest.Seed(t, f, kernel.Tasks, domain.Task{
		ID: "call", Title: "Call", Status: taskStatus, Due: day(time.March, 18),
		ReminderLeadDays: 1, MemberID: "ben",
	})

	if legacyAlert != "" {
		sev := "warning"
		if legacyAlert == call {
			sev = "critical"
		}
		item := notifyfeed.Item{ID: legacyAlert, Title: "Legacy alert", At: kerneltest.Now.Add(-time.Hour).Unix(), Severity: sev}
		amount := usd(5000)
		switch legacyAlert {
		case bill:
			amount = usd(90000)
			item.Amount, item.DueAt = &amount, day(time.March, 20).Unix()
		case call:
			item.DueAt = day(time.March, 18).Unix()
		case low:
			item.Amount = &amount
		}
		raw, err := json.Marshal([]notifyfeed.Item{item})
		if err != nil {
			t.Fatal(err)
		}
		f.Store.Write(t, "appkv", alertsFeedKey, string(raw))
	}
	return f, notifications.New(f.Kernel)
}

// toggleFinding begins a finding with figure 1, or ends it.
func toggleFinding(t *testing.T, f *kerneltest.Fixture, id string, hold bool) {
	t.Helper()
	figure := 0
	if hold {
		figure = 1
	}
	changeFinding(t, f, id, figure)
}

// changeFinding executes Change(f) in formal/notifications/Alerts.tla through a real kernel command
// so tx.Version advances and the check cache observes the change. Figure 0 ends the finding; the others are
// its amount. A to-do has none, so its figure is always the same.
func changeFinding(t *testing.T, f *kerneltest.Fixture, id string, figure int) {
	hold := figure != 0
	t.Helper()
	_, err := f.Do(t.Context(), kernel.Command{Name: "test.change-finding", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		switch id {
		case bill:
			if hold {
				return kernel.Put(tx, kernel.Recurring, domain.Recurring{
					ID: "rent", Label: "Rent", AccountID: "savings", Amount: usd(-90000 * int64(figure)),
					Cadence: domain.CadenceMonthly, NextDue: day(time.March, 20),
				})
			}
			_, err := kernel.Delete(tx, kernel.Recurring, "rent")
			return err
		case call:
			task, err := kernel.Require(tx, kernel.Tasks, "call")
			if err != nil {
				return err
			}
			if hold {
				task.Status = domain.StatusOpen
			} else {
				task.Status = domain.StatusDone
			}
			return kernel.Put(tx, kernel.Tasks, task)
		case low:
			acc, err := kernel.Require(tx, kernel.Accounts, "checking")
			if err != nil {
				return err
			}
			if hold {
				acc.OpeningBalance = usd(5000 / int64(figure))
			} else {
				acc.OpeningBalance = usd(500000)
			}
			return kernel.Put(tx, kernel.Accounts, acc)
		default:
			t.Fatalf("unknown finding %q", id)
			return nil
		}
	}})
	if err != nil {
		t.Fatal(err)
	}
}

// readAlertsStorage decodes the raw feed and delivered log directly from appkv.
func readAlertsStorage(t *testing.T, f *kerneltest.Fixture) (feed []notifyfeed.Item, delivered map[string]bool) {
	t.Helper()
	delivered = map[string]bool{}
	dump := f.Store.Dump()["appkv"]
	if raw := dump[alertsFeedKey]; raw != "" {
		var text string
		if err := json.Unmarshal([]byte(raw), &text); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal([]byte(text), &feed); err != nil {
			t.Fatal(err)
		}
	}
	if raw := dump[alertsDeliveredKey]; raw != "" {
		var text string
		if err := json.Unmarshal([]byte(raw), &text); err != nil {
			t.Fatal(err)
		}
		var keys []string
		if err := json.Unmarshal([]byte(text), &keys); err != nil {
			t.Fatal(err)
		}
		for _, k := range keys {
			delivered[k] = true
		}
	}
	return feed, delivered
}

func sortedSetKeys(m map[string]bool) []string {
	var out []string
	for k, ok := range m {
		if ok {
			out = append(out, k)
		}
	}
	slices.Sort(out)
	return out
}

// TestAlertsFollowsTheSpecification walks Change, Check, Dismiss, and Restore of
// formal/notifications/Alerts.tla in randomized orders across 60 runs and verifies TypeOK,
// NoDuplicates, DismissedStaysAway, CheckIsComplete, and NothingGoesUntold after every step.
func TestAlertsFollowsTheSpecification(t *testing.T) {
	seen := map[string]int{}
	for run := range uint64(60) {
		rng := rand.New(rand.NewPCG(1302, run))

		holds := map[string]bool{}
		for _, id := range alertsFindings {
			if rng.IntN(2) == 1 {
				holds[id] = true
			}
		}
		legacy := ""
		if rng.IntN(2) == 1 {
			legacy = alertsFindings[rng.IntN(len(alertsFindings))]
		}
		f, n := alertsFixture(t, holds, legacy)

		standing := map[string]bool{}
		delivered := map[string]bool{}
		refused := map[string]bool{}
		told := map[string]bool{}
		answers := map[string]bool{}
		held := map[string]bool{}
		figure, about := map[string]int{bill: 1, call: 1, low: 1}, map[string]int{}
		if legacy != "" {
			standing[legacy] = true
			told[legacy] = true
			held[legacy] = true
		}
		fresh := false
		dismissed := map[string]notifications.Dismissed{}

		for step := range 30 {
			switch rng.IntN(8) {
			case 0, 1: // Change(f)
				id := alertsFindings[rng.IntN(len(alertsFindings))]
				switch next := 1 + rng.IntN(2); {
				case id == call:
					holds[id] = !holds[id]
				case holds[id] && next == figure[id]:
					holds[id] = false
				default:
					holds[id], figure[id] = true, next
				}
				if holds[id] {
					changeFinding(t, f, id, figure[id])
				} else {
					changeFinding(t, f, id, 0)
				}
				fresh = false
				seen["change"]++

			case 2, 3, 4: // Check
				res := check(t, n)

				kept := map[string]bool{}
				for id := range standing {
					if holds[id] {
						kept[id] = true
					}
				}
				known := map[string]bool{}
				for id := range delivered {
					if holds[id] {
						known[id] = true
					} else {
						seen["forgot"]++
					}
				}
				for id := range kept {
					known[id] = true
				}
				wantRaised := map[string]bool{}
				for id, on := range holds {
					if !on || kept[id] || known[id] {
						continue
					}
					if answers[id] && figure[id] == about[id] {
						known[id] = true
						seen["back the same"]++
						continue
					}
					if answers[id] {
						seen["back with another figure"]++
					}
					wantRaised[id] = true
				}
				same := func(id string) bool {
					return !holds[id] || held[id] || figure[id] == about[id]
				}
				if got, want := alertIDs(res.New), sortedSetKeys(wantRaised); !slices.Equal(got, want) {
					t.Fatalf("run %d step %d: Check raised %v, want %v", run, step, got, want)
				}

				for id := range refused {
					if !same(id) {
						delete(refused, id)
					}
				}
				nextTold := map[string]bool{}
				for id := range told {
					if same(id) {
						nextTold[id] = true
					}
				}
				for id := range standing {
					delete(answers, id)
				}
				standing = maps.Clone(kept)
				for id := range wantRaised {
					standing[id] = true
					delete(answers, id)
				}
				held = map[string]bool{}
				for id, on := range holds {
					if on {
						held[id], about[id] = true, figure[id]
					}
				}
				delivered = maps.Clone(known)
				for id := range wantRaised {
					delivered[id] = true
				}
				for id := range wantRaised {
					nextTold[id] = true
				}
				told = nextTold
				fresh = true
				seen["check"]++
				if len(wantRaised) > 0 {
					seen["raised"]++
				}

			case 5, 6: // Dismiss(f)
				present := sortedSetKeys(standing)
				if len(present) == 0 {
					// Dismissing an absent alert removes nothing and leaves feed/delivered unchanged.
					id := alertsFindings[rng.IntN(len(alertsFindings))]
					beforeFeed, beforeDelivered := readAlertsStorage(t, f)
					d, err := n.Dismiss(t.Context(), id)
					afterFeed, afterDelivered := readAlertsStorage(t, f)
					if err != nil || d.Count != 0 || len(afterFeed) != len(beforeFeed) || !reflect.DeepEqual(beforeDelivered, afterDelivered) {
						t.Fatalf("run %d step %d: Dismiss absent %s = %+v, %v", run, step, id, d, err)
					}
					seen["dismiss absent"]++
					break
				}
				id := present[rng.IntN(len(present))]
				wasUnlisted := !delivered[id]
				d, err := n.Dismiss(t.Context(), id)
				if err != nil || d.Count != 1 {
					t.Fatalf("run %d step %d: Dismiss(%s) = %+v, %v", run, step, id, d, err)
				}
				delete(standing, id)
				delivered[id] = true
				refused[id], answers[id] = true, true
				dismissed[id] = d
				fresh = false
				seen["dismiss"]++
				if wasUnlisted {
					seen["dismiss unlisted"]++
				}

			case 7: // Restore(f)
				candidates := sortedSetKeys(refused)
				if len(candidates) == 0 {
					continue
				}
				id := candidates[rng.IntN(len(candidates))]
				if _, err := n.Restore(t.Context(), dismissed[id]); err != nil {
					t.Fatalf("run %d step %d: Restore(%s): %v", run, step, id, err)
				}
				standing[id], held[id] = true, true
				delete(refused, id)
				fresh = false
				seen["restore"]++
			}

			// Verify stored state and all 5 invariants of Alerts.tla after every step.
			feed, storedDelivered := readAlertsStorage(t, f)
			feedSet := map[string]bool{}
			for _, item := range feed {
				// TypeOK: Standing \subseteq Findings
				if !slices.Contains(alertsFindings, item.ID) {
					t.Fatalf("run %d step %d: TypeOK violated: unexpected standing alert %q", run, step, item.ID)
				}
				feedSet[item.ID] = true
			}
			// NoDuplicates: Cardinality(Standing) = Len(feed)
			if len(feedSet) != len(feed) {
				t.Fatalf("run %d step %d: NoDuplicates violated: %d unique in %d feed items", run, step, len(feedSet), len(feed))
			}
			if !slices.Equal(sortedSetKeys(feedSet), sortedSetKeys(standing)) {
				t.Fatalf("run %d step %d: feed=%v, shadow standing=%v", run, step, sortedSetKeys(feedSet), sortedSetKeys(standing))
			}
			// TypeOK + exact match for delivered
			for id := range storedDelivered {
				if !slices.Contains(alertsFindings, id) {
					t.Fatalf("run %d step %d: TypeOK violated: unexpected delivered %q", run, step, id)
				}
			}
			if !slices.Equal(sortedSetKeys(storedDelivered), sortedSetKeys(delivered)) {
				t.Fatalf("run %d step %d: delivered=%v, shadow=%v", run, step, sortedSetKeys(storedDelivered), sortedSetKeys(delivered))
			}
			// Page agrees with standing alerts.
			shown := ids(page(t, n, notifications.Lens{}))
			slices.Sort(shown)
			if !slices.Equal(shown, sortedSetKeys(standing)) {
				t.Fatalf("run %d step %d: page shows %v, standing=%v", run, step, shown, sortedSetKeys(standing))
			}
			// DismissedStaysAway: refused \cap Standing = {}
			for id := range refused {
				if feedSet[id] {
					t.Fatalf("run %d step %d: DismissedStaysAway violated: %s is both refused and standing", run, step, id)
				}
			}
			// CheckIsComplete: fresh => Standing = holds \ refused
			if fresh {
				want := map[string]bool{}
				for id, on := range holds {
					if on && !refused[id] {
						want[id] = true
					}
				}
				if !slices.Equal(sortedSetKeys(feedSet), sortedSetKeys(want)) {
					t.Fatalf("run %d step %d: CheckIsComplete violated: standing=%v, want holds\\refused=%v",
						run, step, sortedSetKeys(feedSet), sortedSetKeys(want))
				}
			}
			// NothingGoesUntold: fresh => holds \subseteq told
			if fresh {
				for id, on := range holds {
					if on && !told[id] {
						t.Fatalf("run %d step %d: NothingGoesUntold violated: %s holds but was not told", run, step, id)
					}
				}
			}
		}
	}

	for _, kind := range []string{"change", "check", "raised", "forgot", "dismiss", "dismiss unlisted", "dismiss absent", "restore", "back the same", "back with another figure"} {
		if seen[kind] < 5 {
			t.Errorf("%q happened %d times, want at least 5", kind, seen[kind])
		}
	}
}

// TestAlertsGuardsMatchSpecification explicitly verifies every guard toggled off in
// formal/notifications/Alerts.*.broken.cfg.
func TestAlertsGuardsMatchSpecification(t *testing.T) {
	t.Run("LogCheck (Alerts.no-list.broken.cfg)", func(t *testing.T) {
		f, n := alertsFixture(t, map[string]bool{bill: true}, "")
		if got := alertIDs(check(t, n).New); !slices.Equal(got, []string{bill}) {
			t.Fatalf("first check raised %v, want [%s]", got, bill)
		}
		if d, err := n.Dismiss(t.Context(), bill); err != nil || d.Count != 1 {
			t.Fatalf("Dismiss = %+v, %v", d, err)
		}
		// Finding still holds: LogCheck must skip what is already in delivered.
		if got := alertIDs(check(t, n).New); len(got) != 0 {
			t.Fatalf("LogCheck violated: dismissed alert re-raised: %v", got)
		}
		if got := ids(page(t, n, notifications.Lens{})); len(got) != 0 {
			t.Fatalf("DismissedStaysAway violated: standing=%v", got)
		}
		_, del := readAlertsStorage(t, f)
		if !del[bill] {
			t.Fatal("dismissed holding alert was dropped from delivered")
		}
	})

	t.Run("LogForgets (Alerts.never-forgets.broken.cfg)", func(t *testing.T) {
		f, n := alertsFixture(t, map[string]bool{bill: true}, "")
		check(t, n)
		if _, err := n.Dismiss(t.Context(), bill); err != nil {
			t.Fatal(err)
		}
		// Finding stops holding, Check forgets it from delivered.
		toggleFinding(t, f, bill, false)
		check(t, n)
		_, del := readAlertsStorage(t, f)
		if del[bill] {
			t.Fatal("LogForgets violated: resolved finding stayed in delivered")
		}
		// It holds again with another amount: Check must raise it anew (CheckIsComplete + NothingGoesUntold).
		changeFinding(t, f, bill, 2)
		if got := alertIDs(check(t, n).New); !slices.Equal(got, []string{bill}) {
			t.Fatalf("LogForgets or LogFigure violated: returning finding raised %v, want [%s]", got, bill)
		}
		if got := ids(page(t, n, notifications.Lens{})); !slices.Equal(got, []string{bill}) {
			t.Fatalf("CheckIsComplete violated: standing=%v, want [%s]", got, bill)
		}
	})

	t.Run("LogAnswers (Alerts.forgets-answers.broken.cfg)", func(t *testing.T) {
		for _, id := range alertsFindings {
			f, n := alertsFixture(t, map[string]bool{id: true}, "")
			check(t, n)
			if _, err := n.Dismiss(t.Context(), id); err != nil {
				t.Fatal(err)
			}
			toggleFinding(t, f, id, false)
			check(t, n)
			toggleFinding(t, f, id, true)
			if got := alertIDs(check(t, n).New); len(got) != 0 {
				t.Errorf("%s came back the same and was raised: %v", id, got)
			}
			if got := ids(page(t, n, notifications.Lens{})); len(got) != 0 {
				t.Errorf("DismissedStaysAway violated: standing=%v", got)
			}
		}
	})

	t.Run("LogDismissal (Alerts.unlisted-dismissal.broken.cfg)", func(t *testing.T) {
		// Alert from an older version stands in feed without being in delivered, before any Check.
		f, n := alertsFixture(t, map[string]bool{low: true}, low)
		_, delBefore := readAlertsStorage(t, f)
		if delBefore[low] {
			t.Fatal("precondition: legacy alert should not be in delivered before Dismiss")
		}
		if d, err := n.Dismiss(t.Context(), low); err != nil || d.Count != 1 {
			t.Fatalf("Dismiss legacy alert = %+v, %v", d, err)
		}
		_, delAfter := readAlertsStorage(t, f)
		if !delAfter[low] {
			t.Fatal("LogDismissal violated: dismissing unlisted alert did not record it in delivered")
		}
		// Subsequent Check must NOT re-raise the dismissed legacy alert.
		if got := alertIDs(check(t, n).New); len(got) != 0 {
			t.Fatalf("LogDismissal violated: legacy dismissed alert re-raised by Check: %v", got)
		}
		if got := ids(page(t, n, notifications.Lens{})); len(got) != 0 {
			t.Fatalf("DismissedStaysAway violated: standing=%v", got)
		}
	})
}
