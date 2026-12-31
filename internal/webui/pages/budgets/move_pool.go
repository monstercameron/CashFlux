// SPDX-License-Identifier: MIT

package budgets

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

	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

type poolChoiceState struct {
	present   bool
	available bool
	amount    money.Money
	shortfall bool
	missing   []string
}

func (v *mover) poolState(offer budgets.CoverOffer) poolChoiceState {
	if len(offer.Pool) == 0 || v.line.Saving {
		return poolChoiceState{}
	}
	wanted := v.wantedPoolCurrencies()
	var matched []budgets.OverflowPoolCurrency
	for _, c := range offer.Pool {
		if len(wanted) == 0 || slices.Contains(wanted, c.Currency) {
			matched = append(matched, c)
		}
	}
	if len(matched) == 0 {
		return poolChoiceState{}
	}
	out := poolChoiceState{present: true}
	var availCount int
	for _, c := range matched {
		if c.Shortfall.IsPositive() {
			out.shortfall = true
		}
		if len(c.Missing) > 0 {
			out.missing = append(out.missing, c.Missing...)
		}
		if !c.Shortfall.IsPositive() && len(c.Missing) == 0 && c.Available.IsPositive() {
			out.available = true
			if availCount == 0 {
				out.amount = c.Available
			}
			availCount++
		}
	}
	if availCount > 1 && offer.PoolUsed.Amount.IsPositive() {
		out.amount = offer.PoolUsed.Amount
	} else if availCount > 1 {
		out.amount = money.Money{}
	}
	slices.Sort(out.missing)
	out.missing = slices.Compact(out.missing)
	return out
}

func (v *mover) wantedPoolCurrencies() []string {
	if !v.every() {
		if cur := v.line.Limit.Currency; cur != "" {
			return []string{cur}
		}
		return nil
	}
	if v.plan == nil || v.plan.data == nil {
		return nil
	}
	page, ok := v.plan.data.Get(rx.Untracked())
	if !ok {
		return nil
	}
	var out []string
	for _, line := range page.Budgets {
		if !line.Saving && !line.TrackingOnly &&
			(line.Standing == budgets.OverLimit || line.Standing == budgets.ShortForBills) &&
			line.Limit.Currency != "" && !slices.Contains(out, line.Limit.Currency) {
			out = append(out, line.Limit.Currency)
		}
	}
	return out
}

func (v *mover) poolOption(ctx context.Context, state poolChoiceState) kit.Option {
	opt := kit.Option{Value: fromPool, Label: kit.Msg("web.budgets.move.pool")}
	switch {
	case state.available && state.amount.IsPositive():
		opt.Description = kit.Msg("web.budgets.move.poolAvail", i18n.Str("amount", design.AmountText(state.amount)))
	case state.available:
		opt.Description = kit.Msg("web.budgets.move.poolAvailAny")
	case state.shortfall:
		opt.Description = kit.Msg("web.budgets.move.poolShortfall")
		opt.Disabled = true
	case len(state.missing) > 0:
		opt.Description = kit.Msg("web.budgets.move.poolRate", i18n.Str("currencies", design.Listed(ctx, state.missing)))
		opt.Disabled = true
	default:
		opt.Description = kit.Msg("web.budgets.move.poolEmpty")
		opt.Disabled = true
	}
	return opt
}

func (v *mover) alsoField(m *validate.TypedForm[move], initial budgets.CoverOffer) widgets.FormField[move] {
	field := widgets.Field{
		Name:  "alsoFromOthers",
		Label: kit.Msg("web.budgets.move.alsoOthers"),
		Hidden: func(t *rx.Track, _ func(string) string) bool {
			if m.Value(t).Source != fromPool {
				return true
			}
			return !hasFreeSource(initial.Sources) && !hasFreeSource(v.live.Get(t).Sources) && !v.hasOtherPoolCandidates()
		},
	}
	return design.SwitchInput(m, field, func(d move) bool { return d.AlsoFromOthers }, func(d *move, on bool) {
		d.AlsoFromOthers = on
		if on {
			d.From = nil
		}
	})
}

