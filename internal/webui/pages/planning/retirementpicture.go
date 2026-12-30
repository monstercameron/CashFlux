// SPDX-License-Identifier: MIT

package planning

import (
	"context"
	"strconv"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/planning"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// savings is the line of the savings, up to the end of work and after it, with the fields above it.
func savings(value rx.Getter[planning.Retirement], control func(context.Context) h.Node) func(context.Context) h.Node {
	return func(ctx context.Context) h.Node {
		return design.Showpiece(ctx, design.ShowpieceOpts{
			ID: "savings", Title: kit.Fn(func(t *rx.Track) string { return savingsTitle(ctx, value(t)) }), Control: control,
			Picture: design.LinePicture(design.LineOpts{
				Whole:     true,
				Line:      func(t *rx.Track) []design.DayAmount { return firstDay(value(t).Years) },
				Expected:  func(t *rx.Track) []design.DayAmount { return laterDays(value(t).Years) },
				Range:     func(t *rx.Track) []design.DayRange { return likelyDays(value(t)) },
				RangeName: kit.Msg("web.planning.old.likely"),
				Mark:      func(t *rx.Track) *design.LineMark { return stopMark(ctx, value(t)) },
				Other: func(t *rx.Track) []design.DayAmount {
					if lower := value(t).Lower; lower != nil {
						return design.DayAmounts(lower.Years)
					}
					return nil
				},
				Name: kit.Fn(func(t *rx.Track) string { return growing(ctx, value(t).Used.Return) }),
				OtherName: kit.Fn(func(t *rx.Track) string {
					if lower := value(t).Lower; lower != nil {
						return growing(ctx, &lower.Return)
					}
					return ""
				}),
			}),
			Note:    func(t *rx.Track) []design.Sentence { return savingsNote(value(t)) },
			Empty:   &widgets.EmptyOpts{Title: kit.Msg("web.planning.old.empty"), HeadingLevel: 3},
			IsEmpty: func(t *rx.Track) bool { return len(value(t).Years) == 0 },
		})
	}
}

func growing(ctx context.Context, rate *int) string {
	if rate == nil {
		return ""
	}
	return msg(ctx, "old.at", i18n.Str("percent", design.Percent(*rate)))
}

func likelyDays(v planning.Retirement) []design.DayRange {
	if len(v.Likely) == 0 || len(v.Likely) != len(v.Years) {
		return nil
	}
	out := make([]design.DayRange, len(v.Likely))
	for i, r := range v.Likely {
		out[i] = design.DayRange{Day: v.Years[i].Day, From: r.From, To: r.To}
	}
	return out
}

func savingsNote(v planning.Retirement) []design.Sentence {
	var out []design.Sentence
	if v.Lower != nil && v.Used.Return != nil {
		out = append(out, say("old.between", design.Word("low", design.Percent(v.Lower.Return)), design.Word("percent", design.Percent(*v.Used.Return))))
	}
	if len(v.Likely) > 0 && len(v.Likely) == len(v.Years) {
		out = append(out, say("old.likely.note"))
	}
	return append(out, say("old.chart"))
}

// savingsTitle says whether the savings become what it takes, with the amount that is marked on the line.
func savingsTitle(ctx context.Context, v planning.Retirement) string {
	switch {
	case v.Needed == nil, v.Used.Year == nil, v.Used.Return == nil:
		return msg(ctx, "old.growing")
	case v.Reach == planning.ReachLater:
		return msg(ctx, "old.reach.later", i18n.Str("amount", whole(*v.Needed)), i18n.Str("percent", design.Percent(*v.Used.Return)),
			i18n.Str("end", whole(v.End)), i18n.Str("year", strconv.Itoa(*v.Used.Year)))
	}
	return msg(ctx, "old.reach."+string(v.Reach), i18n.Str("amount", whole(*v.Needed)))
}

// stopMark is the end of work on the line.
func stopMark(ctx context.Context, v planning.Retirement) *design.LineMark {
	if v.Used.Year == nil || v.WorkEnds.IsZero() {
		return nil
	}
	return &design.LineMark{Day: v.WorkEnds, Text: msg(ctx, "old.mark", i18n.Str("amount", whole(v.End)), i18n.Str("year", strconv.Itoa(*v.Used.Year)))}
}
