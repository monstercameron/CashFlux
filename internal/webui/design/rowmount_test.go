// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/observers"
	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

func testRows(count int, version string, onClick func(id, version string)) []design.Row {
	rows := make([]design.Row, count)
	for i := range rows {
		id := strconv.Itoa(i + 1)
		idCopy := id
		rows[i] = design.Row{
			ID:      id,
			Title:   "Item " + id + " " + version,
			Href:    "?open=" + id,
			Actions: []widgets.Action{{ID: "act", Label: kit.Lit("Act " + version), OnClick: func() { onClick(idCopy, version) }}},
		}
	}
	return rows
}

func TestRowsAriaSetSizeAndPosInSet(t *testing.T) {
	rows := testRows(8, "v1", func(string, string) {})
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return design.Rows(ctx, design.RowsOpts{Label: kit.Lit("Payments"), Limit: 4, Rows: rx.Const(rows)})
	})
	items := s.QueryAll("[data-row]")
	if len(items) != 4 {
		t.Fatalf("got %d mounted rows, want 4", len(items))
	}
	for i, el := range items {
		if got, _ := el.Attr("aria-setsize"); got != "8" {
			t.Errorf("row %d aria-setsize = %q, want %q", i, got, "8")
		}
		if got, _ := el.Attr("aria-posinset"); got != strconv.Itoa(i+1) {
			t.Errorf("row %d aria-posinset = %q, want %d", i, got, i+1)
		}
	}
}

func TestProgressiveMountSlicesGroupsAndKeepsSourceMemoized(t *testing.T) {
	t.Cleanup(design.SetRowMountPaceForTest(3, 2))

	var calls []string
	var clicked []string
	ver := rx.New("v1")
	click := func(id, v string) { clicked = append(clicked, id+":"+v) }

	groups := func(t *rx.Track) []design.Group {
		v := ver.Get(t)
		calls = append(calls, v)
		return []design.Group{
			{ID: "g1", Title: "First", Rows: testRows(4, v, click)},
			{ID: "g2", Title: "Second", Rows: testRows(4, v, click)},
		}
	}
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return design.Rows(ctx, design.RowsOpts{Label: kit.Lit("Tasks"), Groups: groups})
	})
	openCalls := len(calls)
	if openCalls == 0 {
		t.Fatalf("groups getter was not called on open")
	}
	if got := len(s.QueryAll("[data-row]")); got != 3 {
		t.Fatalf("initial mounted rows = %d, want 3", got)
	}
	// Group 1 still reports full set size of 4 even while only 3 rows are mounted.
	for i, el := range s.QueryAll(`[data-group="g1"] [data-row]`) {
		if got, _ := el.Attr("aria-setsize"); got != "4" {
			t.Errorf("row %d aria-setsize = %q, want 4", i, got)
		}
	}
	// Advancing the mount budget must NOT re-call the source getter.
	design.StepLastRowMountForTest()
	s.Flush()
	if len(calls) != openCalls {
		t.Fatalf("groups getter called %d times after step (open was %d), want no extra calls", len(calls), openCalls)
	}
	if got := len(s.QueryAll("[data-row]")); got != 5 {
		t.Fatalf("mounted rows after step = %d, want 5", got)
	}
	// Expanding mounts all remaining rows without re-calling the source getter.
	if !design.ExpandLastRowMountForTest() {
		t.Fatal("expandAll reported no pending rows")
	}
	s.Flush()
	if got := len(s.QueryAll("[data-row]")); got != 8 {
		t.Fatalf("mounted rows after expandAll = %d, want 8", got)
	}
	if len(calls) != openCalls {
		t.Fatalf("groups getter called %d times after expandAll (open was %d), want no extra calls", len(calls), openCalls)
	}
	// Updating data increments rev and refreshes closures on already-mounted rows.
	ver.Set("v2")
	s.Flush()
	if len(calls) != openCalls+1 {
		t.Fatalf("groups getter called %d times after update (open was %d), want %d", len(calls), openCalls, openCalls+1)
	}
	t.Logf("openCalls=%d afterStep=%d afterExpand=%d afterUpdate=%d", openCalls, openCalls, openCalls, len(calls))
	s.User.Click(s.QueryAll(`[data-group="g1"] [data-row] button[data-control="action-act"]`)[0])
	if len(clicked) != 1 || clicked[0] != "1:v2" {
		t.Fatalf("clicked = %v, want [1:v2]", clicked)
	}
}

