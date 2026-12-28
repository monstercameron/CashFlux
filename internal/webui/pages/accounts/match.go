// SPDX-License-Identifier: MIT

package accounts

import (
	"context"
	"strconv"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// The steps of matching an account with its statement.
const (
	stepStatement = iota
	stepTick
	stepFinish
)

// match is one time of comparing an account with its statement. The kernel keeps everything from the
// first step on, so that closing the drawer loses nothing.
type match struct {
	page *page
	id   string
	debt bool
	now  rx.Getter[accounts.Reconciliation]
	step *rx.Signal[int]
	do   *design.Command
}

func (p *page) matching(ctx context.Context, start accounts.Reconciliation) h.Node {
	open := p.follow(ctx)
	check, _ := p.check(rx.Untracked(), start.AccountID)
	m := &match{
		page: p, id: start.AccountID, debt: check.Debt, do: design.NewCommand(ctx),
		now: func(t *rx.Track) accounts.Reconciliation { return open(t).match },
		step: design.Remembered(ctx, "step", func() *rx.Signal[int] {
			if start.Resumed && start.Compared {
				return rx.New(stepTick)
			}
			return rx.New(stepStatement)
		}),
	}
	return design.Stepper(ctx, widgets.StepperOpts{
		Common: kit.Common{ID: "match"}, Label: kit.Msg("web.accounts.match"), Value: m.step, NoActions: true, Compact: widgets.StepperCompactNarrow, Steps: []widgets.Step{
			{Title: kit.Msg("web.accounts.match.one"), Body: m.statement, Done: func(t *rx.Track) bool { return m.step.Get(t) > stepStatement }},
			{Title: kit.Msg("web.accounts.match.two"), Body: m.ticking, Done: func(t *rx.Track) bool { return m.step.Get(t) > stepTick }},
			{Title: kit.Msg("web.accounts.match.three"), Body: m.ending},
		},
	})
}

// statementDay names a statement. It is always written in full, because "the statement of yesterday"
// is not what anybody calls it.
func statementDay(day time.Time) string { return design.DaySaid(day, design.DayFull) }

// statement asks for what the statement says, and shows the ones before it.
func (m *match) statement(ctx context.Context) h.Node {
	return widgets.Stack(ctx, widgets.StackOpts{Items: []func(context.Context) h.Node{
		func(context.Context) h.Node {
			return h.If(func(t *rx.Track) bool { return len(m.now(t).History) > 0 }, func(ctx context.Context) h.Node {
				return quiet(func(t *rx.Track) string {
					history := m.now(t).History
					if len(history) == 0 {
						return ""
					}
					return i18n.T(ctx, "web.accounts.match.through", i18n.Str("day", statementDay(history[0].Day)))
				})
			})
		},
		m.statementForm,
		func(context.Context) h.Node {
			return h.If(func(t *rx.Track) bool { return len(m.now(t).History) > 0 }, m.past)
		},
	}})
}

func (m *match) statementForm(ctx context.Context) h.Node {
	return design.Anew(ctx, m.now, func(a, b accounts.Reconciliation) bool {
		return a.Currency == b.Currency && design.Same(a.Statement, b.Statement)
	}, m.reading)
}

func (m *match) reading(ctx context.Context, now accounts.Reconciliation) h.Node {
	start := reading{Way: owedWay, Day: now.Statement.Day}
	if balance := now.Statement.Balance; balance != nil {
		amount := *balance
		switch {
		case m.debt && amount.IsNegative():
			amount = negOf(amount)
		case m.debt && amount.IsPositive():
			start.Way = favorWay
		}
		start.Amount = &amount
	}
	next, kept := stepTick, false
	return design.Editor(ctx, design.EditorOpts[reading]{
		Initial: start, SaveLabel: kit.Msg("web.accounts.match.next"),
		Close: func() {
			if kept {
				m.step.Set(next)
				return
			}
			m.page.close()
		},
		Save: func(ctx context.Context, r reading) (kernel.Receipt, error) {
			receipt, err := m.page.area.KeepStatement(ctx, m.id, accounts.Statement{Balance: r.Amount, Owed: m.debt && r.Way == owedWay, Day: r.Day})
			if err != nil {
				return receipt, err
			}
			kept = true
			if result, err := m.page.area.Reconciliation(ctx, m.id, nil); err == nil && result.Matches {
				next = stepFinish
			}
			return receipt, nil
		},
		Fields: func(form *validate.TypedForm[reading]) []widgets.FormField[reading] {
			out := []widgets.FormField[reading]{
				design.DayInput(form, widgets.Field{Name: "day", Label: kit.Msg("web.accounts.match.day"), Required: true},
					func(r reading) time.Time { return r.Day }, func(r *reading, v time.Time) { r.Day = v }),
				design.AmountInput(form, widgets.Field{Name: "balance", Label: kit.Msg("web.accounts.match.balance"), Required: true},
					func(r reading) *money.Money { return r.Amount }, func(r *reading, v *money.Money) { r.Amount = v }, func(reading) string { return now.Currency }),
			}
			if m.debt {
				out = append(out, design.ChoiceInput(form, widgets.Field{Name: "way", Label: kit.Msg("web.accounts.check.way")},
					func(r reading) string { return r.Way }, func(r *reading, v string) { r.Way = v }, ways()))
			}
			return out
		},
	})
}

// past lists the statements before. Only the latest can be taken back into work.
func (m *match) past(ctx context.Context) h.Node {
	return kit.Disclosure(ctx, kit.DisclosureOpts{
		Common: kit.Common{ID: "past"}, Quiet: true, Summary: kit.Msg("web.accounts.match.past"),
		Body: func(ctx context.Context) h.Node {
			return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.accounts.match.past"), Plain: true, Rows: func(t *rx.Track) []design.Row {
				now := m.now(t)
				var out []design.Row
				for i, past := range now.History {
					row := design.Row{ID: strconv.Itoa(i), Title: design.DateText(past.Day, design.DayFull), Total: &kernel.Total{Amount: past.Balance}}
					if past.Forced {
						row.Facts = []design.Fact{{Text: i18n.T(ctx, "web.accounts.match.off", i18n.Str("amount", design.AmountText(past.Difference.Abs()))), Tone: design.Watch}}
					}
					if i == 0 && now.CanEdit {
						row.Actions = []widgets.Action{{ID: "reopen", Label: kit.Msg("web.accounts.match.reopen"), Variant: kit.Outline, OnClick: func() { m.reopen(past.Day) }}}
					}
					out = append(out, row)
				}
				return out
			}})
		},
	})
}

