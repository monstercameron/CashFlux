// SPDX-License-Identifier: MIT

package planning

import (
	"context"
	"errors"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/planning"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// plans lists the saved plans and how each of them ends.
func (p *planner) plans(ctx context.Context, year rx.Getter[planning.Year]) h.Node {
	return panel("plans", "web.planning.plans", func(ctx context.Context) h.Node {
		return h.Key(func(t *rx.Track) bool { return len(year(t).Plans) == 0 }, func(ctx context.Context, none bool) h.Node {
			if none {
				return paragraph(ctx, msg(ctx, "plans.none"))
			}
			return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.planning.plans"), Plain: true, Rows: func(t *rx.Track) []design.Row {
				list := year(t).Plans
				rows := make([]design.Row, len(list))
				for i, plan := range list {
					rows[i] = planRow(ctx, plan)
				}
				return rows
			}})
		})
	})(ctx)
}

func planRow(ctx context.Context, plan planning.PlanRow) design.Row {
	if plan.State == planning.PlanUnknown {
		return design.Row{ID: plan.ID, Title: plan.Name, Href: openHref(plan.ID), Facts: []design.Fact{{Text: msg(ctx, "plan.unknown"), Tone: design.Watch}}}
	}
	row := design.Row{
		ID: plan.ID, Title: plan.Name, Href: openHref(plan.ID), Reading: msg(ctx, "plan.left", i18n.Str("amount", whole(plan.End.Amount))),
		Facts: []design.Fact{{Text: msg(ctx, "plan.until", i18n.Str("month", design.Month(plan.End.Day)))}},
	}
	if plan.State == planning.PlanShort {
		row.Reading, row.Tone = msg(ctx, "plan.short", i18n.Str("amount", whole(*plan.Short))), design.Bad
	}
	if plan.State == planning.PlanShort || plan.State == planning.PlanDips {
		row.Facts = append(row.Facts, design.Fact{Text: msg(ctx, "plan.out", i18n.Str("month", design.Month(plan.RunsOut))), Tone: design.Bad})
	}
	return row
}

// opened is what the drawer over the year shows. It loads before the drawer opens, so that the caret
// can start in the first field.
type opened struct {
	key  string
	plan *planning.Plan
	form *planning.PlanForm
}

// editing marks the key of a drawer with the form of a plan.
const editing = "edit "

// drawerKey is the word of the drawer: a plan, the basis, or a form.
func (p *planner) drawerKey(t *rx.Track) string {
	if id := p.rc.Query(t, editKey); id != "" {
		return editing + id
	}
	return p.rc.Query(t, design.OpenKey)
}

func (p *planner) load(ctx context.Context, key string) (opened, error) {
	out := opened{key: key}
	id, form := strings.CutPrefix(key, editing)
	if key == design.OpenNew {
		id, form = "", true
	}
	var err error
	switch {
	case key == "" || key == openBasis:
	case form:
		var f planning.PlanForm
		if f, err = p.area.PlanForm(ctx, id); err == nil {
			out.form = &f
		}
	default:
		var plan planning.Plan
		if plan, err = p.area.Plan(ctx, id); err == nil {
			out.plan = &plan
		}
	}
	if errors.Is(err, kernel.ErrNotFound) {
		err = nil // the drawer says that it is gone
	}
	return out, err
}