func TestProgressiveMountShowsNewestDataWhenDataArrivesMidStage(t *testing.T) {
	t.Cleanup(design.SetRowMountPaceForTest(2, 2))

	ver := rx.New("old")
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return design.Rows(ctx, design.RowsOpts{
			Label: kit.Lit("Tasks"),
			Rows:  func(tr *rx.Track) []design.Row { return testRows(5, ver.Get(tr), func(string, string) {}) },
		})
	})
	if got := len(s.QueryAll("[data-row]")); got != 2 {
		t.Fatalf("initial rows = %d, want 2", got)
	}
	ver.Set("new")
	s.Flush()
	design.StepLastRowMountForTest()
	s.Flush()
	design.ExpandLastRowMountForTest()
	s.Flush()
	for _, el := range s.QueryAll("[data-row]") {
		if text := el.Text(); !strings.Contains(text, "new") || strings.Contains(text, "old") {
			t.Fatalf("row showed stale data: %q", text)
		}
	}
}

func TestProgressiveMountReservesPendingRowHeight(t *testing.T) {
	t.Cleanup(design.SetRowMountPaceForTest(3, 2))
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return design.Rows(ctx, design.RowsOpts{Label: kit.Lit("Tasks"), Groups: rx.Const([]design.Group{
			{ID: "g1", Title: "First", Rows: testRows(4, "v1", func(string, string) {})},
			{ID: "g2", Title: "Second", Rows: testRows(4, "v1", func(string, string) {})},
		})})
	})
	g1Room := s.QueryAll(`[data-group="g1"] [data-row-room]`)
	g2Room := s.QueryAll(`[data-group="g2"] [data-row-room]`)
	if len(g1Room) != 1 || len(g2Room) != 1 {
		t.Fatalf("initial spacers: g1=%d g2=%d, want 1 and 1", len(g1Room), len(g2Room))
	}
	if hidden, _ := g1Room[0].Attr("aria-hidden"); hidden != "true" {
		t.Errorf("spacer aria-hidden = %q, want true", hidden)
	}
	if h1, _ := g1Room[0].CSSVar("--row-room"); h1 != "4.00rem" {
		t.Errorf("g1 --row-room = %q, want 4.00rem", h1)
	}
	if h2, _ := g2Room[0].CSSVar("--row-room"); h2 != "16.00rem" {
		t.Errorf("g2 --row-room = %q, want 16.00rem", h2)
	}
	design.StepLastRowMountForTest()
	s.Flush()
	if got := len(s.QueryAll(`[data-group="g1"] [data-row-room]`)); got != 0 {
		t.Errorf("g1 spacer after step = %d, want 0", got)
	}
	g2Room = s.QueryAll(`[data-group="g2"] [data-row-room]`)
	if len(g2Room) != 1 {
		t.Fatalf("g2 spacer after step = %d, want 1", len(g2Room))
	}
	if h2, _ := g2Room[0].CSSVar("--row-room"); h2 != "12.00rem" {
		t.Errorf("g2 --row-room after step = %q, want 12.00rem", h2)
	}
	design.ExpandLastRowMountForTest()
	s.Flush()
	if got := len(s.QueryAll(`[data-row-room]`)); got != 0 {
		t.Errorf("spacers after expandAll = %d, want 0", got)
	}
}

