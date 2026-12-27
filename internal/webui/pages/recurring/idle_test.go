// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package recurring

import (
	"context"
	"errors"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/rx"
)

// What is not on the screen yet waits for the browser, and is not loaded for a page that was left. What an
// open drawer shows is loaded at once.
func TestAfterTheAnswer(t *testing.T) {
	left, leave := context.WithCancel(t.Context())
	leave()
	for _, tt := range []struct {
		name  string
		ctx   context.Context
		shown bool
		want  error
	}{{"a page that is open", t.Context(), false, nil}, {"a page that was left", left, false, context.Canceled}, {"an open drawer", left, true, nil}} {
		shown := func(*rx.Track) bool { return tt.shown }
		if got := afterTheAnswer(tt.ctx, shown); !errors.Is(got, tt.want) {
			t.Errorf("%s: %v, want %v", tt.name, got, tt.want)
		}
	}
}
