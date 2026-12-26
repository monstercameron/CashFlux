// SPDX-License-Identifier: MIT

package studio

import (
	"cmp"
	"errors"
	"slices"
	"strconv"
	"strings"

	"github.com/monstercameron/CashFlux/internal/artifacts"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/figures"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/lookback"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/tiles"
)

// tableRows is how many rows of a file a tile shows.
const tableRows = 10

// errWaiting means that something still has to be chosen.
var errWaiting = errors.New("studio: something has to be chosen")

// show returns what a tile shows. A tile that cannot be worked out says why in Shown.Trouble.
func (m *moment) show(d Draft, view View) (Shown, error) {
	p := m.period(d.Time, view)
	out := Shown{ID: d.ID, Title: d.Title, Kind: d.Kind, Width: d.Width, Today: m.today}
	err := m.fill(&out, d, p)
	if errors.Is(err, errWaiting) {
		return Shown{ID: d.ID, Title: d.Title, Kind: d.Kind, Width: d.Width, Today: m.today, Waiting: true, Steps: out.Steps}, nil
	}
	if err != nil {
		trouble, err := troubleOf(err)
		if err != nil {
			return Shown{}, err
		}
		trouble.ID, trouble.Title = d.ID, d.Title
		return Shown{ID: d.ID, Title: d.Title, Kind: d.Kind, Width: d.Width, Today: m.today, Trouble: trouble, Steps: out.Steps}, nil
	}
	return out, nil
}

func (m *moment) fill(out *Shown, d Draft, p lookback.Period) error {
	switch d.Kind {
	case Records:
		return m.showList(out, d.List, p)
	case Chart:
		return m.showChart(out, d.Chart, p)
	case Note:
		return m.showNote(out, d.Text, p)
	case Picture, Table:
		return m.showFile(out, d)
	case Steps:
		return m.showSteps(out, d, p)
	}
	return m.showLines(out, d.Lines, p)
}

// showLines works out a tile of figures.
func (m *moment) showLines(out *Shown, lines []Line, p lookback.Period) error {
	if len(lines) == 0 {
		return errWaiting
	}
	now, err := m.figures(p)
	if err != nil {
		return err
	}
	for _, line := range lines {
		shown, missing, err := m.line(line, now)
		if err != nil {
			return err
		}
		if len(lines) > 1 {
			shown.Label = m.label(line.Formula)
		}
		if line.Compare {
			then, err := m.figures(before(p))
			if err != nil {
				return err
			}
			is, err := work(line.Formula, now)
			if err != nil {
				return err
			}
			// One that had no value then has no comparison.
			if was, err := work(line.Formula, then); err == nil {
				if err := m.compare(&shown, is, was, cmp.Or(line.Shown, m.shownAs(line.Formula))); err != nil {
					return err
				}
				missing = union(missing, was.Missing)
			}
		}
		out.Lines, out.Missing = append(out.Lines, shown), union(out.Missing, missing)
	}
	out.Link = m.linkOf(lines[0].Formula, p)
	return nil
}

// line works out one figure of a tile.
func (m *moment) line(line Line, book figures.Book) (LineShown, []string, error) {
	if strings.TrimSpace(line.Formula) == "" {
		return LineShown{}, nil, errWaiting
	}
	v, err := work(line.Formula, book)
	if err != nil {
		return LineShown{}, nil, err
	}
	return m.lineOf(v, line, cmp.Or(line.Shown, m.shownAs(line.Formula)), book)
}

// lineOf shows a value, what stands below it and what it is measured against.
func (m *moment) lineOf(v figures.Value, line Line, shown ValueKind, book figures.Book) (LineShown, []string, error) {
	var out LineShown
	value, err := m.value(v, shown)
	if err != nil {
		return out, nil, err
	}
	out.Value, out.Missing = *value, v.Missing
	missing := v.Missing
	if strings.TrimSpace(line.Below) != "" {
		var lacks []string
		if out.Below, lacks, err = m.words(line.Below, book, false); err != nil {
			return out, nil, err
		}
		missing = union(missing, lacks)
	}
	if strings.TrimSpace(line.Target) == "" {
		return out, missing, nil
	}
	target, err := work(line.Target, book)
	if err != nil {
		return out, nil, err
	}
	if !figures.Fit(v.Unit, target.Unit) {
		return out, nil, &figures.Problem{Reason: figures.Mixed}
	}
	if target.Sign() != 0 {
		if target.Unit == figures.Typed {
			target = target.As(v.Unit)
		}
		if out.Target, err = m.value(target, shown); err != nil {
			return out, nil, err
		}
		out.Used, _ = v.UsedPercent(target)
	}
	return out, union(missing, target.Missing), nil
}

