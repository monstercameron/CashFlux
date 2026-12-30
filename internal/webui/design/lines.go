// SPDX-License-Identifier: MIT

package design

import (
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
)

// Lines is a note as somebody typed it, with its line breaks.
func Lines(text string) h.Node {
	var out []h.Item
	for i, line := range strings.Split(text, "\n") {
		if i > 0 {
			out = append(out, h.Br())
		}
		out = append(out, h.T(line))
	}
	return h.Div(out...)
}
