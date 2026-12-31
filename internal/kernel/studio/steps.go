// SPDX-License-Identifier: MIT

package studio

import (
	"cmp"
	"errors"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/figures"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/lookback"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/tiles"
)

// result is what came out of a step: a value, rows, or something drawn. A step that only changed
// colours has none of them.
type result struct {
	value *figures.Value
	// table is true for rows, also when there are none. grouped says that each stands for several
	// records, put together by the column by.
	table, grouped bool
	rows           []record
	columns        []Column
	by             Column
	// chart is a chart that was taken as it is.
	chart *Shown
	drawn *Shown
	// missing are the currencies without a rate. Those of a value are in the value.
	missing []string
	// link and about say what the rows or the value come from.
	link  Link
	about string
}

// run works out the steps of a tile over a stretch of time, each once and when something needs it.
type run struct {
	m     *moment
	p     lookback.Period
	steps []Step
	// old are the steps of an earlier version as they are stored, by their id.
	old  map[string]tiles.Step
	book figures.Book
	done []*outcome
}

type outcome struct {
	result result
	err    error
	busy   bool
}

func (m *moment) run(d Draft, p lookback.Period) (*run, error) {
	book, err := m.figures(p)
	if err != nil {
		return nil, err
	}
	return &run{m: m, p: p, steps: d.Steps, old: m.former(d), book: book, done: make([]*outcome, len(d.Steps))}, nil
}

// former returns the stored steps of an earlier version that a draft has, by their id. A copy of a tile
// names them with the id of the tile they come from.
func (m *moment) former(d Draft) map[string]tiles.Step {
	out := map[string]tiles.Step{}
	for _, step := range d.Steps {
		if step.Kind != Former {
			continue
		}
		tileID, id := d.ID, step.ID
		if at := strings.LastIndex(step.ID, "/"); at >= 0 {
			tileID, id = step.ID[:at], step.ID[at+1:]
		}
		// A copy that was saved holds the step itself, under the long id.
		for _, from := range [][2]string{{d.ID, step.ID}, {tileID, id}} {
			tile, _ := m.made.Tile(from[0])
			at := slices.IndexFunc(tile.Steps, func(s tiles.Step) bool { return s.ID == from[1] && s.Old != nil })
			if at >= 0 {
				out[step.ID] = tile.Steps[at]
				break
			}
		}
	}
	return out
}

// showSteps shows what the last step gives that no other takes from.
func (m *moment) showSteps(out *Shown, d Draft, p lookback.Period) error {
	if len(d.Steps) == 0 {
		return errWaiting
	}
	r, err := m.run(d, p)
	if err != nil {
		return err
	}
	if out.Steps, err = r.says(); err != nil {
		return err
	}
	last, err := r.at(r.last())
	if err != nil {
		return err
	}
	if last.drawn == nil {
		return errWaiting
	}
	shown := *last.drawn
	shown.ID, shown.Title, shown.Width, shown.Today, shown.Steps = out.ID, out.Title, out.Width, out.Today, out.Steps
	if len(shown.Lines) == 1 {
		// The title of the tile names it already.
		shown.Lines = []LineShown{shown.Lines[0]}
		shown.Lines[0].Label = Label{}
	}
	*out = shown
	return nil
}

// at returns what came out of a step.
func (r *run) at(i int) (result, error) {
	if done := r.done[i]; done != nil {
		if done.busy {
			return result{}, badStep("from", ProblemCircle)
		}
		return done.result, done.err
	}
	now := &outcome{busy: true}
	r.done[i] = now
	now.result, now.err = r.work(i)
	now.busy = false
	return now.result, now.err
}

// index finds a step by its id.
func (r *run) index(id string) int {
	return slices.IndexFunc(r.steps, func(s Step) bool { return s.ID == id })
}

// from returns the places of the steps that a step takes from, -1 for one that does not exist. Without
// any it is the step before, for those that have to take from something.
func (r *run) from(i int) []int {
	s := r.steps[i]
	switch s.Kind {
	case Take, Work, Button:
		return nil
	}
	if len(s.From) == 0 {
		if i == 0 || s.Kind == Former {
			return nil
		}
		return []int{i - 1}
	}
	out := make([]int, len(s.From))
	for n, id := range s.From {
		out[n] = r.index(id)
	}
	return out
}

// source returns the result of the nth step that a step takes from.
func (r *run) source(i, n int) (result, error) {
	from := r.from(i)
	if n >= len(from) || from[n] < 0 {
		return result{}, errWaiting
	}
	return r.at(from[n])
}

