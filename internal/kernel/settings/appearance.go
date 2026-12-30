// SPDX-License-Identifier: MIT

package settings

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/apppages"
	"github.com/monstercameron/CashFlux/internal/contrast"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/prefs"
	"github.com/monstercameron/CashFlux/internal/theme"
)

const (
	lookKey   = "cashflux:look"
	themeKey  = "cashflux:theme" // what an earlier version kept
	hiddenKey = "cashflux:hidden-modules"

	leastScale, mostScale = 90, prefs.ScaleMax
	// enoughText and enoughAccent are the contrasts of WCAG AA in tenths, for texts and for controls.
	enoughText, enoughAccent = 45, 30

	// earlierAccent is what an earlier version saved for everybody who chose no colour.
	earlierAccent = "#2e8b57"
)

// accents are the colours to offer where they can be told apart from the page. On the four grounds of
// CashFlux's own colours all of them can, which a test checks.
var accents = []string{earlierAccent, "#1f8a94", "#3f7fc4", "#8b6cc9", "#c45a86", "#a8732a"}

// cashflux are the colours the app brings. They are those of internal/webui/design/theme.go.
var cashflux = OwnColours{
	Light: Palette{Page: "#e6ede4", Panel: "#f6f9f3", Text: "#16261f", Quiet: "#45584e", MoneyIn: "#1c6640", Wrong: "#b3261e"},
	Dark:  Palette{Page: "#18231e", Panel: "#202d27", Text: "#e6eee6", Quiet: "#a5b7ad", MoneyIn: "#7fcf9f", Wrong: "#ff8f82"},
}

// standardAccent is the accent of CashFlux, from the same file.
var standardAccent = AccentColours{Light: "#4a3a94", Dark: "#bcaef7"}

// menuPages are the pages that can be left out, in the order of the menu. The dashboard, settings and
// help always stay.
var menuPages = func() (out []string) {
	for _, group := range apppages.Groups() {
		for _, page := range group.Pages {
			if !slices.Contains([]string{"dashboard", "settings", "help"}, page.ID) {
				out = append(out, page.ID)
			}
		}
	}
	return out
}()

// savedLook is what lookKey holds: the whole look, in one value. So the history, a file with the look, a copy
// of the household and other devices have all of it or nothing.
//
// Earlier versions wrote none of the last three, which were in the preferences together with the accent that
// counted. Such a look has no Scale, and is read with the preferences until somebody changes it.
type savedLook struct {
	Theme    string      `json:"theme,omitempty"`
	Accent   string      `json:"accent,omitempty"`
	Corners  Corners     `json:"corners,omitempty"`
	Typeface Typeface    `json:"typeface,omitempty"`
	Own      *OwnColours `json:"own,omitempty"`
	Scale    int         `json:"scale,omitempty"` // never zero in a whole look
	Compact  bool        `json:"compact,omitempty"`
	Still    bool        `json:"still,omitempty"`
}

func (l Look) saved() savedLook {
	return savedLook{Theme: l.Theme, Accent: l.Accent, Corners: l.Corners, Typeface: l.Typeface, Own: l.Own,
		Scale: cmp.Or(l.Scale, prefs.ScaleDefault), Compact: l.Compact, Still: l.Still}
}

// openLook returns the look as it is saved. What an earlier version saved and nobody can use now has
// its standard.
func openLook(r kernel.Reader) (Look, error) {
	saved, err := lookIn(func(name string) (string, error) {
		raw, _, err := kernel.Value(r, kernel.SettingValues, name)
		return raw, err
	})
	return saved.read(), err
}

// lookIn puts the whole look together from the stored values that value returns.
func lookIn(value func(name string) (string, error)) (savedLook, error) {
	raw, err := value(lookKey)
	if err != nil {
		return savedLook{}, err
	}
	var saved savedLook
	if json.Unmarshal([]byte(raw), &saved) != nil {
		if raw, err = value(themeKey); err != nil {
			return savedLook{}, err
		}
		saved = earlierLook(raw)
	}
	if saved.Scale > 0 {
		return saved, nil
	}
	if raw, err = value(kernelread.PreferencesKey); err != nil {
		return savedLook{}, err
	}
	p, _ := prefs.Parse(raw) // the usual look when nobody can read them; a backup must not fail for that
	return saved.with(p), nil
}

