// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package shell

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/anim"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"

	"github.com/monstercameron/CashFlux/internal/contrast"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// device is what the settings ask of the browser. The look asks nothing of it.
type device struct{ settings.Host }

func appearance(t *testing.T, area settings.API) settings.Appearance {
	t.Helper()
	a, err := area.Appearance(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return a
}

// The kernel offers and checks colours against the ones it thinks CashFlux has.
func TestTheKernelKnowsTheColoursOfTheApp(t *testing.T) {
	a := appearance(t, settings.NewWithHost(kerneltest.New(t).Kernel, device{}))
	for mode, p := range map[string]settings.Palette{"light": a.Colours.Light, "dark": a.Colours.Dark} {
		if want := paletteOf(design.Theme(), mode); p != want {
			t.Errorf("%s: the kernel says %+v, the app has %+v", mode, p, want)
		}
	}
	if got, want := (ds.Pair{Light: strings.ToUpper(a.Accent.Light), Dark: strings.ToUpper(a.Accent.Dark)}), design.Theme().Accent; got != want {
		t.Errorf("the kernel says the accent is %+v, the app has %+v", got, want)
	}
}

func TestLinksCanBeReadInEveryAccent(t *testing.T) {
	area := settings.NewWithHost(kerneltest.New(t).Kernel, device{})
	a := appearance(t, area)
	black := a.Colours
	black.Light = settings.Palette{Page: "#000000", Panel: "#101010", Text: "#ffffff", Quiet: "#c0c0c0", MoneyIn: "#7fcf9f", Wrong: "#ff8f82"}
	for _, own := range []*settings.OwnColours{nil, &black} {
		for _, accent := range append([]string{""}, a.Accents...) {
			chosen := a
			chosen.Look.Accent, chosen.Look.Own = accent, own
			if own != nil {
				chosen.Colours = *own
			}
			links, err := linkInks(t.Context(), area, chosen)
			if err != nil {
				t.Fatal(err)
			}
			if own == nil && accent == "" {
				if !links.IsZero() {
					t.Errorf("the standard accent changes the links to %+v", links)
				}
				continue
			}
			for ink, p := range map[string]settings.Palette{links.Light: chosen.Colours.Light, links.Dark: chosen.Colours.Dark} {
				for _, ground := range []string{p.Page, p.Panel} {
					if ratio, err := contrast.Ratio(ink, ground); err != nil || ratio < 4.5 {
						t.Errorf("accent %s: the link %s on %s has %.2f (%v)", accent, ink, ground, ratio, err)
					}
				}
			}
		}
	}
}

// What a theme does not choose itself, such as the inks of charts and areas, can be seen on it all the same.
func TestEverythingCanBeSeenInEveryTheme(t *testing.T) {
	area := settings.NewWithHost(kerneltest.New(t).Kernel, device{})
	standard := appearance(t, area)
	for _, each := range standard.Themes {
		a := standard
		a.Look.Theme, a.Colours, a.Accent = each.ID, each.Colours, each.Accent
		links, err := linkInks(t.Context(), area, a)
		if err != nil {
			t.Fatal(err)
		}
		theme := chosen{Appearance: a, links: links}.theme()
		for mode, p := range map[string]settings.Palette{"light": each.Colours.Light, "dark": each.Colours.Dark} {
			if each.ID != "" && !strings.EqualFold(theme.ValueIn("--fw-bg", mode), p.Page) {
				t.Errorf("%s, %s: the page is %s", each.ID, mode, theme.ValueIn("--fw-bg", mode))
			}
			needs := map[string]float64{"--fw-amber": 4.5}
			for n := range 8 {
				needs["--fw-chart-"+strconv.Itoa(n+1)] = 3
			}
			for name, least := range needs {
				for _, ground := range []string{p.Page, p.Panel} {
					if ratio, err := contrast.Ratio(theme.ValueIn(name, mode), ground); err != nil || ratio < least {
						t.Errorf("%s, %s: %s has %.2f on %s (%v)", each.ID, mode, name, ratio, ground, err)
					}
				}
			}
			if ratio, err := contrast.Ratio(theme.ValueIn("--fw-cyan-ink", mode), theme.ValueIn("--fw-blue", mode)); err != nil || ratio < 4.5 {
				t.Errorf("%s, %s: the words of a button have %.2f (%v)", each.ID, mode, ratio, err)
			}
		}
	}
}

func TestStylesHoldWhatIsDifferent(t *testing.T) {
	a := appearance(t, settings.NewWithHost(kerneltest.New(t).Kernel, device{}))
	if css := (chosen{Appearance: a}).styles(); css != "" {
		t.Errorf("the standard look brings styles of its own: %s", css)
	}
	if css := (chosen{}).styles(); css != "" {
		t.Errorf("a look that is not known yet brings styles: %s", css)
	}
	night := a.Colours
	night.Light = settings.Palette{Page: "#000000", Panel: "#101010", Text: "#ffffff", Quiet: "#c0c0c0", MoneyIn: "#7fcf9f", Wrong: "#ff8f82"}
	for name, test := range map[string]struct {
		change     func(*settings.Look)
		have, lack []string
	}{
		"round":  {func(l *settings.Look) { l.Corners = settings.CornersRound }, []string{"--fw-radius-lg:20px"}, []string{"--fw-bg:", "--fw-font-body:"}},
		"square": {func(l *settings.Look) { l.Corners = settings.CornersSquare }, []string{"--fw-radius-lg:4px"}, nil},
		"device": {func(l *settings.Look) { l.Typeface = settings.TypefaceDevice }, []string{"--fw-font-body:", "--fw-font-display:"}, []string{"--fw-radius-lg:"}},
		"serif":  {func(l *settings.Look) { l.Typeface = settings.TypefaceSerif }, []string{`--fw-font-body:"Besley"`}, []string{"--fw-font-display:"}},
		"tight":  {func(l *settings.Look) { l.Compact = true }, []string{"--fw-space-md:0.7rem", "--fw-control-py-md:0.35rem"}, []string{"--fw-bg:"}},
		"large":  {func(l *settings.Look) { l.Scale = 125 }, []string{"font-size:125%", "(max-width:17.5rem){:root{--fw-gutter-site"}, nil},
		"still":  {func(l *settings.Look) { l.Still = true }, []string{"transition-duration:0.01ms !important"}, nil},
		// The light mode is a dark one here, so what nobody can choose comes from the dark mode. The
		// dark mode is that of CashFlux and stays as it is.
		"night": {func(l *settings.Look) { l.Own = &night }, []string{"--fw-bg:#000000", "--fw-color-scheme:dark", "--fw-chart-1:#7EDBA6"}, []string{"--fw-bg:#18231e"}},
	} {
		t.Run(name, func(t *testing.T) {
			c := chosen{Appearance: a}
			c.Standard = false
			test.change(&c.Look)
			css := strings.ReplaceAll(c.styles(), ": ", ":")
			for _, want := range test.have {
				if !strings.Contains(css, want) {
					t.Errorf("%q is missing in %s", want, css)
				}
			}
			for _, not := range test.lack {
				if strings.Contains(css, not) {
					t.Errorf("%q does not belong into %s", not, css)
				}
			}
		})
	}
}

// The colours of CashFlux, chosen by hand, are CashFlux.
func TestTheSameColoursChangeNothing(t *testing.T) {
	theme := design.Theme()
	same := settings.OwnColours{Light: paletteOf(theme, "light"), Dark: paletteOf(theme, "dark")}
	if got := repaint(design.Theme(), same); !slices.Equal(got[:len(theme.Tokens)], theme.Tokens) {
		t.Errorf("%+v", got)
	}
}

func TestTheHouseholdCanSwitchMovementOff(t *testing.T) {
	ctx, owner := rx.NewRootContext(t.Context())
	defer owner.Dispose()
	ctx = WithMotion(ctx)
	still := anim.MotionPreference(ctx)
	wish := rx.MustUse(ctx, stillKey)
	for _, want := range []bool{false, true, false} {
		wish.Set(want)
		if got := still(rx.Untracked()); got != want {
			t.Errorf("asked for %v, got %v", want, got)
		}
	}
}

// The bar of a phone takes the colour that the shell names, so it has to be the one the page is drawn with.
func TestThePaperIsThatOfTheChosenTheme(t *testing.T) {
	a := appearance(t, settings.NewWithHost(kerneltest.New(t).Kernel, device{}))
	ours := design.Theme()
	for _, mode := range []string{"light", "dark", "contrast"} {
		want := ours.ValueIn("--fw-bg", mode)
		if got := (chosen{}).paper(mode); got != want {
			t.Errorf("not known yet, %s: %s, the page is %s", mode, got, want)
		}
		if got := (chosen{Appearance: a}).paper(mode); got != want {
			t.Errorf("standard, %s: %s, the page is %s", mode, got, want)
		}
	}
	for _, each := range a.Themes {
		c := chosen{Appearance: a}
		c.Standard, c.Look.Theme, c.Colours, c.Accent = false, each.ID, each.Colours, each.Accent
		for mode, p := range map[string]settings.Palette{"light": each.Colours.Light, "dark": each.Colours.Dark} {
			if got := c.paper(mode); !strings.EqualFold(got, p.Page) {
				t.Errorf("%s, %s: %s, the page is %s", each.ID, mode, got, p.Page)
			}
		}
	}
}
