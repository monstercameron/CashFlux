// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design

import (
	"context"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/testkit"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"
)

func TestFileTriggerAccessibleName(t *testing.T) {
	for _, tc := range []struct {
		name string
		text kit.Text
		want string
	}{
		{"named", kit.Lit("Receipt.png"), "Open Receipt.png"},
		{"blank", kit.Lit("  "), "Open picture"},
		{"empty", kit.Text{}, "Open picture"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mux := router.New()
			mux.Handle("/t", func(ctx context.Context, _ *router.Context) h.Node {
				viewer := widgets.NewLightbox(ctx, widgets.LightboxOpts{
					Common: kit.Common{ID: "full-r1"},
					Images: []widgets.LightboxImage{{
						Alt:  tc.text,
						Load: func(context.Context) (h.PreviewURL, error) { return h.PreviewURL{}, nil },
					}},
				})
				return fileTrigger(ctx, viewer, tc.text, h.PreviewURL{}, nil)
			})
			ui := app.New(mux, app.WithSetup(func(ctx context.Context) context.Context {
				bundle := i18n.NewBundle("en")
				bundle.AddCatalog("en", copyWords)
				return Provide(i18n.WithBundle(ctx, bundle), &Runtime{Commits: rx.New(uint64(0))})
			}))
			dom := testkit.New(t, testkit.WithApp(ui)).HydrateSSR("/t")
			btns := dom.QueryAll(`button[aria-haspopup="dialog"]`)
			if len(btns) != 1 {
				t.Fatalf("found %d lightbox trigger buttons, want 1", len(btns))
			}
			got, _ := btns[0].Attr("aria-label")
			if got != tc.want {
				t.Errorf("button aria-label = %q, want %q", got, tc.want)
			}
			imgs := dom.QueryAll(`button[aria-haspopup="dialog"] img`)
			if len(imgs) != 1 {
				t.Fatalf("found %d thumbnail images, want 1", len(imgs))
			}
			alt, hasAlt := imgs[0].Attr("alt")
			if !hasAlt || alt != "" {
				t.Errorf("thumbnail img alt = %q (present=%v), want empty string", alt, hasAlt)
			}
		})
	}
}
