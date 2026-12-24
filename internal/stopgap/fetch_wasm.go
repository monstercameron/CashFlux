// SPDX-License-Identifier: MIT

//go:build js && wasm

package stopgap

import (
	"context"
	"fmt"
	"syscall/js"
)

type fetchResult struct {
	text string
	err  error
}

// FetchText loads a same-origin text resource via browser fetch so service-worker caches are used.
// Keeps syscall/js out of internal/webui until GoWebFrameWerks provides a same-origin fetch helper.
func FetchText(ctx context.Context, url string) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	fetchFn := js.Global().Get("fetch")
	if fetchFn.Type() != js.TypeFunction {
		return nil, fmt.Errorf("fetch unavailable")
	}
	opts := js.Global().Get("Object").New()
	opts.Set("credentials", "same-origin")
	ch := make(chan fetchResult, 1)

	var onOK, onFail, onText, onTextFail js.Func
	release := func() {
		onOK.Release()
		onFail.Release()
		if onText.Truthy() {
			onText.Release()
		}
		if onTextFail.Truthy() {
			onTextFail.Release()
		}
	}
	onFail = js.FuncOf(func(_ js.Value, args []js.Value) any {
		msg := "request failed"
		if len(args) > 0 && args[0].Truthy() {
			msg = args[0].Call("toString").String()
		}
		ch <- fetchResult{err: fmt.Errorf("%s", msg)}
		return nil
	})
	onOK = js.FuncOf(func(_ js.Value, args []js.Value) any {
		resp := args[0]
		if !resp.Get("ok").Bool() {
			ch <- fetchResult{err: fmt.Errorf("HTTP %d", resp.Get("status").Int())}
			return nil
		}
		onText = js.FuncOf(func(_ js.Value, tArgs []js.Value) any {
			ch <- fetchResult{text: tArgs[0].String()}
			return nil
		})
		onTextFail = js.FuncOf(func(_ js.Value, tArgs []js.Value) any {
			msg := "could not read response"
			if len(tArgs) > 0 && tArgs[0].Truthy() {
				msg = tArgs[0].Call("toString").String()
			}
			ch <- fetchResult{err: fmt.Errorf("%s", msg)}
			return nil
		})
		resp.Call("text").Call("then", onText, onTextFail)
		return nil
	})
	fetchFn.Invoke(url, opts).Call("then", onOK, onFail)

	select {
	case res := <-ch:
		release()
		if res.err != nil {
			return nil, res.err
		}
		return []byte(res.text), nil
	case <-ctx.Done():
		go func() {
			<-ch
			release()
		}()
		return nil, ctx.Err()
	}
}
