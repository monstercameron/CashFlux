// SPDX-License-Identifier: MIT

package help

import (
	"context"
	"slices"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// section is what stands under the title of a topic.
func (g *guide) section(ctx context.Context, topic topic) h.Node {
	// On a phone the title of the topic is that of the page.
	level := 3
	if g.phone(rx.Untracked()) {
		level = 2
	}
	var parts []func(context.Context) h.Node
	if topic.id == topicStart {
		parts = append(parts, g.steps)
	}
	if topic.id == topicKeys {
		parts = append(parts, keys(level)...)
	} else {
		parts = append(parts, func(ctx context.Context) h.Node { return g.questions(ctx, topic, level) })
	}
	if topic.id == topicReport {
		parts = append(parts, func(ctx context.Context) h.Node {
			return h.Div(kit.Link(ctx, kit.LinkOpts{Label: kit.Msg("web.help.version"), Href: "/about"}))
		})
	}
	return widgets.Stack(ctx, widgets.StackOpts{Items: parts})
}

// questions are those of a topic. The address holds the one that was opened last, so that it can be
// shared; opening one does not close the others.
func (g *guide) questions(ctx context.Context, topic topic, level int) h.Node {
	expanded, ref := kit.NewList(), &widgets.AccordionRef{}
	asked := func(t *rx.Track) string { return g.rc.Query(t, design.OpenKey) }
	rx.WatchSync(ctx, func(t *rx.Track) {
		if id := asked(t); topic.place(id) >= 0 && !slices.Contains(expanded.Peek(), elementID(id)) {
			expanded.Set(append(slices.Clone(expanded.Peek()), elementID(id)))
		}
	})
	if topic.place(g.asked) >= 0 {
		ref.Reveal(elementID(g.asked))
		g.asked = ""
	}
	before := expanded.Peek()
	return accordion(ctx, widgets.AccordionOpts{
		HeadingLevel: level, Sections: g.answers(topic.questions, false), ExpandedIDs: expanded, Ref: ref,
		OnChangeIDs: func(open []string) {
			opened := slices.IndexFunc(open, func(id string) bool { return !slices.Contains(before, id) })
			before = slices.Clone(open)
			switch id := asked(rx.Untracked()); {
			case opened >= 0:
				g.goTo(address(topic.id, questionID(open[opened])))
			case topic.place(id) >= 0 && !slices.Contains(open, elementID(id)):
				g.goTo(address(topic.id, ""))
			}
		},
	})
}

// goTo changes the address in its place: Back leaves the page instead of closing one answer after
// the other.
func (g *guide) goTo(address string) {
	g.rc.Navigate(address, router.WithReplace(), router.WithScroll(false))
}

// accordion opens and closes at once. With a movement, an answer that is open from the start can stay
// unseen: monstercameron/GoWebFrameWerks#238.
//
// The panel around it has no room inside, because a question has its own: with letters of twice the size
// on a phone, both together tear long words apart.
func accordion(ctx context.Context, o widgets.AccordionOpts) h.Node {
	o.Flush, o.Multiple, o.Marker, o.Motion.Preset = true, true, widgets.MarkerChevron, kit.MotionNone
	return widgets.Panel(ctx, widgets.PanelOpts{Padding: widgets.PaddingNone, Body: func(ctx context.Context) h.Node {
		return widgets.Accordion(ctx, o)
	}})
}

// elementID is the id of a question in the page, and questionID the way back.
func elementID(question string) string { return "question-" + question }
func questionID(element string) string { return strings.TrimPrefix(element, "question-") }

// answers makes a section of every question. among says that they stand among those of other topics, so
// that each leads to its own.
func (g *guide) answers(questions []question, among bool) []widgets.Section {
	sections := make([]widgets.Section, len(questions))
	for i, question := range questions {
		sections[i] = widgets.Section{ID: elementID(question.id), Title: kit.Msg(question.title()), Body: func(ctx context.Context) h.Node { return answer(ctx, question, among) }}
	}
	return sections
}

func answer(ctx context.Context, question question, among bool) h.Node {
	var links []func(context.Context) h.Node
	add := func(label kit.Text, href string) {
		links = append(links, func(ctx context.Context) h.Node {
			return kit.Link(ctx, kit.LinkOpts{Label: label, Href: href, External: strings.HasPrefix(href, "https:")})
		})
	}
	for _, link := range question.links {
		add(kit.Msg("web.help.to."+link.label), link.href)
	}
	if topic := topicOf(question.id); among && topic != nil {
		add(kit.Msg("web.help.more", i18n.Str("topic", i18n.T(ctx, topic.title()))), address(topic.id, ""))
	}
	text := h.P(ds.Prose, kit.Msg(question.text()).Node(ctx))
	if len(links) == 0 {
		return text
	}
	return widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapSM, Items: []func(context.Context) h.Node{
		func(context.Context) h.Node { return text },
		func(ctx context.Context) h.Node {
			return widgets.Stack(ctx, widgets.StackOpts{Row: true, Wrap: true, FillNarrow: true, Gap: widgets.GapLinks, Items: links})
		},
	}})
}
