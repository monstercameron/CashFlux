// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"strings"
	"sync/atomic"

	"github.com/monstercameron/GoWebFrameWerks/a11y"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/observers"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
)

// viewKey is the word of the address that holds the open topic: ?view=<id>.
const viewKey = "view"

// TopicsOpts makes a page an index beside one of its topics, as PageOpts.Topics. The address holds
// the open one.
//
// On phones the index and a topic are two screens. Without a topic in the address there is the
// index; a topic has a way back, its title is the title of the page, and the opening is left out.
// In wider windows both stand beside each other, and without a topic in the address the first one
// is open. An address that names no topic of the page is as one without.
type TopicsOpts struct {
	Label  kit.Text // names the index for screen readers
	Groups []TopicGroup
	// At is the topic to open when the address has no ?view=, for example the one of a question in
	// ?open=. "" is none. It may be left out.
	At rx.Getter[string]
	// Above stands over the index and the topic, such as a search field. A topic that is alone on a
	// phone goes without it.
	Above func(context.Context) h.Node
	// While Instead is true, Other takes the place of the topic, and on phones that of the index: what
	// a search found.
	Instead rx.Getter[bool]
	Other   func(context.Context) h.Node
}

// TopicGroup is a run of topics in the index, with or without a title.
type TopicGroup struct {
	Title  kit.Text
	Topics []Topic
}

// Topic is one entry of the index and what it opens.
type Topic struct {
	ID    string
	Title kit.Text
	For   kit.Text // one quiet line under the title: whom it is for
	// Summary is what is set at the moment. The index of a phone shows it. Nil shows none.
	Summary rx.Getter[string]
	// Tone marks a topic that needs a look, with a word for screen readers. Nil marks none.
	Tone rx.Getter[Tone]
	// Unlisted leaves the topic out of the index while it is true. Its address still works.
	Unlisted rx.Getter[bool]
	// Body is built when the topic is opened.
	Body func(context.Context) h.Node
}

// topics is an index with its topics while the page is open.
type topics struct {
	TopicsOpts
	rc     *router.Context
	page   rx.Getter[string] // the page's own title
	phone  rx.Getter[bool]
	box    *h.ElRef
	chosen atomic.Bool // an entry of the index was pressed, and its topic is not there yet
}

func newTopics(ctx context.Context, o TopicsOpts, page rx.Getter[string]) *topics {
	return &topics{TopicsOpts: o, rc: router.From(ctx), page: page, box: &h.ElRef{}, phone: observers.MatchMedia(ctx, ds.BelowMD)}
}

func (p *topics) find(id string) *Topic {
	for g := range p.Groups {
		for i := range p.Groups[g].Topics {
			if topic := &p.Groups[g].Topics[i]; topic.ID == id && id != "" {
				return topic
			}
		}
	}
	return nil
}

func listed(t *rx.Track, topic Topic) bool { return topic.Unlisted == nil || !topic.Unlisted(t) }

// open is the topic the window shows, or nil while a phone shows the index.
func (p *topics) open(t *rx.Track) *Topic {
	if named := p.find(p.rc.Query(t, viewKey)); named != nil {
		return named
	}
	if p.At != nil {
		if named := p.find(p.At(t)); named != nil {
			return named
		}
	}
	if p.phone(t) {
		return nil
	}
	for _, group := range p.Groups {
		for i, topic := range group.Topics {
			if listed(t, topic) {
				return &group.Topics[i]
			}
		}
	}
	return nil
}

func (p *topics) openID(t *rx.Track) string { return newest(p.open(t)).ID }

func (p *topics) replaced(t *rx.Track) bool { return p.Instead != nil && p.Instead(t) }

// alone reports that a phone shows a topic and nothing else of the page.
func (p *topics) alone(t *rx.Track) bool { return p.phone(t) && !p.replaced(t) && p.open(t) != nil }

func (p *topics) notAlone(t *rx.Track) bool { return !p.alone(t) }

// title is the title of the page: on a phone that of its topic.
func (p *topics) title(ctx context.Context) rx.Getter[string] {
	return func(t *rx.Track) string {
		if p.alone(t) {
			return p.open(t).Title.Getter(ctx)(t)
		}
		return p.page(t)
	}
}

// back is the way from a topic to the index of a phone.
func (p *topics) back(ctx context.Context) h.Node {
	return h.If(p.alone, func(ctx context.Context) h.Node {
		label := kit.Fn(func(t *rx.Track) string {
			i18n.Locale(ctx)(t)
			return i18n.T(ctx, "web.topics.back", i18n.Str("page", p.page(t)))
		})
		return link(ctx, func(t *rx.Track) string { return p.rc.Location(t).Path },
			backStyle.Sheet(), label.Attr(ctx, "aria-label"), IconBack.Draw(ctx), h.Text(p.page))
	})
}

// draw returns the index and the topic.
func (p *topics) draw(ctx context.Context) h.Node {
	items := []h.Item{topicsStyle.Sheet(), p.leadToTopic(ctx)}
	if p.Above != nil {
		items = append(items, h.If(p.notAlone, func(ctx context.Context) h.Node { return h.Div(aboveStyle.Sheet(), p.Above(ctx)) }))
	}
	indexed := func(t *rx.Track) bool { return !p.phone(t) || p.open(t) == nil && !p.replaced(t) }
	return h.Div(append(items,
		h.If(indexed, p.index),
		h.Key(func(t *rx.Track) string {
			if p.replaced(t) {
				return "" // no topic has this id
			}
			return "topic " + p.openID(t)
		}, func(ctx context.Context, shown string) h.Node {
			if shown == "" {
				return h.Div(topicStyle.Sheet(), p.Other(ctx))
			}
			topic := p.find(strings.TrimPrefix(shown, "topic "))
			if topic == nil {
				return h.Fragment()
			}
			return p.topic(ctx, *topic)
		}))...)
}

