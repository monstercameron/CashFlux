// SPDX-License-Identifier: MIT

package settings

import (
	"context"
	"fmt"
	"slices"
	"strconv"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// The words of ?open= that are not the kind of an alert. "backup" is the one of its reminder, so that
// other pages need not know its kind.
const (
	agesDrawer     = "ages"
	quietDrawer    = "quiet"
	reminderDrawer = "backup"
)

func (p *page) alerts(ctx context.Context) h.Node {
	data := design.Read(ctx, p.area.Alerts)
	top := section{viewOnly: func(t *rx.Track) bool { now, ok := data.Get(t); return ok && !now.CanEdit }}
	return h.Fragment(
		top.draw(ctx, design.Load(ctx, design.LoadOpts[settings.Alerts]{Data: data, Lines: 8, View: p.rules})),
		drawerOf(ctx, p, data, func(id string) kit.Text {
			switch id {
			case agesDrawer:
				return kit.Msg("web.settings.ages")
			case quietDrawer:
				return kit.Msg("web.settings.quiet")
			}
			return kit.Fn(func(t *rx.Track) string {
				now, _ := data.Get(t)
				if !slices.ContainsFunc(now.Rules, func(r settings.AlertRule) bool { return r.Kind == kindOf(id) }) {
					return title(alerts).Getter(ctx)(t) // the address names no alert that there is
				}
				return i18n.T(ctx, alertKey(kindOf(id)))
			})
		}, func(id string, a, b settings.Alerts) bool {
			return a.CanEdit == b.CanEdit && (id == agesDrawer && sameAgeKinds(a.Ages, b.Ages) || design.Same(a, b))
		}, func(ctx context.Context, now settings.Alerts, id string, close func()) h.Node {
			i := slices.IndexFunc(now.Rules, func(r settings.AlertRule) bool { return r.Kind == kindOf(id) })
			switch {
			case !now.CanEdit:
				return viewOnlyDrawer(ctx, close)
			case id == agesDrawer:
				return p.ages(ctx, design.Field(data, func(a settings.Alerts) []settings.Age { return a.Ages }), close)
			case id == quietDrawer:
				return p.quiet(ctx, now.Quiet, close)
			case i < 0 || now.Rules[i].Fixed:
				return design.Gone(ctx, close)
			}
			return p.alertForm(ctx, now, now.Rules[i], close)
		}),
	)
}

func kindOf(id string) settings.AlertKind {
	if id == reminderDrawer {
		return settings.AlertBackup
	}
	return settings.AlertKind(id)
}

func alertKey(kind settings.AlertKind) string { return "web.settings.alert." + string(kind) }

func (p *page) rules(ctx context.Context, now rx.Getter[settings.Alerts]) h.Node {
	return h.Fragment(
		design.Rows(ctx, design.RowsOpts{Label: title(alerts), Rows: func(t *rx.Track) []design.Row {
			all := now(t)
			rows := make([]design.Row, len(all.Rules))
			for i, rule := range all.Rules {
				rows[i] = p.ruleRow(ctx, rule, all.CanEdit)
			}
			return rows
		}}),
		design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.settings.when"), Title: kit.Msg("web.settings.when"), Rows: func(t *rx.Track) []design.Row {
			all := now(t)
			quiet := design.Row{ID: quietDrawer, Title: i18n.T(ctx, "web.settings.quiet"), Reading: i18n.T(ctx, "web.settings.off")}
			if all.Quiet.On {
				quiet.Reading = i18n.T(ctx, "web.settings.quiet.hours", i18n.Str("from", clock(all.Quiet.From)), i18n.Str("until", clock(all.Quiet.Until)))
			}
			old := design.Row{ID: agesDrawer, Title: i18n.T(ctx, "web.settings.ages"), Detail: i18n.T(ctx, "web.settings.ages.text")}
			if all.CanEdit {
				quiet.Href, old.Href = "?"+design.OpenKey+"="+quietDrawer, "?"+design.OpenKey+"="+agesDrawer
			}
			return []design.Row{quiet, old}
		}}),
		p.outside(ctx, func(t *rx.Track) settings.Permission { return now(t).Outside }),
	)
}