// LookForFile returns the whole look as it goes into a file. value returns a stored setting, or nothing.
func LookForFile(value func(name string) string) (json.RawMessage, error) {
	saved, err := lookIn(func(name string) (string, error) { return value(name), nil })
	if err != nil {
		return nil, err
	}
	return json.Marshal(saved.read().saved())
}

// LookFromFile returns what is to be stored of a look that a file has, with the theme beside it. A file of an
// earlier version does not say how large the text is and whether there is movement: those stay as value has them.
func LookFromFile(look, theme string, value func(name string) string) (json.RawMessage, error) {
	var saved savedLook
	savedScale := 0
	hasLook := strings.TrimSpace(look) != "" && strings.TrimSpace(look) != "null"
	if hasLook {
		if err := json.Unmarshal([]byte(look), &saved); err != nil {
			return nil, invalid("", ProblemDamaged)
		}
	} else {
		saved = earlierLook(theme)
	}
	if saved.Scale == 0 {
		now, err := lookIn(func(name string) (string, error) { return value(name), nil })
		if err != nil {
			return nil, err
		}
		saved.Scale, saved.Compact, saved.Still = now.Scale, now.Compact, now.Still
		savedScale = now.Scale
	}
	if hasLook {
		checked, err := (Look{
			Theme: saved.Theme, Accent: saved.Accent, Corners: saved.Corners,
			Typeface: saved.Typeface, Own: saved.Own, Scale: saved.Scale,
			Compact: saved.Compact, Still: saved.Still,
		}).clean(savedScale)
		if err != nil {
			return nil, invalid("", ProblemDamaged)
		}
		if err := refuseFaint(Look{}, checked); err != nil {
			return nil, invalid("", ProblemDamaged)
		}
		return json.Marshal(checked.saved())
	}
	return json.Marshal(saved.read().saved())
}

// with completes the look of an earlier version from the preferences. The accent there counts, but only the
// look says whether earlierAccent was a choice.
func (l savedLook) with(p prefs.Prefs) savedLook {
	accent, ok := colour(p.Accent)
	if !ok || accent == earlierAccent && l.Accent != earlierAccent {
		accent = ""
	}
	l.Accent, l.Scale, l.Compact, l.Still = accent, p.Scale, p.Compact, p.Motion == prefs.MotionOff
	return l
}

// read returns what can be used of a whole look.
func (l savedLook) read() Look {
	scale := l.Scale
	if scale < prefs.ScaleMin || scale > prefs.ScaleMax {
		scale = prefs.ScaleDefault
	}
	look := Look{Scale: scale, Compact: l.Compact, Still: l.Still}
	if accent, ok := colour(l.Accent); ok {
		look.Accent = accent
	}
	if _, ok := themeOf(l.Theme); ok {
		look.Theme = l.Theme
	}
	if l.Corners.valid() {
		look.Corners = l.Corners
	}
	if l.Typeface.valid() {
		look.Typeface = l.Typeface
	}
	if l.Own != nil {
		if own, bad := l.Own.clean(); len(bad) == 0 {
			candidate := look
			candidate.Own = &own
			if ownReadable(candidate) {
				look.Own = &own
			}
		}
	}
	return look
}

func ownReadable(look Look) bool {
	for _, c := range look.contrasts() {
		if c.Field != "accent" && !c.Enough {
			return false
		}
	}
	return true
}

func (c Corners) valid() bool { return c == CornersSoft || c == CornersSquare || c == CornersRound }

func (t Typeface) valid() bool {
	return t == TypefaceCashFlux || t == TypefaceDevice || t == TypefaceSerif
}

// earlierLook reads the theme that somebody made with an earlier version. It had one mode, so the
// other keeps CashFlux's colours. One of the ready-made themes was no wish for its colours.
func earlierLook(raw string) savedLook {
	if strings.TrimSpace(raw) == "" {
		return savedLook{}
	}
	was, err := theme.FromJSON([]byte(raw))
	if err != nil {
		return savedLook{}
	}
	var out savedLook
	switch {
	case was.Radius <= 4:
		out.Corners = CornersSquare
	case was.Radius >= 18:
		out.Corners = CornersRound
	}
	ready := theme.Presets()
	for _, light := range []prefs.Theme{prefs.ThemeDark, prefs.ThemeLight} {
		ready = append(ready, theme.FromPrefs(prefs.Prefs{Theme: light}.Normalize()))
	}
	for _, each := range ready {
		if paletteOf(each) == paletteOf(was) {
			return out
		}
	}
	own := cashflux
	if was.IsLight() {
		own.Light = paletteOf(was)
	} else {
		own.Dark = paletteOf(was)
	}
	out.Own = &own
	return out
}

