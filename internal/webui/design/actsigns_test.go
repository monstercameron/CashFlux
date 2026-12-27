// SPDX-License-Identifier: MIT

package design

import (
	"testing"

	"github.com/monstercameron/GoWebFrameWidgets/widgets/glyph"
)

// A button shows what its first words say, and the longest beginning counts.
func TestAButtonHasTheSignOfItsWords(t *testing.T) {
	for label, want := range map[string]sign{
		"Add account":              {glyph: glyph.Plus},
		"Not now":                  {glyph: glyph.Clock},
		"Not sure":                 {picture: picHelp},
		"Not this one":             {glyph: glyph.Close},
		"Debts":                    {glyph: glyph.ArrowRight},
		"Ask":                      {glyph: glyph.Chat},
		"Save":                     {glyph: glyph.Check},
		"Save a backup":            {glyph: glyph.Download},
		"Show payments":            {glyph: glyph.Eye},
		"Show 3 more":              {picture: picMore},
		"12 more":                  {picture: picMore},
		"Undo":                     {picture: picUndo},
		"Set a passcode":           {picture: picLock},
		"Change categories":        {glyph: glyph.Edit},
		"Other category":           {picture: picCategories},
		"Leave out of reports":     {picture: picHidden},
		"Hide":                     {picture: picHidden},
		"Hide from the menu":       {picture: picHidden},
		"Always file it like this": {glyph: glyph.Branch},
		"Make it a transfer":       {picture: picTransactions},
		"This was not a transfer":  {glyph: glyph.Close},
		"Save as template":         {glyph: glyph.Copy},
		"Take the category off":    {glyph: glyph.Close},
		"Unlink":                   {glyph: glyph.Close},
		"Open the account":         {glyph: glyph.ArrowRight},
		"Emergency fund":           {picture: picShield},
		"Trip":                     {picture: picTrip},
		"Yearly bill":              {picture: picYear},
		"Does not apply":           {picture: picBeside},
		"Allocate something":       {},
		"Addis Ababa":              {},
		"":                         {},
	} {
		got := actSign(label)
		if got == nil {
			got = &sign{}
		}
		if got.glyph != want.glyph || got.picture != want.picture {
			t.Errorf("%q has another sign", label)
		}
	}
}

// One beginning stands for one thing, so no words are in the table twice.
func TestNoWordsHaveTwoSigns(t *testing.T) {
	for _, table := range [][]labelSign{actSigns, choiceSigns} {
		seen := map[string]bool{}
		for _, act := range table {
			for tag, list := range act.words {
				for _, words := range list {
					if seen[tag+words] {
						t.Errorf("%s: %q has two signs", tag, words)
					}
					seen[tag+words] = true
				}
			}
		}
	}
}

// Another language has its own words. Its pronouns can be a part of them.
func TestSignsOfButtonsInSpanish(t *testing.T) {
	SetLanguage("es")
	t.Cleanup(func() { SetLanguage("en") })
	for label, want := range map[string]*picture{
		"Deshacer":                     picUndo,
		"Devolverlo":                   picUndo,
		"Mostrar 3 más":                picMore,
		"Unirlas":                      picMerge,
		"Otra categoría":               picCategories,
		"Dejar fuera de los informes":  picHidden,
		"Ocultar":                      picHidden,
		"Convertirlo en transferencia": picTransactions,
		"No lo sé":                     picHelp,
		"Fondo de emergencia":          picShield,
		"Viaje":                        picTrip,
		"Factura anual":                picYear,
		"No se aplica":                 picBeside,
		"Página":                       nil,
	} {
		got := actSign(label)
		if got == nil {
			got = &sign{}
		}
		if got.picture != want {
			t.Errorf("%q has another sign", label)
		}
	}
	for label, want := range map[string]*glyph.Symbol{
		"Añadir cuenta":            glyph.Plus,
		"Abrirlo":                  glyph.ArrowRight,
		"Deudas":                   glyph.ArrowRight,
		"Preguntar":                glyph.Chat,
		"Ahora no":                 glyph.Clock,
		"No":                       glyph.Close,
		"No era una transferencia": glyph.Close,
		"Quitar la categoría":      glyph.Close,
		"Clasificarlo siempre así": glyph.Branch,
		"Guardar como plantilla":   glyph.Copy,
		"Posponer…":                glyph.Clock,
	} {
		if got := actSign(label); got == nil || got.glyph != want {
			t.Errorf("%q has another sign", label)
		}
	}
}
