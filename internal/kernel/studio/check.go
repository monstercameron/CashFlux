// SPDX-License-Identifier: MIT

package studio

import (
	"errors"
	"fmt"
	"slices"

	"github.com/monstercameron/CashFlux/internal/artifacts"
	"github.com/monstercameron/CashFlux/internal/figures"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/tiles"
)

// mostLines is how many figures a tile can have, and how many results can be joined.
const mostLines = 4

// maxChartMonths is the largest month window a chart accepts (10 years).
const maxChartMonths = 120

// chartableUnit reports whether values of unit can be plotted on a chart.
func chartableUnit(unit figures.Unit) bool {
	return unit != figures.YesNo && unit != figures.Month && unit != figures.Words
}

// knownNumericTest reports whether test is a supported comparison operator for numbers, amounts,
// and days (including legacy atLeast/atMost steps).
func knownNumericTest(test Test) bool {
	switch test {
	case Is, IsNot, More, Less, atLeast, atMost:
		return true
	}
	return false
}

// knownDeed reports whether press is one of the supported button deeds.
func knownDeed(press Pressed) bool {
	switch press {
	case ApplyRules, BookDue, AddTask:
		return true
	}
	return false
}

// check reports what is wrong with what a tile shows. It asks whether the formulas can be worked out at
// all and not whether they can be today.
func (m *moment) check(problems *kernel.Problems, d Draft) error {
	book, err := m.figures(m.period(d.Time, View{}))
	if err != nil {
		return err
	}
	switch d.Kind {
	case Figure:
		if len(d.Lines) == 0 || len(d.Lines) > mostLines {
			problems.Add("lines", ProblemLines)
		}
		for i, line := range d.Lines {
			if err := m.checkLine(problems, fmt.Sprintf("lines.%d", i), line, book); err != nil {
				return err
			}
		}
	case Records:
		return m.checkList(problems, d.List)
	case Chart:
		return m.checkChart(problems, d.Chart, book)
	case Note:
		if blank(d.Text) {
			problems.Add("text", ProblemText)
		}
		return checkText(problems, "text", d.Text, book)
	case Picture, Table:
		return m.checkFile(problems, d)
	case Steps:
		return m.checkSteps(problems, d)
	default:
		problems.Add("kind", ProblemChoose)
	}
	return nil
}

// checkFormula reports a formula that cannot be read, names what does not exist or puts together what
// does not fit, and returns what it counts.
func checkFormula(problems *kernel.Problems, name, source string, book figures.Book) (figures.Unit, bool, error) {
	var unit figures.Unit
	read, err := figures.Read(source)
	if err == nil {
		if unit, err = read.Unit(book); err == nil && unit == figures.Words {
			err = &figures.Problem{Reason: figures.Unreadable}
		}
	}
	problem, _, _ := problemOf(err)
	if problem == nil {
		return unit, err == nil, err
	}
	problems.Add(name, problem.Code, problem.Args...)
	return unit, false, nil
}

func checkText(problems *kernel.Problems, name, text string, book figures.Book) error {
	for _, piece := range tiles.Pieces(text) {
		if !piece.Formula {
			continue
		}
		if _, _, err := checkFormula(problems, name, piece.Text, book); err != nil {
			return err
		}
	}
	return nil
}

func (m *moment) checkLine(problems *kernel.Problems, name string, line Line, book figures.Book) error {
	unit, ok, err := checkFormula(problems, field(name, "formula"), line.Formula, book)
	if err != nil {
		return err
	}
	if !blank(line.Target) {
		target, fine, err := checkFormula(problems, field(name, "target"), line.Target, book)
		if err != nil {
			return err
		}
		if ok && fine && !figures.Fit(unit, target) {
			problems.Add(field(name, "target"), ProblemMixed)
		}
	}
	return checkText(problems, field(name, "below"), line.Below, book)
}

func (m *moment) checkList(problems *kernel.Problems, list List) error {
	if _, ok := orders[list.Of]; !ok {
		problems.Add("list.of", ProblemChoose)
		return nil
	}
	if !list.Order.fits(list.Of) {
		problems.Add("list.order", ProblemOrder)
	}
	if list = list.fitting(); list.Only != Both && list.Only != Spent && list.Only != Earned {
		problems.Add("list.only", ProblemChoose)
	}
	return m.checkLimits(problems, "list", list)
}

// checkLimits reports a limit to a record that was deleted.
func (m *moment) checkLimits(problems *kernel.Problems, name string, list List) error {
	err := m.limitsExist(list)
	var gone goneError
	if errors.As(err, &gone) {
		problems.Add(field(name, gone.what+"Id"), ProblemChoose)
		return nil
	}
	return err
}

