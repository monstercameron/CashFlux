// SPDX-License-Identifier: MIT

package tiles

import (
	"cmp"
	"encoding/json"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/cardgraph"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/widgetcfg"
	"github.com/monstercameron/CashFlux/internal/widgetdata"
	"github.com/monstercameron/CashFlux/internal/widgetspec"
)

// Names finds the records that earlier versions named by what they are called.
type Names struct {
	Categories []domain.Category
	Artifacts  []domain.Artifact
	Accounts   []domain.Account
	// Debts is true when the household has an account that owes. Accounts were ordered with the sign of
	// what they hold, and are now ordered without it.
	Debts bool
}

// category returns the id of a category given by its id or its name. Without one it is what was
// given, so that the tile says its category is gone instead of counting everything.
func (n Names) category(idOrName string) string {
	for _, c := range n.Categories {
		if c.ID == idOrName {
			return c.ID
		}
	}
	for _, c := range n.Categories {
		if strings.EqualFold(c.Name, idOrName) {
			return c.ID
		}
	}
	return idOrName
}

func (n Names) income(categoryID string) bool {
	return slices.ContainsFunc(n.Categories, func(c domain.Category) bool { return c.ID == categoryID && c.Kind == domain.KindIncome })
}

// FromSpec turns a tile of the designer into a tile. It is false for one that shows nothing.
func FromSpec(id, title string, spec domain.WidgetSpec, columns int, names Names) (Tile, bool) {
	t := Tile{ID: id, Title: cmp.Or(title, spec.Title), Time: oldTime(spec.Settings)}
	switch {
	case spec.Kind == domain.KindBuilder:
		var graph cardgraph.Graph
		if json.Unmarshal(spec.Graph, &graph) != nil {
			return Tile{}, false
		}
		t = FromCard(id, t.Title, graph)
	case len(spec.Content.Blocks) > 0:
		t.fromBlocks(spec)
	case spec.Kind == domain.KindKPI && spec.Scalar != nil:
		t.Kind = Figure
		t.Lines = []Line{{Formula: spec.Scalar.Expr, Shown: shownAs(spec.Scalar.Format), Below: oldText(spec.Scalar.Sub)}}
	case spec.Kind == domain.KindChart && spec.Pipeline != nil && spec.Pipeline.Source.Collection == "spending-breakdown":
		t.Kind, t.Chart = Charted, Chart{Over: OverShares, Months: 6}
	case spec.Pipeline != nil:
		t.fromPipeline(*spec.Pipeline, names)
	case spec.Kind == domain.KindText:
		t.Kind, t.Text = Note, oldText(spec.Settings["text"])
	case spec.Kind == domain.KindImage:
		t.Kind, t.File = Picture, File{ID: spec.Settings["artifactId"]}
	default:
		return Tile{}, false
	}
	if t.Kind == Records {
		t.List.AccountID = spec.Settings[widgetdata.AccountScopeKey]
	}
	t.anyDay()
	if t.Title == "" && len(t.Lines) > 0 {
		t.Title = t.Lines[0].Formula
	}
	t.Width = t.fit(columns)
	return t, true
}

// oldTime is the time a tile was set to, whatever the page shows.
func oldTime(settings widgetcfg.Config) Time {
	switch settings[widgetdata.PeriodOverrideKey] {
	case widgetdata.PeriodThisMonth:
		return ThisMonth
	case widgetdata.PeriodLastMonth:
		return LastMonth
	case widgetdata.PeriodThisYear:
		return ThisYear
	}
	return OnPage
}

// anyDay lets a tile that lists transactions show those of any day, as it did in earlier versions
// unless it was set to a time. One that also shows a figure keeps the time of the page: over all days
// the figure would be another one.
func (t *Tile) anyDay() {
	listed := t.Kind == Records && t.List.Of == Transactions
	if t.Kind == Stepped {
		listed = slices.ContainsFunc(t.Steps, func(s Step) bool { return s.Kind == Take && s.Of == Transactions }) &&
			!slices.ContainsFunc(t.Steps, func(s Step) bool { return s.Kind == Take && s.Formula != "" })
	}
	if listed && t.Time == OnPage {
		t.Time = AnyTime
	}
}

// fit returns the width that a number of columns stands for and that suits the tile.
func (t Tile) fit(columns int) int {
	widths := t.Widths()
	for _, width := range slices.Backward(widths) {
		if columns >= width {
			return width
		}
	}
	return widths[0]
}

func shownAs(format string) string {
	if format == widgetspec.FormatPercent {
		return AsPercent
	}
	return AsNumber
}

// oldText takes the formats out of the formulas in a text: "{{ accounts | number }}". A value now
// knows itself how it is shown.
func oldText(text string) string {
	pieces := Pieces(text)
	for i, piece := range pieces {
		if formula, _, found := cutLast(piece.Text, "|"); piece.Formula && found {
			pieces[i].Text = strings.TrimSpace(formula)
		}
	}
	return JoinPieces(pieces)
}

