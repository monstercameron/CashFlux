// SPDX-License-Identifier: MIT

package syncengine

import (
	"fmt"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/notify"
	"github.com/monstercameron/CashFlux/internal/notifyfeed"
)

// What was done with an alert on one device is done on both, whichever device merges.
func TestAnswersToAlertsAreMerged(t *testing.T) {
	const rent = "default-bill-due@rent@2026-05-02"
	amount := func(minor int64) *money.Money { m := money.New(minor, "USD"); return &m }
	dismissed := notifyfeed.Answer{ID: rent, Dismissed: true, At: 10, DueAt: 50, Amount: amount(900)}
	read := notifyfeed.Answer{ID: rent, Read: true, At: 10, DueAt: 50, Amount: amount(900), Ended: 20}
	putOff := notifyfeed.Answer{ID: rent, SnoozedUntil: 70, At: 10, DueAt: 50, Amount: amount(900), Ended: 30}
	dearer := notifyfeed.Answer{ID: rent, Read: true, At: 40, DueAt: 50, Amount: amount(950), Ended: 45}
	with := func(a notifyfeed.Answer, change func(*notifyfeed.Answer)) notifyfeed.Answer { change(&a); return a }
	list := func(a ...notifyfeed.Answer) []notifyfeed.Answer { return append([]notifyfeed.Answer{}, a...) }

	for name, tc := range map[string]struct {
		before, a, b []notifyfeed.Answer
		listed       bool
		want         []notifyfeed.Answer
	}{
		"only one has it":           {nil, list(dismissed), nil, false, list(dismissed)},
		"one forgot it":             {list(dismissed), list(dismissed), nil, false, list()},
		"one lists the alert":       {nil, list(read), nil, true, list()},
		"read and put off":          {nil, list(read), list(putOff), false, list(with(putOff, func(a *notifyfeed.Answer) { a.Read = true }))},
		"dismissed and holds there": {nil, list(dismissed), list(read), false, list(with(dismissed, func(a *notifyfeed.Answer) { a.Read = true }))},
		"another amount came later": {nil, list(putOff), list(dearer), false, list(dearer)},
	} {
		t.Run(name, func(t *testing.T) {
			value := func(answers []notifyfeed.Answer) map[string]string {
				if answers == nil {
					return map[string]string{}
				}
				return map[string]string{alertAnswersKey: mustJSONString(t, answers)}
			}
			for _, sides := range [][2][]notifyfeed.Answer{{tc.a, tc.b}, {tc.b, tc.a}} {
				out := map[string]string{}
				ok, err := mergeAnswers(out, value(tc.before), value(sides[0]), value(sides[1]), map[string]bool{rent: tc.listed}, nil)
				if err != nil || !ok || out[alertAnswersKey] != mustJSONString(t, tc.want) {
					t.Errorf("got %s, %v, %v, want %s", out[alertAnswersKey], ok, err, mustJSONString(t, tc.want))
				}
			}
		})
	}

	damaged, fine := map[string]string{alertAnswersKey: "{"}, map[string]string{alertAnswersKey: "[]"}
	for _, sides := range [][3]map[string]string{{damaged, fine, fine}, {fine, damaged, fine}, {fine, fine, damaged}} {
		if _, ok, err := mergeAlertMaps(sides[0], sides[1], sides[2]); ok || err != nil {
			t.Errorf("a damaged value was merged: %v, %v", ok, err)
		}
	}
}

// Two devices with more alerts than there is room for end with the same ones, whichever merges, and then a
// check of the same payments changes nothing on either. What was dismissed on one stays away.
func TestTwoDevicesWithTooManyAlertsSettle(t *testing.T) {
	found := make([]notify.Candidate, 3*notifyfeed.Limit)
	for i := range found {
		amount := money.New(50000, "USD")
		found[i] = notify.Candidate{RuleID: notify.RuleLarge, Occurrence: fmt.Sprintf("txn:p%04d", i), Severity: notify.SeverityWarning, Amount: &amount}
	}
	at := time.Date(2026, time.May, 1, 9, 0, 0, 0, time.UTC)
	check := func(kept notifyfeed.Kept, found []notify.Candidate, at time.Time) notifyfeed.Kept {
		return notifyfeed.Reconcile(kept, notifyfeed.Found{Candidates: found}, func(string) bool { return true }, at).Kept
	}
	stored := func(kept notifyfeed.Kept) map[string]string {
		return map[string]string{
			alertFeedKey:      mustJSONString(t, kept.Items),
			alertDeliveredKey: mustJSONString(t, kept.Delivered.Keys()),
			alertAnswersKey:   mustJSONString(t, kept.Answers.List()),
		}
	}

	// Both have seen the first payments. One reads an alert and dismisses another, and the other one gets the rest.
	start := check(notifyfeed.Kept{Answers: notifyfeed.Answers{}}, found[:notifyfeed.Limit], at)
	here := check(start, found[:notifyfeed.Limit], at)
	dismissed, read := here.Items[0].ID, here.Items[1].ID
	here.Answers.Dismiss(here.Items[0], at)
	here.Items = here.Items[1:]
	here.Items[0].Read = true
	backwards := slices.Clone(found)
	slices.Reverse(backwards)
	there := check(start, backwards, at.Add(time.Hour))

	ours, ok, err := mergeAlertMaps(stored(start), stored(here), stored(there))
	if err != nil || !ok {
		t.Fatal(ok, err)
	}
	theirs, ok, err := mergeAlertMaps(stored(start), stored(there), stored(here))
	if err != nil || !ok || !maps.Equal(ours, theirs) {
		t.Fatalf("the devices differ: %v, %v\n%v\n%v", ok, err, ours, theirs)
	}

	merged := notifyfeed.Kept{Delivered: notify.NewDeliveredLog()}
	if merged.Items, ok = parseFeed(ours[alertFeedKey]); !ok || len(merged.Items) != notifyfeed.Limit {
		t.Fatalf("%d alerts, %v", len(merged.Items), ok)
	}
	if merged.Answers, ok = parseAnswers(ours[alertAnswersKey]); !ok || len(merged.Answers) != 2 || !merged.Answers[dismissed].Dismissed ||
		!merged.Answers[read].Read || merged.Answers[read].Dismissed {
		t.Fatalf("what was done: %+v, %v", merged.Answers, ok)
	}
	delivered, _ := parseStringList(ours[alertDeliveredKey])
	for _, id := range delivered {
		merged.Delivered.Mark(id)
	}
	for _, order := range [][]notify.Candidate{found, backwards} {
		if after := stored(check(merged, order, at.AddDate(0, 0, 1))); !maps.Equal(after, ours) {
			t.Errorf("a check of the same payments changed something:\n%v\n%v", after, ours)
		}
	}
}
