// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"context"
	"fmt"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/icon"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/tasks"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// suggestTitle renders a suggestion's localized task title.
func suggestTitle(s tasks.Suggestion) string {
	switch s.Kind {
	case tasks.StaleAccount:
		return uistate.T("todo.suggestStale", s.Name)
	case tasks.ReviewWaiting:
		// UX-10: same count, same name as the transactions page's Review inbox.
		return uistate.T("todo.suggestReviewInbox", s.Count)
	default:
		return uistate.T("todo.suggestOverspent", s.Name)
	}
}

// todoSuggestStrip is the "Suggested" section below the task list: things in the household's
// data worth a task, proposed one click away and never added silently. Dismissing one hides it
// for a month.
func todoSuggestStrip(app *appstate.App) ui.Node {
	_ = uistate.UseDataRevision().Get()
	sectionOpen := uistate.UseTodoSuggestOpen()
	toggle := ui.UseEvent(Prevent(func() { sectionOpen.Set(!sectionOpen.Get()) }))
	toggleClick := OnClick(toggle)
	if app == nil {
		return Fragment()
	}
	var kept []tasks.Suggestion
	if problem := withTasks(func(ctx context.Context, api tasks.API) (err error) {
		kept, err = api.Suggestions(ctx)
		return err
	}); problem != "" {
		return P(css.Class("err"), Attr("role", "alert"), problem)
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
			MapKeyed(kept, func(sg tasks.Suggestion) any { return sg.Key }, func(sg tasks.Suggestion) ui.Node {
				return ui.CreateElement(todoSuggestRow, todoSuggestRowProps{S: sg})
			}))
	}
	return Div(css.Class("todo-suggest"), Attr("data-testid", "todo-suggest-strip"), header, body)
}

type todoSuggestRowProps struct {
	S tasks.Suggestion
}

// todoSuggestRow is one proposal line with its Add / Dismiss actions. Its own
// component so the click hooks sit at stable positions per row.
func todoSuggestRow(props todoSuggestRowProps) ui.Node {
	sg := props.S
	title := suggestTitle(sg)
	add := ui.UseEvent(Prevent(func() {
		var receipt kernel.Receipt
		if problem := withTasks(func(ctx context.Context, api tasks.API) (err error) {
			receipt, err = api.AcceptSuggestion(ctx, sg.Key, kernel.NewID(), title)
			return err
		}); problem != "" {
			uistate.PostNotice(problem, true)
			return
		}
		uistate.PostKernelUndo(uistate.T("todo.suggestAdded", title), receipt)
	}))
	dismiss := ui.UseEvent(Prevent(func() {
		if problem := withTasks(func(ctx context.Context, api tasks.API) error {
			_, err := api.DismissSuggestion(ctx, sg.Key)
			return err
		}); problem != "" {
			uistate.PostNotice(problem, true)
			return
		}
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
