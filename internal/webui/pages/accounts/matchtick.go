// SPDX-License-Identifier: MIT

package accounts

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"strconv"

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
		func(ctx context.Context) h.Node {
			notice := func(t *rx.Track) string { return m.matchNotice(ctx, m.now(t)) }
			return h.If(func(t *rx.Track) bool { return notice(t) != "" }, func(context.Context) h.Node { return quiet(notice) })
		},
		func(context.Context) h.Node {
			return h.If(func(t *rx.Track) bool { return m.now(t).AllFit }, m.tickAll)
		},
		m.list,
		func(context.Context) h.Node {
			return h.If(func(t *rx.Track) bool { return m.now(t).Later > 0 }, func(ctx context.Context) h.Node {
				return quiet(func(t *rx.Track) string {
					later := m.now(t).Later
					return design.Plural(ctx, "web.accounts.match.later", later)
				})
			})
		},
		m.sums,
		func(ctx context.Context) h.Node {
			return widgets.Stack(ctx, widgets.StackOpts{Row: true, Wrap: true, Gap: widgets.GapSM, Items: []func(context.Context) h.Node{
				func(ctx context.Context) h.Node {
					return design.Button(ctx, kit.ButtonOpts{
						Common: kit.Common{ID: "restart", Disabled: m.do.IsBusy}, Label: kit.Msg("web.accounts.match.restart"), Variant: kit.Ghost, OnClick: m.restart,
					})
				},
				func(ctx context.Context) h.Node {
					return h.If(func(t *rx.Track) bool { return m.now(t).Resumed }, func(ctx context.Context) h.Node {
						return design.Button(ctx, kit.ButtonOpts{
							Common: kit.Common{ID: "discard", Disabled: m.do.IsBusy}, Label: kit.Msg("web.accounts.match.discard"), Variant: kit.Ghost, OnClick: m.discard,
						})
					})
				},
			}})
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

// tickAll is there when ticking everything makes the account match.
func (m *match) tickAll(ctx context.Context) h.Node {
	return h.Div(design.Button(ctx, kit.ButtonOpts{
		Common: kit.Common{ID: "tick-all", Disabled: m.do.IsBusy}, Variant: kit.Secondary,
		Label: kit.Fn(func(t *rx.Track) string {
			return i18n.T(ctx, "web.accounts.match.all", i18n.Str("count", design.CountText(len(m.now(t).Open))))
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

// ticksAtOnce is how many more transactions a list shows with each press. The first match of an old account can have
// thousands, and nobody could tick any of them while all are drawn.
const ticksAtOnce = 100

// list keeps the order it opened with, so that a line does not move away when it is ticked. What was
// ticked before comes first, then what is left. A transaction that is no longer up to the last day leaves.
func (m *match) list(ctx context.Context) h.Node {
	// wanted are the ticks somebody pressed that the kernel has not saved yet. Pressing quickly must
	// not make earlier ones flicker.
	wanted := rx.NewEqual(map[string]bool{}, maps.Equal[map[string]bool, map[string]bool])
	selected := rx.NewEqual([]string(nil), slices.Equal[[]string])
	rows := rx.NewEqual([]accounts.StatementRow(nil), slices.Equal[[]accounts.StatementRow])
	limit, hidden := rx.New(ticksAtOnce), rx.New(0)
	var order []string
	var list h.ElRef
	showMore := func() {
		next := len(rows.Peek())
		limit.Update(func(n int) int { return n + ticksAtOnce })
		rx.AfterCommit(ctx, func() { list.Find(fmt.Sprintf(`[data-line="%d"]`, next)).Closest(`[role="option"]`).Focus() })
	}
	rx.WatchSync(ctx, func(t *rx.Track) {
		var all []accounts.StatementRow
		order, all = inOrder(order, m.now(t))
		shown := min(limit.Get(t), len(all))
		hidden.Set(len(all) - shown)
		rows.Set(all[:shown])
	})
	ticked := func(t *rx.Track) map[string]bool { return setOf(idsOf(m.now(t).Ticked)) }
	rx.WatchSync(ctx, func(t *rx.Track) {
		saved, waiting := ticked(t), maps.Clone(wanted.Get(t))
		maps.DeleteFunc(waiting, func(id string, on bool) bool { return saved[id] == on })
		var ids []string
		for _, row := range rows.Get(t) {
			on, pressed := waiting[row.ID]
			if on || !pressed && saved[row.ID] {
				ids = append(ids, row.ID)
			}
		}
		selected.Set(ids)
		wanted.Set(waiting)
	})
	press := func(ids []string) {
		saved, chosen := ticked(rx.Untracked()), setOf(ids)
		change := map[bool][]string{}
		for _, row := range rows.Peek() {
			on, before := chosen[row.ID], saved[row.ID]
			if pressed, waits := wanted.Peek()[row.ID]; waits {
				before = pressed
			}
			if on != before {
				change[on] = append(change[on], row.ID)
			}
		}
		for on, changed := range change {
			m.want(wanted, changed, on)
			m.clear(on, changed, func() { m.forget(wanted, changed) })
		}
	}
	return widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapSM, Items: []func(context.Context) h.Node{
		func(context.Context) h.Node {
			return m.whatToTick(func(t *rx.Track) bool { return len(rows.Get(t)) > 0 })
		},
		func(ctx context.Context) h.Node {
			return h.Div(h.Ref(&list), design.Ticks(), design.Anew(ctx, rows.Get, slices.Equal[[]accounts.StatementRow], func(ctx context.Context, rows []accounts.StatementRow) h.Node {
				// A list box to choose from must have a choice, or a screen reader has nothing to say about it.
				if len(rows) == 0 {
					return quiet(kit.Msg("web.accounts.match.nothing").Getter(ctx))
				}
				return widgets.List(ctx, widgets.ListOpts{
					Common: kit.Common{ID: "ticks", Disabled: func(t *rx.Track) bool { return !m.now(t).CanEdit }}, Label: kit.Msg("web.accounts.match.list"), Divided: true,
					Selection: widgets.SelectMultiple, Selected: selected, OnSelect: press, Items: m.items(ctx, rows),
				})
			}))
		},
		func(context.Context) h.Node {
			return h.If(func(t *rx.Track) bool { return hidden.Get(t) > 0 }, func(ctx context.Context) h.Node {
				return h.Div(design.Button(ctx, kit.ButtonOpts{
					Common: kit.Common{ID: "ticks-more"}, Variant: kit.Ghost, OnClick: showMore,
					Label: kit.Fn(func(t *rx.Track) string {
						return design.Plural(ctx, "web.rows.more", min(ticksAtOnce, hidden.Get(t)))
					}),
				}))
			})
		},
	}})
}

func (m *match) whatToTick(some rx.Getter[bool]) h.Node {
	return h.If(func(t *rx.Track) bool { return some(t) && m.now(t).CanEdit }, func(ctx context.Context) h.Node {
		return quiet(kit.Msg("web.accounts.match.what").Getter(ctx))
	})
}

func setOf(ids []string) map[string]bool {
	out := make(map[string]bool, len(ids))
	for _, id := range ids {
		out[id] = true
	}
	return out
}

// inOrder returns the transactions in the order of before, with those that are new at the end, and that order.
func inOrder(before []string, now accounts.Reconciliation) ([]string, []accounts.StatementRow) {
	rows, left := slices.Concat(now.Ticked, now.Open), map[string]accounts.StatementRow{}
	for _, row := range rows {
		left[row.ID] = row
	}
	order, out := make([]string, 0, len(rows)), make([]accounts.StatementRow, 0, len(rows))
	for _, id := range slices.Concat(before, idsOf(rows)) {
		if row, ok := left[id]; ok {
			order, out = append(order, id), append(out, row)
			delete(left, id)
		}
	}
	return order, out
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

// nameOf is what a transaction is called in a list.
func nameOf(ctx context.Context, row accounts.StatementRow) string {
	return cmp.Or(row.Name(), i18n.T(ctx, "web.accounts.match.unnamed"))
}

func (m *match) items(ctx context.Context, rows []accounts.StatementRow) []widgets.ListItem {
	var out []widgets.ListItem
	for i, row := range rows {
		out = append(out, widgets.ListItem{
			ID: row.ID, Label: kit.Lit(nameOf(ctx, row)), Text: kit.Lit(design.DayStarts(ctx, row.Day, m.page.today())),
			Trailing: func(ctx context.Context) h.Node {
				return h.Span(h.Data("line", strconv.Itoa(i)), design.Amount(ctx, design.AmountOpts{Value: row.Amount, Signed: true}))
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
					key     string
					amount  money.Money
					balance bool
				}{
					{"before", period.Opening, true}, {"in", period.In, false}, {"out", period.Out, false},
					{"transfers", period.Transfers, false}, {"corrections", period.Corrections, false}, {"after", period.Closing, true},
				} {
					item := widgets.Description{Term: kit.Msg("web.accounts.match." + line.key)}
					if m.debt && line.balance {
						item.Value = kit.Lit(debtBalance(ctx, true, line.amount, true, true))
					} else {
						item.Content = func(ctx context.Context) h.Node {
							return design.Amount(ctx, design.AmountOpts{Value: line.amount})
						}
					}
					items = append(items, item)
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

func (m *match) discard() {
	m.do.Run(design.RunOpts{
		Do:   func(ctx context.Context) (kernel.Receipt, error) { return m.page.area.DiscardStatement(ctx, m.id) },
		Done: kit.Msg("web.accounts.match.discarded"), Then: func(kernel.Receipt) { m.page.back() },
	})
}
