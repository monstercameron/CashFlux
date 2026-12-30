// SPDX-License-Identifier: MIT

package settings

import (
	"context"
	"slices"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

func (p *page) serviceChoices(ctx context.Context, now rx.Getter[settings.Service]) h.Node {
	return h.Fragment(
		controls(ctx, kit.Fn(func(t *rx.Track) string { return nameOf(ctx, now(t).Address) }),
			p.answers(ctx, now), p.relay(now), p.model(now)),
		controls(ctx, kit.Msg("web.settings.ai.jev.title"), p.jev(ctx, now)),
		design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.settings.ai.keys"), Title: kit.Msg("web.settings.ai.keys"), Rows: func(t *rx.Track) []design.Row {
			seen := now(t)
			rows := p.keyRows(ctx, seen)
			rows = append(rows, p.jevRow(ctx, seen))
			if namesModel(seen) {
				rows = append(rows, p.modelRow(ctx, seen))
			}
			return rows
		}}),
		design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.settings.ai.shared"), Title: kit.Msg("web.settings.ai.shared"), Rows: func(t *rx.Track) []design.Row {
			return sharedRows(ctx, now(t))
		}}),
		panel(ctx, kit.Msg("web.settings.ai.sent"), func(ctx context.Context) h.Node { return kit.Msg("web.settings.ai.sent.text").Node(ctx) },
			func(ctx context.Context) h.Node {
				return kit.Link(ctx, kit.LinkOpts{Label: kit.Msg("web.settings.ai.sent.link"), Href: "/about"})
			}),
	)
}

// answers is the switch for the AI service.
func (p *page) answers(ctx context.Context, now rx.Getter[settings.Service]) control {
	return p.starts("ai.on", keyStart, kit.Fn(func(t *rx.Track) string {
		if seen := now(t); seen.Mode != settings.AIKey && hasKey(seen) {
			return i18n.T(ctx, "web.settings.ai.on.sends", i18n.Str("address", placeOf(ctx, seen.Address)))
		}
		return i18n.T(ctx, "web.settings.ai.on.help")
	}), func(t *rx.Track) bool { return now(t).Mode == settings.AIKey }, func(t *rx.Track) bool { return hasKey(now(t)) },
		func(ctx context.Context, on bool) error {
			if !on {
				return p.area.SetAIMode(ctx, settings.AIOff)
			}
			return p.area.SetAIMode(ctx, settings.AIKey)
		})
}

// relay is the switch between asking OpenAI from this browser and through the app's own server.
func (p *page) relay(now rx.Getter[settings.Service]) control {
	out := p.flag("ai.relay", func(t *rx.Track) bool { return now(t).Relay }, ofDevice(p.area.SetRelay))
	out.help = kit.Msg("web.settings.ai.relay.help")
	out.when = func(t *rx.Track) bool { return now(t).Address == "" }
	return out
}

func (p *page) model(now rx.Getter[settings.Service]) control {
	out := p.pick("ai.model", func(t *rx.Track) string { return now(t).Model },
		func(_ context.Context, t *rx.Track) []kit.Option { return modelOptions(now(t)) }, ofDevice(p.area.SetModel))
	out.help = kit.Msg("web.settings.ai.model.help")
	out.when = func(t *rx.Track) bool { return !namesModel(now(t)) }
	return out
}

// jev is the switch for the service that suggests categories.
func (p *page) jev(ctx context.Context, now rx.Getter[settings.Service]) control {
	return p.starts("ai.jev", jevStart, kit.Fn(func(t *rx.Track) string {
		if seen := now(t).Jev; !seen.On && hasJevKey(seen) {
			return i18n.T(ctx, "web.settings.ai.jev.help") + " " + i18n.T(ctx, "web.settings.ai.jev.sends")
		}
		return i18n.T(ctx, "web.settings.ai.jev.help")
	}), func(t *rx.Track) bool { return now(t).Jev.On }, func(t *rx.Track) bool { return hasJevKey(now(t).Jev) }, p.area.SetJev)
}

// starts is a switch that needs a key. Without one it opens the form for the key, which turns it on.
func (p *page) starts(key, form string, help kit.Text, now, ready rx.Getter[bool], save func(context.Context, bool) error) control {
	out := p.flag(key, now, ofDevice(save))
	out.help = help
	out.draw = func(ctx context.Context, common kit.Common) h.Node {
		value, change := saved(ctx, p, now, ofDevice(save))
		return kit.Switch(ctx, kit.SwitchOpts{Common: common, On: value, OnChange: func(on bool) {
			if on && !ready(rx.Untracked()) {
				value.Set(false)
				p.open(form)()
				return
			}
			change(on)
		}})
	}
	return out
}

