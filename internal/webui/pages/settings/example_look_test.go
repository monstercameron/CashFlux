// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package settings

import (
	"context"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
)

// The made-up look.

var exampleColours = settings.OwnColours{
	Light: settings.Palette{Page: "#e6ede4", Panel: "#f6f9f3", Text: "#16261f", Quiet: "#4f6258", MoneyIn: "#1c6640", Wrong: "#b3261e"},
	Dark:  settings.Palette{Page: "#18231e", Panel: "#202d27", Text: "#e6eee6", Quiet: "#a5b7ad", MoneyIn: "#7fcf9f", Wrong: "#ff8f82"},
}

func exampleLook() settings.Appearance {
	return settings.Appearance{
		CanEdit: true, Standard: true, Look: settings.Look{Scale: 100}, Colours: exampleColours,
		Themes:  []settings.Theme{{Colours: exampleColours}, {ID: "vault", Colours: exampleColours}},
		Accents: []string{"#2e8b57", "#1f8a94"}, Pages: examplePages(),
	}
}

func examplePages() []settings.MenuPage {
	var out []settings.MenuPage
	for _, id := range strings.Fields("transactions accounts recurring todo household budgets goals allocate debt planning events reports networth investments health plan assistant categories rules documents artifacts studio activity about") {
		out = append(out, settings.MenuPage{ID: id, Hidden: id == "allocate" || id == "studio"})
	}
	return out
}

func (e *whole) Appearance(context.Context) (settings.Appearance, error) {
	return read(&e.example, &e.look)
}

// CheckLook calls everything easy to read but a quiet text of "#999999".
func (e *whole) CheckLook(_ context.Context, look settings.Look) ([]settings.Contrast, error) {
	quiet := settings.Contrast{Field: "quiet", Tenths: 55, Enough: true}
	if look.Own != nil && look.Own.Light.Quiet == "#999999" {
		quiet = settings.Contrast{Field: "quiet", Tenths: 23, Better: "#616161"}
	}
	return []settings.Contrast{{Field: "text", Tenths: 131, Enough: true}, quiet}, nil
}

func (e *whole) SetLook(_ context.Context, look settings.Look) (kernel.Receipt, error) {
	return e.set(func() error {
		e.look.Colours = exampleColours
		if look.Own != nil {
			e.look.Colours = *look.Own
		}
		e.look.Look, e.look.Standard = look, look == settings.Look{Scale: 100}
		return nil
	})
}

func (e *whole) SetPageHidden(_ context.Context, id string, hidden bool) (kernel.Receipt, error) {
	return e.set(func() error {
		e.look.Pages = slices.Clone(e.look.Pages)
		for i := range e.look.Pages {
			if e.look.Pages[i].ID == id {
				e.look.Pages[i].Hidden = hidden
			}
		}
		return nil
	})
}
