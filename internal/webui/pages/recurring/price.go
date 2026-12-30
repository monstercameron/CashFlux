// SPDX-License-Identifier: MIT

package recurring

import (
	"context"
	"net/url"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// price asks what to do about an item that costs more than expected. The budget is only raised when
// the person says so.
func (p *page) price(ctx context.Context, itemID string) h.Node {
	s := p.data.Peek()
	rise := riseIn(p.review.Peek(), itemID)
	if rise == nil {
		return design.Gone(ctx, p.close)
	}
	reviewHref := transactionsOf(recurring.Detail{ID: rise.ItemID})
	if len(rise.Charges) > 0 && !rise.Linked {
		reviewHref = "/transactions?search=" + url.QueryEscape(rise.Name) + "&months=all"
	}
	raise := design.Remembered(ctx, "raise", func() *rx.Signal[bool] { return rx.New(false) })
	o := design.RecordOpts{
		Answer: rx.Const([]design.Sentence{design.SayCount("web.recurring.price.says", rise.Times,
			design.Word("name", rise.Name), design.Figure("new", design.AmountText(rise.New), design.Plain), design.Word("old", design.AmountText(rise.Old)))}),
		Actions: []widgets.Action{{ID: "review-payments", Label: kit.Msg("web.recurring.price.review"), Href: reviewHref}},
	}
	if len(rise.Charges) > 0 {
		o.Sections = append(o.Sections, design.Section{Title: kit.Msg("web.recurring.seen.payments"), Body: func(ctx context.Context) h.Node {
			return design.Rows(ctx, design.RowsOpts{Plain: true, Label: kit.Msg("web.recurring.seen.payments"),
				Rows: rx.Const(payments(ctx, s, recurring.Found{Charges: rise.Charges}))})
		}})
	}
	if !s.CanEdit {
		return design.Record(ctx, o)
	}
	if rise.BudgetID != "" {
		o.Sections = append(o.Sections, design.Section{Title: kit.Msg("web.recurring.item.budget"), Body: func(ctx context.Context) h.Node {
			return kit.Switch(ctx, kit.SwitchOpts{Common: kit.Common{ID: "raise"}, On: raise, Label: kit.Msg("web.recurring.price.budget",
				design.Named("budget", rise.Budget), i18n.Str("now", design.AmountText(rise.Now)), i18n.Str("after", design.AmountText(rise.After)))})
		}})
	}
	taskID := kernel.NewID()
	done := func(kernel.Receipt) { p.close() }
	o.Main = &widgets.Action{ID: "accept", Label: kit.Msg("web.recurring.price.use"), OnClick: func() {
		change := recurring.PriceChange{ID: itemID, Price: rise.New}
		if raise.Peek() {
			change.BudgetID = rise.BudgetID
		}
		p.do.Run(design.RunOpts{Do: func(ctx context.Context) (kernel.Receipt, error) { return p.area.AcceptPrice(ctx, change) }, Done: kit.Msg("web.recurring.price.used"), Then: done})
	}}
	o.Actions = append(o.Actions, widgets.Action{ID: "question", Label: kit.Msg("web.recurring.check.todo"), OnClick: func() {
		p.do.Run(design.RunOpts{Do: func(ctx context.Context) (kernel.Receipt, error) {
			return p.area.QuestionPrice(ctx, recurring.PriceQuestion{TaskID: taskID, ID: itemID, OldPrice: rise.Old})
		}, Done: kit.Msg("web.recurring.price.asked"), Then: done})
	}})
	return design.Record(ctx, o)
}
