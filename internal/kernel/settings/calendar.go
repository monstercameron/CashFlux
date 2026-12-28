// SPDX-License-Identifier: MIT

package settings

import (
	"context"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/i18n"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/prefs"
	firststeps "github.com/monstercameron/CashFlux/internal/setup"
)

const languageKey = kernelread.LanguageKey

// languageNames are the languages in their own words.
var languageNames = map[string]string{"en": "English", "es": "Español"}

func (s service) Calendar(ctx context.Context) (Calendar, error) {
	today := s.k.Today()
	out, err := kernel.Query(ctx, s.k, func(r kernel.Reader) (Calendar, error) {
		p, err := kernelread.Preferences(r)
		if err != nil {
			return Calendar{}, err
		}
		out := Calendar{Today: today, WeekStart: p.WeekStart, Payday: kernelread.Payday(p), DateStyle: p.DateStyle}
		for _, style := range prefs.DateStyles() {
			out.DateStyles = append(out.DateStyles, DateExample{Style: style, Example: style.Write(today)})
		}
		if out.Dates, err = kernelread.DateStyle(r, s.k.Actor().MemberID); err != nil {
			return Calendar{}, err
		}
		out.Languages = languages()
		out.Language, err = language(r, out.Languages)
		return out, err
	})
	if err != nil {
		return Calendar{}, err
	}
	out.CanEdit = s.canEdit()
	return out, nil
}

// brought are the languages besides English that the app has texts in. internal/webui/language holds them, and
// a test there compares the two.
var brought = []string{"es"}

// languages returns English and the others the app has texts in. Texts that somebody added to an earlier version
// stay in the household, but no page can show them, so they make no language to choose.
func languages() []Language {
	out := []Language{{Tag: string(i18n.English)}}
	for _, tag := range brought {
		out = append(out, Language{Tag: tag})
	}
	for i := range out {
		out[i].Name = languageNames[out[i].Tag]
	}
	return out
}

func language(r kernel.Reader, there []Language) (string, error) {
	tag, _, err := kernel.Value(r, kernel.SettingValues, languageKey)
	if err != nil || !slices.ContainsFunc(there, func(l Language) bool { return l.Tag == tag }) {
		return string(i18n.English), err
	}
	return tag, nil
}

func (s service) SetWeekStart(ctx context.Context, day WeekStart) (kernel.Receipt, error) {
	return s.change(ctx, "setWeekStart", func(tx *kernel.Tx) error {
		if day != WeekSunday && day != WeekMonday && day != WeekSaturday {
			return invalid("weekStart", ProblemChoice)
		}
		if err := setGrid(tx, "weekStart", day, func(p *prefs.Prefs) { p.WeekStart = day }); err != nil {
			return err
		}
		return kernel.SetValue(tx, kernel.Values, firststeps.WeekChosenKey, firststeps.Chosen)
	})
}

func (s service) SetPayday(ctx context.Context, day time.Time) (kernel.Receipt, error) {
	return s.change(ctx, "setPayday", func(tx *kernel.Tx) error {
		if day.IsZero() {
			return setGrid(tx, "payCycleAnchor", nil, func(p *prefs.Prefs) { p.PayCycleAnchor = "" })
		}
		if err := kernel.CheckDay("payday", day); err != nil {
			return err
		}
		text := dateutil.DayStart(day).Format(time.DateOnly)
		return setGrid(tx, "payCycleAnchor", text, func(p *prefs.Prefs) { p.PayCycleAnchor = text })
	})
}

// setGrid saves a preference that decides how days fall into periods, and moves what the budgets
// have recorded per period with it.
func setGrid(tx *kernel.Tx, name string, value any, change func(*prefs.Prefs)) error {
	was, err := kernelread.Preferences(tx)
	if err != nil {
		return err
	}
	next := was
	change(&next)
	if next.WeekStart == was.WeekStart && next.PayCycleAnchor == was.PayCycleAnchor {
		return nil
	}
	if err := kernelread.MoveBudgets(tx, was, next); err != nil {
		return err
	}
	return setPreferences(tx, map[string]any{name: value})
}

func (s service) SetDateStyle(ctx context.Context, style DateStyle) (kernel.Receipt, error) {
	return s.change(ctx, "setDateStyle", func(tx *kernel.Tx) error {
		if !style.Valid() {
			return invalid("dateStyle", ProblemChoice)
		}
		p, err := kernelread.Preferences(tx)
		if err != nil || p.DateStyle == style {
			return err
		}
		return setPreferences(tx, map[string]any{"dateStyle": style})
	})
}

func (s service) SetLanguage(ctx context.Context, tag string) (kernel.Receipt, error) {
	return s.change(ctx, "setLanguage", func(tx *kernel.Tx) error {
		there := languages()
		if !slices.ContainsFunc(there, func(l Language) bool { return l.Tag == tag }) {
			return invalid("tag", ProblemLanguage)
		}
		if now, err := language(tx, there); err != nil || now == tag {
			return err
		}
		return kernel.SetValue(tx, kernel.SettingValues, languageKey, tag)
	})
}