// compare adds what a figure was before.
func (m *moment) compare(out *LineShown, is, was figures.Value, shown ValueKind) error {
	change, err := is.Minus(was)
	if err != nil {
		return nil // Words and months have no difference.
	}
	if out.Before, err = m.value(was, shown); err != nil {
		return err
	}
	if out.Change, err = m.value(change, shown); err != nil {
		return err
	}
	// The difference of what is shown, so that the three of them add up.
	if out.Change.Kind == Amount {
		diff, err := money.Sub(out.Value.Money.Amount, out.Before.Money.Amount)
		if err != nil {
			return nil
		}
		out.Change.Money.Amount = diff
	} else {
		diff, err := money.Sub(out.Value.Hundredths, out.Before.Hundredths)
		if err != nil {
			return nil
		}
		out.Change.Hundredths = diff
	}
	return nil
}

// linkOf returns the page behind a figure.
func (m *moment) linkOf(source string, p lookback.Period) Link {
	about, ok := m.builtIn[strings.TrimSpace(source)]
	if !ok {
		return Link{}
	}
	switch about.Subject {
	case figures.OfAccounts, figures.OfDebts:
		return Link{Of: Accounts}
	case figures.OfBudgets:
		return Link{Of: Budgets}
	case figures.OfGoals:
		return Link{Of: Goals}
	case figures.OfPayments:
		return Link{Of: Bills}
	case figures.OfMoney:
		switch about.Name {
		case "net_worth", "assets", "liabilities", "networth_change", "networth_change_pct":
			return Link{Worth: true}
		}
		return Link{Reports: true, From: p.From, To: p.Until(m.today).To, MemberID: m.memberID}
	}
	if about.Name == "tasks" {
		return Link{Of: Tasks}
	}
	return Link{}
}

// showList shows a list of records.
func (m *moment) showList(out *Shown, list List, p lookback.Period) error {
	if list.Of == "" {
		return errWaiting
	}
	list = list.fitting()
	rows, missing, err := m.recordsOf(list.Of, list, p)
	if err != nil {
		return err
	}
	out.take(rows, missing, list)
	out.About, out.Link = m.about(list.AccountID, list.CategoryID, list.Tag, list.MemberID), m.listLink(list, p)
	return nil
}

// take shows the first rows in the order of a list and counts the others.
func (s *Shown) take(rows []record, missing []string, list List) {
	ordered(rows, list.Order)
	if list.Order == Largest {
		for _, row := range rows {
			if row.lacks != "" {
				missing = union(missing, []string{row.lacks})
			}
		}
	}
	most := list.Rows
	if most <= 0 {
		most = 5
	}
	for _, row := range rows[:min(most, len(rows))] {
		s.Rows = append(s.Rows, row.Row)
	}
	s.More, s.Missing, s.Empty = max(0, len(rows)-most), missing, len(rows) == 0 && len(missing) == 0
}

// listLink returns the page behind a list.
func (m *moment) listLink(list List, p lookback.Period) Link {
	out := Link{Of: list.Of, AccountID: list.AccountID, CategoryID: list.CategoryID, Tag: list.Tag, MemberID: cmp.Or(list.MemberID, m.memberID)}
	if list.Of == Transactions || list.Of == Categories {
		out.From, out.To = p.From, p.Until(m.today).To
	}
	if list.Of == Categories {
		out.Of, out.Reports = "", true
	}
	return out
}

// about names what a tile is limited to.
func (m *moment) about(accountID, categoryID, tag, memberID string) string {
	var out []string
	if accountID != "" {
		out = append(out, m.accounts()[accountID].Name)
	}
	if categoryID != "" {
		out = append(out, m.categoryName(categoryID))
	}
	if tag != "" {
		out = append(out, tag)
	}
	if at := slices.IndexFunc(m.records.Data.Members, func(one domain.Member) bool { return one.ID == memberID }); at >= 0 {
		out = append(out, m.records.Data.Members[at].Name)
	}
	return strings.Join(out, ", ")
}

func (m *moment) showNote(out *Shown, text string, p lookback.Period) error {
	if strings.TrimSpace(text) == "" {
		return errWaiting
	}
	book, err := m.figures(p)
	if err != nil {
		return err
	}
	out.Text, out.Missing, err = m.blocks(text, book)
	return err
}

