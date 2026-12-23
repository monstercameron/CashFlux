// SPDX-License-Identifier: MIT

//go:build !preview

package admin

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
)

// exampleNote is only there in previews, like the server it speaks of.
func exampleNote(context.Context) h.Node { return h.Fragment() }
