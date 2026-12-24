// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package stopgap

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/web/device"
)

// FetchText fetches a same-origin text resource in the browser. Off the browser it is unavailable.
func FetchText(context.Context, string) ([]byte, error) {
	return nil, device.ErrUnavailable
}
