// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package stopgap

// JSBlob implements h.PreviewSource. There is no blob off the browser.
func (blob) JSBlob() (any, bool) { return nil, false }
