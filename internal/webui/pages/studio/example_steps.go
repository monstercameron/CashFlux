// SPDX-License-Identifier: MIT

package studio

import (
	"context"
	"slices"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/studio"
)

// ToSteps takes a tile apart into what it starts with and how it shows it.
func (e *example) ToSteps(_ context.Context, d studio.Draft) (studio.Draft, error) {
	take, show := studio.Step{ID: "s1", Kind: studio.Take}, studio.Step{ID: "s2", Kind: studio.Show, As: d.Kind}
	switch d.Kind {
	case studio.Steps:
		return d, nil
	case studio.Figure:
		take.Formula, show.Line = d.Lines[0].Formula, d.Lines[0]
	case studio.Records:
		take.Of, take.List, show.List = d.List.Of, d.List, d.List
	case studio.Chart:
		take.Chart = d.Chart
	default:
		return studio.Draft{}, refused("", studio.ProblemSteps)
	}
	d.Kind, d.Steps = studio.Steps, []studio.Step{take, show}
	return d, nil
}

// showSteps shows what the last step gives. The rows between the steps are always the same ones.
func (e *example) showSteps(out *studio.Shown, d studio.Draft) {
	column := func(name string, kind studio.ColumnKind) studio.Column {
		return studio.Column{Name: name, Label: studio.Label{Code: "studio.column." + name}, Kind: kind}
	}
	var now studio.StepShown
	var from studio.Step
	for _, step := range d.Steps {
		before := now
		now = studio.StepShown{ID: step.ID, Rows: -1}
		choose := func(field string) { now.Problem = &kernel.Problem{Field: field, Code: studio.ProblemChoose} }
		switch step.Kind {
		case studio.Take, studio.Work:
			if from = step; step.Of != "" {
				now.Rows, now.Columns = 12, []studio.Column{column("name", studio.OfWords), column("category", studio.OfWords), column("amount", studio.OfAmounts)}
			} else if checked := e.check(step.Formula); step.Formula != "" {
				now.Value, now.Problem = checked.Value, checked.Problem
			}
		case studio.Keep:
			if step.Column == "" {
				now.Waits = studio.WaitsForChoice
			} else if now.Rows, now.Columns = 5, before.Columns; !slices.ContainsFunc(before.Columns, func(c studio.Column) bool { return c.Name == step.Column }) {
				now.Rows, now.Columns = -1, nil
				choose("column")
			}
		case studio.AddUp:
			if step.By != "" {
				now.Rows, now.Grouped, now.Columns = 3, true, []studio.Column{column(step.By, studio.OfWords), column("amount", studio.OfAmounts)}
			} else {
				now.Value = dollars(461238)
			}
		case studio.Show:
			if before.Waits != "" {
				now.Waits = studio.WaitsForStep
				break
			}
			e.showStep(out, from, step, before)
		}
		out.Steps = append(out.Steps, now)
	}
	out.Waiting = out.Kind == studio.Steps
}

func (e *example) showStep(out *studio.Shown, from, step studio.Step, before studio.StepShown) {
	switch {
	case before.Value != nil:
		out.Kind, out.Lines = studio.Figure, []studio.LineShown{{Value: *before.Value, Below: e.words(step.Line.Below)}}
	case from.Chart.Over != "":
		out.Kind = studio.Chart
		showChart(out, from.Chart)
	case before.Rows >= 0 && step.As == studio.Chart:
		out.Kind = studio.Chart
		showChart(out, studio.ChartOf{Over: studio.Shares})
	case before.Rows >= 0:
		out.Kind, from.List.Rows = studio.Records, step.List.Rows
		showRecords(out, from.List)
	}
}