// TestProgressiveMountUsesMeasuredAverageRowHeight pins R7-13-5: once mounted rows have a real
// height (such as 81 px on a phone), pendingSpacer uses that average instead of a 4rem guess.
func TestProgressiveMountUsesMeasuredAverageRowHeight(t *testing.T) {
	t.Cleanup(design.SetRowMountPaceForTest(3, 2))
	t.Cleanup(design.SetRowHeightMeasurerForTest(func(int) float64 { return 81 }))
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return design.Rows(ctx, design.RowsOpts{Label: kit.Lit("Activity"), Groups: rx.Const([]design.Group{
			{ID: "g1", Title: "First", Rows: testRows(4, "v1", func(string, string) {})},
			{ID: "g2", Title: "Second", Rows: testRows(4, "v1", func(string, string) {})},
		})})
	})
	s.Flush()
	g1Room := s.QueryAll(`[data-group="g1"] [data-row-room]`)
	g2Room := s.QueryAll(`[data-group="g2"] [data-row-room]`)
	if len(g1Room) != 1 || len(g2Room) != 1 {
		t.Fatalf("spacers: g1=%d g2=%d, want 1 and 1", len(g1Room), len(g2Room))
	}
	if h1, _ := g1Room[0].CSSVar("--row-room"); h1 != "81.0px" {
		t.Errorf("g1 --row-room = %q, want 81.0px", h1)
	}
	if h2, _ := g2Room[0].CSSVar("--row-room"); h2 != "324.0px" {
		t.Errorf("g2 --row-room = %q, want 324.0px", h2)
	}
	design.StepLastRowMountForTest()
	s.Flush()
	g2Room = s.QueryAll(`[data-group="g2"] [data-row-room]`)
	if h2, _ := g2Room[0].CSSVar("--row-room"); h2 != "243.0px" {
		t.Errorf("g2 --row-room after step = %q, want 243.0px", h2)
	}
	if hn, _ := g2Room[0].CSSVar("--row-room-narrow"); hn != "243.0px" {
		t.Errorf("g2 --row-room-narrow after measure = %q, want 243.0px", hn)
	}
}

// TestProgressiveMountEstimatesNarrowAndBriefSpacerHeights verifies frame-1 spacers use
// narrow-container phone estimates and 1-line brief desktop estimates before AfterFirstPaint
// measurement runs, preventing 940-1431 px scrollHeight jumps (F-6 / R7-13-5).
func TestProgressiveMountEstimatesNarrowAndBriefSpacerHeights(t *testing.T) {
	t.Cleanup(design.SetRowMountPaceForTest(2, 2))
	briefRows := testRows(4, "v1", func(string, string) {})
	for i := range briefRows {
		briefRows[i].Brief = true
	}
	cases := []struct {
		name       string
		opts       design.RowsOpts
		wantWide   string
		wantNarrow string
	}{
		{
			name:       "normal",
			opts:       design.RowsOpts{Label: kit.Lit("Tasks"), Rows: rx.Const(testRows(4, "v1", func(string, string) {}))},
			wantWide:   "8.00rem",
			wantNarrow: "13.50rem",
		},
		{
			name:       "abreast",
			opts:       design.RowsOpts{Label: kit.Lit("Transactions"), Abreast: true, Rows: rx.Const(testRows(4, "v1", func(string, string) {}))},
			wantWide:   "5.50rem",
			wantNarrow: "11.00rem",
		},
		{
			name:       "brief",
			opts:       design.RowsOpts{Label: kit.Lit("Activity"), Rows: rx.Const(briefRows)},
			wantWide:   "5.50rem",
			wantNarrow: "13.50rem",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
				return design.Rows(ctx, tc.opts)
			})
			room := s.QueryAll(`[data-row-room]`)
			if len(room) != 1 {
				t.Fatalf("got %d spacers, want 1", len(room))
			}
			if got, _ := room[0].CSSVar("--row-room"); got != tc.wantWide {
				t.Errorf("--row-room = %q, want %q", got, tc.wantWide)
			}
			if got, _ := room[0].CSSVar("--row-room-narrow"); got != tc.wantNarrow {
				t.Errorf("--row-room-narrow = %q, want %q", got, tc.wantNarrow)
			}
		})
	}
	rules := rulesOf(t, func(ctx context.Context) h.Node {
		return design.Rows(ctx, design.RowsOpts{Label: kit.Lit("Tasks"), Rows: rx.Const(testRows(4, "v1", func(string, string) {}))})
	})
	if got := rules(`<div[^>]*data-row-room[^>]*>`, "@container (max-width: 36.99rem)"); !strings.Contains(got, "var(--row-room-narrow,var(--row-room))") {
		t.Fatalf("narrow container rule for spacer missing: %q", got)
	}
}