// showFile shows a picture or the first rows of a file.
func (m *moment) showFile(out *Shown, d Draft) error {
	if d.File.ID == "" {
		return errWaiting
	}
	type parsedFile struct {
		file  FileShown
		empty bool
	}
	cloneParsed := func(in parsedFile) parsedFile {
		out := parsedFile{
			empty: in.empty,
			file: FileShown{
				ID: in.file.ID, Name: in.file.Name,
				Columns: slices.Clone(in.file.Columns), Count: in.file.Count,
				Numbers: slices.Clone(in.file.Numbers),
			},
		}
		if len(in.file.Cells) > 0 {
			out.file.Cells = make([][]string, len(in.file.Cells))
			for i, row := range in.file.Cells {
				out.file.Cells[i] = slices.Clone(row)
			}
		}
		return out
	}
	cached, err := kernel.Cached(m.r, "studio.file."+d.File.ID, string(d.Kind), []string{kernel.Artifacts.Table()}, cloneParsed, func() (parsedFile, error) {
		file, err := m.file(d.File.ID)
		if err != nil {
			return parsedFile{}, err
		}
		if (file.Kind == artifacts.KindImage) != (d.Kind == Picture) {
			return parsedFile{}, goneError{"file", d.File.ID}
		}
		res := parsedFile{file: FileShown{ID: file.ID, Name: file.Name}}
		if d.Kind == Picture {
			return res, nil
		}
		columns, rows, err := contents(file)
		if err != nil {
			return parsedFile{}, badStep("file", ProblemChoose)
		}
		res.file.Columns, res.file.Count = slices.Clone(columns), len(rows)
		limit := min(tableRows, len(rows))
		if limit > 0 {
			res.file.Cells = make([][]string, limit)
			for i := range limit {
				res.file.Cells[i] = slices.Clone(rows[i])
			}
		}
		res.file.Numbers = make([]bool, len(columns))
		for i := range columns {
			res.file.Numbers[i] = numeric(rows, i)
		}
		res.empty = len(rows) == 0
		return res, nil
	})
	if err != nil {
		return err
	}
	out.Link = Link{FileID: cached.file.ID}
	out.File = cached.file
	out.File.Describe = d.File.Describe
	out.Empty = cached.empty
	return nil
}

func (m *moment) file(id string) (domain.Artifact, error) {
	if m.files != nil {
		if file, ok := m.files[id]; ok {
			return file, nil
		}
	}
	file, ok, err := kernel.Get(m.r, kernel.Artifacts, id)
	if err == nil && !ok {
		err = goneError{"file", id}
	}
	if err == nil {
		if m.files == nil {
			m.files = map[string]domain.Artifact{}
		}
		m.files[id] = file
	}
	return file, err
}

// contents returns the columns and rows of a file.
func contents(file domain.Artifact) ([]string, [][]string, error) {
	if len(file.Columns) > 0 || len(file.Bytes) == 0 {
		return file.Columns, file.Rows, nil
	}
	return artifacts.ParseCSV(file.Bytes)
}

// numeric reports whether every cell of a column that is filled in is a number, and at least one is.
func numeric(rows [][]string, column int) bool {
	found := false
	for _, row := range rows {
		if column >= len(row) || strings.TrimSpace(row[column]) == "" {
			continue
		}
		if _, err := strconv.ParseFloat(strings.NewReplacer(",", "", "$", "", "€", "", "%", "").Replace(strings.TrimSpace(row[column])), 64); err != nil {
			return false
		}
		found = true
	}
	return found
}

// fitting leaves out the limits that do not fit the records.
func (l List) fitting() List {
	if l.Of != Transactions && l.Of != Bills {
		l.AccountID = ""
	}
	if l.Of != Transactions && l.Of != Budgets {
		l.CategoryID = ""
	}
	if l.Of != Transactions {
		l.Tag, l.Only = "", Both
	}
	return l
}

func lineFrom(l tiles.Line) Line {
	return Line{Formula: l.Formula, Shown: ValueKind(l.Shown), Below: l.Below, Target: l.Target, Compare: l.Compare}
}

func (l Line) stored() tiles.Line {
	return tiles.Line{Formula: l.Formula, Shown: string(l.Shown), Below: l.Below, Target: l.Target, Compare: l.Compare}
}

func listOf(l tiles.List) List {
	return List{Of: Listed(l.Of), AccountID: l.AccountID, CategoryID: l.CategoryID, MemberID: l.MemberID, Tag: l.Tag, Only: Side(l.Only), Order: Order(l.Order), Rows: l.Rows}
}

