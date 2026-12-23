// SPDX-License-Identifier: MIT

package studio

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/studio"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// Example answers with made-up records, so that the page can be built and looked at before the
// kernel has the area. Only the preview shows it, and it goes away with the first real answer.
func Example() studio.API { return &example{tiles: exampleTiles(), figures: exampleFigures()} }

// example keeps what is made in memory. It knows just enough to show every state of the page: it
// works out "a - b" from two figures, and what a list or a chart shows does not follow its settings.
type example struct {
	lock    sync.Mutex
	tiles   []studio.Edit
	figures []exampleFigure
	// commits is what the kernel raises after a command. A command cannot find it, a read can.
	commits *rx.Signal[uint64]
}

type exampleFigure struct {
	studio.FigureRow
	subject studio.Subject
	formula string
	stamp   int
}

var exampleToday = time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC)

func dollars(cents int64) *studio.Value {
	return &studio.Value{Kind: studio.Amount, Money: money.New(cents, "USD")}
}

// change runs a command and makes the page read again, which a commit does on real records. The
// receipt is empty, because nothing here can be undone. The lock is free before anyone reads.
func (e *example) change(command func() error) (kernel.Receipt, error) {
	e.lock.Lock()
	err := command()
	e.lock.Unlock()
	if err == nil {
		e.commits.Update(func(n uint64) uint64 { return n + 1 })
	}
	return kernel.Receipt{}, err
}

func refused(field, code string, args ...any) error {
	return &kernel.InvalidError{Problems: []kernel.Problem{{Field: field, Code: code, Args: args}}}
}

func (e *example) Page(ctx context.Context) (studio.Page, error) {
	e.lock.Lock()
	defer e.lock.Unlock()
	e.commits = design.Use(ctx).Commits
	out := studio.Page{CanEdit: true}
	for _, tile := range e.tiles {
		shown := e.show(tile.Draft)
		row := studio.TileRow{ID: tile.ID, Title: tile.Title, Kind: tile.Kind, Width: tile.Width, Trouble: shown.Trouble}
		for _, place := range examplePlaces {
			if slices.Contains(tile.Places, place.ID) {
				row.Places = append(row.Places, place)
			}
		}
		if len(shown.Lines) > 0 {
			row.Value, row.Missing = &shown.Lines[0].Value, shown.Lines[0].Missing
		}
		if len(shown.Missing) > 0 {
			row.Trouble = &studio.Trouble{Kind: studio.NoRate, ID: tile.ID, Title: tile.Title, Currencies: shown.Missing}
		}
		if row.Trouble != nil {
			out.Troubles = append(out.Troubles, *row.Trouble)
		}
		if len(row.Places) > 0 {
			out.Used++
		}
		out.Tiles = append(out.Tiles, row)
	}
	slices.SortFunc(out.Tiles, func(a, b studio.TileRow) int { return strings.Compare(a.Title, b.Title) })
	for _, figure := range e.figures {
		if figure.Own {
			out.OwnFigures++
		}
	}
	return out, nil
}

func (e *example) Ready(context.Context) ([]studio.Ready, error) {
	e.lock.Lock()
	defer e.lock.Unlock()
	out := slices.Clone(exampleReady)
	for i := range out {
		out[i].Shown = e.show(startWith(studio.Seed{From: out[i].ID}))
	}
	return out, nil
}

func (e *example) Form(_ context.Context, seed studio.Seed) (studio.Form, error) {
	e.lock.Lock()
	defer e.lock.Unlock()
	form := exampleForm()
	for _, figure := range e.figures {
		form.Figures = append(form.Figures, studio.Choice{ID: figure.Name, Label: figure.Title})
	}
	if at := e.tile(seed.TileID + seed.From); at >= 0 {
		form.Draft, form.Stamp = e.tiles[at].Draft, e.tiles[at].Stamp
		if seed.TileID == "" {
			form.Draft.ID, form.Draft.Places, form.Stamp = kernel.NewID(), nil, ""
		}
		return form, nil
	}
	if seed.TileID != "" {
		return studio.Form{}, kernel.ErrNotFound
	}
	form.Draft = startWith(seed)
	if seed.PlaceID != "" {
		form.Draft.Places = []string{seed.PlaceID}
	}
	return form, nil
}

