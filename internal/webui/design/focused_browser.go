// SPDX-License-Identifier: MIT

//go:build js && wasm

package design

import "github.com/monstercameron/GoWebFrameWerks/h"

// holdsFocus reports whether something in el has the focus, and hasFocus whether el itself has it.
func holdsFocus(el *h.ElRef) bool { return el.Find(":focus").IsConnected() }

func hasFocus(el *h.ElRef) bool { return el.Closest(":focus").IsConnected() }

// chosenIn is the chosen radio button of a group.
func chosenIn(group *h.ElRef) *h.ElRef { return group.Find(`input[type="radio"]:checked`) }
