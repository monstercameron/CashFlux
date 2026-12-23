// SPDX-License-Identifier: MIT

package studio_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/studio"
)

func TestTilesByTheirBoards(t *testing.T) {
	h := household(t)
	add := func(id, title string, kind studio.Kind, width studio.Width, places ...string) {
		d := studio.Draft{ID: id, Title: title, Kind: kind, Width: width, Places: places}
		switch kind {
		case studio.Figure:
			d.Lines = []studio.Line{{Formula: "expense"}}
		case studio.Chart:
			d.Chart = studio.ChartOf{Over: studio.NetWorth, Months: 2}
		default:
			d.Text = "Take care"
		}
		if _, err := h.AddTile(t.Context(), d); err != nil {
			t.Fatal(err)
		}
	}
	add("us:1", "Zürich trip", studio.Figure, studio.Small, "trip")
	add("us:2", "Everything we own", studio.Chart, studio.Half, "shop", "trip", studio.HomeID)
	add("us:3", "Trip notes", studio.Note, studio.Full)
	add("us:4", "A note", studio.Note, studio.Half)
	add("us:5", "Shop costs", studio.Figure, studio.Small, "shop")
	for name, c := range map[string]struct {
		ask  studio.TilesQuery
		want string
	}{
		"all":             {studio.TilesQuery{}, "home: us:2/2 (home trip shop); trip: us:1/1 (trip); shop: us:5/1 (shop); : us:4/2 () us:3/4 (); 5"},
		"without accents": {studio.TilesQuery{Search: " zur TRÎP "}, "trip: us:1/1 (trip); 1"},
		"every word":      {studio.TilesQuery{Search: "trip shop"}, "0"},
		"a kind":          {studio.TilesQuery{Kind: studio.Note}, ": us:4/2 () us:3/4 (); 2"},
		"both":            {studio.TilesQuery{Kind: studio.Note, Search: "trip"}, ": us:3/4 (); 1"},
	} {
		list, err := h.Tiles(t.Context(), c.ask)
		if err != nil {
			t.Fatal(err)
		}
		got := ""
		for _, board := range list.Boards {
			got += board.Place.ID + ":"
			for _, row := range board.Tiles {
				var places []string
				for _, place := range row.Places {
					places = append(places, place.ID)
				}
				got += fmt.Sprintf(" %s/%d (%s)", row.ID, row.Width, strings.Join(places, " "))
				if row.Value != nil || row.Trouble != nil || row.Shown.Kind != "" {
					t.Errorf("%s: %s was worked out", name, row.ID)
				}
			}
			got += "; "
		}
		if got += fmt.Sprint(list.Count); got != c.want {
			t.Errorf("%s: %s\nwant %s", name, got, c.want)
		}
		if !list.CanEdit || list.Total != 5 || !slices.Equal(list.Kinds, []studio.Kind{studio.Figure, studio.Chart, studio.Note}) {
			t.Errorf("%s: %t, %d in all, %v", name, list.CanEdit, list.Total, list.Kinds)
		}
	}
	h.Identity.Become(domain.RoleViewer)
	list, err := h.Tiles(t.Context(), studio.TilesQuery{Search: "zurich", Values: true})
	if err != nil {
		t.Fatal(err)
	}
	if row := list.Boards[0].Tiles[0]; list.CanEdit || value(row.Value) != "1125.00" || !slices.Equal(row.Missing, []string{"CHF"}) ||
		row.Trouble == nil || row.Trouble.Kind != studio.NoRate || row.Trouble.ID != "us:1" {
		t.Errorf("with values: %+v", row)
	}
}
