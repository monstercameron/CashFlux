// SPDX-License-Identifier: MIT

//go:build js && wasm

package main

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"syscall/js"
	"time"

	"github.com/monstercameron/CashFlux/internal/webui/pages/documents"
)

const (
	shareCacheName   = "cashflux-web-share"
	sharePendingPath = "/pending.json"
	shareLockName    = "cashflux:share"
	shareMaxAge      = 7 * 24 * time.Hour
	shareMaxRefused  = 20
)

type pendingShareFile struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	MIME    string `json:"mime"`
	Size    int64  `json:"size"`
	AddedAt int64  `json:"addedAt"`
}

type pendingShareRefusal struct {
	ID      string `json:"id"`
	Code    string `json:"code"`
	Name    string `json:"name"`
	AddedAt int64  `json:"addedAt"`
}

type pendingShare struct {
	Files   []pendingShareFile    `json:"files"`
	Refused []pendingShareRefusal `json:"refused"`
}

type browserSharedStore struct {
	save func(context.Context) error
}

func newSharedStore(save func(context.Context) error) documents.SharedStore {
	return browserSharedStore{save: save}
}

func (s browserSharedStore) Save(ctx context.Context) error {
	if s.save == nil {
		return nil
	}
	return s.save(ctx)
}

// WithLock runs fn under the shared cross-tab/service-worker Web Lock so two open windows never
// import the same waiting file and concurrent shares never lose updates to pending.json.
func (browserSharedStore) WithLock(ctx context.Context, fn func(context.Context) error) error {
	nav := js.Global().Get("navigator")
	if !nav.Truthy() {
		return fn(ctx)
	}
	locks := nav.Get("locks")
	if !locks.Truthy() || locks.Get("request").Type() != js.TypeFunction {
		return fn(ctx)
	}
	var innerErr error
	done := make(chan struct{}, 1)
	cb := js.FuncOf(func(js.Value, []js.Value) any {
		if ctx.Err() != nil {
			return js.Undefined()
		}
		var resolveFn, rejectFn js.Value
		exec := js.FuncOf(func(_ js.Value, args []js.Value) any {
			resolveFn, rejectFn = args[0], args[1]
			go func() {
				defer func() { done <- struct{}{} }()
				if err := fn(ctx); err != nil {
					innerErr = err
					rejectFn.Invoke(js.Global().Get("Error").New(err.Error()))
					return
				}
				resolveFn.Invoke()
			}()
			return nil
		})
		promise := js.Global().Get("Promise").New(exec)
		exec.Release()
		return promise
	})
	req := locks.Call("request", shareLockName, cb)
	settled := make(chan struct{}, 1)
	release := js.FuncOf(func(js.Value, []js.Value) any {
		settled <- struct{}{}
		return nil
	})
	req.Call("then", release, release)
	go func() {
		<-settled
		cb.Release()
		release.Release()
	}()
	_, err := awaitValue(ctx, req)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	select {
	case <-done:
		if innerErr != nil {
			return innerErr
		}
	default:
	}
	return err
}

// Has reports whether the share cache exists without creating one.
func (browserSharedStore) Has(ctx context.Context) (bool, error) {
	caches := js.Global().Get("caches")
	if !caches.Truthy() {
		return false, nil
	}
	has, err := awaitValue(ctx, caches.Call("has", shareCacheName))
	if err != nil {
		return false, err
	}
	return has.Bool(), nil
}

// Read returns waiting files and refusals from cashflux-web-share, pruning entries older than 7 days
// and deleting corrupt pending.json once so subsequent visits recover cleanly.
func (s browserSharedStore) Read(ctx context.Context) (documents.SharedBatch, error) {
	caches := js.Global().Get("caches")
	if !caches.Truthy() {
		return documents.SharedBatch{}, nil
	}
	has, err := s.Has(ctx)
	if err != nil || !has {
		return documents.SharedBatch{}, err
	}
	cache, err := awaitValue(ctx, caches.Call("open", shareCacheName))
	if err != nil {
		return documents.SharedBatch{}, err
	}
	metaResp, err := awaitValue(ctx, cache.Call("match", sharePendingPath))
	if err != nil {
		return documents.SharedBatch{}, err
	}
	if !metaResp.Truthy() {
		_, _ = awaitValue(ctx, caches.Call("delete", shareCacheName))
		return documents.SharedBatch{}, nil
	}
	rawMeta, err := awaitValue(ctx, metaResp.Call("text"))
	if ctx.Err() != nil {
		return documents.SharedBatch{}, ctx.Err() // the person left the page, which says nothing about the files
	}
	pending, ok := pendingShare{}, false
	if err == nil {
		pending, ok = parsePendingShare(rawMeta.String())
	}
	if !ok {
		_, _ = awaitValue(ctx, caches.Call("delete", shareCacheName))
		return documents.SharedBatch{Refused: []documents.SharedRefusal{{ID: "corrupt", Code: "corrupt"}}}, nil
	}
	now := time.Now().UnixMilli()
	old := func(added int64) bool { return added <= 0 || now-added > shareMaxAge.Milliseconds() }
	var out documents.SharedBatch
	var kept pendingShare
	changed := false
	refuse := func(refused pendingShareRefusal) {
		kept.Refused = append(kept.Refused, refused)
		out.Refused = append(out.Refused, documents.SharedRefusal{ID: refused.ID, Code: refused.Code, Name: refused.Name})
	}
	refuseFile := func(entry pendingShareFile, code string) {
		refuse(pendingShareRefusal{ID: code + "-" + entry.ID, Code: code, Name: entry.Name, AddedAt: now})
		changed = true
	}

	for _, entry := range pending.Files {
		if entry.ID == "" || old(entry.AddedAt) {
			if entry.ID != "" {
				_, _ = awaitValue(ctx, cache.Call("delete", "/file-"+entry.ID))
			}
			refuseFile(entry, "expired")
			continue
		}
		data, whole, err := sharedContents(ctx, cache, entry.ID)
		if err != nil {
			return documents.SharedBatch{}, err
		}
		if !whole {
			refuseFile(entry, "damaged")
			continue
		}
		kept.Files = append(kept.Files, entry)
		out.Files = append(out.Files, documents.SharedFile{ID: entry.ID, Name: entry.Name, MIME: entry.MIME, Data: data})
	}
	for _, refused := range pending.Refused {
		if refused.ID == "" || refused.Code == "" || old(refused.AddedAt) {
			changed = true
			continue
		}
		refuse(refused)
	}
	if more := len(kept.Refused) - shareMaxRefused; more > 0 {
		kept.Refused = kept.Refused[more:]
		changed = true
	}
	if changed {
		if err := writePendingShare(ctx, caches, cache, kept); err != nil {
			return documents.SharedBatch{}, err
		}
	}
	return out, nil
}

