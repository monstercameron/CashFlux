// SPDX-License-Identifier: MIT

package assistant

import (
	"context"
	"net/url"
	"strings"
	"time"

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
//
// Nothing calls assistant.API.RunDue yet. Until something does, the page says that helpers and the
// summary of findings do not run, and that a choice is kept: "helpers.later", "checks.tell.later" and
// "auto.none" in the copy, and costAnswer.
func (p *page) byItself(ctx context.Context) h.Node {
	return design.Load(ctx, design.LoadOpts[assistant.Automations]{Data: p.runs, Lines: 8, View: func(ctx context.Context, now rx.Getter[assistant.Automations]) h.Node {
		return h.IfElse(func(t *rx.Track) bool { return now(t).Digest != "" }, func(ctx context.Context) h.Node {
			return design.Beside(ctx, func(ctx context.Context) h.Node { return h.Fragment(p.senders(ctx, now), spent(ctx, now)) },
				func(ctx context.Context) h.Node { return h.Fragment(p.checks(ctx, now), p.digest(ctx, now)) })
		}, func(ctx context.Context) h.Node {
			return widgets.Skeleton(ctx, widgets.SkeletonOpts{Lines: 8})
		})
	}})
}

func (p *page) senders(ctx context.Context, now rx.Getter[assistant.Automations]) h.Node {
	return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.assistant.helpers"), Groups: func(t *rx.Track) []design.Group {
		v := now(t)
		out := design.Group{ID: "helpers", Title: i18n.T(ctx, "web.assistant.helpers"), Note: i18n.T(ctx, "web.assistant.helpers.later")}
		for _, helper := range v.Senders {
			out.Rows = append(out.Rows, p.helper(ctx, helper, v))
		}
		return []design.Group{out}
	}})
}

