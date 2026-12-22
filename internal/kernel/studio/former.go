// SPDX-License-Identifier: MIT

package studio

import (
	"cmp"
	"strings"

	"github.com/monstercameron/CashFlux/internal/cardgraph"
	"github.com/monstercameron/CashFlux/internal/figures"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/tiles"
)

// earlier works out a step of an earlier version that can no longer be added. One that only changed
// colours gives what it takes.
func (r *run) earlier(i int) (result, error) {
	old := r.old[r.steps[i].ID].Old
	if old == nil {
		return result{}, badStep("kind", ProblemSteps)
	}
	switch old.Kind {
	case cardgraph.KindLiteralText:
		v := figures.Text(old.Props["value"])
		return result{value: &v}, nil
	case cardgraph.KindLiteralColor:
		return result{}, nil
	case cardgraph.KindStyleAccent, cardgraph.KindStyleTone:
		return r.source(i, 0)
	case cardgraph.KindVizStat:
		return r.stat(i, *old)
	case cardgraph.KindFilter:
		in, err := r.rows(i)
		if err != nil || strings.TrimSpace(old.Props["col"]) == "" {
			return in, err
		}
		test, ok := map[string]Test{">=": atLeast, "<=": atMost}[old.Props["op"]]
		if !ok {
			test = Is
		}
		return r.m.keep(in, tiles.OldColumn(strings.TrimSpace(old.Props["col"])), test, old.Props["value"])
	case cardgraph.KindRule:
		in, err := r.rows(i)
		if err != nil {
			return result{}, err
		}
		return r.m.rule(in, *old)
	}
	return result{}, badStep("kind", ProblemSteps)
}

// rule keeps the rows that hold one of some words and whose amount lies between two others.
func (m *moment) rule(in result, old tiles.Old) (result, error) {
	if column := tiles.OldColumn(strings.TrimSpace(old.Props["textcol"])); column != "" {
		var wanted []string
		for word := range strings.SplitSeq(old.Props["any"], ",") {
			if word = strings.ToLower(strings.TrimSpace(word)); word != "" {
				wanted = append(wanted, word)
			}
		}
		if len(wanted) > 0 {
			if _, err := in.column("column", column); err != nil {
				return result{}, err
			}
			rows := in.rows
			in.rows = nil
			for _, row := range rows {
				text := strings.ToLower(m.cell(row, column).words)
				for _, word := range wanted {
					if strings.Contains(text, word) {
						in.rows = append(in.rows, row)
						break
					}
				}
			}
		}
	}
	column := cmp.Or(tiles.OldColumn(strings.TrimSpace(old.Props["amountcol"])), "amount")
	for _, limit := range []struct {
		value string
		test  Test
	}{{old.Props["min"], atLeast}, {old.Props["max"], atMost}} {
		// Zero and what is no number never limited anything.
		if v, err := typedNumber(limit.value); err != nil || v.Sign() <= 0 {
			continue
		}
		var err error
		if in, err = m.keep(in, column, limit.test, limit.value); err != nil {
			return result{}, err
		}
	}
	return in, nil
}

// stat shows a figure and how it differs from another one.
func (r *run) stat(i int, old tiles.Old) (result, error) {
	in, err := r.source(i, 0)
	if err != nil {
		return result{}, err
	}
	if in.value == nil {
		return result{}, badStep("from", ProblemSteps)
	}
	shown := Number
	if old.Props["format"] == tiles.AsPercent {
		shown = Percent
	}
	line, missing, err := r.m.lineOf(*in.value, Line{}, shown, r.book)
	if err != nil {
		return result{}, err
	}
	if was, err := r.source(i, 1); err == nil && was.value != nil {
		if err := r.m.compare(&line, *in.value, *was.value, shown); err != nil {
			return result{}, err
		}
		missing = union(missing, was.value.Missing)
	}
	return result{drawn: &Shown{
		Kind: Figure, Title: strings.TrimSpace(old.Props["title"]), Today: r.m.today, Link: in.link, About: in.about,
		Lines: []LineShown{line}, Missing: missing,
	}}, nil
}

// steps returns a tile made of steps that shows the same figures.
func (d Draft) steps() (Draft, error) {
	out := d
	out.Kind, out.Steps = Steps, nil
	switch d.Kind {
	case Steps:
		return d, nil
	case Records:
		list := d.List
		out.Steps = []Step{{ID: "s1", Kind: Take, Of: list.Of, List: list.fitting()}, {ID: "s2", Kind: Show, As: Records, List: List{Order: list.Order, Rows: list.Rows}}}
	case Chart:
		out.Steps = []Step{{ID: "s1", Kind: Take, Chart: d.Chart.fitting()}, {ID: "s2", Kind: Show, As: Chart}}
	case Figure:
		var shown []string
		for n, line := range d.Lines {
			id := string(rune('1' + n))
			take := Step{ID: "s" + id, Kind: Work, Formula: line.Formula}
			if figures.IsName(line.Formula) {
				take.Kind = Take
			}
			line.Formula = ""
			out.Steps = append(out.Steps, take, Step{ID: "v" + id, Kind: Show, As: Figure, From: []string{take.ID}, Line: line})
			shown = append(shown, "v"+id)
		}
		if len(shown) > 1 {
			out.Steps = append(out.Steps, Step{ID: "j", Kind: Join, From: shown})
		}
	default:
		var problems kernel.Problems
		problems.Add("kind", ProblemSteps)
		return Draft{}, problems.Err()
	}
	out.Lines, out.List, out.Chart, out.Text, out.File = nil, List{}, ChartOf{}, "", File{}
	return out, nil
}
