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
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// The drawers of the section.
const (
	keyDrawer    = "key"
	webKeyDrawer = "webKey"
	limitDrawer  = "limit"
	textDrawer   = "text"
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
			if slices.Contains([]string{keyDrawer, webKeyDrawer, limitDrawer, textDrawer}, id) {
				return kit.Msg("web.settings.ai." + id)
			}
			return title(service)
		}, func(ctx context.Context, id string, close func()) h.Node {
			switch now := data.Peek(); {
			case id == keyDrawer:
				return p.keyForm(ctx, now, close)
			case id == webKeyDrawer:
				return p.webKeyForm(ctx, close)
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
		panel(ctx, kit.Text{}, func(ctx context.Context) h.Node { return p.modeChoice(ctx, now) }),
		h.If(func(t *rx.Track) bool { return now(t).Mode != settings.AIOff && len(now(t).Models) > 0 }, func(ctx context.Context) h.Node {
			return controls(ctx, kit.Text{}, p.pick("ai.model", func(t *rx.Track) string { return now(t).Model },
				func(_ context.Context, t *rx.Track) []kit.Option { return modelOptions(now(t)) }, ofDevice(p.area.SetModel)))
		}),
		design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.settings.ai.keys"), Title: kit.Msg("web.settings.ai.keys"), Rows: func(t *rx.Track) []design.Row {
			return []design.Row{
				p.keyRow(ctx, keyDrawer, now(t).KeyEnd, p.area.RemoveKey),
				p.keyRow(ctx, webKeyDrawer, now(t).WebKeyEnd, func(ctx context.Context) error { return p.area.SetWebKey(ctx, "") }),
			}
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

// modeChoice asks for a key first when there is none, instead of refusing the choice.
func (p *page) modeChoice(ctx context.Context, now rx.Getter[settings.Service]) h.Node {
	value, change := saved(ctx, p, func(t *rx.Track) string { return modeWord(now(t).Mode) },
		ofDevice(func(ctx context.Context, word string) error { return p.area.SetAIMode(ctx, modeOf(word)) }))
	return kit.RadioGroup(ctx, kit.RadioGroupOpts{
		Common: kit.Common{ID: "mode"}, Legend: kit.Msg("web.settings.ai.mode"), Name: "mode", Value: value,
		OnChange: func(word string) {
			if modeOf(word) == settings.AIKey && now(rx.Untracked()).KeyEnd == "" {
				value.Set(modeWord(now(rx.Untracked()).Mode))
				p.open(keyDrawer)()
				return
			}
			change(word)
		},
		OptionsFn: func(t *rx.Track) []kit.Option {
			out := options("web.settings.ai.mode.", "off", "key", "server")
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

// keyRow never shows a key, only how it ends.
func (p *page) keyRow(ctx context.Context, drawer, end string, forget func(context.Context) error) design.Row {
	row := design.Row{ID: drawer, Title: i18n.T(ctx, "web.settings.ai."+drawer), Detail: i18n.T(ctx, "web.settings.ai.key.none")}
	if end == "" {
		row.Actions = []widgets.Action{button(drawer+"-add", "web.settings.ai.key.add", p.open(drawer))}
		return row
	}
	row.Detail = i18n.T(ctx, "web.settings.ai.key.saved", i18n.Str("end", end))
	row.Actions = []widgets.Action{
		button(drawer+"-change", "web.settings.change", p.open(drawer)),
		button(drawer+"-remove", "web.settings.ai.key.remove", func() { p.act(kit.Msg("web.settings.ai.key.removed"), forget, nil) }),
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

func (p *page) keyForm(ctx context.Context, now settings.Service, close func()) h.Node {
	return ask(ctx, p, question[settings.KeyDraft]{
		text: []kit.Text{kit.Msg("web.settings.ai.key.text")}, initial: settings.KeyDraft{Address: now.Address},
		save: kit.Msg("web.settings.ai.key.test"), done: kit.Msg("web.settings.ai.key.works"), do: p.area.SetKey, close: close,
		fields: func(model *validate.TypedForm[settings.KeyDraft]) []widgets.FormField[settings.KeyDraft] {
			return []widgets.FormField[settings.KeyDraft]{
				secretInput(model, "key", "web.settings.ai.key", "", "off",
					func(d settings.KeyDraft) string { return d.Key }, func(d *settings.KeyDraft, v string) { d.Key = v }),
				design.TextInput(model, widgets.Field{Name: "address", Label: kit.Msg("web.settings.ai.address"), Help: kit.Msg("web.settings.ai.address.help")},
					func(d settings.KeyDraft) string { return d.Address }, func(d *settings.KeyDraft, v string) { d.Address = v }),
			}
		},
	})
}

type webKeyDraft struct{ Key string }

func (p *page) webKeyForm(ctx context.Context, close func()) h.Node {
	return ask(ctx, p, question[webKeyDraft]{
		text: []kit.Text{kit.Msg("web.settings.ai.webKey.text")}, save: kit.Msg("web.settings.ai.key.save"), done: kit.Msg("web.settings.ai.key.done"), close: close,
		do: func(ctx context.Context, draft webKeyDraft) error { return p.area.SetWebKey(ctx, draft.Key) },
		fields: func(model *validate.TypedForm[webKeyDraft]) []widgets.FormField[webKeyDraft] {
			return []widgets.FormField[webKeyDraft]{secretInput(model, "key", "web.settings.ai.webKey", "", "off",
				func(d webKeyDraft) string { return d.Key }, func(d *webKeyDraft, v string) { d.Key = v })}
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
