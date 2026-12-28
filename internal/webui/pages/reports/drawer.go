// SPDX-License-Identifier: MIT

package reports

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/reports"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// The words that open a drawer besides steps and lines. A step is named by its day, month or year,
// and everything else is the id of a line.
const (
	openBasis = "sum"
	openDays  = "days"
)

// stepOf reads the name of a step, and says how long it is.
func stepOf(word string) (from time.Time, kind reports.StepKind, ok bool) {
	for layout, kind := range map[string]reports.StepKind{time.DateOnly: reports.Daily, monthLayout: reports.Monthly, yearLayout: reports.Yearly} {
		if from, err := time.Parse(layout, word); err == nil {
			return from, kind, true
		}
	}
	return time.Time{}, "", false
}

func isLine(word string) bool {
	_, _, step := stepOf(word)
	return !step && !slices.Contains([]string{"", openBasis, openDays, openCopies, openFiles, openAllOut, openAllIn, "filters", "time"}, word) // the last two are the shared drawers
}

func (r *report) opens(t *rx.Track) string { return r.rc.Query(t, design.OpenKey) }

// drawer opens on what the address names, over the page, which keeps its place.
func (r *report) drawer(ctx context.Context) h.Node {
	page := r.merged
	rx.WatchSync(ctx, func(t *rx.Track) {
		switch r.opens(t) {
		case openAllOut, openAllIn:
			r.reasonsNear.Set(true)
		case openDays:
			r.chartNear.Set(true)
		}
	})
	return design.Drawer(ctx, design.DrawerOpts{
		Key: r.opens,
		Ready: func(t *rx.Track) bool {
			word := r.opens(t)
			if word == openAllOut || word == openAllIn {
				return r.data.Ready(t) && r.reasonsReady(t)
			}
			if word == openDays {
				return r.data.Ready(t) && r.chartReady(t)
			}
			line, _ := r.line.Get(t)
			return r.data.Ready(t) && (!isLine(word) || line.id == word)
		},
		Close: func() { design.CloseDrawer(r.rc) },
		Title: func(word string) kit.Text {
			return kit.Fn(func(t *rx.Track) string { return r.drawerTitle(ctx, t, word) })
		},
		Body: func(ctx context.Context, word string, close func()) h.Node {
			_, _, step := stepOf(word)
			switch {
			case word == openBasis:
				return basis(ctx, page, close)
			case word == openDays:
				return days(ctx, page, close)
			case word == openCopies:
				return r.copies(ctx, page)
			case word == openFiles:
				return r.files(ctx, page)
			case word == openAllOut, word == openAllIn:
				return r.allLines(ctx, word == openAllIn)
			case step:
				return r.step(ctx, word, close)
			}
			return r.lineDrawer(ctx, page, close)
		},
	})
}

func (r *report) drawerTitle(ctx context.Context, t *rx.Track, word string) string {
	p, _ := r.data.Get(t)
	switch from, kind, step := stepOf(word); {
	case word == openBasis:
		return i18n.T(ctx, "web.reports.basis")
	case word == openDays:
		return i18n.T(ctx, "web.reports.days")
	case word == openCopies:
		return i18n.T(ctx, "web.reports.copies")
	case word == openFiles:
		return i18n.T(ctx, "web.reports.files")
	case word == openAllOut:
		return i18n.T(ctx, "web.reports.went")
	case word == openAllIn:
		return i18n.T(ctx, "web.reports.came")
	case step:
		return stepName(ctx, reports.Step{From: from}, kind, p.Today)
	case word == reports.FeesID:
		return i18n.T(ctx, "web.reports.know.fees")
	}
	if line, _ := r.line.Get(t); line.err == nil {
		name := lineName(ctx, line.detail.Line, wayOfID(word))
		if strings.HasSuffix(line.id, itself) {
			return name // it says what it is a part of
		}
		for _, of := range slices.Backward(line.detail.PartOf) {
			name = pair(ctx, name, lineName(ctx, of, wayOfID(of.ID)))
		}
		return name
	}
	return i18n.T(ctx, "web.reports.title")
}

