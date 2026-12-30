// SPDX-License-Identifier: MIT

package syncengine

import (
	"cmp"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/monstercameron/CashFlux/internal/notifyfeed"
)

// mergeAnswers puts what was done with alerts that are no longer listed into out. What one device has
// forgotten is forgotten, and an alert that is listed after all needs no answer. noRoom holds what was done with
// those that were listed until now, for which neither device has an answer.
func mergeAnswers(out, before, local, remote map[string]string, listed map[string]bool, noRoom notifyfeed.Answers) (bool, error) {
	if len(noRoom) == 0 && local[alertAnswersKey] == "" && remote[alertAnswersKey] == "" {
		return true, nil
	}
	was, ok := parseAnswers(before[alertAnswersKey])
	if !ok {
		return false, nil
	}
	here, ok := parseAnswers(local[alertAnswersKey])
	if !ok {
		return false, nil
	}
	there, ok := parseAnswers(remote[alertAnswersKey])
	if !ok {
		return false, nil
	}
	merged := notifyfeed.Answers{}
	for _, side := range []notifyfeed.Answers{here, there} {
		for id, answer := range side {
			mine, inHere := here[id]
			theirs, inThere := there[id]
			_, known := was[id]
			switch {
			case listed[id] || known && !(inHere && inThere):
			case inHere && inThere:
				merged[id] = mergeAnswer(mine, theirs)
			default:
				merged[id] = answer
			}
		}
	}
	for id, answer := range noRoom {
		if _, given := merged[id]; !given {
			merged[id] = answer
		}
	}
	raw, err := json.Marshal(merged.List())
	if err != nil {
		return false, fmt.Errorf("syncengine: marshal merged answers to alerts: %w", err)
	}
	out[alertAnswersKey] = string(raw)
	return true, nil
}

// mergeAnswer returns the answer that was given last, and counts what was done on either device.
func mergeAnswer(a, b notifyfeed.Answer) notifyfeed.Answer {
	if cmp.Or(newerEnd(a.Ended, b.Ended), cmp.Compare(a.At, b.At), cmp.Compare(a.DueAt, b.DueAt), cmp.Compare(minor(a), minor(b))) < 0 {
		a, b = b, a
	}
	if a.DueAt != b.DueAt || minor(a) != minor(b) {
		return a
	}
	a.Dismissed, a.Read = a.Dismissed || b.Dismissed, a.Read || b.Read
	a.SnoozedUntil, a.DismissedAt = max(a.SnoozedUntil, b.SnoozedUntil), max(a.DismissedAt, b.DismissedAt)
	return a
}

// newerEnd compares when two reasons ended. One that still holds, which is zero, is the newest.
func newerEnd(a, b int64) int {
	if a == 0 || b == 0 {
		return cmp.Compare(b, a)
	}
	return cmp.Compare(a, b)
}

func minor(a notifyfeed.Answer) int64 {
	if a.Amount == nil {
		return 0
	}
	return a.Amount.Amount
}

func parseAnswers(raw string) (notifyfeed.Answers, bool) {
	answers := notifyfeed.Answers{}
	if strings.TrimSpace(raw) == "" {
		return answers, true
	}
	var list []notifyfeed.Answer
	if err := json.Unmarshal([]byte(raw), &list); err != nil {
		return nil, false
	}
	for _, answer := range list {
		answers[answer.ID] = answer
	}
	return answers, true
}
