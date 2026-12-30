// SPDX-License-Identifier: MIT

//go:build js && wasm && !preview

package language

import (
	"context"
	"fmt"
	"slices"
	"sync"

	"github.com/monstercameron/CashFlux/internal/stopgap"
)

// wasmTags lists the non-English languages shipped as /texts/<tag>.{pages,kernel}.json by tools/webrelease.
// TestWasmTagsMatchTextsDir keeps this list in sync with internal/webui/language/texts.
var wasmTags = []string{"es"}

var (
	loadedMu sync.RWMutex
	loaded   = map[string]Texts{}
)

// Tags are the languages there are texts for, besides English.
func Tags() []string { return slices.Clone(wasmTags) }

// Read returns the texts of a language if they have already been fetched.
func Read(tag string) (Texts, error) {
	loadedMu.RLock()
	texts, ok := loaded[tag]
	loadedMu.RUnlock()
	if !ok {
		return Texts{}, fmt.Errorf("%s: %w", tag, ErrNotLoaded)
	}
	return texts, nil
}

// Fetch loads /texts/<tag>.pages.json and /texts/<tag>.kernel.json (cached by sw.js for offline use).
func Fetch(ctx context.Context, tag string) (Texts, error) {
	if !slices.Contains(wasmTags, tag) {
		return Texts{}, fmt.Errorf("unknown language %q", tag)
	}
	loadedMu.RLock()
	if cached, ok := loaded[tag]; ok {
		loadedMu.RUnlock()
		return cached, nil
	}
	loadedMu.RUnlock()

	out := newTexts()
	for _, part := range []string{tag + ".pages.json", tag + ".kernel.json"} {
		raw, err := stopgap.FetchText(ctx, stopgap.BasePrefix()+"/texts/"+part)
		if err != nil {
			return Texts{}, fmt.Errorf("%s: %w", part, err)
		}
		if err := parseTexts(part, raw, &out); err != nil {
			return Texts{}, err
		}
	}
	loadedMu.Lock()
	loaded[tag] = out
	loadedMu.Unlock()
	return out, nil
}
