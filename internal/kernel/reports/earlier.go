// SPDX-License-Identifier: MIT

package reports

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/lookback"
	"github.com/monstercameron/CashFlux/internal/period"
	"github.com/monstercameron/CashFlux/internal/reportrange"
	"github.com/monstercameron/CashFlux/internal/savedreports"
	"github.com/monstercameron/CashFlux/internal/scope"
)

// What earlier versions of the app had, for the whole household. It stays where it is, and every
// member starts with it.
const (
	keyOldTime   = "cashflux:report-range"  // in SettingValues
	keyOldViews  = "cashflux:saved-reports" // in Values
	keyOldScopes = "cashflux:saved-scopes"  // in SettingValues
)

// old returns the time and the saved views of an earlier version.
func (f *facts) old() (kept, error) {
	var out kept
	chosen, err := stored[reportrange.Settings](f.r, kernel.SettingValues, keyOldTime)
	if err != nil {
		return kept{}, err
	}
	if chosen != (reportrange.Settings{}) {
		out.Time, out.Against = keep(f.rolling(chosen)), oldAgainst(chosen.Compare)
	}
	views, err := stored[[]savedreports.Saved](f.r, kernel.Values, keyOldViews)
	if err != nil {
		return kept{}, err
	}
	preferences, err := kernelread.Preferences(f.r)
	if err != nil {
		return kept{}, err
	}
	for _, old := range views {
		view := View{Time: f.oldTime(old, preferences.WeekStartWeekday()), AccountIDs: f.oldAccounts(old.Scope)}
		if old.ReportRange != nil {
			view.Against = oldAgainst(old.ReportRange.Compare)
		}
		out.Views = append(out.Views, keepView(old.ID, old.Name, view))
	}
	scopes, err := stored[map[string]string](f.r, kernel.SettingValues, keyOldScopes)
	if err != nil {
		return kept{}, err
	}
	for _, old := range scope.ListSavedViews(scopes) {
		out.Views = append(out.Views, keepView(old.ID, old.Name, View{AccountIDs: f.oldAccounts(old.Scope)}))
	}
	return out, nil
}

// rolling returns the time of an old setting, seen from today.
func (f *facts) rolling(s reportrange.Settings) Time {
	switch s.Preset {
	case reportrange.PresetYearToDate:
		return Time{Kind: Year}
	case reportrange.PresetLastCalendarYear:
		return Time{Kind: Year, From: lookback.Year(f.today.Year() - 1).From}
	case reportrange.PresetTrailing6:
		return Time{Kind: Months, Months: 6}
	case reportrange.PresetTrailing3:
		return Time{Kind: Months, Months: 3}
	case reportrange.PresetCustom:
		if span, ok := s.CustomSpan(); ok {
			return Time{Kind: Days, From: span.Start, To: span.End.AddDate(0, 0, -1)}
		}
	}
	return Time{Kind: Months, Months: usualMonths}
}

func oldAgainst(mode reportrange.CompareMode) Against {
	switch mode {
	case reportrange.ComparePriorPeriod:
		return TimeBefore
	case reportrange.CompareNone:
		return Nothing
	}
	return YearBefore
}

// oldTime returns the time of a view of an earlier version, which was tied to a window of the
// calendar. One that ends with the current month moves along. All others keep the days they showed.
func (f *facts) oldTime(old savedreports.Saved, weekStart time.Weekday) Time {
	from, end := period.Window{Res: period.Resolution(old.Res), From: old.From, To: old.To, WeekStart: weekStart}.Range()
	days := lookback.Period{From: from, To: end.AddDate(0, 0, -1)}
	if old.ReportRange != nil {
		month := lookback.Month(days.To)
		if month.Has(f.today) {
			return f.rolling(*old.ReportRange)
		}
		span, _, _ := old.ReportRange.Windows(month.From)
		days = lookback.Period{From: span.Start, To: span.End.AddDate(0, 0, -1)}
	}
	switch days {
	case lookback.Month(days.From):
		return Time{Kind: Month, From: days.From}
	case lookback.Year(days.From.Year()):
		return Time{Kind: Year, From: days.From}
	}
	return Time{Kind: Days, From: days.From, To: days.To}
}

// oldAccounts returns the accounts of an old filter. When it fits none any more it names one that
// does not exist, because an empty list would mean all of them.
func (f *facts) oldAccounts(s scope.ReportScope) []string {
	if s.IsAll() {
		return nil
	}
	ids := scope.ResolveScope(f.accounts, s, func(a domain.Account) string { return a.Institution })
	if len(ids) == 0 {
		return []string{None}
	}
	return ids
}
