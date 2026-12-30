// SPDX-License-Identifier: MIT

package settings

import (
	"context"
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

// mostExamples is how many amounts an answer shows. They are enough to recognise the right one.
const mostExamples = 3

// assumed says that older amounts do not name their currency, and leads to the question. Without any it is not
// there.
func (p *page) assumed(ctx context.Context, canEdit rx.Getter[bool]) h.Node {
	data := design.Read(ctx, p.area.Assumed)
	now := func(t *rx.Track) settings.Assumed { all, _ := data.Get(t); return all }
	return h.If(func(t *rx.Track) bool { return len(now(t).Amounts) > 0 }, func(ctx context.Context) h.Node {
		return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.settings.assumed.title"), Rows: func(t *rx.Track) []design.Row {
			all := now(t)
			row := design.Row{
				ID: assumedDrawer, Title: i18n.T(ctx, "web.settings.assumed.title"), Detail: examples(all, all.Readings[0]),
				Note: i18n.T(ctx, "web.settings.assumed.note", i18n.Str("currency", named(ctx, all.Currency))), NoteTone: design.Watch,
			}
			if canEdit(t) {
				row.Actions = []widgets.Action{button("assumed-answer", "web.settings.assumed.answer", p.open(assumedDrawer))}
			}
			return []design.Row{row}
		}})
	})
}

// examples are the first amounts as an answer reads them: "Food $500.00, Rent $1,200.00".
func examples(all settings.Assumed, reading settings.AssumedReading) string {
	parts := make([]string, 0, mostExamples+1)
	for i, amount := range reading.Amounts {
		if i == mostExamples {
			parts = append(parts, "…")
			break
		}
		if plain, err := amount.AbsChecked(); err == nil {
			amount = plain
		}
		parts = append(parts, strings.TrimSpace(all.Amounts[i].Name+" "+design.FullAmount(amount)))
	}
	return strings.Join(parts, ", ")
}

func (p *page) nameAssumed(ctx context.Context, close func()) h.Node {
	data := design.Read(ctx, p.area.Assumed)
	return design.Load(ctx, design.LoadOpts[settings.Assumed]{Data: data, Lines: 4, View: func(ctx context.Context, now rx.Getter[settings.Assumed]) h.Node {
		last := now(rx.Untracked())
		open := func(t *rx.Track) settings.Assumed {
			if next := now(t); p.rc.PeekQuery(design.OpenKey) == assumedDrawer { // it slides out as it was
				last = next
			}
			return last
		}
		return design.Anew(ctx, open, nil, func(ctx context.Context, all settings.Assumed) h.Node { return p.namingAssumed(ctx, all, close) })
	}})
}

func (p *page) namingAssumed(ctx context.Context, all settings.Assumed, close func()) h.Node {
	if len(all.Amounts) == 0 {
		return design.Gone(ctx, close)
	}
	ways := make([]design.CurrencyWay, len(all.Readings))
	for i, r := range all.Readings {
		ways[i] = design.CurrencyWay{Currency: r.Currency, Then: r.Then, Likely: r.Likely, Amounts: examples(all, r)}
	}
	return design.Editor(ctx, design.EditorOpts[design.CurrencyAnswer]{
		Close: close, SaveLabel: kit.Msg("web.settings.assumed.save"), Saved: kit.Msg("web.settings.assumed.saved"),
		Answer: rx.Const([]design.Sentence{design.Say("web.settings.assumed.says")}),
		Fields: func(m *validate.TypedForm[design.CurrencyAnswer]) []widgets.FormField[design.CurrencyAnswer] {
			return design.CurrencyAnswerFields(ctx, m, kit.Msg("web.settings.assumed.field"), ways)
		},
		Save: func(ctx context.Context, a design.CurrencyAnswer) (kernel.Receipt, error) {
			code, then := a.Chosen()
			return p.then(p.area.NameAssumed(ctx, settings.Answer{Currency: code, Then: then}, all.Stamp))
		},
	})
}
