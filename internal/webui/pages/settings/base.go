// SPDX-License-Identifier: MIT

package settings

import (
	"context"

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

// plannedBase is another main currency and what it would change.
type plannedBase struct {
	draft  settings.BaseDraft
	change settings.BaseChange
}

// changeBase asks for the new main currency first and shows everything that changes with it before
// anything is saved.
func (p *page) changeBase(ctx context.Context, now settings.Currencies, close func()) h.Node {
	draft := design.Remembered(ctx, "draft", func() *rx.Signal[settings.BaseDraft] { return rx.New(settings.BaseDraft{}) })
	asked := design.Remembered(ctx, "asked", func() *rx.Signal[bool] { return rx.New(false) })
	return h.IfElse(func(t *rx.Track) bool { return !asked.Get(t) }, func(ctx context.Context) h.Node {
		return design.Editor(ctx, design.EditorOpts[settings.BaseDraft]{
			Initial: draft.Peek(), SaveLabel: kit.Msg("web.settings.base.preview"), Slow: kit.Msg("web.editor.slow.work"),
			Fields: func(model *validate.TypedForm[settings.BaseDraft]) []widgets.FormField[settings.BaseDraft] {
				return baseFields(model, now)
			},
			Save: func(ctx context.Context, wanted settings.BaseDraft) (kernel.Receipt, error) {
				_, err := p.area.PreviewBase(ctx, wanted)
				if err == nil {
					draft.Set(wanted)
					asked.Set(true)
				}
				return kernel.Receipt{}, err
			},
			// The form also closes after it saved, and then the preview follows.
			Close: func() {
				if !asked.Peek() {
					close()
				}
			},
		})
	}, func(ctx context.Context) h.Node {
		return p.previewBase(ctx, now, draft.Peek(), func() { asked.Set(false) }, close)
	})
}

// previewBase shows what changes with another main currency, as the books are now.
func (p *page) previewBase(ctx context.Context, now settings.Currencies, draft settings.BaseDraft, back, close func()) h.Node {
	change := design.Read(ctx, func(ctx context.Context) (settings.BaseChange, error) { return p.area.PreviewBase(ctx, draft) })
	return design.Load(ctx, design.LoadOpts[settings.BaseChange]{Data: change, Lines: 6, View: func(ctx context.Context, get rx.Getter[settings.BaseChange]) h.Node {
		return design.Anew(ctx, get, nil, func(ctx context.Context, change settings.BaseChange) h.Node {
			return p.confirmBase(ctx, now, plannedBase{draft, change}, back, close)
		})
	}})
}

func baseFields(model *validate.TypedForm[settings.BaseDraft], now settings.Currencies) []widgets.FormField[settings.BaseDraft] {
	known := func(code string) bool {
		for _, rate := range now.Rates {
			if rate.Code == code && rate.Worth != nil {
				return true
			}
		}
		return false
	}
	return []widgets.FormField[settings.BaseDraft]{
		design.PickInput(model, widgets.Field{Name: "code", Label: kit.Msg("web.settings.base.new"), Required: true},
			func(d settings.BaseDraft) string { return d.Code }, func(d *settings.BaseDraft, v string) { d.Code = v },
			func(ctx context.Context, _ settings.BaseDraft) ([]kit.Option, error) {
				return currencyOptions(ctx, now.Choices), nil
			}),
		design.TextInput(model, widgets.Field{
			Name: "worth", Label: kit.Msg("web.settings.rate.worth.new"), Help: kit.Msg("web.settings.base.worth", i18n.Str("base", now.Base)),
			Hidden: func(_ *rx.Track, values func(string) string) bool {
				return values("code") == "" || known(values("code"))
			},
		}, func(d settings.BaseDraft) string { return d.Worth }, func(d *settings.BaseDraft, v string) { d.Worth = v }),
	}
}

func (p *page) confirmBase(ctx context.Context, now settings.Currencies, plan plannedBase, back, close func()) h.Node {
	to := i18n.Str("currency", named(ctx, plan.draft.Code))
	sections := []design.Section{{Title: kit.Msg("web.settings.rates"), Body: func(ctx context.Context) h.Node {
		return widgets.Descriptions(ctx, widgets.DescriptionsOpts{Items: rateMoves(ctx, plan, now.Base), Inline: true})
	}}}
	if len(plan.change.Amounts) > 0 {
		sections = append(sections, design.Section{Title: kit.Msg("web.settings.base.amounts"), Body: func(ctx context.Context) h.Node {
			return widgets.Descriptions(ctx, widgets.DescriptionsOpts{Items: amountMoves(ctx, plan.change), Inline: true})
		}})
	}
	return design.Record(ctx, design.RecordOpts{
		Answer:   rx.Const([]design.Sentence{design.Say("web.settings.base.note", design.Figure("currency", named(ctx, plan.draft.Code), design.Plain))}),
		Sections: sections,
		Main: &widgets.Action{ID: "base-save", Label: kit.Msg("web.settings.base.save", to), Busy: p.run.IsBusy, OnClick: func() {
			p.do(kit.Msg("web.settings.base.saved", to), func(ctx context.Context) (kernel.Receipt, error) {
				receipt, err := p.area.SetBase(ctx, plan.draft, plan.change.Stamp)
				if err == nil {
					close()
				}
				return receipt, err
			})
		}},
		Actions: []widgets.Action{{ID: "base-back", Label: kit.Msg("web.settings.stepBack"), Variant: kit.Ghost, OnClick: back}},
	})
}

// moved is a value before and after a change.
func moved(ctx context.Context, before, after string) kit.Text {
	if before == "" {
		return kit.Lit(after)
	}
	return kit.Lit(i18n.T(ctx, "web.settings.moved", i18n.Str("before", before), i18n.Str("after", after)))
}

func rateMoves(ctx context.Context, plan plannedBase, base string) []widgets.Description {
	out := make([]widgets.Description, len(plan.change.Rates))
	for i, rate := range plan.change.Rates {
		before := ""
		if rate.Before != nil {
			before = design.ExchangeText(*rate.Before) + " " + base
		}
		out[i] = widgets.Description{
			Term: kit.Lit("1 " + rate.Code), Value: moved(ctx, before, design.ExchangeText(rate.After)+" "+plan.draft.Code),
		}
	}
	return out
}

func amountMoves(ctx context.Context, change settings.BaseChange) []widgets.Description {
	out := make([]widgets.Description, len(change.Amounts))
	for i, amount := range change.Amounts {
		term := kit.Msg("web.settings.amount." + string(amount.Kind))
		if amount.Name != "" {
			term = kit.Msg("web.settings.amount."+string(amount.Kind), design.Named("name", amount.Name), i18n.Str("part", amount.Part))
		}
		out[i] = widgets.Description{
			Term:  term,
			Value: moved(ctx, design.AmountText(amount.Before), design.AmountText(amount.After)),
		}
	}
	return out
}
