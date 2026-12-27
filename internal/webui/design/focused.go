// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design

import "github.com/monstercameron/GoWebFrameWerks/h"

// Outside of a browser nothing can be asked for the focus: the testkit of Werks ends a test that uses a
// selector such as ":focus" or ":checked". Internal tests may wire these hooks to testkit's FocusedID.
var (
	holdsFocus = func(*h.ElRef) bool { return false }
	hasFocus   = func(*h.ElRef) bool { return false }
	focusLost  = func(*h.ElRef) bool { return false }
)

func chosenIn(group *h.ElRef) *h.ElRef { return group.Find(`input[type="radio"][checked]`) }