// hasKey reports whether there is a key. A short one does not say how it ends.
func hasKey(now settings.Service) bool {
	return now.KeyEnd != "" || now.Untested || now.Mode == settings.AIKey
}

func hasJevKey(now settings.Jev) bool { return now.KeyEnd != "" || now.Untested || now.On }

// namesModel reports whether the model has to be typed, because an own service did not say which it has.
func namesModel(now settings.Service) bool { return now.Address != "" && len(now.Models) == 0 }

// nameOf is what a service is called: OpenAI, or the address of an own one.
func nameOf(ctx context.Context, address string) string {
	if address = strings.TrimSpace(address); address != "" {
		return address
	}
	return i18n.T(ctx, "web.settings.ai.openai")
}

// placeOf names where a key goes: the address of an own service, or OpenAI.
func placeOf(ctx context.Context, address string) string {
	if address = strings.TrimSpace(address); address != "" {
		return address
	}
	return i18n.T(ctx, "web.settings.ai.address.openai")
}

func modelOptions(now settings.Service) []kit.Option {
	models := now.Models
	if !slices.Contains(models, now.Model) {
		models = append([]string{now.Model}, models...)
	}
	out := make([]kit.Option, len(models))
	for i, model := range models {
		out[i] = kit.Option{Value: model, Label: kit.Lit(model)}
		if model == "" {
			out[i].Label = kit.Msg("web.settings.ai.model.standard")
		}
	}
	return out
}

// keyWords says how a key is saved, and never shows it.
func keyWords(ctx context.Context, row *design.Row, end string, untested bool) {
	row.Detail = i18n.T(ctx, "web.settings.ai.key.short")
	if end != "" {
		row.Detail = i18n.T(ctx, "web.settings.ai.key.saved", i18n.Str("end", end))
	}
	if untested {
		row.Note = i18n.T(ctx, "web.settings.ai.key.untested")
	}
}

// keyRows lists the key and, when this device can keep it, the choice to remember it across sessions.
func (p *page) keyRows(ctx context.Context, now settings.Service) []design.Row {
	rows := []design.Row{p.keyRow(ctx, now)}
	if !hasKey(now) || now.Forgets {
		return rows
	}
	detail := i18n.T(ctx, "web.settings.ai.key.remember.off")
	if now.Remembered {
		detail = i18n.T(ctx, "web.settings.ai.key.remember.on")
	}
	label := i18n.T(ctx, "web.settings.ai.key.remember")
	rows = append(rows, design.Row{
		ID:     "key-remember",
		Title:  label,
		Detail: detail,
		Switch: &design.Switch{
			On:    now.Remembered,
			Label: label,
			Set: func(on bool) {
				done := kit.Msg("web.settings.ai.key.remember.forgotten")
				if on {
					done = kit.Msg("web.settings.ai.key.remember.kept")
				}
				p.act(done, func(ctx context.Context) error { return p.area.RememberKey(ctx, on) }, nil)
			},
		},
	})
	return rows
}

func (p *page) keyRow(ctx context.Context, now settings.Service) design.Row {
	row := design.Row{ID: keyDrawer, Title: i18n.T(ctx, "web.settings.ai.key"), Detail: i18n.T(ctx, "web.settings.ai.key.none")}
	if !hasKey(now) {
		row.Actions = []widgets.Action{button("key-add", "web.settings.ai.key.add", p.open(keyDrawer))}
		row.ActionLabels = []kit.Text{actionOf(ctx, row.Actions[0].Label, row.Title)}
		return row
	}
	keyWords(ctx, &row, now.KeyEnd, now.Untested)
	row.Actions = []widgets.Action{
		button("key-change", "web.settings.change", p.open(keyDrawer)),
		button("key-remove", "web.settings.ai.key.remove", func() { p.act(kit.Msg("web.settings.ai.key.removed"), p.area.RemoveKey, nil) }),
	}
	row.ActionLabels = []kit.Text{
		actionOf(ctx, row.Actions[0].Label, row.Title),
		actionOf(ctx, row.Actions[1].Label, row.Title),
	}
	return row
}