// sharedContents reads a waiting file. whole is false when it is gone or damaged.
func sharedContents(ctx context.Context, cache js.Value, id string) (data []byte, whole bool, err error) {
	resp, err := awaitValue(ctx, cache.Call("match", "/file-"+id))
	if err != nil || !resp.Truthy() {
		return nil, false, err
	}
	buf, err := awaitValue(ctx, resp.Call("arrayBuffer"))
	if err != nil {
		return nil, false, ctx.Err() // whoever left the page has not waited for the answer
	}
	bytes := js.Global().Get("Uint8Array").New(buf)
	data = make([]byte, bytes.Get("length").Int())
	js.CopyBytesToGo(data, bytes)
	return data, true, nil
}

// Remove deletes only the handled file and refusal entries, re-reading pending.json so files added
// by another share action stay intact. When nothing remains, the cache itself is deleted.
func (s browserSharedStore) Remove(ctx context.Context, fileIDs, refusalIDs []string) error {
	if len(fileIDs) == 0 && len(refusalIDs) == 0 {
		return nil
	}
	caches := js.Global().Get("caches")
	if !caches.Truthy() {
		return nil
	}
	has, err := s.Has(ctx)
	if err != nil || !has {
		return err
	}
	cache, err := awaitValue(ctx, caches.Call("open", shareCacheName))
	if err != nil {
		return err
	}
	for _, id := range fileIDs {
		_, _ = awaitValue(ctx, cache.Call("delete", "/file-"+id))
	}
	metaResp, err := awaitValue(ctx, cache.Call("match", sharePendingPath))
	if err != nil {
		return err
	}
	pending, ok := pendingShare{}, false
	if metaResp.Truthy() {
		rawMeta, err := awaitValue(ctx, metaResp.Call("text"))
		if err != nil {
			return err // the next visit finds out whether the list is damaged
		}
		pending, ok = parsePendingShare(rawMeta.String())
	}
	if !ok {
		_, err := awaitValue(ctx, caches.Call("delete", shareCacheName))
		return err
	}
	pending.Files = slices.DeleteFunc(pending.Files, func(f pendingShareFile) bool {
		return slices.Contains(fileIDs, f.ID)
	})
	pending.Refused = slices.DeleteFunc(pending.Refused, func(r pendingShareRefusal) bool {
		return slices.Contains(refusalIDs, r.ID)
	})
	return writePendingShare(ctx, caches, cache, pending)
}

func parsePendingShare(raw string) (pendingShare, bool) {
	var parsed pendingShare
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		return pendingShare{}, false
	}
	if parsed.Files == nil || parsed.Refused == nil {
		return pendingShare{}, false
	}
	return parsed, true
}

func writePendingShare(ctx context.Context, caches, cache js.Value, pending pendingShare) error {
	if len(pending.Files) == 0 && len(pending.Refused) == 0 {
		_, err := awaitValue(ctx, caches.Call("delete", shareCacheName))
		return err
	}
	raw, err := json.Marshal(pending)
	if err != nil {
		return err
	}
	headers := js.Global().Get("Object").New()
	headers.Set("Content-Type", "application/json")
	opts := js.Global().Get("Object").New()
	opts.Set("headers", headers)
	resp := js.Global().Get("Response").New(string(raw), opts)
	_, err = awaitValue(ctx, cache.Call("put", sharePendingPath, resp))
	return err
}

func awaitValue(ctx context.Context, promise js.Value) (js.Value, error) {
	if !promise.Truthy() || promise.Get("then").Type() != js.TypeFunction {
		return promise, nil
	}
	done := make(chan js.Value, 1)
	fail := make(chan error, 1)
	// The browser calls one of them once, also when nobody waits any more because a person has left the
	// page. Releasing them earlier writes "call to released function" to the console.
	var ok, bad js.Func
	release := func() { ok.Release(); bad.Release() }
	ok = js.FuncOf(func(_ js.Value, args []js.Value) any {
		defer release()
		if len(args) > 0 {
			done <- args[0]
		} else {
			done <- js.Undefined()
		}
		return nil
	})
	bad = js.FuncOf(func(_ js.Value, args []js.Value) any {
		defer release()
		msg := "storage request failed"
		if len(args) > 0 && args[0].Truthy() {
			if text := args[0].Get("message"); text.Type() == js.TypeString && text.String() != "" {
				msg = text.String()
			}
		}
		fail <- errors.New(msg)
		return nil
	})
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
