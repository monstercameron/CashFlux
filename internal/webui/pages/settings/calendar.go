// SPDX-License-Identifier: MIT

package settings

import (
	"context"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

func (p *page) calendar(ctx context.Context) h.Node {
	data := design.Read(ctx, p.area.Calendar)
	top := section{viewOnly: func(t *rx.Track) bool { now, ok := data.Get(t); return ok && !now.CanEdit }}
	return top.draw(ctx, design.Load(ctx, design.LoadOpts[settings.Calendar]{Data: data, Lines: 6, View: p.days}))
}

func (p *page) days(ctx context.Context, now rx.Getter[settings.Calendar]) h.Node {
	week := p.pick("week", func(t *rx.Track) string { return string(now(t).WeekStart) },
		fixed(options("web.settings.week.", string(settings.WeekSunday), string(settings.WeekMonday), string(settings.WeekSaturday))...),
		func(ctx context.Context, day string) (kernel.Receipt, error) {
			return p.area.SetWeekStart(ctx, settings.WeekStart(day))
		}).helped()
	all := []control{week, p.dateStyle(now), p.payday(now)}
	for i := range all {
		all[i].can = func(t *rx.Track) bool { return now(t).CanEdit }
	}
	return controls(ctx, kit.Text{}, all...)
}

// dateWithName is the style that has the name of the month. The kernel writes its example in English, so the
// page writes it in the language of the app, as it does with every other day.
const dateWithName settings.DateStyle = "long"

// dateStyle is the household default for formatting dates. A member can still pick their own on Household.
func (p *page) dateStyle(now rx.Getter[settings.Calendar]) control {
	return p.pick("dateStyle", func(t *rx.Track) string { return string(now(t).DateStyle) },
		func(_ context.Context, t *rx.Track) []kit.Option {
			calendar := now(t)
			out := make([]kit.Option, len(calendar.DateStyles))
			for i, each := range calendar.DateStyles {
				example := each.Example
				if each.Style == dateWithName {
					example = design.DateWords(calendar.Today, design.DayFull)
				}
				out[i] = kit.Option{Value: string(each.Style), Label: kit.Msg("web.settings.dateStyle."+string(each.Style), i18n.Str("example", example))}
			}
			return out
		},
		func(ctx context.Context, style string) (kernel.Receipt, error) {
			return p.area.SetDateStyle(ctx, settings.DateStyle(style))
		}).helped()
}

// payday is a day somebody was paid on, which budgets of two weeks count from.
func (p *page) payday(now rx.Getter[settings.Calendar]) control {
	return control{
		key: "payday",
		reading: func(ctx context.Context, t *rx.Track) string {
			if day := now(t).Payday; !day.IsZero() {
				return design.DayAlone(ctx, day, now(t).Today)
			}
			return kit.Msg("web.settings.payday.none").Getter(ctx)(t)
		},
		draw: func(ctx context.Context, common kit.Common) h.Node {
			value, change := saved(ctx, p, func(t *rx.Track) string { return dayValue(now(t).Payday) }, func(ctx context.Context, day string) (kernel.Receipt, error) {
				parsed, err := time.Parse(time.DateOnly, day)
				if day != "" && err != nil {
					return kernel.Receipt{}, err
				}
				return p.area.SetPayday(ctx, parsed)
			})
			return kit.DateField(ctx, kit.DateFieldOpts{Common: common, Clearable: true, Value: value, OnChange: change})
		},
	}.helped()
}

func dayValue(day time.Time) string {
	if day.IsZero() {
		return ""
	}
	return day.Format(time.DateOnly)
}
