// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package stopgap

import "context"

// smaller changes nothing off the browser. It is there so that pages can be tested.
func smaller(_ context.Context, _ string, data []byte, _ int) ([]byte, error) { return data, nil }
