// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/CashFlux/internal/webui/design"
)

func TestSharesFillTheBarAndFollowTheCounts(t *testing.T) {
	groceries := rx.New(60)
	s := showpiece(t, design.ShowpieceOpts{Picture: design.SharesPicture(func(t *rx.Track) []design.SharePart {
		return []design.SharePart{
			{ID: "groceries", Name: "Groceries", Count: groceries.Get(t), Value: "60 transactions"},
			{ID: "none", Name: "Nothing", Value: "0 transactions"},
			{ID: "coffee", Name: "Coffee", Count: 10, Value: "10 transactions"},
			{ID: "open", Name: "No rule", Count: 30, Value: "30 transactions", Rest: true, Tone: design.Watch},
		}
	})})
	check := func(id, start, size string) {
		t.Helper()
		part := s.QueryAll(`[data-part="` + id + `"]`)[0]
		a, _ := part.CSSVar("--start")
		if b, _ := part.CSSVar("--size"); a != start || b != size {
			t.Errorf("%s starts at %s and takes %s, want %s and %s", id, a, b, start, size)
		}
	}
	check("groceries", "0.000%", "60.000%")
	check("coffee", "60.000%", "10.000%")
	check("open", "70.000%", "30.000%")
	if len(s.QueryAll(`[data-part="none"]`)) > 0 {
		t.Error("a part without anything is drawn")
	}
	for id, want := range map[string]string{"coffee": "false", "open": "true"} {
		if got, _ := s.QueryAll(`[data-part="` + id + `"]`)[0].Attr("data-rest"); got != want {
			t.Errorf("%s is left over: %q, want %q", id, got, want)
		}
	}
	groceries.Set(10)
	s.Flush()
	check("groceries", "0.000%", "20.000%")
	check("open", "40.000%", "60.000%")
	if list := s.QueryAll("[data-shares] li"); len(list) != 3 || !strings.Contains(list[1].Text(), "Coffee 10 transactions") {
		t.Errorf("the list of a phone has %d parts", len(list))
	}
}

func TestSharesAreReadOutAndChosen(t *testing.T) {
	var chosen []string
	s := showpiece(t, design.ShowpieceOpts{
		Choose: func(id string) { chosen = append(chosen, id) }, CanChoose: func(id string) bool { return id == "coffee" },
		Picture: design.SharesPicture(rx.Const([]design.SharePart{
			{ID: "groceries", Name: "Groceries", Count: 60, Value: "60 transactions", Note: "60% of all"}, {ID: "coffee", Name: "Coffee", Count: 40, Value: "40 transactions"},
		})),
	})
	slider := s.Find("slider", "Rent takes most of it")
	says := func(want string) {
		t.Helper()
		if got, _ := slider.Attr("aria-valuetext"); got != want {
			t.Errorf("it says %q, want %q", got, want)
		}
	}
	press := func(key string) { slider.KeyDown(key); s.Flush() }
	says("Groceries: 60 transactions, 60% of all")
	press("Enter")
	press("ArrowRight")
	says("Coffee: 40 transactions")
	press("Enter")
	if len(chosen) != 1 || chosen[0] != "coffee" {
		t.Errorf("chose %q", chosen)
	}
}

func TestSharesOfNothingAreEmpty(t *testing.T) {
	s := showpiece(t, design.ShowpieceOpts{Picture: design.SharesPicture(rx.Const([]design.SharePart(nil)))})
	if len(s.QueryAll("[data-part]")) > 0 {
		t.Error("nothing has a part")
	}
}
