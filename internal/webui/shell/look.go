// SPDX-License-Identifier: MIT

package shell

import (
	"cmp"
	"context"
	"strconv"
	"strings"
	"sync"

	"github.com/monstercameron/GoWebFrameWerks/anim"
	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"

	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

type lookCache struct {
	mu      sync.Mutex
	has     bool
	version uint64
	value   chosen
}

var lookCaches sync.Map // map[any]*lookCache, keyed by *kernel.Kernel (or *design.Runtime)

func lookCacheFor(rt *design.Runtime) *lookCache {
	var key any = rt
	if rt != nil && rt.Kernel != nil {
		key = rt.Kernel
	}
	if v, ok := lookCaches.Load(key); ok {
		return v.(*lookCache)
	}
	v, _ := lookCaches.LoadOrStore(key, &lookCache{})
	return v.(*lookCache)
}

var stillKey = rx.NewKey[*rx.Signal[bool]]()

// WithMotion lets the household switch movement off for everything below ctx, at any time. It has to
// come before design.Provide. The system's own wish for less movement always counts.
func WithMotion(ctx context.Context) context.Context {
	system, wish := anim.MotionPreference(ctx), rx.New(false)
	still := rx.New(false)
	rx.WatchSync(ctx, func(t *rx.Track) {
		asked := wish.Get(t)
		still.Set(system(t) || asked)
	})
	return anim.WithReducedMotion(rx.Provide(ctx, stillKey, wish), still)
}

// chosen is what the household chose for the look of the app and for its menu.
type chosen struct {
	settings.Appearance
	// links is the colour of what can be pressed, or nothing while the one of CashFlux stays.
	links ds.Pair
	css   string
}

// readLook follows what the household chose. Without area everything is as CashFlux brings it.
func readLook(ctx context.Context, area settings.API) *design.Data[chosen] {
	rt := design.Use(ctx)
	cache := lookCacheFor(rt)
	data := design.ReadNow(ctx, func(ctx context.Context) (chosen, error) {
		if area == nil {
			return chosen{}, nil
		}
		if err := ctx.Err(); err != nil {
			return chosen{}, err
		}
		cache.mu.Lock()
		defer cache.mu.Unlock()
		if err := ctx.Err(); err != nil {
			return chosen{}, err
		}
		ver := rt.Commits.Peek()
		if cache.has && cache.version == ver {
			return cache.value, nil
		}
		look, err := area.Appearance(ctx)
		if err != nil {
			return chosen{}, err
		}
		links, err := linkInks(ctx, area, look)
		if err != nil {
			return chosen{}, err
		}
		out := chosen{Appearance: look, links: links}
		out.css = out.styles()
		cache.has, cache.version, cache.value = true, ver, out
		return out, nil
	})
	if wish, ok := rx.Use(ctx, stillKey); ok {
		rx.WatchSync(ctx, func(t *rx.Track) {
			look, _ := data.Get(t)
			wish.Set(look.Look.Still)
		})
	}
	return data
}

// linkInks returns the accent as it can be read as a link in both modes. An accent has to be seen on
// a button only, which takes less. So the kernel is asked about it as if it were the quiet text, and
// names the nearest shade that can be read.
func linkInks(ctx context.Context, area settings.API, a settings.Appearance) (ds.Pair, error) {
	inks, look, own := ds.Pair{Light: a.Accent.Light, Dark: a.Accent.Dark}, a.Look, a.Colours
	if look.Accent != "" {
		inks = ds.Pair{Light: look.Accent, Dark: look.Accent}
	} else if look.Own == nil && look.Theme == "" {
		return ds.Pair{}, nil
	}
	own.Light.Quiet, own.Dark.Quiet = inks.Light, inks.Dark
	look.Own = &own
	found, err := area.CheckLook(ctx, look)
	if err != nil {
		return ds.Pair{}, err
	}
	for _, c := range found {
		if c.Field != "quiet" || c.Enough {
			continue
		}
		if c.Dark {
			inks.Dark = cmp.Or(c.Better, own.Dark.Text)
		} else {
			inks.Light = cmp.Or(c.Better, own.Light.Text)
		}
	}
	return inks, nil
}

// tight are the distances when there is to be less room between lines.
var tight = []ds.Token{
	{Name: "--fw-space-xs", Light: "0.25rem", Contrast: "0.25rem"},
	{Name: "--fw-space-sm", Light: "0.425rem", Contrast: "0.425rem"},
	{Name: "--fw-space-md", Light: "0.7rem", Contrast: "0.7rem"},
	{Name: "--fw-space-lg", Light: "1.05rem", Contrast: "1.05rem"},
	{Name: "--fw-space-section", Light: "1.6rem", Contrast: "1.6rem"},
}

// theme is the theme of CashFlux with everything the household changed.
func (c chosen) theme() ds.Config {
	out := design.Theme()
	switch c.Look.Corners {
	case settings.CornersSquare:
		out.Corners = ds.CornersSquare
	case settings.CornersRound:
		out.Corners = ds.CornersRound
	}
	switch c.Look.Typeface {
	case settings.TypefaceDevice:
		out.Fonts = ds.SystemFonts
	case settings.TypefaceSerif:
		out.Fonts.Body = out.Fonts.Display
	}
	if c.Look.Compact {
		out.Density = ds.DensityCompact
		out.Tokens = append(out.Tokens, tight...)
	}
	if c.Look.Own != nil || c.Look.Theme != "" {
		colours := c.Colours
		if c.Look.Own != nil {
			colours = *c.Look.Own
		}
		out.Tokens = repaint(out, colours)
		out.Signal = ds.Pair{Light: colours.Light.Wrong, Dark: colours.Dark.Wrong}
	}
	if !c.links.IsZero() {
		out.Accent = c.links
		out.Tokens = append(out.Tokens, ds.Token{Name: "--fw-cyan-ink", Light: c.Colours.Light.Page, Dark: c.Colours.Dark.Page})
	}
	return out
}

// repaint puts the colours of another theme, or a household's own, into the tokens of theme. A mode in which they are the ones
// of CashFlux keeps all of its tokens. High contrast has colours of its own and keeps them.
func repaint(theme ds.Config, own settings.OwnColours) []ds.Token {
	light, dark := inksOf(own.Light), inksOf(own.Dark)
	same := func(p settings.Palette, mode string) bool { return p == paletteOf(theme, mode) }
	lightStays, darkStays := same(own.Light, "light"), same(own.Dark, "dark")
	// The household may make its light mode a dark one. What it cannot choose itself, such as the inks
	// of charts, then comes from the mode with the same kind of ground.
	lightOnDark, darkOnDark := onDark(own.Light), onDark(own.Dark)
	out := make([]ds.Token, 0, len(theme.Tokens)+1)
	for _, token := range append(theme.Tokens, ds.Token{Name: "--fw-color-scheme", Light: "light", Dark: "dark"}) {
		was := token
		if !lightStays {
			if lightOnDark {
				token.Light = was.Dark
			}
			token.Light = cmp.Or(light[token.Name], token.Light)
		}
		if !darkStays {
			if !darkOnDark {
				token.Dark = was.Light
			}
			token.Dark = cmp.Or(dark[token.Name], token.Dark)
		}
		out = append(out, token)
	}
	return out
}

// inksOf returns the tokens that follow from the colours of one mode. Lines and raised grounds lie
// between the panel and the text.
func inksOf(p settings.Palette) map[string]string {
	mix := func(text string) string {
		return "color-mix(in srgb, " + p.Text + " " + text + ", " + p.Panel + ")"
	}
	return map[string]string{
		"--fw-bg": p.Page, "--fw-surface": p.Panel, "--fw-surface-elev": p.Panel,
		"--fw-surface-alt": mix("7%"), "--fw-surface-hover": mix("13%"), "--fw-border": mix("20%"), "--fw-steel": mix("20%"),
		"--fw-fg": p.Text, "--fw-fg-soft": p.Text, "--fw-muted": p.Quiet, "--fw-border-strong": p.Quiet,
		"--fw-emerald": p.MoneyIn, "--fw-rose": p.Wrong, "--fw-red-ink": p.Page,
	}
}

// paletteOf returns the colours of a theme as the kernel writes them.
func paletteOf(theme ds.Config, mode string) settings.Palette {
	value := func(name string) string { return strings.ToLower(theme.ValueIn(name, mode)) }
	return settings.Palette{Page: value("--fw-bg"), Panel: value("--fw-surface"), Text: value("--fw-fg"),
		Quiet: value("--fw-muted"), MoneyIn: value("--fw-emerald"), Wrong: value("--fw-rose")}
}

// onDark reports whether the text is lighter than the page. It weighs the colours roughly, which is
// enough for two that can be told apart.
func onDark(p settings.Palette) bool {
	light := func(colour string) uint64 {
		n, _ := strconv.ParseUint(strings.TrimPrefix(colour, "#"), 16, 32)
		return 3*(n>>16&0xff) + 6*(n>>8&0xff) + n&0xff
	}
	return light(p.Text) > light(p.Page)
}

// styles returns the CSS that turns the look of CashFlux into the household's, or nothing while they
// are the same.
func (c chosen) styles() string {
	if c.Standard || c.Colours == (settings.OwnColours{}) {
		return ""
	}
	theirs, ours := c.theme(), design.Theme()
	modes := []string{"light", "dark", "contrast"}
	vars := map[string][]css.VarDecl{}
	for _, name := range changeable(ours, theirs) {
		var values [3]string
		differs := false
		for i, mode := range modes {
			values[i] = theirs.ValueIn(name, mode)
			differs = differs || values[i] != ours.ValueIn(name, mode)
		}
		if !differs {
			continue
		}
		for i, mode := range modes {
			vars[mode] = append(vars[mode], css.VarDecl{Name: name, Value: values[i]})
		}
	}
	rules := []css.GlobalRule{css.RootVars(vars["light"]...)}
	for _, mode := range modes {
		rules = append(rules, css.Theme(`[data-theme="`+mode+`"]`, vars[mode]...))
	}
	if c.Look.Scale > 0 {
		rules = append(rules, css.Global(css.LayerBase, ":root", css.Decls("font-size: "+strconv.Itoa(c.Look.Scale)+"%")))
	}
	if c.Look.Scale > 100 {
		rules = append(rules, design.LargeTextRules(c.Look.Scale)...)
	}
	if c.Look.Still {
		rules = append(rules, css.Global(css.LayerReset, "*, *::before, *::after", css.Decls(
			"transition-duration: 0.01ms !important; transition-delay: 0s !important; animation-duration: 0.01ms !important; animation-delay: 0s !important; animation-iteration-count: 1 !important; scroll-behavior: auto !important")))
	}
	return css.RenderGlobalCSS(rules)
}

// paper returns the colour of the page in a mode. The bar of a phone has it, too.
func (c chosen) paper(mode string) string {
	theme := design.Theme()
	if !c.Standard && c.Colours != (settings.OwnColours{}) {
		theme = c.theme()
	}
	return theme.ValueIn("--fw-bg", mode)
}

// changeable lists every token that one of the themes sets, once.
func changeable(themes ...ds.Config) []string {
	var names []string
	seen := map[string]bool{}
	for _, theme := range themes {
		for _, token := range theme.Overrides() {
			if !seen[token.Name] {
				seen[token.Name] = true
				names = append(names, token.Name)
			}
		}
	}
	return names
}

// lookNode carries the household's look for the whole document: drawers and messages are drawn
// outside the shell, so tokens on an element of the shell would not reach them.
func lookNode(look *design.Data[chosen]) h.Node {
	return h.Style(h.Text(func(t *rx.Track) string {
		c, _ := look.Get(t)
		return c.css
	}))
}
