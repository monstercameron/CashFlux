// SPDX-License-Identifier: MIT

package settings

import (
	"context"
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

// The drawers of the section. Those that start are the ones that turn something on, too.
const (
	keyDrawer    = "key"
	keyStart     = "keyStart"
	jevDrawer    = "jevKey"
	jevStart     = "jevStart"
	modelDrawer  = "ownModel"
	limitDrawer  = "limit"
	textDrawer   = "text"
	webDrawer    = "webKey"
	aiDrawerName = "web.settings.ai."
)

// aiDrawers are the messages with the names of the drawers.
var aiDrawers = map[string]string{
	keyDrawer: "key", keyStart: "key", jevDrawer: "jevKey", jevStart: "jevKey", modelDrawer: "model",
	limitDrawer: "limit", textDrawer: "text", webDrawer: "webKey",
}

func (p *page) service(ctx context.Context) h.Node {
	data := design.Read(ctx, p.area.Service)
	return h.Fragment(
		p.belowTitle(func(ctx context.Context) h.Node {
			return design.Load(ctx, design.LoadOpts[settings.Service]{Data: data, Lines: 6, View: p.serviceParts})
		}),
		drawerOf(ctx, p, data, func(id string) kit.Text {
			if name := aiDrawers[id]; name != "" {
				return kit.Msg(aiDrawerName + name)
			}
			return title(service)
		}, nil, func(ctx context.Context, now settings.Service, id string, close func()) h.Node {
			switch {
			case id == webDrawer && now.OldWebKey:
				if !now.CanEdit {
					return viewOnlyDrawer(ctx, close)
				}
				return p.oldWebKey(ctx, close)
			case !now.CanReach:
				return design.Gone(ctx, close)
			case id == keyDrawer || id == keyStart:
				return p.keyForm(ctx, now, id == keyStart, close)
			case id == jevDrawer || id == jevStart:
				return p.jevForm(ctx, now, id == jevStart, close)
			case id == modelDrawer && now.Address != "":
				return p.modelForm(ctx, now, close)
			case id == limitDrawer:
				if !now.CanEdit {
					return viewOnlyDrawer(ctx, close)
				}
				return p.limitForm(ctx, now, close)
			case id == textDrawer:
				if !now.CanEdit {
					return viewOnlyDrawer(ctx, close)
				}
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
			return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.settings.ai.webKey"), Rows: func(t *rx.Track) []design.Row {
				row := design.Row{ID: webDrawer, Title: i18n.T(ctx, "web.settings.ai.webKey"), Detail: i18n.T(ctx, "web.settings.ai.webKey.unused")}
				if now(t).CanEdit {
					row.Actions = []widgets.Action{button("web-key-remove", "web.settings.ai.webKey.remove", p.open(webDrawer))}
				}
				return []design.Row{row}
			}})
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

type limitDraft struct{ Limit *money.Money }

func (p *page) limitForm(ctx context.Context, now settings.Service, close func()) h.Node {
	return design.Editor(ctx, design.EditorOpts[limitDraft]{
		Initial: limitDraft{now.Limit}, Stored: true, Close: close, SaveLabel: kit.Msg("web.settings.ai.limit.save"), Saved: kit.Msg("web.settings.ai.limit.saved"),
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
		Initial: now.Text, Stored: true, Close: close, SaveLabel: kit.Msg("web.settings.ai.text.save"), Saved: kit.Msg("web.settings.ai.text.saved"),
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
