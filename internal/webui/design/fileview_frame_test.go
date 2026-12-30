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
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/testkit"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
)

// TestFileViewFrameReservesAspectRatio pins R7-13-6: FileView's loading and loaded states share a
// fixed-aspect-ratio frame so Details below a picture never shifts when the image decodes.
func TestFileViewFrameReservesAspectRatio(t *testing.T) {
	mux := router.New()
	mux.Handle("/t", func(context.Context, *router.Context) h.Node {
		return h.Div(fileFrameStyle.Sheet(), h.Img(pictureStyle.Sheet()))
	})
	sheetCSS := strings.ReplaceAll(testkit.RenderSSR(t, app.New(mux), "/t").CSS, " ", "")
	if !strings.Contains(sheetCSS, "aspect-ratio:4/3") {
		t.Errorf("fileFrameStyle missing aspect-ratio: 4/3:\n%s", sheetCSS)
	}
	if !strings.Contains(sheetCSS, "object-fit:contain") {
		t.Errorf("pictureStyle missing object-fit: contain:\n%s", sheetCSS)
	}
}

// TestEditorInitialSaysRendersOnFirstFrame pins R7-13-6: seeding InitialSays shows the preview text
// immediately on frame 1 even while the live Says query is still in flight, keeping the buttons
// below from shifting.
func TestEditorInitialSaysRendersOnFirstFrame(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	type draft struct{ Note string }
	mux := router.New()
	mux.Handle("/t", func(ctx context.Context, _ *router.Context) h.Node {
		return Editor(ctx, EditorOpts[draft]{
			Initial:   draft{Note: "Emergency"},
			SaveLabel: kit.Lit("Set aside"),
			Save:      func(context.Context, draft) (kernel.Receipt, error) { return kernel.Receipt{}, nil },
			Fields: func(m *validate.TypedForm[draft]) []widgets.FormField[draft] {
				return []widgets.FormField[draft]{
					TextInput(m, widgets.Field{Name: "note", Label: kit.Lit("Note")},
						func(d draft) string { return d.Note }, func(d *draft, v string) { d.Note = v }),
				}
			},
			InitialSays: []Sentence{Say("Checking goes from $1,000 to $800.")},
			Says: func(ctx context.Context, _ draft) ([]Sentence, error) {
				select {
				case <-release:
					return []Sentence{Say("Checking goes from $1,000 to $800.")}, nil
				case <-ctx.Done():
					return nil, ctx.Err()
				}
			},
		})
	})
	ui := app.New(mux, app.WithSetup(func(ctx context.Context) context.Context {
		return Provide(ctx, &Runtime{Commits: rx.New(uint64(0))})
	}))
	env := testkit.New(t, testkit.WithApp(ui))
	dom := env.HydrateSSR("/t")
	env.Flush()
	if !strings.Contains(dom.Text(), "Checking goes from $1,000 to $800.") {
		t.Fatalf("expected InitialSays on first frame before async Says resolved, got %q", dom.Text())
	}
}