func (p *topics) topic(ctx context.Context, topic Topic) h.Node {
	headed := func(t *rx.Track) bool { return !topic.For.Zero() || p.notAlone(t) }
	return h.Div(topicStyle.Sheet(), h.If(headed, func(ctx context.Context) h.Node {
		return h.Div(topicHeadStyle.Sheet(),
			h.If(p.notAlone, func(ctx context.Context) h.Node {
				return h.H2(topicTitleStyle.Sheet(), h.ID(a11y.UseID(ctx, "topic")), h.TabIndex(-1), h.Data("topic-title", ""), topic.Title.Node(ctx))
			}),
			h.If(rx.Const(!topic.For.Zero()), func(ctx context.Context) h.Node { return h.P(noteStyle.Sheet(), topic.For.Node(ctx)) }),
		)
	}), topic.Body(ctx))
}

// index lists the topics as links.
func (p *topics) index(ctx context.Context) h.Node {
	items := []h.Item{indexStyle.Sheet(), p.Label.Attr(ctx, "aria-label")}
	for _, group := range p.Groups {
		some := func(t *rx.Track) bool {
			for _, topic := range group.Topics {
				if listed(t, topic) {
					return true
				}
			}
			return false
		}
		items = append(items, h.If(some, func(ctx context.Context) h.Node {
			list := []h.Item{indexListStyle.Sheet()}
			var title h.Node = h.Fragment()
			if !group.Title.Zero() {
				id := a11y.UseID(ctx, "topics")
				title = h.P(indexTitleStyle.Sheet(), h.ID(id), group.Title.Node(ctx))
				list = append(list, h.Aria("labelledby", id))
			}
			for _, topic := range group.Topics {
				list = append(list, h.If(func(t *rx.Track) bool { return listed(t, topic) }, func(ctx context.Context) h.Node { return h.Li(p.entry(ctx, topic)) }))
			}
			return h.Div(title, h.Ul(list...))
		}))
	}
	return h.Nav(items...)
}

func (p *topics) entry(ctx context.Context, topic Topic) h.Node {
	tone := func(t *rx.Track) Tone {
		if topic.Tone == nil {
			return Plain
		}
		return topic.Tone(t)
	}
	parts := []h.Item{
		entryStyle.Sheet(), h.ID(a11y.UseID(ctx, "to")), h.Data("topic", topic.ID),
		h.BindAttr("aria-current", func(t *rx.Track) string {
			if !p.phone(t) && !p.replaced(t) && p.openID(t) == topic.ID {
				return "page"
			}
			return ""
		}),
		h.OnClick(func(e h.Event) {
			if plainPress(e) {
				p.choose(topic.ID)
			}
		}),
		h.Span(entryTextStyle.Sheet(), topic.Title.Node(ctx), h.If(func(t *rx.Track) bool { return tone(t) != Plain }, func(ctx context.Context) h.Node {
			return h.Fragment(h.Span(entryMarkStyle.Sheet(), h.Aria("hidden", "true"), toneAttr(tone)), h.T(" "), h.Span(ds.SrOnly, kit.Msg("web.topics.look").Node(ctx)))
		})),
	}
	if topic.Summary != nil {
		parts = append(parts, h.If(p.phone, func(context.Context) h.Node {
			return h.Fragment(h.T(" "), h.Span(entrySummaryStyle.Sheet(), toneAttr(tone), h.Text(topic.Summary)))
		}))
	}
	parts = append(parts, h.If(p.phone, func(ctx context.Context) h.Node { return IconChevron.Draw(ctx) }))
	return link(ctx, func(t *rx.Track) string { return p.rc.Location(t).Path + "?" + viewKey + "=" + topic.ID }, parts...)
}

// choose is a press on an entry. One that is open already only takes the focus.
func (p *topics) choose(id string) {
	now := rx.Untracked()
	if p.openID(now) == id && !p.replaced(now) {
		p.focus(id, id)
		return
	}
	p.chosen.Store(true)
}

// leadToTopic moves the focus to the title of a topic that was opened, and on a phone back to its
// entry when the index is there again. A wider window or a search that ends moves nothing.
func (p *topics) leadToTopic(ctx context.Context) h.Item {
	before, phoneBefore := p.openID(rx.Untracked()), p.phone(rx.Untracked())
	rx.WatchSync(ctx, func(t *rx.Track) {
		now, phone, replaced := p.openID(t), p.phone(t), p.replaced(t)
		from, turned := before, phone != phoneBefore
		before, phoneBefore = now, phone
		if replaced || turned || now == from && !p.chosen.Load() {
			return
		}
		p.chosen.Store(false)
		rx.AfterCommit(ctx, func() { p.focus(now, from) })
	})
	return h.Ref(p.box)
}

func (p *topics) focus(now, from string) {
	page := p.box.Closest("[data-page]")
	target := "[data-topic-title]"
	switch {
	case now == "":
		target = `[data-topic="` + from + `"]`
	case p.phone(rx.Untracked()):
		target = "h1"
	}
	if el := page.Find(target); el.IsConnected() {
		el.Focus()
	}
}