func (p *planner) planDrawer(ctx context.Context, year *design.Data[planning.Year]) h.Node {
	key := func(t *rx.Track) string {
		raw := p.drawerKey(t)
		if id, isEdit := strings.CutPrefix(raw, editing); isEdit && year.Ready(t) {
			if y, ok := year.Get(t); ok && !y.CanEdit {
				return id
			}
		}
		return raw
	}
	data := design.ReadBy(ctx, key, p.load)
	return design.Drawer(ctx, design.DrawerOpts{
		Key: key,
		Ready: func(t *rx.Track) bool {
			got, loaded := data.Get(t)
			return loaded && got.key == key(t) && year.Ready(t)
		},
		Close: p.closeDrawer,
		Title: func(k string) kit.Text { return planTitle(ctx, data, k) },
		Body: func(ctx context.Context, k string, close func()) h.Node {
			if k == openBasis {
				return basisRecord(ctx, paceSections(ctx, "basis.debts.worth", func(t *rx.Track) *planning.Pace { y, _ := year.Get(t); return y.Pace }), close)
			}
			got := data.Follow(ctx, func(o opened) bool { return o.key == k })
			now := func(t *rx.Track) shownPlan {
				y, _ := year.Get(t)
				out := shownPlan{opened: got(t), canEdit: y.CanEdit}
				if out.form != nil && out.form.ID == "" {
					out.tried = y.Tried
				}
				return out
			}
			return design.Anew(ctx, now, alike, func(ctx context.Context, s shownPlan) h.Node { return p.opens(ctx, s, now, close) })
		},
	})
}

// shownPlan is what the drawer of a plan is made of. tried is what a new plan begins with.
type shownPlan struct {
	opened
	canEdit bool
	tried   *planning.Tried
}

// alike reports two answers for which the drawer is not drawn again: a plan to read keeps up by itself.
func alike(a, b shownPlan) bool {
	if a.plan != nil && b.plan != nil {
		return a.plan.CanEdit == b.plan.CanEdit && a.plan.Household == b.plan.Household
	}
	return design.Same(a, b)
}

func (p *planner) opens(ctx context.Context, s shownPlan, now rx.Getter[shownPlan], close func()) h.Node {
	switch {
	case s.form != nil && !s.canEdit:
		return design.Notice(ctx, widgets.AlertOpts{Common: kit.Common{ID: "view-only"}, Tone: widgets.ToneInfo, Text: kit.Msg("web.planning.viewOnly")})
	case s.form != nil:
		return p.form(ctx, *s.form, s.tried, close)
	case s.plan != nil:
		return p.record(ctx, now, *s.plan, close)
	}
	return design.Gone(ctx, close)
}

func planTitle(ctx context.Context, data *design.Data[opened], key string) kit.Text {
	switch {
	case strings.HasPrefix(key, editing):
		return kit.Msg("web.planning.form.edit")
	case key == design.OpenNew:
		return kit.Msg("web.planning.form.add")
	case key == openBasis:
		return kit.Msg("web.planning.basis")
	}
	return kit.Fn(func(t *rx.Track) string {
		if got, _ := data.Get(t); got.plan != nil {
			return got.plan.Name
		}
		return msg(ctx, "plan")
	})
}

// closeDrawer goes from the form of a plan back to the plan, and from everything else to the page.
func (p *planner) closeDrawer() {
	if p.rc.Query(rx.Untracked(), editKey) != "" {
		design.CloseDrawer(p.rc, editKey)
		return
	}
	design.CloseDrawer(p.rc)
}

// record is one plan to read.
func (p *planner) record(ctx context.Context, data rx.Getter[shownPlan], first planning.Plan, close func()) h.Node {
	plan := func(t *rx.Track) planning.Plan {
		if got := data(t); got.plan != nil {
			return *got.plan
		}
		return first
	}
	known := func(t *rx.Track) bool { return plan(t).State != planning.PlanUnknown }
	o := design.RecordOpts{
		Answer: func(t *rx.Track) []design.Sentence { return planAnswer(ctx, plan(t)) },
		Sections: []design.Section{
			{Title: kit.Msg("web.planning.plan.course"), When: known, Body: func(ctx context.Context) h.Node { return planCourse(ctx, plan) }},
			{Title: kit.Msg("web.planning.plan.happens"), When: known, Body: func(ctx context.Context) h.Node {
				return sum(func(t *rx.Track) []entry { return planMoves(ctx, plan(t)) })
			}},
			told("plan.assumes", func(t *rx.Track) string {
				if !known(t) {
					return ""
				}
				return planAssumes(ctx, plan(t))
			}),
		},
	}
	if first.CanEdit {
		command := design.NewCommand(ctx)
		edit := func() { p.show(map[string]string{editKey: first.ID}) }
		o.Actions = []widgets.Action{{ID: "edit", Label: kit.Msg("web.planning.plan.edit"), OnClick: edit}}
		o.More = []widgets.MenuEntry{{ID: "delete", Label: kit.Msg("web.planning.plan.delete"), Tone: widgets.ToneDanger}}
		o.OnMore = func(string) {
			command.Run(design.RunOpts{
				Do:   func(ctx context.Context) (kernel.Receipt, error) { return p.area.RemovePlan(ctx, first.ID) },
				Done: kit.Msg("web.planning.plan.deleted"), Then: func(kernel.Receipt) { close() },
			})
		}
		o.Attention = func(t *rx.Track) []design.Attention {
			if !plan(t).Undated {
				return nil
			}
			return []design.Attention{{ID: "undated", Tone: design.Watch, Text: say("plan.undated"),
				Action: widgets.Action{ID: "date", Label: kit.Msg("web.planning.plan.date"), OnClick: edit}}}
		}
	}
	return design.Record(ctx, o)
}

