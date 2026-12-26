// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/testkit"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
)

func TestTitleInBarStaysInFlowAtLargeTextAndClips(t *testing.T) {
	rendered := strings.ReplaceAll(css.RenderGlobalCSS(titleInBar()), " ", "")
	for _, want := range []string{
		`:not(:has([data-large-text="true"]))`,
		`max-inline-size:max(0px,calc(100vw-var(--fw-size-nav-rail)-var(--fw-size-table)))`,
		`overflow:hidden`,
	} {
		if !strings.Contains(rendered, want) {
			t.Errorf("titleInBar missing %s in:\n%s", want, rendered)
		}
	}
	safe := strings.ReplaceAll(css.RenderGlobalCSS(safeAreaRules()), " ", "")
	if !strings.Contains(safe, `:not(:has([data-large-text="true"]))[data-page]>header>h1`) {
		t.Errorf("safeAreaRules barTitle missing large-text exclusion in:\n%s", safe)
	}
}

func TestDrawerSwapFocusesFirstFormField(t *testing.T) {
	key := rx.New("")
	dom := testkit.Mount(t, func(ctx context.Context) h.Node {
		ctx = Provide(ctx, &Runtime{Commits: rx.New(uint64(0))})
		return Drawer(ctx, DrawerOpts{
			Key:   key.Get,
			Title: func(string) kit.Text { return kit.Lit("Item") },
			Close: func() { key.Set("") },
			Body: func(ctx context.Context, k string, _ func()) h.Node {
				if k == "edit" {
					return h.Form(h.Input(h.ID("swap-input"), h.Type("text")))
				}
				return h.Div(h.Data("record", ""), h.Button(h.ID("open-edit"), h.T("Edit")))
			},
		})
	})
	dom.Flush()
	key.Set("view")
	dom.Flush()
	key.Set("edit")
	for range 100 {
		dom.Flush()
		if dom.FocusedID() == "swap-input" {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("after drawer swap focused %q, want %q", dom.FocusedID(), "swap-input")
}