func cutLast(s, sep string) (before, after string, found bool) {
	if i := strings.LastIndex(s, sep); i >= 0 {
		return s[:i], s[i+len(sep):], true
	}
	return s, "", false
}

// fromBlocks takes over a tile that was put together from texts and figures. With one to four
// figures it is a tile of figures with the texts between them, otherwise a note.
func (t *Tile) fromBlocks(spec domain.WidgetSpec) {
	var above, paragraphs []string
	for _, block := range spec.Content.Blocks {
		switch block.Kind {
		case domain.BlockText:
			text := oldText(block.Text)
			paragraphs = append(paragraphs, text)
			if n := len(t.Lines); n > 0 && t.Lines[n-1].Below == "" {
				t.Lines[n-1].Below = text
			} else {
				above = append(above, text)
			}
		case domain.BlockFigure:
			formula, format, _ := cutLast(block.Bind, "|")
			if formula = strings.TrimSpace(formula); formula == "" {
				continue
			}
			t.Lines = append(t.Lines, Line{Formula: formula, Shown: shownAs(strings.TrimSpace(format))})
			paragraphs = append(paragraphs, "{{"+formula+"}}")
		}
	}
	if n := len(t.Lines); n >= 1 && n <= 4 && len(above) == 0 {
		t.Kind = Figure
		return
	}
	t.Kind, t.Lines, t.Text = Note, nil, strings.Join(paragraphs, "\n\n")
}

// fromPipeline takes over a list, a table or a chart.
func (t *Tile) fromPipeline(p domain.Pipeline, names Names) {
	if p.Source.Kind == domain.SourceSeries {
		t.Kind = Charted
		t.seriesChart(p.Source.Series, names)
		return
	}
	of, known := map[string]string{
		"transactions": Transactions, "transactions-full": Transactions, "accounts": Accounts, "budgets": Budgets,
		"bills": Bills, "spending-breakdown": Categories, "goals": Goals, "tasks": Tasks,
	}[p.Source.Collection]
	if !known {
		of = Transactions
		t.doubt(DoubtRecords, p.Source.Collection)
	}
	t.Kind, t.List = Records, List{Of: of, Rows: 5}
	for _, transform := range p.Transform {
		switch transform.Kind {
		case domain.TransformLimit:
			t.List.Rows = rows(transform.N)
		case domain.TransformSort:
			order, same := oldOrder(of, transform.Arg, names.Debts)
			if t.List.Order = order; !same {
				t.doubt(DoubtOrder, transform.Arg)
			}
		case domain.TransformFilter:
			if step, ok := oldFilter(transform.Arg); ok {
				t.Steps = append(t.Steps, step)
			} else {
				t.doubt(DoubtCondition, transform.Arg)
			}
		}
	}
	if len(t.Steps) == 0 {
		return
	}
	// A list has no such condition, so it is worked out in steps.
	t.inSteps()
}

// inSteps turns a list with conditions, which are in Steps, into steps: take, keep and show.
func (t *Tile) inSteps() {
	steps := append([]Step{{ID: "s0", Kind: Take, Of: t.List.Of}}, t.Steps...)
	t.Steps = append(steps, Step{ID: "s", Kind: Show, As: Records, List: List{Order: t.List.Order, Rows: t.List.Rows}})
	t.Kind, t.List = Stepped, List{}
}

// oneAccount notes that a tile was about one account when it cannot be so any more. Before, one that
// was deleted did not count.
func (t *Tile) oneAccount(names Names) {
	id := strings.TrimSpace(t.List.AccountID)
	t.List.AccountID = ""
	for _, account := range names.Accounts {
		if account.ID == id {
			t.doubt(DoubtAccount, account.Name)
		}
	}
}

// rows is how many rows a list had. The form offers fewer choices than there were, but a list keeps its
// own.
func rows(n int) int {
	if n <= 0 {
		return 5
	}
	return n
}

// oldOrder returns today's order for a column, which came with a minus for the greatest first, and
// whether it is the same one. debts is true when an account owes.
func oldOrder(of, arg string, debts bool) (order string, same bool) {
	column, down := strings.CutPrefix(arg, "-")
	switch column {
	case "":
		return "", true
	case "amount", "balance":
		return "largest", down && of != Transactions && (of != Accounts || !debts)
	case "percent":
		// The most used first is how budgets and categories stand by themselves.
		return "", down && (of == Budgets || of == Categories)
	case "name", "desc", "payee":
		if of != Transactions {
			return "name", !down
		}
	case "date":
		if of == Transactions && !down {
			return "oldest", true
		}
		return "", of == Transactions
	case "due":
		return "", of == Bills && !down
	}
	return "", false
}

// oldFilter turns a condition like "category=Food" into a step. "atrisk" kept the budgets near or
// over their limit, which begins at 80 percent.
func oldFilter(arg string) (Step, bool) {
	if arg == "atrisk" {
		return Step{ID: "k", Kind: Keep, Column: "used", Test: "more", Value: "79"}, true
	}
	test, sep := "is", "="
	if strings.Contains(arg, "!=") {
		test, sep = "isNot", "!="
	}
	column, value, ok := strings.Cut(arg, sep)
	column = OldColumn(strings.TrimSpace(column))
	return Step{ID: "k", Kind: Keep, Column: column, Test: test, Value: oldValue(column, strings.TrimSpace(value))}, ok
}