func (p *page) jevRow(ctx context.Context, now settings.Service) design.Row {
	row := design.Row{ID: jevDrawer, Title: i18n.T(ctx, "web.settings.ai.jevKey"), Detail: i18n.T(ctx, "web.settings.ai.key.none")}
	if !hasJevKey(now.Jev) {
		row.Actions = []widgets.Action{button("jev-add", "web.settings.ai.key.add", p.open(jevDrawer))}
		row.ActionLabels = []kit.Text{actionOf(ctx, row.Actions[0].Label, row.Title)}
		return row
	}
	keyWords(ctx, &row, now.Jev.KeyEnd, now.Jev.Untested)
	row.Actions = []widgets.Action{
		button("jev-change", "web.settings.change", p.open(jevDrawer)),
		button("jev-remove", "web.settings.ai.key.remove", func() { p.act(kit.Msg("web.settings.ai.key.removed"), p.area.RemoveJevKey, nil) }),
	}
	row.ActionLabels = []kit.Text{
		actionOf(ctx, row.Actions[0].Label, row.Title),
		actionOf(ctx, row.Actions[1].Label, row.Title),
	}
	return row
}

func (p *page) modelRow(ctx context.Context, now settings.Service) design.Row {
	row := design.Row{ID: modelDrawer, Title: i18n.T(ctx, "web.settings.ai.model"), Detail: now.Model}
	if now.Model == "" {
		row.Detail = i18n.T(ctx, "web.settings.ai.model.none")
	}
	row.Actions = []widgets.Action{button("model-change", "web.settings.change", p.open(modelDrawer))}
	row.ActionLabels = []kit.Text{actionOf(ctx, row.Actions[0].Label, row.Title)}
	return row
}

func sharedRows(ctx context.Context, now settings.Service) []design.Row {
	limit := design.Row{ID: limitDrawer, Title: i18n.T(ctx, "web.settings.ai.limit"), Reading: i18n.T(ctx, "web.settings.ai.limit.none")}
	spent := i18n.Str("spent", design.AmountText(now.Spent))
	limit.Detail = i18n.T(ctx, "web.settings.ai.spent", spent)
	if now.SpentUnknown > 0 {
		limit.Detail = i18n.T(ctx, "web.settings.ai.spentUnknown", spent, design.Count("count", now.SpentUnknown))
	}
	if now.Limit != nil {
		limit.Reading = design.AmountText(*now.Limit)
	}
	textDetail := counted(ctx, "ai.facts.count", len(now.Text.Facts))
	if strings.TrimSpace(now.Text.Instructions) != "" {
		if len(now.Text.Facts) == 0 {
			textDetail = i18n.T(ctx, "web.settings.ai.instructions.set")
		} else {
			textDetail = i18n.T(ctx, "web.settings.ai.text.both", i18n.Str("facts", textDetail))
		}
	}
	text := design.Row{ID: textDrawer, Title: i18n.T(ctx, "web.settings.ai.text"), Detail: textDetail}
	if now.CanEdit {
		limit.Href, text.Href = "?"+design.OpenKey+"="+limitDrawer, "?"+design.OpenKey+"="+textDrawer
	}
	return []design.Row{limit, text}
}

// keyForm only saves the key while AI is off and stays off. Otherwise the service is asked first, and the
// form says which one before the button works.
func (p *page) keyForm(ctx context.Context, now settings.Service, starts bool, close func()) h.Node {
	text, save, done, do := "web.settings.ai.key.off", "web.settings.ai.key.save", "web.settings.ai.key.done", p.area.SetKey
	var says func(context.Context, settings.KeyDraft) ([]design.Sentence, error)
	var slow kit.Text
	if starts || now.Mode != settings.AIOff {
		text, save, done = "web.settings.ai.key.text", "web.settings.ai.key.test", "web.settings.ai.key.works"
		slow = kit.Msg("web.editor.slow.ai")
		says = func(_ context.Context, draft settings.KeyDraft) ([]design.Sentence, error) {
			return []design.Sentence{design.Say("web.settings.ai.key.sends", design.Word("address", placeOf(ctx, draft.Address)))}, nil
		}
	}
	if starts {
		save, done = "web.settings.ai.key.start", "web.settings.ai.key.started"
		do = func(ctx context.Context, draft settings.KeyDraft) error {
			if err := p.area.SetKey(ctx, draft); err != nil {
				return err
			}
			return p.area.SetAIMode(ctx, settings.AIKey)
		}
	}
	remember := rx.New(false)
	texts := keyTexts(text, now)
	if !now.Forgets {
		texts[1] = kit.Fn(func(t *rx.Track) string {
			if remember.Get(t) {
				return i18n.T(ctx, "web.settings.ai.key.kept")
			}
			return i18n.T(ctx, "web.settings.ai.key.gone")
		})
	}
	return ask(ctx, p, question[settings.KeyDraft]{
		text: texts, initial: settings.KeyDraft{Address: now.Address},
		save: kit.Msg(save), done: kit.Msg(done), do: do, slow: slow, says: says, close: close,
		fields: func(model *validate.TypedForm[settings.KeyDraft]) []widgets.FormField[settings.KeyDraft] {
			fields := []widgets.FormField[settings.KeyDraft]{
				secretInput(model, "key", "web.settings.ai.key", "", "off",
					func(d settings.KeyDraft) string { return d.Key }, func(d *settings.KeyDraft, v string) { d.Key = v }),
				design.TextInput(model, widgets.Field{Name: "address", Label: kit.Msg("web.settings.ai.address"), Help: kit.Msg("web.settings.ai.address.help")},
					func(d settings.KeyDraft) string { return d.Address }, func(d *settings.KeyDraft, v string) { d.Address = v }),
			}
			if !now.Forgets {
				fields = append(fields, design.SwitchInput(model, widgets.Field{
					Name: "remember", Label: kit.Msg("web.settings.ai.key.remember"),
					Help: kit.Fn(func(t *rx.Track) string {
						if remember.Get(t) {
							return i18n.T(ctx, "web.settings.ai.key.remember.on")
						}
						return i18n.T(ctx, "web.settings.ai.key.remember.help")
					}),
				}, func(d settings.KeyDraft) bool { return d.Remember }, func(d *settings.KeyDraft, v bool) {
					d.Remember = v
					remember.Set(v)
				}))
			}
			return fields
		},
	})
}

