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
	m := &match{
		page: p, id: start.AccountID, debt: start.Debt, do: design.NewCommand(ctx),
		now: func(t *rx.Track) accounts.Reconciliation { return open(t).match },
		step: design.Remembered(ctx, "step", func() *rx.Signal[int] {
			if start.Resumed && start.Compared {
				return rx.New(stepTick)
			}
			return rx.New(stepStatement)
		}),
	}
	m.startsOverWithOthers(ctx, start.Compared)
	return design.Stepper(ctx, widgets.StepperOpts{
		Common: kit.Common{ID: "match"}, Label: kit.Msg("web.accounts.match"), Value: m.step, NoActions: true, Compact: widgets.StepperCompactNarrow, Steps: []widgets.Step{
			{Title: kit.Msg("web.accounts.match.one"), Body: m.statement, Done: func(t *rx.Track) bool { return m.step.Get(t) > stepStatement }},
			{Title: kit.Msg("web.accounts.match.two"), Body: m.ticking, Done: func(t *rx.Track) bool { return m.step.Get(t) > stepTick }},
			{Title: kit.Msg("web.accounts.match.three"), Body: m.ending},
		},
	})
}

// startsOverWithOthers asks for the statement again when somebody finished it or took it back on another device: the later
// steps have nothing to compare then. After a finish of its own the drawer closes.
func (m *match) startsOverWithOthers(ctx context.Context, compared bool) {
	rx.WatchSync(ctx, func(t *rx.Track) {
		now := m.now(t).Compared
		if compared && !now && !m.do.IsBusy(rx.Untracked()) {
			m.step.Set(stepStatement)
		}
		compared = now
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
		func(ctx context.Context) h.Node {
			return h.If(func(t *rx.Track) bool { return m.now(t).Resumed }, func(ctx context.Context) h.Node {
				return h.Div(design.Button(ctx, kit.ButtonOpts{
					Common: kit.Common{ID: "discard-draft", Disabled: m.do.IsBusy}, Label: kit.Msg("web.accounts.match.discard"), Variant: kit.Ghost, OnClick: m.discard,
				}))
			})
		},
		func(context.Context) h.Node {
			return h.If(func(t *rx.Track) bool { return len(m.now(t).History) > 0 }, m.past)
		},
	}})
}

func (m *match) statementForm(ctx context.Context) h.Node {
	return design.Anew(ctx, m.now, func(a, b accounts.Reconciliation) bool {
		return a.Currency == b.Currency && design.Same(a.Statement, b.Statement) &&
			(a.Statement.Balance != nil || !m.debt || debtWay(a.Today) == debtWay(b.Today))
	}, m.reading)
}

func (m *match) reading(ctx context.Context, now accounts.Reconciliation) h.Node {
	way := owedWay
	if m.debt {
		way = debtWay(now.Today)
	}
	start := reading{Reading: accounts.Reading{Amount: now.Statement.Balance, Day: now.Statement.Day}, Way: way}
	if typed, err := now.Statement.AsTyped(); m.debt && err == nil && typed.Balance != nil {
		start.Amount = typed.Balance
		start.Way = debtWay(*now.Statement.Balance)
	}
	next, kept := stepTick, false
	return design.Editor(ctx, design.EditorOpts[reading]{
		Initial: start, SaveLabel: kit.Msg("web.accounts.match.next"), GoesOn: true,
		Close: func() {
			if kept {
				m.step.Set(next)
				return
			}
			m.page.back()
		},
		Save: func(ctx context.Context, r reading) (kernel.Receipt, error) {
			if err := unsignedDebt(m.debt, "balance", r.Amount); err != nil {
				return kernel.Receipt{}, err
			}
			receipt, err := m.page.area.KeepStatement(ctx, m.id, accounts.Statement{Balance: r.Amount, Owed: m.debt && r.Way == owedWay, Day: r.Day})
			if err != nil {
				return receipt, err
			}
			kept = true
			if result, err := m.page.area.Reconciliation(ctx, m.id, nil); err == nil && result.ReadyToFinish() {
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
					amount := past.Balance
					var facts []design.Fact
					if m.debt {
						amount = absMoney(amount)
						if fact, ok := debtSideFact(ctx, past.Balance); ok {
							facts = append(facts, fact)
						}
					}
					if past.Forced {
						facts = append(facts, design.Fact{Text: i18n.T(ctx, "web.accounts.match.off", i18n.Str("amount", design.AmountText(absMoney(past.Difference)))), Tone: design.Watch})
					}
					row := design.Row{ID: strconv.Itoa(i), Title: design.DateText(past.Day, design.DayFull), Total: &kernel.Total{Amount: amount}, Facts: facts}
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

// gap says how far the ticked transactions are from the statement. With nothing to tick the difference is one to
// CashFlux.
func (m *match) gap(ctx context.Context, now accounts.Reconciliation, what string) string {
	if len(now.Ticked)+len(now.Open) == 0 {
		what = "bare"
	}
	by := now.Shift()
	if by.Kind == accounts.NoShift { // the statement was taken back meanwhile
		return ""
	}
	return i18n.T(ctx, "web.accounts.match."+what+"."+string(by.Kind), i18n.Str("amount", design.AmountText(by.Amount)))
}

func (m *match) matched(ctx context.Context, now accounts.Reconciliation) string {
	return i18n.T(ctx, "web.accounts.match.ok", design.Named("account", accountName(ctx, now.Account)), i18n.Str("day", statementDay(now.Statement.Day)))
}

// matchNotice says what finishing changes, or reminds the person when unticked transactions up to
// the statement day are still open even though the balances match.
func (m *match) matchNotice(ctx context.Context, now accounts.Reconciliation) string {
	if !now.Matches {
		return ""
	}
	if note := m.afterChange(ctx, now.AfterFinish()); note != "" {
		return note
	}
	if len(now.Open) > 0 {
		return design.Plural(ctx, "web.accounts.match.openLeft", len(now.Open))
	}
	return ""
}

// afterChange words how finishing a statement changes today's balance, or returns empty when unchanged.
func (m *match) afterChange(ctx context.Context, effect accounts.AfterEffect) string {
	arg := i18n.Str("amount", design.AmountText(effect.Standing.Amount))
	shape := "holds"
	switch effect.Standing.Kind {
	case accounts.InFavor:
		shape = "favor"
	case accounts.Owes:
		shape = "owes"
	case accounts.BelowZero:
		shape = "overdrawn"
	}
	switch effect.Reason {
	case accounts.AfterOpen:
		return design.Plural(ctx, "web.accounts.match.after."+shape+".open", effect.Open, arg)
	case accounts.AfterReplaced:
		return i18n.T(ctx, "web.accounts.match.after."+shape+".replaced", arg)
	case accounts.AfterInterest:
		return debtInterest(ctx, effect.InterestMonths, effect.Standing.Kind == accounts.InFavor, effect.Standing.Amount)
	default:
		return ""
	}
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
