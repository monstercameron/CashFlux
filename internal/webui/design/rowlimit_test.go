// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"context"
	"strconv"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

func numbered(count int) []design.Row {
	rows := make([]design.Row, count)
	for i := range rows {
		id := strconv.Itoa(i + 1)
		rows[i] = design.Row{ID: id, Title: "Payment " + id, Href: "?open=" + id}
	}
	return rows
}

func countRows(s *webuitest.Screen) int { return len(s.QueryAll("[data-row]")) }

func TestAShortenedListSaysHowManyMore(t *testing.T) {
	rows := rx.NewEqual(numbered(8), nil)
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return design.Rows(ctx, design.RowsOpts{Label: kit.Lit("Late"), Rows: rows.Get, Limit: 5,
			MoreText: func(_ string, count int) string { return strconv.Itoa(count) + " more late payments" }})
	})
	if got := countRows(s); got != 5 {
		t.Fatalf("shows %d rows, want 5", got)
	}
	s.Press("button", "3 more late payments")
	s.WaitFor("the rest", func() bool { return countRows(s) == 8 })
	if got := focused(s); got != "Payment 6" {
		t.Errorf("the focus is on %q", got)
	}
	s.Press("button", "Show fewer")
	s.WaitFor("the short list", func() bool { return countRows(s) == 5 })
	rows.Set(numbered(9))
	s.Find("button", "4 more late payments")
	rows.Set(numbered(6)) // a button would take the place of the row it hides
	s.WaitFor("all six", func() bool { return countRows(s) == 6 && len(s.QueryAll("button")) == 0 })
}

func TestEachGroupIsShortenedByItself(t *testing.T) {
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return design.Rows(ctx, design.RowsOpts{Label: kit.Lit("Payments"), Limit: 2, Groups: rx.Const([]design.Group{
			{ID: "late", Title: "Late", Rows: numbered(4)}, {ID: "soon", Title: "Soon", Rows: numbered(7)},
		})})
	})
	s.Find("button", "Show 5 more")
	s.Press("button", "Show 2 more")
	s.WaitFor("the late ones", func() bool { return countRows(s) == 4+2 })
	if got := focused(s); got != "Payment 3" {
		t.Errorf("the focus is on %q", got)
	}
}

// Whoever selects sees every record that can be chosen.
func TestSelectingShowsAllRows(t *testing.T) {
	rows := numbered(8)
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		selection := design.NewSelection(ctx, func(*rx.Track) []string { return []string{"1", "2", "3", "4", "5", "6", "7", "8"} })
		return h.Div(selection.Button(ctx), design.Rows(ctx, design.RowsOpts{Label: kit.Lit("Late"), Rows: rx.Const(rows), Limit: 5, Selection: selection}))
	})
	s.Find("button", "Show 3 more")
	s.Press("button", "Select")
	s.WaitFor("all rows", func() bool { return countRows(s) == 8 })
}
