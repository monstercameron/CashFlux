// SPDX-License-Identifier: MIT

package notificationview

import "testing"

func TestBuildHeroModel(t *testing.T) {
	t.Run("needs you with critical items escalates to danger", func(t *testing.T) {
		m := BuildHeroModel(HeroInput{
			View:   ViewNeeds,
			Total:  31,
			Counts: Counts{Critical: 9, Warning: 22, Unread: 31},
		})
		if m.Tone != HeroDanger {
			t.Fatalf("Tone = %q, want %q", m.Tone, HeroDanger)
		}
		if m.TitleKey != "notifRedesign.heroCriticalTitle" || m.TitleCount != 9 {
			t.Fatalf("Title = (%q, %d), want critical 9", m.TitleKey, m.TitleCount)
		}
		if m.Nodes[0].Tone != NodeDanger || m.Nodes[0].Count != 9 {
			t.Fatalf("Node[0] = %+v, want danger 9", m.Nodes[0])
		}
		if m.Nodes[1].Tone != NodeWarn || m.Nodes[1].Count != 22 {
			t.Fatalf("Node[1] = %+v, want warn 22", m.Nodes[1])
		}
		if m.Nodes[2].Tone != NodeAccent || m.Nodes[2].Count != 31 {
			t.Fatalf("Node[2] = %+v, want accent 31", m.Nodes[2])
		}
	})

	t.Run("needs you with warnings only uses warn tone", func(t *testing.T) {
		m := BuildHeroModel(HeroInput{
			View:   ViewNeeds,
			Total:  4,
			Counts: Counts{Warning: 4, Unread: 2},
		})
		if m.Tone != HeroWarn || m.TitleCount != 4 {
			t.Fatalf("got (%q, %d), want (warn, 4)", m.Tone, m.TitleCount)
		}
		if m.Nodes[0].Tone != NodePositive {
			t.Fatalf("critical node should be positive when 0, got %q", m.Nodes[0].Tone)
		}
	})

	t.Run("needs you all caught up uses positive tone", func(t *testing.T) {
		m := BuildHeroModel(HeroInput{
			View:  ViewNeeds,
			Total: 0,
		})
		if m.Tone != HeroPositive || m.TitleKey != "notifRedesign.heroClearTitle" {
			t.Fatalf("got (%q, %q), want positive clear", m.Tone, m.TitleKey)
		}
		if m.Nodes[2].Tone != NodePositive {
			t.Fatalf("unread node should be positive when 0, got %q", m.Nodes[2].Tone)
		}
	})

	t.Run("watching view uses accent when populated and neutral when empty", func(t *testing.T) {
		pop := BuildHeroModel(HeroInput{
			View:          ViewWatching,
			Total:         5,
			Counts:        Counts{Info: 5, Unread: 2},
			WatchingCount: 5,
			NeedsCount:    3,
		})
		if pop.Tone != HeroAccent || pop.TitleCount != 5 {
			t.Fatalf("populated watching = (%q, %d), want (accent, 5)", pop.Tone, pop.TitleCount)
		}
		if pop.Nodes[2].Tone != NodeWarn || pop.Nodes[2].Count != 3 {
			t.Fatalf("needs node = %+v, want warn 3", pop.Nodes[2])
		}

		empty := BuildHeroModel(HeroInput{View: ViewWatching})
		if empty.Tone != HeroNeutral || empty.TitleKey != "notifRedesign.heroWatchingEmptyTitle" {
			t.Fatalf("empty watching = (%q, %q), want neutral empty", empty.Tone, empty.TitleKey)
		}
	})
}
