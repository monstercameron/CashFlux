// SPDX-License-Identifier: MIT

//go:build js && wasm

package main

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"syscall/js"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/webui/pages/documents"
)

// Somebody who left Documents while the browser still looked for shared files left a released handler
// behind, and the browser wrote "call to released function" to the console when it answered.
func TestAwaitValueAnswersAfterItsAskerLeft(t *testing.T) {
	console, said := js.Global().Get("console"), ""
	before := console.Get("error")
	listen := js.FuncOf(func(_ js.Value, args []js.Value) any { said += args[0].String(); return nil })
	defer listen.Release()
	console.Set("error", listen)
	defer console.Set("error", before)
	for name, answer := range map[string]string{"an answer": "yes => yes(false)", "a failure": "(_, no) => no(Error('late'))"} {
		slow := js.Global().Call("eval", "(() => { let end; const p = new Promise((yes, no) => { end = () => ("+answer+")(yes, no) }); p.end = end; return p })()")
		ctx, leave := context.WithCancel(t.Context())
		leave()
		if _, err := awaitValue(ctx, slow); !errors.Is(err, context.Canceled) {
			t.Errorf("%s: err = %v", name, err)
		}
		slow.Call("end")
		time.Sleep(20 * time.Millisecond)
		if said != "" {
			t.Errorf("%s: the console says %q", name, said)
		}
	}
	got, err := awaitValue(t.Context(), js.Global().Call("eval", "Promise.resolve(true)"))
	if err != nil || !got.Bool() {
		t.Errorf("got %v, %v", got, err)
	}
	if _, err := awaitValue(t.Context(), js.Global().Call("eval", "Promise.reject(Error('no room'))")); err == nil || err.Error() != "no room" {
		t.Errorf("err = %v", err)
	}
}

// shareCache puts a cache as sw.js leaves one in the place of the browser's. A file whose contents are null
// cannot be read.
func shareCache(t *testing.T, entries map[string]any) {
	t.Helper()
	make := js.Global().Call("eval", `(entries) => {
		const answer = (body) => ({
			text: async () => body,
			arrayBuffer: async () => { if (body === null) throw Error('damaged'); return new TextEncoder().encode(body).buffer },
		});
		const kept = new Map(Object.entries(entries).map(([path, body]) => [path, answer(body)]));
		const cache = {
			match: async (path) => kept.get(path), delete: async (path) => kept.delete(path),
			put: async (path, response) => { kept.set(path, answer(await response.text())) },
		};
		let there = true;
		return { has: async () => there, open: async () => cache, delete: async () => { there = false; return true }, kept };
	}`)
	before := js.Global().Get("caches")
	js.Global().Set("caches", make.Invoke(js.ValueOf(entries)))
	t.Cleanup(func() { js.Global().Set("caches", before) })
}

func TestSharedFilesThatCannotBeUsedAreRefusedOnce(t *testing.T) {
	now := time.Now().UnixMilli()
	file := func(id string, added int64) pendingShareFile {
		return pendingShareFile{ID: id, Name: id + ".csv", MIME: "text/csv", AddedAt: added}
	}
	raw, err := json.Marshal(pendingShare{
		Files:   []pendingShareFile{file("good", now), file("old", 1), file("gone", now), file("torn", now), file("", now)},
		Refused: []pendingShareRefusal{{ID: "r", Code: "tooLarge", Name: "film.mov", AddedAt: now}, {ID: "forgotten", Code: "tooLarge", AddedAt: 1}},
	})
	if err != nil {
		t.Fatal(err)
	}
	shareCache(t, map[string]any{sharePendingPath: string(raw), "/file-good": "a,b", "/file-old": "x", "/file-torn": nil})
	store := browserSharedStore{}
	want := documents.SharedBatch{
		Files: []documents.SharedFile{{ID: "good", Name: "good.csv", MIME: "text/csv", Data: []byte("a,b")}},
		Refused: []documents.SharedRefusal{
			{ID: "expired-old", Code: "expired", Name: "old.csv"}, {ID: "damaged-gone", Code: "damaged", Name: "gone.csv"},
			{ID: "damaged-torn", Code: "damaged", Name: "torn.csv"}, {ID: "expired-", Code: "expired", Name: ".csv"},
			{ID: "r", Code: "tooLarge", Name: "film.mov"},
		},
	}
	for _, visit := range []string{"the first visit", "the next one"} {
		if got, err := store.Read(t.Context()); err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%s: got %+v, %v\nwant %+v", visit, got, err, want)
		}
	}
	if js.Global().Get("caches").Get("kept").Call("has", "/file-old").Bool() {
		t.Error("what is too old is still kept")
	}
	if err := store.Remove(t.Context(), []string{"good"}, []string{"expired-old", "damaged-gone", "damaged-torn", "expired-", "r"}); err != nil {
		t.Fatal(err)
	}
	if left, err := store.Has(t.Context()); err != nil || left {
		t.Errorf("with nothing left the cache is there: %v, %v", left, err)
	}
}

func TestADamagedListOfSharedFilesSaysSoOnce(t *testing.T) {
	shareCache(t, map[string]any{sharePendingPath: "{"})
	want := documents.SharedBatch{Refused: []documents.SharedRefusal{{ID: "corrupt", Code: "corrupt"}}}
	if got, err := (browserSharedStore{}).Read(t.Context()); err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, %v", got, err)
	}
	if got, err := (browserSharedStore{}).Read(t.Context()); err != nil || !reflect.DeepEqual(got, documents.SharedBatch{}) {
		t.Errorf("the next visit: got %+v, %v", got, err)
	}
}

// Reading takes a moment for a large file, and the person may leave Documents in it.
func TestLeavingWhileSharedFilesAreReadKeepsThem(t *testing.T) {
	raw, err := json.Marshal(pendingShare{
		Files:   []pendingShareFile{{ID: "a", Name: "a.csv", MIME: "text/csv", AddedAt: time.Now().UnixMilli()}},
		Refused: []pendingShareRefusal{},
	})
	if err != nil {
		t.Fatal(err)
	}
	store := browserSharedStore{}
	for _, during := range []string{sharePendingPath, "/file-a"} {
		for name, use := range map[string]func(context.Context) error{
			"reading":  func(ctx context.Context) error { _, err := store.Read(ctx); return err },
			"removing": func(ctx context.Context) error { return store.Remove(ctx, nil, []string{"r"}) },
		} {
			if name == "removing" && during != sharePendingPath {
				continue // it reads no file
			}
			shareCache(t, map[string]any{sharePendingPath: string(raw), "/file-a": "x"})
			ctx, leave := context.WithCancel(t.Context())
			left := js.FuncOf(func(js.Value, []js.Value) any { leave(); return nil })
			defer left.Release()
			js.Global().Call("eval", `(path, left) => {
				const answer = caches.kept.get(path), slow = (how) => async () => { left(); await new Promise((on) => setTimeout(on, 20)); return how() };
				caches.kept.set(path, { text: slow(answer.text), arrayBuffer: slow(answer.arrayBuffer) });
			}`).Invoke(during, left)
			if err := use(ctx); !errors.Is(err, context.Canceled) {
				t.Errorf("%s %s: err = %v", name, during, err)
			}
			time.Sleep(50 * time.Millisecond)
			if got, err := store.Read(t.Context()); err != nil || len(got.Files) != 1 || len(got.Refused) != 0 {
				t.Errorf("%s %s: the next visit finds %+v, %v", name, during, got, err)
			}
		}
	}
}
