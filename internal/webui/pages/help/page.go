// SPDX-License-Identifier: MIT

// Package help is the page that answers questions about the app: topics.go lists the questions,
// topic.go draws a topic, field.go the search field and search.go what it finds, steps.go the first steps and keys.go the
// keys. The wording is in copy.go and copy_answers.go.
package help

import (
	"context"
	"net/url"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/observers"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/help"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// viewKey is the word of the address that holds the open topic.
const viewKey = "view"

// guide is the page while it is open.
type guide struct {
	area help.API
	rc   *router.Context
	data *design.Data[help.Page]
	// phone is true where the topics and one of them are two screens.
	phone rx.Getter[bool]
	// keyboard is true where keys can be pressed.
	keyboard rx.Getter[bool]
	// asked is the question a link from elsewhere leads to. It is brought into view once.
	asked string
	// field is the search field.
	field *h.ElRef
}

// Page returns the page on the help area.
func Page(area help.API) router.PageFunc {
	return func(ctx context.Context, rc *router.Context) h.Node {
		g := &guide{
			area: area, rc: rc, data: design.Read(ctx, area.Page), field: &h.ElRef{}, asked: rc.PeekQuery(design.OpenKey),
			phone: observers.MatchMedia(ctx, ds.BelowMD), keyboard: observers.MatchMedia(ctx, "(any-pointer: fine)"),
		}
		return design.Page(ctx, design.PageOpts{Title: kit.Msg("web.help.title"), Opening: g.opening, Topics: &design.TopicsOpts{
			Label: kit.Msg("web.help.topics"), Groups: []design.TopicGroup{{Topics: g.topics()}}, At: g.topicAsked,
			Above: g.above, Instead: g.searching, Other: g.results,
		}})
	}
}

// topicAsked is the topic of the question in the address, so that a question finds its topic by itself.
func (g *guide) topicAsked(t *rx.Track) string {
	if topic := topicOf(g.rc.Query(t, design.OpenKey)); topic != nil {
		return topic.id
	}
	return ""
}

func (g *guide) searching(t *rx.Track) bool { return g.rc.Query(t, searchKey) != "" }

// above is the search. On a phone the first steps follow it, before the topics; elsewhere they are
// beside the topics in "Getting started", which is open from the start.
func (g *guide) above(ctx context.Context) h.Node {
	waiting := func(t *rx.Track) bool {
		page, known := g.data.Get(t)
		return known && g.phone(t) && !g.searching(t) && len(page.Steps) > 0 && !page.Hidden
	}
	return widgets.Stack(ctx, widgets.StackOpts{Items: []func(context.Context) h.Node{
		g.searchField, func(context.Context) h.Node { return h.If(waiting, g.steps) },
	}})
}

func (g *guide) topics() []design.Topic {
	out := make([]design.Topic, len(topics))
	for i, topic := range topics {
		out[i] = design.Topic{ID: topic.id, Title: kit.Msg(topic.title()), Body: func(ctx context.Context) h.Node { return g.section(ctx, topic) }}
		if topic.id == topicKeys {
			out[i].Unlisted = func(t *rx.Track) bool { return !g.keyboard(t) }
		}
	}
	return out
}

// address is where a topic is, with one of its questions open.
func address(topic, question string) string {
	query := url.Values{viewKey: {topic}}
	if question != "" {
		query.Set(design.OpenKey, question)
	}
	return "/help?" + query.Encode()
}
