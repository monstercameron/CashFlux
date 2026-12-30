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

// Answer is what somebody did with an alert that is not in the list: they dismissed it, or it left the list
// after they read it or put it off, because its reason ended or there was no room for it. DueAt and Amount
// are what it was about at that time.
type Answer struct {
	ID        string `json:"id"`
	Dismissed bool   `json:"dismissed,omitempty"`
	// DismissedAt is when that was, in Unix seconds, and zero when an earlier version noted it.
	DismissedAt int64 `json:"dismissedAt,omitempty"`
	Read        bool  `json:"read,omitempty"`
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
func (a Answers) Dismiss(item Item, now time.Time) {
	answer := answerTo(item)
	answer.Dismissed, answer.DismissedAt = true, now.Unix()
	if before, again := a[item.ID]; again {
		answer.DueAt, answer.Amount = before.DueAt, before.Amount
	}
	a[item.ID] = answer
}

// refused returns when the alert was dismissed, and the zero time when it was not. An earlier version noted only when
// the alert was raised.
func (a Answer) refused() time.Time {
	at := cmp.Or(a.DismissedAt, a.At)
	if !a.Dismissed || at == 0 {
		return time.Time{}
	}
	return time.Unix(at, 0)
}

// LastRefused returns the answer to the alert of a rule that was dismissed last, and the zero value for none. One in
// items was put back.
func (a Answers) LastRefused(ruleID string, items []Item) Answer {
	var last Answer
	for _, answer := range a.List() {
		if (Item{ID: answer.ID}).Rule() == ruleID && answer.refused().After(last.refused()) &&
			!slices.ContainsFunc(items, func(item Item) bool { return item.ID == answer.ID }) {
			last = answer
		}
	}
	return last
}

func answerTo(item Item) Answer {
	return Answer{
		ID: item.ID, Read: item.Read, SnoozedUntil: item.SnoozedUntil, At: item.At,
		Severity: item.Severity, DueAt: item.DueAt, Amount: item.Amount,
	}
}

// Leave remembers what was done with an alert that leaves the list without being dismissed: its reason has
// ended, or there was no room for it.
func (a Answers) Leave(item Item, now time.Time) {
	if !item.Read && item.SnoozedUntil <= now.Unix() {
		return
	}
	a[item.ID] = answerTo(item)
}

// Trim keeps the most severe and then the newest alerts about things that happened when there are more
// than Limit, and remembers what was done with the others. Those that say what is so now go by themselves,
// so none of them may be missing. Which ones it keeps does not depend on the order they come in.
func (a Answers) Trim(items []Item, now time.Time) []Item {
	var happened []Item
	for _, item := range items {
		if rule := item.Rule(); !known(rule) || notify.Lasting(rule) {
			happened = append(happened, item)
		}
	}
	if len(happened) <= Limit {
		return items
	}
	slices.SortFunc(happened, func(x, y Item) int {
		return cmp.Or(cmp.Compare(Rank(y.Severity), Rank(x.Severity)), NewestFirst(x, y), cmp.Compare(x.ID, y.ID))
	})
	drop := make(map[string]bool, len(happened)-Limit)
	for _, item := range happened[Limit:] {
		drop[item.ID] = true
		a.Leave(item, now)
	}
	return slices.DeleteFunc(slices.Clone(items), func(item Item) bool { return drop[item.ID] })
}

// follow keeps what an answer is about in step with the reason of its alert while that holds. The alert was
// raised and is not in the list. One about something that is so now was dismissed then, also when an older
// version of the app did it, which gave no answer. One about something that happened may have had no room:
// see Trim.
func (a Answers) follow(c notify.Candidate) {
	answer, given := a[c.ID()]
	lasting := notify.Lasting(c.RuleID)
	if lasting && !given {
		return
	}
	answer.ID, answer.Dismissed, answer.Ended = c.ID(), answer.Dismissed || !lasting, 0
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

// age notes which reasons have ended, and forgets the answers that no Undo can need any more. The last dismissal of a
// reminder to back up stays, because the next one counts from it.
func (a Answers) age(current map[string]notify.Candidate, now time.Time) {
	refused := a.LastRefused(notify.RuleBackup, nil).ID
	for id, answer := range a {
		if _, holds := current[id]; holds {
			continue
		}
		if answer.Ended == 0 {
			answer.Ended = now.Unix()
			a[id] = answer
		}
		if id != refused && now.Unix()-answer.Ended > answerDays*24*60*60 {
			delete(a, id)
		}
	}
}
