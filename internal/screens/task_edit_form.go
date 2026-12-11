// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/icon"
	"github.com/monstercameron/CashFlux/internal/id"
	"github.com/monstercameron/CashFlux/internal/tasktree"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// TaskEditFormProps drives the task editor rendered inside the shell-root flip
// modal (see internal/app TaskEditHost).
type TaskEditFormProps struct {
	TaskID string
	OnDone func() // clears the atom (closes the modal)
}

// TaskEditForm renders the refined two-zone task editor matching TaskAddForm:
// left writing zone with a live priority-colored spine, status pill + Mark
// done/Reopen action, serif title, and multi-line notes; right details
// inspector with Priority segmented pills, Due date + quick chips, Remind/Repeat
// pair, Assignee, and Link to + entity; pinned footer with Delete, live
// summary, Cancel, and Save.
func TaskEditForm(props TaskEditFormProps) ui.Node {
	_ = uistate.UseDataRevision().Get()
	pr := uistate.UsePrefs().Get()
	app := appstate.Default
	done := props.OnDone
	if done == nil {
		done = func() {}
	}

	var t domain.Task
	found := false
	if app != nil {
		for _, tt := range app.Tasks() {
			if tt.ID == props.TaskID {
				t, found = tt, true
				break
			}
		}
	}
	dueISO := ""
	if found && !t.Due.IsZero() {
		dueISO = dateutil.FormatDate(t.Due)
	}
	initPrio := string(t.Priority)
	if !domain.TaskPriority(initPrio).Valid() {
		initPrio = string(domain.PriorityMedium)
	}

	// All hooks unconditionally at stable positions.
	titleS := ui.UseState(t.Title)
	prioS := ui.UseState(initPrio)
	dueS := ui.UseState(dueISO)
	notesS := ui.UseState(t.Notes)
	linkTypeS := ui.UseState(string(t.RelatedType))
	linkIDS := ui.UseState(t.RelatedID)
	recurS := ui.UseState(string(t.Recurrence))
	remindS := ui.UseState(strconv.Itoa(t.ReminderLeadDays))
	memberS := ui.UseState(t.MemberID)
	errS := ui.UseState("")

	onTitle := ui.UseEvent(func(v string) { titleS.Set(v) })
	onDue := ui.UseEvent(func(v string) { dueS.Set(v) })
	onNotes := ui.UseEvent(func(v string) { notesS.Set(v) })

	setLow := ui.UseEvent(Prevent(func() { prioS.Set(string(domain.PriorityLow)) }))
	setMed := ui.UseEvent(Prevent(func() { prioS.Set(string(domain.PriorityMedium)) }))
	setHigh := ui.UseEvent(Prevent(func() { prioS.Set(string(domain.PriorityHigh)) }))

	quickToday := ui.UseEvent(Prevent(func() { dueS.Set(dateutil.FormatDate(time.Now())) }))
	quickWeek := ui.UseEvent(Prevent(func() { dueS.Set(dateutil.FormatDate(time.Now().AddDate(0, 0, 7))) }))
	quickClear := ui.UseEvent(Prevent(func() { dueS.Set("") }))
	cancel := ui.UseEvent(Prevent(func() { done() }))

	toggleStatus := ui.UseEvent(Prevent(func() {
		if app == nil || !found {
			return
		}
		if t.Status == domain.StatusDone {
			updated := t
			updated.Status = domain.StatusOpen
			if err := app.PutTask(updated); err != nil {
				errS.Set(err.Error())
				return
			}
		} else {
			if err := app.CompleteTask(t.ID, id.New(), time.Now()); err != nil {
				errS.Set(err.Error())
				return
			}
		}
		uistate.BumpDataRevision()
	}))

	deleteTask := ui.UseEvent(Prevent(func() {
		if app == nil || !found {
			return
		}
		name := strings.TrimSpace(titleS.Get())
		if name == "" {
			name = uistate.T("todo.thisTask")
		}
		uistate.ConfirmModal(uistate.T("todo.deleteConfirm", name), true, func(ok bool) {
			if !ok {
				return
			}
			tasks := app.Tasks()
			for _, desc := range tasktree.Descendants(tasks, t.ID) {
				_ = app.DeleteTask(desc)
			}
			if err := app.DeleteTask(t.ID); err != nil {
				errS.Set(err.Error())
				return
			}
			uistate.BumpDataRevision()
			done()
		})
	}))

	save := ui.UseEvent(Prevent(func() {
		if app == nil {
			done()
			return
		}
		if strings.TrimSpace(titleS.Get()) == "" {
			errS.Set(uistate.T("todo.titleRequired"))
			return
		}
		for _, tt := range app.Tasks() {
			if tt.ID != props.TaskID {
				continue
			}
			tt.Title = strings.TrimSpace(titleS.Get())
			if p := domain.TaskPriority(prioS.Get()); p.Valid() {
				tt.Priority = p
			}
			if ds := strings.TrimSpace(dueS.Get()); ds != "" {
				d, derr := dateutil.ParseDate(ds)
				if derr != nil {
					errS.Set(uistate.T("todo.invalidDue"))
					return
				}
				tt.Due = d
			} else {
				tt.Due = time.Time{}
			}
			tt.Notes = strings.TrimSpace(notesS.Get())
			tt.MemberID = memberS.Get()
			rt := domain.RelatedType(linkTypeS.Get())
			if rt == domain.RelatedNone || rt == "" {
				tt.RelatedType = domain.RelatedNone
				tt.RelatedID = ""
			} else {
				tt.RelatedType = rt
				tt.RelatedID = linkIDS.Get()
			}
			if !tt.Due.IsZero() {
				tt.Recurrence = domain.RecurringCadence(recurS.Get())
				if n, perr := strconv.Atoi(remindS.Get()); perr == nil {
					tt.ReminderLeadDays = n
				} else {
					tt.ReminderLeadDays = 0
				}
			} else {
				tt.Recurrence = ""
				tt.ReminderLeadDays = 0
			}
			if err := app.PutTask(tt); err != nil {
				errS.Set(err.Error())
				return
			}
			break
		}
		uistate.BumpDataRevision()
		done()
	}))

	if app == nil || !found {
		return Div(css.Class("acct-edit-form"), P(css.Class("empty"), uistate.T("common.notReady")))
	}

	seg := func(val, label string, on ui.Handler) ui.Node {
		cls := "task-seg-btn p-" + val
		if prioS.Get() == val {
			cls += " is-active"
		}
		return Button(ClassStr(cls), Type("button"), Attr("role", "radio"),
			Attr("aria-checked", ariaBool(prioS.Get() == val)),
			Attr("data-testid", "task-edit-prio-"+val), OnClick(on),
			Span(css.Class("task-seg-dot"), Attr("aria-hidden", "true")),
			Span(label))
	}

	// Status badge + one-click Mark done / Reopen toggle.
	isDone := t.Status == domain.StatusDone
	todayISO := dateutil.FormatDate(time.Now())
	statusLabel := uistate.T("todoRedesign.statusOpen")
	statusTone := uiw.PillAccent
	toggleLabel := uistate.T("todoRedesign.markDone")
	if isDone {
		statusLabel = uistate.T("todoRedesign.statusDone")
		statusTone = uiw.PillPositive
		toggleLabel = uistate.T("todoRedesign.reopen")
	} else if ds := strings.TrimSpace(dueS.Get()); ds != "" && ds < todayISO {
		statusLabel = uistate.T("todoRedesign.statusOverdue")
		statusTone = uiw.PillDanger
	}

	curType := domain.RelatedType(linkTypeS.Get())
	var entitySelect ui.Node = Fragment()
	switch {
	case curType == domain.RelatedAccount:
		entitySelect = taskAccountLinkPicker("task-edit-link-account-"+t.ID, app.Accounts(), linkIDS.Get(), func(id string) { linkIDS.Set(id) })
	case curType != domain.RelatedNone && curType != "":
		entityOpts := buildEntitySelectOptions(curType, linkIDS.Get(), app.Budgets(), app.Goals(), app.Transactions())
		entitySelect = uiw.SelectInput(uiw.SelectInputProps{
			Options: entityOpts, Selected: linkIDS.Get(),
			OnChange: func(v string) { linkIDS.Set(v) }, AriaLabel: uistate.T("todo.linkEntity"),
		})
	}

	editHasDue := strings.TrimSpace(dueS.Get()) != ""
	var scheduleSection ui.Node
	if editHasDue {
		scheduleSection = Div(css.Class("tc-rail-pair cf-reveal"),
			Div(css.Class("tc-rail-row"),
				Span(css.Class("tc-rail-label"), uistate.T("todo.remind")),
				uiw.SelectInput(uiw.SelectInputProps{
					Options: reminderLeadSelectOptions(), Selected: remindS.Get(),
					OnChange: func(v string) { remindS.Set(v) }, AriaLabel: uistate.T("todo.remind"), TestID: "task-edit-remind-" + t.ID,
				}),
			),
			Div(css.Class("tc-rail-row"),
				Span(css.Class("tc-rail-label"), uistate.T("todo.repeat")),
				uiw.SelectInput(uiw.SelectInputProps{
					Options: cadenceSelectOptions(recurS.Get()), Selected: recurS.Get(),
					OnChange: func(v string) { recurS.Set(v) }, AriaLabel: uistate.T("todo.repeat"), TestID: "task-edit-repeat-" + t.ID,
				}),
			),
		)
	} else {
		scheduleSection = Div(css.Class("tc-rail-row"),
			Span(css.Class(tw.TextFaint, tw.FontXS), Attr("data-testid", "task-edit-schedule-hint"),
				uistate.T("todo.repeatNeedsDue")),
		)
	}

	// Live summary line in footer.
	plabel, _ := priorityMeta(domain.TaskPriority(prioS.Get()))
	sum := []string{plabel}
	if ds := strings.TrimSpace(dueS.Get()); ds != "" {
		if d, derr := dateutil.ParseDate(ds); derr == nil {
			sum = append(sum, pr.FormatDate(d))
		}
	}
	if editHasDue {
		if recurS.Get() != "" {
			sum = append(sum, taskCadenceLabel(domain.RecurringCadence(recurS.Get())))
		}
		if n, perr := strconv.Atoi(remindS.Get()); perr == nil && n > 0 {
			sum = append(sum, taskReminderLabel(n))
		}
	}
	if mid := memberS.Get(); mid != "" {
		for _, m := range app.Members() {
			if m.ID == mid {
				sum = append(sum, m.Name)
				break
			}
		}
	}
	summary := strings.Join(sum, " · ")

	var errNode ui.Node = Fragment()
	if errS.Get() != "" {
		errNode = uiw.Callout(uiw.CalloutProps{
			Tone: uiw.CalloutDanger,
			Live: uiw.CalloutLiveAlert,
			Body: Text(errS.Get()),
		})
	}

	members := app.Members()
	return Form(css.Class("tc"), Attr("id", "task-edit-form"), Attr("data-testid", "task-edit-form"), OnSubmit(save),
		Div(css.Class("tc-main"),
			// LEFT — writing zone with live priority-colored spine.
			Div(ClassStr("tc-write p-"+prioS.Get()),
				Div(css.Class("tc-edit-bar"),
					uiw.Pill(uiw.PillProps{Label: statusLabel, Tone: statusTone, TestID: "task-edit-status-pill"}),
					Button(css.Class("btn btn-sm", tw.InlineFlex, tw.ItemsCenter, tw.Gap15), Type("button"),
						Attr("data-testid", "task-edit-toggle-status"), OnClick(toggleStatus),
						uiw.Icon(icon.Check, css.Class(tw.ShrinkO, tw.W35, tw.H35)),
						Span(toggleLabel)),
				),
				Input(css.Class("tc-title"), Attr("id", "task-edit-"+t.ID), Attr("autofocus", ""), Type("text"),
					Attr("aria-required", "true"), Attr("aria-label", uistate.T("todo.taskLabel")),
					Placeholder(uistate.T("todo.taskPlaceholder")), OnInput(onTitle), uiw.FieldValue(titleS.Get())),
				errNode,
				Label(css.Class("tc-notes-wrap"),
					Span(css.Class("tc-rail-label"), uistate.T("todoRedesign.notesLabel")),
					uiw.TextAreaInput(uiw.TextFieldProps{
						Class:       "tc-notes",
						AriaLabel:   uistate.T("todo.notesEdit"),
						Placeholder: uistate.T("todo.notesCompose"),
						OnInput:     onNotes,
						Value:       notesS.Get(),
					}),
				),
			),
			// RIGHT — details inspector rail.
			Div(css.Class("tc-rail"),
				H3(css.Class("tc-rail-head"), uistate.T("todo.detailsHead")),
				Div(css.Class("tc-rail-row"),
					Span(css.Class("tc-rail-label"), uistate.T("todo.priorityLabel")),
					Div(css.Class("task-seg", "is-rail"), Attr("role", "radiogroup"), Attr("aria-label", uistate.T("todo.priorityLabel")),
						seg(string(domain.PriorityLow), uistate.T("priority.low"), setLow),
						seg(string(domain.PriorityMedium), uistate.T("priority.medium"), setMed),
						seg(string(domain.PriorityHigh), uistate.T("priority.high"), setHigh),
					),
				),
				Div(css.Class("tc-rail-row"),
					Span(css.Class("tc-rail-label"), uistate.T("common.dueDate")),
					Input(css.Class("field"), Type("date"), Attr("aria-label", uistate.T("common.dueDate")), OnInput(onDue), uiw.FieldValue(dueS.Get())),
					Div(css.Class("task-quick"),
						Button(css.Class("task-quick-chip"), Type("button"), Attr("data-testid", "task-edit-quick-today"), OnClick(quickToday), uistate.T("todo.quickToday")),
						Button(css.Class("task-quick-chip"), Type("button"), Attr("data-testid", "task-edit-quick-week"), OnClick(quickWeek), uistate.T("todo.quickWeek")),
						Button(css.Class("task-quick-chip", "is-clear"), Type("button"), Attr("data-testid", "task-edit-quick-clear"), OnClick(quickClear), uistate.T("todo.quickClear")),
					),
				),
				scheduleSection,
				If(len(members) >= 2, Div(css.Class("tc-rail-row"),
					Span(css.Class("tc-rail-label"), uistate.T("todo.assignTo")),
					uiw.SelectInput(uiw.SelectInputProps{
						Options: taskAssigneeOptions(members, memberS.Get()), Selected: memberS.Get(),
						OnChange: func(v string) { memberS.Set(v) }, AriaLabel: uistate.T("todo.assignTo"), TestID: "task-edit-assignee-" + t.ID,
					}),
				)),
				Div(css.Class("tc-rail-row"),
					Span(css.Class("tc-rail-label"), uistate.T("todo.linkTo")),
					uiw.SelectInput(uiw.SelectInputProps{
						Options: linkTypeSelectOptions(linkTypeS.Get()), Selected: linkTypeS.Get(),
						OnChange: func(v string) { linkTypeS.Set(v); linkIDS.Set("") }, AriaLabel: uistate.T("todo.linkTo"),
					}),
					entitySelect,
				),
			),
		),
		// Pinned footer: Delete + live summary on left, Cancel + Save on right.
		Div(css.Class("tc-foot"),
			Div(css.Class("tc-foot-left"),
				Button(css.Class("btn btn-sm tc-del-btn", tw.InlineFlex, tw.ItemsCenter, tw.Gap15), Type("button"),
					Attr("data-testid", "task-edit-delete"), Attr("aria-label", uistate.T("todoRedesign.deleteAria")),
					OnClick(deleteTask),
					uiw.Icon(icon.Trash, css.Class(tw.ShrinkO, tw.W35, tw.H35)),
					Span(uistate.T("action.delete"))),
				Span(css.Class("tc-summary"), Attr("data-testid", "task-edit-summary"), summary),
			),
			Div(css.Class("tc-foot-actions"),
				Button(css.Class("btn"), Type("button"), Attr("data-testid", "flip-cancel"), OnClick(cancel), uistate.T("action.cancel")),
				Button(css.Class("btn btn-primary", tw.InlineFlex, tw.ItemsCenter, tw.Gap15), Type("submit"), Attr("data-testid", "flip-save"),
					uiw.Icon(icon.Check, css.Class(tw.ShrinkO, tw.W4, tw.H4)), Span(uistate.T("action.save"))),
			),
		),
	)
}
