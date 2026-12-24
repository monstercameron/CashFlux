// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"cmp"
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountpicker"
	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/icon"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/tasks"
	"github.com/monstercameron/CashFlux/internal/prefs"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// cadenceSelectOptions converts the cadence constants to []uiw.SelectOption for
// use with uiw.SelectInput.
func cadenceSelectOptions(selected string) []uiw.SelectOption {
	return []uiw.SelectOption{
		{Value: "", Label: uistate.T("todo.repeatNone")},
		{Value: string(domain.CadenceWeekly), Label: uistate.T("todo.repeatWeekly")},
		{Value: string(domain.CadenceMonthly), Label: uistate.T("todo.repeatMonthly")},
		{Value: string(domain.CadenceQuarterly), Label: uistate.T("todo.repeatQuarterly")},
		{Value: string(domain.CadenceYearly), Label: uistate.T("todo.repeatYearly")},
	}
}

// reminderLeadSelectOptions returns the fixed "Remind me" lead choices for a
// recurring task, mapping a days-before-due value (as a string) to a plain label.
// 0 = on the due date; the positive values open the reminder window early.
func reminderLeadSelectOptions() []uiw.SelectOption {
	return []uiw.SelectOption{
		{Value: "0", Label: uistate.T("todo.remindOnDue")},
		{Value: "1", Label: uistate.T("todo.remind1Day")},
		{Value: "3", Label: uistate.T("todo.remind3Days")},
		{Value: "7", Label: uistate.T("todo.remind1Week")},
	}
}

// linkTypeSelectOptions converts link-type constants to []uiw.SelectOption.
func linkTypeSelectOptions(selected string) []uiw.SelectOption {
	none := string(domain.RelatedNone)
	return []uiw.SelectOption{
		{Value: none, Label: uistate.T("todo.linkNone")},
		{Value: string(domain.RelatedAccount), Label: uistate.T("todo.linkAccount")},
		{Value: string(domain.RelatedBudget), Label: uistate.T("todo.linkBudget")},
		{Value: string(domain.RelatedGoal), Label: uistate.T("todo.linkGoal")},
		{Value: string(domain.RelatedTransaction), Label: uistate.T("todo.linkTransaction")},
	}
}

// buildEntitySelectOptions lists the budgets, goals or transactions a task can
// link to, for use with uiw.SelectInput. Accounts use [taskAccountLinkPicker].
func buildEntitySelectOptions(
	rt domain.RelatedType,
	selectedID string,
	budgets []domain.Budget,
	goals []domain.Goal,
	txns []domain.Transaction,
	pr prefs.Prefs,
) []uiw.SelectOption {
	opts := []uiw.SelectOption{{Value: "", Label: uistate.T("todo.linkEntity")}}
	switch rt {
	case domain.RelatedBudget:
		for _, b := range budgets {
			opts = append(opts, uiw.SelectOption{Value: b.ID, Label: b.Name})
		}
	case domain.RelatedGoal:
		for _, g := range goals {
			opts = append(opts, uiw.SelectOption{Value: g.ID, Label: g.Name})
		}
	case domain.RelatedTransaction:
		for _, tx := range txns {
			// The day and the amount tell two payments to the same payee apart.
			label := cmp.Or(tx.Payee, tx.Desc) + " · " + pr.FormatDate(tx.Date) + " · " + fmtMoney(tx.Amount)
			opts = append(opts, uiw.SelectOption{Value: tx.ID, Label: label})
		}
	}
	return opts
}

// taskAccountLinkPicker picks the account a task links to.
func taskAccountLinkPicker(id string, accounts []domain.Account, selected string, onChange func(id string)) ui.Node {
	return accountpicker.Picker(accountpicker.Props{
		ID:         id,
		Label:      uistate.T("todo.linkAccount"),
		Accounts:   accounts,
		Selected:   selected,
		OnChange:   onChange,
		ClearLabel: uistate.T("todo.linkEntity"),
	})
}