// askedStep names a step of what the address asks for.
type askedStep struct {
	asked
	id string
}

// partial is the report on one step.
type partial struct {
	step reports.Step
	page reports.Page
	gone bool // nothing is in that time any more
}

// readStep reads the report on one step. The step may have fewer days than its month or year, so the
// kernel says which they are.
func (r *report) readStep(ctx context.Context, a askedStep) (partial, error) {
	view := a.view()
	page, err := r.area.Page(ctx, view)
	if err != nil {
		return partial{}, err
	}
	named := func(s reports.Step) bool { return s.ID == a.id }
	steps := page.Steps
	if !slices.ContainsFunc(steps, named) {
		table, err := r.area.Table(ctx, view)
		if err != nil {
			return partial{}, err
		}
		steps = table.Columns
	}
	i := slices.IndexFunc(steps, named)
	if i < 0 {
		return partial{}, kernel.ErrNotFound
	}
	view.Time, view.Against, view.By = reports.Time{Kind: reports.Days, From: steps[i].From, To: steps[i].To}, reports.Nothing, reports.ByCategory
	page, err = r.area.Page(ctx, view)
	return partial{step: steps[i], page: page}, err
}

// step says what came in and went out in one step of the time shown.
func (r *report) step(ctx context.Context, id string, close func()) h.Node {
	data := design.ReadBy(ctx, func(t *rx.Track) askedStep { return askedStep{r.asked(t), id} }, func(ctx context.Context, a askedStep) (partial, error) {
		found, err := r.readStep(ctx, a)
		if errors.Is(err, kernel.ErrNotFound) {
			return partial{gone: true}, nil
		}
		return found, err
	})
	return h.Key(design.Field(data, func(p partial) bool { return p.gone }), func(ctx context.Context, gone bool) h.Node {
		if gone {
			return design.Gone(ctx, close)
		}
		return design.Load(ctx, design.LoadOpts[partial]{Data: data, Lines: 6, View: func(ctx context.Context, now rx.Getter[partial]) h.Node {
			return r.stepRecord(ctx, now, close)
		}})
	})
}

func (r *report) stepRecord(ctx context.Context, now rx.Getter[partial], close func()) h.Node {
	at := now(rx.Untracked())
	_, kind, _ := stepOf(at.step.ID)
	page := func(t *rx.Track) reports.Page { return now(t).page }
	actions := []widgets.Action{{ID: "transactions", Label: kit.Msg("web.reports.transactions"), Href: transactionsIn(at.page.Span, r.sameFilters())}}
	if kind != reports.Daily {
		words := timeWords(reports.Time{Kind: map[reports.StepKind]reports.TimeKind{reports.Monthly: reports.Month, reports.Yearly: reports.Year}[kind], From: at.step.From})
		actions = append(actions, widgets.Action{ID: "only", Label: kit.Msg("web.reports.only." + string(kind)), OnClick: func() { r.show(append([]string{design.OpenKey}, timeKeys...), words) }})
	}
	return design.Record(ctx, design.RecordOpts{
		Answer: func(t *rx.Track) []design.Sentence {
			p, step, key := page(t), now(t).step, "web.reports.step.kept"
			kept := p.Kept
			if kept.IsNegative() {
				key, kept = "web.reports.step.over", negOrSame(p.Kept)
			}
			out := []design.Sentence{design.Say(key, design.Figure("amount", whole(kept), design.Plain))}
			if codes := design.Together(p.In.Missing, p.Out.Missing, step.InMissing, step.OutMissing); len(codes) > 0 {
				out = append(out, design.Say("web.reports.because.missing", design.Word("currencies", design.Listed(ctx, codes))))
			}
			return out
		},
		Actions: actions,
		Sections: []design.Section{
			{Title: kit.Msg("web.reports.inOut"), Body: func(ctx context.Context) h.Node { return balance(ctx, page) }},
			{
				Title: kit.Msg("web.reports.largest"), When: func(t *rx.Track) bool { return len(page(t).Went.Lines) > 0 },
				Body: func(ctx context.Context) h.Node {
					return shortList(ctx, kit.Msg("web.reports.largest"), fewSources, func(t *rx.Track) []design.Row {
						rows := lineRows(ctx, page(t), page(t).Went, reports.ByCategory)
						for i, line := range page(t).Went.Lines { // of this step, as the figures are
							filters := r.sameFilters()
							filters.Set("category", line.ID)
							if rows[i].Href != "" {
								rows[i].Href = transactionsIn(page(t).Span, filters)
							}
						}
						return rows
					})
				},
			},
		},
	})
}

