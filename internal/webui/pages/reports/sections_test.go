// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package reports_test

import (
	"context"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/reports"
	"github.com/monstercameron/CashFlux/internal/money"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/reports"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

type staleOnceAPI struct {
	reports.API
	summaries atomic.Int32
	staleSent atomic.Bool
	v1, v2    reports.Page
}

func (s *staleOnceAPI) Page(context.Context, reports.View) (reports.Page, error) {
	return s.v2, nil
}

func (s *staleOnceAPI) Summary(context.Context, reports.View) (reports.Page, error) {
	if s.summaries.Add(1) == 1 {
		out := s.v1
		out.Went, out.Came, out.Findings, out.Steps = reports.List{}, reports.List{}, nil, nil
		return out, nil
	}
	out := s.v2
	out.Went, out.Came, out.Findings, out.Steps = reports.List{}, reports.List{}, nil, nil
	return out, nil
}

func (s *staleOnceAPI) Section(_ context.Context, _ reports.View, version kernel.Version, _ reports.Section) (reports.Page, error) {
	if version == s.v1.Version && s.staleSent.CompareAndSwap(false, true) {
		return reports.Page{}, kernel.ErrStale
	}
	if version == s.v2.Version {
		return s.v2, nil
	}
	return s.v1, nil
}

func TestStaleSectionReloadsSummarySoVersionsNeverMix(t *testing.T) {
	v1 := december()
	v1.Version = 1
	v1.Out = total(214000)
	v1.Answer.Amount = usd(214000)
	v1.Went = reports.List{Total: total(214000), Lines: []reports.Line{{ID: "old", Name: "OldCategory", Amount: usd(214000)}}}

	v2 := december()
	v2.Version = 2
	v2.Out = total(350000)
	v2.Answer.Amount = usd(350000)
	v2.Went = reports.List{Total: total(350000), Lines: []reports.Line{{ID: "new", Name: "NewCategory", Amount: usd(350000)}}}

	api := &staleOnceAPI{v1: v1, v2: v2}
	s := open(t, api, "/reports?month=2026-12")
	sees(t, s, "$3,500", "NewCategory")
	lacks(t, s, "OldCategory")
}

func TestByMonthTableSwitchPreservesMountAndFocus(t *testing.T) {
	p := december()
	p.StepKind = reports.Monthly
	p.Finished = 2
	p.KeptIn = 1
	p.Steps = []reports.Step{
		{ID: "2026-11", In: usd(300000), Out: usd(200000)},
		{ID: "2026-12", In: usd(420000), Out: usd(214000)},
	}
	s := open(t, tableOnceAPI{fixed: fixed{page: p}}, "/reports?month=2026-12")
	sees(t, s, "Table")
	tableBtn := s.Find("button", "Table")
	s.User.Click(tableBtn)
	sees(t, s, "Groceries")
	// Switcher button stays connected (reportPage was not remounted) after toggling to Table.
	if !tableBtn.Exists() {
		t.Fatal("toggling By month -> Table remounted the report page and detached the switcher button")
	}
	monthBtn := s.Find("button", "By month")
	s.User.Click(monthBtn)
	if !monthBtn.Exists() {
		t.Fatal("toggling Table -> By month remounted the report page and detached the switcher button")
	}
}

type tableOnceAPI struct{ fixed }

func (tableOnceAPI) Table(context.Context, reports.View) (reports.Table, error) {
	return reports.Table{
		Columns: []reports.Step{{ID: "2026-11"}, {ID: "2026-12"}},
		In:      reports.TableRow{Cells: []money.Money{usd(300000), usd(420000)}},
		Out:     reports.TableRow{Cells: []money.Money{usd(200000), usd(214000)}},
		Kept:    reports.TableRow{Cells: []money.Money{usd(100000), usd(206000)}},
		Rows:    []reports.TableRow{{Line: reports.Line{ID: "food", Name: "Groceries"}, Cells: []money.Money{usd(100000), usd(180000)}}},
	}, nil
}

type tableSortAPI struct{ fixed }

func (tableSortAPI) Table(context.Context, reports.View) (reports.Table, error) {
	return reports.Table{
		Columns: []reports.Step{{ID: "2026-01", From: time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)}},
		In:      reports.TableRow{Cells: []money.Money{usd(1204200)}},
		Out:     reports.TableRow{Cells: []money.Money{usd(121000)}},
		Kept:    reports.TableRow{Cells: []money.Money{usd(1083200)}},
		Rows: []reports.TableRow{
			{Line: reports.Line{ID: "part", Name: "Part-time"}, Cells: []money.Money{usd(120000)}},
			{Line: reports.Line{ID: "interest", Name: "Interest"}, Cells: []money.Money{usd(1000)}},
			{Line: reports.Line{ID: "zero", Name: "Travel"}, Cells: []money.Money{usd(0)}},
		},
	}, nil
}