// helper is a sender with its switch. Switching one on shows first what it would send.
func (p *page) helper(ctx context.Context, helper assistant.Helper, v assistant.Automations) design.Row {
	kind := "web.assistant.helper." + string(helper.Kind)
	row := design.Row{ID: helper.ID, Title: i18n.T(ctx, kind, i18n.Str("name", helper.Name)), Detail: i18n.T(ctx, kind+".says")}
	on := helper.Often != assistant.Never
	// What was allowed for another service does not hold for this one, whatever the switch says.
	waits := on && helper.Moved
	switch {
	case waits:
		row.Note = i18n.T(ctx, "web.assistant.sends.moved", i18n.Str("service", v.Service.Name))
	case on:
		row.Note = i18n.T(ctx, "web.assistant.sends."+string(helper.Share), i18n.Str("service", v.Service.Name), i18n.Str("amount", costText(ctx, helper.AtMost)))
		row.Reading = i18n.T(ctx, "web.assistant.often."+string(helper.Often))
	}
	row.Note, row.Actions = lastRun(ctx, row.Note, helper.Last, v.Today)
	if len(row.Actions) > 0 {
		row.ActionLabels = []kit.Text{kit.Msg("web.assistant.sends.what.for", i18n.Str("helper", row.Title))}
	}
	if !v.CanEdit {
		return row
	}
	if waits {
		row.Actions = append([]widgets.Action{{ID: "allow", Label: kit.Msg("web.assistant.sends.check"), Variant: kit.Outline,
			OnClick: func() { p.goTo(sendKey, helper.ID) }}}, row.Actions...)
		row.ActionLabels = append([]kit.Text{kit.Msg("web.assistant.sends.check.for", i18n.Str("helper", row.Title))}, row.ActionLabels...)
	}
	row.Switch = &design.Switch{On: on, Label: row.Title, Set: func(want bool) {
		if want {
			p.goTo(sendKey, helper.ID)
			return
		}
		p.setHelper(helper.ID, assistant.Never, "web.assistant.sends.off")
	}}
	if on && !waits {
		row.Menu = helperMenu(helper)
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

// lastRun adds to a note when a helper ran, with the way to what it sent then.
func lastRun(ctx context.Context, note string, last *assistant.Run, today time.Time) (string, []widgets.Action) {
	if last == nil {
		return note, nil
	}
	note = strings.TrimSpace(note + " " + i18n.T(ctx, "web.assistant.sends.last", i18n.Str("moment", design.Moment(ctx, last.At, today))))
	if last.AnswerID == "" {
		return note, nil
	}
	return note, []widgets.Action{{ID: "sent", Label: kit.Msg("web.assistant.sends.what"), Variant: kit.Outline,
		Href: to("/assistant", design.OpenKey, last.ConversationID) + "&" + whyKey + "=" + url.QueryEscape(last.AnswerID)}}
}

// helperMenu has how often a helper runs and what it may see. One of a workflow runs when that does.
func helperMenu(helper assistant.Helper) []widgets.MenuEntry {
	see := widgets.MenuEntry{ID: sendKey, Label: kit.Msg("web.assistant.send.see")}
	if helper.Kind == assistant.HelperWorkflow {
		return []widgets.MenuEntry{see}
	}
	var out []widgets.MenuEntry
	for _, often := range []assistant.Often{assistant.Daily, assistant.Weekly, assistant.Monthly} {
		out = append(out, widgets.MenuEntry{ID: string(often), Label: kit.Msg("web.assistant.often." + string(often)), Radio: true, Checked: rx.Const(often == helper.Often)})
	}
	return append(out, widgets.MenuEntry{Separator: true}, see)
}

func (p *page) setHelper(id string, often assistant.Often, done string) {
	p.change(kit.Msg(done), func(ctx context.Context) (kernel.Receipt, error) { return p.area.SetHelper(ctx, id, often) }, nil)
}

// checks look at the data on the device, in groups by the page they are about.
func (p *page) checks(ctx context.Context, now rx.Getter[assistant.Automations]) h.Node {
	return design.Rows(ctx, design.RowsOpts{
		Label: kit.Msg("web.assistant.checks"), Title: kit.Msg("web.assistant.checks"),
		OnFold: p.fold,
		Groups: func(t *rx.Track) []design.Group {
			v := now(t)
			out := make([]design.Group, len(v.Checks))
			for i, group := range v.Checks {
				id := "checks-" + string(group.Owner)
				out[i] = design.Group{
					ID: id, Title: i18n.T(ctx, places[group.Owner].label), Folded: p.folded(t, id, true),
					Note: count(ctx, "web.assistant.checks.count", len(group.Checks), design.Count("on", group.On)),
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
	if canEdit {
		row.Switch = &design.Switch{On: check.On, Label: row.Title, Set: func(on bool) {
			p.change(kit.Msg("web.assistant.checks.saved"), func(ctx context.Context) (kernel.Receipt, error) { return p.area.SetCheck(ctx, check.Kind, on) }, nil)
		}}
	} else if !check.On {
		row.Reading = i18n.T(ctx, "web.assistant.off")
	}
	return row
}

// digest is how often new findings make a notification.
func (p *page) digest(ctx context.Context, now rx.Getter[assistant.Automations]) h.Node {
	value := rx.New(string(assistant.Never))
	rx.WatchSync(ctx, func(t *rx.Track) {
		if d := now(t).Digest; d != "" {
			value.Set(string(d))
		} else {
			value.Set(string(assistant.Never))
		}
	})
	var options []kit.Option
	for _, often := range []assistant.Often{assistant.Never, assistant.AtOnce, assistant.Daily, assistant.Weekly, assistant.Monthly} {
		options = append(options, kit.Option{Value: string(often), Label: kit.Msg("web.assistant.often." + string(often))})
	}
	return kit.Select(ctx, kit.SelectOpts{
		Common: kit.Common{ID: "digest", Description: kit.Msg("web.assistant.checks.tell.later")}, Label: kit.Msg("web.assistant.checks.tell"), Value: value, Options: options,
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
