// SPDX-License-Identifier: MIT

package assistant

import (
	"cmp"
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/assistant"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// offer is what would be sent. helper is the one it is about, when it is about one.
type offer struct {
	assistant.Preview
	helper assistant.Helper
}

func (p *page) offer(ctx context.Context, id string, share assistant.Share) (offer, error) {
	now, err := p.area.Preview(ctx, id, share)
	if err != nil || now.For != assistant.ForHelper {
		return offer{Preview: now}, err
	}
	runs, err := p.area.Automations(ctx)
	for _, helper := range runs.Senders {
		if helper.ID == id {
			return offer{now, helper}, err
		}
	}
	return offer{Preview: now}, cmp.Or(err, kernel.ErrNotFound)
}

// preview shows who would get what, and what it can cost. Nothing is sent before its button is
// pressed.
func (p *page) preview(ctx context.Context, id string) h.Node {
	chosen := rx.New("")
	data := design.ReadBy(ctx, chosen.Get, func(ctx context.Context, share string) (found[offer], error) {
		return orGone(p.offer(ctx, id, assistant.Share(share)))
	})
	return loadFound(ctx, data, p.closePanel, func(ctx context.Context, now rx.Getter[offer]) h.Node {
		first := now(rx.Untracked())
		return widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapLG, Items: []func(context.Context) h.Node{
			func(ctx context.Context) h.Node {
				return h.P(ds.Prose, h.T(i18n.T(ctx, previewSays(first.Preview), i18n.Str("service", first.Service.Name))))
			},
			func(ctx context.Context) h.Node { return shareChoice(ctx, chosen, first.Preview) },
			func(ctx context.Context) h.Node { return goesAndStays(ctx, now) },
			promises,
			func(ctx context.Context) h.Node { return p.costLine(ctx, now) },
			func(ctx context.Context) h.Node { return p.previewButtons(ctx, id, now) },
		}})
	})
}

// previewSays is why the drawer is open.
func previewSays(now assistant.Preview) string {
	switch {
	case now.For == assistant.ForHelper:
		return "web.assistant.send.helper"
	case now.For == assistant.ForConversation:
		return "web.assistant.send.lasts"
	case now.Service.ByServer:
		return "web.assistant.send.server"
	}
	return "web.assistant.send.says"
}

func shareChoice(ctx context.Context, chosen *rx.Signal[string], first assistant.Preview) h.Node {
	options := []kit.Option{
		{Value: string(assistant.Totals), Label: kit.Msg("web.assistant.send.totals")},
		{Value: string(assistant.Detail), Label: kit.Msg("web.assistant.send.detail")},
	}
	if first.Least == assistant.Detail {
		options = options[1:]
	}
	return kit.RadioGroup(ctx, kit.RadioGroupOpts{
		Legend: kit.Msg("web.assistant.send.see"), Value: rx.New(string(first.Share)), Options: options, OnChange: chosen.Set,
	})
}

func goesAndStays(ctx context.Context, now rx.Getter[offer]) h.Node {
	list := func(pick func(assistant.Preview) []assistant.Item) func(context.Context) h.Node {
		return func(ctx context.Context) h.Node {
			return lines(func(t *rx.Track) []string { return itemTexts(ctx, pick(now(t).Preview)) })
		}
	}
	return widgets.Descriptions(ctx, widgets.DescriptionsOpts{Items: []widgets.Description{
		{Term: kit.Msg("web.assistant.send.goes"), Content: list(func(v assistant.Preview) []assistant.Item { return v.Sends })},
		{Term: kit.Msg("web.assistant.send.stays"), Content: list(func(v assistant.Preview) []assistant.Item { return v.Stays })},
	}})
}

