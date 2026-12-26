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

// sharing is the drawer that shows what would be sent, while somebody decides.
type sharing struct {
	*page
	id  string
	now rx.Getter[offer]
	// first is the service the drawer began with.
	first assistant.Service
	// chosen is what the person picked, and empty until they do.
	chosen *rx.Signal[string]
	// refused is set when the settings named another service by the time somebody pressed. waits lasts from
	// then until the drawer shows what holds now.
	refused, waits *rx.Signal[bool]
	// unsent says that the drawer opened because a request was refused.
	unsent bool
	again  func()
}

// preview shows who would get what, and what it can cost. Nothing is sent before its button is
// pressed.
func (p *page) preview(ctx context.Context, id string) h.Node {
	s := &sharing{page: p, id: id, chosen: rx.New(""), refused: rx.New(false), waits: rx.New(false), unsent: p.unsent.Peek() == id}
	p.unsent.Set("")
	data := design.ReadBy(ctx, s.chosen.Get, func(ctx context.Context, share string) (found[offer], error) {
		return orGone(p.offer(ctx, id, assistant.Share(share)))
	})
	s.again = data.Reload
	rx.WatchSync(ctx, func(t *rx.Track) {
		data.Get(t)
		s.waits.Set(false)
	})
	return loadFound(ctx, data, p.closePanel, func(ctx context.Context, now rx.Getter[offer]) h.Node {
		s.now = now
		first := now(rx.Untracked()).Preview
		s.first = first.Service
		return widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapLG, Items: []func(context.Context) h.Node{
			s.says,
			func(ctx context.Context) h.Node { return shareChoice(ctx, s.chosen, first) },
			func(ctx context.Context) h.Node { return goesAndStays(ctx, now) },
			promises,
			func(ctx context.Context) h.Node { return p.costLine(ctx, now) },
			s.buttons,
		}})
	})
}

// says is who would get it. The settings can change while the drawer is open, and then it names the new
// service and says that it did.
func (s *sharing) says(ctx context.Context) h.Node {
	warn := func(text string) func(context.Context) h.Node {
		return func(ctx context.Context) h.Node {
			return design.Notice(ctx, widgets.AlertOpts{Tone: widgets.ToneWarning, Text: kit.Msg(text)})
		}
	}
	moved := func(t *rx.Track) bool {
		now := s.now(t).Service
		return s.refused.Get(t) || now.Name != s.first.Name || now.ByServer != s.first.ByServer
	}
	return h.Div(ds.ColTight, h.Aria("live", "polite"),
		h.If(moved, warn("web.assistant.send.moved")),
		h.If(func(t *rx.Track) bool { return s.unsent && !moved(t) }, warn("web.assistant.send.unsent")),
		h.P(ds.Prose, h.Text(func(t *rx.Track) string {
			v := s.now(t).Preview
			name := v.Service.Name
			if name == "" {
				name = i18n.T(ctx, "web.assistant.send.serviceFallback")
			}
			return i18n.T(ctx, previewSays(v), i18n.Str("service", name))
		})))
}

// behind reports that the drawer does not show yet what was chosen, or who would get it now. Its button
// waits for that, because it agrees to what the drawer shows.
func (s *sharing) behind(t *rx.Track) bool {
	chosen := s.chosen.Get(t)
	return s.waits.Get(t) || chosen != "" && chosen != string(s.now(t).Share)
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
	return h.Div(h.IfElse(func(t *rx.Track) bool { return now(t).Problem != nil }, func(ctx context.Context) h.Node {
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

// buttons send a question, or save what a conversation or a helper may send from now on.
func (s *sharing) buttons(ctx context.Context) h.Node {
	main := kit.ButtonOpts{
		Common:  kit.Common{ID: "send", Disabled: func(t *rx.Track) bool { return s.now(t).Problem != nil }},
		Label:   kit.Msg("web.assistant.send.save"),
		Busy:    func(t *rx.Track) bool { return s.behind(t) || s.do.IsBusy(t) },
		OnClick: func() { s.allow(s.now(rx.Untracked()).Share) },
	}
	other, leave := kit.Msg("web.assistant.send.not"), s.closePanel
	switch s.now(rx.Untracked()).For {
	case assistant.ForMessage:
		main.Label = kit.Fn(func(t *rx.Track) string {
			return i18n.T(ctx, "web.assistant.send", i18n.Str("service", s.now(t).Service.Name))
		})
		main.OnClick = func() {
			v := s.now(rx.Untracked())
			s.closePanel()
			s.send(assistant.Sending{MessageID: s.id, Share: v.Share, Stamp: v.Stamp})
		}
	case assistant.ForHelper:
		main.Label = kit.Fn(func(t *rx.Track) string {
			switch v := s.now(t); {
			case v.helper.Often == assistant.Never:
				return i18n.T(ctx, "web.assistant.sends.allow")
			case v.helper.Moved:
				return i18n.T(ctx, "web.assistant.sends.again", i18n.Str("service", v.Service.Name))
			}
			return i18n.T(ctx, "web.assistant.send.save")
		})
		main.OnClick = func() {
			if v := s.now(rx.Untracked()); v.helper.Often == assistant.Never {
				s.switchOn(v.helper, v.Share)
			} else {
				s.allow(v.Share)
			}
		}
	default:
		main.Disabled = nil // a choice for later can always be saved
		main.Label = kit.Fn(func(t *rx.Track) string {
			if talk, _ := s.talk.Get(t); talk.ID == s.id && talk.Moved {
				return i18n.T(ctx, "web.assistant.sends.again", i18n.Str("service", s.now(t).Service.Name))
			}
			return i18n.T(ctx, "web.assistant.send.save")
		})
		other, leave = kit.Msg("web.assistant.send.keep"), func() { s.allow(assistant.Nothing) }
	}
	return h.Div(ds.RowWrap, design.Button(ctx, main), button(ctx, "send-not", other, kit.Ghost, leave))
}

// agree runs what the person agreed to and closes the drawer. When the settings name another service by
// now, nothing was agreed: the drawer stays and shows that one.
func (s *sharing) agree(done string, do func(context.Context) (kernel.Receipt, error)) {
	s.do.Run(design.RunOpts{
		Do: do, Done: kit.Msg(done),
		Then: func(kernel.Receipt) { s.reload(); s.closePanel() },
		Conflict: func() {
			s.refused.Set(true)
			s.waits.Set(true)
			s.again()
		},
	})
}

func (s *sharing) allow(share assistant.Share) {
	s.agree("web.assistant.send.saved", func(ctx context.Context) (kernel.Receipt, error) { return s.area.Allow(ctx, s.id, share) })
}

// switchOn lets a helper see share and then switches it on. It says so only when both are done.
func (s *sharing) switchOn(helper assistant.Helper, share assistant.Share) {
	often := assistant.Monthly
	if helper.Kind == assistant.HelperWorkflow {
		often = assistant.WithWorkflow
	}
	s.agree("web.assistant.sends.on", func(ctx context.Context) (kernel.Receipt, error) {
		if receipt, err := s.area.Allow(ctx, helper.ID, share); err != nil {
			return receipt, err
		}
		return s.area.SetHelper(ctx, helper.ID, often)
	})
}
