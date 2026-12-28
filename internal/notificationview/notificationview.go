// SPDX-License-Identifier: MIT

// Package notificationview sorts, counts and groups stored alerts for display.
package notificationview

import (
	"cmp"
	"slices"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/notify"
	"github.com/monstercameron/CashFlux/internal/notifyfeed"
)

// NeedsAttention reports whether an alert asks for a decision or an action. The others are only
// worth keeping an eye on.
func NeedsAttention(item notifyfeed.Item) bool { return notifyfeed.Rank(item.Severity) > 1 }

// Visible returns the alerts that are not snoozed at now, in Unix seconds.
func Visible(items []notifyfeed.Item, now int64) []notifyfeed.Item {
	return slices.DeleteFunc(slices.Clone(items), func(i notifyfeed.Item) bool { return i.SnoozedUntil > now })
}

// Filter selects a triage bucket, household member and optional severity.
// "watching" selects informational items; every other View selects attention.
type Filter struct{ View, MemberID, Severity string }

// Select returns the visible alerts a filter lets through. Everyone's alerts pass for every
// member: something nobody was assigned to must not go unseen.
func Select(items []notifyfeed.Item, now int64, f Filter) []notifyfeed.Item {
	return slices.DeleteFunc(Visible(items, now), func(i notifyfeed.Item) bool {
		severity := cmp.Or(i.Severity, "info")
		return NeedsAttention(i) == (f.View == ViewWatching) ||
			(f.MemberID != "" && i.MemberID != "" && i.MemberID != f.MemberID) ||
			(f.Severity != "" && f.Severity != severity)
	})
}

// urgentOrder puts urgent (critical) alerts in Home's order: overdrawn account, one that runs short, late bill,
// card over its limit, overspent budget, late to-do; any other kind follows.
var urgentOrder = []string{
	notify.RuleLowBalance,
	notify.RuleRunsShort,
	notify.RuleBillDue,
	notify.RuleOverLimit,
	notify.RuleBudget,
	notify.RuleTaskReminder,
}

func urgentRank(rule string) int {
	if i := slices.Index(urgentOrder, rule); i >= 0 {
		return i
	}
	return len(urgentOrder)
}

// SortForAttention puts the most severe first. Among urgent (critical) alerts it orders by kind
// first in Home's order (see urgentOrder), then by due day, then the
// largest amount, and then newest first. Within other severities, something with a due day comes
// before something without.
func SortForAttention(items []notifyfeed.Item, rates currency.Rates) {
	critical := notifyfeed.Rank("critical")
	slices.SortStableFunc(items, func(a, b notifyfeed.Item) int {
		ra, rb := notifyfeed.Rank(a.Severity), notifyfeed.Rank(b.Severity)
		if c := cmp.Compare(rb, ra); c != 0 {
			return c
		}
		if ra == critical {
			if c := cmp.Compare(urgentRank(a.Rule()), urgentRank(b.Rule())); c != 0 {
				return c
			}
		}
		if (a.DueAt > 0) != (b.DueAt > 0) {
			return cmp.Compare(b.DueAt, a.DueAt)
		}
		larger := 0
		if ra == critical {
			larger = rates.LargerFirst(amountOf(a), amountOf(b))
		}
		return cmp.Or(cmp.Compare(a.DueAt, b.DueAt), larger, cmp.Compare(b.At, a.At))
	})
}

// amountOf is what an alert is about, and nothing for one without an amount.
func amountOf(item notifyfeed.Item) money.Money {
	if item.Amount == nil {
		return money.Money{}
	}
	return *item.Amount
}

// Counts describes the currently selected bucket before severity filtering.
type Counts struct{ Critical, Warning, Info, Unread, New int }

// Count tallies visible items without allocating intermediate unread/new lists.
func Count(items []notifyfeed.Item, lastSeen int64) Counts {
	var c Counts
	for _, it := range items {
		switch it.Severity {
		case "critical":
			c.Critical++
		case "warning":
			c.Warning++
		default:
			c.Info++
		}
		if !it.Read {
			c.Unread++
		}
		if it.At > lastSeen {
			c.New++
		}
	}
	return c
}

// Group is one render entry. Kind is empty for an individual item. Grouped
// entries carry all items in their existing attention order and appear where
// their first item appeared; critical items disqualify the entire rule kind.
type Group struct {
	Kind  string
	Items []notifyfeed.Item
}

// Key identifies an entry across removals and filter changes, preserving a
// group's expansion state without moving it to the next rendered group.
func (g Group) Key() string {
	if g.Kind != "" {
		return "group:" + g.Kind
	}
	if len(g.Items) > 0 {
		return "item:" + g.Items[0].ID
	}
	return ""
}

// GroupItems collapses kinds at or above minimum unless any item is critical.
// minimum <= 0 disables grouping. The input order and storage are untouched.
func GroupItems(items []notifyfeed.Item, minimum int) []Group {
	type tally struct {
		count    int
		critical bool
	}
	counts := make(map[string]tally)
	for _, it := range items {
		k := it.Rule()
		if k == "" {
			continue
		}
		c := counts[k]
		c.count++
		c.critical = c.critical || it.Severity == "critical"
		counts[k] = c
	}
	out := make([]Group, 0, len(items))
	positions := make(map[string]int)
	for _, it := range items {
		k := it.Rule()
		c := counts[k]
		if minimum <= 0 || k == "" || c.count < minimum || c.critical {
			out = append(out, Group{Items: []notifyfeed.Item{it}})
			continue
		}
		if pos, ok := positions[k]; ok {
			out[pos].Items = append(out[pos].Items, it)
			continue
		}
		positions[k] = len(out)
		out = append(out, Group{Kind: k, Items: make([]notifyfeed.Item, 0, c.count)})
		out[len(out)-1].Items = append(out[len(out)-1].Items, it)
	}
	return out
}
