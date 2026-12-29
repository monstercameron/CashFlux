// SPDX-License-Identifier: MIT

package recurring

import (
	"context"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/a11y"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// control stands above the line: first which bill to try, then the slider for its day.
func (tr *trial) control(ctx context.Context) h.Node {
	return h.Key(func(t *rx.Track) int { _, now, _ := tr.loaded(t); return len(now.moves) }, func(ctx context.Context, stops int) h.Node {
		if stops == 0 {
			return tr.choose(ctx)
		}
		return h.Div(h.Attr("tabindex", "-1"),
			h.OnMount(func(_ context.Context, el *h.ElRef) {
				el.ScrollIntoView(h.ScrollOpts{Block: "start"})
				rx.After(ctx, 0, el.Focus)
			}),
			widgets.Stack(ctx, widgets.StackOpts{Items: []func(context.Context) h.Node{
				func(ctx context.Context) h.Node {
					return design.WhatIf(ctx, design.WhatIfOpts{
						ID: "day", Value: tr.stop, Stops: stops,
						Label: kit.Fn(func(t *rx.Track) string {
							due, _, _ := tr.loaded(t)
							return i18n.T(ctx, "web.recurring.try.when", design.Named("name", due.Name))
						}),
						Format: func(t *rx.Track, i int) string {
							_, now, _ := tr.loaded(t)
							if i >= len(now.moves) {
								return ""
							}
							return design.DayStarts(ctx, now.moves[i].Day, design.Today(ctx))
						},
						Says: func(t *rx.Track) []design.Sentence { return tr.says(ctx, t) },
						Settled: func(int) {
							day := ""
							if _, moved, ok := tr.moved(rx.Untracked()); ok {
								day = moved.Day.Format(time.DateOnly)
							}
							tr.page.show(map[string]string{onKey: day})
						},
					})
				},
				func(ctx context.Context) h.Node {
					return h.Div(h.Aria("live", "polite"), says(ctx, func(t *rx.Track) []design.Sentence { return tr.notes(ctx, t) }))
				},
				tr.actions,
			}}))
	})
}

// choose offers the bills on the line, and says when the days of the chosen one could not be read.
func (tr *trial) choose(ctx context.Context) h.Node {
	names := func(t *rx.Track) string {
		text := ""
		for _, due := range tr.page.now(t).tryable() {
			text += keyOf(due) + due.Name + "\n"
		}
		return text
	}
	failed := func(t *rx.Track) string {
		if now, _ := tr.data.Get(t); now.err != nil && tr.page.now(t).tried(now.of) != nil {
			return design.Use(ctx).Problem(now.err)
		}
		return ""
	}
	return h.Fragment(
		h.Key(failed, func(ctx context.Context, problem string) h.Node {
			if problem == "" {
				return h.Fragment()
			}
			return design.Notice(ctx, widgets.AlertOpts{Tone: widgets.ToneDanger, Live: true, Text: kit.Lit(problem)})
		}),
		h.Key(names, func(ctx context.Context, bills string) h.Node {
			if bills == "" {
				return h.Fragment()
			}
			s := tr.page.data.Peek()
			var items []widgets.MenuEntry
			for _, due := range s.tryable() {
				items = append(items, widgets.MenuEntry{ID: keyOf(due), OnSelect: func() { tr.page.try(due, router.WithScroll(false)) },
					Label: kit.Msg("web.recurring.try.bill", design.Named("name", due.Name), i18n.Str("day", design.Day(ctx, due.Day, s.Today)))})
			}
			return design.Menu(ctx, widgets.MenuOpts{Common: kit.Common{ID: "try", Size: kit.SizeSm}, Label: kit.Msg("web.recurring.try"), Variant: kit.Outline, Placement: a11y.BottomEnd, Items: items})
		}))
}

// says is what the day under the thumb does to the lowest point. It stands above the slider on a phone,
// so it is never longer than two lines there: otherwise the slider would move under the finger.
func (tr *trial) says(ctx context.Context, t *rx.Track) []design.Sentence {
	due, moved, other := tr.moved(t)
	if !other {
		return []design.Sentence{design.Say("web.recurring.try.start", design.Word("name", due.Name))}
	}
	s := tr.page.now(t)
	key, tone := "web.recurring.try.same", design.Plain
	switch {
	case moved.Gain.IsPositive():
		key, tone = "web.recurring.try.higher", design.Good
	case moved.Gain.IsNegative():
		key, tone = "web.recurring.try.lower", design.Bad
	}
	return []design.Sentence{design.Say(key, design.Figure("gain", size(moved.Gain), tone),
		design.Word("low", design.AmountText(moved.Low.Amount)), design.Word("when", design.OnDay(ctx, moved.Low.Day, s.Today)))}
}

// notes stand under the slider: whether the money lasts, whether the day is late, and that nothing has
// changed so far.
func (tr *trial) notes(ctx context.Context, t *rx.Track) []design.Sentence {
	due, moved, other := tr.moved(t)
	if !other {
		return []design.Sentence{design.Say("web.recurring.try.until")}
	}
	s := tr.page.now(t)
	var out []design.Sentence
	switch before, after := s.Opening.Case == recurring.CaseRunsOut, moved.Case == recurring.CaseRunsOut; {
	case before && !after:
		out = append(out, design.Say("web.recurring.try.enough"))
	case !before && after:
		out = append(out, design.Say("web.recurring.try.short"))
	}
	switch {
	case due.PaidByBiller:
		out = append(out, design.Say("web.recurring.move.ask"))
	case moved.Day.After(due.Named()):
		out = append(out, design.Say(design.Passed("web.recurring.try.late", due.Named(), s.Today), design.Word("day", design.Day(ctx, due.Named(), s.Today))))
	}
	return append(out, design.Say("web.recurring.try.only"))
}

// actions are what can follow: the payment moves to that day, a to-do to see to it, or back to the plan.
func (tr *trial) actions(ctx context.Context) h.Node {
	return widgets.Stack(ctx, widgets.StackOpts{Row: true, Wrap: true, Items: []func(context.Context) h.Node{
		func(ctx context.Context) h.Node {
			return h.If(tr.mayMove, func(ctx context.Context) h.Node {
				return design.Button(ctx, kit.ButtonOpts{Common: kit.Common{ID: "try-move", Size: kit.SizeSm}, Label: kit.Msg("web.recurring.try.move"), Variant: kit.Secondary, Busy: tr.page.do.IsBusy, OnClick: func() {
					due, moved, _ := tr.moved(rx.Untracked())
					tr.page.move(ctx, due, moved.Day, "web.recurring.did.moved", func(kernel.Receipt) { tr.leave() })
				}})
			})
		},
		func(ctx context.Context) h.Node {
			canEdit := func(t *rx.Track) bool { _, _, other := tr.moved(t); return other && tr.page.now(t).CanEdit }
			return h.If(canEdit, func(ctx context.Context) h.Node {
				return design.Button(ctx, kit.ButtonOpts{Common: kit.Common{ID: "try-todo", Size: kit.SizeSm}, Label: kit.Msg("web.recurring.check.todo"), Variant: kit.Outline, OnClick: func() {
					due, moved, _ := tr.moved(rx.Untracked())
					key := "web.recurring.todo.pay"
					if due.PaidByBiller {
						key = "web.recurring.todo.day"
					}
					tr.page.rc.Navigate(todoFor(i18n.T(ctx, key, design.Named("name", due.Name), i18n.Str("day", design.DayStored(moved.Day)))))
				}})
			})
		},
		func(ctx context.Context) h.Node {
			return design.Button(ctx, kit.ButtonOpts{Common: kit.Common{ID: "try-back", Size: kit.SizeSm}, Label: kit.Msg("web.recurring.try.back"), Variant: kit.Ghost, OnClick: tr.leave})
		},
	}})
}

func (tr *trial) leave() { tr.page.show(map[string]string{tryKey: "", wasKey: "", onKey: ""}) }
