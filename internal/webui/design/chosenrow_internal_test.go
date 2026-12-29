// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design

import (
	"context"
	"regexp"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/testkit"
)

// The button that takes a long name out of a form stood beyond the edge of a phone of 320 px.
func TestALongNameThatWasChosenBreaks(t *testing.T) {
	mux := router.New()
	mux.Handle("/t", func(context.Context, *router.Context) h.Node { return chosenRow(h.T("Donaudampfschifffahrt")) })
	page := testkit.RenderSSR(t, app.New(mux), "/t")
	class := regexp.MustCompile(`<div class="([^"]*)"[^>]*>(?:<!--[^>]*-->)?Donau`).FindStringSubmatch(page.HTML)
	if class == nil {
		t.Fatalf("there is no row in %s", page.HTML)
	}
	for _, name := range strings.Fields(class[1]) {
		if _, rule, _ := strings.Cut(page.CSS, "."+name+"{"); strings.Contains(strings.SplitN(rule, "}", 2)[0], "overflow-wrap:anywhere") {
			return
		}
	}
	t.Error("a name in one long word does not break in the row")
}
