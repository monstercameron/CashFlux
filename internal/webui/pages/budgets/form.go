// SPDX-License-Identifier: MIT

package budgets

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// draft is a budget in its form.
type draft struct {
	budgets.Draft
	// Main is the id of the main category, or the name of one to create. Also are the ids of the
	// others.
	Main string
	Also []string
	// In is the id of a budget that counts the spending instead of a new one.
	In string
	// Limit is the amount; nil while the field is empty.
	Limit *money.Money
}

// budgetForm is the form for one budget, with what there is to choose from.
type budgetForm struct {
	budgets.Choices
	plan  *plan
	asked asked
	// from is the first day the amount counts for, in words.
	from string
	// hosts are the budgets that can count the spending instead.
	hosts []budgets.Line
	// method is how the household budgets.
	method budgets.Method
	// goneCategory reports that the requested or previously selected category no longer exists.
	goneCategory bool
}

func (p *plan) form(ctx context.Context, open record) budgetForm {
	p.rememberCategories(open.choices.Categories)
	return budgetForm{Choices: open.choices, plan: p, asked: open.asked, method: p.data.Peek().Method, from: design.Day(ctx, cmp.Or(open.why.Form.CountsFrom, open.day), p.today(rx.Untracked()))}
}

// draftOf is a budget as its form opens.
func draftOf(d budgets.Draft) draft {
	out := draft{Draft: d}
	if len(d.CategoryIDs) > 0 {
		out.Main, out.Also = d.CategoryIDs[0], slices.Clone(d.CategoryIDs[1:])
	}
	if d.Amount.Currency != "" {
		out.Limit = &d.Amount
	}
	return out
}

// filledIn is the budget the form describes.
func (f budgetForm) filledIn(d draft) budgets.Draft {
	out := d.Draft
	out.CategoryIDs, out.NewCategory = nil, ""
	if id := f.category(d); id != "" {
		out.CategoryIDs = append(out.CategoryIDs, id)
	} else if text := strings.TrimSpace(d.Main); text != "" && f.plan.sawCategory(text) {
		// Never turn a deleted category's ID into a new category named after that ID.
		out.CategoryIDs = append(out.CategoryIDs, text)
	} else {
		out.NewCategory = strings.TrimSpace(d.Main)
	}
	out.CategoryIDs = append(out.CategoryIDs, d.Also...)
	if out.Amount = money.Zero(d.Amount.Currency); d.Limit != nil {
		out.Amount = *d.Limit
	}
	return out
}

// category reads the field for the main category: one chosen by ID, or a unique eligible name
// match. Ineligible or ambiguous names stay in NewCategory for the kernel to resolve.
func (f budgetForm) category(d draft) string {
	text := strings.TrimSpace(d.Main)
	for _, choice := range f.Categories {
		if choice.ID == text {
			return choice.ID
		}
	}
	var match string
	for _, choice := range f.Categories {
		if choice.SavingOnly && !d.Saving {
			continue
		}
		if strings.EqualFold(choice.Name, text) {
			if match != "" {
				return ""
			}
			match = choice.ID
		}
	}
	return match
}