// last returns the last step that no other one takes from.
func (r *run) last() int {
	taken := make([]bool, len(r.steps))
	for i, s := range r.steps {
		for _, from := range r.from(i) {
			if from >= 0 && from != i {
				taken[from] = true
			}
		}
		book := stepBook{run: r, self: i}
		for _, name := range namesIn(s) {
			if at := book.find(name); at >= 0 {
				taken[at] = true
			}
		}
	}
	for i := len(taken) - 1; i >= 0; i-- {
		if !taken[i] {
			return i
		}
	}
	return len(taken) - 1
}

// namesIn returns the figures and steps that the formulas of a step name.
func namesIn(s Step) []string {
	var out []string
	for _, formula := range (tiles.Tile{Steps: []tiles.Step{s.stored(tiles.Step{})}}).Formulas() {
		out = append(out, names(formula)...)
	}
	return out
}

func (r *run) work(i int) (result, error) {
	s := r.steps[i]
	switch s.Kind {
	case Take:
		return r.take(i)
	case Keep:
		in, err := r.rows(i)
		if err != nil {
			return result{}, err
		}
		return r.m.keep(in, s.Column, s.Test, s.Value)
	case AddUp:
		in, err := r.rows(i)
		if err != nil {
			return result{}, err
		}
		return r.m.addUp(in, s)
	case Work:
		v, err := r.formula(i, s.Formula)
		return result{value: &v}, err
	case Choose:
		v, err := r.formula(i, s.Formula)
		switch {
		case err != nil:
			return result{}, err
		case v.Yes():
			return r.source(i, 0)
		}
		return r.source(i, 1)
	case Show:
		return r.show(i)
	case Join:
		return r.join(i)
	case Button:
		if s.Press == "" {
			return result{}, errWaiting
		}
		if !knownDeed(s.Press) {
			return result{}, badStep("press", ProblemChoose)
		}
		return result{drawn: &Shown{Kind: Steps, Button: &ButtonShown{StepID: s.ID, Press: s.Press, Title: strings.TrimSpace(s.Value)}}}, nil
	case Former:
		return r.earlier(i)
	}
	return result{}, badStep("kind", ProblemSteps)
}

func (r *run) formula(i int, source string) (figures.Value, error) {
	if strings.TrimSpace(source) == "" {
		return figures.Value{}, errWaiting
	}
	return work(source, stepBook{run: r, self: i})
}

func (r *run) take(i int) (result, error) {
	s := r.steps[i]
	switch {
	case s.Of != "":
		list := s.List
		list.Of = s.Of
		list = list.fitting()
		rows, missing, err := r.m.recordsOf(s.Of, list, r.p)
		return result{
			table: true, rows: rows, columns: columnsOf(s.Of), missing: missing, link: r.m.listLink(list, r.p),
			about: r.m.about(list.AccountID, list.CategoryID, list.Tag, list.MemberID),
		}, err
	case s.Chart.Over != "":
		return r.takeChart(s.Chart)
	}
	v, err := r.formula(i, s.Formula)
	return result{value: &v, link: r.m.linkOf(s.Formula, r.p)}, err
}

// takeChart takes a chart as it is. Its points or shares are the rows for a step after it. What came in
// and was spent are two figures for each month and make no rows.
func (r *run) takeChart(c ChartOf) (result, error) {
	chart := Shown{Kind: Chart, Today: r.m.today}
	if err := r.m.showChart(&chart, c, r.p); err != nil {
		return result{}, err
	}
	out := result{chart: &chart, missing: chart.Missing, link: chart.Link, about: chart.About}
	if c.Over == Flow {
		return out, nil
	}
	out.table, out.grouped, out.by = true, true, column("month", OfDays)
	if c.Over == Shares {
		out.by = column("category", OfWords)
	}
	kind := OfAmounts
	add := func(row Row, value Value) {
		one := record{Row: row, category: row.Title}
		var v figures.Value
		if value.Kind == Amount {
			v, one.Amount = r.m.amount(value.Money.Amount), &value.Money
		} else {
			kind, one.Value = OfNumbers, &value
			v, _ = figures.Ratio(value.Hundredths, 100)
		}
		one.value = &v
		out.rows = append(out.rows, one)
	}
	for _, point := range chart.Points {
		if point.Value != nil {
			add(Row{ID: point.Day.Format("2006-01"), Day: point.Day}, *point.Value)
		}
	}
	for _, slice := range chart.Slices {
		add(Row{ID: slice.ID, Title: slice.Name}, slice.Value)
	}
	out.columns = []Column{out.by, column("amount", kind)}
	return out, nil
}