func (m *moment) checkChart(problems *kernel.Problems, c ChartOf, book figures.Book) error {
	c = c.fitting()
	if c.Months > maxChartMonths {
		problems.Add("chart.months", ProblemChoose)
	}
	switch c.Over {
	case NetWorth, Flow, Shares:
	case OfFigure:
		unit, ok, err := checkFormula(problems, "chart.formula", c.Formula, book)
		if err != nil {
			return err
		}
		if ok && !chartableUnit(unit) {
			problems.Add("chart.formula", ProblemFormula)
		}
		return nil
	case Spending, Income, Left:
		if c.FieldKey != "" && !slices.Contains(m.fieldKeys(), c.FieldKey) {
			problems.Add("chart.fieldKey", ProblemChoose)
		}
		if c.FieldKey != "" && blank(c.FieldValue) {
			problems.Add("chart.fieldValue", ProblemChoose)
		}
		return m.checkLimits(problems, "chart", List{CategoryID: c.CategoryID})
	default:
		problems.Add("chart.over", ProblemChoose)
	}
	return nil
}

// fieldKeys are the household's own fields of transactions.
func (m *moment) fieldKeys() []string {
	var out []string
	for _, one := range m.records.Data.CustomDefs {
		if one.EntityType == "transaction" {
			out = append(out, one.Key)
		}
	}
	return out
}

func (m *moment) checkFile(problems *kernel.Problems, d Draft) error {
	file, ok, err := kernel.Get(m.r, kernel.Artifacts, d.File.ID)
	if err != nil {
		return err
	}
	picture := file.Kind == artifacts.KindImage
	if !ok || picture != (d.Kind == Picture) || !picture && artifacts.IsBinaryKind(file.Kind) {
		problems.Add("file", ProblemChoose)
	}
	if d.Kind == Picture && d.File.Describe == "" {
		problems.Add("describe", ProblemDescribe)
	}
	return nil
}

// checkSteps reports what is wrong with the names of steps, and the first step that never works.
func (m *moment) checkSteps(problems *kernel.Problems, d Draft) error {
	seen := map[string]bool{}
	for i, step := range d.Steps {
		if seen["id "+step.ID] || blank(step.ID) {
			return fmt.Errorf("studio: step %d has the id %q: %w", i, step.ID, kernel.ErrInvalid)
		}
		seen["id "+step.ID] = true
		switch {
		case step.Name == "":
		case !figureName.MatchString(step.Name):
			problems.Add(stepField(i, "name"), ProblemName)
		case seen[step.Name] || m.exists(step.Name):
			problems.Add(stepField(i, "name"), ProblemNameTaken)
		}
		seen[step.Name] = true
		if step.Kind == Show && !step.List.Order.known() {
			problems.Add(stepField(i, "order"), ProblemOrder)
		}
		if step.Kind == Join && len(step.From) > mostLines {
			problems.Add(stepField(i, "from"), ProblemLines)
		}
		if step.Kind == Button && step.Press == AddTask && blank(step.Value) {
			problems.Add(stepField(i, "value"), ProblemTitle)
		}
	}
	if len(d.Steps) == 0 {
		problems.Add("steps", ProblemSteps)
		return nil
	}
	r, err := m.run(d, m.period(d.Time, View{}))
	if err != nil {
		return err
	}
	for i := range d.Steps {
		problem, err := r.wrong(i)
		if err != nil {
			return err
		}
		if problem != nil {
			problems.Add(problem.Field, problem.Code, problem.Args...)
			return nil // Those after it do not work because of it.
		}
	}
	if last, err := r.at(r.last()); err == nil && last.drawn == nil {
		problems.Add("steps", ProblemSteps)
	}
	return nil
}

func (o Order) known() bool { return slices.Contains([]Order{Standard, Largest, ByName, Oldest}, o) }

// wrong returns why a step never works, or nil for one that works or has only no value today.
func (r *run) wrong(i int) (*kernel.Problem, error) {
	_, err := r.at(i)
	var gone goneError
	var step stepError
	switch problem, _, _ := problemOf(err); {
	case err == nil:
		return nil, nil
	case errors.Is(err, errWaiting):
		return &kernel.Problem{Field: stepField(i, ""), Code: ProblemChoose}, nil
	case errors.As(err, &gone):
		return &kernel.Problem{Field: stepField(i, gone.what+"Id"), Code: ProblemChoose}, nil
	case errors.As(err, &step):
		return &kernel.Problem{Field: stepField(i, step.problem.Field), Code: step.problem.Code, Args: step.problem.Args}, nil
	case problem == nil:
		return nil, err
	case problem.Code == ProblemZero, problem.Code == ProblemNoValue:
		return nil, nil
	default:
		return &kernel.Problem{Field: stepField(i, "formula"), Code: problem.Code, Args: problem.Args}, nil
	}
}
