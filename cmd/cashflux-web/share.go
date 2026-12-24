// SPDX-License-Identifier: MIT

//go:build js && wasm

package main

import (
	"context"
	"encoding/json"
	"errors"
	"syscall/js"

	"github.com/monstercameron/CashFlux/internal/webui/pages/documents"
)

const (
	shareCacheName   = "cashflux-web-share"
	sharePendingPath = "/pending.json"
)

type pendingShare struct {
	Files []struct {
		ID   string `json:"id"`
		Name string `json:"name"`
		MIME string `json:"mime"`
		Size int64  `json:"size"`
	} `json:"files"`
	Refused []documents.SharedRefusal `json:"refused"`
}

// readShared reads files saved by cmd/cashflux-web/sw.js on POST /documents?share=1.
// Nothing is deleted until the returned Clear function is called, so a locked app or
// an account-less household leaves the shared files waiting on this device.
func readShared(ctx context.Context) (documents.SharedBatch, error) {
	caches := js.Global().Get("caches")
	if !caches.Truthy() {
		return documents.SharedBatch{}, nil
	}
	has, err := awaitValue(ctx, caches.Call("has", shareCacheName))
	if err != nil || !has.Bool() {
		return documents.SharedBatch{}, err
	}
	cache, err := awaitValue(ctx, caches.Call("open", shareCacheName))
	if err != nil {
		return documents.SharedBatch{}, err
	}
	metaResp, err := awaitValue(ctx, cache.Call("match", sharePendingPath))
	if err != nil || !metaResp.Truthy() {
		return documents.SharedBatch{}, err
	}
	rawMeta, err := awaitValue(ctx, metaResp.Call("text"))
	if err != nil {
		return documents.SharedBatch{}, err
	}
	var pending pendingShare
	if err := json.Unmarshal([]byte(rawMeta.String()), &pending); err != nil {
		return documents.SharedBatch{}, err
	}
	out := documents.SharedBatch{
		Refused: pending.Refused,
		Clear: func(ctx context.Context) error {
			_, err := awaitValue(ctx, caches.Call("delete", shareCacheName))
			return err
		},
	}
	for _, entry := range pending.Files {
		resp, err := awaitValue(ctx, cache.Call("match", "/file-"+entry.ID))
		if err != nil {
			return documents.SharedBatch{}, err
		}
		if !resp.Truthy() {
			out.Refused = append(out.Refused, documents.SharedRefusal{Code: "damaged", Name: entry.Name})
			continue
		}
		buf, err := awaitValue(ctx, resp.Call("arrayBuffer"))
		if err != nil {
			out.Refused = append(out.Refused, documents.SharedRefusal{Code: "damaged", Name: entry.Name})
			continue
		}
		bytesVal := js.Global().Get("Uint8Array").New(buf)
		data := make([]byte, bytesVal.Get("length").Int())
		js.CopyBytesToGo(data, bytesVal)
		out.Files = append(out.Files, documents.SharedFile{Name: entry.Name, MIME: entry.MIME, Data: data})
	}
	return out, nil
}

func awaitValue(ctx context.Context, promise js.Value) (js.Value, error) {
	if !promise.Truthy() || promise.Get("then").Type() != js.TypeFunction {
		return promise, nil
	}
	done := make(chan js.Value, 1)
	fail := make(chan error, 1)
	ok := js.FuncOf(func(_ js.Value, args []js.Value) any {
		if len(args) > 0 {
			done <- args[0]
		} else {
			done <- js.Undefined()
		}
		return nil
	})
	bad := js.FuncOf(func(_ js.Value, args []js.Value) any {
		msg := "storage request failed"
		if len(args) > 0 && args[0].Truthy() {
			if text := args[0].Get("message"); text.Type() == js.TypeString && text.String() != "" {
				msg = text.String()
			}
		}
		fail <- errors.New(msg)
		return nil
	})
	defer ok.Release()
	defer bad.Release()
	promise.Call("then", ok, bad)
	select {
	case v := <-done:
		return v, nil
	case err := <-fail:
		return js.Undefined(), err
	case <-ctx.Done():
		return js.Undefined(), ctx.Err()
	}
}
