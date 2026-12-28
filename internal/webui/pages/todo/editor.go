// SPDX-License-Identifier: MIT

package todo

import (
	"context"
	"slices"
	"strconv"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/tasks"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// form adds or changes a to-do.
func (p *todo) form(ctx context.Context, open record) h.Node {
	if open.panel.adds() {
		return p.adding(ctx, open)
	}
	id := open.ID
	before, save := p.editing(ctx, open.Details)
	var removed tasks.Outcome
	return design.Editor(ctx, design.EditorOpts[tasks.Fields]{
		Initial: before, Fields: p.fields(ctx, before, open.members), Close: p.close, Save: save,
		SaveLabel: kit.Msg("web.todo.form.save"), Saved: kit.Msg("web.todo.did.saved"),
		Reload: func(ctx context.Context) (tasks.Fields, func(context.Context, tasks.Fields) (kernel.Receipt, error), error) {
			newest, err := p.area.Open(ctx, id)
			fields, save := p.editing(ctx, newest)
			return fields, save, err
		},
		RemoveLabel: kit.Msg("web.todo.do.delete"), Removed: kit.Fn(func(*rx.Track) string { return plural(ctx, "web.todo.did.deleted", removed.Tasks) }),
		Remove: func(ctx context.Context) (receipt kernel.Receipt, err error) {
			removed, err = p.area.Remove(ctx, id)
			return removed.Receipt, err
		},
	})
}

// editing is what the form starts with, and how to save it on top of that version. A title the app
// wrote is shown in the reader's language and, left alone, stays in everybody's.
func (p *todo) editing(ctx context.Context, open tasks.Details) (tasks.Fields, func(context.Context, tasks.Fields) (kernel.Receipt, error)) {
	shown := open.Fields
	shown.Title = titleOf(ctx, open.Row.Wording)
	return shown, func(ctx context.Context, fields tasks.Fields) (kernel.Receipt, error) {
		if fields.Title == shown.Title {
			fields.Title = open.Title
		}
		return p.area.Edit(ctx, tasks.Edit{ID: open.ID, Stamp: open.Stamp, Fields: fields})
	}
}

func (p *todo) adding(ctx context.Context, open record) h.Node {
	draft := tasks.Draft{ID: kernel.NewID(), Fields: p.start("")}
	o := design.EditorOpts[tasks.Fields]{
		Close: p.close, SaveLabel: kit.Msg("web.todo.form.add"), Saved: kit.Msg("web.todo.did.added"),
		Save: func(ctx context.Context, fields tasks.Fields) (kernel.Receipt, error) {
			draft.Fields = fields
			return p.area.Add(ctx, draft)
		},
	}
	if open.panel.verb == stepVerb {
		draft.ParentID, draft.Fields = open.panel.id, p.start(open.panel.id)
		draft.MemberID = open.MemberID
		o.SaveLabel, o.Saved = kit.Msg("web.todo.form.step"), kit.Msg("web.todo.did.step")
	} else {
		draft.Title, draft.Notes = p.rc.PeekQuery(titleKey), p.rc.PeekQuery(noteKey)
	}
	if open.reading.Fields.Title != "" {
		draft.Fields, o.Brought = understood(draft.Fields, open.reading), true
	}
	o.Initial, o.Fields = draft.Fields, p.fields(ctx, draft.Fields, open.members)
	return design.Editor(ctx, o)
}

// start is a new to-do that fits what the page shows, so that it does not vanish behind a filter.
// A step belongs to its to-do and not to the page, so it starts with nothing.
func (p *todo) start(parentID string) tasks.Fields {
	out := tasks.Fields{Priority: tasks.Medium, LinkKind: tasks.Unlinked}
	if parentID != "" {
		return out
	}
	asked := p.look(rx.Untracked())
	out.MemberID = asked.member
	if asked.priority != "" {
		out.Priority = asked.priority
	}
	if asked.linkID != "" {
		out.LinkKind, out.LinkID = asked.link, asked.linkID
	}
	if asked.layout == tasks.Calendar {
		out.Due = p.addsFor(rx.Untracked(), p.data.Peek())
	}
	return out
}

func (p *todo) fields(ctx context.Context, before tasks.Fields, members []tasks.Target) func(*validate.TypedForm[tasks.Fields]) []widgets.FormField[tasks.Fields] {
	noDay := func(_ *rx.Track, value func(string) string) bool { return value("due") == "" }
	return func(m *validate.TypedForm[tasks.Fields]) []widgets.FormField[tasks.Fields] {
		out := []widgets.FormField[tasks.Fields]{
			design.TextInput(m, widgets.Field{Name: "title", Label: kit.Msg("web.todo.form.title"), Required: true},
				func(f tasks.Fields) string { return f.Title }, func(f *tasks.Fields, v string) { f.Title = v }),
			design.DayInput(m, widgets.Field{Name: "due", Label: kit.Msg("web.todo.form.day"), Help: kit.Msg("web.todo.form.dayHelp")},
				func(f tasks.Fields) time.Time { return f.Due }, func(f *tasks.Fields, v time.Time) { f.Due = v }),
			design.ChoiceInput(m, widgets.Field{Name: "repeat", Label: kit.Msg("web.todo.form.repeat"), Hidden: noDay},
				func(f tasks.Fields) string { return string(f.Repeat) }, func(f *tasks.Fields, v string) { f.Repeat = tasks.Repeat(v) }, repeats(before.Repeat)),
			alwaysChoiceInput(m, widgets.Field{Name: "remindDays", Label: kit.Msg("web.todo.form.remind"), Hidden: noDay},
				func(f tasks.Fields) string { return strconv.Itoa(f.RemindDays) },
				func(f *tasks.Fields, v string) {
					if v == "" {
						f.RemindDays = 0
					} else if n, err := strconv.Atoi(v); err == nil {
						f.RemindDays = n
					}
				}, reminders(ctx, before.RemindDays)),
		}
		if people := assignees(members, before.MemberID); len(people) > 2 {
			out = append(out, design.ChoiceInput(m, widgets.Field{Name: "memberId", Label: kit.Msg("web.todo.form.for")},
				func(f tasks.Fields) string { return f.MemberID }, func(f *tasks.Fields, v string) { f.MemberID = v }, people))
		}
		out = append(out, design.ChoiceInput(m, widgets.Field{Name: "priority", Label: kit.Msg("web.todo.priority")},
			func(f tasks.Fields) string { return string(f.Priority) }, func(f *tasks.Fields, v string) { f.Priority = tasks.Priority(v) }, levelOptions()))
		return append(append(out, p.about(m, before)...),
			design.TextInput(m, widgets.Field{Name: "notes", Kind: widgets.FieldTextarea, Label: kit.Msg("web.todo.form.note")},
				func(f tasks.Fields) string { return f.Notes }, func(f *tasks.Fields, v string) { f.Notes = v }))
	}
}

// about are the two fields that link a to-do to a record: what kind, and which one.
func (p *todo) about(m *validate.TypedForm[tasks.Fields], before tasks.Fields) []widgets.FormField[tasks.Fields] {
	names := []string{"nothing", "account", "budget", "goal", "payment"}
	options := make([]kit.Option, len(names))
	for i, name := range names {
		options[i] = kit.Option{Value: string(abouts[name]), Label: kit.Msg("web.todo.kind." + name)}
	}
	if before.LinkKind == tasks.ToReview {
		options = append(options, kit.Option{Value: string(tasks.ToReview), Label: kit.Msg("web.todo.kind.review")})
	}
	choose := func(f *tasks.Fields, kind string) {
		if f.LinkKind, f.LinkID = tasks.LinkKind(kind), ""; f.LinkKind == before.LinkKind {
			f.LinkID = before.LinkID
		}
	}
	noRecord := func(_ *rx.Track, value func(string) string) bool {
		return slices.Contains([]string{"", string(tasks.Unlinked), string(tasks.ToReview)}, value("linkKind"))
	}
	return []widgets.FormField[tasks.Fields]{
		alwaysChoiceInput(m, widgets.Field{Name: "linkKind", Label: kit.Msg("web.todo.about")},
			func(f tasks.Fields) string { return string(f.LinkKind) }, choose, options),
		design.PickInput(m, widgets.Field{Name: "linkId", Label: kit.Msg("web.todo.form.which"), Hidden: noRecord},
			func(f tasks.Fields) string { return f.LinkID }, func(f *tasks.Fields, v string) { f.LinkID = v }, p.targets),
	}
}

// alwaysChoiceInput renders radios for up to four options and a dropdown with no empty placeholder
// for five or more.
func alwaysChoiceInput(m *validate.TypedForm[tasks.Fields], field widgets.Field, get func(tasks.Fields) string, set func(*tasks.Fields, string), opts []kit.Option) widgets.FormField[tasks.Fields] {
	if len(opts) <= 4 {
		return design.ChoiceInput(m, field, get, set, opts)
	}
	field.Kind, field.Options = widgets.FieldSelect, opts
	return design.TextInput(m, field, get, set)
}

func (p *todo) targets(ctx context.Context, f tasks.Fields) ([]kit.Option, error) {
	found, err := p.area.Targets(ctx, f.LinkKind)
	if err != nil {
		return nil, err
	}
	out := make([]kit.Option, len(found))
	for i, target := range found {
		label := kit.Lit(target.Name)
		if !target.Date.IsZero() {
			label = kit.Msg("web.todo.form.payment", i18n.Str("name", target.Name),
				i18n.Str("day", design.Day(ctx, target.Date, design.Today(ctx))), i18n.Str("amount", design.AmountText(target.Amount)))
		}
		out[i] = kit.Option{Value: target.ID, Label: label}
	}
	return out, nil
}

// repeats offers how often a to-do comes back, and keeps a rhythm the form does not offer.
func repeats(now tasks.Repeat) []kit.Option {
	offered := []tasks.Repeat{"", tasks.Weekly, tasks.Monthly, tasks.Quarterly, tasks.Yearly}
	if !slices.Contains(offered, now) {
		offered = append(offered, now)
	}
	out := make([]kit.Option, len(offered))
	for i, repeat := range offered {
		out[i] = kit.Option{Value: string(repeat), Label: kit.Msg("web.todo.repeat." + string(repeat))}
	}
	out[0].Label = kit.Msg("web.todo.repeat.never")
	return out
}

func reminders(ctx context.Context, now int) []kit.Option {
	offered := []int{0, 1, 3, 7}
	if !slices.Contains(offered, now) {
		offered = append(offered, now)
	}
	out := make([]kit.Option, len(offered))
	for i, before := range offered {
		out[i] = kit.Option{Value: strconv.Itoa(before), Label: kit.Lit(reminder(ctx, before))}
	}
	return out
}

func reminder(ctx context.Context, before int) string {
	if before == 0 {
		return i18n.T(ctx, "web.todo.remind.day")
	}
	return plural(ctx, "web.todo.remind.before", before)
}

func levelOptions() []kit.Option {
	out := make([]kit.Option, len(priorities))
	for i, priority := range priorities {
		out[i] = kit.Option{Value: string(priority), Label: kit.Msg("web.todo.priority." + string(priority))}
	}
	return out
}

// assignees are nobody, the members, and whoever has left and still has this to-do.
func assignees(members []tasks.Target, now string) []kit.Option {
	out := []kit.Option{{Label: kit.Msg("web.todo.form.nobody")}}
	for _, member := range members {
		out = append(out, kit.Option{Value: member.ID, Label: kit.Lit(member.Name)})
	}
	if !slices.ContainsFunc(out, func(o kit.Option) bool { return o.Value == now }) {
		out = append(out, kit.Option{Value: now, Label: kit.Msg("web.todo.form.left")})
	}
	return out
}
