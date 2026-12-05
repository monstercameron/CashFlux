// SPDX-License-Identifier: MIT

//go:build js && wasm

// Transactions calendar view (TX8) and register-mode helpers (TX12). The calendar
// is a month grid rendered as a Native tile in the /transactions surface; it is a
// pure projection of the already-filtered ledger (RenderCtx.ScopedTxns), so active
// filter chips scope it exactly as they scope the table. Clicking a day narrows the
// filter to that single day and returns to the table view. Recurring cash flows
// project forward as dimmed ghost markers on their due dates.
package screens

import (
	"fmt"
	"syscall/js"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/prefs"
	"github.com/monstercameron/CashFlux/internal/txncalendar"
	"github.com/monstercameron/CashFlux/internal/txncalendarview"
	"github.com/monstercameron/CashFlux/internal/txnfilter"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// calendarLabels binds the pure presentation layer to the shared catalog and formatter.
func calendarLabels(pr prefs.Prefs) txncalendarview.Labels {
	return txncalendarview.Labels{T: uistate.T, Ledger: fmtLedgerAmount, Prefs: pr, ScopePrefs: pr}
}

// These adapters retain private call sites and existing component tests while
// keeping their formatting and enable decisions in the native-tested package.
func balanceStr(runBal map[string]money.Money, id string) string {
	text, _ := txncalendarview.Balance(runBal, id)
	return text
}

func balanceTone(runBal map[string]money.Money, id string) string {
	_, tone := txncalendarview.Balance(runBal, id)
	return tone
}

// txnCalendarProps carries the data the calendar tile needs: the app (for
// recurrings and base currency), the base currency, and the filtered set the
// calendar buckets.
type txnCalendarProps struct {
	App   *appstate.App
	Base  string
	Shown []domain.Transaction
}

// txnCalMonthCellProps configures one day button in the calendar grid. Callbacks
// are plain funcs so the per-row component owns its own click hook (GWC rule).
type txnCalMonthCellProps struct {
	DateKey string // YYYY-MM-DD, the filter value applied on click
	Day     int
	InMonth bool
	// MonthName is the month this square belongs to ("June 2026"), used to name a
	// leading/trailing day out loud (C603). A dimmed, disabled square is a visual
	// signal only; the accessible name has to carry the same fact.
	MonthName string
	Today     bool
	NetStr    string
	NetTone   string
	MovedStr  string
	AriaLabel string
	Count     int
	Ghosts    []txncalendar.Ghost
	Rates     currency.Rates
	OnPick    func(dateKey string)
	Hover     txnCalHover
}

// txnCalendarWidget subscribes to calendar inputs and binds a day pick to the
// ledger's own filter and view atoms. All projection decisions are pure.
func txnCalendarWidget(props txnCalendarProps) ui.Node {
	_ = uistate.UseDataRevision().Get()
	viewAtom := uistate.UseTxnViewMode()
	drillAtom := uistate.UseTxnCalendarDrill()
	filterAtom := uistate.UseTxFilter()
	pr := uistate.UsePrefs().Get()
	lens := uistate.UseMemberLens()
	f := filterAtom.Get()
	cursorAtom := ui.UseState("")
	scopeResetKey := f.From + "|" + f.To + "|" + f.Text
	prevResetKey := ui.UseRef(scopeResetKey)
	if prevResetKey.Get() != scopeResetKey {
		prevResetKey.Set(scopeResetKey)
		if cursorAtom.Get() != "" {
			cursorAtom.Set("")
		}
	}
	var displayAnchor time.Time
	if raw := cursorAtom.Get(); raw != "" {
		displayAnchor, _ = time.Parse("2006-01", raw)
	}
	labels := calendarLabels(pr)
	labels.ScopePrefs = uistate.LoadPrefs()
	month := useTxnCalendarMonthAt(props, f, displayAnchor, lens, labels, time.Now())
	pickDay := func(dateKey string) {
		selection := labels.PickDay(dateKey, f.From, f.To)
		setTxFilterOn(filterAtom, func(x *uistate.TxFilter) { *x = selection.Apply(*x) })
		viewAtom.Set(selection.ViewMode)
		drillAtom.Set(true)
		uistate.PostNotice(selection.Notice, false)
	}
	return ui.CreateElement(txnCalCalendar, txnCalCalendarProps{
		Month: *month, Headers: labels.Headers(pr.WeekStartWeekday()), OnPick: pickDay, Items: txnCalDayItems(props.Shown),
		OnJumpMonth: func(target time.Time) {
			if !target.IsZero() {
				cursorAtom.Set(target.Format("2006-01"))
			}
		},
	})
}

// useTxnCalendarMonth reuses the projection while selection, toolbar disclosure
// or view mode changes. Data, scope, calendar day and localized date labels are
// explicit inputs, so returning to the calendar never retains an obsolete month.
func useTxnCalendarMonth(props txnCalendarProps, filter txnfilter.Criteria, lens []string, labels txncalendarview.Labels, now time.Time) *txncalendarview.Month {
	return useTxnCalendarMonthAt(props, filter, time.Time{}, lens, labels, now)
}

func useTxnCalendarMonthAt(props txnCalendarProps, filter txnfilter.Criteria, displayAnchor time.Time, lens []string, labels txncalendarview.Labels, now time.Time) *txncalendarview.Month {
	return ui.UseMemo(func() *txncalendarview.Month {
		month := labels.Build(txncalendarview.Input{
			Now: now, DisplayAnchor: displayAnchor, WeekStart: labels.Prefs.WeekStartWeekday(), Filter: filter, MemberLens: lens,
			Shown: props.Shown, Transactions: props.App.Transactions(), Recurring: props.App.Recurring(),
			Accounts: props.App.Accounts(), Settled: props.App.BillMatchPaidOccurrences(),
			Rates: currency.Rates{Base: props.Base, Rates: props.App.Settings().FXRates},
		})
		return &month
	}, revKey(props.App), filter, displayAnchor.Format("2006-01"), fmt.Sprintf("%#v", lens), props.Shown, len(props.Shown), props.Base,
		now.Format("2006-01-02"), labels.Prefs.WeekStartWeekday(), labels.Prefs.DateStyle, labels.ScopePrefs.DateStyle, uistate.ActiveLanguage())
}

type txnCalCalendarProps struct {
	Month       txncalendarview.Month
	Headers     []txncalendarview.Header
	OnPick      func(string)
	OnJumpMonth func(time.Time)
	Items       map[string][]txnCalDayItem
}

// txnCalCalendar owns the static tile layout, caption, projection notices and the day hover
// preview. The preview's timer and phase live here, so one popover serves the whole grid.
func txnCalCalendar(props txnCalCalendarProps) ui.Node {
	onPrevMatch := ui.UseEvent(Prevent(func() {
		if props.OnJumpMonth != nil && !props.Month.PrevMonth.IsZero() {
			props.OnJumpMonth(props.Month.PrevMonth)
		}
	}))
	onNextMatch := ui.UseEvent(Prevent(func() {
		if props.OnJumpMonth != nil && !props.Month.NextMonth.IsZero() {
			props.OnJumpMonth(props.Month.NextMonth)
		}
	}))
	var allDatesPager ui.Node = Fragment()
	if props.Month.AllDates && (!props.Month.PrevMonth.IsZero() || !props.Month.NextMonth.IsZero()) {
		prevText := "← " + uistate.T("transactions.calEarliestMatch")
		prevAria := uistate.T("transactions.calNoPrevMatchMonth")
		if !props.Month.PrevMonth.IsZero() {
			lbl := calendarMonthYear(props.Month.PrevMonth)
			prevText = "← " + lbl
			prevAria = uistate.T("transactions.calPrevMatchMonth", lbl)
		}
		nextText := uistate.T("transactions.calLatestMatch") + " →"
		nextAria := uistate.T("transactions.calNoNextMatchMonth")
		if !props.Month.NextMonth.IsZero() {
			lbl := calendarMonthYear(props.Month.NextMonth)
			nextText = lbl + " →"
			nextAria = uistate.T("transactions.calNextMatchMonth", lbl)
		}
		allDatesPager = Div(css.Class("txn-cal-match-pager", tw.Flex, tw.ItemsCenter, tw.Gap2), Attr("data-testid", "txn-cal-match-pager"),
			Span(css.Class("text-dim", tw.TextXs), uistate.T("transactions.calMatchPagerHint")),
			Button(css.Class("btn btn-sm"), Type("button"), Attr("data-testid", "txn-cal-prev-match"),
				Disabled(props.Month.PrevMonth.IsZero()),
				Attr("aria-label", prevAria),
				OnClick(onPrevMatch), prevText),
			Button(css.Class("btn btn-sm"), Type("button"), Attr("data-testid", "txn-cal-next-match"),
				Disabled(props.Month.NextMonth.IsZero()),
				Attr("aria-label", nextAria),
				OnClick(onNextMatch), nextText),
		)
	}
	var matchStatus ui.Node = Fragment()
	if props.Month.MonthMatches == 0 {
		if props.Month.TotalMatches > 0 {
			matchStatus = Div(css.Class("text-dim"), Attr("role", "status"), Attr("data-testid", "txn-cal-month-empty"),
				uistate.T("transactions.calNoMatchesInMonth", calendarMonthYear(props.Month.DisplayMonth), props.Month.TotalMatches))
		} else if !props.Month.ShowScheduled {
			matchStatus = Div(css.Class("text-dim"), Attr("role", "status"), Attr("data-testid", "txn-cal-no-matches"),
				uistate.T("transactions.calNoMatchesOverall"))
		}
	}
	nav := Div(css.Class("txn-cal-nav", "row"),
		Span(css.Class("txn-cal-month"), Attr("data-testid", "txn-cal-month"), props.Month.Caption),
		allDatesPager,
		Span(css.Class("txn-cal-scroll-hint"), uistate.T("transactions.calScrollHint")))
	// Every hook runs before the FX-error branch, so the hook order holds whether or not a
	// rate is missing this render.
	preview := ui.UseState(txnCalPreview{})
	// One timer: pointing at a day waits txnCalPreviewDelayMs, then opens its popover. The loader
	// and the rows are both in the popover from that moment, and the loader fades itself out.
	ui.UseEffect(func() func() {
		p := preview.Get()
		if p.Phase != txnCalPreviewWaiting {
			return nil
		}
		cancelled := false
		cb := js.FuncOf(func(js.Value, []js.Value) any {
			if !cancelled {
				preview.Set(txnCalPreview{Key: p.Key, Phase: txnCalPreviewOpen})
			}
			return nil
		})
		handle := js.Global().Call("setTimeout", cb, txnCalPreviewDelayMs)
		return func() { cancelled = true; js.Global().Call("clearTimeout", handle); cb.Release() }
	}, preview.Get().Key, preview.Get().Phase)
	dismissPreview := func() {
		key := preview.Get().Key
		preview.Set(txnCalPreview{})
		if key != "" {
			if doc := js.Global().Get("document"); doc.Truthy() {
				if el := doc.Call("getElementById", "txn-cal-day-"+key); el.Truthy() {
					el.Call("focus")
				}
			}
		}
	}
	hover := txnCalHover{
		Enter:   func(dateKey string) { preview.Set(txnCalPreview{Key: dateKey, Phase: txnCalPreviewWaiting}) },
		OpenNow: func(dateKey string) { preview.Set(txnCalPreview{Key: dateKey, Phase: txnCalPreviewOpen}) },
		Leave:   func() { preview.Set(txnCalPreview{}) },
	}
	if props.Month.Err != nil {
		return uiw.Widget(uiw.WidgetProps{
			ID: "txn-calendar", Title: "", GridColumn: "1 / span 4", Draggable: false, Resizable: false, Preview: true,
			Body: Div(css.Class("txn-cal", "txn-cal-card"), ID("txn-ledger-anchor"), Attr("tabindex", "-1"), nav,
				Div(css.Class("text-dim"), Attr("role", "status"), Attr("data-testid", "txn-cal-fx-error"),
					uistate.T("transactions.calFxMissingRate"))),
		})
	}
	rows := MapKeyed(props.Month.Weeks, func(week txncalendarview.Week) any { return week.Total.SummaryID },
		func(week txncalendarview.Week) ui.Node {
			return ui.CreateElement(txnCalWeekRow, txnCalWeekRowProps{Week: week, OnPick: props.OnPick, Hover: hover})
		})
	fxNotice := If(props.Month.RateIssues > 0,
		Div(css.Class("text-dim"), Attr("role", "status"), Attr("data-testid", "txn-cal-fx-warning"),
			uistate.T("transactions.tq3.monthFxMissing", props.Month.RateIssues)))
	return uiw.Widget(uiw.WidgetProps{
		ID: "txn-calendar", Title: "", GridColumn: "1 / span 4", Draggable: false, Resizable: false, Preview: true,
		Body: Div(css.Class("txn-cal", "txn-cal-card"), ID("txn-ledger-anchor"), Attr("tabindex", "-1"), nav, matchStatus, fxNotice,
			Div(css.Class("txn-cal-viewport"),
				Div(css.Class("txn-cal-weeks"), Attr("role", "grid"), Attr("aria-label", uistate.T("txnperiod.viewCal")),
					ui.CreateElement(txnCalWeekHeader, props.Headers), rows)),
			txnCalPreviewOverlay(preview.Get(), props.Items, dismissPreview, props.OnPick),
			txnCalOverflow(props.Month.Weeks),
			Div(css.Class("txn-cal-legend"),
				Span(css.Class("txn-cal-legend-dots"), Span(css.Class("cal-dot txn-cal-legend-dot"))),
				Span(uistate.T("transactions.calDotsLegend"))),
			If(props.Month.ShowScheduled, Div(css.Class("text-dim"), uistate.T("transactions.calDueFilterNote")))),
	})
}

// txnCalWeekHeader renders the localized weekday columns and total heading.
func txnCalWeekHeader(headers []txncalendarview.Header) ui.Node {
	head := []any{css.Class("txn-cal-week-head"), Attr("role", "row")}
	for _, header := range headers {
		head = append(head, Div(css.Class("cal-head"), Attr("role", "columnheader"), Attr("aria-label", header.Aria), header.Text))
	}
	head = append(head, Div(css.Class("cal-head"), Attr("role", "columnheader"), uistate.T("transactions.calWeekTotal")))
	return Div(head...)
}

type txnCalWeekRowProps struct {
	Week   txncalendarview.Week
	OnPick func(string)
	Hover  txnCalHover
}

// txnCalWeekRow renders one keyed row; each interactive day owns its click hook.
func txnCalWeekRow(props txnCalWeekRowProps) ui.Node {
	cells := MapKeyed(props.Week.Days, func(day txncalendarview.Day) any { return day.DateKey },
		func(day txncalendarview.Day) ui.Node {
			return ui.CreateElement(txnCalMonthCell, txnCalMonthCellProps{
				DateKey: day.DateKey, Day: day.Day, InMonth: day.InMonth, MonthName: day.MonthName,
				Today: day.Today, NetStr: day.NetStr, NetTone: day.NetTone, MovedStr: day.MovedStr,
				AriaLabel: day.AriaLabel, Count: day.Count, Ghosts: day.Ghosts, Rates: day.Rates, OnPick: props.OnPick, Hover: props.Hover,
			})
		})
	return Div(css.Class("txn-cal-week-row"), Attr("role", "row"), cells, ui.CreateElement(txnCalWeekTotal, props.Week.Total))
}

type txnCalWeekTotalProps = txncalendarview.WeekInput

// txnCalWeekTotal renders preformatted weekly lines and their complete description.
func txnCalWeekTotal(props txnCalWeekTotalProps) ui.Node {
	summary := calendarLabels(uistate.LoadPrefs()).WeekSummary(props)
	lines := make([]any, 0, len(summary.Lines))
	for _, line := range summary.Lines {
		lines = append(lines, Span(ClassStr(line.Class), line.Text))
	}
	return Div(css.Class("txn-cal-week-total"), Attr("role", "gridcell"),
		Attr("data-testid", "txn-cal-week-total"), Attr("aria-describedby", props.SummaryID), Attr("title", summary.Aria),
		Span(css.Class("sr-only"), Attr("id", props.SummaryID), summary.Aria), Fragment(lines...))
}

// txnCalOverflow keeps hidden scheduled items available to touch users without
// making the month grid's day cells grow or changing the day-to-ledger action.
func txnCalOverflow(weeks []txncalendarview.Week) ui.Node {
	labels := calendarLabels(uistate.LoadPrefs())
	rows := make([]any, 0)
	count := 0
	for _, week := range weeks {
		for _, day := range week.Days {
			if !day.InMonth || len(day.Ghosts) < 2 {
				continue
			}
			preview := txnCalPreviewIndex(day.Ghosts)
			items := make([]any, 0, len(day.Ghosts)-1)
			for i, ghost := range day.Ghosts {
				if i == preview {
					continue
				}
				summary := labels.GhostSummary(ghost, day.Rates)
				items = append(items, Div(css.Class("txn-cal-overflow-item"),
					Span(summary.Status), Span(summary.Label)))
				count++
			}
			rows = append(rows, Div(css.Class("txn-cal-overflow-day"),
				Span(css.Class("txn-cal-overflow-date"), uistate.T("transactions.calDayNumber", day.Day)),
				Div(css.Class("txn-cal-overflow-items"), Fragment(items...))))
		}
	}
	if count == 0 {
		return nil
	}
	return Details(css.Class("txn-cal-overflow"), Attr("data-testid", "txn-cal-overflow"),
		Summary(uistate.T("transactions.calOtherDue", count)),
		Div(css.Class("txn-cal-overflow-list"), Fragment(rows...)))
}

func txnCalPreviewIndex(ghosts []txncalendar.Ghost) int {
	for i, ghost := range ghosts {
		if ghost.NotPosted {
			return i
		}
	}
	return 0
}

func scheduledGhosts(ghosts []txncalendar.Ghost, visible bool) []txncalendar.Ghost {
	return txncalendarview.ScheduledGhosts(ghosts, visible)
}

func calNetStr(s txncalendar.DayStat, base string) string {
	return calendarLabels(uistate.LoadPrefs()).Net(s, base)
}

func calMovedStr(amount int64, base string) string {
	return calendarLabels(uistate.LoadPrefs()).Moved(amount, base)
}

func calNetTone(s txncalendar.DayStat) string {
	return txncalendarview.NetTone(s.Net)
}

func calDayAria(day int, cash txncalendar.Cashflow, base string) string {
	return calendarLabels(uistate.LoadPrefs()).DayAria(day, cash, base)
}

func calendarMonthYear(t time.Time) string {
	return calendarLabels(uistate.LoadPrefs()).MonthYear(t)
}

func calendarWeekday(day time.Weekday, full bool) string {
	return calendarLabels(uistate.LoadPrefs()).Weekday(day, full)
}

// txnCalMonthCell renders one day button with its own stable event hooks. Every day is a button
// that opens its date, and pointing at it reports the day to the calendar's hover preview.
func txnCalMonthCell(props txnCalMonthCellProps) ui.Node {
	summary := calendarLabels(uistate.LoadPrefs()).CellSummary(txncalendarview.Day{
		DateKey: props.DateKey, Day: props.Day, InMonth: props.InMonth, MonthName: props.MonthName,
		Today: props.Today, NetStr: props.NetStr, MovedStr: props.MovedStr, AriaLabel: props.AriaLabel, Count: props.Count,
		Ghosts: props.Ghosts, Rates: props.Rates,
	})
	pick := ui.UseEvent(func() {
		if summary.Pickable && props.OnPick != nil {
			props.OnPick(props.DateKey)
		}
	})
	enter := ui.UseEvent(func() {
		if props.Hover.Enter != nil {
			props.Hover.Enter(props.DateKey)
		}
	})
	openPreview := ui.UseEvent(Prevent(func() {
		if props.Hover.OpenNow != nil && props.Count > 0 {
			props.Hover.OpenNow(props.DateKey)
		}
	}))
	onKeyDown := ui.UseEvent(func(e ui.KeyboardEvent) {
		if e.GetKey() == "p" || e.GetKey() == "P" {
			if props.Hover.OpenNow != nil && props.Count > 0 {
				e.PreventDefault()
				props.Hover.OpenNow(props.DateKey)
			}
		}
	})
	dots := make([]any, 0, summary.Dots)
	for range summary.Dots {
		dots = append(dots, Span(css.Class("cal-dot")))
	}
	// Keep the calendar's rows a consistent height. Show the most urgent due item
	// and summarize the rest; the full list remains in the button's accessible
	// name without duplicating it in a browser tooltip.
	ghosts := make([]any, 0, 2)
	if len(summary.Ghosts) > 0 {
		preview := txnCalPreviewIndex(props.Ghosts)
		ghosts = append(ghosts, ui.CreateElement(txnCalGhostMarker, summary.Ghosts[preview]))
		if extra := len(summary.Ghosts) - 1; extra > 0 {
			ghosts = append(ghosts, Span(css.Class("txn-cal-more-due"), uistate.T("transactions.calMoreDue", extra)))
		}
	}
	args := []any{ClassStr(summary.Class), Type("button"), Attr("id", "txn-cal-day-"+props.DateKey),
		Attr("data-date", props.DateKey), Attr("data-testid", "txn-cal-day-"+props.DateKey), Attr("aria-label", summary.Aria),
		OnClick(pick), OnMouseEnter(enter), OnKeyDown(onKeyDown)}
	if summary.Current {
		args = append(args, Attr("aria-current", "date"))
	}
	args = append(args,
		Span(css.Class("cal-day"), summary.DayText),
		If(summary.ShowNet, Span(ClassStr("txn-cal-net "+props.NetTone), props.NetStr)),
		If(summary.ShowMoved, Span(css.Class("txn-cal-moved text-dim"), props.MovedStr)),
		Span(css.Class("txn-cal-dots"), Fragment(dots...)), Fragment(ghosts...))
	var previewBtn ui.Node = Fragment()
	if props.Count > 0 && props.InMonth {
		previewBtn = Button(css.Class("txn-cal-day-preview-btn"), Type("button"),
			Attr("data-testid", "txn-cal-preview-btn-"+props.DateKey),
			Attr("aria-label", uistate.T("transactions.calPreviewButton", txnCalPreviewTitle(props.DateKey))),
			OnClick(openPreview), "⋯")
	}
	return Div(css.Class("txn-cal-gridcell"), Attr("role", "gridcell"), Button(args...), previewBtn)
}

// txnCalGhostMarker renders the existing inline, noninteractive scheduled label.
func txnCalGhostMarker(props txncalendarview.GhostSummary) ui.Node {
	return Span(css.Class(props.Class),
		Span(css.Class("txn-cal-ghost-status"), props.Status),
		Span(css.Class("txn-cal-ghost-label"), props.Label))
}

func calTransactionDotCount(count int) int {
	return txncalendarview.DotCount(count)
}
