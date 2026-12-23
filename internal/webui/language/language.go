// SPDX-License-Identifier: MIT

// Package language holds the texts of CashFlux in other languages than English. The English ones stand beside
// the pages that show them, in their copy.go, and are the source: a text that has no translation is shown in
// English.
package language

import (
	"embed"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/i18n"
)

// English is the language everything is written in first.
const English = "en"

//go:embed texts/*.json
var files embed.FS

// Texts are those of one language.
type Texts struct {
	// Messages and Plurals are by the keys of the pages.
	Messages map[string]string            `json:"messages"`
	Plurals  map[string]map[string]string `json:"plurals"`
	// Kernel is what the kernel says, by the keys of internal/i18n. Its arguments are those of fmt.
	Kernel map[string]string `json:"kernel"`
}

// Tags are the languages there are texts for, besides English.
func Tags() []string {
	entries, err := files.ReadDir("texts")
	if err != nil {
		return nil // the folder is part of the program
	}
	var out []string
	for _, entry := range entries {
		if tag, _, _ := strings.Cut(entry.Name(), "."); !slices.Contains(out, tag) {
			out = append(out, tag)
		}
	}
	return out
}

// Read returns the texts of a language. They are in several files, one for each group of pages.
func Read(tag string) (Texts, error) {
	out := Texts{Messages: map[string]string{}, Plurals: map[string]map[string]string{}, Kernel: map[string]string{}}
	entries, err := files.ReadDir("texts")
	if err != nil {
		return out, fmt.Errorf("texts: %w", err)
	}
	for _, entry := range entries {
		if found, _, _ := strings.Cut(entry.Name(), "."); found != tag {
			continue
		}
		raw, err := files.ReadFile("texts/" + entry.Name())
		if err != nil {
			return out, fmt.Errorf("texts of %s: %w", tag, err)
		}
		// Unmarshal adds to the maps that are there.
		if err := json.Unmarshal(raw, &out); err != nil {
			return out, fmt.Errorf("%s: %w", entry.Name(), err)
		}
	}
	return out, nil
}

// Catalog returns the messages of the pages in the form the app takes them.
func (t Texts) Catalog() i18n.Catalog {
	out := i18n.Catalog{Messages: t.Messages, Plurals: make(map[string]i18n.PluralForms, len(t.Plurals))}
	for key, forms := range t.Plurals {
		out.Plurals[key] = i18n.PluralForms{Zero: forms["zero"], One: forms["one"], Two: forms["two"], Few: forms["few"], Many: forms["many"], Other: forms["other"]}
	}
	return out
}