// rows returns the rows that a step takes from.
func (r *run) rows(i int) (result, error) {
	in, err := r.source(i, 0)
	if err == nil && !in.table {
		err = badStep("from", ProblemColumn)
	}
	return in, err
}

// show draws a value or rows.
func (r *run) show(i int) (result, error) {
	in, err := r.source(i, 0)
	if err != nil {
		return result{}, err
	}
	s := r.steps[i]
	as := s.As
	switch {
	case as != "":
	case in.value != nil:
		as = Figure
	case in.chart != nil:
		as = Chart
	default:
		as = Records
	}
	var out *Shown
	switch {
	case as == Figure && in.value != nil:
		if out, err = r.figure(i, *in.value); err != nil {
			return result{}, err
		}
	case as == Records && in.table:
		out = &Shown{}
		out.take(slices.Clone(in.rows), in.missing, s.List)
	case as == Chart && in.chart != nil:
		chart := *in.chart
		out = &chart
	case as == Chart && in.grouped:
		if out, err = r.chart(in); err != nil {
			return result{}, err
		}
	default:
		return result{}, badStep("as", ProblemSteps)
	}
	out.Kind, out.Title = cmp.Or(out.Kind, as), strings.TrimSpace(s.Value)
	out.Link, out.About, out.Today = in.link, in.about, r.m.today
	return result{drawn: out}, nil
}

// figure shows a value with what stands below it, what it is measured against and what it was before.
func (r *run) figure(i int, v figures.Value) (*Shown, error) {
	if v.Unit == figures.Words {
		return &Shown{Kind: Note, Text: []Block{{Kind: Paragraph, Words: []Words{{Text: v.String()}}}}}, nil
	}
	line, source := r.steps[i].Line, r.steps[r.from(i)[0]].Formula
	shown := cmp.Or(line.Shown, r.m.shownAs(source))
	one, missing, err := r.m.lineOf(v, line, shown, stepBook{run: r, self: i})
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(source) != "" {
		one.Label = r.m.label(source)
	}
	if line.Compare {
		then, err := r.m.run(Draft{Steps: r.steps}, r.p.Before(r.m.today))
		if err != nil {
			return nil, err
		}
		then.old = r.old
		if was, err := then.source(i, 0); err == nil && was.value != nil {
			if err := r.m.compare(&one, v, *was.value, shown); err != nil {
				return nil, err
			}
			missing = union(missing, was.value.Missing)
		}
	}
	return &Shown{Lines: []LineShown{one}, Missing: missing}, nil
}

// chart draws groups: by days or months over time, others as shares of their whole.
func (r *run) chart(in result) (*Shown, error) {
	out := &Shown{Missing: in.missing, Empty: len(in.rows) == 0}
	if out.Empty {
		return out, nil
	}
	if in.by.Kind == OfDays {
		dots := make([]dot, len(in.rows))
		for i, row := range in.rows {
			dots[i] = dot{day: row.Day, first: *row.value, ok: true}
			if in.by.Name == "month" {
				dots[i].day = lookback.Month(row.Day).Until(r.m.today).To
			}
		}
		if err := r.m.points(out, dots, Number); err != nil {
			return nil, err
		}
		return out, r.m.sayMost(out, dots, Number)
	}
	rows, amounts := make([]lookback.Row, len(in.rows)), true
	for i, row := range in.rows {
		size := int64(0)
		if row.Amount != nil {
			size = row.Amount.Amount
		} else {
			amounts, size = false, row.Value.Hundredths
		}
		rows[i] = lookback.Row{Key: row.ID, Amount: money.New(size, r.m.rates.Base)}
	}
	if err := r.m.slices(out, rows, func(row lookback.Row) string { return row.Key }); err != nil {
		return nil, err
	}
	for i := range out.Slices {
		if !amounts {
			out.Slices[i].Value = Value{Kind: Number, Hundredths: out.Slices[i].Value.Money.Amount}
		}
	}
	return out, nil
}

