// SPDX-License-Identifier: MIT

package accounts

import (
	"context"
	"fmt"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// formatBPS formats signed basis points (100 = 1.0%) with one decimal place and an explicit sign,
// using pure integer arithmetic.
func formatBPS(bps int64) string {
	sign := "+"
	abs := bps
	if bps < 0 {
		sign = "-"
		abs = -bps
	}
	tenths := (abs + 5) / 10
	if tenths == 0 {
		return "0.0%"
	}
	return fmt.Sprintf("%s%d.%d%%", sign, tenths/10, tenths%10)
}

// valuations lists every dated market valuation recorded on a property, vehicle, or investment
// account, newest first, with gain/loss since the previous point and one-click removal with Undo.
func (p *page) valuations(ctx context.Context, can buttons, now rx.Getter[accounts.Details]) h.Node {
	return design.Rows(ctx, design.RowsOpts{
		Label: kit.Msg("web.accounts.valuations"), Plain: true,
		Rows: func(t *rx.Track) []design.Row {
			d := now(t)
			today := p.day(t)
			rows := make([]design.Row, 0, len(d.Valuations))
			for _, v := range d.Valuations {
				rows = append(rows, p.valuationRow(ctx, can, v, today))
			}
			return rows
		},
	})
}

func (p *page) valuationRow(ctx context.Context, can buttons, v accounts.Valuation, today time.Time) design.Row {
	val := v.Value
	row := design.Row{
		ID:    valuationRowID(v),
		Total: &kernel.Total{Amount: val},
	}
	if v.Starting {
		row.Title = i18n.T(ctx, "web.accounts.valuation.starting")
		if !v.Day.IsZero() {
			row.Facts = []design.Fact{{Text: design.Day(ctx, v.Day, today)}}
		}
		return row
	}
	row.Title = design.Day(ctx, v.Day, today)
	row.Facts = valuationFacts(ctx, v)
	if can.edit && !can.archived {
		day, stamp := v.Day, v.Stamp
		row.Menu = []widgets.MenuEntry{{
			ID: "remove", Label: kit.Msg("web.accounts.valuation.remove"), Tone: widgets.ToneDanger,
			OnSelect: func() { p.removeValuation(can.id, day, stamp) },
		}}
	}
	return row
}

func valuationRowID(v accounts.Valuation) string {
	if v.Starting {
		return "val-start"
	}
	return "val-" + v.Day.Format("2006-01-02")
}

func valuationFacts(ctx context.Context, v accounts.Valuation) []design.Fact {
	var facts []design.Fact
	switch {
	case v.Change.IsPositive():
		facts = append(facts, design.Fact{Text: valuationShiftText(ctx, "up", v), Tone: design.Good})
	case v.Change.IsNegative():
		facts = append(facts, design.Fact{Text: valuationShiftText(ctx, "down", v), Tone: design.Bad})
	default:
		facts = append(facts, design.Fact{Text: i18n.T(ctx, "web.accounts.valuation.same")})
	}
	if v.Source != "" {
		facts = append(facts, design.Fact{Text: v.Source})
	}
	return facts
}

func valuationShiftText(ctx context.Context, dir string, v accounts.Valuation) string {
	amount := i18n.Str("amount", design.AmountText(v.Change.Abs()))
	if v.ChangeBPS != nil {
		return i18n.T(ctx, "web.accounts.valuation."+dir+".pct", amount, i18n.Str("pct", formatBPS(*v.ChangeBPS)))
	}
	return i18n.T(ctx, "web.accounts.valuation."+dir, amount)
}

func (p *page) removeValuation(accountID string, day time.Time, stamp kernel.Stamp) {
	p.do.Run(design.RunOpts{
		Do: func(ctx context.Context) (kernel.Receipt, error) {
			return p.area.RemoveValuation(ctx, accountID, day, stamp)
		},
		Done: kit.Msg("web.accounts.valuation.removed"),
	})
}

// overallValuationSays summarizes cumulative market appreciation or depreciation across all
// recorded valuations, excluding cash transfers on investment accounts.
func overallValuationSays(ctx context.Context, d accounts.Details) string {
	if !d.Valued || d.TotalGain == nil {
		return ""
	}
	kind := "same"
	if d.TotalGain.IsPositive() {
		kind = "up"
	} else if d.TotalGain.IsNegative() {
		kind = "down"
	}
	key := "web.accounts.valuation.overall." + kind
	args := []i18n.Arg{i18n.Str("amount", design.AmountText(d.TotalGain.Abs()))}
	if d.TotalGainBPS != nil && kind != "same" {
		key += ".pct"
		args = append(args, i18n.Str("pct", formatBPS(*d.TotalGainBPS)))
	}
	text := i18n.T(ctx, key, args...)
	if d.Invested() {
		text += " " + i18n.T(ctx, "web.accounts.valuation.exclTransfers")
	}
	return text
}