// oldValue is today's word for what a column was compared with.
func oldValue(column, value string) string {
	if column == "kind" && strings.EqualFold(strings.TrimSpace(value), "expense") {
		return "spending"
	}
	return value
}

// OldColumn returns today's name of a column that a card of an earlier version names.
func OldColumn(name string) string {
	switch name {
	case "desc", "title", "payee":
		return "name"
	case "date", "due":
		return "day"
	case "spent", "balance", "value", "saved":
		return "amount"
	case "target":
		return "limit"
	case "percent":
		return "used"
	case "type":
		return "kind"
	}
	return name
}

// seriesChart takes over what a chart is about. A number of months it did not say is the one its kind had.
func (t *Tile) seriesChart(s domain.SeriesSpec, names Names) {
	c := Chart{Months: s.Months}
	if c.Months <= 0 {
		c.Months = map[string]int{"formula": 12, "flow": 12, "cashflow": 4}[s.Metric]
	}
	if c.Months <= 0 {
		c.Months = 6
	}
	switch s.Metric {
	case "cashflow":
		c.Over = OverFlow
	case "formula":
		c.Over, c.Formula = OverFigure, s.Expr
	case "flow":
		// The old chart added up what came in and what went out, or showed the size of that sum for
		// costs. A category says itself which of the two it is about.
		c.Over = OverLeft
		if s.Abs {
			c.Over = OverSpending
		}
		kind, arg, _ := strings.Cut(strings.TrimSpace(s.Filter), ":")
		arg = strings.TrimSpace(arg)
		switch strings.ToLower(kind) {
		case "tag":
			c.Tag = arg
		case "cat":
			c.CategoryID, c.Over = names.category(arg), OverSpending
			if names.income(c.CategoryID) {
				c.Over = OverIncome
			}
		case "cf":
			key, value, found := strings.Cut(arg, "=")
			if c.FieldKey, c.FieldValue = strings.TrimSpace(key), strings.TrimSpace(value); !found {
				t.doubt(DoubtCondition, s.Filter)
			}
		default:
			t.doubt(DoubtCondition, s.Filter)
		}
	case "", "networth":
		c.Over = OverWorth
	default:
		c.Over = OverWorth
		t.doubt(DoubtChart, s.Metric)
	}
	t.Chart = c
}

// FromWidget turns a widget of a custom page into a tile.
func FromWidget(id string, w domain.PageWidget, columns int, names Names) (Tile, bool) {
	if w.Spec != nil {
		return FromSpec(id, w.Title, *w.Spec, columns, names)
	}
	t := Tile{ID: id, Title: w.Title, Time: oldTime(w.Config)}
	switch w.Type {
	case widgetspec.TypeComponent:
		part, ok := fromPart(id, w, names)
		if ok {
			part.Width = part.fit(columns)
			part.anyDay()
		}
		return part, ok
	case widgetspec.TypeKPI:
		t.Kind = Figure
		t.Lines = []Line{{Formula: w.Binding.Expr, Shown: shownAs(w.Config["format"])}}
	case widgetspec.TypeList:
		t.Kind = Records
		t.List = List{Of: w.Binding.Source, Rows: 5, AccountID: w.Config[widgetdata.AccountScopeKey]}
		if tag, ok := strings.CutPrefix(strings.TrimSpace(w.Binding.Filter), "tag:"); ok {
			t.List.Tag = strings.TrimSpace(tag)
		}
		if t.List.Of == Accounts {
			t.oneAccount(names)
		}
	case widgetspec.TypeChart:
		t.Kind, t.Chart = Charted, Chart{Over: OverWorth, Months: 6}
	case widgetspec.TypeText:
		t.Kind, t.Text = Note, w.Config["text"]
	case widgetspec.TypeImage, widgetspec.TypeTable:
		t.Kind, t.File = Picture, File{ID: w.Binding.ArtifactID}
		if w.Type == widgetspec.TypeTable {
			t.Kind = Table
		}
		for _, artifact := range names.Artifacts {
			if artifact.ID == t.File.ID && w.Type == widgetspec.TypeImage {
				t.File.Describe = artifact.Name
			}
		}
	default:
		return Tile{}, false
	}
	t.anyDay()
	t.Title = cmp.Or(t.Title, firstWords(t))
	t.Width = t.fit(columns)
	return t, true
}

// firstWords is a title for a widget without one.
func firstWords(t Tile) string {
	switch t.Kind {
	case Figure:
		return t.Lines[0].Formula
	case Note:
		line, _, _ := strings.Cut(strings.TrimLeft(t.Text, "# \n"), "\n")
		if letters := []rune(line); len(letters) > 60 {
			return string(letters[:60])
		}
		return line
	}
	return t.File.Describe
}
