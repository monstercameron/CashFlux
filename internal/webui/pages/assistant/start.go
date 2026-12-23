// SPDX-License-Identifier: MIT

package assistant

import (
	"context"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/assistant"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

const (
	// few is how many records a list shows until somebody asks for all.
	few = 5
	// manyTalks is from how many conversations on searching is worth a field.
	manyTalks = 10
)

// startView is what the page shows before a conversation is open: the question box, three
// suggestions and the conversations.
func (p *page) startView(ctx context.Context) h.Node {
	return design.Load(ctx, design.LoadOpts[assistant.Page]{
		Data: p.start, Lines: 7,
		Empty: func(s assistant.Page) bool { return s.Empty }, EmptyView: emptyView(),
		View: func(ctx context.Context, now rx.Getter[assistant.Page]) h.Node {
			return widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapLG, Items: []func(context.Context) h.Node{
				func(ctx context.Context) h.Node { return p.question(ctx, "web.assistant.ask") },
				func(ctx context.Context) h.Node { return p.starters(ctx, now) },
				func(ctx context.Context) h.Node { return p.talks(ctx, now) },
			}})
		},
	})
}

// starters are questions to press. All of them are answered on the device.
func (p *page) starters(ctx context.Context, now rx.Getter[assistant.Page]) h.Node {
	return h.Div(ds.RowWrap, h.ForSlice(func(t *rx.Track) []assistant.Fact { return now(t).Starters },
		func(f assistant.Fact) string { return string(f.Kind) + f.Name }, func(a, b assistant.Fact) bool { return said(ctx, a, time.Time{}) == said(ctx, b, time.Time{}) },
		func(ctx context.Context, fact rx.Read[assistant.Fact], _ rx.Read[int]) h.Node {
			return kit.Button(ctx, kit.ButtonOpts{
				Common:  kit.Common{ID: "ask-" + string(fact.Peek().Kind)},
				Label:   kit.Fn(func(t *rx.Track) string { return said(ctx, fact.Get(t), now(t).Today) }),
				Variant: kit.Outline, OnClick: func() {
					p.suggest(ctx, fact.Peek())
					text := p.draft.Peek()
					p.draft.Set("")
					p.ask(ctx, text)
				},
			})
		}))
}

// talks are the conversations, the newest first.
func (p *page) talks(ctx context.Context, now rx.Getter[assistant.Page]) h.Node {
	return h.If(func(t *rx.Track) bool { return now(t).Total > 0 }, func(ctx context.Context) h.Node {
		return widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapSM, Items: []func(context.Context) h.Node{
			func(ctx context.Context) h.Node {
				return h.If(func(t *rx.Track) bool { return now(t).Total >= manyTalks }, p.search)
			},
			func(ctx context.Context) h.Node {
				return h.IfElse(func(t *rx.Track) bool { return len(now(t).Conversations) > 0 }, func(ctx context.Context) h.Node {
					return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.assistant.list"), Groups: func(t *rx.Track) []design.Group {
						return []design.Group{p.talkGroup(ctx, t, now(t))}
					}})
				}, func(ctx context.Context) h.Node {
					return quiet(func(t *rx.Track) string {
						return i18n.T(ctx, "web.assistant.list.none", i18n.Str("words", p.rc.Query(t, wordsKey)))
					})
				})
			},
		}})
	})
}

func (p *page) talkGroup(ctx context.Context, t *rx.Track, now assistant.Page) design.Group {
	out := design.Group{ID: "talks", Title: i18n.T(ctx, "web.assistant.list")}
	if now.Shared {
		out.Note = i18n.T(ctx, "web.assistant.list.shared")
	}
	shown, more := p.first(ctx, t, out.ID, len(now.Conversations))
	out.More = more
	for _, line := range now.Conversations[:shown] {
		out.Rows = append(out.Rows, design.Row{ID: line.ID, Title: titled(ctx, line.Title, line.Helper), Href: "?" + design.OpenKey + "=" + line.ID, Detail: line.Found, Reading: design.Day(ctx, line.At, now.Today)})
	}
	return out
}

