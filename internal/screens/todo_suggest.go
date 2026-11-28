// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/freshness"
	"github.com/monstercameron/CashFlux/internal/icon"
	"github.com/monstercameron/CashFlux/internal/id"
	"github.com/monstercameron/CashFlux/internal/tasksuggest"
	"github.com/monstercameron/CashFlux/internal/taskview"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// suggestDismissKey is the KV slot holding dismissed suggestion keys → unix
// seconds. A dismissal suppresses that suggestion for suggestSnoozeDays, then
// the condition (if still unresolved) may propose again — self-healing, never
// forever-silent.
const suggestDismissKey = "cashflux:tasksuggest:dismissed"

const suggestSnoozeDays = 30

func loadSuggestDismissals() map[string]int64 {
	out := map[string]int64{}
	if raw := uistate.KVGet(suggestDismissKey); raw != "" {
		_ = json.Unmarshal([]byte(raw), &out)
	}
	return out
}

func saveSuggestDismissal(key string, at time.Time) {
	m := loadSuggestDismissals()
	m[key] = at.Unix()
	if b, err := json.Marshal(m); err == nil {
		uistate.KVSet(suggestDismissKey, string(b))
	}
}

// suggestTitle renders a suggestion's localized task title.
func suggestTitle(s tasksuggest.Suggestion) string {
	switch s.Kind {
	case tasksuggest.KindStaleAccount:
		return uistate.T("todo.suggestStale", s.Name)
	case tasksuggest.KindUnreviewed:
		// UX-10: same count, same name as the transactions page's Review inbox.
		return uistate.T("todo.suggestReviewInbox", s.Count)
	default:
		return uistate.T("todo.suggestOverspent", s.Name)
	}
}

// todoSuggestStrip is the "Suggested" section above the task list: deterministic
// condition scans (tasksuggest.Scan) proposed as one-click tasks — never created
// silently. Add posts the task (with its self-resolve condition where one
// exists); Dismiss snoozes the proposal for a month.
func todoSuggestStrip(app *appstate.App) ui.Node {
	return todoSuggestStripAt(app, time.Now())
}

// todoSuggestStripAt keeps the clock explicit for freshness-boundary tests.
func todoSuggestStripAt(app *appstate.App, now time.Time) ui.Node {
	_ = uistate.UseDataRevision().Get()
	// Collapse state declared before any early return so the hook slot is stable.
	sectionOpen := uistate.UseTodoSuggestOpen()
	toggle := ui.UseEvent(Prevent(func() { sectionOpen.Set(!sectionOpen.Get()) }))
	toggleClick := OnClick(toggle)
	key := ""
	var freshnessKey strings.Builder
	if app != nil {
		key = revKey(app)
		// Freshness deadlines and snoozes can expire within the same calendar
		// day without a write. Include their current state in the memo key so
		// those transitions refresh suggestions on the next render.
		windows := app.FreshnessWindows()
		for _, account := range app.Accounts() {
			if freshness.IsStale(account, windows, now) {
				freshnessKey.WriteByte('1')
			} else {
				freshnessKey.WriteByte('0')
			}
		}
	}
	suggestions := ui.UseMemo(func() []tasksuggest.Suggestion {
		if app == nil {
			return nil
		}
		s := app.Settings()
		rates := currency.Rates{Base: s.BaseCurrency, Rates: s.FXRates}
		return tasksuggest.Scan(app.Accounts(), budgetLedgerForApp(app), app.Budgets(),
			app.FreshnessWindows(), rates, now, uistate.LoadPrefs().WeekStartWeekday())
	}, key, now.Format("2006-01-02"), freshnessKey.String())
	dismissed := ui.UseMemo(loadSuggestDismissals, key)
	if app == nil {
		return Fragment()
	}

	// Drop dismissed-within-snooze and already-open proposals (an open task
	// linked to the same entity from a prior Add).
	open := taskSnapshot(app, now.Format("2006-01-02")).OpenLinks
	kept := suggestions[:0:0]
	for _, sg := range suggestions {
		if at, ok := dismissed[sg.Key]; ok && now.Sub(time.Unix(at, 0)) < suggestSnoozeDays*24*time.Hour {
			continue
		}
		if sg.RelatedID != "" && open[taskview.Link{Type: sg.RelatedType, ID: sg.RelatedID}] {
			continue
		}
		kept = append(kept, sg)
	}
	if len(kept) == 0 {
		return Fragment()
	}

	// A clearly-labeled, collapsible section that sits BELOW the committed list. The header
	// counts what's waiting ("Suggested for you (N)"); the proposals render only when the
	// user expands it, so nudges never crowd their own tasks.
	header := Button(css.Class("todo-suggest-head"), Type("button"),
		Attr("data-testid", "todo-suggest-toggle"),
		Attr("aria-expanded", ariaBool(sectionOpen.Get())),
		Attr("aria-controls", "todo-suggest-body"),
		toggleClick,
		uiw.Icon(icon.Sparkles, css.Class("todo-suggest-icon", tw.ShrinkO, tw.W4, tw.H4)),
		Span(css.Class("todo-suggest-title-wrap"),
			Span(css.Class("todo-suggest-heading"), uistate.T("todo.suggestForYou", len(kept))),
			Span(css.Class("todo-suggest-sub"), uistate.T("todoRedesign.suggestSub")),
		),
		uiw.Pill(uiw.PillProps{Label: fmt.Sprintf("%d", len(kept)), Tone: uiw.PillAccent}),
		uiw.Icon(icon.ChevronRight, css.Class("todo-suggest-caret", tw.W4, tw.H4)),
	)
	var body ui.Node = Fragment()
	if sectionOpen.Get() {
		body = Div(css.Class("todo-suggest-body cf-reveal"), Attr("id", "todo-suggest-body"),
			MapKeyed(kept, func(sg tasksuggest.Suggestion) any { return sg.Key }, func(sg tasksuggest.Suggestion) ui.Node {
				return ui.CreateElement(todoSuggestRow, todoSuggestRowProps{S: sg, App: app})
			}))
	}
	return Div(css.Class("todo-suggest"), Attr("data-testid", "todo-suggest-strip"), header, body)
}

