// SPDX-License-Identifier: MIT

package theme

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/contrast"
)

// The look of the app is saved with the household and can come from a file, a backup or another device.
// This file decides which of those values may become a style: fonts and pictures that are in the value
// itself, plain gradients and plain colors. Nothing in them can load something from elsewhere.

// The names under which the fonts, the banner and the theme are saved.
const (
	FontsKey  = "cashflux:fonts"
	BannerKey = "cashflux:banner"
	ThemeKey  = "cashflux:theme"
)

var (
	colorFunctions    = []string{"rgb", "rgba", "hsl", "hsla"}
	gradientFunctions = []string{"linear-gradient", "radial-gradient", "conic-gradient",
		"repeating-linear-gradient", "repeating-radial-gradient", "repeating-conic-gradient"}
)

// Usable reports whether the font can be used: it has a family and its data is in the value itself.
func (f FontAsset) Usable() bool {
	_, ok := inlineData(f.DataURL)
	return ok && strings.TrimSpace(f.Family) != ""
}

// UsableFonts returns the fonts that can be used, in their order.
func UsableFonts(fonts []FontAsset) []FontAsset {
	var out []FontAsset
	for _, f := range fonts {
		if f.Usable() {
			out = append(out, f)
		}
	}
	return out
}

// Usable reports whether the banner can be shown: a plain gradient, or a picture in one of the accepted
// formats whose data is in the value itself.
func (b Banner) Usable() bool {
	switch b.Kind {
	case BannerGradient:
		return plainGradient(b.Value)
	case BannerImage:
		mime, ok := inlineData(b.Value)
		return ok && ValidImageMIME(mime)
	}
	return false
}

// CheckSaved takes the fonts, the banner and the theme colors that cannot be used out of saved values
// that come from somewhere else. What can be used stays exactly as it is, and so does what cannot be
// read, because nothing is ever made of it.
func CheckSaved(values map[string]string) {
	var fonts []FontAsset
	if raw := values[FontsKey]; raw != "" && json.Unmarshal([]byte(raw), &fonts) == nil {
		if usable := UsableFonts(fonts); len(usable) != len(fonts) {
			setOrDelete(values, FontsKey, usable, len(usable) > 0)
		}
	}
	var banner Banner
	if raw := values[BannerKey]; raw != "" && json.Unmarshal([]byte(raw), &banner) == nil {
		if !banner.None() && !banner.Usable() {
			delete(values, BannerKey)
		}
	}
	saved := Default()
	if raw := values[ThemeKey]; raw != "" && json.Unmarshal([]byte(raw), &saved) == nil {
		if checked := saved.withPlainColors(); checked != saved {
			setOrDelete(values, ThemeKey, checked, true)
		}
	}
}

func setOrDelete(values map[string]string, name string, value any, keep bool) {
	data, err := json.Marshal(value)
	if !keep || err != nil {
		delete(values, name)
		return
	}
	values[name] = string(data)
}

// withPlainColors returns the theme with the default in place of every color that is not a plain one.
func (t Theme) withPlainColors() Theme {
	standard := Default()
	for _, c := range []struct {
		value    *string
		standard string
	}{
		{&t.BgBase, standard.BgBase}, {&t.BgCard, standard.BgCard}, {&t.Border, standard.Border},
		{&t.Text, standard.Text}, {&t.TextDim, standard.TextDim}, {&t.Accent, standard.Accent},
		{&t.Up, standard.Up}, {&t.Down, standard.Down},
	} {
		if !PlainColor(*c.value) {
			*c.value = c.standard
		}
	}
	return t
}

// PlainColor reports whether value is a color and nothing else: a hex number, a name, or one of the
// functions rgb and hsl. An empty value is one that is not set.
func PlainColor(value string) bool {
	if _, _, _, err := contrast.ParseHex(value); err == nil {
		return true
	}
	return plainValue(value, colorFunctions)
}

func plainGradient(value string) bool {
	value = strings.TrimSpace(value)
	name, _, found := strings.Cut(value, "(")
	return found && slices.Contains(gradientFunctions, name) &&
		plainValue(value, slices.Concat(gradientFunctions, colorFunctions))
}

// plainValue reports whether value has only letters, numbers and the few signs that colors and
// gradients need, with every bracket closed and no other functions than those named.
func plainValue(value string, functions []string) bool {
	open, word := 0, 0 // word is where the word that is being read starts
	for i := 0; i < len(value); i++ {
		c := value[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '-':
			continue
		case c == '(':
			if !slices.Contains(functions, value[word:i]) {
				return false
			}
			open++
		case c == ')':
			if open--; open < 0 {
				return false
			}
		case strings.IndexByte("#%.,+ \t\r\n", c) < 0:
			return false
		}
		word = i + 1
	}
	return open == 0
}

// inlineData returns the type of a data URL whose content is base64 and in the value itself. Everything
// else, such as an address or a value with something behind the data, is not one.
func inlineData(value string) (mime string, ok bool) {
	rest, isData := strings.CutPrefix(value, "data:")
	mime, data, isBase64 := strings.Cut(rest, ";base64,")
	if !isData || !isBase64 || mime == "" || strings.Trim(data, "=") == "" {
		return "", false
	}
	for i := 0; i < len(mime); i++ {
		if !letterOrDigit(mime[i]) && strings.IndexByte("/.+-_", mime[i]) < 0 {
			return "", false
		}
	}
	data = strings.TrimSuffix(strings.TrimSuffix(data, "="), "=")
	for i := 0; i < len(data); i++ {
		if !letterOrDigit(data[i]) && data[i] != '+' && data[i] != '/' {
			return "", false
		}
	}
	return mime, true
}

func letterOrDigit(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
}

// quotedName is a font name in quotes, as it can be in a list of them.
var quotedName = regexp.MustCompile(`"[^"\\\n]*"|'[^'\\\n]*'`)

// plainFamily returns a font name, or a list of them, that can be used as it is. One with signs that mean
// something in a style comes back in quotes, so that it is only a name.
func plainFamily(value string) string {
	rest := quotedName.ReplaceAllString(value, "")
	if strings.ContainsAny(rest, "(){}[];:<>\"'\\/") || strings.IndexFunc(rest, isControl) >= 0 {
		return quoted(value)
	}
	return value
}

func isControl(r rune) bool { return r < ' ' || r == 0x7f }

// quoted returns text as a string in a style.
func quoted(text string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range text {
		switch {
		case isControl(r):
			b.WriteByte(' ')
		case r == '"' || r == '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}
