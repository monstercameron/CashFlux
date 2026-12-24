// SPDX-License-Identifier: MIT

//go:build js && wasm && !preview

package webui

import (
	"context"
	"sync"

	"github.com/monstercameron/GoWebFrameWerks/i18n"

	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/language"
)

var (
	langsMu     sync.RWMutex
	loadedLangs = map[string]language.Texts{}
)

func languageTexts(tag string) language.Texts {
	langsMu.RLock()
	texts := loadedLangs[tag]
	langsMu.RUnlock()
	return texts
}

func initLanguages(*i18n.Bundle) {}

func languageLoader(bundle **i18n.Bundle) func(context.Context, string) error {
	return func(ctx context.Context, tag string) error {
		if tag == "" || tag == language.English {
			return nil
		}
		langsMu.RLock()
		_, ok := loadedLangs[tag]
		langsMu.RUnlock()
		if ok {
			return nil
		}
		texts, err := language.Fetch(ctx, tag)
		if err != nil {
			return err
		}
		if *bundle != nil {
			design.AddLanguage(*bundle, tag, texts.Catalog())
		}
		langsMu.Lock()
		loadedLangs[tag] = texts
		langsMu.Unlock()
		return nil
	}
}
