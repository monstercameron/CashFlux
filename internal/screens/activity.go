// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

// Activity lists the recorded changes to the household's data, newest first: what, when and by whom.
// internal/activityview decides the order, the days, who made each change and which one can be
// undone. Each row is its own component, so its button keeps a stable place among the hooks.
//
// Route: /activity.
import (
	"fmt"
	"strings"

	"github.com/monstercameron/CashFlux/internal/activityview"
	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/auditimpact"
	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/auditview"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/state"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

type activityRowProps struct{ Row activityview.Row }

type activityDayProps struct {
	Group activityview.Day
	Label string
}

func activityDay(props activityDayProps) ui.Node {
	return Fragment(
		Div(css.Class("act-day", tw.FontDisplay), props.Label),
		MapKeyed(props.Group.Rows,
			func(row activityview.Row) any { return row.Entry.ID },
			func(row activityview.Row) ui.Node {
				return ui.CreateElement(activityRow, activityRowProps{Row: row})
			},
		),
	)
}

// activityUndo takes back one change: the one with this id and no other. When it is no longer the
// newest, or its records have changed since, nothing happens and the notice says so.
func activityUndo(entryID string) {
	accepted := auditview.UndoExpected(entryID, func(err error) {
		if err != nil {
			uistate.PostNotice(uistate.T("activity.undoRefused"), true)
			return
		}
		uistate.PostNotice(uistate.T("activity.undoSavedNow"), false)
	})
	if !accepted {
		uistate.PostNotice(uistate.T("activity.undoRefused"), true)
	}
}

// activityWho names who made a change.
func activityWho(row activityview.Row) string {
	switch row.By {
	case activityview.Named:
		return row.Name
	case activityview.Unknown:
		return uistate.T("activity.someone")
	case activityview.Rule:
		return uistate.T("activity.causeRule")
	case activityview.Import:
		return uistate.T("activity.causeImport")
	case activityview.Assistant:
		return uistate.T("activity.causeAI")
	case activityview.App:
		return uistate.T("activity.system")
	}
	return uistate.T("activity.user")
}

// activityValue writes a recorded value: amounts as money, and a dash for nothing.
func activityValue(value auditlog.Value) string {
	if value.Amount != nil {
		return fmtMoney(*value.Amount)
	}
	if value.Text == "" {
		return "—"
	}
	return value.Text
}

// activityRow renders one entry, with Undo on the one entry it takes back.
func activityRow(props activityRowProps) ui.Node {
	e := props.Row.Entry
	doUndo := ui.UseEvent(func() { activityUndo(e.ID) })

	actionLabel := uistate.T("activity.label" + actCapitalize(e.Action))
	if actionLabel == "activity.label"+actCapitalize(e.Action) {
		// i18n key not yet in catalog — use the raw action word as fallback.
		actionLabel = actCapitalize(e.Action)
	}

	// #54: the actor doubles as the CAUSE — manual edit, rules engine, file
	// import, or the AI assistant — so every row answers "who or what did this".
	causeCls := ""
	switch props.Row.By {
	case activityview.Rule, activityview.Import, activityview.Assistant:
		causeCls = "act-cause"
	}

	undoBtnLabel := uistate.T("activity.undoBtn")
	if undoBtnLabel == "activity.undoBtn" {
		undoBtnLabel = "Undo this change"
	}

	// Action tick tone: additions read in the accent, deletions in the danger
	// tone, everything else neutral. The day divider above the row carries the
	// date, so the aside holds just the actor (and the newest row's Undo).
	rowCls := "row act-entry"
	switch e.Action {
	case "added", "create", "created":
		rowCls += " act-add"
	case "deleted", "delete", "removed":
		rowCls += " act-del"
	}

	// Field-level before → after details (updates recorded since the diff layer
	// landed). Capped for scanability; the tail collapses to a count.
	var detailNodes []ui.Node
	const maxDiffLines = 5
	shown := e.Details
	extra := 0
	if len(shown) > maxDiffLines {
		extra = len(shown) - maxDiffLines
		shown = shown[:maxDiffLines]
	}
	for _, d := range shown {
		before, after, readable := d.Values()
		if !readable {
			detailNodes = append(detailNodes, Div(css.Class("act-diff-line"),
				Span(css.Class("act-diff-field"), actFieldLabel(d.Field)),
				Span(css.Class("act-diff-after"), uistate.T("activity.valueChanged")),
			))
			continue
		}
		detailNodes = append(detailNodes, Div(css.Class("act-diff-line"),
			Span(css.Class("act-diff-field"), actFieldLabel(d.Field)),
			Span(css.Class("act-diff-before"), activityValue(before)),
			Span(css.Class("act-diff-arrow"), Attr("aria-hidden", "true"), "→"),
			Span(css.Class("act-diff-after"), activityValue(after)),
		))
	}
	if extra > 0 {
		detailNodes = append(detailNodes, Div(css.Class("act-diff-line", tw.TextFaint), uistate.T("activity.moreChanges", extra)))
	}

	// #54: name the downstream figures this change recomputed — derived from the
	// entry's entity type, action, and changed fields via the pure auditimpact
	// package, so historical entries explain themselves too.
	var recalcLine ui.Node = Fragment()
	fieldNames := make([]string, 0, len(e.Details))
	for _, d := range e.Details {
		fieldNames = append(fieldNames, d.Field)
	}
	if imp := auditimpact.Recalculated(e.EntityType, e.Action, fieldNames); len(imp) > 0 {
		recalcLine = Div(css.Class("act-recalc"), Attr("data-testid", "act-recalc"),
			uistate.T("activity.recalc", strings.Join(imp, " · ")))
	}

	// What, if anything, could take this back: a change of this visit by itself, an older one only
	// with a snapshot from before it. Entries of this kind keep text and no values.
	var undoLine ui.Node = Fragment()
	switch {
	case props.Row.Undone:
		undoLine = Div(css.Class("act-undo", tw.TextFaint), Attr("data-testid", "act-undone-"+e.ID),
			uistate.T("activity.wasUndone"))
	case props.Row.CanUndo:
	case props.Row.Snapshot.Possible():
		undoLine = Div(css.Class("act-undo", tw.TextFaint), Attr("data-testid", "act-undo-"+e.ID),
			uistate.T("activity.undoCheckpoint",
				uistate.LoadPrefs().FormatDate(props.Row.Snapshot.CheckpointAt.In(e.At.Location())), props.Row.Snapshot.AlsoReverses))
	case len(e.Details) > 0:
		undoLine = Div(css.Class("act-undo", tw.TextFaint), Attr("data-testid", "act-undo-"+e.ID),
			uistate.T("activity.undoNone"))
	}

	actorCls := css.Class("row-meta", tw.TextFaint)
	if causeCls != "" {
		actorCls = css.Class(causeCls)
	}

	return Div(ClassStr(rowCls), Attr("data-testid", "activity-entry-"+e.ID),
		Div(css.Class("row-main"),
			Div(css.Class("row-desc"),
				Span(css.Class(tw.FontMedium), actionLabel),
				If(e.EntityType != "", Span(css.Class("row-meta", tw.TextFaint), " · "+e.EntityType)),
			),
			Span(css.Class("row-meta"), e.Summary),
			If(len(detailNodes) > 0, Div(css.Class("act-diff"), detailNodes)),
			undoLine,
			recalcLine,
		),
		Div(css.Class("row-aside"),
			Span(actorCls, Attr("data-testid", "act-actor"), activityWho(props.Row)),
			If(!e.At.IsZero(), Span(css.Class("row-meta", tw.TextFaint), e.At.Format("3:04 PM"))),
			If(props.Row.CanUndo,
				Button(
					css.Class("btn btn-xs"),
					Type("button"),
					Attr("data-testid", "activity-undo-"+e.ID),
					Attr("aria-label", undoBtnLabel),
					OnClick(doUndo),
					undoBtnLabel,
				),
			),
		),
	)
}

// activityFilterAtomID is the state atom key for the entity-type filter on the
// Activity screen. The empty string means "all entity types".
const activityFilterAtomID = "activity:entityFilter"

// activityEntityOptions returns the SelectInput options for the entity-type
// filter. The first entry is always "All" (empty value = no filter).
//
// i18n keys (add to en.go when registering the route):
//
//	activity.filterAll          "All changes"
//	activity.filterTransaction  "Transactions"
//	activity.filterAccount      "Accounts"
//	activity.filterBudget       "Budgets"
//	activity.filterGoal         "Goals"
//	activity.filterTask         "Tasks"
//	activity.filterCategory     "Categories"
//	activity.filterMember       "Members"
func activityEntityOptions() []uiw.SelectOption {
	label := func(key, fallback string) string {
		if v := uistate.T(key); v != key {
			return v
		}
		return fallback
	}
	return []uiw.SelectOption{
		{Value: "", Label: label("activity.filterAll", "All changes")},
		{Value: "transaction", Label: label("activity.filterTransaction", "Transactions")},
		{Value: "account", Label: label("activity.filterAccount", "Accounts")},
		{Value: "budget", Label: label("activity.filterBudget", "Budgets")},
		{Value: "goal", Label: label("activity.filterGoal", "Goals")},
		{Value: "task", Label: label("activity.filterTask", "Tasks")},
		{Value: "category", Label: label("activity.filterCategory", "Categories")},
		{Value: "member", Label: label("activity.filterMember", "Members")},
	}
}

// Activity is the Activity screen: the history of changes, with a filter by kind of record.
func Activity() ui.Node {
	app := appstate.Default
	if app == nil {
		return uiw.Card(uiw.CardProps{Body: P(css.Class("empty"), uistate.T("common.notReady"))})
	}
	_ = uistate.UseDataRevision().Get() // re-render on undo/redo, import, wipe

	// Entity-type filter state — persists while the screen is mounted.
	filterAtom := state.UseAtom(activityFilterAtomID, "")
	selectedFilter := filterAtom.Get()

	entries, err := app.AuditTrail()
	if err != nil {
		return uiw.Card(uiw.CardProps{Body: P(css.Class("empty"), Attr("role", "alert"), uistate.T("activity.unreadable"))})
	}
	undoID := auditview.NewestUndoID()
	prepared := activityview.Build(activityview.Input{
		Entries:     entries,
		Filter:      selectedFilter,
		Limit:       activityFeedMax,
		UndoID:      undoID,
		Checkpoints: uistate.Checkpoints(),
		MemberID:    uistate.ActiveIdentityID(),
		Members:     len(app.Members()),
		Zone:        app.ClockNow().Location(),
	})

	emptyMsg := uistate.T("activity.empty")
	if selectedFilter != "" && prepared.Hero.Count > 0 {
		emptyMsg = uistate.T("activity.noneMatch")
	}
	filterLabel := uistate.T("activity.filterLabel")
	if filterLabel == "activity.filterLabel" {
		filterLabel = "Filter by type"
	}

	filterControl := Div(css.Class("act-filter"), uiw.SelectInput(uiw.SelectInputProps{
		Options:   activityEntityOptions(),
		Selected:  selectedFilter,
		OnChange:  func(v string) { filterAtom.Set(v) },
		AriaLabel: filterLabel,
		TestID:    "activity-entity-filter",
	}))

	// ── Hero: the record's size, who changed what, and the latest change. ──────
	pr := uistate.UsePrefs().Get()
	chips := []ui.Node{
		rptChip(uistate.T("activity.chipShown"), fmt.Sprintf("%d", len(prepared.Rows)), ""),
	}
	if prepared.Hero.OtherCount > 0 {
		chips = append(chips,
			rptChip(uistate.T("activity.chipYou"), fmt.Sprintf("%d", prepared.Hero.YouCount), ""),
			rptChip(uistate.T("activity.chipOthers"), fmt.Sprintf("%d", prepared.Hero.OtherCount), ""))
	}
	if undoID != "" {
		chips = append(chips, rptChip(uistate.T("activity.chipUndo"), uistate.T("activity.chipUndoYes"), rptToneCls("pos")))
	}

	takeaway := uistate.T("act.takeEmpty")
	if prepared.Hero.HasLatest {
		latest := prepared.Hero.Latest.Entry
		who := activityWho(prepared.Hero.Latest)
		when := ""
		if !latest.At.IsZero() {
			when = who + ", " + pr.FormatDate(latest.At)
		} else {
			when = who
		}
		takeaway = uistate.T("act.takeLast", actTruncate(latest.Summary, 90), when)
	}

	heroBody := Div(css.Class("rpt-hero"), Attr("id", "sec-record-hero"),
		P(css.Class("rpt-hero-eyebrow", tw.TextDim), uistate.T("activity.eyebrowTail")),
		Div(css.Class("rpt-hero-main"),
			Div(
				Div(css.Class("rpt-hero-label", tw.TextDim), uistate.T("activity.heroLabel")),
				Div(ClassStr("rpt-hero-value "+tw.Fold(tw.FontDisplay)), fmt.Sprintf("%d", prepared.Hero.Count)),
			),
		),
		Div(css.Class("debt-chips"), chips),
		P(ClassStr("rpt-takeaway "+tw.Fold(tw.FontDisplay)), Attr("data-testid", "record-takeaway"), takeaway),
	)
	heroTile := rptTile("record-hero", "1 / span 4", rptSection("", uistate.T("activity.heroTitle"), nil, heroBody))

	// ── Timeline: entries grouped under serif day dividers. ────────────────────
	var timeline ui.Node
	if len(prepared.Rows) == 0 {
		timeline = P(css.Class("empty"), emptyMsg)
	} else {
		dayProps := make([]activityDayProps, 0, len(prepared.Days))
		for _, dayGroup := range prepared.Days {
			day := uistate.T("activity.dayUndated")
			if len(dayGroup.Rows) > 0 && !dayGroup.Rows[0].Entry.At.IsZero() {
				day = pr.FormatDate(dayGroup.Rows[0].Entry.At)
			}
			dayProps = append(dayProps, activityDayProps{Group: dayGroup, Label: day})
		}
		timeline = hhRowsList(MapKeyed(dayProps,
			func(day activityDayProps) any {
				if day.Group.Key == "" {
					return "undated"
				}
				return day.Group.Key
			},
			func(day activityDayProps) ui.Node { return ui.CreateElement(activityDay, day) },
		))
		if prepared.More > 0 {
			older := uistate.T("activity.older", prepared.More)
			if prepared.More == 1 {
				older = uistate.T("activity.olderOne")
			}
			timeline = Fragment(timeline, P(css.Class("row-meta", tw.TextFaint), Attr("data-testid", "activity-older"), older))
		}
	}

	return Div(css.Class("bento bento-record"),
		heroTile,
		rptTile("record-timeline", "1 / span 4",
			rptSection("sec-record-timeline", uistate.T("activity.timelineTitle"), filterControl, timeline)),
	)
}

// ─── prepared feed ───────────────────────────────────────────────────────────

const activityFeedMax = 50 // maximum rows shown on the timeline

// ─── small helpers (prefixed act* to avoid clashing with other screens) ───────

func actCapitalize(s string) string {
	if s == "" {
		return ""
	}
	if s[0] >= 'a' && s[0] <= 'z' {
		return string(s[0]-32) + s[1:]
	}
	return s
}

func actTruncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max] + "…"
}

// actFieldLabel humanizes a JSON field key for the diff lines: camelCase splits
// into words, a trailing "Id" drops (the value is already resolved to a name),
// and the result lowercases ("categoryId" → "category", "renameDesc" →
// "rename desc").
func actFieldLabel(key string) string {
	if key == "" {
		return key
	}
	var b []rune
	for i, r := range key {
		if i > 0 && r >= 'A' && r <= 'Z' {
			b = append(b, ' ')
		}
		b = append(b, r)
	}
	out := strings.ToLower(string(b))
	out = strings.TrimSuffix(out, " id")
	return out
}
