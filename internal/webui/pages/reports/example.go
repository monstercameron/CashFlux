// SPDX-License-Identifier: MIT

package reports

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/reports"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// Example answers with made-up records, so that the page can be built and looked at before the
// kernel has the area. Only the preview shows it, and it goes away with the first real answer. It
// adds up three made-up years, so that every time, filter and way to list has figures that agree.
func Example() reports.API {
	return &example{payments: examplePayments(), copies: exampleCopies(), drafts: map[int]reports.TaxDraft{}, last: reports.Time{Kind: reports.Months, Months: 12}}
}

// example forgets everything when the page is loaded again.
type example struct {
	payments []payment

	mu      sync.Mutex
	last    reports.Time
	against reports.Against
	views   []reports.SavedView
	copies  []reports.Copy
	drafts  map[int]reports.TaxDraft
}

// change does what a command does. The receipt is empty, because nothing here can be undone.
func (e *example) change(ctx context.Context, do func()) (kernel.Receipt, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	do()
	design.Use(ctx).Commits.Update(func(n uint64) uint64 { return n + 1 })
	return kernel.Receipt{}, nil
}

func (e *example) Choose(ctx context.Context, chosen reports.Time, against reports.Against) (kernel.Receipt, error) {
	return e.change(ctx, func() { e.last, e.against = chosen, against })
}

func (e *example) SaveView(ctx context.Context, viewID, name string, view reports.View) (kernel.Receipt, error) {
	if strings.TrimSpace(name) == "" {
		return kernel.Receipt{}, &kernel.InvalidError{Problems: []kernel.Problem{{Field: "name", Code: reports.ProblemName}}}
	}
	return e.change(ctx, func() {
		e.views = slices.DeleteFunc(slices.Clone(e.views), func(v reports.SavedView) bool { return strings.EqualFold(v.Name, name) })
		e.views = append(e.views, reports.SavedView{ID: viewID, Name: name, View: view})
	})
}

func (e *example) ForgetView(ctx context.Context, viewID string) (kernel.Receipt, error) {
	return e.change(ctx, func() {
		e.views = slices.DeleteFunc(slices.Clone(e.views), func(v reports.SavedView) bool { return v.ID == viewID })
	})
}

func (e *example) Copies(context.Context) ([]reports.Copy, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return slices.Clone(e.copies), nil
}

func (e *example) RemoveCopy(ctx context.Context, copyID string) (kernel.Receipt, error) {
	return e.change(ctx, func() {
		e.copies = slices.DeleteFunc(slices.Clone(e.copies), func(c reports.Copy) bool { return c.ID == copyID })
	})
}

// asked is what Page and the other queries look at: the payments of the time and of the one before.
func (e *example) asked(view reports.View) (span reports.Span, before *reports.Span, against reports.Against, now, then []payment) {
	span = e.span(view.Time)
	if view.Against == reports.AsUsual {
		view.Against = e.against
	}
	before, against = e.before(span, view.Against)
	now = e.within(view, span)
	if before != nil {
		then = e.within(view, *before)
	}
	return span, before, against, now, then
}

func (e *example) Page(_ context.Context, view reports.View) (reports.Page, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	span, before, against, now, then := e.asked(view)
	in, out := direction(now, true), direction(now, false)
	p := reports.Page{
		Today: exampleToday, CanEdit: true, Span: span, Before: before, Against: against, In: sum(in), Out: sum(out),
		StepKind: stepKind(span.Days), Copies: len(e.copies), Views: slices.Clone(e.views), Rhythm: rhythm(out, span.Days),
		Went: list(out, direction(then, false), before != nil, view.By, view.MostChanged),
		Came: list(in, direction(then, true), before != nil, reports.ByCategory, false),
		Ways: []reports.Way{{By: reports.ByCategory}, {By: reports.ByShop}, {By: reports.ByMember}, {By: reports.ByTag}, {By: reports.ByClass}, {By: reports.ByPayment}},
		Choices: reports.Choices{
			Members: []reports.Choice{{ID: "nora", Name: "Nora"}, {ID: "ben", Name: "Ben"}},
			Banks:   []reports.Choice{{ID: "Harbor Bank", Name: "Harbor Bank"}, {ID: "Summit Credit Union", Name: "Summit Credit Union"}},
		},
	}
	for _, a := range exampleAccounts {
		p.Choices.Accounts = append(p.Choices.Accounts, reports.Choice{ID: a.id, Name: a.name})
		p.Choices.Kinds = append(p.Choices.Kinds, a.kind)
	}
	p.Steps = stepsOf(span, now, p.StepKind)
	for _, step := range p.Steps {
		if !step.Running {
			p.Finished++
			if step.Kept.IsPositive() {
				p.KeptIn++
			}
		}
	}
	p.Kept = usd(p.In.Amount.Amount - p.Out.Amount.Amount)
	categories := list(out, direction(then, false), before != nil, reports.ByCategory, false)
	if came := p.In.Amount.Amount; came > 0 {
		percent := int(p.Kept.Amount * 100 / came)
		p.KeptPercent, p.Shares = &percent, shares(categories, p.Kept.Amount, came)
	}
	p.Answer, p.Checks, p.Findings = answerOf(p, then, categories), checksOf(p, out), findingsOf(p, out)
	p.Basis = reports.Basis{
		Transactions: len(now), Accounts: 3, Transfers: 46, LeftOut: 2, LeftOutAmount: kernel.Total{Amount: usd(310_00)}, Later: 1,
		CheckedThrough: exampleDay(2026, 11, 30), Converted: []string{"EUR"},
	}
	for _, v := range e.views {
		if v.View.Time == view.Time && slices.Equal(v.View.MemberIDs, view.MemberIDs) && slices.Equal(v.View.AccountIDs, view.AccountIDs) {
			p.ActiveViewID = v.ID
		}
	}
	return p, nil
}

