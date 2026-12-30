// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design

import (
	"context"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/testkit"
)

// styled are the rules of a style as the browser gets them, without spaces.
func styled(t *testing.T, sheet css.Sheet) string {
	t.Helper()
	mux := router.New()
	mux.Handle("/t", func(context.Context, *router.Context) h.Node { return h.Span(sheet) })
	return strings.ReplaceAll(testkit.RenderSSR(t, app.New(mux), "/t").CSS, " ", "")
}

// On a phone "Dec" is wider than a day. Its cell grew with it, and the bar of the first day ran into the one
// of the second.
func TestTheNameOfAMonthDoesNotWidenItsDay(t *testing.T) {
	if got := styled(t, stripCell.Sheet()); !strings.Contains(got, "display:grid;grid-template-columns:minmax(0,1fr)") {
		t.Errorf("a day grows with what stands under it: %s", got)
	}
	if got := styled(t, stripUnder.Sheet()); !strings.Contains(got, "justify-self:center") {
		t.Errorf("the name of a month stands out on one side: %s", got)
	}
}

// A value that does not fit beside its name goes to the end of the next line, below the other values.
func TestTheValueOfAShareStaysAtTheEnd(t *testing.T) {
	if got := styled(t, shareValue.Sheet()); !strings.Contains(got, "margin-inline-start:auto") {
		t.Errorf("a value on a line of its own stands at the start: %s", got)
	}
}

// A button centres what is in it, so the picture of a theme with a long name stood higher than the others.
func TestThePicturesOfThemesStandInALine(t *testing.T) {
	got := strings.ReplaceAll(css.RenderGlobalCSS(galleryRules()), " ", "")
	if !strings.Contains(got, `[data-gallery="pictures"]>button{display:flex;align-items:start;`) {
		t.Errorf("the pictures are centred: %s", got)
	}
}