func paletteOf(t theme.Theme) Palette {
	return Palette{Page: t.BgBase, Panel: t.BgCard, Text: t.Text, Quiet: t.TextDim, MoneyIn: t.Up, Wrong: t.Down}
}

// colour returns a colour as "#" and six small digits.
func colour(text string) (string, bool) {
	red, green, blue, err := contrast.ParseHex(text)
	return fmt.Sprintf("#%02x%02x%02x", red, green, blue), err == nil && strings.HasPrefix(strings.TrimSpace(text), "#")
}

// part is one colour of a palette with its name.
type part struct {
	name  string
	value *string
}

func (p *Palette) parts() []part {
	return []part{{"page", &p.Page}, {"panel", &p.Panel}, {"text", &p.Text}, {"quiet", &p.Quiet}, {"moneyIn", &p.MoneyIn}, {"wrong", &p.Wrong}}
}

// clean returns the colours in one way of writing, and the names of what is no colour.
func (o OwnColours) clean() (OwnColours, []string) {
	var bad []string
	for _, mode := range []string{"light", "dark"} {
		palette := &o.Light
		if mode == "dark" {
			palette = &o.Dark
		}
		for _, each := range palette.parts() {
			value, ok := colour(*each.value)
			if !ok {
				bad = append(bad, mode+"."+each.name)
			}
			*each.value = value
		}
	}
	return o, bad
}

// clean returns the look in one way of writing. It is refused for what is no colour, no size and no
// choice. A size that is saved already stays allowed.
func (l Look) clean(savedScale int) (Look, error) {
	var problems kernel.Problems
	if l.Accent != "" {
		var ok bool
		if l.Accent, ok = colour(l.Accent); !ok {
			problems.Add("accent", ProblemColour)
		}
	}
	if l.Scale == 0 {
		l.Scale = prefs.ScaleDefault
	}
	if l.Scale != savedScale && (l.Scale < leastScale || l.Scale > mostScale) {
		problems.Add("scale", ProblemScale)
	}
	if _, ok := themeOf(l.Theme); !ok {
		problems.Add("theme", ProblemChoice)
	}
	if !l.Corners.valid() {
		problems.Add("corners", ProblemChoice)
	}
	if !l.Typeface.valid() {
		problems.Add("typeface", ProblemChoice)
	}
	if l.Own != nil {
		own, bad := l.Own.clean()
		for _, name := range bad {
			problems.Add(name, ProblemColour)
		}
		l.Own = &own
	}
	return l, problems.Err()
}

func (l Look) equal(other Look) bool {
	if (l.Own == nil) != (other.Own == nil) || l.Own != nil && *l.Own != *other.Own {
		return false
	}
	l.Own, other.Own = nil, nil
	return l == other
}

// colours are those in use: the household's own, or those of its theme.
func (l Look) colours() OwnColours {
	if l.Own != nil {
		return *l.Own
	}
	return l.theme().Colours
}

// contrasts says how easily every colour of a clean look can be read, light first.
func (l Look) contrasts() []Contrast {
	var out []Contrast
	own, accents := l.colours(), l.theme().Accent
	for _, dark := range []bool{false, true} {
		palette, accent := own.Light, cmp.Or(l.Accent, accents.Light)
		if dark {
			palette, accent = own.Dark, cmp.Or(l.Accent, accents.Dark)
		}
		for _, each := range append(palette.parts()[2:], part{"accent", &accent}) {
			needs := enoughText
			if each.name == "accent" {
				needs = enoughAccent
			}
			c := Contrast{Dark: dark, Field: each.name, Tenths: tenths(*each.value, palette)}
			if c.Enough = c.Tenths >= needs; !c.Enough {
				c.Better = better(*each.value, palette, needs)
			}
			out = append(out, c)
		}
	}
	return out
}