// TaskAddFormProps configures the TaskAddForm component.
type TaskAddFormProps struct {
	// OnDone is called after a successful add so the caller (e.g. AddHost) can
	// close the modal. On a validation error the form stays open and OnDone is
	// not called.
	OnDone func()
	// ParentID, when set, makes the created task a sub-task of that parent — so the
	// full compose form (not a bare prompt) can create a nested to-do.
	ParentID string
	// PresetDue, when set (ISO yyyy-mm-dd), seeds the Due date field — used by the
	// To-do calendar view so clicking a day starts a task already scheduled for it.
	PresetDue string
	// PresetTitle / PresetLinkType / PresetLinkID pre-fill the form when it's opened
	// from another surface — e.g. a transaction's "Add follow-up task…" seeds a title
	// and a pre-selected transaction link. Empty values leave the field at its default.
	PresetTitle    string
	PresetLinkType string
	PresetLinkID   string
	// PresetNotes pre-fills the notes field — used by the "Track cancellation" /
	// "Negotiation tips" helpers to seed a step-by-step checklist.
	PresetNotes string
	// PresetPriority pre-selects the priority (a domain.TaskPriority value), so an
	// add opened from the board's High lane lands in High (DP-F5a). Empty leaves
	// the form's own default.
	PresetPriority string
}

// TaskAddForm is the standalone add-a-task form. It owns all its state and
// handlers. On success it calls props.OnDone; on error it shows an inline
// message and stays open. Extracted from Todo() for use in the AddHost modal.
func TaskAddForm(props TaskAddFormProps) ui.Node {
	return ui.CreateElement(taskAddForm, props)
}

