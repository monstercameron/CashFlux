// SPDX-License-Identifier: MIT

package help

import (
	"context"
	"slices"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// section is one topic, with the way back to all of them.
func (g *guide) section(ctx context.Context, topic topic) h.Node {
	parts := []func(context.Context) h.Node{func(ctx context.Context) h.Node {
		return h.Div(kit.Link(ctx, kit.LinkOpts{Label: kit.Msg("web.help.back"), Href: "/help"}))
	}}
	if topic.id == topicStart {
		parts = append(parts, g.steps)
	}
	parts = append(parts, func(ctx context.Context) h.Node {
		return widgets.Panel(ctx, widgets.PanelOpts{
			Title: kit.Msg(topic.title()), HeadingLevel: 2,
			Body: func(ctx context.Context) h.Node {
				if topic.id == topicKeys {
					return keys(ctx)
				}
				return g.questions(ctx, topic)
			},
		})
	})
	if topic.id == "report" {
		parts = append(parts, func(ctx context.Context) h.Node {
			return h.Div(kit.Link(ctx, kit.LinkOpts{Label: kit.Msg("web.help.version"), Href: "/about"}))
		})
	}
	return widgets.Stack(ctx, widgets.StackOpts{Items: parts})
}

// questions are those of a topic. The address holds the one that was opened last, so that it can be
// shared; opening one does not close the others.
func (g *guide) questions(ctx context.Context, topic topic) h.Node {
	expanded := rx.NewEqual([]int(nil), slices.Equal[[]int])
	var last []int
	rx.WatchSync(ctx, func(t *rx.Track) {
		if place := topic.place(g.rc.Query(t, design.OpenKey)); place >= 0 && !slices.Contains(last, place) {
			last = append(slices.Clone(last), place)
			expanded.Set(last)
		}
	})
	return accordion(ctx, widgets.AccordionOpts{
		Sections: g.answers(topic.questions, nil), Expanded: expanded,
		OnChange: func(open []int) {
			opened := slices.IndexFunc(open, func(place int) bool { return !slices.Contains(last, place) })
			last = slices.Clone(open)
			switch asked := topic.place(g.rc.PeekQuery(design.OpenKey)); {
			case opened >= 0:
				g.goTo(address(topic.id, topic.questions[open[opened]].id))
			case asked >= 0 && !slices.Contains(open, asked):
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

func accordion(ctx context.Context, o widgets.AccordionOpts) h.Node {
	o.Flush, o.Multiple, o.HeadingLevel, o.Marker = true, true, 3, widgets.MarkerChevron
	return widgets.Accordion(ctx, o)
}

// answers makes a section of every question. badge says which topic it is from; nil says nothing.
func (g *guide) answers(questions []question, badge func(question) kit.Text) []widgets.Section {
	sections := make([]widgets.Section, len(questions))
	for i, question := range questions {
		sections[i] = widgets.Section{Title: kit.Msg(question.title()), Body: func(ctx context.Context) h.Node { return g.answer(ctx, question) }}
		if badge != nil {
			sections[i].Badge = badge(question)
		}
	}
	return sections
}

func (g *guide) answer(ctx context.Context, question question) h.Node {
	text := []h.Item{ds.Prose, kit.Msg(question.text()).Node(ctx)}
	if question.id == g.asked {
		// An accordion section has no id to scroll to: monstercameron/GoWebFrameWidgets#216.
		text = append(text, h.OnMount(func(_ context.Context, el *h.ElRef) {
			g.asked = ""
			el.ScrollIntoView(h.ScrollOpts{Block: "center"})
		}))
	}
	if len(question.links) == 0 {
		return h.P(text...)
	}
	links := make([]func(context.Context) h.Node, len(question.links))
	for i, link := range question.links {
		links[i] = func(ctx context.Context) h.Node {
			return kit.Link(ctx, kit.LinkOpts{
				Label: kit.Msg("web.help.to." + link.label), Href: link.href, External: strings.HasPrefix(link.href, "https:"),
			})
		}
	}
	return widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapSM, Items: []func(context.Context) h.Node{
		func(context.Context) h.Node { return h.P(text...) },
		func(ctx context.Context) h.Node {
			return widgets.Stack(ctx, widgets.StackOpts{Row: true, Wrap: true, FillNarrow: true, Gap: widgets.GapLinks, Items: links})
		},
	}})
}
