// SPDX-License-Identifier: MIT

// Package notifyfeed decides which alerts a household has: Find looks for things worth knowing in
// the data, and Reconcile turns what it found into the list of alerts that is stored.
package notifyfeed

import (
	"cmp"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/copytext"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/notify"
)

// Item is one stored alert.
type Item struct {
	ID string `json:"id"`
	// Title and Body are the English source text, for readers without a catalog.
	Title string `json:"title"`
	Body  string `json:"body,omitempty"`
	// At is when the alert was raised, in Unix seconds.
	At   int64 `json:"at"`
	Read bool  `json:"read,omitempty"`
	// Severity is "info", "warning" or "critical". Empty means info.
	Severity string `json:"severity,omitempty"`
	// SnoozedUntil hides the alert until then, in Unix seconds.
	SnoozedUntil int64 `json:"snoozedUntil,omitempty"`
	// DueAt is midnight UTC of the day something is due, in Unix seconds, or zero.
	DueAt int64 `json:"dueAt,omitempty"`
	// From and To are midnight UTC of the first and the last day a summary is about, or zero.
	From int64 `json:"from,omitempty"`
	To   int64 `json:"to,omitempty"`
	// Amount is what the alert is about, as of the last check. Alerts of older versions lack it.
	Amount *money.Money `json:"amount,omitempty"`
	// TitleText and BodyText are the same texts with their key, so that they can be shown in a
	// language chosen later. Old alerts lack them.
	TitleText copytext.Text `json:"titleT,omitempty"`
	BodyText  copytext.Text `json:"bodyT,omitempty"`
	// Reason is why the alert was raised, in the figures of that moment.
	Reason notify.Reason `json:"reason,omitempty"`
	// MemberID is whose alert it is. Empty means everyone's.
	MemberID string `json:"memberId,omitempty"`
	// Subject is what a later alert of the same rule replaces this one for.
	Subject string `json:"subject,omitempty"`
}

// Rule returns the id of the rule that raised the alert, or "" for alerts from elsewhere.
func (i Item) Rule() string {
	rule, _, ok := strings.Cut(i.ID, "@")
	if !ok {
		return ""
	}
	return rule
}

// Limit is how many alerts about things that happened are kept.
const Limit = 50

// Kept is what is stored about alerts from one check to the next.
type Kept struct {
	// Items is the list, newest first.
	Items []Item
	// Delivered remembers which findings were raised, so that one the person dismissed stays away
	// for as long as it holds.
	Delivered notify.DeliveredLog
	// Answers remembers what was done with alerts that are not in the list.
	Answers Answers
}

// Outcome is what a check changes.
type Outcome struct {
	Kept
	// Raised holds the alerts the person has not been told about before.
	Raised []Item
}

// Reconcile brings the stored alerts in step with what Find found.
//
// A finding is raised once. While it holds, dismissing it is final. When it no longer holds, its
// alert goes, and it is raised again if it comes back. When it comes back with the same due date and
// the same amount, as an Undo does it, then what was done with the alert still counts: a dismissed one
// stays away, and one that was read or put off is so again. Alerts about something
// that happened stay until the person removes them or the thing itself is deleted; while it is recent they
// say what holds now (see Found.holds).
func Reconcile(kept Kept, found Found, enabled func(ruleID string) bool, now time.Time) Outcome {
	current := make(map[string]notify.Candidate, len(found.Candidates))
	for _, c := range found.Candidates {
		current[c.ID()] = c
	}
	out := Outcome{Kept: Kept{Delivered: notify.NewDeliveredLog(), Answers: Answers{}}}
	maps.Copy(out.Answers, kept.Answers)
	for id := range kept.Delivered {
		if !found.holds(id, current) {
			continue
		}
		out.Delivered.Mark(id)
		if c, ok := current[id]; ok {
			out.Answers.follow(c)
		}
	}
	gone := make(map[string]Item)
	for _, item := range kept.Items {
		delete(out.Answers, item.ID)
		rule := item.Rule()
		if rule != "" && known(rule) && !found.stands(item, current) {
			if item.Subject != "" {
				gone[rule+"@"+item.Subject] = item
			}
			out.Answers.leave(item, now)
			continue
		}
		out.Delivered.Mark(item.ID)
		if c, ok := current[item.ID]; ok && follow(&item, c, now) {
			out.Raised = append(out.Raised, item)
		}
		out.Items = append(out.Items, item)
	}
	for _, c := range found.Candidates {
		id := c.ID()
		if !enabled(c.RuleID) || out.Delivered.Has(id) {
			continue
		}
		out.Delivered.Mark(id)
		answer, answered := out.Answers.back(c)
		if answered && answer.Dismissed {
			continue
		}
		item := NewItem(c, now)
		if answered && Rank(item.Severity) <= Rank(answer.Severity) {
			item.Read, item.SnoozedUntil, item.At = answer.Read, answer.SnoozedUntil, answer.At
		} else if before, ok := gone[c.RuleID+"@"+c.Subject]; ok && Rank(item.Severity) <= Rank(before.Severity) {
			// A weekly nudge about an account the person snoozed for a month stays snoozed.
			item.SnoozedUntil = before.SnoozedUntil
		}
		if item.SnoozedUntil <= now.Unix() {
			item.SnoozedUntil = 0
			if !item.Read {
				out.Raised = append(out.Raised, item)
			}
		}
		out.Items = append(out.Items, item)
	}
	out.Answers.age(current, now)
	slices.SortStableFunc(out.Items, NewestFirst)
	out.Items = Trim(out.Items)
	return out
}

