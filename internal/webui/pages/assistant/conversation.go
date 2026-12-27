// SPDX-License-Identifier: MIT

package assistant

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/device"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/assistant"
	"github.com/monstercameron/CashFlux/internal/stopgap"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

func (p *page) conversation(ctx context.Context, id string) (talk, error) {
	if id == "" {
		return talk{}, nil
	}
	now, err := p.area.Conversation(ctx, id)
	if errors.Is(err, kernel.ErrNotFound) {
		return talk{id: id, gone: true}, nil
	}
	return talk{id: id, Conversation: now}, err
}

// conversationView is one conversation, beside the list of all of them where there is room.
func (p *page) conversationView(ctx context.Context) h.Node {
	return design.Workbench(ctx, design.WorkbenchOpts{
		Open: p.isOpen, Back: kit.Msg("web.assistant.all"), Close: func() { p.goTo(design.OpenKey, "") }, CanvasLabel: kit.Msg("web.assistant.talk"),
		List: func(ctx context.Context) h.Node {
			return design.Load(ctx, design.LoadOpts[assistant.Page]{Data: p.start, Lines: 6, View: p.talks})
		},
		Canvas: func(ctx context.Context) h.Node {
			return h.Key(rx.At(p.rc.Query, design.OpenKey), func(ctx context.Context, id string) h.Node {
				return design.Load(ctx, design.LoadOpts[talk]{Data: p.talk, Lines: 6, View: func(ctx context.Context, now rx.Getter[talk]) h.Node {
					return h.IfElse(func(t *rx.Track) bool { return id != "" && now(t).id != id }, func(ctx context.Context) h.Node {
						return widgets.Skeleton(ctx, widgets.SkeletonOpts{Lines: 6})
					}, func(ctx context.Context) h.Node {
						return h.IfElse(func(t *rx.Track) bool { return now(t).gone }, func(ctx context.Context) h.Node {
							return design.Gone(ctx, func() { p.goTo(design.OpenKey, "") })
						}, func(ctx context.Context) h.Node { return p.transcript(ctx, now) })
					})
				}})
			})
		},
	})
}

// transcript is the messages with the question box under them. Kept answers are read-only and show
// no question box.
func (p *page) transcript(ctx context.Context, now rx.Getter[talk]) h.Node {
	return h.IfElse(func(t *rx.Track) bool { return now(t).Kept }, func(ctx context.Context) h.Node {
		return p.keptTranscript(ctx, now)
	}, p.liveTranscript)
}

func (p *page) liveTranscript(ctx context.Context) h.Node {
	o := p.box(ctx, "web.assistant.ask.send")
	o.Layout, o.Placeholder = widgets.ConversationPage, kit.Msg("web.assistant.ask.more")
	o.Messages, o.LatestLabel = p.messages(ctx), kit.Msg("web.assistant.ask.latest")
	o.RetryLabel, o.OnRetry = kit.Msg("web.assistant.again"), func(id string) { p.again(ctx, p.questionBefore(id)) }
	o.CancelLabel, o.OnCancel = kit.Msg("web.assistant.ask.stop"), p.halt
	return design.Conversation(ctx, o)
}

// keptTranscript shows legacy pinned answers without a composer or AI service attribution.
func (p *page) keptTranscript(ctx context.Context, now rx.Getter[talk]) h.Node {
	return widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapMD, Items: []func(context.Context) h.Node{
		func(ctx context.Context) h.Node {
			return h.P(ds.Muted, kit.Msg("web.assistant.kept.says").Node(ctx))
		},
		func(ctx context.Context) h.Node {
			return h.ForSlice(func(t *rx.Track) []assistant.Message {
				return now(t).Messages
			}, func(m assistant.Message) string { return m.ID }, nil, func(ctx context.Context, msg rx.Read[assistant.Message], idx rx.Read[int]) h.Node {
				m := msg.Get(rx.Untracked())
				return design.Panel(ctx, widgets.PanelOpts{Body: func(ctx context.Context) h.Node {
					note := i18n.T(ctx, "web.assistant.by.kept")
					if !m.At.IsZero() {
						note += " · " + design.DayAlone(ctx, m.At, now(rx.Untracked()).Today)
					}
					return h.Div(ds.ColTight,
						stopgap.Markdown(ctx, stopgap.MarkdownOpts{Heading: 3, Text: func(t *rx.Track) string { return msg.Get(t).Text }}),
						h.Div(ds.RowWrap, h.Span(ds.Muted, h.T(note)), design.Button(ctx, kit.ButtonOpts{
							Common: kit.Common{ID: "copy-" + m.ID, AriaLabel: kit.Fn(func(t *rx.Track) string {
								return i18n.T(ctx, "web.assistant.copy.for", i18n.Int("number", idx.Get(t)+1))
							})},
							Label:   kit.Msg("web.assistant.copy"),
							Variant: kit.Ghost,
							OnClick: func() {
								toasts := design.Use(ctx).Toasts
								ds.Copy(p.plain(ctx, msg.Get(rx.Untracked())), func(ok bool) {
									if ok {
										toasts.Show(widgets.Toast{ID: "copied", Text: kit.Msg("web.assistant.copied")})
									}
								})
							},
						})),
					)
				}})
			})
		},
	}})
}