func startWith(seed studio.Seed) studio.Draft {
	out := studio.Draft{
		ID: kernel.NewID(), Kind: studio.Kind(seed.From), Time: studio.OnPage, Width: studio.Half,
		List: studio.List{Of: studio.Transactions, Rows: 5}, Chart: studio.ChartOf{Over: studio.Spending, Months: 6},
	}
	figure := func(formula, below string) {
		out.Kind, out.Width, out.Lines = studio.Figure, studio.Small, []studio.Line{{Formula: formula, Below: below, Shown: studio.Percent}}
	}
	switch seed.From {
	case "", string(studio.Figure):
		figure(seed.Figure, "")
	case "daily":
		figure("safe_to_spend / days_left", "a day until the end of the month")
	case "kept", "share", "debt":
		figure("savings_rate", "of {{income}}")
	case "flow":
		out.Kind, out.Chart.Over = studio.Chart, studio.Flow
	case "months", "category":
		out.Kind = studio.Chart
	case "largest":
		out.Kind, out.List.Order, out.List.Only = studio.Records, studio.Largest, studio.Spent
	}
	return out
}

func (e *example) tile(id string) int {
	return slices.IndexFunc(e.tiles, func(t studio.Edit) bool { return t.ID == id })
}

func (e *example) Tile(ctx context.Context, tileID string, _ studio.View) (studio.Shown, error) {
	e.lock.Lock()
	defer e.lock.Unlock()
	e.commits = design.Use(ctx).Commits
	at := e.tile(tileID)
	if at < 0 {
		return studio.Shown{}, kernel.ErrNotFound
	}
	return e.show(e.tiles[at].Draft), nil
}

func (e *example) Preview(_ context.Context, draft studio.Draft, _ studio.View) (studio.Shown, error) {
	e.lock.Lock()
	defer e.lock.Unlock()
	return e.show(draft), nil
}

func (e *example) ToSteps(context.Context, studio.Draft) (studio.Draft, error) {
	return studio.Draft{}, refused("", studio.ProblemSteps)
}

func (e *example) AddTile(_ context.Context, draft studio.Draft) (kernel.Receipt, error) {
	return e.change(func() error {
		if strings.TrimSpace(draft.Title) == "" {
			return refused("title", studio.ProblemTitle)
		}
		e.tiles = append(slices.Clone(e.tiles), studio.Edit{Draft: draft, Stamp: "1"})
		return nil
	})
}

func (e *example) EditTile(_ context.Context, edit studio.Edit) (kernel.Receipt, error) {
	return e.change(func() error {
		at := e.tile(edit.ID)
		switch {
		case at < 0:
			return kernel.ErrNotFound
		case strings.TrimSpace(edit.Title) == "":
			return refused("title", studio.ProblemTitle)
		case e.tiles[at].Stamp != edit.Stamp:
			return kernel.ErrConflict
		}
		edit.Stamp += "+"
		e.tiles = slices.Clone(e.tiles)
		e.tiles[at] = edit
		return nil
	})
}

func (e *example) RemoveTile(_ context.Context, id string) (kernel.Receipt, error) {
	return e.change(func() error {
		e.tiles = slices.DeleteFunc(slices.Clone(e.tiles), func(t studio.Edit) bool { return t.ID == id })
		return nil
	})
}

func (e *example) Press(_ context.Context, _, _, _ string) (kernel.Receipt, error) {
	return e.change(func() error { return nil })
}

