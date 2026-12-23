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

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// The drawers of the section.
const (
	keyDrawer   = "key"
	limitDrawer = "limit"
	textDrawer  = "text"
	webDrawer   = "webKey"
)

// aiModes are the modes and the words for them, which also stand for them in the choice.
var aiModes = []struct {
	mode settings.AIMode
	word string
}{{settings.AIOff, "off"}, {settings.AIKey, "key"}, {settings.AIServer, "server"}}

func modeWord(mode settings.AIMode) string {
	for _, known := range aiModes {
		if known.mode == mode {
			return known.word
		}
	}
	return "off"
}

func modeOf(word string) settings.AIMode {
	for _, known := range aiModes {
		if known.word == word {
			return known.mode
		}
	}
	return settings.AIOff
}

func (p *page) service(ctx context.Context) h.Node {
	data := design.Read(ctx, p.area.Service)
	return h.Fragment(
		design.Load(ctx, design.LoadOpts[settings.Service]{Data: data, Lines: 6, View: p.serviceParts}),
		p.drawer(ctx, data.Ready, func(id string) kit.Text {
			if slices.Contains([]string{keyDrawer, limitDrawer, textDrawer, webDrawer}, id) {
				return kit.Msg("web.settings.ai." + id)
			}
			return title(service)
		}, func(ctx context.Context, id string, close func()) h.Node {
			switch now := data.Peek(); {
			case id == webDrawer && now.OldWebKey:
				return p.oldWebKey(ctx, close)
			case !now.CanReach:
				return design.Gone(ctx, close)
			case id == keyDrawer:
				return p.keyForm(ctx, now, close)
			case id == limitDrawer && now.CanEdit:
				return p.limitForm(ctx, now, close)
			case id == textDrawer && now.CanEdit:
				return p.textForm(ctx, now, close)
			}
			return design.Gone(ctx, close)
		}),
	)
}

func (p *page) serviceParts(ctx context.Context, now rx.Getter[settings.Service]) h.Node {
	return h.Fragment(
		h.IfElse(func(t *rx.Track) bool { return now(t).CanReach }, func(ctx context.Context) h.Node { return p.serviceChoices(ctx, now) },
			func(ctx context.Context) h.Node { return h.P(ds.Prose, kit.Msg("web.settings.ai.notYet").Node(ctx)) }),
		h.If(func(t *rx.Track) bool { return now(t).OldWebKey }, func(ctx context.Context) h.Node {
			return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.settings.ai.webKey"), Rows: always([]design.Row{{
				ID: webDrawer, Title: i18n.T(ctx, "web.settings.ai.webKey"), Detail: i18n.T(ctx, "web.settings.ai.webKey.unused"),
				Actions: []widgets.Action{button("web-key-remove", "web.settings.ai.webKey.remove", p.open(webDrawer))},
			}})})
		}),
	)
}

// oldWebKey deletes the key for searching the web that an earlier version kept. Nothing uses it any
// more, and it is never deleted without asking.
func (p *page) oldWebKey(ctx context.Context, close func()) h.Node {
	stuck := rx.New(false)
	return design.Record(ctx, design.RecordOpts{
		Answer: func(t *rx.Track) []design.Sentence {
			if stuck.Get(t) {
				return []design.Sentence{design.Say("web.settings.ai.webKey.damaged")}
			}
			return []design.Sentence{design.Say("web.settings.ai.webKey.text")}
		},
		Close: close,
		Main: &widgets.Action{ID: "web-key", Label: kit.Msg("web.settings.ai.webKey.do"), Busy: p.run.IsBusy, OnClick: func() {
			damaged := false
			p.act(kit.Text{}, func(ctx context.Context) error {
				err := p.area.RemoveOldWebKey(ctx)
				if damaged = refusedWith(err, settings.ProblemDamaged); damaged {
					return nil
				}
				return err
			}, func() {
				if stuck.Set(damaged); !damaged {
					close()
					p.say(kit.Msg("web.settings.ai.webKey.gone"), kit.Text{}, nil)
				}
			})
		}},
	})
}