func taskAddForm(props TaskAddFormProps) ui.Node {
	app := appstate.Default
	if app == nil {
		return P(css.Class("empty"), uistate.T("common.notReady"))
	}
	done := props.OnDone
	if done == nil {
		done = func() {}
	}

	accounts := app.Accounts()
	budgets := app.Budgets()
	goals := app.Goals()
	txns := app.Transactions()

	pr := uistate.UsePrefs().Get()
	title := ui.UseState(props.PresetTitle)
	// The preset seeds the INITIAL value only. UseState ignores its argument after
	// the first render, which is the behaviour wanted here: a user who changes the
	// priority must not have it snap back on the next re-render.
	initialPriority := string(domain.PriorityMedium)
	if p := domain.TaskPriority(props.PresetPriority); p.Valid() {
		initialPriority = props.PresetPriority
	}
	priority := ui.UseState(initialPriority)
	dueStr := ui.UseState(props.PresetDue)
	notes := ui.UseState(props.PresetNotes)
	errMsg := ui.UseState("")
	draftID := ui.UseState(kernel.NewID())
	presetLinkType := props.PresetLinkType
	if presetLinkType == "" {
		presetLinkType = string(domain.RelatedNone)
	}
	addLinkType := ui.UseState(presetLinkType)
	addLinkID := ui.UseState(props.PresetLinkID)
	addRecur := ui.UseState("")
	addRemind := ui.UseState("0") // ReminderLeadDays as a string; only meaningful when recurring
	addMember := ui.UseState("")  // assignee (Task.MemberID); "" = anyone

	onTitle := ui.UseEvent(func(v string) { title.Set(v) })
	onDue := ui.UseEvent(func(v string) { dueStr.Set(v) })
	onNotes := ui.UseEvent(func(v string) { notes.Set(v) })
	// Priority segments (echo the list's check-ring colours). Fixed count, so these
	// hooks sit at stable positions.
	setLow := ui.UseEvent(Prevent(func() { priority.Set(string(domain.PriorityLow)) }))
	setMed := ui.UseEvent(Prevent(func() { priority.Set(string(domain.PriorityMedium)) }))
	setHigh := ui.UseEvent(Prevent(func() { priority.Set(string(domain.PriorityHigh)) }))
	// Quick-date chips.
	quickToday := ui.UseEvent(Prevent(func() { dueStr.Set(dateutil.FormatDate(time.Now())) }))
	quickWeek := ui.UseEvent(Prevent(func() { dueStr.Set(dateutil.FormatDate(time.Now().AddDate(0, 0, 7))) }))
	quickClear := ui.UseEvent(Prevent(func() { dueStr.Set("") }))
	cancel := ui.UseEvent(Prevent(func() { done() }))

	add := ui.UseEvent(Prevent(func() {
		fields := taskFields{Title: title.Get(), Notes: notes.Get(), Due: dueStr.Get(), Priority: priority.Get(), LinkKind: addLinkType.Get(),
			LinkID: addLinkID.Get(), MemberID: addMember.Get(), Repeat: addRecur.Get(), Remind: addRemind.Get()}
		if problem := withTasks(func(ctx context.Context, api tasks.API) error {
			input, err := fields.input()
			if err != nil {
				return err
			}
			_, err = api.Add(ctx, tasks.Draft{ID: draftID.Get(), ParentID: props.ParentID, Fields: input})
			return err
		}); problem != "" {
			errMsg.Set(problem)
			return
		}
		draftID.Set(kernel.NewID())
		title.Set("")
		dueStr.Set("")
		notes.Set("")
		priority.Set(string(domain.PriorityMedium))
		addLinkType.Set(string(domain.RelatedNone))
		addLinkID.Set("")
		addRecur.Set("")
		addRemind.Set("0")
		errMsg.Set("")
		uistate.ResetTodoPage() // return to the top page so the new task is on-screen
		uistate.PostNotice(uistate.T("todo.taskAdded"), false)
		done()
	}))

	// Priority segmented control — three tinted pills that mirror the to-do list's
	// check-ring colours (faint low / accent medium / red high).
	seg := func(val, label string, on ui.Handler) ui.Node {
		cls := "task-seg-btn p-" + val
		if priority.Get() == val {
			cls += " is-active"
		}
		return Button(ClassStr(cls), Type("button"), Attr("role", "radio"), Attr("aria-checked", ariaBool(priority.Get() == val)),
			Attr("data-testid", "task-prio-"+val), OnClick(on),
			Span(css.Class("task-seg-dot")), Span(label))
	}

	curAddType := domain.RelatedType(addLinkType.Get())
	var addEntitySelect ui.Node = Fragment()
	switch {
	case curAddType == domain.RelatedAccount:
		addEntitySelect = taskAccountLinkPicker("task-add-link-account", accounts, addLinkID.Get(), func(id string) { addLinkID.Set(id) })
	case curAddType != domain.RelatedNone && curAddType != "":
		entityOpts := buildEntitySelectOptions(curAddType, addLinkID.Get(), budgets, goals, txns, pr)
		addEntitySelect = uiw.SelectInput(uiw.SelectInputProps{
			Options: entityOpts, Selected: addLinkID.Get(),
			OnChange: func(v string) { addLinkID.Set(v) }, AriaLabel: uistate.T("todo.linkEntity"),
		})
	}

	// The reminder-lead control only appears once the task is set to repeat — a
	// one-shot has nothing to remind against beyond its own due date.
	// Repeat + Remind me are both anchored to a DUE DATE (a reminder fires N days
	// before it; a recurrence advances it), so they only appear once a due date is
	// set — and a reminder works for any dated task, recurring or not.
	hasDue := strings.TrimSpace(dueStr.Get()) != ""
	// C368: when no due date is set the Repeat + Remind controls stay hidden (they
	// anchor to a due date) — which is exactly why the reviewer thought recurrence
	// was missing. A quiet hint tells the user the controls appear once a due date
	// is set, so the capability is discoverable rather than silent.
	var scheduleHint ui.Node = Fragment()
	if !hasDue {
		scheduleHint = Div(css.Class("tc-rail-row"),
			Span(css.Class(tw.TextFaint, tw.FontXS), Attr("data-testid", "task-add-schedule-hint"),
				uistate.T("todo.repeatNeedsDue")))
	}
	var remindRow, repeatRow ui.Node = Fragment(), Fragment()
	if hasDue {
		remindRow = Div(css.Class("tc-rail-row"),
			Span(css.Class("tc-rail-label"), uistate.T("todo.remind")),
			uiw.SelectInput(uiw.SelectInputProps{
				Options: reminderLeadSelectOptions(), Selected: addRemind.Get(),
				OnChange: func(v string) { addRemind.Set(v) }, AriaLabel: uistate.T("todo.remind"), TestID: "task-add-remind",
			}),
		)
		repeatRow = Div(css.Class("tc-rail-row"),
			Span(css.Class("tc-rail-label"), uistate.T("todo.repeat")),
			uiw.SelectInput(uiw.SelectInputProps{
				Options: cadenceSelectOptions(addRecur.Get()), Selected: addRecur.Get(),
				OnChange: func(v string) { addRecur.Set(v) }, AriaLabel: uistate.T("todo.repeat"), TestID: "task-add-repeat",
			}),
		)
	}

	// Live summary shown in the footer — reads back the slip as you build it
	// ("High priority · due Jul 1 · Weekly · Links to").
	// Kept compact so the whole slip fits the modal footer without truncating to a
	// dangling "· …": the priority word alone (the coloured spine already signals it)
	// and a bare date (no "due" prefix).
	plabel, _ := priorityMeta(domain.TaskPriority(priority.Get()))
	sum := []string{plabel}
	if ds := strings.TrimSpace(dueStr.Get()); ds != "" {
		if d, derr := dateutil.ParseDate(ds); derr == nil {
			sum = append(sum, pr.FormatDate(d))
		}
	}
	if hasDue {
		if addRecur.Get() != "" {
			sum = append(sum, taskCadenceLabel(domain.RecurringCadence(addRecur.Get())))
		}
		if n, perr := strconv.Atoi(addRemind.Get()); perr == nil && n > 0 {
			sum = append(sum, taskReminderLabel(n))
		}
	}
	if curAddType != domain.RelatedNone && curAddType != "" {
		sum = append(sum, uistate.T("todo.linkTo"))
	}
	summary := strings.Join(sum, " · ")

	// DP-F5b: when the form was opened from a calendar day, say which day. The
	// native date input shows the value, but a date field the user did not fill is
	// easy to read past — and picking the wrong day on a calendar is exactly the
	// mistake this form is used to avoid. Only when SEEDED: on an ordinary add the
	// subtitle would restate a field the user just typed.
	var seededDay ui.Node = Fragment()
	if props.PresetDue != "" {
		if d, derr := dateutil.ParseDate(props.PresetDue); derr == nil {
			seededDay = P(css.Class("tc-seeded-day"), Attr("data-testid", "task-add-seeded-day"),
				uistate.T("todo.schedulingFor", pr.FormatDate(d)))
		}
	}

	return Form(css.Class("tc"), Attr("data-testid", "task-add-form"), OnSubmit(add),
		seededDay,
		Div(css.Class("tc-main"),
			// LEFT — the writing zone. A live priority "spine" (the coloured left edge)
			// glows faint / green / red as you pick priority: the slip is tinted by its urgency.
			Div(ClassStr("tc-write p-"+string(priority.Get())),
				Input(append(append([]any{css.Class("tc-title"), Attr("id", "task-add"), Attr("autofocus", ""), Type("text"), Attr("aria-required", "true"), Attr("aria-label", uistate.T("todo.titleLabel")), Placeholder(uistate.T("todo.titlePlaceholder")), OnInput(onTitle)}, errAttrs("todo-err", errMsg.Get())...), uiw.FieldValue(title.Get()))...),
				errText("todo-err", errMsg.Get()),
				// SM-14: read the date (and any repeat) out of what was typed and offer
				// it, rather than rewriting a field somebody is still typing in.
				ui.CreateElement(taskParseHint, taskParseHintProps{
					Raw: title.Get(),
					OnApply: applyTaskParse(
						func(v string) { title.Set(v) },
						func(v string) { dueStr.Set(v) },
						func(v string) { addRecur.Set(v) },
					),
				}),
				uiw.TextAreaInput(uiw.TextFieldProps{
					Class:       "tc-notes",
					AriaLabel:   uistate.T("todo.notesEdit"),
					Placeholder: uistate.T("todo.notesCompose"),
					OnInput:     onNotes,
					Value:       notes.Get(),
				}),
			),
			// RIGHT — the details rail (an inspector, not a labelled-field stack).
			Div(css.Class("tc-rail"),
				H3(css.Class("tc-rail-head"), uistate.T("todo.detailsHead")),
				Div(css.Class("tc-rail-row"),
					Span(css.Class("tc-rail-label"), uistate.T("priority.label")),
					Div(css.Class("task-seg", "is-rail"), Attr("role", "radiogroup"), Attr("aria-label", uistate.T("priority.label")),
						seg(string(domain.PriorityLow), uistate.T("priority.low"), setLow),
						seg(string(domain.PriorityMedium), uistate.T("priority.medium"), setMed),
						seg(string(domain.PriorityHigh), uistate.T("priority.high"), setHigh),
					),
				),
				Div(css.Class("tc-rail-row"),
					Span(css.Class("tc-rail-label"), uistate.T("common.dueDate")),
					Input(css.Class("field"), Type("date"), Attr("aria-label", uistate.T("common.dueDate")), OnInput(onDue), uiw.FieldValue(dueStr.Get())),
					Div(css.Class("task-quick"),
						Button(css.Class("task-quick-chip"), Type("button"), Attr("data-testid", "task-quick-today"), OnClick(quickToday), uistate.T("todo.quickToday")),
						Button(css.Class("task-quick-chip"), Type("button"), Attr("data-testid", "task-quick-week"), OnClick(quickWeek), uistate.T("todo.quickWeek")),
						Button(css.Class("task-quick-chip", "is-clear"), Type("button"), Attr("data-testid", "task-quick-clear"), OnClick(quickClear), uistate.T("todo.quickClear")),
					),
				),
				// Remind me sits directly under Due date (it's anchored to it), then Repeat.
				remindRow,
				repeatRow,
				scheduleHint,
				// Assignee — only when the household actually has people to pick
				// between (a solo user never sees a one-option select).
				If(len(app.Members()) >= 2, Div(css.Class("tc-rail-row"),
					Span(css.Class("tc-rail-label"), uistate.T("todo.assignTo")),
					uiw.SelectInput(uiw.SelectInputProps{
						Options: taskAssigneeOptions(app.Members(), addMember.Get()), Selected: addMember.Get(),
						OnChange: func(v string) { addMember.Set(v) }, AriaLabel: uistate.T("todo.assignTo"), TestID: "task-add-assignee",
					}),
				)),
				Div(css.Class("tc-rail-row"),
					Span(css.Class("tc-rail-label"), uistate.T("todo.linkTo")),
					uiw.SelectInput(uiw.SelectInputProps{
						Options: linkTypeSelectOptions(addLinkType.Get()), Selected: addLinkType.Get(),
						OnChange: func(v string) { addLinkType.Set(v); addLinkID.Set("") }, AriaLabel: uistate.T("todo.linkTo"),
					}),
					addEntitySelect,
				),
			),
		),
		// Footer — a live summary of the slip + the actions.
		Div(css.Class("tc-foot"),
			Span(css.Class("tc-summary"), Attr("data-testid", "task-summary"), summary),
			Div(css.Class("tc-foot-actions"),
				Button(css.Class("btn"), Type("button"), OnClick(cancel), uistate.T("action.cancel")),
				Button(css.Class("btn btn-primary", tw.InlineFlex, tw.ItemsCenter, tw.Gap15), Type("submit"), Attr("data-testid", "task-add-submit"),
					uiw.Icon(icon.PlusCircle, css.Class(tw.ShrinkO, tw.W4, tw.H4)), Span(uistate.T("todo.addTask"))),
			),
		),
	)
}

