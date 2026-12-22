// SPDX-License-Identifier: MIT

// Package notifyfeed decides which alerts a household has: Find looks for things worth knowing in
// the data, and Reconcile turns what it found into the list of alerts that is stored.
package notifyfeed

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/copytext"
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

// Limit is how many alerts are kept.
const Limit = 50

// Outcome is what a check changes.
type Outcome struct {
	// Items is the new list, newest first.
	Items []Item
	// Delivered remembers which findings were raised, so that one the person dismissed stays away
	// for as long as it holds.
	Delivered notify.DeliveredLog
	// Raised holds the alerts the person has not been told about before.
	Raised []Item
}

// Reconcile brings the stored alerts in step with what Find found.
//
// A finding is raised once. While it holds, dismissing it is final. When it no longer holds, its
// alert goes and it is forgotten, so it is raised again if it comes back. Alerts about something
// that happened stay until the person removes them or the thing itself is deleted.
func Reconcile(items []Item, delivered notify.DeliveredLog, found Found, enabled func(ruleID string) bool, now time.Time) Outcome {
	current := make(map[string]notify.Candidate, len(found.Candidates))
	for _, c := range found.Candidates {
		current[c.ID()] = c
	}
	out := Outcome{Delivered: notify.NewDeliveredLog()}
	for id := range delivered {
		if found.holds(id, current) {
			out.Delivered.Mark(id)
		}
	}
	gone := make(map[string]Item)
	for _, item := range items {
		rule := item.Rule()
		if rule != "" && known(rule) && !found.holds(item.ID, current) {
			if item.Subject != "" {
				gone[rule+"@"+item.Subject] = item
			}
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
		item := NewItem(c, now)
		// A weekly nudge about an account the person snoozed for a month stays snoozed.
		if before, ok := gone[c.RuleID+"@"+c.Subject]; ok && Rank(item.Severity) <= Rank(before.Severity) {
			item.SnoozedUntil = before.SnoozedUntil
		}
		if item.SnoozedUntil <= now.Unix() {
			item.SnoozedUntil = 0
			out.Raised = append(out.Raised, item)
		}
		out.Items = append(out.Items, item)
	}
	slices.SortStableFunc(out.Items, NewestFirst)
	out.Items = Trim(out.Items)
	return out
}

// Trim keeps the most severe and then the newest alerts when there are more than Limit.
func Trim(items []Item) []Item {
	if len(items) <= Limit {
		return items
	}
	ranked := slices.Clone(items)
	slices.SortStableFunc(ranked, func(a, b Item) int {
		return cmp.Or(cmp.Compare(Rank(b.Severity), Rank(a.Severity)), cmp.Compare(b.At, a.At))
	})
	drop := make(map[string]bool)
	for _, item := range ranked[Limit:] {
		drop[item.ID] = true
	}
	return slices.DeleteFunc(slices.Clone(items), func(i Item) bool { return drop[i.ID] })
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
	if !c.Due.IsZero() {
		i.DueAt = c.Due.Unix()
	}
}

// follow updates an alert whose finding still holds and reports whether it became more severe, in
// which case it counts as new again.
func follow(item *Item, c notify.Candidate, now time.Time) bool {
	item.MemberID, item.Subject = c.MemberID, c.Subject
	if !c.Due.IsZero() {
		item.say(c)
	}
	worse := Rank(c.Severity.String()) > Rank(item.Severity)
	item.Severity = c.Severity.String()
	if worse {
		item.say(c)
		item.Reason, item.Read, item.SnoozedUntil, item.At = c.Reason, false, 0, now.Unix()
	}
	return worse
}

func known(ruleID string) bool {
	if ruleID == notify.RuleMissingRate {
		return true
	}
	return slices.ContainsFunc(notify.DefaultRules(), func(r notify.Rule) bool { return r.ID == ruleID })
}
