// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"context"
	"errors"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// The menu as somebody arranged it must be there in the first drawing, not a moment later.
func TestReadNowHasItInTheFirstDrawing(t *testing.T) {
	for name, c := range map[string]struct {
		err  error
		want bool
	}{"there": {want: true}, "refused": {err: errors.New("locked")}} {
		t.Run(name, func(t *testing.T) {
			var got string
			var there bool
			draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
				data := design.ReadNow(ctx, func(context.Context) (string, error) { return "arranged", c.err })
				got, there = data.Get(rx.Untracked())
				return h.P(h.T("A page"))
			})
			if there != c.want || there && got != "arranged" {
				t.Errorf("the first drawing has %q, %v", got, there)
			}
		})
	}
}