func (e *example) Figures(_ context.Context, search string) (studio.Figures, error) {
	e.lock.Lock()
	defer e.lock.Unlock()
	out := studio.Figures{CanEdit: true}
	for _, figure := range e.figures {
		if figure.Own {
			out.Own++
		}
		if !strings.Contains(strings.ToLower(figure.Title.Text+" "+figure.Name+" "+figure.About.Text), strings.ToLower(search)) {
			continue
		}
		at := slices.IndexFunc(out.Groups, func(g studio.FigureGroup) bool { return g.Subject == figure.subject })
		if at < 0 {
			at, out.Groups = len(out.Groups), append(out.Groups, studio.FigureGroup{Subject: figure.subject})
		}
		out.Groups[at].Figures = append(out.Groups[at].Figures, figure.FigureRow)
	}
	return out, nil
}

func (e *example) figure(name string) int {
	return slices.IndexFunc(e.figures, func(f exampleFigure) bool { return f.Name == name })
}

func (e *example) Figure(ctx context.Context, name string) (studio.FigureDetails, error) {
	e.lock.Lock()
	defer e.lock.Unlock()
	at := e.figure(name)
	if at < 0 {
		return studio.FigureDetails{}, kernel.ErrNotFound
	}
	figure := e.figures[at]
	out := studio.FigureDetails{FigureRow: figure.FigureRow, CanEdit: true, Formula: figure.formula, Shown: studio.Number, Stamp: kernel.Stamp(strconv.Itoa(figure.stamp))}
	if figure.Value != nil && figure.Value.Kind == studio.Percent {
		out.Shown = studio.Percent
	}
	if figure.formula != "" {
		out.Parts = e.check(figure.formula).Parts
	}
	for _, tile := range e.tiles {
		if slices.ContainsFunc(tile.Lines, func(l studio.Line) bool { return strings.Contains(l.Formula, name) }) {
			out.Used = append(out.Used, studio.Use{Kind: studio.InTile, ID: tile.ID, Title: tile.Title})
		}
	}
	return out, nil
}

func (e *example) Check(_ context.Context, formula string) (studio.Checked, error) {
	e.lock.Lock()
	defer e.lock.Unlock()
	return e.check(formula), nil
}

func (e *example) AddFigure(_ context.Context, draft studio.FigureDraft) (kernel.Receipt, error) {
	if draft.Name == "" {
		draft.Name = strings.ReplaceAll(strings.ToLower(strings.TrimSpace(draft.Title)), " ", "_")
	}
	return e.change(func() error {
		if e.figure(draft.Name) >= 0 {
			return refused("title", studio.ProblemNameTaken)
		}
		added := exampleFigure{FigureRow: studio.FigureRow{Name: draft.Name, Own: true}, subject: studio.Yours}
		e.figures = append([]exampleFigure{e.define(added, draft)}, e.figures...)
		return nil
	})
}

func (e *example) EditFigure(_ context.Context, edit studio.FigureEdit) (kernel.Receipt, error) {
	return e.change(func() error {
		at := e.figure(edit.Name)
		switch {
		case at < 0:
			return kernel.ErrNotFound
		case edit.Stamp != kernel.Stamp(strconv.Itoa(e.figures[at].stamp)):
			return kernel.ErrConflict
		}
		e.figures = slices.Clone(e.figures)
		e.figures[at] = e.define(e.figures[at], edit.FigureDraft)
		return nil
	})
}

func (e *example) define(figure exampleFigure, draft studio.FigureDraft) exampleFigure {
	now := e.check(draft.Formula)
	figure.Title, figure.About = studio.Label{Text: draft.Title}, studio.Label{Text: draft.About}
	figure.formula, figure.Value, figure.Problem = draft.Formula, now.Value, now.Problem
	figure.stamp++
	return figure
}

func (e *example) RemoveFigure(ctx context.Context, name string) (kernel.Receipt, error) {
	details, err := e.Figure(ctx, name)
	if err != nil {
		return kernel.Receipt{}, err
	}
	return e.change(func() error {
		if len(details.Used) > 0 {
			return refused("", studio.ProblemUsed, len(details.Used))
		}
		e.figures = slices.DeleteFunc(slices.Clone(e.figures), func(f exampleFigure) bool { return f.Name == name })
		return nil
	})
}
