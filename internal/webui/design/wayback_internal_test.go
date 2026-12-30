// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design

import (
	"net/url"
	"slices"
	"testing"
)

// The addresses that a page has been at have to be the ones that Back of the browser goes through, or a form would
// lead out of the app.
func TestWayBackKnowsWhatIsBehind(t *testing.T) {
	w := &WayBack{kind: func(words url.Values) DrawerKind {
		switch {
		case words.Has("edit"):
			return FormDrawer
		case words.Has("open"):
			return ReadingDrawer
		}
		return NoDrawer
	}}
	for _, step := range []struct {
		at   string
		been []string
	}{
		{"/a?", []string{"/a?"}},
		{"/a?open=x", []string{"/a?", "/a?open=x"}},
		{"/a?edit=x", []string{"/a?", "/a?open=x", "/a?edit=x"}},
		{"/a?edit=x", []string{"/a?", "/a?open=x", "/a?edit=x"}}, // the page was drawn again
		{"/a?open=x", []string{"/a?", "/a?open=x"}},
		{"/a?", []string{"/a?"}},
	} {
		if w.arrive(step.at); !slices.Equal(w.been, step.been) {
			t.Fatalf("at %s it knows %v, want %v", step.at, w.been, step.been)
		}
	}
	for name, been := range map[string][]string{
		"opened by its address": {"/a?edit=x"}, "opened from the page": {"/a?open=x", "/a?", "/a?edit=x"},
	} {
		if w.been = been; w.Go() {
			t.Errorf("a form %s leads to a drawer", name)
		}
	}
}
