// SPDX-License-Identifier: MIT

package todoview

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

// HeroInput captures the task counts needed to derive the To-do StatusHero and
// 3-node Pipeline summary deterministically on native Go.
type HeroInput struct {
	Total   int
	Open    int
	Overdue int
	Today   int
	Done    int
	DonePct int
}

// PipelineSlot describes one metric node inside the To-do hero pipeline.
type PipelineSlot struct {
	LabelKey  string
	Count     int
	IsPercent bool
	DetailKey string
	Tone      string
}

// HeroModel captures the presentation state of the To-do StatusHero.
type HeroModel struct {
	Tone        string
	TitleKey    string
	TitleCount  int
	SubtitleKey string
	Nodes       [3]PipelineSlot
}

// BuildHeroModel derives the hero tone, plain-English headline/subtitle keys,
// and 3-node Pipeline (Open ⇄ Overdue ⇄ Done) for the To-do surface.
func BuildHeroModel(in HeroInput) HeroModel {
	tone := HeroNeutral
	titleKey := "todoRedesign.heroEmptyTitle"
	titleCount := 0
	subKey := "todoRedesign.heroEmptySub"

	switch {
	case in.Total == 0:
		// Keep neutral empty state defaults above.
	case in.Overdue > 0:
		tone = HeroDanger
		titleKey = "todoRedesign.heroOverdueTitle"
		titleCount = in.Overdue
		subKey = "todoRedesign.heroOverdueSub"
	case in.Open == 0:
		tone = HeroPositive
		titleKey = "todoRedesign.heroAllDoneTitle"
		subKey = "todoRedesign.heroAllDoneSub"
	case in.Today > 0:
		tone = HeroWarn
		titleKey = "todoRedesign.heroTodayTitle"
		titleCount = in.Today
		subKey = "todoRedesign.heroTodaySub"
	default:
		tone = HeroAccent
		titleKey = "todoRedesign.heroOpenTitle"
		titleCount = in.Open
		subKey = "todoRedesign.heroOpenSub"
	}

	openTone := NodePositive
	if in.Open > 0 {
		openTone = NodeAccent
	}
	overdueTone := NodePositive
	if in.Overdue > 0 {
		overdueTone = NodeDanger
	}
	doneTone := NodeNeutral
	if in.Done > 0 && in.Open == 0 {
		doneTone = NodePositive
	} else if in.Done > 0 {
		doneTone = NodeAccent
	}

	return HeroModel{
		Tone:        tone,
		TitleKey:    titleKey,
		TitleCount:  titleCount,
		SubtitleKey: subKey,
		Nodes: [3]PipelineSlot{
			{
				LabelKey:  "todo.openLabel",
				Count:     in.Open,
				DetailKey: "todoRedesign.nodeOpenDetail",
				Tone:      openTone,
			},
			{
				LabelKey:  "todo.overdueLabel",
				Count:     in.Overdue,
				DetailKey: "todoRedesign.nodeOverdueDetail",
				Tone:      overdueTone,
			},
			{
				LabelKey:  "todo.doneLabel",
				Count:     in.DonePct,
				IsPercent: true,
				DetailKey: "todo.doneCount",
				Tone:      doneTone,
			},
		},
	}
}
