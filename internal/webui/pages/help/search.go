// SPDX-License-Identifier: MIT

package help

import (
	"context"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/a11y"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/help"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// found is what a search came to. It keeps the line, because typing may be ahead of it.
type found struct {
	line string
	// instead is the line that was searched for, when a word of the one typed was misspelled.
	instead   string
	questions []question
}

// says is the heading of what was found, or that there is nothing.
func (f found) says(ctx context.Context) string {
	line := i18n.Str("text", f.line)
	if len(f.questions) == 0 {
		return i18n.T(ctx, "web.help.none", line)
	}
	if f.instead != "" {
		return i18n.T(ctx, "web.help.instead", i18n.Str("text", f.instead))
	}
	return i18n.Plural(ctx, "web.help.found", float64(len(f.questions)), i18n.Int("count", len(f.questions)), line)
}

// results takes the place of the topics while something is searched for.
func (g *guide) results(ctx context.Context) h.Node {
	line := func(t *rx.Track) string { return g.rc.Query(t, searchKey) }
	data := design.ReadBy(ctx, line, func(_ context.Context, line string) (found, error) { return g.find(ctx, line) })
	rx.Effect(ctx, func(_ context.Context, t *rx.Track) {
		if f, ok := data.Get(t); ok && f.line != "" {
			a11y.Announce(ctx, f.says(ctx), a11y.Polite)
		}
	})
	return design.Load(ctx, design.LoadOpts[found]{
		Data: data, Lines: 4,
		Empty: func(f found) bool { return len(f.questions) == 0 },
		EmptyView: &widgets.EmptyOpts{
			Compact: true, HeadingLevel: 2, Text: kit.Msg("web.help.none.text"),
			Title: kit.Fn(func(t *rx.Track) string { return design.Field(data, func(f found) string { return f.says(ctx) })(t) }),
			Actions: []widgets.Action{
				{ID: "clear", Label: kit.Msg("web.help.none.clear"), Variant: kit.Secondary, OnClick: func() {
					g.search("")
					g.field.Focus()
				}},
				{ID: "report", Label: kit.Msg("web.help.report"), Variant: kit.Ghost, Href: address(topicReport, "")},
			},
		},
		View: g.matches,
	})
}

func (g *guide) matches(ctx context.Context, get rx.Getter[found]) h.Node {
	return widgets.Panel(ctx, widgets.PanelOpts{
		Title: kit.Fn(func(t *rx.Track) string { return get(t).says(ctx) }), HeadingLevel: 2,
		Body: func(context.Context) h.Node {
			// Drawn again only when other questions are found, so that typing on closes nothing.
			return h.Key(func(t *rx.Track) string { return strings.Join(ids(get(t).questions), " ") }, func(ctx context.Context, _ string) h.Node {
				questions := get(rx.Untracked()).questions
				o := widgets.AccordionOpts{HeadingLevel: 3, Sections: g.answers(questions, topicName)}
				if len(questions) == 1 {
					o.Open = []int{0}
				}
				return accordion(ctx, o)
			})
		},
	})
}

func ids(questions []question) []string {
	out := make([]string, len(questions))
	for i, question := range questions {
		out[i] = question.id
	}
	return out
}

func topicName(q question) kit.Text {
	if topic := topicOf(q.id); topic != nil {
		return kit.Msg(topic.title())
	}
	return kit.Text{}
}

// find asks the kernel which questions fit, in the language of the reader.
func (g *guide) find(ctx context.Context, line string) (found, error) {
	byID := map[string]question{}
	var entries []help.Entry
	add := func(q question) {
		byID[q.id] = q
		entries = append(entries, help.Entry{
			ID: q.id, Question: i18n.T(ctx, q.title()), Answer: i18n.T(ctx, q.text()), Words: i18n.T(ctx, q.words()),
		})
	}
	for _, topic := range topics {
		for _, question := range topic.questions {
			add(question)
		}
	}
	if g.keyboard(rx.Untracked()) {
		add(keysFound)
	}
	matches, err := g.area.Find(ctx, line, entries)
	f := found{line: line, instead: matches.Instead}
	for _, id := range matches.IDs {
		f.questions = append(f.questions, byID[id])
	}
	return f, err
}
