// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design

import (
	"context"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/rx"
)

// TestAStageIsDrawnWholeForAReturn shows that somebody who goes back to a place further down does not wait for
// the parts that come one after another.
func TestAStageIsDrawnWholeForAReturn(t *testing.T) {
	var draw func()
	browser := onReturn
	defer func() { onReturn = browser }()
	onReturn = func(_ context.Context, now func()) { draw = now }

	base, owner := rx.NewRootContext(context.Background())
	defer owner.Dispose()
	on := true
	last := NewStage(base, StageOptions{Initial: 1, Enabled: &on}).Ready(3)
	if last(rx.Untracked()) {
		t.Fatal("the last part is there at once")
	}
	if draw == nil {
		t.Fatal("the stage does not know that somebody goes back")
	}
	draw()
	if !last(rx.Untracked()) {
		t.Error("the last part still waits")
	}
}