func (p *page) serviceChoices(ctx context.Context, now rx.Getter[settings.Service]) h.Node {
	return h.Fragment(
		panel(ctx, kit.Text{}, func(ctx context.Context) h.Node { return p.modeChoice(ctx, now) }),
		h.If(func(t *rx.Track) bool { return now(t).Mode != settings.AIOff && len(now(t).Models) > 0 }, func(ctx context.Context) h.Node {
			return controls(ctx, kit.Text{}, p.pick("ai.model", func(t *rx.Track) string { return now(t).Model },
				func(_ context.Context, t *rx.Track) []kit.Option { return modelOptions(now(t)) }, ofDevice(p.area.SetModel)))
		}),
		design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.settings.ai.keys"), Title: kit.Msg("web.settings.ai.keys"), Rows: func(t *rx.Track) []design.Row {
			return p.keyRows(ctx, now(t))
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

// hasKey reports whether there is a key. A short one does not say how it ends.
func hasKey(now settings.Service) bool {
	return now.KeyEnd != "" || now.Untested || now.Mode == settings.AIKey
}

// placeOf names where a key goes: the address of an own service, or OpenAI.
func placeOf(ctx context.Context, address string) string {
	if address = strings.TrimSpace(address); address != "" {
		return address
	}
	return i18n.T(ctx, "web.settings.ai.address.openai")
}

// modeChoice asks for a key first when there is none, instead of refusing the choice. Turning AI on
// tests the key, so the choice says beforehand where it goes.
func (p *page) modeChoice(ctx context.Context, now rx.Getter[settings.Service]) h.Node {
	value, change := saved(ctx, p, func(t *rx.Track) string { return modeWord(now(t).Mode) },
		ofDevice(func(ctx context.Context, word string) error { return p.area.SetAIMode(ctx, modeOf(word)) }))
	return kit.RadioGroup(ctx, kit.RadioGroupOpts{
		Common: kit.Common{ID: "mode"}, Legend: kit.Msg("web.settings.ai.mode"), Name: "mode", Value: value,
		OnChange: func(word string) {
			if modeOf(word) == settings.AIKey && !hasKey(now(rx.Untracked())) {
				value.Set(modeWord(now(rx.Untracked()).Mode))
				p.open(keyDrawer)()
				return
			}
			change(word)
		},
		OptionsFn: func(t *rx.Track) []kit.Option {
			out := options("web.settings.ai.mode.", "off", "key", "server")
			if seen := now(t); seen.Mode != settings.AIKey && hasKey(seen) {
				out[1].Description = kit.Lit(i18n.T(ctx, "web.settings.ai.mode.key.sends", i18n.Str("address", placeOf(ctx, seen.Address))))
			}
			if !now(t).ServerReady {
				out[2].Disabled, out[2].Description = true, kit.Msg("web.settings.ai.mode.server.why")
			}
			return out
		},
	})
}

func modelOptions(now settings.Service) []kit.Option {
	models := now.Models
	if now.Model != "" && !slices.Contains(models, now.Model) {
		models = append([]string{now.Model}, models...)
	}
	out := make([]kit.Option, len(models))
	for i, model := range models {
		out[i] = kit.Option{Value: model, Label: kit.Lit(model)}
	}
	return out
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

// keyRow never shows a key, only how it ends.
func (p *page) keyRow(ctx context.Context, now settings.Service) design.Row {
	row := design.Row{ID: keyDrawer, Title: i18n.T(ctx, "web.settings.ai.key"), Detail: i18n.T(ctx, "web.settings.ai.key.none")}
	if !hasKey(now) {
		row.Actions = []widgets.Action{button("key-add", "web.settings.ai.key.add", p.open(keyDrawer))}
		return row
	}
	row.Detail = i18n.T(ctx, "web.settings.ai.key.short")
	if now.KeyEnd != "" {
		row.Detail = i18n.T(ctx, "web.settings.ai.key.saved", i18n.Str("end", now.KeyEnd))
	}
	if now.Untested {
		row.Note = i18n.T(ctx, "web.settings.ai.key.untested")
	}
	row.Actions = []widgets.Action{
		button("key-change", "web.settings.change", p.open(keyDrawer)),
		button("key-remove", "web.settings.ai.key.remove", func() { p.act(kit.Msg("web.settings.ai.key.removed"), p.area.RemoveKey, nil) }),
	}
	return row
}

func sharedRows(ctx context.Context, now settings.Service) []design.Row {
	limit := design.Row{ID: limitDrawer, Title: i18n.T(ctx, "web.settings.ai.limit"), Reading: i18n.T(ctx, "web.settings.ai.limit.none")}
	spent := i18n.Str("spent", design.AmountText(now.Spent))
	limit.Detail = i18n.T(ctx, "web.settings.ai.spent", spent)
	if now.Limit != nil {
		limit.Reading = design.AmountText(*now.Limit)
	}
	text := design.Row{ID: textDrawer, Title: i18n.T(ctx, "web.settings.ai.text"), Detail: counted(ctx, "ai.facts.count", len(now.Text.Facts))}
	if now.CanEdit {
		limit.Href, text.Href = "?"+design.OpenKey+"="+limitDrawer, "?"+design.OpenKey+"="+textDrawer
	}
	return []design.Row{limit, text}
}

// keyForm only saves the key while AI is off. While it is on the service is asked first, and the form
// says which one before the button works.
func (p *page) keyForm(ctx context.Context, now settings.Service, close func()) h.Node {
	text, save, done := "web.settings.ai.key.off", "web.settings.ai.key.save", "web.settings.ai.key.done"
	var says func(context.Context, settings.KeyDraft) ([]design.Sentence, error)
	if now.Mode != settings.AIOff {
		text, save, done = "web.settings.ai.key.text", "web.settings.ai.key.test", "web.settings.ai.key.works"
		says = func(_ context.Context, draft settings.KeyDraft) ([]design.Sentence, error) {
			return []design.Sentence{design.Say("web.settings.ai.key.sends", design.Word("address", placeOf(ctx, draft.Address)))}, nil
		}
	}
	gone := "web.settings.ai.key.gone"
	if now.Forgets {
		gone = "web.settings.ai.key.forgets"
	}
	before := []kit.Text{kit.Msg(text), kit.Msg(gone)}
	return ask(ctx, p, question[settings.KeyDraft]{
		text: before, initial: settings.KeyDraft{Address: now.Address},
		save: kit.Msg(save), done: kit.Msg(done), do: p.area.SetKey, says: says, close: close,
		fields: func(model *validate.TypedForm[settings.KeyDraft]) []widgets.FormField[settings.KeyDraft] {
			fields := []widgets.FormField[settings.KeyDraft]{
				secretInput(model, "key", "web.settings.ai.key", "", "off",
					func(d settings.KeyDraft) string { return d.Key }, func(d *settings.KeyDraft, v string) { d.Key = v }),
				design.TextInput(model, widgets.Field{Name: "address", Label: kit.Msg("web.settings.ai.address"), Help: kit.Msg("web.settings.ai.address.help")},
					func(d settings.KeyDraft) string { return d.Address }, func(d *settings.KeyDraft, v string) { d.Address = v }),
			}
			if !now.Forgets {
				fields = append(fields, design.SwitchInput(model, widgets.Field{
					Name: "remember", Label: kit.Msg("web.settings.ai.key.remember"), Help: kit.Msg("web.settings.ai.key.remember.help"),
				}, func(d settings.KeyDraft) bool { return d.Remember }, func(d *settings.KeyDraft, v bool) { d.Remember = v }))
			}
			return fields
		},
	})
}

type limitDraft struct{ Limit *money.Money }

func (p *page) limitForm(ctx context.Context, now settings.Service, close func()) h.Node {
	return design.Editor(ctx, design.EditorOpts[limitDraft]{
		Initial: limitDraft{now.Limit}, Close: close, SaveLabel: kit.Msg("web.settings.ai.limit.save"), Saved: kit.Msg("web.settings.ai.limit.saved"),
		Save: func(ctx context.Context, draft limitDraft) (kernel.Receipt, error) {
			return p.then(p.area.SetAILimit(ctx, draft.Limit))
		},
		Fields: func(model *validate.TypedForm[limitDraft]) []widgets.FormField[limitDraft] {
			return []widgets.FormField[limitDraft]{design.AmountInput(model,
				widgets.Field{Name: "limit", Label: kit.Msg("web.settings.ai.limit"), Help: kit.Msg("web.settings.ai.limit.help")},
				func(d limitDraft) *money.Money { return d.Limit }, func(d *limitDraft, v *money.Money) { d.Limit = v },
				func(limitDraft) string { return "USD" })}
		},
	})
}

func (p *page) textForm(ctx context.Context, now settings.Service, close func()) h.Node {
	return design.Editor(ctx, design.EditorOpts[settings.AIText]{
		Initial: now.Text, Close: close, SaveLabel: kit.Msg("web.settings.ai.text.save"), Saved: kit.Msg("web.settings.ai.text.saved"),
		Save: func(ctx context.Context, text settings.AIText) (kernel.Receipt, error) {
			return p.then(p.area.SetAIText(ctx, text))
		},
		Fields: func(model *validate.TypedForm[settings.AIText]) []widgets.FormField[settings.AIText] {
			return []widgets.FormField[settings.AIText]{
				design.TextInput(model, widgets.Field{Name: "instructions", Kind: widgets.FieldTextarea, Label: kit.Msg("web.settings.ai.instructions"), Help: kit.Msg("web.settings.ai.instructions.help")},
					func(d settings.AIText) string { return d.Instructions }, func(d *settings.AIText, v string) { d.Instructions = v }),
				design.TextInput(model, widgets.Field{Name: "facts", Kind: widgets.FieldTextarea, Label: kit.Msg("web.settings.ai.facts"), Help: kit.Msg("web.settings.ai.facts.help")},
					func(d settings.AIText) string { return strings.Join(d.Facts, "\n") }, func(d *settings.AIText, v string) { d.Facts = lines(v) }),
			}
		},
	})
}

// lines reads a field with one entry on each line.
func lines(text string) []string {
	if text == "" {
		return nil
	}
	return strings.Split(text, "\n")
}