// taskAssigneeOptions builds the assignee select: "Anyone" first, then every
// household member. cur is kept selectable even if its member was deleted.
func taskAssigneeOptions(members []domain.Member, cur string) []uiw.SelectOption {
	opts := []uiw.SelectOption{{Value: "", Label: uistate.T("todo.assignAnyone")}}
	seen := false
	for _, m := range members {
		if m.ID == cur {
			seen = true
		}
		opts = append(opts, uiw.SelectOption{Value: m.ID, Label: m.Name})
	}
	if cur != "" && !seen {
		opts = append(opts, uiw.SelectOption{Value: cur, Label: uistate.T("todo.assignUnknown")})
	}
	return opts
}

// taskFields is what the add and the edit form hold: the text of each control.
type taskFields struct {
	Title, Notes, Due, Priority, LinkKind, LinkID, MemberID, Repeat, Remind string
}

// input turns the controls' text into what the kernel takes. Everything but the format of the
// day is checked there.
func (f taskFields) input() (tasks.Fields, error) {
	out := tasks.Fields{Title: f.Title, Notes: f.Notes, Priority: tasks.Priority(f.Priority), LinkKind: tasks.LinkKind(f.LinkKind),
		LinkID: f.LinkID, MemberID: f.MemberID, Repeat: tasks.Repeat(f.Repeat)}
	if out.LinkKind == tasks.Unlinked {
		out.LinkID = ""
	}
	out.RemindDays, _ = strconv.Atoi(f.Remind)
	if day := strings.TrimSpace(f.Due); day != "" {
		due, err := dateutil.ParseDate(day)
		if err != nil {
			var problems kernel.Problems
			problems.Add("due", "todo.invalidDue")
			return out, problems.Err()
		}
		out.Due = due
	}
	return out, nil
}
