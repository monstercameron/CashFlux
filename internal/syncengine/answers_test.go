// SPDX-License-Identifier: MIT

package syncengine

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/money"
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
				ok, err := mergeAnswers(out, value(tc.before), value(sides[0]), value(sides[1]), map[string]bool{rent: tc.listed})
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
