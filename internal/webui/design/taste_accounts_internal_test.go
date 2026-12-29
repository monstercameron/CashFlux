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

func globalText(t *testing.T) string {
	mux := router.New()
	mux.Handle("/t", func(context.Context, *router.Context) h.Node { return h.Div() })
	return strings.ReplaceAll(testkit.RenderSSR(t, app.New(mux, app.WithGlobalCSS(GlobalCSS(Theme())...)), "/t").CSS, " ", "")
}

// On a wide screen "Update balance", "Edit" and "Transactions" fill a line of a drawer as well, and More had the next
// one for itself.
func TestMoreStaysWithTheLastActionAtEveryWidth(t *testing.T) {
	for _, entry := range withMoreStyle.Sheet().StyleEntries() {
		if strings.Contains(entry.CSS, "contents") {
			t.Errorf("the last action and More can be on two lines: %s", entry.CSS)
		}
	}
}

// Nothing showed that the lines of a statement can be ticked until one of them was.
func TestALineToTickHasABox(t *testing.T) {
	if all := globalText(t); !strings.Contains(all, `[data-ticks][role="option"]>[aria-hidden]:first-child`) {
		t.Error("a line that is not ticked has no box")
	}
}

// The line "Step 2 of 3" touched what stands below it.
func TestTheLineOfAStepHasRoomBelowIt(t *testing.T) {
	if all := globalText(t); !strings.Contains(all, `div[data-compact="narrow"]{margin-block-end:var(--fw-space-sm)`) {
		t.Error("the line that names a step touches what is below it")
	}
}

// Next leads on and saves nothing that somebody would call finished, so it has no tick.
func TestAFormThatLeadsOnHasAnArrow(t *testing.T) {
	if all := globalText(t); !strings.Contains(all, `[data-goes-on]formbutton[type="submit"]`) {
		t.Error("a form that leads on has the tick of a form that saves")
	}
	for label, not := range map[string]string{"It does not add up": "Cancel", "Separate by currency": "Cancel"} {
		if got := actSign(label); got == nil || got == actSign(not) {
			t.Errorf("%q has the sign of %q or none", label, not)
		}
	}
}

// The button says "Delete" and the refusal of the kernel "deleted", but an open drawer said "removed", which is the
// word for what still exists somewhere else.
func TestARecordThatIsGoneWasDeleted(t *testing.T) {
	const gone = "It may have been deleted on another device."
	if got := Copy.Messages["web.gone.text"]; got != gone {
		t.Errorf("a drawer says %q", got)
	}
}

// An account with the longest name filled its drawer with the name.
func TestAHeadingOfADrawerIsShort(t *testing.T) {
	if all := globalText(t); !strings.Contains(all, `[role="dialog"]h2:first-child{display:-webkit-box;-webkit-box-orient:vertical;-webkit-line-clamp:3;overflow:hidden;padding-block-end:0.25em;margin-block-end:-0.25em`) {
		t.Error("a long name fills the drawer")
	}
}
