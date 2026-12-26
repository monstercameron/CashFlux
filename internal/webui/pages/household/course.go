// SPDX-License-Identifier: MIT

package household

import (
	"context"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// peopleAndMonth is the list of people, and beside it how their month went so far. A month in which
// nothing came in or went out has no picture.
func (p *page) peopleAndMonth(ctx context.Context, now rx.Getter[household.Page]) h.Node {
	return h.IfElse(func(t *rx.Track) bool { return now(t).Course != nil }, func(ctx context.Context) h.Node {
		return design.Pair(ctx,
			func(ctx context.Context) h.Node { return p.people(ctx, now) },
			func(ctx context.Context) h.Node { return course(ctx, now) })
	}, func(ctx context.Context) h.Node { return p.people(ctx, now) })
}

// course draws what each person brought in above the line and what they spent below it, day by day.
func course(ctx context.Context, page rx.Getter[household.Page]) h.Node {
	now := func(t *rx.Track) household.Course {
		if c := page(t).Course; c != nil {
			return *c
		}
		return household.Course{}
	}
	bands := func(side string, amounts func(household.CoursePart) []money.Money) rx.Getter[[]design.TimeBand] {
		return func(t *rx.Track) []design.TimeBand {
			parts := now(t).Parts
			out := make([]design.TimeBand, len(parts))
			for i, part := range parts {
				key, who := "web.household.course."+side, part.Who.Name
				if part.Who.ID == "" {
					key += ".nobody"
				}
				// A person has the same colour on both sides of the line.
				out[i] = design.TimeBand{ID: side + "-" + part.Who.ID, Name: i18n.T(ctx, key, i18n.Str("name", who)), Amounts: amounts(part), Ink: design.Ink(i%8 + 1)}
			}
			return out
		}
	}
	return design.Showpiece(ctx, design.ShowpieceOpts{
		ID:    "course",
		Title: kit.Fn(func(t *rx.Track) string { return left(ctx, now(t).Kept) }),
		Note: func(t *rx.Track) []design.Sentence {
			missing := now(t).Missing
			if len(missing) == 0 {
				return nil
			}
			return []design.Sentence{design.Say("web.household.course.missing", design.Word("currencies", strings.Join(missing, i18n.T(ctx, "web.household.sep"))))}
		},
		Picture: design.BandsPicture(design.BandsOpts{
			Line: func(t *rx.Track) []design.DayAmount {
				c := now(t)
				out := make([]design.DayAmount, len(c.Days))
				for i, day := range c.Days {
					out[i] = design.DayAmount{Day: day, Amount: c.Kept[i]}
				}
				return out
			},
			LineName: kit.Msg("web.household.course.kept"),
			Bands:    bands("in", func(part household.CoursePart) []money.Money { return part.In }),
			Below:    bands("out", func(part household.CoursePart) []money.Money { return part.Out }),
		}),
	})
}

// left says what the month leaves so far.
func left(ctx context.Context, kept []money.Money) string {
	if len(kept) == 0 {
		return ""
	}
	last := kept[len(kept)-1]
	key := "web.household.course.even"
	switch {
	case last.IsPositive():
		key = "web.household.course.left"
	case last.IsNegative():
		key = "web.household.course.over"
	}
	abs, err := last.AbsChecked()
	if err != nil {
		return ""
	}
	return i18n.T(ctx, key, i18n.Str("amount", design.AmountText(abs)))
}