// more are the actions on the open conversation.
func (p *page) more(ctx context.Context, t *rx.Track) []widgets.MenuEntry {
	now, _ := p.talk.Get(t)
	if !p.isOpen(t) || now.ID == "" {
		return nil
	}
	out := []widgets.MenuEntry{{ID: "download", Label: kit.Msg("web.assistant.download"), OnSelect: func() { p.download(ctx) }}}
	if p.canShare(t) {
		out = append(out, widgets.MenuEntry{ID: "share", Label: kit.Msg("web.assistant.share.change"), OnSelect: p.changeShare})
	}
	if now.CanEdit {
		if !now.Kept {
			out = append([]widgets.MenuEntry{{ID: "rename", Label: kit.Msg("web.assistant.rename"), OnSelect: func() { p.goTo(editKey, now.ID) }}}, out...)
		}
		out = append(out, widgets.MenuEntry{ID: "remove", Label: kit.Msg("web.assistant.remove"), Tone: widgets.ToneDanger, OnSelect: p.remove})
	}
	return out
}

// download saves the open conversation as a text file.
func (p *page) download(ctx context.Context) {
	now := p.talk.Peek()
	title := titled(ctx, now.Title, now.Helper, now.Kept)
	var text strings.Builder
	text.WriteString(title + "\n")
	for _, m := range now.Messages {
		text.WriteString("\n" + author(ctx, m, now.Conversation) + "\n" + p.plain(ctx, m) + "\n")
	}
	name := strings.Map(func(r rune) rune {
		if strings.ContainsRune(`/\:*?"<>|`, r) {
			return -1
		}
		return r
	}, title)
	if err := device.DownloadBlob(ctx, name+".txt", "text/plain;charset=utf-8", []byte(text.String())); err != nil {
		design.Use(ctx).Toasts.Show(widgets.Toast{ID: "failed", Tone: widgets.ToneDanger, Text: kit.Msg("web.assistant.download.failed")})
	}
}

// author says who wrote a message, and for the service what it saw. An old answer does not name its
// service. It came from the one of the conversation, unless the settings name another one by now.
func author(ctx context.Context, m assistant.Message, in assistant.Conversation) string {
	switch m.By {
	case assistant.ByPerson:
		return i18n.T(ctx, "web.assistant.by.you")
	case assistant.ByDevice:
		return i18n.T(ctx, "web.assistant.by.device")
	case assistant.ByKept:
		return i18n.T(ctx, "web.assistant.by.kept")
	}
	service := m.Service
	if service == "" && !in.Moved {
		service = in.Service.Name
	}
	if service == "" {
		return i18n.T(ctx, "web.assistant.by.service")
	}
	if m.Share == assistant.Detail {
		return i18n.T(ctx, "web.assistant.by.detail", i18n.Str("service", service))
	}
	return i18n.T(ctx, "web.assistant.by.totals", i18n.Str("service", service))
}

// plain is a message without its formatting.
func (p *page) plain(ctx context.Context, m assistant.Message) string {
	if len(m.Says) == 0 {
		return m.Text
	}
	today := p.talk.Peek().Today
	texts := make([]string, len(m.Says))
	for i, fact := range m.Says {
		texts[i] = said(ctx, fact, today)
	}
	return strings.Join(texts, " ")
}

// message returns a message of the open conversation, with the answer that is on its way in the
// place it will take. Only the arriving message tracks p.coming chunks.
func (p *page) message(t *rx.Track, id string) assistant.Message {
	now, _ := p.talk.Get(t)
	i := slices.IndexFunc(now.Messages, func(m assistant.Message) bool { return m.ID == id })
	if i < 0 {
		return assistant.Message{}
	}
	m := now.Messages[i]
	if p.comingID.Get(t) == id {
		if c := p.coming.Get(t); c.id == id {
			m = assistant.Message{ID: id, By: assistant.ByService, Text: c.text, State: arriving}
		}
	}
	return m
}

// arriving is the state of an answer that is on its way. The kernel only knows finished ones.
const arriving assistant.MessageState = "arriving"

// questionBefore is the question an answer belongs to.
func (p *page) questionBefore(id string) string {
	last := ""
	for _, m := range p.talk.Peek().Messages {
		if m.By == assistant.ByPerson {
			last = m.ID
		}
		if m.ID == messageID(id) {
			break
		}
	}
	return last
}