// join puts drawn results below one another. One that does not work says so in its place.
func (r *run) join(i int) (result, error) {
	from := r.from(i)
	if len(from) == 0 {
		return result{}, errWaiting
	}
	out := &Shown{Kind: Steps, Today: r.m.today, Empty: true}
	for n := range from {
		in, err := r.source(i, n)
		if errors.Is(err, errWaiting) {
			return result{}, err
		}
		if err != nil {
			trouble, err := troubleOf(err)
			if err != nil {
				return result{}, err
			}
			out.Parts, out.Empty = append(out.Parts, Shown{Kind: Steps, Today: r.m.today, Trouble: trouble}), false
			continue
		}
		if in.drawn == nil {
			return result{}, badStep("from", ProblemSteps)
		}
		out.Parts, out.Missing = append(out.Parts, *in.drawn), union(out.Missing, in.drawn.Missing)
		out.Empty = out.Empty && in.drawn.Empty
		if out.Link == (Link{}) {
			out.Link = in.drawn.Link
		}
	}
	return result{drawn: out}, nil
}

// says returns what came out of each step.
func (r *run) says() ([]StepShown, error) {
	out := make([]StepShown, len(r.steps))
	for i, s := range r.steps {
		one := StepShown{ID: s.ID, Rows: -1}
		res, err := r.at(i)
		if err == nil && res.value != nil && res.value.Unit != figures.Words {
			one.Value, err = r.m.value(*res.value, cmp.Or(s.Line.Shown, r.m.shownAs(s.Formula)))
			if err == nil {
				one.Missing = union(one.Missing, res.value.Missing)
			}
		}
		if err == nil {
			if res.table {
				one.Rows, one.Grouped, one.Columns = len(res.rows), res.grouped, res.columns
			}
			one.Missing = union(one.Missing, res.missing)
			if res.drawn != nil {
				one.Missing = union(one.Missing, res.drawn.Missing)
			}
		}
		if errors.Is(err, errWaiting) {
			one.Waits = r.waits(i)
		} else if err != nil {
			trouble, err := troubleOf(err)
			if err != nil {
				return nil, err
			}
			if one.Problem = trouble.Problem; one.Problem == nil {
				one.Problem = &kernel.Problem{Field: "list", Code: ProblemChoose}
			}
		}
		out[i] = one
	}
	return out, nil
}

// waits says whether a step that waits does so for itself or for one that it needs.
func (r *run) waits(i int) StepWait {
	needs := r.from(i)
	book := stepBook{run: r, self: i}
	for _, name := range namesIn(r.steps[i]) {
		needs = append(needs, book.find(name))
	}
	for _, need := range needs {
		if need < 0 {
			continue
		}
		if _, err := r.at(need); errors.Is(err, errWaiting) {
			return WaitsForStep
		}
	}
	return WaitsForChoice
}

// stepBook is the household's figures with the named steps of a tile. The name of a step wins, but in
// its own formula it means the figure.
type stepBook struct {
	run  *run
	self int
}

func (b stepBook) find(name string) int {
	return slices.IndexFunc(b.run.steps, func(s Step) bool { return name != "" && s.Name == name && s.ID != b.run.steps[b.self].ID })
}

// Unit implements figures.Book.
func (b stepBook) Unit(name string) (figures.Unit, error) {
	if at := b.find(name); at >= 0 {
		v, err := b.value(at, name)
		return v.Unit, err
	}
	unit, err := b.run.book.Unit(name)
	return unit, b.own(name, err)
}

// Value implements figures.Book.
func (b stepBook) Value(name string) (figures.Value, error) {
	if at := b.find(name); at >= 0 {
		return b.value(at, name)
	}
	v, err := b.run.book.Value(name)
	return v, b.own(name, err)
}

// own says that a step uses itself when no figure has its name.
func (b stepBook) own(name string, err error) error {
	if p := figures.ProblemOf(err); p != nil && p.Reason == figures.Unknown && p.Name == b.run.steps[b.self].Name && p.Name == name {
		return &figures.Problem{Reason: figures.Circle, Name: name}
	}
	return err
}

// value returns the value of another step. Rows have none.
func (b stepBook) value(at int, name string) (figures.Value, error) {
	res, err := b.run.at(at)
	var step stepError
	problem := figures.ProblemOf(err)
	switch {
	case err == nil && res.value != nil:
		return *res.value, nil
	case err == nil:
		return figures.Value{}, &figures.Problem{Reason: figures.Unknown, Name: name}
	case errors.As(err, &step) && step.problem.Code == ProblemCircle, problem != nil && problem.Reason == figures.Circle:
		return figures.Value{}, &figures.Problem{Reason: figures.Circle, Name: name}
	case problem != nil, errors.As(err, &step), errors.As(err, new(goneError)):
		return figures.Value{}, &figures.Problem{Reason: figures.NoValue, Name: name}
	}
	return figures.Value{}, err
}
