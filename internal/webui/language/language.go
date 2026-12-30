// SPDX-License-Identifier: MIT

// Package language holds the texts of CashFlux in other languages than English. The English ones stand beside
// the pages that show them, in their copy.go, and are the source: a text that has no translation is shown in
// English.
package language

import (
	"encoding/json"
	"errors"
	"fmt"

	"github.com/monstercameron/GoWebFrameWerks/i18n"
)

// English is the language everything is written in first.
const English = "en"

// ErrNotLoaded reports that a language's text files have not been fetched yet in the browser.
var ErrNotLoaded = errors.New("language texts not loaded")

// Texts are those of one language.
type Texts struct {
	// Messages and Plurals are by the keys of the pages.
	Messages map[string]string            `json:"messages"`
	Plurals  map[string]map[string]string `json:"plurals"`
	// Kernel is what the kernel says, by the keys of internal/kerneltext. Its arguments are those of fmt.
	Kernel map[string]string `json:"kernel"`
}

func newTexts() Texts {
	return Texts{Messages: map[string]string{}, Plurals: map[string]map[string]string{}, Kernel: map[string]string{}}
}

func parseTexts(name string, raw []byte, out *Texts) error {
	// Unmarshal adds to the maps that are there.
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	return nil
}

// Catalog returns the messages of the pages in the form the app takes them.
func (t Texts) Catalog() i18n.Catalog {
	out := i18n.Catalog{Messages: t.Messages, Plurals: make(map[string]i18n.PluralForms, len(t.Plurals))}
	for key, forms := range t.Plurals {
		out.Plurals[key] = i18n.PluralForms{Zero: forms["zero"], One: forms["one"], Two: forms["two"], Few: forms["few"], Many: forms["many"], Other: forms["other"]}
	}
	return out
}