// balance is what came in, what went out and what was kept.
func balance(ctx context.Context, page rx.Getter[reports.Page]) h.Node {
	total := func(pick func(reports.Page) kernel.Total) func(context.Context) h.Node {
		return func(ctx context.Context) h.Node {
			return h.Key(func(t *rx.Track) string {
				total := pick(page(t))
				return design.AmountText(total.Amount) + missing(ctx, total)
			}, func(ctx context.Context, _ string) h.Node {
				return design.Total(ctx, pick(page(rx.Untracked())), design.AmountOpts{})
			})
		}
	}
	return widgets.Descriptions(ctx, widgets.DescriptionsOpts{Inline: true, Items: []widgets.Description{
		{Term: kit.Msg("web.reports.camein"), Content: total(func(p reports.Page) kernel.Total { return p.In })},
		{Term: kit.Msg("web.reports.wentout"), Content: total(func(p reports.Page) kernel.Total { return p.Out })},
		{Term: kit.Fn(func(t *rx.Track) string {
			if share := page(t).KeptPercent; share != nil && *share > 0 {
				return i18n.T(ctx, "web.reports.keptShare", i18n.Int("percent", *share))
			}
			return i18n.T(ctx, "web.reports.kept")
		}), Content: total(func(p reports.Page) kernel.Total {
			return kernel.Total{Amount: p.Kept, Missing: design.Together(p.In.Missing, p.Out.Missing)}
		})},
	}})
}

// days says on which days of the week the money goes.
func days(ctx context.Context, page rx.Getter[reports.Page], close func()) h.Node {
	fact := func(key string, value func(reports.Rhythm) string) widgets.Description {
		return widgets.Description{Term: kit.Msg(key), Content: func(context.Context) h.Node {
			return h.Text(func(t *rx.Track) string { return value(page(t).Rhythm) })
		}}
	}
	return design.Record(ctx, design.RecordOpts{
		Answer: func(t *rx.Track) []design.Sentence {
			rhythm := page(t).Rhythm
			if rhythm.Payments == 0 {
				return []design.Sentence{design.Say("web.reports.nothing")}
			}
			return []design.Sentence{design.Say("web.reports.days.busiest", design.Word("weekday", weekdayName(rhythm.Busiest))), design.SayCount("web.reports.days.free", rhythm.FreeDays)}
		},
		Sections: []design.Section{
			{Title: kit.Msg("web.reports.days.week"), Body: func(ctx context.Context) h.Node {
				return bars(ctx, kit.Msg("web.reports.days.week"), []barSeries{{"out", kit.Msg("web.reports.out"), outSlot}}, func(t *rx.Track) []bar {
					var out []bar
					for _, weekday := range page(t).Rhythm.Weekdays {
						out = append(out, bar{key: weekday.Day.String(), label: weekdayShort(ctx, weekday.Day), amounts: []money.Money{weekday.Amount}})
					}
					return out
				}, nil)
			}},
			{Title: kit.Msg("web.reports.days.payments"), Body: func(ctx context.Context) h.Node {
				return widgets.Descriptions(ctx, widgets.DescriptionsOpts{Inline: true, Items: []widgets.Description{
					fact("web.reports.days.count", func(r reports.Rhythm) string { return design.Decimal(int64(r.Payments), 0) }),
					fact("web.reports.days.average", func(r reports.Rhythm) string { return design.AmountText(r.Average) }),
					fact("web.reports.days.middle", func(r reports.Rhythm) string { return design.AmountText(r.Middle) }),
				}})
			}},
		},
	})
}
