// SPDX-License-Identifier: MIT

package transactions

import (
	"cmp"
	"context"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// strip is what to ask for to draw the days of the month above the list. It keeps the whole month
// while one of its days is chosen. Other spans, searches, and non-spending flows have no strip.
func (l look) strip() (view transactions.View, chosen time.Time, there bool) {
	view = l.view()
	if l.layout != listing || view.Search != "" || view.Flow == transactions.Moved || view.Flow == transactions.In {
		return view, time.Time{}, false
	}
	switch at := view.Time; at.Kind {
	case transactions.ThisMonth, transactions.Month:
		return view, time.Time{}, true
	case transactions.Days:
		if !at.From.IsZero() && at.From.Equal(at.To) {
			view.Time = transactions.Time{Kind: transactions.Month, From: at.From.AddDate(0, 0, 1-at.From.Day())}
			return view, at.From, true
		}
	}
	return view, time.Time{}, false
}

// hasStrip reports whether the strip is shown for l and which single day is chosen, without parsing
// the query string in the default unfiltered month view.
func (l look) hasStrip() (chosen time.Time, there bool) {
	if l.layout != listing {
		return time.Time{}, false
	}
	if l.words == "" {
		return time.Time{}, true
	}
	_, day, ok := l.strip()
	return day, ok
}

// stripInPage reports whether the month strip for asked is returned alongside Page in one query.
func (p *ledger) stripInPage(asked look) bool {
	if p.opener == nil || asked.layout != listing {
		return false
	}
	if asked.words == "" {
		return true
	}
	words := asked.values()
	if words.Get(savedKey) != "" || words.Get(minKey)+words.Get(maxKey) != "" {
		return false
	}
	view := asked.view()
	if view.Search != "" || view.Flow == transactions.Moved || view.Flow == transactions.In {
		return false
	}
	return view.Time.Kind == transactions.ThisMonth || view.Time.Kind == transactions.Month
}

// stripAsked returns a stable cache key for the month strip (independent of which single day is
// chosen inside that month), or "" when no separate strip query is needed.
func (p *ledger) stripAsked(t *rx.Track) string {
	asked := p.look(t)
	if asked.layout != listing || p.stripInPage(asked) {
		return ""
	}
	if asked.words == "" {
		return "0001-01|"
	}
	month, _, there := asked.strip()
	if !there {
		return ""
	}
	q, _ := url.ParseQuery(asked.words)
	if q.Get(savedKey) != "" {
		return ""
	}
	for _, k := range []string{dayKey, fromKey, toKey, pageKey, byKey, sortKey, showKey, viewKey, reviewKey} {
		q.Del(k)
	}
	key := month.Time.From.Format(monthLayout) + "|" + q.Encode()
	if q.Get(minKey)+q.Get(maxKey) != "" {
		if code, ok := p.currency.Load().(string); ok {
			key += "|" + code
		}
	}
	return key
}

// readStrip loads the mini day strip independently so Page and Previous month taps do not block on
// Calendar.
func (p *ledger) readStrip(ctx context.Context, key string) (transactions.Calendar, error) {
	if key == "" {
		return transactions.Calendar{}, nil
	}
	asked := p.look(rx.Untracked())
	month, _, there := asked.strip()
	if !there {
		return transactions.Calendar{}, nil
	}
	if words := asked.values(); words.Get(minKey)+words.Get(maxKey) != "" {
		code, _ := p.currency.Load().(string)
		if code == "" {
			page, err := p.area.Page(ctx, month)
			if err != nil {
				return transactions.Calendar{}, err
			}
			code = page.Currency
			p.currency.Store(code)
		}
		month.Min, month.Max = design.AmountRange{Min: minKey, Max: maxKey, Currency: rx.Const(code)}.Of(p.rc)(rx.Untracked())
	}
	return p.area.Calendar(ctx, month)
}

// stripCalendar returns the current month strip from Page when bundled, else from stripData.
func (p *ledger) stripCalendar(t *rx.Track, s rx.Getter[sheet]) (transactions.Calendar, bool) {
	if cur := s(t); cur.hasStrip {
		return cur.calendar, true
	}
	return p.stripData.Get(t)
}

// stripOf draws what was spent on each day. A press on a day shows only that day, and a press on it
// again the whole month.
func (p *ledger) stripOf(ctx context.Context, s rx.Getter[sheet]) h.Node {
	// Each cell of the strip asks which day is chosen.
	chosen := rx.NewMemo(ctx, func(t *rx.Track) time.Time { day, _ := s(t).look.hasStrip(); return day }).Get
	there := func(t *rx.Track) bool {
		_, there := s(t).look.hasStrip()
		if !there {
			return false
		}
		cal, ok := p.stripCalendar(t, s)
		return ok && len(monthDays(cal)) > 0
	}
	again := func(t *rx.Track) bool {
		day, at := chosen(t), p.pointed.Get(t)
		return !day.IsZero() && (at == "" || at == design.PartOfDay(day))
	}
	return h.If(there, func(ctx context.Context) h.Node {
		days := rx.NewMemoEqual(ctx, slices.Equal[[]design.StripDay], func(t *rx.Track) []design.StripDay {
			c, _ := p.stripCalendar(t, s)
			return inked(ctx, monthDays(c))
		}).Get
		ws := p.stripWeekStart(s)
		showpiece := func(ctx context.Context) h.Node {
			return design.Showpiece(ctx, design.ShowpieceOpts{
				ID: "days", Title: kit.Msg("web.transactions.strip"), Pointed: p.pointed, Slim: true,
				Picture: design.StripPicture(design.StripOpts{
					Month: func(t *rx.Track) time.Time { c, _ := p.stripCalendar(t, s); return c.Month }, WeekStart: &ws,
					Days: days, Today: p.today, Chosen: chosen,
				}),
				Choose: func(id string) {
					day := design.DayOfPart(id)
					if day.Equal(chosen(rx.Untracked())) {
						p.turnTo(day.Format(monthLayout))
						return
					}
					words := without(append([]string{pageKey}, timeKeys...)...)
					words[fromKey], words[toKey] = day.Format(time.DateOnly), day.Format(time.DateOnly)
					p.show(words)
				},
				ChooseLabel: kit.Fn(func(t *rx.Track) string {
					if again(t) {
						return i18n.T(ctx, "web.transactions.strip.all")
					}
					if day := stripTargetDay(p.pointed.Get(t), days(t)); !day.IsZero() {
						return i18n.T(ctx, "web.transactions.strip.day.one", i18n.Str("day", design.DayAlone(ctx, day, p.today(t))))
					}
					return i18n.T(ctx, "web.transactions.strip.day")
				}),
			})
		}
		return h.IfElse(func(t *rx.Track) bool { return !p.phone(t) }, showpiece, func(ctx context.Context) h.Node {
			return kit.Disclosure(ctx, kit.DisclosureOpts{
				Common:  kit.Common{ID: "days-disclosure"},
				Summary: kit.Msg("web.transactions.strip.toggle"),
				Quiet:   true,
				Mount:   design.MountFolded(ctx),
				Body:    showpiece,
			})
		})
	})
}

func (p *ledger) stripWeekStart(s rx.Getter[sheet]) time.Weekday {
	if cur := s(rx.Untracked()); cur.hasStrip {
		return cur.calendar.WeekStart
	}
	return p.stripData.Peek().WeekStart
}

func monthDays(c transactions.Calendar) []transactions.DaySum {
	if c.Month.IsZero() {
		return c.Days
	}
	var out []transactions.DaySum
	for _, d := range c.Days {
		if d.Day.Year() == c.Month.Year() && d.Day.Month() == c.Month.Month() {
			out = append(out, d)
		}
	}
	return out
}

func stripTargetDay(pointed string, days []design.StripDay) time.Time {
	if day := design.DayOfPart(pointed); !day.IsZero() {
		return day
	}
	if len(days) == 0 {
		return time.Time{}
	}
	return slices.MaxFunc(days, func(a, b design.StripDay) int {
		return cmp.Compare(design.PlotValue(a.Amount), design.PlotValue(b.Amount))
	}).Day
}

func inked(ctx context.Context, days []transactions.DaySum) []design.StripDay {
	out := make([]design.StripDay, len(days))
	counts := make(map[int]string)
	sep := ""
	for i, day := range days {
		countText, ok := counts[day.Count]
		if !ok {
			countText = design.Plural(ctx, "web.transactions.strip.count", day.Count)
			counts[day.Count] = countText
		}
		note := []string{countText}
		if day.In.Amount.IsPositive() {
			note = append(note, i18n.T(ctx, "web.transactions.strip.in", i18n.Str("amount", design.AmountText(day.In.Amount))))
		}
		if day.Back.Amount.IsPositive() {
			note = append(note, i18n.T(ctx, "web.transactions.sum.back", i18n.Str("amount", design.AmountText(day.Back.Amount))))
		}
		out[i] = design.StripDay{Day: day.Day, Amount: day.Spent.Amount}
		var missing []string
		if !day.Spent.Complete() && day.Spent.Amount.IsZero() {
			out[i].Open = i18n.T(ctx, "web.transactions.strip.noRate", i18n.Str("currencies", design.Listed(ctx, day.Spent.Missing)))
		} else {
			missing = append(missing, day.Spent.Missing...)
		}
		if !day.In.Complete() {
			for _, code := range day.In.Missing {
				if out[i].Open != "" && slices.Contains(day.Spent.Missing, code) {
					continue
				}
				if !slices.Contains(missing, code) {
					missing = append(missing, code)
				}
			}
		}
		if len(missing) > 0 {
			slices.Sort(missing)
			note = append(note, i18n.T(ctx, "web.transactions.strip.without", i18n.Str("currencies", design.Listed(ctx, missing))))
		}
		if len(note) == 1 {
			out[i].Note = note[0]
		} else {
			if sep == "" {
				sep = i18n.T(ctx, "web.transactions.sep")
			}
			out[i].Note = strings.Join(note, sep)
		}
	}
	return out
}
