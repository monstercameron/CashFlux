// SPDX-License-Identifier: MIT

package settings

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
)

// The rest of the made-up settings. The amounts of BaseChange are left out: only the kernel converts
// money.

func (e *example) SetBase(ctx context.Context, draft settings.BaseDraft, _ kernel.Stamp) (kernel.Receipt, error) {
	change, err := e.PreviewBase(ctx, draft)
	if err != nil {
		return kernel.Receipt{}, err
	}
	return e.set(func() error {
		before := e.cur
		e.cur.Base, e.cur.Rates = draft.Code, nil
		for _, code := range change.Missing {
			e.cur.Rates = append(e.cur.Rates, before.Rates[slices.IndexFunc(before.Rates, func(r settings.Rate) bool { return r.Code == code })])
		}
		for _, move := range change.Rates {
			rate := settings.Rate{Code: move.Code, Day: exampleToday}
			if at := slices.IndexFunc(before.Rates, func(r settings.Rate) bool { return r.Code == move.Code }); at >= 0 {
				rate = before.Rates[at]
			}
			rate.Worth = &move.After
			e.cur.Rates = append(e.cur.Rates, rate)
		}
		return nil
	})
}

func (e *example) Calendar(context.Context) (settings.Calendar, error) { return read(e, &e.cal) }

func (e *example) SetWeekStart(_ context.Context, day settings.WeekStart) (kernel.Receipt, error) {
	return e.set(func() error { e.cal.WeekStart = day; return nil })
}

func (e *example) SetPayday(_ context.Context, day time.Time) (kernel.Receipt, error) {
	return e.set(func() error { e.cal.Payday = day; return nil })
}

func (e *example) SetDateStyle(_ context.Context, style settings.DateStyle) (kernel.Receipt, error) {
	return e.set(func() error { e.cal.DateStyle = style; return nil })
}

func (e *example) Fields(context.Context) (settings.Fields, error) { return read(e, &e.fields) }

func (e *example) checkField(draft settings.FieldDraft) error {
	switch {
	case strings.TrimSpace(draft.Name) == "":
		return refused("name", settings.ProblemName)
	case draft.Kind == settings.FieldChoice && len(draft.Choices) < 2:
		return refused("choices", settings.ProblemChoices)
	}
	return nil
}

func (e *example) AddField(_ context.Context, draft settings.FieldDraft) (kernel.Receipt, error) {
	return e.set(func() error {
		if err := e.checkField(draft); err != nil {
			return err
		}
		e.fields.Groups = slices.Clone(e.fields.Groups)
		at := slices.IndexFunc(e.fields.Groups, func(g settings.FieldGroup) bool { return g.For == draft.For })
		if at < 0 {
			at = len(e.fields.Groups)
			e.fields.Groups = append(e.fields.Groups, settings.FieldGroup{For: draft.For})
		}
		e.fields.Groups[at].Fields = append(slices.Clone(e.fields.Groups[at].Fields), settings.Field{FieldDraft: draft})
		return nil
	})
}

// eachField rebuilds the groups with what keep says about each field.
func (e *example) eachField(keep func(settings.Field) (settings.Field, bool)) {
	var groups []settings.FieldGroup
	for _, group := range e.fields.Groups {
		next := settings.FieldGroup{For: group.For}
		for _, field := range group.Fields {
			if field, stays := keep(field); stays {
				next.Fields = append(next.Fields, field)
			}
		}
		if len(next.Fields) > 0 {
			groups = append(groups, next)
		}
	}
	e.fields.Groups = groups
}

func (e *example) EditField(_ context.Context, edit settings.FieldEdit) (kernel.Receipt, error) {
	return e.set(func() error {
		if err := e.checkField(edit.FieldDraft); err != nil {
			return err
		}
		e.eachField(func(field settings.Field) (settings.Field, bool) {
			if field.ID == edit.ID {
				field.Name, field.Key, field.Choices, field.Required = edit.Name, edit.Key, edit.Choices, edit.Required
			}
			return field, true
		})
		return nil
	})
}

func (e *example) RemoveField(_ context.Context, id string) (kernel.Receipt, error) {
	return e.set(func() error {
		e.eachField(func(field settings.Field) (settings.Field, bool) { return field, field.ID != id })
		return nil
	})
}

func (e *example) Alerts(context.Context) (settings.Alerts, error) { return read(e, &e.rules) }

// rule changes one kind of alert.
func (e *example) rule(kind settings.AlertKind, change func(*settings.AlertRule)) {
	e.rules.Rules = slices.Clone(e.rules.Rules)
	for i := range e.rules.Rules {
		if e.rules.Rules[i].Kind == kind {
			change(&e.rules.Rules[i])
		}
	}
}

func (e *example) SwitchAlert(_ context.Context, kind settings.AlertKind, on bool) (kernel.Receipt, error) {
	return e.set(func() error { e.rule(kind, func(r *settings.AlertRule) { r.On = on }); return nil })
}

func (e *example) SetAlert(_ context.Context, edit settings.AlertEdit) (kernel.Receipt, error) {
	return e.set(func() error {
		var err error
		e.rule(edit.Kind, func(r *settings.AlertRule) {
			switch {
			case r.Asks == settings.AsksAmount && (edit.Limit == nil || edit.Limit.Amount <= 0):
				err = refused("limit", settings.ProblemLimit)
				return
			case r.Asks == settings.AsksDays && (edit.Days < 1 || edit.Days > 60):
				err = refused("days", settings.ProblemDays)
				return
			}
			r.On, r.Limit, r.Days, r.Rhythm, r.Doubt = edit.On, edit.Limit, edit.Days, edit.Rhythm, nil
			r.MemberID, r.Member = edit.MemberID, ""
			for _, member := range e.rules.Members {
				if member.ID == edit.MemberID {
					r.Member = member.Name
				}
			}
		})
		return err
	})
}

func (e *example) SetQuiet(_ context.Context, quiet settings.Quiet) (kernel.Receipt, error) {
	return e.set(func() error {
		if quiet.From == quiet.Until {
			return refused("until", settings.ProblemQuiet)
		}
		e.rules.Quiet = quiet
		return nil
	})
}

func (e *example) SetAge(_ context.Context, accountType string, days int) (kernel.Receipt, error) {
	return e.set(func() error {
		e.rules.Ages = slices.Clone(e.rules.Ages)
		for i := range e.rules.Ages {
			if e.rules.Ages[i].AccountType == accountType {
				e.rules.Ages[i].Days = days
			}
		}
		return nil
	})
}
