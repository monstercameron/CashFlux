// SPDX-License-Identifier: MIT

package settings

// Theme is a set of colours that is ready to use: a palette and an accent for both modes. Every colour can
// be read with ease on its page and its panel, which a test checks.
type Theme struct {
	// ID is what Look.Theme holds, empty for the one of CashFlux.
	ID      string
	Colours OwnColours
	Accent  AccentColours
}

// themes are the ones to choose from, each after a paper or a place for money. The first is CashFlux's own.
var themes = []Theme{
	{ID: "", Colours: cashflux, Accent: standardAccent},
	{ID: "passbook", Accent: AccentColours{Light: "#8a2337", Dark: "#f2a3ad"}, Colours: OwnColours{
		Light: Palette{Page: "#dfe8f1", Panel: "#f5f8fc", Text: "#14233a", Quiet: "#475a75", MoneyIn: "#17633f", Wrong: "#a9252b"},
		Dark:  Palette{Page: "#121c2c", Panel: "#1a2739", Text: "#e4ebf5", Quiet: "#a3b4cb", MoneyIn: "#7fd0a3", Wrong: "#ff9189"},
	}},
	{ID: "receipt", Accent: AccentColours{Light: "#1d4fa8", Dark: "#9dbdf9"}, Colours: OwnColours{
		Light: Palette{Page: "#ececec", Panel: "#ffffff", Text: "#1b1b1d", Quiet: "#595a5f", MoneyIn: "#1a6640", Wrong: "#b3261e"},
		Dark:  Palette{Page: "#161617", Panel: "#212123", Text: "#ededee", Quiet: "#aeafb5", MoneyIn: "#80d1a1", Wrong: "#ff9086"},
	}},
	{ID: "envelope", Accent: AccentColours{Light: "#1f4a80", Dark: "#a5c5f2"}, Colours: OwnColours{
		Light: Palette{Page: "#ecdfc3", Panel: "#faf4e4", Text: "#2b2417", Quiet: "#645536", MoneyIn: "#1e6238", Wrong: "#a62a1a"},
		Dark:  Palette{Page: "#241d12", Panel: "#2f271a", Text: "#f2e9d6", Quiet: "#c0b08f", MoneyIn: "#8bcf98", Wrong: "#ff9a85"},
	}},
	{ID: "carbon", Accent: AccentColours{Light: "#175e63", Dark: "#84d3d6"}, Colours: OwnColours{
		Light: Palette{Page: "#f3e1e6", Panel: "#fdf5f7", Text: "#33182a", Quiet: "#705063", MoneyIn: "#1b6442", Wrong: "#b01f2c"},
		Dark:  Palette{Page: "#271823", Panel: "#33212e", Text: "#f5e6ee", Quiet: "#c7a9ba", MoneyIn: "#86d2a8", Wrong: "#ff9390"},
	}},
	{ID: "vault", Accent: AccentColours{Light: "#6d4b06", Dark: "#e6bd62"}, Colours: OwnColours{
		Light: Palette{Page: "#dcdfe2", Panel: "#f3f4f6", Text: "#1c2126", Quiet: "#4f575f", MoneyIn: "#19633f", Wrong: "#ad251d"},
		Dark:  Palette{Page: "#0f1214", Panel: "#1a1e21", Text: "#e8ebed", Quiet: "#a4adb4", MoneyIn: "#7dcd9d", Wrong: "#ff8e81"},
	}},
}

// themeOf returns the theme with an ID, and whether there is one. Else it is CashFlux's own.
func themeOf(id string) (Theme, bool) {
	for _, each := range themes {
		if each.ID == id {
			return each, true
		}
	}
	return themes[0], false
}

// theme is the one that a look stands on.
func (l Look) theme() Theme {
	out, _ := themeOf(l.Theme)
	return out
}

// offered are the accents that can be told apart from the grounds of a look.
func (l Look) offered() []string {
	var out []string
	for _, accent := range accents {
		l.Accent = accent
		fine := true
		for _, c := range l.contrasts() {
			fine = fine && (c.Field != "accent" || c.Enough)
		}
		if fine {
			out = append(out, accent)
		}
	}
	return out
}