func (m *match) reopen(day time.Time) {
	m.do.Run(design.RunOpts{
		Do: func(ctx context.Context) (kernel.Receipt, error) {
			return m.page.area.ReopenReconciliation(ctx, m.id, day)
		},
		Done: kit.Msg("web.accounts.match.reopened"), Then: func(kernel.Receipt) { m.step.Set(stepTick) },
	})
}

// status is where the comparison stands. It takes the focus when its step opens so screen readers
// announce it without competing with the page-level live region.
func (m *match) status(ctx context.Context, text func(context.Context, accounts.Reconciliation) string) h.Node {
	return h.P(ds.Prose, h.Attr("tabindex", "-1"),
		h.OnMount(func(_ context.Context, el *h.ElRef) { rx.After(ctx, 0, el.Focus) }),
		h.Text(func(t *rx.Track) string { return text(ctx, m.now(t)) }))
}

// gap says how far the ticked transactions are from the statement. For a debt it says who owes more,
// because "less" of a debt could mean either. With nothing to tick the difference is one to CashFlux.
func (m *match) gap(ctx context.Context, now accounts.Reconciliation, what string) string {
	if len(now.Ticked)+len(now.Open) == 0 {
		what = "bare"
	}
	key := what + ".more"
	if now.Difference.IsNegative() {
		key = what + ".less"
	}
	if m.debt {
		key += ".debt"
	}
	return i18n.T(ctx, "web.accounts.match."+key, i18n.Str("amount", design.AmountText(now.Difference.Abs())))
}

func (m *match) matched(ctx context.Context, now accounts.Reconciliation) string {
	return i18n.T(ctx, "web.accounts.match.ok", design.Named("account", now.Account), i18n.Str("day", statementDay(now.Statement.Day)))
}

// buttons stand at the end of a step.
func (m *match) buttons(ctx context.Context, items ...func(context.Context) h.Node) h.Node {
	back := func(ctx context.Context) h.Node {
		return design.Button(ctx, kit.ButtonOpts{
			Common: kit.Common{ID: "back"}, Label: kit.Msg("web.accounts.match.back"), Variant: kit.Ghost, OnClick: func() { m.step.Update(func(step int) int { return step - 1 }) },
		})
	}
	return widgets.Stack(ctx, widgets.StackOpts{Row: true, Wrap: true, Between: true, Gap: widgets.GapSM, Items: append([]func(context.Context) h.Node{back}, items...)})
}
