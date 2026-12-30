// SPDX-License-Identifier: MIT

package assistant

import (
	"context"
	"net/url"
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

// startView is what the page shows before a conversation is open: the question box with three
// suggestions, and the conversations beside it.
func (p *page) startView(ctx context.Context) h.Node {
	return design.Load(ctx, design.LoadOpts[assistant.Page]{
		Data: p.start, Lines: 7,
		Empty: func(s assistant.Page) bool { return s.Empty }, EmptyView: emptyView(),
		View: func(ctx context.Context, now rx.Getter[assistant.Page]) h.Node {
			begin := func(ctx context.Context) h.Node {
				return design.Panel(ctx, widgets.PanelOpts{Body: func(ctx context.Context) h.Node {
					return h.Fragment(p.newQuestion(ctx), p.starters(ctx, now))
				}})
			}
			return h.IfElse(func(t *rx.Track) bool { return now(t).Total > 0 }, func(ctx context.Context) h.Node {
				return design.Beside(ctx, begin, func(ctx context.Context) h.Node { return p.talks(ctx, now) })
			}, begin)
		},
	})
}

// starters are questions to press. All of them are answered on the device.
func (p *page) starters(ctx context.Context, now rx.Getter[assistant.Page]) h.Node {
	return h.Div(ds.RowWrap, h.ForSlice(func(t *rx.Track) []assistant.Fact { return now(t).Starters },
		func(f assistant.Fact) string { return string(f.Kind) + f.Name }, func(a, b assistant.Fact) bool { return said(ctx, a, time.Time{}) == said(ctx, b, time.Time{}) },
		func(ctx context.Context, fact rx.Read[assistant.Fact], _ rx.Read[int]) h.Node {
			return design.Button(ctx, kit.ButtonOpts{
				Common:  kit.Common{ID: "ask-" + string(fact.Peek().Kind)},
				Label:   kit.Fn(func(t *rx.Track) string { return said(ctx, fact.Get(t), now(t).Today) }),
				Variant: kit.Outline, Leading: design.AskSign, OnClick: func() {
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
	return widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapSM, Items: []func(context.Context) h.Node{
		func(ctx context.Context) h.Node {
			return h.If(func(t *rx.Track) bool { return now(t).Total >= manyTalks }, p.search)
		},
		func(ctx context.Context) h.Node {
			return h.IfElse(func(t *rx.Track) bool { return len(now(t).Conversations) > 0 }, func(ctx context.Context) h.Node {
				return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.assistant.list"), Limit: few, Groups: func(t *rx.Track) []design.Group {
					return []design.Group{talkGroup(ctx, now(t))}
				}})
			}, func(ctx context.Context) h.Node {
				return quiet(func(t *rx.Track) string {
					return i18n.T(ctx, "web.assistant.list.none", i18n.Str("words", p.rc.Query(t, wordsKey)))
				})
			})
		},
	}})
}

func talkGroup(ctx context.Context, now assistant.Page) design.Group {
	out := design.Group{ID: "talks", Title: i18n.T(ctx, "web.assistant.list")}
	if now.Shared {
		out.Note = i18n.T(ctx, "web.assistant.list.shared")
	}
	for _, line := range now.Conversations {
		reading := ""
		if !line.At.IsZero() {
			reading = design.DayAlone(ctx, line.At, now.Today)
		}
		out.Rows = append(out.Rows, design.Row{ID: line.ID, Title: titled(ctx, line.Title, line.Helper, line.Kept), Href: "?" + design.OpenKey + "=" + url.QueryEscape(line.ID), Detail: line.Found, Reading: reading})
	}
	return out
}

func (p *page) search(ctx context.Context) h.Node {
	words := rx.New(p.rc.PeekQuery(wordsKey))
	return kit.SearchField(ctx, kit.SearchFieldOpts{
		Label: kit.Msg("web.assistant.list.search"), Value: words, Clearable: true, Debounce: searchPause,
		OnSearch: func(text string) { p.rc.SetQuery(wordsKey, text) },
	})
}

const searchPause = 300 * time.Millisecond

// newQuestion is the box that begins a conversation, with the line that says what leaves the device.
func (p *page) newQuestion(ctx context.Context) h.Node {
	return design.Conversation(ctx, p.box(ctx, "web.assistant.ask"))
}

// box is the question box of the start and of a conversation.
func (p *page) box(ctx context.Context, sendLabel string) widgets.ConversationOpts {
	return widgets.ConversationOpts{
		Common: kit.Common{ID: "question", Description: kit.Fn(func(t *rx.Track) string {
			if p.replaces.Get(t) != "" {
				return i18n.T(ctx, "web.assistant.edit.says")
			}
			return p.shareText(ctx, t)
		})},
		Label: kit.Msg("web.assistant.ask.label"), Placeholder: kit.Msg("web.assistant.ask.placeholder"), Draft: p.draft, SendLabel: kit.Msg(sendLabel),
		OnSubmit: func(text string, _ []widgets.ConversationAttachment) bool { return p.ask(ctx, text) },
	}
}

// canShare reports that there is a conversation whose sharing can be chosen.
func (p *page) canShare(t *rx.Track) bool {
	now, _ := p.talk.Get(t)
	return p.isOpen(t) && now.ID != "" && !now.Kept && now.Service.State == assistant.Ready
}

// changeShare opens the choice of what the service may see of the open conversation.
func (p *page) changeShare() { p.goTo(sendKey, p.rc.PeekQuery(design.OpenKey)) }

func (p *page) shareText(ctx context.Context, t *rx.Track) string {
	now, _ := p.talk.Get(t)
	off := now.Service.State == assistant.Off || now.Service.State == assistant.NoService
	if !p.isOpen(t) || now.Share == assistant.Nothing || off {
		return i18n.T(ctx, "web.assistant.share.none")
	}
	share := string(now.Share)
	if now.Moved {
		share = "moved"
	}
	return i18n.T(ctx, "web.assistant.share."+share, design.Named("service", now.Service.Name))
}

// emptyView is what the page shows before there is anything to ask about.
func emptyView() *widgets.EmptyOpts {
	return &widgets.EmptyOpts{
		Title: kit.Msg("web.assistant.empty.title"), Text: kit.Msg("web.assistant.empty.text"), HeadingLevel: 2,
		Actions: []widgets.Action{{ID: "add", Label: kit.Msg("web.assistant.empty.add"), Href: to("/accounts", design.OpenKey, design.OpenNew)}},
	}
}
