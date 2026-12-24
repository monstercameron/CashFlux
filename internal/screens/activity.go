// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

// Activity lists the changes to the household's data, newest first: what, when and by whom. The
// kernel's activity area decides all of it, and what undoing a change would do. Each row is its own
// component, so its button keeps a stable place among the hooks.
//
// Route: /activity.
import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/auditview"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/activity"
	"github.com/monstercameron/CashFlux/internal/money"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/state"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// activityRowProps is one change. TextOnly marks the newest change of this visit when a screen made
// it that does not use the kernel yet: the kernel has only its text, and the app can still undo it.
type activityRowProps struct {
	Change   activity.Change
	TextOnly bool
}

type activityDayProps struct {
	Day    activity.Day
	Label  string
	Newest string // the id of the newest change that the undo key takes back
}

func activityDay(props activityDayProps) ui.Node {
	return Fragment(
		Div(css.Class("act-day", tw.FontDisplay), props.Label),
		MapKeyed(props.Day.Changes,
			func(change activity.Change) any { return change.ID },
			func(change activity.Change) ui.Node {
				return ui.CreateElement(activityRow, activityRowProps{
					Change: change, TextOnly: change.State == activity.EarlierVersion && change.ID == props.Newest,
				})
			},
		),
	)
}

// activityUndoText takes back the change with this id and no other, when only its text is in the
// history. When it is no longer the newest, or its records have changed since, nothing happens and
// the notice says so.
func activityUndoText(changeID string) {
	accepted := auditview.UndoExpected(changeID, func(err error) {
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

// activityUndo undoes a change, or puts it back when it was undone. When others go along with it, it
// names them and asks first.
func activityUndo(changeID string) {
	host, err := uistate.Kernel()
	if err != nil {
		uistate.PostNotice(uistate.KernelProblem(err), true)
		return
	}
	plan, err := host.Activity.Plan(context.Background(), changeID)
	if err != nil {
		uistate.PostNotice(uistate.KernelProblem(err), true)
		return
	}
	if plan.Blocked != activity.NotBlocked {
		uistate.PostNotice(activityBlocked(plan.Blocked), true)
		return
	}
	done, ask, button := "activity.undoSavedNow", "activity.undoAlso", "activity.undoBtn"
	if plan.PutsBack {
		done, ask, button = "activity.backSaved", "activity.backAlso", "activity.backBtn"
	}
	run := func() {
		if _, err := host.Activity.Undo(context.Background(), changeID, plan.Stamp); err != nil {
			uistate.PostNotice(uistate.KernelProblem(err), true)
			return
		}
		uistate.PostNotice(uistate.T(done), false)
	}
	if len(plan.Also) == 0 {
		run()
		return
	}
	others := make([]string, len(plan.Also))
	for i, change := range plan.Also {
		others[i] = activityTitle(change)
	}
	uistate.ConfirmModalLabeled(uistate.T(ask, strings.Join(others, "; ")), uistate.T(button), !plan.PutsBack, func(ok bool) {
		if ok {
			run()
		}
	})
}

func activityBlocked(reason activity.Reason) string {
	switch reason {
	case activity.InUse:
		return uistate.T("kernel.undo.inUse")
	case activity.ChangedSince:
		return uistate.T("kernel.undo.changedSince")
	case activity.Books:
		return uistate.T("activity.undoBooks")
	}
	return uistate.T("kernel.undo.noValues")
}

// activityTitle says what happened to what: "Changed · Budget: Groceries". An earlier version wrote a
// sentence of its own.
func activityTitle(change activity.Change) string {
	if change.State == activity.EarlierVersion && change.Name != "" {
		return change.Name
	}
	title := uistate.T("activity.label."+string(change.Action)) + " · " + uistate.T("activity.kind."+string(change.Kind))
	if change.Name != "" {
		title += ": " + change.Name
	}
	if change.Records > 1 {
		title += " " + uistate.T("activity.andMore", change.Records-1)
	}
	return title
}

// activityWho names who or what made a change.
func activityWho(change activity.Change) string {
	switch change.Source {
	case activity.ByRule, activity.ByWorkflow:
		return uistate.T("activity.causeRule")
	case activity.ByImport:
		return uistate.T("activity.causeImport")
	case activity.ByAssistant:
		return uistate.T("activity.causeAI")
	case activity.ByItself:
		return uistate.T("activity.system")
	}
	return activityPerson(change.By)
}

func activityPerson(person activity.Person) string {
	switch {
	case person.You:
		return uistate.T("activity.user")
	case person.Name == "":
		return uistate.T("activity.someone")
	}
	return person.Name
}

// activityValue writes one side of a detail, and a dash for nothing.
func activityValue(key activity.FieldKey, value any) string {
	switch v := value.(type) {
	case money.Money:
		return fmtMoney(v)
	case money.Rate:
		if key == activity.FieldExchange {
			return v.Decimal(4)
		}
		if hundred, err := money.NewRate(100, 1); err == nil {
			return v.Mul(hundred).Decimal(2) + "%"
		}
	case time.Time:
		return uistate.LoadPrefs().FormatDate(v)
	case bool:
		if v {
			return uistate.T("common.yes")
		}
		return uistate.T("common.no")
	case int:
		return strconv.Itoa(v)
	case string:
		return v
	}
	return "—"
}

// activityFieldName turns the key of a detail into words: "targetDay" is "target day".
func activityFieldName(key activity.FieldKey) string {
	var b strings.Builder
	for _, r := range string(key) {
		if r >= 'A' && r <= 'Z' {
			b.WriteByte(' ')
		}
		b.WriteRune(r)
	}
	return strings.ToLower(b.String())
}

// activityWhyNot says why a change has no Undo, or "" when it has one or needs no reason.
func activityWhyNot(props activityRowProps) string {
	change := props.Change
	switch change.State {
	case activity.Undone, activity.UndoneForGood:
		return uistate.T("activity.wasUndone")
	case activity.TooOld:
		return uistate.T("kernel.undo.tooOld")
	case activity.Fixed:
		if change.Final != "" {
			return uistate.T(change.Final)
		}
		return uistate.T("kernel.undo.noValues")
	case activity.EarlierVersion:
		if !props.TextOnly {
			return uistate.T("activity.undoNone")
		}
	}
	return ""
}

// activityRow renders one change, with Undo when it can be taken back.
func activityRow(props activityRowProps) ui.Node {
	change := props.Change
	reverse := ui.UseEvent(func() {
		if props.TextOnly {
			activityUndoText(change.ID)
			return
		}
		activityUndo(change.ID)
	})

	rowCls := "row act-entry"
	switch change.Action {
	case activity.Added:
		rowCls += " act-add"
	case activity.Removed:
		rowCls += " act-del"
	}

	var detail ui.Node = Fragment()
	if len(change.Fields) > 0 {
		field := change.Fields[0]
		more := change.FieldCount - 1
		detail = Div(css.Class("act-diff"),
			Div(css.Class("act-diff-line"),
				Span(css.Class("act-diff-field"), activityFieldName(field.Key)),
				If(change.Action != activity.Added, Span(css.Class("act-diff-before"), activityValue(field.Key, field.Before))),
				If(change.Action == activity.Changed, Span(css.Class("act-diff-arrow"), Attr("aria-hidden", "true"), "→")),
				If(change.Action != activity.Removed, Span(css.Class("act-diff-after"), activityValue(field.Key, field.Now))),
			),
			If(more > 0, Div(css.Class("act-diff-line", tw.TextFaint), uistate.T("activity.moreChanges", more))),
		)
	}

	actorCls := css.Class("row-meta", tw.TextFaint)
	if change.Source != activity.ByHand && change.Source != activity.ByItself {
		actorCls = css.Class("act-cause")
	}
	button := ""
	switch {
	case change.State == activity.Possible, props.TextOnly:
		button = uistate.T("activity.undoBtn")
	case change.State == activity.Undone:
		button = uistate.T("activity.backBtn")
	}
	whyNot := activityWhyNot(props)
	name := change.Name
	if change.Records > 1 {
		name += " " + uistate.T("activity.andMore", change.Records-1)
	}

	return Div(ClassStr(rowCls), Attr("data-testid", "activity-entry-"+change.ID),
		Div(css.Class("row-main"),
			Div(css.Class("row-desc"),
				Span(css.Class(tw.FontMedium), uistate.T("activity.label."+string(change.Action))),
				Span(css.Class("row-meta", tw.TextFaint), " · "+uistate.T("activity.kind."+string(change.Kind))),
			),
			Span(css.Class("row-meta"), name),
			detail,
			If(whyNot != "", Div(css.Class("act-undo", tw.TextFaint), Attr("data-testid", "act-undo-"+change.ID), whyNot)),
		),
		Div(css.Class("row-aside"),
			Span(actorCls, Attr("data-testid", "act-actor"), activityWho(change)),
			If(!change.At.IsZero(), Span(css.Class("row-meta", tw.TextFaint), change.At.Format("3:04 PM"))),
			If(button != "",
				Button(
					css.Class("btn btn-xs"),
					Type("button"),
					Attr("data-testid", "activity-undo-"+change.ID),
					Attr("aria-label", button),
					OnClick(reverse),
					button,
				),
			),
		),
	)
}

// activityFilterAtomID is the state atom key for the filter by kind of record. The empty string
// means all of them.
const activityFilterAtomID = "activity:entityFilter"

func activityKindOptions() []uiw.SelectOption {
	groups := []struct {
		group activity.Group
		label string
	}{
		{activity.Everything, "activity.filterAll"}, {activity.Transactions, "activity.filterTransaction"},
		{activity.Accounts, "activity.filterAccount"}, {activity.Bills, "activity.filterBill"},
		{activity.Budgets, "activity.filterBudget"}, {activity.Goals, "activity.filterGoal"},
		{activity.ToDos, "activity.filterTask"}, {activity.Categories, "activity.filterCategory"},
		{activity.Files, "activity.filterFile"}, {activity.Household, "activity.filterHousehold"},
		{activity.AnythingElse, "activity.filterOther"},
	}
	options := make([]uiw.SelectOption, len(groups))
	for i, g := range groups {
		options[i] = uiw.SelectOption{Value: string(g.group), Label: uistate.T(g.label)}
	}
	return options
}

// Activity is the Activity screen: the history of changes, with a filter by kind of record.
func Activity() ui.Node {
	if appstate.Default == nil {
		return uiw.Card(uiw.CardProps{Body: P(css.Class("empty"), uistate.T("common.notReady"))})
	}
	_ = uistate.UseDataRevision().Get() // re-render on every change, undo, import and wipe

	filterAtom := state.UseAtom(activityFilterAtomID, "")
	selected := filterAtom.Get()
	pr := uistate.UsePrefs().Get()

	host, err := uistate.Kernel()
	var page activity.Page
	if err == nil {
		page, err = host.Activity.Page(context.Background(), activity.View{Group: activity.Group(selected)})
	}
	if errors.Is(err, kernel.ErrBusy) {
		return uiw.Card(uiw.CardProps{Body: P(css.Class("empty"), Attr("role", "status"), uistate.T("kernel.busy"))})
	}
	if err != nil {
		return uiw.Card(uiw.CardProps{Body: P(css.Class("empty"), Attr("role", "alert"), uistate.T("activity.unreadable"))})
	}
	shown := 0
	for _, day := range page.Days {
		shown += len(day.Changes)
	}

	filterControl := Div(css.Class("act-filter"), uiw.SelectInput(uiw.SelectInputProps{
		Options:   activityKindOptions(),
		Selected:  selected,
		OnChange:  func(v string) { filterAtom.Set(v) },
		AriaLabel: uistate.T("activity.filterLabel"),
		TestID:    "activity-entity-filter",
	}))

	// ── Hero: the record's size, who changed what today, and the latest change. ─
	chips := []ui.Node{
		rptChip(uistate.T("activity.chipShown"), strconv.Itoa(shown), ""),
		rptChip(uistate.T("activity.chipYou"), strconv.Itoa(page.Opening.Mine), ""),
		rptChip(uistate.T("activity.chipOthers"), strconv.Itoa(page.Opening.Count-page.Opening.Mine), ""),
	}
	takeaway := uistate.T("act.takeEmpty")
	if shown > 0 {
		latest := page.Days[0].Changes[0]
		when := activityWho(latest)
		if !latest.Day.IsZero() {
			when += ", " + pr.FormatDate(latest.Day)
		}
		takeaway = uistate.T("act.takeLast", activityTitle(latest), when)
	}
	heroBody := Div(css.Class("rpt-hero"), Attr("id", "sec-record-hero"),
		P(css.Class("rpt-hero-eyebrow", tw.TextDim), uistate.T("activity.eyebrowTail")),
		Div(css.Class("rpt-hero-main"),
			Div(
				Div(css.Class("rpt-hero-label", tw.TextDim), uistate.T("activity.heroLabel")),
				Div(ClassStr("rpt-hero-value "+tw.Fold(tw.FontDisplay)), strconv.Itoa(page.Matching)),
			),
		),
		Div(css.Class("debt-chips"), chips),
		P(ClassStr("rpt-takeaway "+tw.Fold(tw.FontDisplay)), Attr("data-testid", "record-takeaway"), takeaway),
	)
	heroTile := rptTile("record-hero", "1 / span 4", rptSection("", uistate.T("activity.heroTitle"), nil, heroBody))

	// ── Timeline: changes grouped under serif day dividers. ────────────────────
	return Div(css.Class("bento bento-record"),
		heroTile,
		rptTile("record-timeline", "1 / span 4",
			rptSection("sec-record-timeline", uistate.T("activity.timelineTitle"), filterControl, activityTimeline(page, shown, selected != "", pr.FormatDate))),
	)
}

func activityTimeline(page activity.Page, shown int, filtered bool, date func(time.Time) string) ui.Node {
	if shown == 0 {
		empty := "activity.empty"
		if filtered {
			empty = "activity.noneMatch"
		}
		return P(css.Class("empty"), uistate.T(empty))
	}
	newest := auditview.NewestUndoID()
	days := make([]activityDayProps, len(page.Days))
	for i, day := range page.Days {
		days[i] = activityDayProps{Day: day, Label: uistate.T("activity.dayUndated"), Newest: newest}
		if !day.Day.IsZero() {
			days[i].Label = date(day.Day)
		}
	}
	timeline := hhRowsList(MapKeyed(days,
		func(day activityDayProps) any { return day.Day.Day.Format(time.DateOnly) },
		func(day activityDayProps) ui.Node { return ui.CreateElement(activityDay, day) },
	))
	if older := page.Matching - shown; older > 0 {
		return Fragment(timeline, P(css.Class("row-meta", tw.TextFaint), Attr("data-testid", "activity-older"),
			uistate.TN("activity.olderOne", "activity.older", older)))
	}
	return timeline
}