// promises are what holds for everything the assistant sends, in the words Settings has too.
func promises(ctx context.Context) h.Node {
	return kit.Disclosure(ctx, kit.DisclosureOpts{Common: kit.Common{ID: "promises"}, Summary: kit.Msg("web.assistant.send.rules"), Quiet: true, Body: func(ctx context.Context) h.Node {
		var out []widgets.Description
		for _, promise := range assistant.Promises() {
			out = append(out, widgets.Description{
				Term: kit.Lit(design.Wording(ctx, promise.Title.Code, promise.Title.Args...)), Value: kit.Lit(design.Wording(ctx, promise.Text.Code, promise.Text.Args...)),
			})
		}
		return widgets.Descriptions(ctx, widgets.DescriptionsOpts{Items: out})
	}})
}

// costLine says the most it can cost, or why it cannot be sent now.
func (p *page) costLine(ctx context.Context, now rx.Getter[offer]) h.Node {
	return h.Div(h.Aria("live", "polite"), h.IfElse(func(t *rx.Track) bool { return now(t).Problem != nil }, func(ctx context.Context) h.Node {
		return widgets.Callout(ctx, widgets.CalloutOpts{Tone: widgets.ToneWarning, Text: kit.Fn(func(t *rx.Track) string {
			v := now(t)
			if v.Problem == nil {
				return ""
			}
			return reason(ctx, *v.Problem, v.Service.Name)
		})})
	}, func(ctx context.Context) h.Node {
		return h.P(ds.Prose, h.Text(func(t *rx.Track) string { return costSentence(ctx, now(t).AtMost) }))
	}))
}

func costSentence(ctx context.Context, c assistant.Cost) string {
	switch {
	case !c.Known:
		return i18n.T(ctx, "web.assistant.send.price")
	case c.UnderCent:
		return i18n.T(ctx, "web.assistant.send.cent")
	}
	return i18n.T(ctx, "web.assistant.send.cost", i18n.Str("amount", design.AmountText(c.Amount)))
}

// previewButtons send a question, or save what a conversation or a helper may send from now on.
func (p *page) previewButtons(ctx context.Context, id string, now rx.Getter[offer]) h.Node {
	first := now(rx.Untracked())
	blocked := func(t *rx.Track) bool { return now(t).Problem != nil }
	allow := func(share assistant.Share, done string) {
		p.change(kit.Msg(done), func(ctx context.Context) (kernel.Receipt, error) { return p.area.Allow(ctx, id, share) }, p.closePanel)
	}
	main, press := kit.Msg("web.assistant.send.save"), func() { allow(now(rx.Untracked()).Share, "web.assistant.send.saved") }
	other, leave := kit.Msg("web.assistant.send.not"), p.closePanel
	switch first.For {
	case assistant.ForMessage:
		main = kit.Msg("web.assistant.send", i18n.Str("service", first.Service.Name))
		press = func() {
			v := now(rx.Untracked())
			p.closePanel()
			p.send(assistant.Sending{MessageID: id, Share: v.Share, Stamp: v.Stamp})
		}
	case assistant.ForHelper:
		if first.helper.Often == assistant.Never {
			main = kit.Msg("web.assistant.sends.allow")
			press = func() { p.switchOn(first.helper, now(rx.Untracked()).Share) }
		}
	default:
		blocked = nil // a choice for later can always be saved
		other, leave = kit.Msg("web.assistant.send.keep"), func() { allow(assistant.Nothing, "web.assistant.send.saved") }
	}
	return h.Div(ds.RowWrap,
		kit.Button(ctx, kit.ButtonOpts{Common: kit.Common{ID: "send", Disabled: blocked}, Label: main, OnClick: press}),
		button(ctx, "send-not", other, kit.Ghost, leave))
}

// switchOn lets a helper see share and then switches it on. It says so only when both are done.
func (p *page) switchOn(helper assistant.Helper, share assistant.Share) {
	often := assistant.Monthly
	if helper.Kind == assistant.HelperWorkflow {
		often = assistant.WithWorkflow
	}
	p.change(kit.Msg("web.assistant.sends.on"), func(ctx context.Context) (kernel.Receipt, error) {
		if receipt, err := p.area.Allow(ctx, helper.ID, share); err != nil {
			return receipt, err
		}
		return p.area.SetHelper(ctx, helper.ID, often)
	}, p.closePanel)
}
