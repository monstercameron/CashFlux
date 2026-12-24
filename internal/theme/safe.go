// SPDX-License-Identifier: MIT

package theme

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"

	"github.com/monstercameron/CashFlux/internal/contrast"
)

// Custom fonts, the dashboard banner and theme settings can come from a file, a backup or another
// device, and end up in styles. Only embedded fonts of accepted formats, embedded images of accepted
// formats, single plain gradients, plain colors and plain font names are let through, so that no value
// can load from elsewhere or add a rule of its own. The same checks run on import, restore, load, save
// and CSS generation.

// Storage keys under which custom fonts, the dashboard banner and the theme are saved.
const (
	FontsKey  = "cashflux:fonts"
	BannerKey = "cashflux:banner"
	ThemeKey  = "cashflux:theme"
)

// longestGradient and longestColor are far above what a banner gradient or theme color needs.
const (
	longestGradient = 1000
	longestColor    = 200
)

// gradients are the CSS gradient functions a banner can be, and colours those that can stand in a
// gradient or a theme color field.
var (
	gradients = map[string]bool{
		"linear-gradient": true, "radial-gradient": true, "conic-gradient": true,
		"repeating-linear-gradient": true, "repeating-radial-gradient": true, "repeating-conic-gradient": true,
	}
	colours = map[string]bool{
		"rgb": true, "rgba": true, "hsl": true, "hsla": true,
		"hwb": true, "lab": true, "lch": true, "oklab": true, "oklch": true,
	}
	// quotedName is a single quoted font name inside a comma-separated CSS font stack.
	quotedName = regexp.MustCompile(`"[^"\\\r\n]*"|'[^'\\\r\n]*'`)
)

// embedded returns the MIME type of a data URL that is nothing but a type and standard padded base64
// data, in lower case.
func embedded(url string) (mime string, ok bool) {
	rest, isData := strings.CutPrefix(url, "data:")
	mime, data, isBase64 := strings.Cut(rest, ";base64,")
	return strings.ToLower(mime), isData && isBase64 && isBase64Text(data)
}

// isBase64Text reports whether a text is whole standard padded base64, without spaces or line breaks.
func isBase64Text(s string) bool {
	if s == "" || len(s)%4 != 0 {
		return false
	}
	digits := strings.TrimSuffix(strings.TrimSuffix(s, "="), "=")
	for i := range len(digits) {
		c := digits[i]
		if !(c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '+' || c == '/') {
			return false
		}
	}
	return true
}

// Safe reports whether the asset is an embedded font of an accepted format, with a name.
func (f FontAsset) Safe() bool {
	mime, ok := embedded(f.DataURL)
	_, known := fontFormats[mime]
	return ok && known && strings.TrimSpace(f.Family) != ""
}

// SafeFontList returns the fonts that are Safe, in their order.
func SafeFontList(fonts []FontAsset) []FontAsset {
	var out []FontAsset
	for _, f := range fonts {
		if f.Safe() {
			out = append(out, f)
		}
	}
	return out
}

// Safe reports whether the banner is an embedded image of an accepted format or a plain gradient. No
// banner is not safe, because there is nothing to show.
func (b Banner) Safe() bool {
	switch b.Kind {
	case BannerGradient:
		return isGradient(b.Value)
	case BannerImage:
		mime, ok := embedded(b.Value)
		return ok && imageMIMEs[mime]
	}
	return false
}

// isGradient reports whether a value is exactly one non-empty gradient function with numbers, words
// and colours.
func isGradient(value string) bool {
	if len(value) > longestGradient {
		return false
	}
	value = strings.ToLower(value)
	depth, word, open := 0, 0, -1
	for i := range len(value) {
		c := value[i]
		if c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' {
			continue
		}
		name := value[word:i]
		word = i + 1
		switch c {
		case '(':
			if depth == 0 && (i != len(name) || !gradients[name]) || depth == 1 && !colours[name] || depth > 1 {
				return false
			}
			if depth == 0 {
				open = i
			}
			depth++
		case ')':
			if depth == 0 {
				return false
			}
			depth--
			if depth == 0 {
				return i == len(value)-1 && strings.TrimSpace(value[open+1:i]) != ""
			}
		case ' ', ',', '.', '%', '#', '+', '/':
			if depth == 0 {
				return false
			}
		default:
			return false
		}
	}
	return false
}

