// SPDX-License-Identifier: MIT

package todoview

import "testing"

func TestBuildHeroModel(t *testing.T) {
	t.Run("overdue tasks escalate hero to danger", func(t *testing.T) {
		m := BuildHeroModel(HeroInput{Total: 46, Open: 38, Overdue: 9, Done: 8, DonePct: 17})
		if m.Tone != HeroDanger || m.TitleKey != "todoRedesign.heroOverdueTitle" || m.TitleCount != 9 {
			t.Fatalf("got (%q, %q, %d), want danger/overdue/9", m.Tone, m.TitleKey, m.TitleCount)
		}
		if m.Nodes[1].Tone != NodeDanger || m.Nodes[1].Count != 9 {
			t.Fatalf("overdue node = %+v, want danger 9", m.Nodes[1])
		}
		if !m.Nodes[2].IsPercent || m.Nodes[2].Count != 17 {
			t.Fatalf("done node = %+v, want 17%%", m.Nodes[2])
		}
	})

	t.Run("due today uses warn tone", func(t *testing.T) {
		m := BuildHeroModel(HeroInput{Total: 10, Open: 4, Today: 2, Done: 6, DonePct: 60})
		if m.Tone != HeroWarn || m.TitleKey != "todoRedesign.heroTodayTitle" || m.TitleCount != 2 {
			t.Fatalf("got (%q, %q, %d), want warn/today/2", m.Tone, m.TitleKey, m.TitleCount)
		}
		if m.Nodes[1].Tone != NodePositive {
			t.Fatalf("overdue node should be positive when 0, got %q", m.Nodes[1].Tone)
		}
	})

	t.Run("open tasks without overdue or today uses accent tone", func(t *testing.T) {
		m := BuildHeroModel(HeroInput{Total: 5, Open: 3, Done: 2, DonePct: 40})
		if m.Tone != HeroAccent || m.TitleKey != "todoRedesign.heroOpenTitle" || m.TitleCount != 3 {
			t.Fatalf("got (%q, %q, %d), want accent/open/3", m.Tone, m.TitleKey, m.TitleCount)
		}
	})

	t.Run("all done uses positive tone", func(t *testing.T) {
		m := BuildHeroModel(HeroInput{Total: 8, Open: 0, Done: 8, DonePct: 100})
		if m.Tone != HeroPositive || m.TitleKey != "todoRedesign.heroAllDoneTitle" {
			t.Fatalf("got (%q, %q), want positive all-done", m.Tone, m.TitleKey)
		}
		if m.Nodes[2].Tone != NodePositive {
			t.Fatalf("done node should be positive at 100%%, got %q", m.Nodes[2].Tone)
		}
	})

	t.Run("empty list uses neutral tone", func(t *testing.T) {
		m := BuildHeroModel(HeroInput{})
		if m.Tone != HeroNeutral || m.TitleKey != "todoRedesign.heroEmptyTitle" {
			t.Fatalf("got (%q, %q), want neutral empty", m.Tone, m.TitleKey)
		}
	})
}
