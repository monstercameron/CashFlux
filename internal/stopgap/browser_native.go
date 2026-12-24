// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package stopgap

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/web/device"
)

// JSBlob implements h.PreviewSource. There is no blob off the browser.
func (blob) JSBlob() (any, bool) { return nil, false }

// Print has no window to open off the browser. See the version for it.
func Print(context.Context) error { return device.ErrUnavailable }
