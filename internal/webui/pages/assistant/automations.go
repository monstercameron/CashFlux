// SPDX-License-Identifier: MIT

package assistant

import (
	"context"
	"strings"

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

// byItself is what runs without being asked: what sends data first, then what stays on the device.
func (p *page) byItself(ctx context.Context) h.Node {
	return design.Load(ctx, design.LoadOpts[assistant.Automations]{Data: p.runs, Lines: 8, View: func(ctx context.Context, now rx.Getter[assistant.Automations]) h.Node {
		return widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapLG, Items: []func(context.Context) h.Node{
			func(ctx context.Context) h.Node { return p.senders(ctx, now) },
			func(ctx context.Context) h.Node { return p.checks(ctx, now) },
			func(ctx context.Context) h.Node { return p.digest(ctx, now) },
			func(ctx context.Context) h.Node { return spent(ctx, now) },
		}})
	}})
}

func (p *page) senders(ctx context.Context, now rx.Getter[assistant.Automations]) h.Node {
	return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.assistant.sends"), Title: kit.Msg("web.assistant.sends"), Rows: func(t *rx.Track) []design.Row {
		v := now(t)
		out := make([]design.Row, len(v.Senders))
		for i, helper := range v.Senders {
			out[i] = p.helper(ctx, helper, v)
		}
		return out
	}})
}

// helper is a sender with its button. Switching one on shows first what it would send.
func (p *page) helper(ctx context.Context, helper assistant.Helper, v assistant.Automations) design.Row {
	kind := "web.assistant.helper." + string(helper.Kind)
	row := design.Row{ID: helper.ID, Title: i18n.T(ctx, kind, i18n.Str("name", helper.Name)), Detail: i18n.T(ctx, kind+".says")}
	on := helper.Often != assistant.Never
	if on {
		row.Note = i18n.T(ctx, "web.assistant.sends."+string(helper.Share), i18n.Str("often", i18n.T(ctx, "web.assistant.often."+string(helper.Often))),
			i18n.Str("service", v.Service.Name), i18n.Str("amount", costText(ctx, helper.AtMost)))
	}
	if !v.CanEdit {
		return row
	}
	row.Actions = []widgets.Action{onOff(ctx, on, row.Title, func(want bool) {
		if want {
			p.goTo(sendKey, helper.ID)
			return
		}
		p.setHelper(helper.ID, assistant.Never, "web.assistant.sends.off")
	})}
	if on {
		row.Menu = helperMenu(helper.Often)
		row.OnMenu = func(chosen string) {
			if chosen == sendKey {
				p.goTo(sendKey, helper.ID)
				return
			}
			p.setHelper(helper.ID, assistant.Often(chosen), "web.assistant.send.saved")
		}
	}
	return row
}

// onOff is the button that switches something on or off, until rows have a switch of their own.
func onOff(ctx context.Context, on bool, name string, set func(on bool)) widgets.Action {
	label, says := "web.assistant.switch.on", "web.assistant.switch.on.name"
	if on {
		label, says = "web.assistant.switch.off", "web.assistant.switch.off.name"
	}
	return widgets.Action{
		ID: "switch", Label: kit.Msg(label), Variant: kit.Outline, OnClick: func() { set(!on) },
		Attrs: []h.Item{h.Aria("label", i18n.T(ctx, says, i18n.Str("name", name)))},
	}
}

func helperMenu(now assistant.Often) []widgets.MenuEntry {
	var out []widgets.MenuEntry
	for _, often := range []assistant.Often{assistant.Daily, assistant.Weekly, assistant.Monthly} {
		out = append(out, widgets.MenuEntry{ID: string(often), Label: kit.Msg("web.assistant.often." + string(often)), Radio: true, Checked: rx.Const(often == now)})
	}
	return append(out, widgets.MenuEntry{Separator: true}, widgets.MenuEntry{ID: sendKey, Label: kit.Msg("web.assistant.send.see")})
}

func (p *page) setHelper(id string, often assistant.Often, done string) {
	p.change(kit.Msg(done), func(ctx context.Context) (kernel.Receipt, error) { return p.area.SetHelper(ctx, id, often) }, nil)
}

