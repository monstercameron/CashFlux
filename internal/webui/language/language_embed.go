// SPDX-License-Identifier: MIT

//go:build !js || !wasm || preview

package language

import (
	"context"
	"embed"
	"fmt"
	"slices"
	"strings"
)

//go:embed texts/*.json
var files embed.FS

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
	out := newTexts()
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
		if err := parseTexts(entry.Name(), raw, &out); err != nil {
			return out, err
		}
	}
	return out, nil
}

// Fetch returns the embedded texts when running natively or in preview builds.
func Fetch(_ context.Context, tag string) (Texts, error) {
	return Read(tag)
}