func planAnswer(ctx context.Context, plan planning.Plan) []design.Sentence {
	if plan.State == planning.PlanUnknown {
		return []design.Sentence{say("plan.unknownWhy")}
	}
	end, when := figure("amount", plan.End.Amount, design.Plain), month("month", plan.End.Day)
	out := design.Figure("month", design.Month(plan.RunsOut), design.Bad)
	var answer []design.Sentence
	switch {
	case plan.State == planning.PlanShort:
		answer = append(answer, say("plan.answerShort", out, amount("amount", *plan.Short)))
	case plan.State == planning.PlanDips:
		answer = append(answer, say("plan.answerDips", out, amount("amount", plan.End.Amount), month("end", plan.End.Day)))
	case plan.Household:
		answer = append(answer, say("plan.household", end, when))
	default:
		answer = append(answer, say("plan.answer", end, when))
	}
	if plan.State == planning.PlanLasts && plan.Compared != nil {
		answer = append(answer, say("plan.compared."+string(plan.Compared.Way), amount("change", plan.Compared.By)))
	}
	return partial(ctx, answer, plan.Missing)
}

func planCourse(ctx context.Context, plan rx.Getter[planning.Plan]) h.Node {
	o := design.TrendOpts{
		Title:    kit.Msg("web.planning.plan.chart"),
		Past:     func(t *rx.Track) []design.DayAmount { return design.DayAmounts([]planning.DayAmount{plan(t).Start}) },
		Expected: func(t *rx.Track) []design.DayAmount { return design.DayAmounts(plan(t).Days) },
	}
	if plan(rx.Untracked()).Household { // only such a plan has a usual pace to compare with
		o.Name, o.OtherName = kit.Msg("web.planning.plan.line"), kit.Msg("web.planning.year.usual")
		o.Other = func(t *rx.Track) []design.DayAmount { return design.DayAmounts(plan(t).Usual) }
	}
	return design.Trend(ctx, o)
}

func planMoves(ctx context.Context, plan planning.Plan) []entry {
	entries := []entry{plain(msg(ctx, "plan.start", i18n.Str("month", design.Month(plan.Start.Day))), plan.Start.Amount)}
	if !plan.Monthly.IsZero() {
		entries = append(entries, signed(msg(ctx, "plan.monthly"), plan.Monthly))
	}
	for _, once := range plan.Once {
		entries = append(entries, signed(msg(ctx, "plan.once", design.Named("name", once.Name), i18n.Str("month", design.Month(once.Day))), once.Amount))
	}
	return entries
}

func planAssumes(ctx context.Context, plan planning.Plan) string {
	text := msg(ctx, "plan.flat")
	if plan.Household {
		text = msg(ctx, "plan.usual")
	}
	if plan.Growth != 0 {
		text += " " + msg(ctx, "plan.growth", i18n.Str("percent", design.Percent(plan.Growth)))
	}
	if plan.Return != 0 {
		text += " " + msg(ctx, "plan.return", i18n.Str("percent", design.Percent(plan.Return)))
	}
	return text
}
