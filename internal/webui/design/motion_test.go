// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design

import (
	"context"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/graphics"
)

// A page writes itself when somebody opens it, and stands still on the way back and when it only changes
// what it shows.
func TestAPageWritesItselfWhenItIsOpened(t *testing.T) {
	ctx, owner := rx.NewRootContext(t.Context())
	defer owner.Dispose()
	ctx, _ = withMotions(ctx)
	m, _ := rx.Use(ctx, motionsKey)
	built := 0
	draw := func(ctx context.Context, _ *router.Context) h.Node {
		built++
		arrive(rx.Provide(ctx, motionsKey, m))
		return h.T("page")
	}
	mux := router.New()
	mux.Handle("/", draw)
	mux.Handle("/reports", draw)
	rc := mux.Bind(ctx, "/", nil)
	first, err := mux.Resolve(router.WithContext(ctx, rc), "/")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := first.Render(ctx); err != nil {
		t.Fatal(err)
	}
	for _, s := range []struct {
		name  string
		do    func()
		fresh bool
	}{
		{"the first page", func() {}, true},
		{"a link", func() { rc.Navigate("/reports") }, true},
		{"back", rc.Back, false},
		{"forward", rc.Forward, false},
		{"another link", func() { rc.Navigate("/") }, true},
	} {
		before := built
		if s.do(); s.name != "the first page" && built == before {
			t.Fatalf("%s: no page was built", s.name)
		}
		if got := m.visit.get().first("figure"); got != s.fresh {
			t.Errorf("%s: it writes itself: %v, want %v", s.name, got, s.fresh)
		}
		if m.visit.get().first("figure") {
			t.Errorf("%s: it writes itself twice", s.name)
		}
	}

	// The same page with another frame, as after a change of its view.
	draw(router.WithContext(ctx, rc), rc)
	if m.visit.get().first("figure") {
		t.Error("a page that stays writes itself again")
	}
}

// The curve bends each step, so that a stamp comes down, gives way and stands as it is drawn.
func TestEachStepOfAMovementHasTheCurve(t *testing.T) {
	frames := []graphics.Keyframe{{"scale": "1.9"}, {"scale": "0.96"}, {"scale": "1"}}
	got := movement{wait: time.Second, time: time.Second, ease: "ease-in", frames: frames}.eased()
	if len(got) != len(frames) {
		t.Fatalf("%d steps became %d", len(frames), len(got))
	}
	for i, frame := range got {
		if frame["easing"] != "ease-in" || frame["scale"] != frames[i]["scale"] {
			t.Errorf("step %d is %v", i, frame)
		}
		if _, changed := frames[i]["easing"]; changed {
			t.Error("the frames of the caller were changed")
		}
	}
}
