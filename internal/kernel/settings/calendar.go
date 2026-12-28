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

const (
	languageKey  = kernelread.LanguageKey
	languagesKey = "cashflux:languages"
)

// languageNames are languages in their own words. One that is not here is shown by its tag.
var languageNames = map[string]string{
	"ar": "العربية", "cs": "Čeština", "da": "Dansk", "de": "Deutsch", "el": "Ελληνικά", "en": "English", "es": "Español",
	"fi": "Suomi", "fr": "Français", "he": "עברית", "hi": "हिन्दी", "hu": "Magyar", "id": "Bahasa Indonesia", "it": "Italiano",
	"ja": "日本語", "ko": "한국어", "nb": "Norsk bokmål", "nl": "Nederlands", "pl": "Polski", "pt": "Português", "pt-BR": "Português (Brasil)",
	"ro": "Română", "ru": "Русский", "sv": "Svenska", "th": "ไทย", "tr": "Türkçe", "uk": "Українська", "vi": "Tiếng Việt",
	"zh": "中文", "zh-CN": "简体中文", "zh-TW": "繁體中文",
}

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
		if out.Languages, err = languages(r); err != nil {
			return Calendar{}, err
		}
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

// languages returns English and the others the app brings, and those somebody added texts for, by tag.
func languages(r kernel.Reader) ([]Language, error) {
	texts := make(map[string]map[string]string)
	if _, err := loadJSON(r, kernel.SettingValues, languagesKey, &texts); err != nil {
		return nil, err
	}
	tags := append([]string{string(i18n.English)}, brought...)
	for tag, catalog := range texts {
		if !slices.Contains(tags, tag) && len(catalog) > 0 {
			tags = append(tags, tag)
		}
	}
	slices.Sort(tags[1:])
	out := make([]Language, len(tags))
	for i, tag := range tags {
		out[i] = Language{Tag: tag, Name: languageNames[tag]}
		if out[i].Name == "" {
			out[i].Name = tag
		}
	}
	return out, nil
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
		there, err := languages(tx)
		if err != nil {
			return err
		}
		if !slices.ContainsFunc(there, func(l Language) bool { return l.Tag == tag }) {
			return invalid("tag", ProblemLanguage)
		}
		if now, err := language(tx, there); err != nil || now == tag {
			return err
		}
		return kernel.SetValue(tx, kernel.SettingValues, languageKey, tag)
	})
}