func (e *example) Line(_ context.Context, view reports.View, lineID string, payments int) (reports.Detail, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	span, before, _, now, then := e.asked(view)
	by, d := wayOfID(lineID), reports.Detail{Income: strings.HasPrefix(lineID, "in:")}
	inLine := func(p payment) bool { return lineOf(p, by).ID == lineID || p.part == lineID }
	if lineID == reports.FeesID {
		inLine = func(p payment) bool { return p.category == reports.FeesID }
	}
	keep := func(all []payment) []payment {
		return slices.DeleteFunc(slices.Clone(all), func(p payment) bool { return !inLine(p) })
	}
	known := keep(e.payments)
	if len(known) == 0 {
		return d, kernel.ErrNotFound
	}
	now, then = keep(now), keep(then)
	d.Line = lineOf(known[0], by)
	if known[0].part == lineID {
		d.Line = reports.Line{ID: lineID, Name: exampleCategories[lineID]}
	}
	d.Line.Amount = sum(now).Amount
	if before != nil {
		d.Line.Change = changeOf(d.Line.Amount.Amount, sum(then).Amount.Amount)
	}
	for _, step := range stepsOf(span, now, stepKind(span.Days)) {
		d.Points = append(d.Points, reports.Point{Step: step, Amount: usd(step.In.Amount + step.Out.Amount)})
	}
	d.PartsBy, d.CategoryID = reports.Shops, strings.TrimPrefix(lineID, "in:")
	parts := reports.ByShop
	if by != reports.ByCategory {
		d.PartsBy, d.CategoryID, parts = reports.Categories, "", reports.ByCategory
	} else if known[0].part != "" && known[0].part != lineID {
		d.PartsBy = reports.Subcategories
	}
	spent := slices.Clone(now)
	for i := range spent {
		spent[i].in = false
		if d.PartsBy == reports.Subcategories {
			spent[i].category = spent[i].part
		}
	}
	if d.PartsBy == reports.Subcategories {
		parts = reports.ByCategory
	}
	d.Parts, d.Count = list(spent, nil, false, parts, false).Lines, len(now)
	if by == reports.ByCategory && !d.Income {
		d.BudgetID = lineID
	}
	for _, p := range slices.Backward(now) {
		if len(d.Payments) < payments {
			d.Payments = append(d.Payments, paidFor(p))
		}
	}
	return d, nil
}

func (e *example) Table(_ context.Context, view reports.View) (reports.Table, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	span, _, _, now, _ := e.asked(view)
	kind := reports.Monthly
	if span.Days > 366 {
		kind = reports.Yearly
	}
	t := reports.Table{Columns: stepsOf(span, now, kind)}
	for _, step := range t.Columns {
		t.In.Cells, t.Out.Cells, t.Kept.Cells = append(t.In.Cells, step.In), append(t.Out.Cells, step.Out), append(t.Kept.Cells, step.Kept)
	}
	for _, line := range list(direction(now, false), nil, false, reports.ByCategory, false).Lines {
		if line.Kind == reports.NoRate {
			continue
		}
		row := reports.TableRow{Line: line, Total: line.Amount}
		for _, step := range stepsOf(span, slices.DeleteFunc(slices.Clone(now), func(p payment) bool { return lineOf(p, reports.ByCategory).ID != line.ID }), kind) {
			row.Cells = append(row.Cells, step.Out)
		}
		t.Rows = append(t.Rows, row)
	}
	return t, nil
}

func (e *example) Full(ctx context.Context, view reports.View) (reports.Full, error) {
	table, err := e.Table(ctx, view)
	full := reports.Full{Table: table}
	for _, by := range []reports.By{reports.ByCategory, reports.ByShop, reports.ByMember, reports.ByTag, reports.ByClass} {
		if by != view.By {
			other := view
			other.By = by
			page, _ := e.Page(ctx, other)
			full.Lists = append(full.Lists, reports.WayList{Way: reports.Way{By: by}, List: page.Went})
		}
	}
	return full, err
}

func (e *example) File(ctx context.Context, view reports.View, request reports.FileRequest) (reports.File, error) {
	page, err := e.Page(ctx, view)
	var text strings.Builder
	for _, line := range page.Went.Lines {
		fmt.Fprintf(&text, "%q,%s,%s\n", line.Name, money.FormatMinor(line.Amount.Amount, 2), line.Amount.Currency)
	}
	return reports.File{Name: string(request.Kind) + "-example.csv", MIME: "text/csv", Data: []byte(text.String())}, err
}
