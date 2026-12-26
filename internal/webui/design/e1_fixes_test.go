// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/testkit"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
)

func TestTitleInBarStaysInFlowAtLargeTextAndClips(t *testing.T) {
	rendered := strings.ReplaceAll(css.RenderGlobalCSS(titleInBar()), " ", "")
	for _, want := range []string{
		`:not(:has([data-large-text="true"]))`,
		`max-inline-size:max(0px,calc(100vw-var(--fw-size-nav-rail)-var(--bar-end,var(--fw-size-table))-var(--fw-space-lg)-var(--fw-gutter-site)-var(--fw-space-md)-var(--fw-space-sm)))`,
		`max-inline-size:max(0px,calc(100vw-var(--fw-size-nav-rail-slim)-var(--bar-end,var(--fw-size-table))-var(--fw-space-lg)-var(--fw-gutter-site)-var(--fw-space-md)-var(--fw-space-sm)))`,
		`[data-title-text]{min-inline-size:0;overflow:hidden;text-overflow:ellipsis;white-space:nowrap`,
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
	mux := router.New()
	mux.Handle("/t", func(context.Context, *router.Context) h.Node { return h.H1(titleStyle.Sheet(), h.T("Accounts")) })
	titleCSS := strings.ReplaceAll(testkit.RenderSSR(t, app.New(mux), "/t").CSS, " ", "")
	if !strings.Contains(titleCSS, "min-width:min(100%,min-content)") {
		t.Errorf("titleStyle missing min-width: min(100%%, min-content) in:\n%s", titleCSS)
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

func TestConfirmOnlyDrawerFocusesFirstButton(t *testing.T) {
	key := rx.New("")
	dom := testkit.Mount(t, func(ctx context.Context) h.Node {
		ctx = Provide(ctx, &Runtime{Commits: rx.New(uint64(0))})
		return Drawer(ctx, DrawerOpts{
			Key:   key.Get,
			Title: func(string) kit.Text { return kit.Lit("Delete file") },
			Close: func() { key.Set("") },
			Body: func(context.Context, string, func()) h.Node {
				return h.Div(
					h.P(h.T("Delete this file?")),
					h.Button(h.ID("keep-it"), h.T("Keep it")),
					h.Button(h.ID("delete-it"), h.T("Delete")),
				)
			},
		})
	})
	dom.Flush()
	key.Set("confirm")
	for range 100 {
		dom.Flush()
		if dom.FocusedID() == "keep-it" {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("confirm-only drawer focused %q, want %q", dom.FocusedID(), "keep-it")
}
