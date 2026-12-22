// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/CashFlux/internal/webui/design"
)

func TestPathReadsOutTheStopsAndOpensOne(t *testing.T) {
	here := rx.New("debt")
	stops := rx.Const([]design.PathStop{
		{ID: "budget", Name: "Make a budget", State: design.StopDone}, {ID: "debt", Name: "Pay off expensive debt", State: design.StopOpen, Note: "Two cards are left"},
		{ID: "tax", Name: "Use the tax room", State: design.StopUnclear},
	})
	var opened string
	s := showpiece(t, design.ShowpieceOpts{Picture: design.PathPicture(stops, here.Get), Choose: func(id string) { opened = id }})
	slider := s.Find("slider", "Rent takes most of it")
	says := func() string { text, _ := slider.Attr("aria-valuetext"); return text }
	if got := says(); got != "Step 2 of 3: Pay off expensive debt, Open. Two cards are left" {
		t.Errorf("at rest it says %q", got)
	}
	slider.KeyDown("ArrowRight")
	slider.KeyDown("Enter")
	s.Flush()
	if got := says(); got != "Step 3 of 3: Use the tax room, Cannot be judged yet" || opened != "tax" {
		t.Errorf("it says %q and opens %q", got, opened)
	}
	slider.KeyDown("Escape")
	here.Set("tax")
	s.Flush()
	if n := len(s.QueryAll(`[data-here="true"]`)); n != 1 {
		t.Errorf("%d present stops", n)
	}
}
