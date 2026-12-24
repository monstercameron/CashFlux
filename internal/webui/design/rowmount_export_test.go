// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design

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

// StepLastRowMountForTest advances the most recently created rowMount by one slice.
func StepLastRowMountForTest() {
	if lastRowMountForTest != nil {
		lastRowMountForTest.step()
	}
}

// ExpandLastRowMountForTest expands all remaining rows on the most recently created rowMount.
func ExpandLastRowMountForTest() bool {
	if lastRowMountForTest == nil {
		return false
	}
	return lastRowMountForTest.expandAll()
}
