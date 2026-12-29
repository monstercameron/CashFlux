// SPDX-License-Identifier: MIT

package studio

import (
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

type pageWithShownResult struct {
	page  Page
	shown map[string]Shown
}

// pageWithShownDeps lists every storage table that made.Read, kernelread.RecordsWithOwn,
// ReadDebts (including lazy History reads in TakenBack), moment.uses, and moment.file can read.
var pageWithShownDeps = []string{
	kernel.SettingsTable,
	kernel.SettingValues.Table(),
	kernel.Values.Table(),
	kernel.Accounts.Table(),
	kernel.BalanceSnapshots.Table(),
	kernel.Transactions.Table(),
	kernel.TxnLinks.Table(),
	kernel.Recurring.Table(),
	kernel.Cancellations.Table(),
	kernel.Members.Table(),
	kernel.Budgets.Table(),
	kernel.Goals.Table(),
	kernel.Earmarks.Table(),
	kernel.Tasks.Table(),
	kernel.Categories.Table(),
	kernel.PayeeAliases.Table(),
	kernel.CustomFields.Table(),
	kernel.Molecules.Table(),
	kernel.Formulas.Table(),
	kernel.Plans.Table(),
	kernel.AccountGroups.Table(),
	kernel.Events.Table(),
	kernel.Placements.Table(),
	kernel.CustomPages.Table(),
	kernel.Artifacts.Table(),
	kernel.Workflows.Table(),
	kernel.WorkflowRuns.Table(), // which of their transfers have happened
	kernel.History.Table(),
}

// cachedPageWithShown returns Page and Shown for every saved and unread tile from the kernel's
// shared derived cache. On a cache miss it also returns the loaded moment so OpenWall can run
// m.wall(q) without calling made.Read a second time. CanEdit is always applied by the caller.
func cachedPageWithShown(r kernel.Reader, now time.Time) (pageWithShownResult, *moment, error) {
	var built *moment
	res, err := kernel.Cached(r, "studio.pageWithShown", dateutil.DayZoneKey(now), pageWithShownDeps, clonePageWithShown, func() (pageWithShownResult, error) {
		m, err := read(r, now, "")
		if err != nil {
			return pageWithShownResult{}, err
		}
		built = m
		page, shown, err := m.pageWithShown()
		if err != nil {
			return pageWithShownResult{}, err
		}
		return pageWithShownResult{page: page, shown: shown}, nil
	})
	return res, built, err
}

// cachedReady returns the ready starter tiles from the kernel's derived cache so opening a Studio
// wall that already has tiles does not compute them before somebody scrolls to the starter panel.
func cachedReady(r kernel.Reader, now time.Time) ([]Ready, error) {
	return kernel.Cached(r, "studio.ready", dateutil.DayZoneKey(now), pageWithShownDeps, cloneReadyList, func() ([]Ready, error) {
		m, err := read(r, now, "")
		if err != nil {
			return nil, err
		}
		return m.ready()
	})
}

func cloneReadyList(in []Ready) []Ready {
	if in == nil {
		return nil
	}
	out := make([]Ready, len(in))
	for i, one := range in {
		one.Value, one.Missing, one.Shown = clonePtr(one.Value), slices.Clone(one.Missing), cloneShown(one.Shown)
		out[i] = one
	}
	return out
}

func clonePtr[T any](p *T) *T {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func cloneProblem(p *kernel.Problem) *kernel.Problem {
	if p == nil {
		return nil
	}
	out := *p
	out.Args = slices.Clone(p.Args)
	return &out
}

func cloneTrouble(t *Trouble) *Trouble {
	if t == nil {
		return nil
	}
	out := *t
	out.Currencies = slices.Clone(t.Currencies)
	out.Problem = cloneProblem(t.Problem)
	return &out
}

func cloneLabel(l Label) Label {
	l.Args = slices.Clone(l.Args)
	return l
}

func cloneTileRow(row TileRow) TileRow {
	row.Places = slices.Clone(row.Places)
	row.Value = clonePtr(row.Value)
	row.Missing = slices.Clone(row.Missing)
	row.Trouble = cloneTrouble(row.Trouble)
	row.Doubts = slices.Clone(row.Doubts)
	return row
}

func cloneWords(in []Words) []Words {
	if in == nil {
		return nil
	}
	out := make([]Words, len(in))
	for i, w := range in {
		w.Value = clonePtr(w.Value)
		w.Problem = cloneProblem(w.Problem)
		out[i] = w
	}
	return out
}

func cloneLines(in []LineShown) []LineShown {
	if in == nil {
		return nil
	}
	out := make([]LineShown, len(in))
	for i, l := range in {
		l.Label = cloneLabel(l.Label)
		l.Missing = slices.Clone(l.Missing)
		l.Below = cloneWords(l.Below)
		l.Target = clonePtr(l.Target)
		l.Before = clonePtr(l.Before)
		l.Change = clonePtr(l.Change)
		out[i] = l
	}
	return out
}

func cloneRows(in []Row) []Row {
	if in == nil {
		return nil
	}
	out := make([]Row, len(in))
	for i, r := range in {
		r.Amount = clonePtr(r.Amount)
		r.Of = clonePtr(r.Of)
		r.Whole = clonePtr(r.Whole)
		r.Value = clonePtr(r.Value)
		out[i] = r
	}
	return out
}

func clonePoints(in []Point) []Point {
	if in == nil {
		return nil
	}
	out := make([]Point, len(in))
	for i, p := range in {
		p.Value = clonePtr(p.Value)
		p.Second = clonePtr(p.Second)
		out[i] = p
	}
	return out
}

func cloneBlocks(in []Block) []Block {
	if in == nil {
		return nil
	}
	out := make([]Block, len(in))
	for i, b := range in {
		b.Words = cloneWords(b.Words)
		out[i] = b
	}
	return out
}

func cloneFileShown(f FileShown) FileShown {
	f.Columns = slices.Clone(f.Columns)
	f.Numbers = slices.Clone(f.Numbers)
	if f.Cells != nil {
		cells := make([][]string, len(f.Cells))
		for i, row := range f.Cells {
			cells[i] = slices.Clone(row)
		}
		f.Cells = cells
	}
	return f
}

func cloneSteps(in []StepShown) []StepShown {
	if in == nil {
		return nil
	}
	out := make([]StepShown, len(in))
	for i, s := range in {
		s.Value = clonePtr(s.Value)
		if s.Columns != nil {
			cols := make([]Column, len(s.Columns))
			for j, c := range s.Columns {
				c.Label = cloneLabel(c.Label)
				cols[j] = c
			}
			s.Columns = cols
		}
		s.Problem = cloneProblem(s.Problem)
		out[i] = s
	}
	return out
}

func cloneShown(s Shown) Shown {
	s.Missing = slices.Clone(s.Missing)
	s.Trouble = cloneTrouble(s.Trouble)
	s.Doubts, s.Twins = slices.Clone(s.Doubts), slices.Clone(s.Twins)
	s.Lines = cloneLines(s.Lines)
	s.Rows = cloneRows(s.Rows)
	s.Points = clonePoints(s.Points)
	s.Slices = slices.Clone(s.Slices)
	s.Text = cloneBlocks(s.Text)
	s.File = cloneFileShown(s.File)
	s.Button = clonePtr(s.Button)
	if s.Parts != nil {
		parts := make([]Shown, len(s.Parts))
		for i, p := range s.Parts {
			parts[i] = cloneShown(p)
		}
		s.Parts = parts
	}
	s.Steps = cloneSteps(s.Steps)
	return s
}

func clonePageWithShown(in pageWithShownResult) pageWithShownResult {
	out := pageWithShownResult{
		page: Page{
			CanEdit:    in.page.CanEdit,
			Used:       in.page.Used,
			OwnFigures: in.page.OwnFigures,
		},
	}
	if in.page.Tiles != nil {
		out.page.Tiles = make([]TileRow, len(in.page.Tiles))
		for i, row := range in.page.Tiles {
			out.page.Tiles[i] = cloneTileRow(row)
		}
	}
	if in.page.Troubles != nil {
		out.page.Troubles = make([]Trouble, len(in.page.Troubles))
		for i, t := range in.page.Troubles {
			out.page.Troubles[i] = *cloneTrouble(&t)
		}
	}
	if in.shown != nil {
		out.shown = make(map[string]Shown, len(in.shown))
		for k, v := range in.shown {
			out.shown[k] = cloneShown(v)
		}
	}
	return out
}
