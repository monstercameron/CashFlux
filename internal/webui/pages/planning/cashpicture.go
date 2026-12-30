// SPDX-License-Identifier: MIT

package planning

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/kernel/planning"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// cashAhead is the picture of the view: the cash day by day, what makes it rise and fall, what should
// always be there, and dotted what is left of it with everyday spending.
func (p *planner) cashAhead(ctx context.Context, cash rx.Getter[planning.Cash]) h.Node {
	return design.Showpiece(ctx, design.ShowpieceOpts{
		ID:    "cash",
		Title: kit.Fn(func(t *rx.Track) string { return cashTitle(ctx, cash(t)) }),
		Control: func(ctx context.Context) h.Node {
			return p.segmented(ctx, daysKey, "web.planning.days", "60", "30", "60", "90")
		},
		Picture: design.LinePicture(design.LineOpts{
			Start: func(t *rx.Track) money.Money { return cash(t).Start.Amount },
			Line:  func(t *rx.Track) []design.DayAmount { return design.DayAmounts(cash(t).Days) },
			Keep:  func(t *rx.Track) money.Money { return kept(cash(t)) },
			Mark:  func(t *rx.Track) *design.LineMark { return cashMark(ctx, cash(t)) },
			Drops: func(t *rx.Track) []design.LineDrop { return drops(ctx, cash(t).Today, cash(t).Moves) },
			Name: kit.Fn(func(t *rx.Track) string {
				if len(cash(t).DaysWithEveryday) == 0 {
					return ""
				}
				return msg(ctx, "cash.scheduled")
			}),
			Other: func(t *rx.Track) []design.DayAmount { return design.DayAmounts(cash(t).DaysWithEveryday) },
			OtherName: kit.Fn(func(t *rx.Track) string {
				if len(cash(t).DaysWithEveryday) == 0 {
					return ""
				}
				return msg(ctx, "cash.with")
			}),
			Says: func(t *rx.Track, day time.Time) string { // the first day ends tonight, which is not what there is now
				c := cash(t)
				var notes []string
				if day.Equal(c.Today) {
					notes = append(notes, msg(ctx, "cash.tonight"))
				}
				if len(c.DaysWithEveryday) > 0 {
					notes = append(notes, msg(ctx, "cash.scheduled"))
				}
				return strings.Join(notes, ", ")
			},
			Today: func(t *rx.Track) time.Time { return cash(t).Today },
		}),
		ChooseLabel: kit.Msg("web.planning.cash.open"),
		CanChoose:   func(id string) bool { return !dueOn(cash(rx.Untracked()), id).IsZero() },
		Choose: func(id string) {
			p.rc.Navigate(billsPage + "?view=calendar&day=" + dueOn(cash(rx.Untracked()), id).Format(time.DateOnly))
		},
		Note: func(t *rx.Track) []design.Sentence {
			if keep := cash(t).Keep; keep != nil {
				return []design.Sentence{say("cash.kept", design.Word("amount", design.AmountText(*keep)))}
			}
			return nil
		},
	})
}

func cashTitle(ctx context.Context, c planning.Cash) string {
	if c.State == planning.CashRunsOut {
		return msg(ctx, "cash.runsOut", i18n.Str("day", design.OnDay(ctx, c.Trouble.Day, c.Today)))
	}
	return msg(ctx, "cash.ends", i18n.Str("day", design.Day(ctx, c.To, c.Today)), i18n.Str("amount", whole(c.End)))
}

// kept is the amount to keep, zero without one.
func kept(c planning.Cash) money.Money {
	if c.Keep == nil {
		return money.Zero(c.Start.Amount.Currency)
	}
	return *c.Keep
}

// cashMark is the day the answer is about.
func cashMark(ctx context.Context, c planning.Cash) *design.LineMark {
	key, at, tone := "cash.mark", c.Trouble, design.Watch
	switch c.State {
	case planning.CashRunsOut:
		key, tone = "cash.mark.short", design.Bad
	case planning.CashLasts:
		key, at, tone = "cash.mark.low", c.Low, design.Plain
	}
	return &design.LineMark{Day: at.Day, Tone: tone, Text: msg(ctx, key, i18n.Str("amount", whole(at.Amount)), i18n.Str("day", design.OnDay(ctx, at.Day, c.Today)))}
}

// drops are what comes in and goes out. What is still open from before counts today.
func drops(ctx context.Context, today time.Time, moves []planning.CashMove) []design.LineDrop {
	out := make([]design.LineDrop, len(moves))
	for i, move := range moves {
		out[i] = design.LineDrop{Day: move.Day, Name: move.Name, Amount: move.Amount, Comes: move.Amount.IsPositive()}
		if move.Day.Before(today) {
			out[i].Day = today
		}
		if move.Overdue {
			out[i].Name = msg(ctx, "cash.late", design.Named("name", move.Name))
		}
	}
	return out
}

// dueOn returns the day a part of the picture stands for when something on the list of bills is
// due on it, else zero.
func dueOn(c planning.Cash, part string) time.Time {
	i := slices.IndexFunc(c.Moves, func(move planning.CashMove) bool {
		return move.ItemID != "" && !move.Day.Before(c.Today) && move.Day.Format("20060102") == part
	})
	if i < 0 {
		return time.Time{}
	}
	return c.Moves[i].Day
}