// Trim keeps the most severe and then the newest alerts about things that happened when there are more
// than Limit. The others say what is so now and go by themselves, so none of them may be missing.
func Trim(items []Item) []Item {
	count := 0
	for _, i := range items {
		if rule := i.Rule(); !known(rule) || notify.Lasting(rule) {
			count++
		}
	}
	if count <= Limit {
		return items
	}
	ranked := make([]Item, 0, count)
	for _, i := range items {
		if rule := i.Rule(); !known(rule) || notify.Lasting(rule) {
			ranked = append(ranked, i)
		}
	}
	slices.SortStableFunc(ranked, func(a, b Item) int {
		return cmp.Or(cmp.Compare(Rank(b.Severity), Rank(a.Severity)), cmp.Compare(b.At, a.At))
	})
	drop := make(map[string]bool, len(ranked)-Limit)
	for _, item := range ranked[Limit:] {
		drop[item.ID] = true
	}
	out := make([]Item, 0, len(items)-len(drop))
	for _, i := range items {
		if !drop[i.ID] {
			out = append(out, i)
		}
	}
	return out
}

// NewestFirst orders alerts by when they were raised.
func NewestFirst(a, b Item) int { return cmp.Compare(b.At, a.At) }

// Rank orders severities, higher being more severe.
func Rank(severity string) int {
	switch severity {
	case "critical":
		return 3
	case "warning":
		return 2
	default:
		return 1
	}
}

// NewItem returns the alert a finding becomes.
func NewItem(c notify.Candidate, now time.Time) Item {
	item := Item{
		ID: c.ID(), At: now.Unix(), Severity: c.Severity.String(), Reason: c.Reason,
		MemberID: c.MemberID, Subject: c.Subject,
	}
	item.say(c)
	return item
}

func (i *Item) say(c notify.Candidate) {
	i.Title, i.TitleText = c.Title.String(), c.Title
	i.Body, i.BodyText = c.Body.String(), c.Body
	i.Amount = c.Amount
	i.DueAt, i.From, i.To = seconds(c.Due), seconds(c.From), seconds(c.To)
}

// seconds returns a day as it is stored: zero for none.
func seconds(day time.Time) int64 {
	if day.IsZero() {
		return 0
	}
	return day.Unix()
}

// follow updates an alert whose finding still holds, so that it never shows a figure of an earlier
// day, and reports whether it became more severe, in which case it counts as new again.
func follow(item *Item, c notify.Candidate, now time.Time) bool {
	item.MemberID, item.Subject = c.MemberID, c.Subject
	item.say(c)
	item.Reason = c.Reason
	worse := Rank(c.Severity.String()) > Rank(item.Severity)
	item.Severity = c.Severity.String()
	if worse {
		item.Read, item.SnoozedUntil, item.At = false, 0, now.Unix()
	}
	return worse
}

func known(ruleID string) bool {
	switch ruleID {
	case notify.RuleMissingRate,
		notify.RuleBillDue,
		notify.RuleBudget,
		notify.RuleStale,
		notify.RuleDigest,
		notify.RuleBackup,
		notify.RuleLarge,
		notify.RuleLowBalance,
		notify.RulePaycheck,
		notify.RuleUnusual,
		notify.RuleTaskReminder:
		return true
	}
	return false
}