// tenths is the lower contrast of a colour with the page and the panel, cut to tenths.
//
// float: light is measured with powers, so the ratio is no fraction. It is cut, and no money.
func tenths(value string, on Palette) int {
	least := math.Inf(1)
	for _, ground := range []string{on.Page, on.Panel} {
		if ratio, err := contrast.Ratio(value, ground); err == nil {
			least = min(least, ratio)
		}
	}
	return int(least * 10)
}

// better mixes a colour with more and more white or black until it can be read, and returns the one
// that took the least.
func better(value string, on Palette, needs int) string {
	red, green, blue, err := contrast.ParseHex(value)
	if err != nil {
		return ""
	}
	for step := 1; step <= 255; step++ {
		for _, to := range []int{255, 0} {
			mix := func(c uint8) int { return int(c) + (to-int(c))*step/255 }
			mixed := fmt.Sprintf("#%02x%02x%02x", mix(red), mix(green), mix(blue))
			if tenths(mixed, on) >= needs {
				return mixed
			}
		}
	}
	return ""
}

func (s service) Appearance(ctx context.Context) (Appearance, error) {
	out, err := kernel.Query(ctx, s.k, func(r kernel.Reader) (Appearance, error) {
		look, err := openLook(r)
		if err != nil {
			return Appearance{}, err
		}
		hidden, err := hiddenPages(r)
		if err != nil {
			return Appearance{}, err
		}
		out := Appearance{Look: look, Colours: look.colours(), Standard: look.equal(Look{Scale: prefs.ScaleDefault}), Accent: look.theme().Accent,
			Accents: look.offered(), Themes: slices.Clone(themes)}
		for _, id := range menuPages {
			out.Pages = append(out.Pages, MenuPage{ID: id, Hidden: hidden["/"+id]})
		}
		return out, nil
	})
	if err != nil {
		return Appearance{}, err
	}
	out.CanEdit = s.canEdit()
	return out, nil
}

func (s service) CheckLook(ctx context.Context, look Look) ([]Contrast, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) ([]Contrast, error) {
		saved, err := openLook(r)
		if err != nil {
			return nil, err
		}
		if look, err = look.clean(saved.Scale); err != nil {
			return nil, err
		}
		return look.contrasts(), nil
	})
}

func (s service) SetLook(ctx context.Context, look Look) (kernel.Receipt, error) {
	return s.change(ctx, "setLook", func(tx *kernel.Tx) error {
		saved, err := openLook(tx)
		if err != nil {
			return err
		}
		next, err := look.clean(saved.Scale)
		if err != nil {
			return err
		}
		if next.equal(saved) {
			return nil
		}
		if err := refuseFaint(saved, next); err != nil {
			return err
		}
		return saveJSON(tx, kernel.SettingValues, lookKey, next.saved())
	})
}

// refuseFaint refuses colours that cannot be read. A colour that was faint before and stands as it
// did is no reason to refuse something else, such as larger text.
func refuseFaint(saved, next Look) error {
	before := make(map[Contrast]bool)
	for _, c := range saved.contrasts() {
		before[c] = true
	}
	was, is := saved.colours(), next.colours()
	var problems kernel.Problems
	for _, c := range next.contrasts() {
		if c.Enough {
			continue
		}
		mode, old, now := "light.", was.Light, is.Light
		if c.Dark {
			mode, old, now = "dark.", was.Dark, is.Dark
		}
		if before[c] && old.Page == now.Page && old.Panel == now.Panel {
			continue
		}
		if c.Field == "accent" {
			mode = ""
		}
		problems.Add(mode+c.Field, ProblemFaint)
	}
	return problems.Err()
}

func hiddenPages(r kernel.Reader) (map[string]bool, error) {
	hidden := make(map[string]bool)
	_, err := loadJSON(r, kernel.Values, hiddenKey, &hidden)
	return hidden, err
}

func (s service) SetPageHidden(ctx context.Context, pageID string, hidden bool) (kernel.Receipt, error) {
	return s.change(ctx, "setPageHidden", func(tx *kernel.Tx) error {
		known := false
		for _, id := range menuPages {
			known = known || id == pageID
		}
		if !known {
			return invalid("pageID", ProblemPage)
		}
		pages, err := hiddenPages(tx)
		if err != nil || pages["/"+pageID] == hidden {
			return err
		}
		return saveJSON(tx, kernel.Values, hiddenKey, with(pages, "/"+pageID, hidden))
	})
}
