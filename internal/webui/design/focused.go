// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design

import "github.com/monstercameron/GoWebFrameWerks/h"

// Outside of a browser nothing can be asked for the focus: the testkit of Werks ends a test that uses a
// selector such as ":focus" or ":checked".
func holdsFocus(*h.ElRef) bool { return false }

func hasFocus(*h.ElRef) bool { return false }

func focusLost(*h.ElRef) bool { return false }

func chosenIn(group *h.ElRef) *h.ElRef { return group.Find(`input[type="radio"][checked]`) }