func (p *page) ruleRow(ctx context.Context, rule settings.AlertRule, canEdit bool) design.Row {
	row := design.Row{ID: string(rule.Kind), Title: i18n.T(ctx, alertKey(rule.Kind))}
	switch {
	case rule.Fixed:
		row.Reading = i18n.T(ctx, "web.settings.always")
		return row
	case canEdit:
		row.Href = "?" + design.OpenKey + "=" + string(rule.Kind)
		row.Switch = &design.Switch{On: rule.On, Label: row.Title, Set: func(on bool) {
			p.do(kit.Msg("web.settings.alert.saved"), func(ctx context.Context) (kernel.Receipt, error) { return p.area.SwitchAlert(ctx, rule.Kind, on) })
		}}
	default:
		row.Reading = onOff(ctx, rule.On)
	}
	switch rule.Asks {
	case settings.AsksAmount:
		row.Detail = i18n.T(ctx, alertKey(rule.Kind)+".limit", i18n.Str("amount", design.AmountText(*rule.Limit)))
	case settings.AsksDays:
		row.Detail = design.Plural(ctx, "web.settings.alert.before", rule.Days)
	case settings.AsksRhythm:
		row.Detail = i18n.T(ctx, "web.settings.rhythm."+string(rule.Rhythm))
	}
	if rule.Member != "" {
		row.Note = i18n.T(ctx, "web.settings.alert.for", design.Named("name", rule.Member))
	}
	if rule.Doubt != nil {
		row.Note, row.NoteTone = i18n.T(ctx, "web.settings.alert.doubt", i18n.Str("amount", design.AmountText(*rule.Doubt))), design.Watch
	}
	return row
}

// clock writes minutes after midnight.
func clock(minutes int) string { return fmt.Sprintf("%02d:%02d", minutes/60, minutes%60) }

// outside switches messages on for this device. A browser that refuses says how to
// change that, and where it cannot be done nothing is offered.
func (p *page) outside(ctx context.Context, now rx.Getter[settings.Permission]) h.Node {
	refused := func(t *rx.Track) bool { return now(t) == settings.PermissionRefused }
	line := p.flag("outside", func(t *rx.Track) bool { return now(t) == settings.PermissionOn }, ofDevice(func(ctx context.Context, on bool) error {
		_, err := p.area.SetOutside(ctx, on)
		return err
	})).helped()
	line.can = func(t *rx.Track) bool { return !refused(t) }
	return h.If(func(t *rx.Track) bool { return now(t) != settings.PermissionNone }, func(ctx context.Context) h.Node {
		return h.Fragment(controls(ctx, kit.Text{}, line), h.If(refused, func(ctx context.Context) h.Node {
			return h.P(ds.Prose, kit.Msg("web.settings.outside.refused").Node(ctx))
		}))
	})
}

func (p *page) alertForm(ctx context.Context, all settings.Alerts, rule settings.AlertRule, close func()) h.Node {
	initial := settings.AlertEdit{
		Kind: rule.Kind, On: rule.On, Limit: rule.Limit, Days: rule.Days, Rhythm: rule.Rhythm, MemberID: rule.MemberID, Stamp: rule.Stamp,
	}
	return design.Editor(ctx, design.EditorOpts[settings.AlertEdit]{
		Initial: initial, Stored: true, Close: close, SaveLabel: kit.Msg("web.settings.alert.save"), Saved: kit.Msg("web.settings.alert.saved"),
		Save: func(ctx context.Context, edit settings.AlertEdit) (kernel.Receipt, error) {
			return p.then(p.area.SetAlert(ctx, edit))
		},
		Fields: func(model *validate.TypedForm[settings.AlertEdit]) []widgets.FormField[settings.AlertEdit] {
			return alertFields(model, all, rule)
		},
	})
}

func alertFields(model *validate.TypedForm[settings.AlertEdit], all settings.Alerts, rule settings.AlertRule) []widgets.FormField[settings.AlertEdit] {
	out := []widgets.FormField[settings.AlertEdit]{
		design.SwitchInput(model, widgets.Field{Name: "on", Label: kit.Msg("web.settings.alert.tell")},
			func(e settings.AlertEdit) bool { return e.On }, func(e *settings.AlertEdit, v bool) { e.On = v }),
	}
	switch rule.Asks {
	case settings.AsksAmount:
		out = append(out, design.AmountInput(model, widgets.Field{Name: "limit", Label: kit.Msg("web.settings.alert.limit"), Help: kit.Msg(alertKey(rule.Kind) + ".help")},
			func(e settings.AlertEdit) *money.Money { return e.Limit }, func(e *settings.AlertEdit, v *money.Money) { e.Limit = v },
			func(settings.AlertEdit) string { return all.Base }))
	case settings.AsksDays:
		out = append(out, design.NumberInput(model, widgets.Field{Name: "days", Label: kit.Msg("web.settings.alert.days")},
			func(e settings.AlertEdit) *int { return &e.Days }, func(e *settings.AlertEdit, v *int) {
				e.Days = 0
				if v != nil {
					e.Days = *v
				}
			}))
	case settings.AsksRhythm:
		out = append(out, design.ChoiceInput(model, widgets.Field{Name: "rhythm", Label: kit.Msg("web.settings.alert.rhythm")},
			func(e settings.AlertEdit) string { return string(e.Rhythm) }, func(e *settings.AlertEdit, v string) { e.Rhythm = settings.Rhythm(v) },
			options("web.settings.rhythm.", string(settings.Weekly), string(settings.Monthly))))
	}
	if len(all.Members) > 0 {
		people := []kit.Option{{Value: "", Label: kit.Msg("web.settings.alert.everyone")}}
		for _, member := range all.Members {
			people = append(people, kit.Option{Value: member.ID, Label: kit.Lit(member.Name)})
		}
		out = append(out, design.ChoiceInput(model, widgets.Field{Name: "memberID", Label: kit.Msg("web.settings.alert.whose")},
			func(e settings.AlertEdit) string { return e.MemberID }, func(e *settings.AlertEdit, v string) { e.MemberID = v }, people))
	}
	return out
}