// TestTableSortsByAmountAndPinsTotals ensures Reports' MatrixTable sorts amounts numerically
// ($10 before $1,200) and keeps In, Out, and Kept pinned as total rows instead of mixing them
// into the category rows.
func TestTableSortsByAmountAndPinsTotals(t *testing.T) {
	p := december()
	p.StepKind = reports.Monthly
	p.Finished = 2
	p.KeptIn = 1
	p.Steps = []reports.Step{
		{ID: "2026-01", From: time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC), In: usd(1204200), Out: usd(121000)},
	}
	s := open(t, tableSortAPI{fixed: fixed{page: p}}, "/reports?month=2026-12")
	sees(t, s, "Table")
	s.User.Click(s.Find("button", "Table"))
	sees(t, s, "Part-time", "Interest", "Travel", "Kept")

	jan := s.QueryAll(`[role="columnheader"][data-period-key="2026-01"] button`)
	if len(jan) != 1 {
		t.Fatalf("expected 1 Jan column header button, got %d", len(jan))
	}
	jan[0].Click()
	s.Flush()

	var order []string
	for _, row := range s.QueryAll(`[role="rowgroup"] [role="row"]`) {
		key, _ := row.Attr("data-row-key")
		order = append(order, key)
	}
	want := []string{"row-in", "row-out", "row-kept", "zero", "interest", "part"}
	if !slices.Equal(order, want) {
		t.Errorf("row order after sorting by Jan = %v, want %v", order, want)
	}
	if pinned := len(s.QueryAll(`[role="rowgroup"] [data-rowhead="true"][data-total="true"]`)); pinned != 3 {
		t.Errorf("total-pinned row heads = %d, want 3 (In, Out, Kept)", pinned)
	}
}

type reloadSectionsAPI struct {
	reports.API
	version atomic.Int64
	hold    chan struct{}
	v1, v2  reports.Page
}

func (a *reloadSectionsAPI) Summary(context.Context, reports.View) (reports.Page, error) {
	out := a.v1
	if a.version.Load() >= 2 {
		out = a.v2
	}
	out.Went, out.Came, out.Findings, out.Steps = reports.List{}, reports.List{}, nil, nil
	return out, nil
}

func (a *reloadSectionsAPI) Section(ctx context.Context, _ reports.View, version kernel.Version, _ reports.Section) (reports.Page, error) {
	if version == a.v2.Version {
		select {
		case <-a.hold:
		case <-ctx.Done():
			return reports.Page{}, ctx.Err()
		}
		return a.v2, nil
	}
	return a.v1, nil
}

func TestBackgroundReloadKeepsReasonsAndChartMounted(t *testing.T) {
	v1 := december()
	v1.Version = 1
	v1.StepKind = reports.Monthly
	v1.Finished = 2
	v1.KeptIn = 1
	v1.Steps = []reports.Step{
		{ID: "2026-11", In: usd(300000), Out: usd(200000)},
		{ID: "2026-12", In: usd(420000), Out: usd(214000)},
	}
	v2 := v1
	v2.Version = 2
	v2.Went = reports.List{Total: total(350000), Lines: []reports.Line{{ID: "updated", Name: "UpdatedCategory", Amount: usd(350000)}}}

	api := &reloadSectionsAPI{hold: make(chan struct{}), v1: v1, v2: v2}
	api.version.Store(1)
	app := webuitest.New(t)
	s := app.Open(t, "/reports", "/reports?month=2026-12", page.Page(api), page.Copy)
	sees(t, s, "Groceries", "Table")

	tableBtn := s.Find("button", "Table")
	groceryLink := s.Find("link", "Groceries")

	// Trigger a background commit while v2 sections are still loading: neither chart nor reasons may unmount.
	api.version.Store(2)
	app.Tell(t.Context(), "test.changed")
	s.Flush()
	if !tableBtn.Exists() {
		t.Fatal("background reload unmounted the chart section and detached the Table switcher")
	}
	if !groceryLink.Exists() {
		t.Fatal("background reload unmounted the reasons list and detached the Groceries row")
	}
	close(api.hold)
	sees(t, s, "UpdatedCategory")
	if !tableBtn.Exists() {
		t.Fatal("completing background reload detached the Table switcher")
	}
}

// monthSectionsAPI holds back the sections of November.
type monthSectionsAPI struct {
	reports.API
	hold               chan struct{}
	december, november reports.Page
}

func (a *monthSectionsAPI) of(v reports.View) reports.Page {
	if v.Time.From.Month() == time.November {
		return a.november
	}
	return a.december
}

