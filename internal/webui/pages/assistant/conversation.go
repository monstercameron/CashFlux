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

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/assistant"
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

// conversationView is one conversation with the question box under it.
func (p *page) conversationView(ctx context.Context) h.Node {
	return widgets.Stack(ctx, widgets.StackOpts{Items: []func(context.Context) h.Node{
		func(ctx context.Context) h.Node {
			return h.Div(kit.Link(ctx, kit.LinkOpts{Label: kit.Msg("web.assistant.all"), Href: "/assistant"}))
		},
		func(ctx context.Context) h.Node {
			return design.Load(ctx, design.LoadOpts[talk]{Data: p.talk, Lines: 6, View: func(ctx context.Context, now rx.Getter[talk]) h.Node {
				return h.IfElse(func(t *rx.Track) bool { return now(t).gone }, func(ctx context.Context) h.Node {
					return design.Gone(ctx, func() { p.goTo(design.OpenKey, "") })
				}, func(ctx context.Context) h.Node { return p.question(ctx, "web.assistant.ask.send") })
			}})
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
	if now.CanEdit {
		out = append([]widgets.MenuEntry{{ID: "rename", Label: kit.Msg("web.assistant.rename"), OnSelect: func() { p.goTo(editKey, now.ID) }}}, out...)
		out = append(out, widgets.MenuEntry{ID: "remove", Label: kit.Msg("web.assistant.remove"), Tone: widgets.ToneDanger, OnSelect: p.remove})
	}
	return out
}

// download saves the open conversation as a text file.
func (p *page) download(ctx context.Context) {
	now := p.talk.Peek()
	title := titled(ctx, now.Title, now.Helper)
	var text strings.Builder
	text.WriteString(title + "\n")
	for _, m := range now.Messages {
		text.WriteString("\n" + author(ctx, m, now.Service.Name) + "\n" + p.plain(ctx, m) + "\n")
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

// author says who wrote a message, and for the service what it saw.
func author(ctx context.Context, m assistant.Message, service string) string {
	switch m.By {
	case assistant.ByPerson:
		return i18n.T(ctx, "web.assistant.by.you")
	case assistant.ByDevice:
		return i18n.T(ctx, "web.assistant.by.device")
	}
	if m.Service != "" {
		service = m.Service
	}
	if service == "" { // an old answer, and AI is off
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
// place it will take.
func (p *page) message(t *rx.Track, id string) assistant.Message {
	now, _ := p.talk.Get(t)
	i := slices.IndexFunc(now.Messages, func(m assistant.Message) bool { return m.ID == id })
	if i < 0 {
		return assistant.Message{}
	}
	m := now.Messages[i]
	if c := p.coming.Get(t); c.id == id {
		m = assistant.Message{ID: id, By: assistant.ByService, Text: c.text, State: arriving}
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
