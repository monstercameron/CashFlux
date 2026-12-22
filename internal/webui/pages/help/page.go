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

	"github.com/monstercameron/GoWebFrameWidgets/kit"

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
	// keyboard is true where keys can be pressed.
	keyboard rx.Getter[bool]
	// asked is the question a link from elsewhere leads to. It is scrolled to once.
	asked string
	// box is the part of the page that changes with the address. The focus goes there when a topic
	// was chosen, because the link that had it is gone.
	box *h.ElRef
	// field is the search field.
	field *h.ElRef
}

// Page returns the page on the help area.
func Page(area help.API) router.PageFunc {
	return func(ctx context.Context, rc *router.Context) h.Node {
		g := &guide{
			area: area, rc: rc, data: design.Read(ctx, area.Page), box: &h.ElRef{}, field: &h.ElRef{},
			keyboard: observers.MatchMedia(ctx, "(any-pointer: fine)"), asked: rc.PeekQuery(design.OpenKey),
		}
		return design.Page(ctx, design.PageOpts{Title: kit.Msg("web.help.title"), Opening: g.opening, Body: g.body})
	}
}

// topic is the open topic, or nil for the list of topics. A question finds its topic by itself.
func (g *guide) topic(t *rx.Track) *topic {
	if chosen := topicByID(g.rc.Query(t, viewKey)); chosen != nil {
		return chosen
	}
	return topicOf(g.rc.Query(t, design.OpenKey))
}

func (g *guide) searching(t *rx.Track) bool { return g.rc.Query(t, searchKey) != "" }

func (g *guide) body(ctx context.Context) h.Node {
	first := true
	shown := func(t *rx.Track) string {
		if topic := g.topic(t); topic != nil {
			return topic.id
		}
		return ""
	}
	return h.Fragment(
		g.searchField(ctx),
		h.Div(h.Ref(g.box), h.TabIndex(-1),
			h.IfElse(g.searching, g.results, func(context.Context) h.Node {
				return h.Key(shown, func(ctx context.Context, id string) h.Node {
					if !first {
						rx.AfterCommit(ctx, g.box.Focus)
					}
					first = false
					if id == "" {
						return g.index(ctx)
					}
					return g.section(ctx, *topicByID(id))
				})
			}),
		),
	)
}

// index lists the topics.
func (g *guide) index(ctx context.Context) h.Node {
	return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.help.topics"), Rows: func(t *rx.Track) []design.Row {
		var rows []design.Row
		for _, topic := range topics {
			if topic.id != topicKeys || g.keyboard(t) {
				rows = append(rows, design.Row{ID: topic.id, Title: kit.Msg(topic.title()).Getter(ctx)(t), Href: address(topic.id, "")})
			}
		}
		return rows
	}})
}

// address is where a topic is, with one of its questions open.
func address(topic, question string) string {
	query := url.Values{viewKey: {topic}}
	if question != "" {
		query.Set(design.OpenKey, question)
	}
	return "/help?" + query.Encode()
}