func TestProgressiveMountSkipsEmptyGroupListsMeasuresOnceAndExpandsOnFocus(t *testing.T) {
	t.Cleanup(design.SetRowMountPaceForTest(3, 3))
	measureCalls := 0
	t.Cleanup(design.SetRowHeightMeasurerForTest(func(int) float64 {
		measureCalls++
		return 72
	}))
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return design.Rows(ctx, design.RowsOpts{Label: kit.Lit("Ledger"), Groups: rx.Const([]design.Group{
			{ID: "g1", Title: "Today", Rows: testRows(3, "v1", func(string, string) {})},
			{ID: "g2", Title: "Yesterday", Rows: testRows(3, "v1", func(string, string) {})},
			{ID: "g3", Title: "Earlier", Rows: testRows(3, "v1", func(string, string) {})},
		})})
	})
	s.Flush()
	// Only g1 has mounted rows initially; g2 and g3 must not mount empty ul[data-row-list].
	if got := len(s.QueryAll("ul[data-row-list]")); got != 1 {
		t.Fatalf("initial ul[data-row-list] = %d, want 1", got)
	}
	if measureCalls != 1 {
		t.Fatalf("measureCalls after open = %d, want 1", measureCalls)
	}
	// Stepping to g2 must not force another layout measurement once rowPx is known.
	design.StepLastRowMountForTest()
	s.Flush()
	if got := len(s.QueryAll("ul[data-row-list]")); got != 2 {
		t.Fatalf("ul[data-row-list] after step = %d, want 2", got)
	}
	if measureCalls != 1 {
		t.Fatalf("measureCalls after step = %d, want 1 (no repeated reflow)", measureCalls)
	}
	// Focusing the last mounted row (row 6 in g2) advances the mount budget so Tab reaches g3.
	if got := len(s.QueryAll("[data-row]")); got != 6 {
		t.Fatalf("mounted rows = %d, want 6", got)
	}
	btns := s.QueryAll(`[data-group="g2"] [data-row] button[data-control="action-act"]`)
	s.User.Click(btns[len(btns)-1])
	s.Flush()
	if got := len(s.QueryAll("[data-row]")); got != 9 {
		t.Fatalf("mounted rows after focusin on last row = %d, want 9", got)
	}
}

func TestProgressiveMountSkipsMeasureWhenAllRowsFitInitially(t *testing.T) {
	t.Cleanup(design.SetRowMountPaceForTest(6, 8))
	measureCalls := 0
	t.Cleanup(design.SetRowHeightMeasurerForTest(func(int) float64 {
		measureCalls++
		return 72
	}))
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return design.Rows(ctx, design.RowsOpts{Label: kit.Lit("Short"), Rows: rx.Const(testRows(4, "v1", func(string, string) {}))})
	})
	s.Flush()
	if measureCalls != 0 {
		t.Fatalf("measureCalls = %d when all rows fit in initial budget, want 0", measureCalls)
	}
}

func TestDynamicRowAndFactSignsUpdateWhenAddedOrRemoved(t *testing.T) {
	for _, abreast := range []bool{false, true} {
		name := "plain"
		if abreast {
			name = "abreast"
		}
		t.Run(name, func(t *testing.T) {
			rows := rx.NewEqual([]design.Row{{
				ID:    "r1",
				Title: "Coffee",
				Facts: []design.Fact{{Text: "Dining"}, {Text: "Checking"}},
			}}, func(_, _ []design.Row) bool { return false })
			s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
				return design.Rows(ctx, design.RowsOpts{Label: kit.Lit("Payments"), Abreast: abreast, Rows: rows.Get})
			})
			if got := len(s.QueryAll("[data-category-sign]")); got != 0 {
				t.Fatalf("initial signs = %d, want 0", got)
			}
			// Adding Row.Sign and Fact.Sign draws both glyphs.
			rows.Set([]design.Row{{
				ID:    "r1",
				Title: "Coffee",
				Sign:  "coffee",
				Facts: []design.Fact{{Text: "Dining", Sign: "eating-out"}, {Text: "Checking"}},
			}})
			s.Flush()
			if got := len(s.QueryAll(`[data-category-sign="coffee"]`)); got != 1 {
				t.Fatalf("row sign count = %d, want 1", got)
			}
			if got := len(s.QueryAll(`[data-category-sign="eating-out"]`)); got != 1 {
				t.Fatalf("fact sign count = %d, want 1", got)
			}
			// Removing them clears both glyphs.
			rows.Set([]design.Row{{
				ID:    "r1",
				Title: "Coffee",
				Facts: []design.Fact{{Text: "Dining"}, {Text: "Checking"}},
			}})
			s.Flush()
			if got := len(s.QueryAll("[data-category-sign]")); got != 0 {
				t.Fatalf("signs after removal = %d, want 0", got)
			}
		})
	}
}