func (a *monthSectionsAPI) Summary(_ context.Context, v reports.View) (reports.Page, error) {
	out := a.of(v)
	out.Went, out.Came, out.Findings, out.Steps = reports.List{}, reports.List{}, nil, nil
	return out, nil
}

func (a *monthSectionsAPI) Section(ctx context.Context, v reports.View, _ kernel.Version, _ reports.Section) (reports.Page, error) {
	if v.Time.From.Month() == time.November {
		select {
		case <-a.hold:
		case <-ctx.Done():
			return reports.Page{}, ctx.Err()
		}
	}
	return a.of(v), nil
}

// The figures of one month must never stand under the heading of another while those of it load.
func TestAnotherMonthNeverShowsTheFiguresOfTheLastOne(t *testing.T) {
	dec, nov := december(), december()
	dec.Version, nov.Version = 1, 1
	dec.Went = reports.List{Total: total(214000), Lines: []reports.Line{{ID: "dec", Name: "DecemberCategory", Amount: usd(214000)}}}
	nov.Out, nov.Answer.Amount = total(350000), usd(350000)
	nov.Went = reports.List{Total: total(350000), Lines: []reports.Line{{ID: "nov", Name: "NovemberCategory", Amount: usd(350000)}}}

	api := &monthSectionsAPI{hold: make(chan struct{}), december: dec, november: nov}
	var address *router.Context
	s := webuitest.New(t).Open(t, "/reports", "/reports?month=2026-12", func(ctx context.Context, rc *router.Context) h.Node {
		address = rc
		return page.Page(api)(ctx, rc)
	}, page.Copy)
	sees(t, s, "DecemberCategory")
	address.SetQuery("month", "2026-11")
	sees(t, s, "$3,500")
	lacks(t, s, "DecemberCategory")
	close(api.hold)
	sees(t, s, "NovemberCategory")
}

// wayAPI holds back the sections that are listed in another way than by category and size.
type wayAPI struct {
	reports.API
	hold        chan struct{}
	first, next reports.Page
}

func (a *wayAPI) of(v reports.View) reports.Page {
	if v.MostChanged || v.By == reports.ByShop {
		return a.next
	}
	return a.first
}

func (a *wayAPI) Summary(_ context.Context, v reports.View) (reports.Page, error) {
	out := a.of(v)
	out.Went, out.Came, out.Findings, out.Steps = reports.List{}, reports.List{}, nil, nil
	return out, nil
}

func (a *wayAPI) Section(ctx context.Context, v reports.View, _ kernel.Version, _ reports.Section) (reports.Page, error) {
	if v.MostChanged || v.By == reports.ByShop {
		select {
		case <-a.hold:
		case <-ctx.Done():
			return reports.Page{}, ctx.Err()
		}
	}
	return a.of(v), nil
}

// Another order, or another way to list, adds up the same payments. The lists and the chart stay until
// the next ones are there: without them the page lost half its height for a moment, and shook.
func TestAnotherOrderDoesNotTakeTheListsAway(t *testing.T) {
	for _, press := range []struct{ key, word string }{{"sort", "change"}, {"by", string(reports.ByShop)}} {
		t.Run(press.key, func(t *testing.T) {
			first := december()
			first.Version, first.StepKind, first.Finished, first.KeptIn = 1, reports.Monthly, 2, 1
			first.Steps = []reports.Step{{ID: "2026-11", In: usd(300000), Out: usd(200000)}, {ID: "2026-12", In: usd(420000), Out: usd(214000)}}
			first.Went = reports.List{Total: total(214000), Lines: []reports.Line{{ID: "a", Name: "FirstLine", Amount: usd(214000)}}}
			next := first
			next.Went = reports.List{Total: total(214000), Lines: []reports.Line{{ID: "b", Name: "NextLine", Amount: usd(214000)}}}

			api := &wayAPI{hold: make(chan struct{}), first: first, next: next}
			var address *router.Context
			s := webuitest.New(t).Open(t, "/reports", "/reports?month=2026-12", func(ctx context.Context, rc *router.Context) h.Node {
				address = rc
				return page.Page(api)(ctx, rc)
			}, page.Copy)
			sees(t, s, "FirstLine", "Table")
			table := s.Find("button", "Table")
			address.SetQuery(press.key, press.word)
			s.Flush()
			sees(t, s, "FirstLine")
			if !table.Exists() {
				t.Error("the chart went away while the lists were put in another order")
			}
			close(api.hold)
			sees(t, s, "NextLine")
			lacks(t, s, "FirstLine")
			if !table.Exists() {
				t.Error("the chart was drawn anew")
			}
		})
	}
}
