// SPDX-License-Identifier: MIT
package notificationview

import (
	"fmt"
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/notify"
	"github.com/monstercameron/CashFlux/internal/notifyfeed"
)

func feedIDs(items []notifyfeed.Item) []string {
	out := make([]string, len(items))
	for i, it := range items {
		out[i] = it.ID
	}
	return out
}

func TestSelect(t *testing.T) {
	items := []notifyfeed.Item{
		{ID: "snoozed", Title: "hidden", Severity: "critical", SnoozedUntil: 101},
		{ID: "first", Title: "shared", Severity: "warning", SnoozedUntil: 100},
		{ID: "same words", Title: "shared", Severity: "warning"},
		{ID: "a", Title: "mine", MemberID: "a", Severity: "critical"},
		{ID: "b", Title: "theirs", MemberID: "b", Severity: "warning"},
		{ID: "legacy", Title: "info"},
	}
	before := append([]notifyfeed.Item(nil), items...)
	for _, tc := range []struct {
		name string
		f    Filter
		want []string
	}{
		{"needs", Filter{}, []string{"first", "same words", "a", "b"}},
		{"member includes shared", Filter{MemberID: "a"}, []string{"first", "same words", "a"}},
		{"severity", Filter{Severity: "critical"}, []string{"a"}},
		{"watching legacy info", Filter{View: "watching", Severity: "info"}, []string{"legacy"}},
		{"combined", Filter{MemberID: "a", Severity: "warning"}, []string{"first", "same words"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := Select(items, 100, tc.f)
			if !reflect.DeepEqual(feedIDs(got), tc.want) {
				t.Fatalf("got %v want %v", feedIDs(got), tc.want)
			}
			if len(got) > 0 {
				got[0].Title = "changed"
			}
			if !reflect.DeepEqual(items, before) {
				t.Fatal("input mutated")
			}
		})
	}
}

func TestCount(t *testing.T) {
	items := []notifyfeed.Item{{Severity: "critical", At: 11}, {Severity: "warning", At: 10, Read: true}, {At: 9}}
	if got := Count(items, 10); got != (Counts{Critical: 1, Warning: 1, Info: 1, Unread: 2, New: 1}) {
		t.Fatalf("counts %+v", got)
	}
}

func TestGroupItems(t *testing.T) {
	items := []notifyfeed.Item{{ID: "a@1", Severity: "warning"}, {ID: "b@1", Severity: "critical"}, {ID: "a@2", Severity: "warning"}, {ID: "legacy"}, {ID: "b@2", Severity: "warning"}, {ID: "a@3", Severity: "warning"}, {ID: "b@3", Severity: "warning"}}
	before := append([]notifyfeed.Item(nil), items...)
	got := GroupItems(items, 3)
	if len(got) != 5 || got[0].Kind != "a" || !reflect.DeepEqual(feedIDs(got[0].Items), []string{"a@1", "a@2", "a@3"}) {
		t.Fatalf("groups %+v", got)
	}
	if got[0].Key() != "group:a" || got[1].Key() != "item:b@1" {
		t.Fatal("unstable group identity")
	}
	for _, g := range got[1:] {
		if g.Kind != "" {
			t.Fatal("critical kind must stay individual")
		}
	}
	got[0].Items[0].Title = "changed"
	if !reflect.DeepEqual(items, before) {
		t.Fatal("input mutated")
	}
	if len(GroupItems(items, 4)) != len(items) || len(GroupItems(items, 0)) != len(items) {
		t.Fatal("threshold/disabled grouping")
	}
}

func BenchmarkSelectAndGroup(b *testing.B) {
	for _, n := range []int{100, 1000, 10000} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			items := make([]notifyfeed.Item, n)
			for i := range items {
				items[i] = notifyfeed.Item{ID: fmt.Sprintf("rule-%d@%d", i%10, i), Title: fmt.Sprint(i), Severity: "warning", At: int64(i)}
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				visible := Select(items, 100, Filter{})
				SortForAttention(visible, currency.Rates{Base: "USD"})
				_ = GroupItems(visible, 3)
			}
		})
	}
}

