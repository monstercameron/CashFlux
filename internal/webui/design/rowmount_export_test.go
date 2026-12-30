// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design

import (
	"context"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"
)

// SetRowMountPaceForTest overrides rowMountPace during a unit test and returns a restore function.
func SetRowMountPaceForTest(initial, step int) func() {
	prevPace := rowMountPace
	prevLast := lastRowMountForTest
	rowMountPace = mountPace{initial: initial, step: step}
	return func() {
		rowMountPace = prevPace
		lastRowMountForTest = prevLast
	}
}

// SetRestForTest sets how long atRest waits, and what is near the window.
func SetRestForTest(idle time.Duration, near rx.Getter[bool]) func() {
	prevPace, prevNear := rowMountPace, isNear
	rowMountPace.idleDelay = idle
	isNear = func(context.Context, *h.ElRef, string) rx.Getter[bool] { return near }
	return func() { rowMountPace, isNear = prevPace, prevNear }
}

// StepLastRowMountForTest advances the most recently created rowMount by one slice.
func StepLastRowMountForTest() {
	if lastRowMountForTest != nil {
		lastRowMountForTest.step()
	}
}

// SetRowHeightMeasurerForTest overrides how rowMount measures mounted row height during a unit test.
func SetRowHeightMeasurerForTest(fn func(mounted int) float64) func() {
	prev := measureRowHeightFn
	measureRowHeightFn = func(_ *h.ElRef, mounted int) float64 { return fn(mounted) }
	return func() { measureRowHeightFn = prev }
}

// ExpandLastRowMountForTest expands all remaining rows on the most recently created rowMount.
func ExpandLastRowMountForTest() bool {
	if lastRowMountForTest == nil {
		return false
	}
	return lastRowMountForTest.expandAll()
}