// quiet asks for the hours without messages.
func (p *page) quiet(ctx context.Context, now settings.Quiet, close func()) h.Node {
	hour := func(name, label string, get func(settings.Quiet) int, set func(*settings.Quiet, int)) func(*validate.TypedForm[settings.Quiet]) widgets.FormField[settings.Quiet] {
		return func(model *validate.TypedForm[settings.Quiet]) widgets.FormField[settings.Quiet] {
			return design.TextInput(model, widgets.Field{Name: name, Kind: widgets.FieldTime, Label: kit.Msg(label), Required: true},
				func(q settings.Quiet) string { return clock(get(q)) }, func(q *settings.Quiet, v string) { set(q, minutesOf(v)) })
		}
	}
	return design.Editor(ctx, design.EditorOpts[settings.Quiet]{
		Initial: now, Stored: true, Close: close, SaveLabel: kit.Msg("web.settings.quiet.save"), Saved: kit.Msg("web.settings.quiet.saved"),
		Save: func(ctx context.Context, quiet settings.Quiet) (kernel.Receipt, error) {
			return p.then(p.area.SetQuiet(ctx, quiet))
		},
		Fields: func(model *validate.TypedForm[settings.Quiet]) []widgets.FormField[settings.Quiet] {
			return []widgets.FormField[settings.Quiet]{
				design.SwitchInput(model, widgets.Field{Name: "on", Label: kit.Msg("web.settings.quiet.on"), Help: kit.Msg("web.settings.quiet.help")},
					func(q settings.Quiet) bool { return q.On }, func(q *settings.Quiet, v bool) { q.On = v }),
				hour("from", "web.settings.quiet.from", func(q settings.Quiet) int { return q.From }, func(q *settings.Quiet, v int) { q.From = v })(model),
				hour("until", "web.settings.quiet.until", func(q settings.Quiet) int { return q.Until }, func(q *settings.Quiet, v int) { q.Until = v })(model),
			}
		},
	})
}

// minutesOf reads what a time field holds, "22:30".
func minutesOf(text string) int {
	var hours, minutes int
	if _, err := fmt.Sscanf(text, "%d:%d", &hours, &minutes); err != nil {
		return 0
	}
	return hours*60 + minutes
}

func sameAgeKinds(a, b []settings.Age) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].AccountType != b[i].AccountType {
			return false
		}
	}
	return true
}

// ages sets for each kind of account when its balance is old.
func (p *page) ages(ctx context.Context, now rx.Getter[[]settings.Age], close func()) h.Node {
	return design.Record(ctx, design.RecordOpts{
		Answer: rx.Const([]design.Sentence{design.Say("web.settings.ages.text")}),
		Sections: []design.Section{{Title: kit.Msg("web.settings.ages.kinds"), Body: func(ctx context.Context) h.Node {
			var parts []func(context.Context) h.Node
			for _, age := range now(rx.Untracked()) {
				kind := age.AccountType
				fallback := strconv.Itoa(age.Days)
				parts = append(parts, func(ctx context.Context) h.Node {
					value, change := saved(ctx, p, func(t *rx.Track) string {
						all := now(t)
						if j := slices.IndexFunc(all, func(a settings.Age) bool { return a.AccountType == kind }); j >= 0 {
							return strconv.Itoa(all[j].Days)
						}
						return fallback
					}, func(ctx context.Context, want string) (kernel.Receipt, error) {
						days, err := strconv.Atoi(want)
						if err != nil {
							return kernel.Receipt{}, err
						}
						return p.area.SetAge(ctx, kind, days)
					})
					return kit.Select(ctx, kit.SelectOpts{
						Common: kit.Common{ID: "age-" + kind}, Label: kit.Msg("web.settings.kind." + kind),
						Value: value, OnChange: change, Options: ageOptions(ctx, age.Days),
					})
				})
			}
			return widgets.Stack(ctx, widgets.StackOpts{Items: parts})
		}}},
	})
}

func ageOptions(ctx context.Context, now int) []kit.Option {
	days := settings.AgeChoices()
	if now != settings.AgeNever && !slices.Contains(days, now) {
		days = append(days, now)
		slices.Sort(days)
	}
	out := []kit.Option{{Value: strconv.Itoa(settings.AgeNever), Label: kit.Msg("web.settings.ages.never")}}
	for _, n := range days {
		out = append(out, kit.Option{Value: strconv.Itoa(n), Label: kit.Lit(design.Plural(ctx, "web.settings.ages.days", n))})
	}
	return out
}