func BenchmarkProgressiveMount25Rows12Groups(b *testing.B) {
	b.Cleanup(design.SetRowMountPaceForTest(10, 8))
	groups := make([]design.Group, 12)
	id := 0
	for g := range groups {
		n := 2
		if g == 0 {
			n = 3
		}
		rows := make([]design.Row, n)
		for i := range rows {
			id++
			s := strconv.Itoa(id)
			rows[i] = design.Row{
				ID:    "r" + s,
				Title: "Merchant " + s,
				Href:  "?open=r" + s,
				Facts: []design.Fact{{Text: "Groceries", Sign: "groceries"}, {Text: "Checking"}},
			}
		}
		groups[g] = design.Group{ID: "d" + strconv.Itoa(g), Title: "March " + strconv.Itoa(20-g), Rows: rows}
	}
	app := webuitest.New(b)
	run := func() {
		s := app.Open(b, "/t", "/t", func(ctx context.Context, _ *router.Context) h.Node {
			return design.Rows(ctx, design.RowsOpts{Label: kit.Lit("Transactions"), Abreast: true, Groups: rx.Const(groups)})
		}, copyText)
		for len(s.QueryAll("[data-row]")) < 25 {
			design.StepLastRowMountForTest()
			s.Flush()
		}
	}
	run()
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		run()
	}
}

// On a phone the days far below the window come with their first payment. The room below keeps the
// height of their rows and headings, and a wide list, whose sums decide its columns, has all at once.
func TestGroupsComeWithTheirFirstRowOnAPhone(t *testing.T) {
	for _, phone := range []bool{true, false} {
		t.Run(fmt.Sprint("phone ", phone), func(t *testing.T) {
			t.Cleanup(design.SetRowMountPaceForTest(3, 2))
			t.Cleanup(design.SetRowHeightMeasurerForTest(func(int) float64 { return 0 }))
			window := observers.NewMocks()
			window.SetMediaQuery(ds.BelowMD, phone)
			s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
				var days []design.Group
				for i := range 5 {
					days = append(days, design.Group{ID: fmt.Sprint("day", i), Title: fmt.Sprint("Day ", i), Rows: testRows(2, fmt.Sprint(i), func(string, string) {})})
				}
				return design.Rows(observers.WithMocks(ctx, window), design.RowsOpts{Label: kit.Lit("Payments"), Groups: rx.Const(days)})
			})
			s.Flush()
			groups := func() int { return len(s.QueryAll("[data-group]")) }
			if !phone {
				if groups() != 5 {
					t.Fatalf("a wide list has %d headings at first, want 5", groups())
				}
				return
			}
			if groups() != 2 {
				t.Fatalf("a phone has %d headings at first, want the 2 that have rows", groups())
			}
			rooms := s.QueryAll("[data-row-room]")
			if got, _ := rooms[len(rooms)-1].CSSVar("--row-room-narrow"); got != "48.30rem" { // 6 rows and 3 headings
				t.Errorf("the room below is %q, want 48.30rem", got)
			}
			design.StepLastRowMountForTest() // five rows
			s.Flush()
			if groups() != 3 {
				t.Errorf("after the fifth row there are %d headings, want 3", groups())
			}
			design.ExpandLastRowMountForTest()
			s.Flush()
			if groups() != 5 || len(s.QueryAll("[data-row]")) != 10 || len(s.QueryAll("[data-row-room]")) != 0 {
				t.Errorf("in the end: %d headings, %d rows, %d rooms, want 5, 10 and 0", groups(), len(s.QueryAll("[data-row]")), len(s.QueryAll("[data-row-room]")))
			}
		})
	}
}