type todoSuggestRowProps struct {
	S   tasksuggest.Suggestion
	App *appstate.App
}

// todoSuggestRow is one proposal line with its Add / Dismiss actions. Its own
// component so the click hooks sit at stable positions per row.
func todoSuggestRow(props todoSuggestRowProps) ui.Node {
	sg := props.S
	title := suggestTitle(sg)
	add := ui.UseEvent(Prevent(func() {
		app := props.App
		if app == nil {
			return
		}
		task := domain.Task{
			ID: id.New(), Title: title, Status: domain.StatusOpen,
			Priority: domain.PriorityMedium, Source: domain.SourceNudge,
			Due:         time.Now().AddDate(0, 0, sg.DueDays),
			RelatedType: sg.RelatedType, RelatedID: sg.RelatedID,
			Resolve: sg.Resolve,
		}
		if err := app.PutTask(task); err != nil {
			uistate.PostNotice(err.Error(), true)
			return
		}
		saveSuggestDismissal(sg.Key, time.Now())
		uistate.BumpDataRevision()
		uistate.PostUndoable(uistate.T("todo.suggestAdded", title))
	}))
	dismiss := ui.UseEvent(Prevent(func() {
		saveSuggestDismissal(sg.Key, time.Now())
		uistate.BumpDataRevision()
		uistate.PostNotice(uistate.T("todo.suggestDismissed"), false)
	}))
	return Div(css.Class("todo-suggest-row"), Attr("data-testid", "todo-suggest-"+sg.Key),
		uiw.Icon(icon.Sparkles, css.Class("todo-suggest-icon", tw.ShrinkO, tw.W4, tw.H4)),
		Span(css.Class("todo-suggest-row-title"), title),
		Div(css.Class("todo-suggest-row-actions"),
			Button(css.Class("btn", "btn-sm", "btn-primary"), Type("button"),
				Attr("data-testid", "todo-suggest-add-"+sg.Key), OnClick(add), uistate.T("todo.suggestAdd")),
			Button(css.Class("btn", "btn-sm"), Type("button"),
				Attr("data-testid", "todo-suggest-dismiss-"+sg.Key), OnClick(dismiss), uistate.T("todo.suggestDismiss")),
		),
	)
}
