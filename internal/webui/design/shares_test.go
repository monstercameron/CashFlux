// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/webui/design"
)

func TestSharesSayWhatTheirColorsMean(t *testing.T) {
	food := design.Row{ID: "food", Title: "Food", Shares: []design.Share{
		{Name: "Groceries", Percent: 22, Color: "#3b82f6"}, {Name: "Dining out", Percent: 8}, {Name: "Snacks", Percent: 1, Color: "red; } body {"},
	}}
	s, rows, _ := drawRows(t, "/t", food)
	s.Find("img", "Groceries, 22%, Dining out, 8%, Snacks, 1%")
	var looks []string
	for _, part := range s.QueryAll("[role=img] span") {
		width, _ := part.CSSVar("--c-share")
		color, _ := part.CSSVar("--c-share-color")
		looks = append(looks, width+" "+color)
	}
	// What a file brought along instead of a color is not used.
	want := []string{"22% #3b82f6", "8% var(--fw-border-strong)", "1% var(--fw-border-strong)"}
	if !slices.Equal(looks, want) {
		t.Errorf("the parts look like %q, want %q", looks, want)
	}
	food.Shares = food.Shares[1:2]
	rows.Set([]design.Row{food})
	s.Flush()
	s.Find("img", "Dining out, 8%")
	food.Shares = nil
	rows.Set([]design.Row{food})
	s.Flush()
	if len(s.QueryAll("[role=img]")) > 0 {
		t.Error("a row without shares has a bar")
	}
}