func (v *mover) hasOtherPoolCandidates() bool {
	if v.plan == nil || v.plan.data == nil {
		return false
	}
	page, ok := v.plan.data.Get(rx.Untracked())
	if !ok {
		return false
	}
	for _, line := range page.Budgets {
		if line.Saving || line.TrackingOnly || line.Standing == budgets.Unknown {
			continue
		}
		if !v.every() && line.ID == v.asked.panel.id {
			continue
		}
		if line.Standing != budgets.OverLimit && line.Standing != budgets.ShortForBills && line.Free.IsPositive() {
			return true
		}
	}
	return false
}

func (v *mover) poolSentences(offer budgets.CoverOffer, d move) []design.Sentence {
	var out []design.Sentence
	if offer.PoolUsed.Amount.IsPositive() {
		drawnByCur := poolDrawsByCurrency(offer.Moves)
		if len(drawnByCur) == 1 {
			for cur, drawn := range drawnByCur {
				avail := poolAvailableFor(offer.Pool, cur)
				left := money.New(max(avail.Amount-drawn.Amount, 0), cur)
				if left.IsPositive() {
					out = append(out, design.Say("web.budgets.move.poolUsesLeft",
						design.Word("amount", design.AmountText(drawn)),
						design.Word("left", design.AmountText(left))))
				} else {
					out = append(out, design.Say("web.budgets.move.poolUsesAll",
						design.Word("amount", design.AmountText(drawn))))
				}
			}
		} else {
			out = append(out, design.Say("web.budgets.move.poolUses",
				design.Word("amount", design.AmountText(offer.PoolUsed.Amount))))
		}
	}
	if offer.Lacking.Amount.IsPositive() {
		if offer.Total.Amount.IsPositive() {
			out = append(out, design.Say("web.budgets.move.partial",
				design.Word("moved", design.AmountText(offer.Total.Amount)),
				design.Figure("amount", design.AmountText(offer.Lacking.Amount), design.Watch)))
		} else {
			out = append(out, design.Say("web.budgets.move.short",
				design.Figure("amount", design.AmountText(offer.Lacking.Amount), design.Watch)))
		}
	}
	if d.AlsoFromOthers {
		for _, s := range offer.Sources {
			if s.Gives.IsPositive() {
				out = append(out, design.Say("web.budgets.move.gives",
					design.Word("budget", s.Name),
					design.Word("amount", design.AmountText(s.Gives)),
					design.Word("left", design.AmountText(s.After))))
			}
		}
	}
	return out
}

func poolDrawsByCurrency(moves []budgets.Move) map[string]money.Money {
	out := make(map[string]money.Money)
	for _, m := range moves {
		if !m.FromPool.IsPositive() {
			continue
		}
		cur := m.FromPool.Currency
		prev, ok := out[cur]
		if !ok {
			out[cur] = m.FromPool
			continue
		}
		out[cur] = money.New(prev.Amount+m.FromPool.Amount, cur)
	}
	return out
}

func clearedSources(sources []budgets.Source) []budgets.Source {
	if len(sources) == 0 {
		return nil
	}
	out := make([]budgets.Source, len(sources))
	for i, s := range sources {
		s.Chosen = false
		s.Gives = money.Zero(s.Free.Currency)
		s.After = s.Free
		out[i] = s
	}
	return out
}

func poolAvailableFor(pool []budgets.OverflowPoolCurrency, cur string) money.Money {
	for _, c := range pool {
		if c.Currency == cur {
			return c.Available
		}
	}
	return money.Zero(cur)
}

func (v *mover) sourceField(_ context.Context, m *validate.TypedForm[move]) widgets.FormField[move] {
	typed := validate.RegisterFieldEqual(m, "from", rx.NewLens(
		func(d move) []string { return d.From },
		func(d *move, ids []string) { d.From = ids },
	), slices.Equal[[]string])
	field := widgets.Field{
		Name: "from", Label: kit.Msg("web.budgets.move.from"), Span: -1,
		Hidden: func(t *rx.Track, _ func(string) string) bool {
			d := m.Value(t)
			if len(v.live.Get(t).Sources) == 0 {
				return true
			}
			return d.Source != fromOthers && !(d.Source == fromPool && d.AlsoFromOthers)
		},
		Render: func(ctx context.Context, b widgets.FieldBinding) h.Node {
			return v.sourceList(ctx, b, m)
		},
	}
	return widgets.FormField[move]{Field: field, Binding: widgets.BindTypedField(typed.StringAdapter(func(text string) ([]string, error) {
		if text == "" {
			return nil, nil
		}
		return strings.Split(text, ","), nil
	}, func(ids []string) string { return strings.Join(ids, ",") }))}
}

