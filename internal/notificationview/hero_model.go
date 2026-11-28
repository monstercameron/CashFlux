// SPDX-License-Identifier: MIT

package notificationview

// HeroTone identifies the semantic tone passed to ui.StatusHero.
const (
	HeroNeutral  = "neutral"
	HeroAccent   = "accent"
	HeroPositive = "positive"
	HeroWarn     = "warn"
	HeroDanger   = "danger"
)

// NodeTone identifies the semantic tone passed to ui.PipelineNode.
const (
	NodeNeutral  = "neutral"
	NodeAccent   = "accent"
	NodePositive = "positive"
	NodeWarn     = "warn"
	NodeDanger   = "danger"
)

// HeroInput summarizes the visible alert counts across buckets for pure-Go
// hero tone, copy-key, and pipeline selection.
type HeroInput struct {
	View          string
	Total         int
	Counts        Counts
	NeedsCount    int
	WatchingCount int
	HistoryCount  int
}

// PipelineSlot describes one metric node inside the Notifications hero
// pipeline without binding to WASM UI types.
type PipelineSlot struct {
	LabelKey  string
	Count     int
	DetailKey string
	Tone      string
}

// HeroModel captures the presentation contract for the Notifications summary
// hero so it is deterministic and unit-tested on native Go.
type HeroModel struct {
	Tone        string
	TitleKey    string
	TitleCount  int
	SubtitleKey string
	Nodes       [3]PipelineSlot
}

// BuildHeroModel derives the hero tone, plain-English headline key, subtitle
// key, and 3-node pipeline summary for the active Notifications tab.
func BuildHeroModel(in HeroInput) HeroModel {
	view := NormalizeNotifyTab(in.View)

	if view == ViewWatching {
		tone := HeroNeutral
		titleKey := "notifRedesign.heroWatchingEmptyTitle"
		subKey := "notifRedesign.heroWatchingEmptySub"
		if in.Total > 0 {
			tone = HeroAccent
			titleKey = "notifRedesign.heroWatchingTitle"
			subKey = "notifRedesign.heroWatchingSub"
		}
		watchingTone := NodeNeutral
		if in.WatchingCount > 0 {
			watchingTone = NodeAccent
		}
		unreadTone := NodePositive
		if in.Counts.Unread > 0 {
			unreadTone = NodeAccent
		}
		needsTone := NodePositive
		if in.NeedsCount > 0 {
			needsTone = NodeWarn
		}
		return HeroModel{
			Tone:        tone,
			TitleKey:    titleKey,
			TitleCount:  in.Total,
			SubtitleKey: subKey,
			Nodes: [3]PipelineSlot{
				{
					LabelKey:  "notifRedesign.nodeWatching",
					Count:     in.WatchingCount,
					DetailKey: "notifRedesign.nodeWatchingDetail",
					Tone:      watchingTone,
				},
				{
					LabelKey:  "notifRedesign.nodeUnread",
					Count:     in.Counts.Unread,
					DetailKey: "notifRedesign.nodeUnreadDetail",
					Tone:      unreadTone,
				},
				{
					LabelKey:  "notifRedesign.nodeNeeds",
					Count:     in.NeedsCount,
					DetailKey: "notifRedesign.nodeNeedsDetail",
					Tone:      needsTone,
				},
			},
		}
	}

	// Default: "Needs you" triage bucket.
	tone := HeroPositive
	titleKey := "notifRedesign.heroClearTitle"
	titleCount := 0
	subKey := "notifRedesign.heroClearSub"

	switch {
	case in.Counts.Critical > 0:
		tone = HeroDanger
		titleKey = "notifRedesign.heroCriticalTitle"
		titleCount = in.Counts.Critical
		subKey = "notifRedesign.heroCriticalSub"
	case in.Counts.Warning > 0:
		tone = HeroWarn
		titleKey = "notifRedesign.heroWarningTitle"
		titleCount = in.Counts.Warning
		subKey = "notifRedesign.heroWarningSub"
	case in.Total > 0:
		tone = HeroAccent
		titleKey = "notifRedesign.heroActiveTitle"
		titleCount = in.Total
		subKey = "notifRedesign.heroActiveSub"
	}

	critTone := NodePositive
	if in.Counts.Critical > 0 {
		critTone = NodeDanger
	}
	warnTone := NodeNeutral
	if in.Counts.Warning > 0 {
		warnTone = NodeWarn
	}
	unreadTone := NodePositive
	if in.Counts.Unread > 0 {
		unreadTone = NodeAccent
	}

	return HeroModel{
		Tone:        tone,
		TitleKey:    titleKey,
		TitleCount:  titleCount,
		SubtitleKey: subKey,
		Nodes: [3]PipelineSlot{
			{
				LabelKey:  "notifRedesign.nodeCritical",
				Count:     in.Counts.Critical,
				DetailKey: "notifRedesign.nodeCriticalDetail",
				Tone:      critTone,
			},
			{
				LabelKey:  "notifRedesign.nodeWarning",
				Count:     in.Counts.Warning,
				DetailKey: "notifRedesign.nodeWarningDetail",
				Tone:      warnTone,
			},
			{
				LabelKey:  "notifRedesign.nodeUnread",
				Count:     in.Counts.Unread,
				DetailKey: "notifRedesign.nodeUnreadDetail",
				Tone:      unreadTone,
			},
		},
	}
}
