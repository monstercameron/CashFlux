// SPDX-License-Identifier: MIT

package accounts

import (
	"context"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// ticking is the list of transactions to find on the statement.
func (m *match) ticking(ctx context.Context) h.Node {
	matches := func(t *rx.Track) bool { return m.now(t).Matches }
	return widgets.Stack(ctx, widgets.StackOpts{Items: []func(context.Context) h.Node{
		func(ctx context.Context) h.Node {
			return m.status(ctx, func(ctx context.Context, now accounts.Reconciliation) string {
				if now.Matches {
					return m.matched(ctx, now)
				}
				return m.gap(ctx, now, "tick")
			})
		},
		func(context.Context) h.Node { return h.If(m.allFits, m.tickAll) },
		m.list,
		func(context.Context) h.Node {
			return h.If(func(t *rx.Track) bool { return m.now(t).Later > 0 }, func(ctx context.Context) h.Node {
				return quiet(func(t *rx.Track) string {
					later := m.now(t).Later
					return i18n.Plural(ctx, "web.accounts.match.later", float64(later), i18n.Int("count", later))
				})
			})
		},
		m.sums,
		func(ctx context.Context) h.Node {
			return h.Div(design.Button(ctx, kit.ButtonOpts{Common: kit.Common{ID: "restart", Disabled: m.do.IsBusy}, Label: kit.Msg("web.accounts.match.restart"), Variant: kit.Ghost, OnClick: m.restart}))
		},
		func(ctx context.Context) h.Node {
			return m.buttons(ctx, func(context.Context) h.Node {
				return h.Key(matches, func(ctx context.Context, matches bool) h.Node {
					o := kit.ButtonOpts{Common: kit.Common{ID: "to-finish"}, Label: kit.Msg("web.accounts.match.gap"), Variant: kit.Outline, OnClick: func() { m.step.Set(stepFinish) }}
					if matches {
						o.Label, o.Variant = kit.Msg("web.accounts.match.next"), kit.Primary
					}
					return design.Button(ctx, o)
				})
			})
		},
	}})
}

// allFits reports that ticking everything makes the account match.
func (m *match) allFits(t *rx.Track) bool {
	now := m.now(t)
	return !now.Matches && now.Compared && len(now.Open) > 1 && now.DifferenceIfAll.IsZero()
}

func (m *match) tickAll(ctx context.Context) h.Node {
	return h.Div(design.Button(ctx, kit.ButtonOpts{
		Common: kit.Common{ID: "tick-all", Disabled: m.do.IsBusy}, Variant: kit.Secondary,
		Label: kit.Fn(func(t *rx.Track) string {
			return i18n.T(ctx, "web.accounts.match.all", i18n.Str("count", strconv.Itoa(len(m.now(t).Open))))
		}),
		OnClick: func() { m.clear(true, idsOf(m.now(rx.Untracked()).Open), func() {}) },
	}))
}

func idsOf(rows []accounts.StatementRow) []string {
	out := make([]string, len(rows))
	for i, row := range rows {
		out[i] = row.ID
	}
	return out
}

// clear ticks transactions or takes the ticks away, one press after another.
func (m *match) clear(cleared bool, ids []string, failed func()) {
	m.do.Queue(design.RunOpts{Do: func(ctx context.Context) (kernel.Receipt, error) {
		receipt, err := m.page.area.SetCleared(ctx, m.id, cleared, ids...)
		if err != nil {
			failed()
		}
		return receipt, err
	}})
}

// list keeps the order it opened with, so that a line does not move away when it is ticked. What was
// ticked before comes first, then what is left.
func (m *match) list(ctx context.Context) h.Node {
	// wanted are the ticks somebody pressed that the kernel has not saved yet. Pressing quickly must
	// not make earlier ones flicker.
	wanted := rx.NewEqual(map[string]bool{}, maps.Equal[map[string]bool, map[string]bool])
	selected := rx.NewEqual([]string(nil), slices.Equal[[]string])
	order := rx.NewEqual([]string(nil), slices.Equal[[]string])
	rx.WatchSync(ctx, func(t *rx.Track) {
		now, ids := m.now(t), slices.Clone(order.Peek())
		for _, id := range append(idsOf(now.Ticked), idsOf(now.Open)...) {
			if !slices.Contains(ids, id) {
				ids = append(ids, id)
			}
		}
		order.Set(ids)
	})
	rx.WatchSync(ctx, func(t *rx.Track) {
		now, want := m.now(t), wanted.Get(t)
		ticked := idsOf(now.Ticked)
		waiting := maps.Clone(want)
		maps.DeleteFunc(waiting, func(id string, on bool) bool { return slices.Contains(ticked, id) == on })
		var ids []string
		for _, id := range order.Peek() {
			on, pressed := waiting[id]
			if on || !pressed && slices.Contains(ticked, id) {
				ids = append(ids, id)
			}
		}
		selected.Set(ids)
		wanted.Set(waiting)
	})
	press := func(ids []string) {
		now := idsOf(m.now(rx.Untracked()).Ticked)
		change := map[bool][]string{}
		for _, id := range order.Peek() {
			on, before := slices.Contains(ids, id), slices.Contains(now, id)
			if pressed, waits := wanted.Peek()[id]; waits {
				before = pressed
			}
			if on != before {
				change[on] = append(change[on], id)
			}
		}
		for on, changed := range change {
			m.want(wanted, changed, on)
			m.clear(on, changed, func() { m.forget(wanted, changed) })
		}
	}
	return h.Key(func(t *rx.Track) string { return strings.Join(order.Get(t), " ") }, func(ctx context.Context, _ string) h.Node {
		return widgets.List(ctx, widgets.ListOpts{
			Common: kit.Common{ID: "ticks", Disabled: func(t *rx.Track) bool { return !m.now(t).CanEdit }}, Label: kit.Msg("web.accounts.match.list"), Divided: true,
			Selection: widgets.SelectMultiple, Selected: selected, OnSelect: press, Items: m.items(ctx, order.Peek()), Empty: kit.Msg("web.accounts.match.nothing"),
		})
	})
}

func (m *match) want(wanted *rx.Signal[map[string]bool], ids []string, on bool) {
	wanted.Update(func(before map[string]bool) map[string]bool {
		out := maps.Clone(before)
		for _, id := range ids {
			out[id] = on
		}
		return out
	})
}

func (m *match) forget(wanted *rx.Signal[map[string]bool], ids []string) {
	wanted.Update(func(before map[string]bool) map[string]bool {
		out := maps.Clone(before)
		for _, id := range ids {
			delete(out, id)
		}
		return out
	})
}

func (m *match) items(ctx context.Context, order []string) []widgets.ListItem {
	now := m.now(rx.Untracked())
	rows := map[string]accounts.StatementRow{}
	for _, row := range slices.Concat(now.Ticked, now.Open) {
		rows[row.ID] = row
	}
	var out []widgets.ListItem
	for _, id := range order {
		row, ok := rows[id]
		if !ok {
			continue
		}
		name := row.Payee
		if name == "" {
			name = row.Description
		}
		if name == "" {
			name = i18n.T(ctx, "web.accounts.match.unnamed")
		}
		out = append(out, widgets.ListItem{
			ID: id, Label: kit.Lit(name), Text: kit.Lit(design.DayAlone(ctx, row.Day, m.page.today())),
			Trailing: func(ctx context.Context) h.Node {
				return design.Amount(ctx, design.AmountOpts{Value: row.Amount, Signed: true})
			},
		})
	}
	return out
}

// sums shows how the balance of the period came about.
func (m *match) sums(ctx context.Context) h.Node {
	return kit.Disclosure(ctx, kit.DisclosureOpts{
		Common: kit.Common{ID: "sums"}, Quiet: true, Summary: kit.Msg("web.accounts.match.sums"),
		Body: func(context.Context) h.Node {
			return h.Key(func(t *rx.Track) accounts.StatementPeriod { return m.now(t).Period }, func(ctx context.Context, period accounts.StatementPeriod) h.Node {
				var items []widgets.Description
				for _, line := range []struct {
					key    string
					amount money.Money
				}{
					{"before", period.Opening}, {"in", period.In}, {"out", period.Out}, {"transfers", period.Transfers},
					{"corrections", period.Corrections}, {"after", period.Closing},
				} {
					items = append(items, widgets.Description{Term: kit.Msg("web.accounts.match." + line.key), Content: func(ctx context.Context) h.Node {
						return design.Amount(ctx, design.AmountOpts{Value: line.amount})
					}})
				}
				return widgets.Descriptions(ctx, widgets.DescriptionsOpts{Items: items, Inline: true})
			})
		},
	})
}

func (m *match) restart() {
	now := m.now(rx.Untracked())
	m.do.Run(design.RunOpts{
		Do: func(ctx context.Context) (kernel.Receipt, error) {
			return m.page.area.CancelReconciliation(ctx, m.id, idsOf(now.Ticked), now.BookedIDs)
		},
		Done: kit.Msg("web.accounts.match.restarted"), Then: func(kernel.Receipt) { m.step.Set(stepStatement) },
	})
}
