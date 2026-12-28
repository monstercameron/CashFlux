// SPDX-License-Identifier: MIT

package notifyfeed

import (
	"cmp"
	"maps"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/notify"
)

// answerDays is how long what somebody did with an alert is remembered after its reason has ended. It is as
// long as a change can be undone from Activity.
const answerDays = 90

// Answer is what somebody did with an alert that is not in the list: they dismissed it, or its reason ended
// after they read it or put it off. DueAt and Amount are what it was about at that time.
type Answer struct {
	ID        string `json:"id"`
	Dismissed bool   `json:"dismissed,omitempty"`
	Read      bool   `json:"read,omitempty"`
	// SnoozedUntil is as in Item.
	SnoozedUntil int64 `json:"snoozedUntil,omitempty"`
	// At is when the alert was raised, and Severity how severe it was.
	At       int64        `json:"at,omitempty"`
	Severity string       `json:"severity,omitempty"`
	DueAt    int64        `json:"dueAt,omitempty"`
	Amount   *money.Money `json:"amount,omitempty"`
	// Ended is when a check no longer found the reason, in Unix seconds, or zero while it does.
	Ended int64 `json:"ended,omitempty"`
}

// Same reports whether two answers are the same in every part.
func (a Answer) Same(b Answer) bool {
	about := a.isAbout(b.DueAt, b.Amount)
	a.DueAt, a.Amount, b.DueAt, b.Amount = 0, nil, 0, nil
	return about && a == b
}

// isAbout reports whether the answer was given for this due date and this amount.
func (a Answer) isAbout(due int64, amount *money.Money) bool {
	if a.DueAt != due || (a.Amount == nil) != (amount == nil) {
		return false
	}
	return amount == nil || *a.Amount == *amount
}

// Answers holds answers by the id of their alert.
type Answers map[string]Answer

// List returns the answers in the order of their ids, as they are stored.
func (a Answers) List() []Answer {
	list := slices.AppendSeq(make([]Answer, 0, len(a)), maps.Values(a))
	slices.SortFunc(list, func(x, y Answer) int { return cmp.Compare(x.ID, y.ID) })
	return list
}

// Dismiss remembers that somebody took the alert off the list. One that they put back and dismissed again
// before a check is about what the last check found.
func (a Answers) Dismiss(item Item) {
	answer := answerTo(item)
	answer.Dismissed = true
	if before, again := a[item.ID]; again {
		answer.DueAt, answer.Amount = before.DueAt, before.Amount
	}
	a[item.ID] = answer
}

func answerTo(item Item) Answer {
	return Answer{
		ID: item.ID, Read: item.Read, SnoozedUntil: item.SnoozedUntil, At: item.At,
		Severity: item.Severity, DueAt: item.DueAt, Amount: item.Amount,
	}
}

// leave takes an alert off the list whose reason has ended.
func (a Answers) leave(item Item, now time.Time) {
	if !item.Read && item.SnoozedUntil <= now.Unix() {
		return
	}
	a[item.ID] = answerTo(item)
}

// follow keeps what a dismissed alert is about in step with its reason while that holds.
func (a Answers) follow(c notify.Candidate) {
	answer := a[c.ID()]
	answer.ID, answer.Dismissed, answer.Ended = c.ID(), true, 0
	answer.DueAt, answer.Amount = seconds(c.Due), c.Amount
	a[answer.ID] = answer
}

// back returns what was done with the same alert before its reason ended. One with another due date or
// another amount is a new alert, and what was done with the earlier one is forgotten.
func (a Answers) back(c notify.Candidate) (Answer, bool) {
	answer, ok := a[c.ID()]
	if !ok {
		return Answer{}, false
	}
	if answer.Dismissed && answer.isAbout(seconds(c.Due), c.Amount) {
		answer.Ended = 0
		a[answer.ID] = answer
		return answer, true
	}
	delete(a, answer.ID)
	return answer, answer.isAbout(seconds(c.Due), c.Amount)
}

// age notes which reasons have ended, and forgets the answers that no Undo can need any more.
func (a Answers) age(current map[string]notify.Candidate, now time.Time) {
	for id, answer := range a {
		if _, holds := current[id]; holds {
			continue
		}
		if answer.Ended == 0 {
			answer.Ended = now.Unix()
			a[id] = answer
		}
		if now.Unix()-answer.Ended > answerDays*24*60*60 {
			delete(a, id)
		}
	}
}
