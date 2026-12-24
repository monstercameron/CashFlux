// SPDX-License-Identifier: MIT

//go:build js && wasm

package stopgap

import (
	"context"
	"syscall/js"

	"github.com/monstercameron/GoWebFrameWerks/web/device"
)

// A picture is encoded with goodQuality, and once more with lowerQuality when it then has more than
// enoughBytes.
const (
	goodQuality  = 0.85
	lowerQuality = 0.7
	enoughBytes  = 600 << 10
)

func smaller(ctx context.Context, kind string, data []byte, longest int) ([]byte, error) {
	window := js.Global()
	if window.Get("createImageBitmap").Type() != js.TypeFunction || window.Get("document").Type() != js.TypeObject {
		return nil, device.ErrUnavailable
	}
	source, ok := blob{kind: kind, data: data}.JSBlob()
	if !ok {
		return nil, device.ErrUnavailable
	}
	bitmap, err := decoded(ctx, source, data, longest)
	if err != nil {
		return nil, err
	}
	canvas := window.Get("document").Call("createElement", "canvas")
	defer func() { // gives the memory back now and not when somebody tidies up
		canvas.Set("width", 0)
		canvas.Set("height", 0)
	}()
	drawn := drawOn(canvas, bitmap, longest)
	bitmap.Call("close")
	if !drawn {
		return nil, ErrPicture
	}
	out, err := encoded(ctx, canvas, goodQuality)
	if err == nil && len(out) > enoughBytes {
		out, err = encoded(ctx, canvas, lowerQuality)
	}
	return out, err
}

// decoded has the browser decode a picture and turn it upright. When the measures of a large one are
// known, it is made smaller on the way, so that it is never in memory in full. They are those before
// turning, so the side that is asked for may be the shorter one, and drawOn does the rest.
func decoded(ctx context.Context, source any, data []byte, longest int) (js.Value, error) {
	options := map[string]any{"imageOrientation": "from-image"}
	if width, height := measures(data); min(width, height) > longest {
		options["resizeWidth"], options["resizeQuality"] = longest, "high"
	}
	return settled(ctx, func(done, failed js.Func) {
		js.Global().Call("createImageBitmap", source, options).Call("then", done, failed)
	}, func(late js.Value) { late.Call("close") })
}

func drawOn(canvas, bitmap js.Value, longest int) bool {
	width, height := fitted(bitmap.Get("width").Int(), bitmap.Get("height").Int(), longest)
	canvas.Set("width", width)
	canvas.Set("height", height)
	paper := canvas.Call("getContext", "2d")
	if !paper.Truthy() {
		return false
	}
	paper.Set("fillStyle", "white") // a JPEG has nothing that can be seen through
	paper.Call("fillRect", 0, 0, width, height)
	paper.Set("imageSmoothingQuality", "high")
	paper.Call("drawImage", bitmap, 0, 0, width, height)
	return true
}

func encoded(ctx context.Context, canvas js.Value, quality float64) ([]byte, error) {
	file, err := settled(ctx, func(done, _ js.Func) { canvas.Call("toBlob", done, "image/jpeg", quality) }, nil)
	if err != nil {
		return nil, err
	}
	buffer, err := settled(ctx, func(done, failed js.Func) { file.Call("arrayBuffer").Call("then", done, failed) }, nil)
	if err != nil {
		return nil, err
	}
	bytes := js.Global().Get("Uint8Array").New(buffer)
	out := make([]byte, bytes.Length())
	js.CopyBytesToGo(out, bytes)
	return out, nil
}

// settled waits for the answer of something the browser does by itself, and fails with ErrPicture when
// there is none. When ctx ends first, nobody waits any more, and late gets an answer that still comes.
func settled(ctx context.Context, start func(done, failed js.Func), late func(js.Value)) (js.Value, error) {
	answers := make(chan js.Value, 1)
	var done, failed js.Func
	answer := func(good bool) js.Func {
		return js.FuncOf(func(_ js.Value, args []js.Value) any {
			done.Release()
			failed.Release()
			if good && len(args) > 0 {
				answers <- args[0]
			} else {
				answers <- js.Null()
			}
			return nil
		})
	}
	done, failed = answer(true), answer(false)
	start(done, failed)
	select {
	case value := <-answers:
		if !value.Truthy() {
			return js.Value{}, ErrPicture
		}
		return value, nil
	case <-ctx.Done():
		go func() {
			if value := <-answers; late != nil && value.Truthy() {
				late(value)
			}
		}()
		return js.Value{}, ctx.Err()
	}
}
