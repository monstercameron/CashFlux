// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design

import (
	"context"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/testkit"
)

// With large text on a small phone "Conservar" was wider than its frame and made the page scroll sideways.
func TestTheWordOfASwipeKeepsItsFrame(t *testing.T) {
	mux := router.New()
	mux.Handle("/t", func(context.Context, *router.Context) h.Node { return h.Div(swipeWord.Sheet(), h.T("Conservar")) })
	if sheet := strings.ReplaceAll(testkit.RenderSSR(t, app.New(mux), "/t").CSS, " ", ""); !strings.Contains(sheet, "max-width:45%;min-width:min-content") {
		t.Errorf("the frame can be narrower than its word:\n%s", sheet)
	}
}