// TestSortForAttentionRanksSeverityThenUrgency is the ticket's exact complaint:
// "due in 2 days" rendered below "due in 14 days", so the queue could only be
// read by scanning all of it.
func TestSortForAttentionRanksSeverityThenUrgency(t *testing.T) {
	const day = int64(86400)
	now := int64(1_800_000_000)
	items := []notifyfeed.Item{
		{ID: "bill-14d", Severity: "warning", At: now, DueAt: now + 14*day},
		{ID: "large", Severity: "info", At: now},
		{ID: "bill-2d", Severity: "warning", At: now, DueAt: now + 2*day},
		{ID: "overdue", Severity: "critical", At: now, DueAt: now - 3*day},
		{ID: "bill-overdue-more", Severity: "critical", At: now, DueAt: now - 9*day},
		{ID: "stale", Severity: "warning", At: now},
	}
	SortForAttention(items, currency.Rates{Base: "USD"})

	var got []string
	for _, it := range items {
		got = append(got, it.ID)
	}
	want := []string{
		"bill-overdue-more", // critical, most overdue
		"overdue",           // critical
		"bill-2d",           // warning with the nearest deadline
		"bill-14d",          // warning, further out
		"stale",             // warning with no deadline at all
		"large",             // info
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("order = %v, want %v", got, want)
		}
	}
}

// R7-14-3: among urgent (critical) alerts, kind comes before due day in Home's order:
// overdrawn account, late bill, overspent budget, late to-do; then by due day.
func TestSortForAttentionOrdersUrgentByKindThenDay(t *testing.T) {
	const day = int64(86400)
	now := int64(1_800_000_000)
	items := []notifyfeed.Item{
		{ID: notify.DedupeKey(notify.RuleTaskReminder, "faucet"), Severity: "critical", At: now, DueAt: now - 26*day},
		{ID: notify.DedupeKey(notify.RuleBudget, "groceries:over@2026-12"), Severity: "critical", At: now},
		{ID: notify.DedupeKey(notify.RuleBillDue, "gym@2026-12-20"), Severity: "critical", At: now, DueAt: now - 7*day},
		{ID: notify.DedupeKey(notify.RuleTaskReminder, "filters"), Severity: "critical", At: now, DueAt: now - 40*day},
		{ID: notify.DedupeKey(notify.RuleLowBalance, "lowbal:checking"), Severity: "critical", At: now},
		{ID: notify.DedupeKey(notify.RuleBillDue, "rent@2026-12-10"), Severity: "critical", At: now, DueAt: now - 17*day},
	}
	SortForAttention(items, currency.Rates{Base: "USD"})
	want := []string{
		notify.DedupeKey(notify.RuleLowBalance, "lowbal:checking"),
		notify.DedupeKey(notify.RuleBillDue, "rent@2026-12-10"),
		notify.DedupeKey(notify.RuleBillDue, "gym@2026-12-20"),
		notify.DedupeKey(notify.RuleBudget, "groceries:over@2026-12"),
		notify.DedupeKey(notify.RuleTaskReminder, "filters"),
		notify.DedupeKey(notify.RuleTaskReminder, "faucet"),
	}
	if got := feedIDs(items); !reflect.DeepEqual(got, want) {
		t.Fatalf("urgent order =\n%v\nwant:\n%v", got, want)
	}
}

// A deadline beats no deadline inside a tier: an item with no due date is dated
// news, not a thing to do by a date.
func TestSortForAttentionPrefersDatedWork(t *testing.T) {
	now := int64(1_800_000_000)
	items := []notifyfeed.Item{
		{ID: "news", Severity: "info", At: now},
		{ID: "dated", Severity: "info", At: now - 1000, DueAt: now + 86400*40},
	}
	SortForAttention(items, currency.Rates{Base: "USD"})
	if items[0].ID != "dated" {
		t.Errorf("order = %s first, want the dated item — a deadline outranks recency", items[0].ID)
	}
}

// An unset severity is info, and ties keep their emitted order so the feed does
// not reshuffle between renders for no reason.
func TestSortForAttentionIsStableAndTreatsEmptyAsInfo(t *testing.T) {
	now := int64(1_800_000_000)
	items := []notifyfeed.Item{
		{ID: "a", At: now},
		{ID: "b", At: now},
		{ID: "c", Severity: "info", At: now},
	}
	SortForAttention(items, currency.Rates{Base: "USD"})
	if items[0].ID != "a" || items[1].ID != "b" || items[2].ID != "c" {
		t.Errorf("stable order broken: %s %s %s", items[0].ID, items[1].ID, items[2].ID)
	}
}
