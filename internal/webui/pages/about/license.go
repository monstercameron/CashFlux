// SPDX-License-Identifier: MIT

package about

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"
)

// license is the file LICENSE, one entry for each paragraph. It is not a message of the catalogue,
// because a translation of it would not be the license.
var license = []string{
	"MIT License",
	"Copyright (c) 2026 Earl Cameron",
	"Permission is hereby granted, free of charge, to any person obtaining a copy " +
		`of this software and associated documentation files (the "Software"), to deal ` +
		"in the Software without restriction, including without limitation the rights " +
		"to use, copy, modify, merge, publish, distribute, sublicense, and/or sell " +
		"copies of the Software, and to permit persons to whom the Software is " +
		"furnished to do so, subject to the following conditions:",
	"The above copyright notice and this permission notice shall be included in all " +
		"copies or substantial portions of the Software.",
	`THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR ` +
		"IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY, " +
		"FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE " +
		"AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER " +
		"LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM, " +
		"OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE " +
		"SOFTWARE.",
}

func licenseText(ctx context.Context) h.Node {
	var paragraphs []func(context.Context) h.Node
	for _, paragraph := range license {
		paragraphs = append(paragraphs, func(context.Context) h.Node {
			return h.P(ds.Prose, h.Lang("en"), h.T(paragraph))
		})
	}
	return widgets.Stack(ctx, widgets.StackOpts{Items: paragraphs})
}