// first says how many records of a list to show, and returns the way to the others.
func (p *page) first(ctx context.Context, t *rx.Track, list string, all int) (int, *widgets.Action) {
	if all <= few || p.unfolded.Get(t)[list] {
		return all, nil
	}
	return few, &widgets.Action{ID: list + "-more", Label: kit.Lit(count(ctx, "web.assistant.list.more", all-few)), OnClick: func() { p.unfold(list, true) }}
}

func (p *page) unfold(id string, open bool) {
	next := map[string]bool{id: open}
	for other, was := range p.unfolded.Peek() {
		if other != id {
			next[other] = was
		}
	}
	p.unfolded.Set(next)
}

func (p *page) search(ctx context.Context) h.Node {
	words := rx.New(p.rc.PeekQuery(wordsKey))
	return kit.SearchField(ctx, kit.SearchFieldOpts{
		Label: kit.Msg("web.assistant.list.search"), Value: words, Clearable: true, Debounce: searchPause,
		OnSearch: func(text string) { p.rc.SetQuery(wordsKey, text) },
	})
}

const searchPause = 300 * time.Millisecond

// question is the box with the line that says what leaves the device.
func (p *page) question(ctx context.Context, sendLabel string) h.Node {
	return h.Div(ds.ColTight, h.Ref(p.box),
		widgets.Conversation(ctx, widgets.ConversationOpts{
			Common: kit.Common{ID: "question"}, Label: kit.Msg("web.assistant.ask.label"), Placeholder: kit.Msg("web.assistant.ask.placeholder"),
			Messages: p.messages(ctx), Draft: p.draft, Busy: p.asking.IsBusy,
			SendLabel: kit.Msg(sendLabel), LatestLabel: kit.Msg("web.assistant.ask.latest"),
			RetryLabel: kit.Msg("web.assistant.again"), OnRetry: func(id string) { p.again(ctx, p.questionBefore(id)) },
			OnSend: func(text string, _ []widgets.ConversationAttachment) { p.ask(ctx, text) },
		}),
		h.If(func(t *rx.Track) bool { return p.coming.Get(t).id != "" }, func(ctx context.Context) h.Node {
			return h.Div(button(ctx, "stop", kit.Msg("web.assistant.ask.stop"), kit.Secondary, p.halt))
		}),
		h.If(func(t *rx.Track) bool { return p.replaces.Get(t) != "" && p.coming.Get(t).id == "" }, func(ctx context.Context) h.Node {
			return h.Div(ds.RowWrap, h.Span(ds.Muted, kit.Msg("web.assistant.edit.says").Node(ctx)),
				button(ctx, "edit-stop", kit.Msg("web.assistant.edit.stop"), kit.Ghost, func() { p.replaces.Set(""); p.draft.Set("") }))
		}),
		h.Div(ds.RowWrap, h.Span(ds.Muted, h.Text(func(t *rx.Track) string { return p.shareText(ctx, t) })),
			h.If(p.canShare, func(ctx context.Context) h.Node {
				return button(ctx, "share", kit.Msg("web.assistant.share.change"), kit.Ghost, func() { p.goTo(sendKey, p.rc.PeekQuery(design.OpenKey)) })
			})),
	)
}

// canShare reports that there is a conversation whose sharing can be chosen.
func (p *page) canShare(t *rx.Track) bool {
	now, _ := p.talk.Get(t)
	return p.isOpen(t) && now.ID != "" && now.Service.State == assistant.Ready
}

func (p *page) shareText(ctx context.Context, t *rx.Track) string {
	now, _ := p.talk.Get(t)
	off := now.Service.State == assistant.Off || now.Service.State == assistant.NoService
	if !p.isOpen(t) || now.Share == assistant.Nothing || off {
		return i18n.T(ctx, "web.assistant.share.none")
	}
	return i18n.T(ctx, "web.assistant.share."+string(now.Share), i18n.Str("service", now.Service.Name))
}

// emptyView is what the page shows before there is anything to ask about.
func emptyView() *widgets.EmptyOpts {
	return &widgets.EmptyOpts{
		Title: kit.Msg("web.assistant.empty.title"), Text: kit.Msg("web.assistant.empty.text"), HeadingLevel: 2,
		Actions: []widgets.Action{{ID: "add", Label: kit.Msg("web.assistant.empty.add"), Href: to("/accounts", design.OpenKey, design.OpenNew)}},
	}
}