// keyTexts are what a form for a key says first, and whether the key is forgotten.
func keyTexts(text string, now settings.Service) []kit.Text {
	gone := "web.settings.ai.key.gone"
	if now.Forgets {
		gone = "web.settings.ai.key.forgets"
	}
	return []kit.Text{kit.Msg(text), kit.Msg(gone)}
}

type oneText struct{ Value string }

// jevForm is keyForm for Jev, which has only one address.
func (p *page) jevForm(ctx context.Context, now settings.Service, starts bool, close func()) h.Node {
	text, save, done := "web.settings.ai.jevKey.off", "web.settings.ai.key.save", "web.settings.ai.key.done"
	var slow kit.Text
	if now.Jev.On || starts {
		slow = kit.Msg("web.editor.slow.ai")
	}
	if now.Jev.On {
		text, save, done = "web.settings.ai.jevKey.text", "web.settings.ai.key.test", "web.settings.ai.key.works"
	}
	do := func(ctx context.Context, draft oneText) error { return p.area.SetJevKey(ctx, draft.Value) }
	if starts {
		text, save, done = "web.settings.ai.jevKey.text", "web.settings.ai.key.start", "web.settings.ai.jevKey.started"
		do = func(ctx context.Context, draft oneText) error {
			if err := p.area.SetJevKey(ctx, draft.Value); err != nil {
				return err
			}
			return p.area.SetJev(ctx, true)
		}
	}
	return ask(ctx, p, question[oneText]{
		text: keyTexts(text, now), save: kit.Msg(save), done: kit.Msg(done), slow: slow, do: do, close: close,
		fields: func(model *validate.TypedForm[oneText]) []widgets.FormField[oneText] {
			return []widgets.FormField[oneText]{secretInput(model, "key", "web.settings.ai.jevKey", "web.settings.ai.jevKey.help", "off",
				func(d oneText) string { return d.Value }, func(d *oneText, v string) { d.Value = v })}
		},
	})
}

// modelForm names the model of an own service.
func (p *page) modelForm(ctx context.Context, now settings.Service, close func()) h.Node {
	return design.Editor(ctx, design.EditorOpts[oneText]{
		Initial: oneText{now.Model}, Stored: true, Close: close, SaveLabel: kit.Msg("web.settings.ai.model.save"),
		Save: func(ctx context.Context, draft oneText) (kernel.Receipt, error) {
			return onDevice(p, kit.Msg("web.settings.saved"), p.area.SetModel)(ctx, draft.Value)
		},
		Fields: func(model *validate.TypedForm[oneText]) []widgets.FormField[oneText] {
			return []widgets.FormField[oneText]{design.TextInput(model,
				widgets.Field{Name: "model", Label: kit.Msg("web.settings.ai.model"), Help: kit.Msg("web.settings.ai.model.own")},
				func(d oneText) string { return d.Value }, func(d *oneText, v string) { d.Value = v })}
		},
	})
}