// checks look at the data on the device, in groups by the page they are about.
func (p *page) checks(ctx context.Context, now rx.Getter[assistant.Automations]) h.Node {
	return design.Rows(ctx, design.RowsOpts{
		Label: kit.Msg("web.assistant.checks"), Title: kit.Msg("web.assistant.checks"),
		OnFold: func(id string, folded bool) { p.unfold(id, !folded) },
		Groups: func(t *rx.Track) []design.Group {
			v := now(t)
			out := make([]design.Group, len(v.Checks))
			for i, group := range v.Checks {
				id := "checks-" + string(group.Owner)
				out[i] = design.Group{
					ID: id, Title: i18n.T(ctx, places[group.Owner].label), Folded: !p.unfolded.Get(t)[id],
					Note: count(ctx, "web.assistant.checks.count", len(group.Checks), i18n.Int("on", group.On)),
				}
				for _, check := range group.Checks {
					out[i].Rows = append(out[i].Rows, p.check(ctx, check, v.CanEdit))
				}
			}
			return out
		},
	})
}

func (p *page) check(ctx context.Context, check assistant.Check, canEdit bool) design.Row {
	_, word, _ := strings.Cut(string(check.Kind), ".")
	row := design.Row{ID: string(check.Kind), Title: i18n.T(ctx, "web.assistant.check."+word)}
	if !check.On {
		row.Detail = i18n.T(ctx, "web.assistant.off")
	}
	if canEdit {
		row.Actions = []widgets.Action{onOff(ctx, check.On, row.Title, func(on bool) {
			p.change(kit.Msg("web.assistant.checks.saved"), func(ctx context.Context) (kernel.Receipt, error) { return p.area.SetCheck(ctx, check.Kind, on) }, nil)
		})}
	}
	return row
}

// digest is how often new findings make a notification.
func (p *page) digest(ctx context.Context, now rx.Getter[assistant.Automations]) h.Node {
	value := rx.New("")
	rx.WatchSync(ctx, func(t *rx.Track) { value.Set(string(now(t).Digest)) })
	var options []kit.Option
	for _, often := range []assistant.Often{assistant.Never, assistant.AtOnce, assistant.Daily, assistant.Weekly, assistant.Monthly} {
		options = append(options, kit.Option{Value: string(often), Label: kit.Msg("web.assistant.often." + string(often))})
	}
	return kit.Select(ctx, kit.SelectOpts{
		Common: kit.Common{ID: "digest"}, Label: kit.Msg("web.assistant.checks.tell"), Value: value, Options: options,
		OnChange: func(often string) {
			p.change(kit.Msg("web.assistant.checks.saved"), func(ctx context.Context) (kernel.Receipt, error) {
				return p.area.SetDigest(ctx, assistant.Often(often))
			}, nil)
		},
	})
}

// spent is what AI cost this month, by what it was used for.
func spent(ctx context.Context, now rx.Getter[assistant.Automations]) h.Node {
	return h.Div(ds.ColTight,
		design.Rows(ctx, design.RowsOpts{
			Label: kit.Msg("web.assistant.cost"), Title: kit.Msg("web.assistant.cost"),
			Total: func(t *rx.Track) *kernel.Total { return &kernel.Total{Amount: now(t).Cost.Total} },
			Rows: func(t *rx.Track) []design.Row {
				var out []design.Row
				for _, use := range now(t).Cost.Uses {
					out = append(out, design.Row{
						ID: string(use.Kind), Title: i18n.T(ctx, "web.assistant.use."+string(use.Kind)),
						Detail: count(ctx, "web.assistant.use.count", use.Count), Total: &kernel.Total{Amount: use.Amount},
					})
				}
				return out
			},
		}),
		quiet(func(t *rx.Track) string {
			if n := now(t).Cost.Unknown; n > 0 {
				return count(ctx, "web.assistant.cost.unknown", n)
			}
			return ""
		}),
		h.Div(kit.Link(ctx, kit.LinkOpts{Label: kit.Msg("web.assistant.cost.settings"), Href: aiSettings})))
}
