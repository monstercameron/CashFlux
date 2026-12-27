// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"context"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"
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

// R7-7-5: PathPicture shows stop names only once columns are wide enough for whole words (60rem),
// without hyphens: auto or overflow-wrap: anywhere breaking ordinary words.
func TestPathNamesShowFrom60RemWithoutHyphens(t *testing.T) {
	stops := rx.Const([]design.PathStop{
		{ID: "deductibles", Name: "Cover your insurance deductibles", State: design.StopOpen},
		{ID: "debt", Name: "Pay off expensive debt", State: design.StopOpen},
	})
	rules := rulesOf(t, func(ctx context.Context) h.Node {
		return design.Showpiece(ctx, design.ShowpieceOpts{ID: "plan", Picture: design.PathPicture(stops, rx.Const("deductibles"))})
	})
	base := rules(`<span[^>]*data-path-name[^>]*>`, "@layer fw-base")
	if strings.Contains(base, "hyphens:auto") || strings.Contains(base, "overflow-wrap:anywhere") {
		t.Errorf("pathName must not use hyphens:auto or overflow-wrap:anywhere, got %q", base)
	}
	at44 := rules(`<span[^>]*data-path-name[^>]*>`, "@container (min-width: 44rem)")
	if strings.Contains(at44, "display:block") {
		t.Errorf("pathName must not show at 44rem (words break at 768/1024px), got %q", at44)
	}
	at60 := rules(`<span[^>]*data-path-name[^>]*>`, "@container (min-width: 60rem)")
	if !strings.Contains(at60, "display:block") {
		t.Errorf("pathName must show from 60rem, got %q", at60)
	}
}