func (v *mover) sourceList(ctx context.Context, b widgets.FieldBinding, m *validate.TypedForm[move]) h.Node {
	hitsMin := func(t *rx.Track) bool {
		return slices.ContainsFunc(v.live.Get(t).Sources, budgets.Source.KeepsLast)
	}
	rows := h.ForSlice(func(t *rx.Track) []budgets.Source { return v.live.Get(t).Sources },
		func(s budgets.Source) string { return s.ID },
		func(a, b budgets.Source) bool {
			return a.ID == b.ID && a.Free.IsPositive() == b.Free.IsPositive() && a.Name == b.Name
		},
		func(ctx context.Context, item rx.Read[budgets.Source], _ rx.Read[int]) h.Node {
			return v.sourceRow(ctx, m, item.Peek())
		})
	note := h.If(hitsMin, func(ctx context.Context) h.Node {
		return design.QuietNote(ctx, kit.Msg("web.budgets.move.minNote"))
	})
	return design.CheckList(ctx, b.Label, rows, note)
}

// givers are the budgets that the money comes from: those that somebody ticked, or else those that the offer chose.
func givers(d move, offer budgets.CoverOffer) []string {
	if d.From != nil {
		return d.From
	}
	var out []string
	for _, s := range offer.Sources {
		if s.Chosen {
			out = append(out, s.ID)
		}
	}
	return out
}

func (v *mover) sourceRow(ctx context.Context, m *validate.TypedForm[move], first budgets.Source) h.Node {
	checked := rx.New(slices.Contains(m.Peek().From, first.ID))
	rx.WatchSync(ctx, func(t *rx.Track) { checked.Set(slices.Contains(givers(m.Value(t), v.live.Get(t)), first.ID)) })
	canGive := first.Free.IsPositive()
	info := func(t *rx.Track) budgets.Source {
		for _, s := range v.live.Get(t).Sources {
			if s.ID == first.ID {
				return s
			}
		}
		out := first
		out.Gives, out.After = money.Zero(first.Free.Currency), first.Free
		return out
	}
	text := func(t *rx.Track) string {
		s := info(t)
		d := v.liveDraft.Get(t)
		entering := v.every() || d.Amount != nil && d.Amount.IsPositive()
		switch {
		case !canGive && s.Kept.IsPositive():
			return i18n.T(ctx, "web.budgets.move.keptBills", i18n.Str("amount", design.AmountText(s.Kept)))
		case !canGive:
			return i18n.T(ctx, "web.budgets.move.nothingFree")
		case entering && checked.Get(t) && s.Gives.IsPositive():
			return i18n.T(ctx, "web.budgets.move.rowGives",
				i18n.Str("gives", design.AmountText(s.Gives)),
				i18n.Str("left", design.AmountText(s.After)))
		}
		return i18n.T(ctx, "web.budgets.move.rowFree", i18n.Str("amount", design.AmountText(s.Free)))
	}
	active := func(t *rx.Track) bool {
		d := v.liveDraft.Get(t)
		return (v.every() || d.Amount != nil && d.Amount.IsPositive()) && checked.Get(t) && info(t).Gives.IsPositive()
	}
	box := kit.Checkbox(ctx, kit.CheckboxOpts{
		Common:  kit.Common{ID: "from-" + first.ID, Size: kit.SizeSm, Disabled: func(*rx.Track) bool { return !canGive }},
		Label:   kit.Lit(first.Name),
		Checked: checked,
		OnChange: func(on bool) {
			if !canGive {
				return
			}
			cur := m.Peek()
			next := slices.DeleteFunc(slices.Clone(givers(cur, v.live.Peek())), func(id string) bool { return id == first.ID })
			if on {
				next = append(next, first.ID)
			}
			cur.From = next
			m.Store().Set(cur)
		},
	})
	return design.CheckRow(ctx, box, text, active)
}