// PlainColor reports whether value is a single plain CSS color: a hex value, an ASCII color name, or
// one of the accepted color functions (rgb, rgba, hsl, hsla, hwb, lab, lch, oklab, oklch).
func PlainColor(value string) bool {
	value = strings.TrimSpace(value)
	if value == "" || len(value) > longestColor {
		return false
	}
	if _, _, _, err := contrast.ParseHex(value); err == nil {
		return true
	}
	lower := strings.ToLower(value)
	if name, rest, hasParen := strings.Cut(lower, "("); hasParen {
		if !colours[name] || !strings.HasSuffix(rest, ")") {
			return false
		}
		inner := rest[:len(rest)-1]
		if strings.TrimSpace(inner) == "" {
			return false
		}
		for i := range len(inner) {
			c := inner[i]
			if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || strings.IndexByte("- .,%#+/", c) >= 0) {
				return false
			}
		}
		return true
	}
	for i := range len(lower) {
		if c := lower[i]; c < 'a' || c > 'z' {
			return false
		}
	}
	return true
}

// withSafeValues returns the theme with the default in place of every color that is not PlainColor and
// any density that is not Valid.
func (t Theme) withSafeValues() Theme {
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
	if !t.Density.Valid() {
		t.Density = standard.Density
	}
	return t
}

func isControl(r rune) bool { return r < ' ' || r == 0x7f }

// cssString puts a text in quotes for CSS. What could end the quotes, the line or a style element is
// written as a CSS hex escape.
func cssString(s string) string {
	var out strings.Builder
	out.WriteByte('"')
	for _, r := range s {
		if isControl(r) || strings.ContainsRune(`"\<>`, r) {
			out.WriteString(`\` + strconv.FormatInt(int64(r), 16) + " ")
			continue
		}
		out.WriteRune(r)
	}
	out.WriteByte('"')
	return out.String()
}

// plainFamily returns a font family name or stack that can stand in a CSS custom property as it is.
// One with characters that carry CSS meaning outside quotes comes back as a single CSS string so it is
// only a name and can never load from elsewhere.
func plainFamily(value string) string {
	rest := quotedName.ReplaceAllString(value, "")
	if strings.IndexFunc(value, isControl) >= 0 || strings.ContainsAny(value, "<>") || strings.ContainsAny(rest, "(){}[];:\"'\\/") {
		return cssString(value)
	}
	return value
}

// ReadFonts returns the fonts of a saved list that are safe to use. A list that cannot be read has none.
func ReadFonts(raw string) []FontAsset {
	var saved []FontAsset
	if raw == "" || json.Unmarshal([]byte(raw), &saved) != nil {
		return nil
	}
	return SafeFontList(saved)
}

// ReadBanner returns a saved banner, or none when it cannot be read or is not safe to use.
func ReadBanner(raw string) Banner {
	var b Banner
	if raw == "" || json.Unmarshal([]byte(raw), &b) != nil || !b.Safe() {
		return Banner{}
	}
	return b
}

// CheckSaved removes unsafe custom fonts, banners and theme colors from saved settings that came from
// a file, backup or another device. Valid values stay byte-for-byte as they were, and unreadable
// non-JSON values are left untouched (readers ignore them). It reports whether any value was changed or
// removed.
func CheckSaved(values map[string]string) (changed bool) {
	if values == nil {
		return false
	}
	var fonts []FontAsset
	if raw := values[FontsKey]; raw != "" && json.Unmarshal([]byte(raw), &fonts) == nil {
		if safe := SafeFontList(fonts); len(safe) != len(fonts) {
			setOrDelete(values, FontsKey, safe, len(safe) > 0)
			changed = true
		}
	}
	var banner Banner
	if raw := values[BannerKey]; raw != "" && json.Unmarshal([]byte(raw), &banner) == nil {
		if strings.TrimSpace(banner.Value) != "" && !banner.Safe() {
			delete(values, BannerKey)
			changed = true
		}
	}
	saved := Default()
	if raw := values[ThemeKey]; raw != "" && json.Unmarshal([]byte(raw), &saved) == nil {
		if checked := saved.withSafeValues(); checked != saved {
			setOrDelete(values, ThemeKey, checked, true)
			changed = true
		}
	}
	return changed
}

func setOrDelete(values map[string]string, name string, value any, keep bool) {
	data, err := json.Marshal(value)
	if !keep || err != nil {
		delete(values, name)
		return
	}
	values[name] = string(data)
}
