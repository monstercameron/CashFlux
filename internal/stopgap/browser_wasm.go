// SPDX-License-Identifier: MIT

//go:build js && wasm

package stopgap

import "syscall/js"

// JSBlob implements h.PreviewSource.
func (b blob) JSBlob() (any, bool) {
	constructor := js.Global().Get("Blob")
	if constructor.Type() != js.TypeFunction {
		return nil, false
	}
	bytes := js.Global().Get("Uint8Array").New(len(b.data))
	js.CopyBytesToJS(bytes, b.data)
	return constructor.New([]any{bytes}, map[string]any{"type": b.kind}), true
}