// adding is the form for a new budget.
func (p *plan) adding(ctx context.Context, open record) h.Node {
	f := p.form(ctx, open)
	start := draft{Main: open.panel.category, Limit: open.usual}
	if start.Main != "" && !slices.ContainsFunc(f.Categories, func(c budgets.CategoryChoice) bool { return c.ID == start.Main }) {
		start.Main = ""
		f.goneCategory = true
	} else {
		f.hosts = p.hosts(open.panel.category)
	}
	start.ID, start.OwnerID, start.Period, start.Day, start.Amount = kernel.NewID(), budgets.Shared, budgets.Monthly, open.day, money.Zero(f.Currencies[0])
	if slices.ContainsFunc(f.Members, func(m budgets.Choice) bool { return m.ID == open.member }) {
		start.OwnerID = open.member // or the new budget would vanish at once from the page of one member
	}
	chosenHost := rx.New("")
	saved := rx.New(i18n.T(ctx, "web.budgets.form.added"))
	saveLabel := kit.Fn(func(t *rx.Track) string {
		if name := chosenHost.Get(t); name != "" {
			return i18n.T(ctx, "web.budgets.form.addTo", design.Named("budget", name))
		}
		return i18n.T(ctx, "web.budgets.add")
	})
	return design.Editor(ctx, design.EditorOpts[draft]{
		Initial: start, Close: p.back, SaveLabel: saveLabel, Saved: kit.Fn(saved.Get),
		Fields: func(m *validate.TypedForm[draft]) []widgets.FormField[draft] {
			return f.hosted(m, f.fields(ctx, m, true))
		},
		Shown: func(m *validate.TypedForm[draft], _ []widgets.FormField[draft]) {
			rx.WatchSync(ctx, func(t *rx.Track) {
				if line, chosen := f.host(m.Value(t)); chosen {
					if chosenHost.Peek() != line.Name {
						chosenHost.Set(line.Name)
					}
				} else if chosenHost.Peek() != "" {
					chosenHost.Set("")
				}
			})
			d := m.Peek()
			if text := strings.TrimSpace(d.Main); text != "" && f.plan.sawCategory(text) &&
				!slices.ContainsFunc(f.Categories, func(c budgets.CategoryChoice) bool { return c.ID == text }) {
				d.Main = ""
				m.Store().Set(d)
			}
		},
		Says: f.joinedNote,
		Save: func(ctx context.Context, d draft) (kernel.Receipt, error) {
			if line, chosen := f.host(d); chosen {
				saved.Set(i18n.T(ctx, "web.editor.saved"))
				return p.join(ctx, line, open.panel.category)
			}
			saved.Set(i18n.T(ctx, "web.budgets.form.added"))
			added, err := p.area.Add(ctx, f.filledIn(d))
			return added.Receipt, err
		},
	})
}

// editing is the form for a budget that exists. It leads back to the budget.
func (p *plan) editing(ctx context.Context, open record) h.Node {
	f := p.form(ctx, open)
	save := func(stamp kernel.Stamp) func(context.Context, draft) (kernel.Receipt, error) {
		return func(ctx context.Context, d draft) (kernel.Receipt, error) {
			return p.area.Edit(ctx, budgets.Edit{Draft: f.filledIn(d), Stamp: stamp})
		}
	}
	form := open.why.Form
	start := draftOf(form.Draft)
	start.RolloverMode = effectiveRolloverMode(start, f.method)
	start.CarryOver = start.RolloverMode == budgets.RolloverCategory
	return design.Editor(ctx, design.EditorOpts[draft]{
		Initial: start, StartField: "amount", Save: save(form.Stamp),
		Fields: func(m *validate.TypedForm[draft]) []widgets.FormField[draft] { return f.fields(ctx, m, false) },
		Close:  design.LeaveForm(ctx, p.backTo(form.ID)),
		Reload: func(ctx context.Context) (draft, func(context.Context, draft) (kernel.Receipt, error), error) {
			newest, err := p.area.Form(ctx, form.ID, open.day)
			next := draftOf(newest.Draft)
			next.RolloverMode = effectiveRolloverMode(next, f.method)
			next.CarryOver = next.RolloverMode == budgets.RolloverCategory
			return next, save(newest.Stamp), err
		},
	})
}

// joinedNote says what changes when adding into an existing budget.
func (f budgetForm) joinedNote(_ context.Context, d draft) ([]design.Sentence, error) {
	if line, chosen := f.host(d); chosen {
		return f.joins(line), nil
	}
	return nil, nil
}

// usualAmount looks up what is spent as a rule on what the form counts.
func (f budgetForm) usualAmount(ctx context.Context, d draft) (*money.Money, error) {
	if _, chosen := f.host(d); chosen {
		return nil, nil
	}
	filled := f.filledIn(d)
	if d.Saving || len(filled.CategoryIDs) == 0 && len(filled.Tags) == 0 {
		return nil, nil
	}
	return f.plan.area.Usual(ctx, budgets.UsualAsk{
		CategoryIDs: filled.CategoryIDs, Tags: filled.Tags, Period: filled.Period, Currency: filled.Amount.Currency, OwnerID: filled.OwnerID, Day: f.asked.day,
	})
}
