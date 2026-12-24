// SPDX-License-Identifier: MIT

//go:build !js || !wasm || preview

package webui

import (
	"context"
	"sync"

	"github.com/monstercameron/GoWebFrameWerks/i18n"

	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/language"
)

// languages are the texts in all languages but English. They are read once.
var languages = sync.OnceValue(func() map[string]language.Texts {
	out := map[string]language.Texts{}
	for _, tag := range language.Tags() {
		// What cannot be read stays English. A test reads every file.
		if texts, err := language.Read(tag); err == nil {
			out[tag] = texts
		}
	}
	return out
})

func languageTexts(tag string) language.Texts {
	return languages()[tag]
}

func initLanguages(bundle *i18n.Bundle) {
	for tag, texts := range languages() {
		design.AddLanguage(bundle, tag, texts.Catalog())
	}
}

func languageLoader(**i18n.Bundle) func(context.Context, string) error { return nil }