func (l List) stored() tiles.List {
	return tiles.List{Of: string(l.Of), AccountID: l.AccountID, CategoryID: l.CategoryID, MemberID: l.MemberID, Tag: l.Tag, Only: string(l.Only), Order: string(l.Order), Rows: l.Rows}
}

func chartOf(c tiles.Chart) ChartOf {
	return ChartOf{Over: ChartKind(c.Over), Formula: c.Formula, CategoryID: c.CategoryID, Tag: c.Tag, FieldKey: c.FieldKey, FieldValue: c.FieldValue, Months: c.Months}
}

func (c ChartOf) stored() tiles.Chart {
	return tiles.Chart{Over: string(c.Over), Formula: c.Formula, CategoryID: c.CategoryID, Tag: c.Tag, FieldKey: c.FieldKey, FieldValue: c.FieldValue, Months: c.Months}
}

// fromTile returns a stored tile as a form has it.
func fromTile(t tiles.Tile) Draft {
	d := Draft{ID: t.ID, Title: t.Title, Kind: Kind(t.Kind), Time: Time(t.Time), Width: Width(t.Width), Text: t.Text}
	for _, line := range t.Lines {
		d.Lines = append(d.Lines, lineFrom(line))
	}
	d.List, d.Chart = listOf(t.List), chartOf(t.Chart)
	d.File = File{ID: t.File.ID, Describe: t.File.Describe, Picture: t.Kind == tiles.Picture}
	for _, s := range t.Steps {
		d.Steps = append(d.Steps, Step{
			ID: s.ID, Name: s.Name, Kind: StepKind(s.Kind), From: s.From, Of: Listed(s.Of), Formula: s.Formula, Column: s.Column,
			Test: Test(s.Test), Value: s.Value, Sum: Sum(s.Sum), By: s.By, As: Kind(s.As), Press: Pressed(s.Press),
			List: listOf(s.List), Line: lineFrom(s.Line), Chart: chartOf(s.Chart),
		})
	}
	return d
}

// toTile returns what is stored of a draft: only the fields that its kind has. old are the steps of an
// earlier version, by their ids.
func (d Draft) toTile(old map[string]tiles.Step) tiles.Tile {
	t := tiles.Tile{ID: d.ID, Title: d.Title, Kind: tiles.Kind(d.Kind), Time: tiles.Time(d.Time), Width: int(d.Width)}
	switch d.Kind {
	case Figure:
		for _, line := range d.Lines {
			t.Lines = append(t.Lines, line.stored())
		}
	case Records:
		t.List = d.List.fitting().stored()
	case Chart:
		t.Chart = d.Chart.fitting().stored()
	case Note:
		t.Text = d.Text
	case Picture, Table:
		t.File = tiles.File{ID: d.File.ID, Describe: d.File.Describe}
	case Steps:
		for _, s := range d.Steps {
			t.Steps = append(t.Steps, s.stored(old[s.ID]))
		}
	}
	return t
}

// stored returns what is stored of a step: only the fields its kind has. old is the step of an earlier
// version with its id.
func (s Step) stored(old tiles.Step) tiles.Step {
	out := tiles.Step{ID: s.ID, Name: s.Name, Kind: string(s.Kind), From: s.From}
	switch s.Kind {
	case Former:
		old.ID, old.From = s.ID, s.From
		return old
	case Take:
		switch {
		case s.Of != "":
			limits := s.List
			limits.Of = s.Of
			limits = limits.fitting()
			limits.Of, limits.Order, limits.Rows = "", "", 0
			out.Of, out.List = string(s.Of), limits.stored()
		case strings.TrimSpace(s.Formula) != "":
			out.Formula = s.Formula
		default:
			out.Chart = s.Chart.fitting().stored()
		}
	case Keep:
		out.Column, out.Test, out.Value = s.Column, string(s.Test), s.Value
	case AddUp:
		out.Column, out.Sum, out.By = s.Column, string(s.Sum), s.By
	case Work, Choose:
		out.Formula = s.Formula
	case Show:
		out.As, out.Value = tiles.Kind(s.As), s.Value
		switch s.As {
		case Records:
			out.List = tiles.List{Order: string(s.List.Order), Rows: s.List.Rows}
		case Figure:
			line := s.Line
			line.Formula = ""
			out.Line = line.stored()
		}
	case Button:
		out.Press, out.Value = string(s.Press), s.Value
	}
	return out
}
