// SPDX-License-Identifier: MIT

package design

import (
	"math"
	"strconv"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/css"
)

// titleInBar's tabbed overlap rule must exclude desktop opening headers so tabs never cover [data-subrow].
func TestOpeningHeadExcludedFromTabbedOverlapRule(t *testing.T) {
	rendered := css.RenderGlobalCSS(titleInBar())
	want := `header:not([data-opening-head="true"]):has(+ div > [role="tablist"]):has([data-scope], [data-actions] > *)`
	if !strings.Contains(rendered, want) {
		t.Errorf("missing %s in:\n%s", want, rendered)
	}
	bad := `header:has(+ div > [role="tablist"]):has([data-scope], [data-actions] > *)`
	if strings.Contains(rendered, bad) {
		t.Errorf("unexpected unfiltered selector %s in:\n%s", bad, rendered)
	}
	wrap := `[data-opening-head="true"] > [data-actions]`
	if !strings.Contains(rendered, wrap) || !strings.Contains(rendered, "flex-wrap:wrap") {
		t.Errorf("missing wrapping rule for opening header actions in:\n%s", rendered)
	}
}

// Desktop bar page titles give Besley overhang room via padding + matching negative margin while
// keeping text-overflow: ellipsis intact, and do not reset [data-title-text]'s margin-block.
func TestDesktopBarTitleGivesGlyphOverhangRoom(t *testing.T) {
	rendered := strings.ReplaceAll(css.RenderGlobalCSS(titleInBar()), " ", "")
	for _, want := range []string{
		`padding-inline-end:0.2em;border-block-end:`,
		`>[data-title-text]{min-inline-size:0;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;padding-inline-end:0.2em;margin-inline-end:-0.2em;padding-block:0.35em;margin-block:-0.35em}`,
		`>span:not([data-title-text]){margin-block:0;translate:none}`,
	} {
		if !strings.Contains(rendered, want) {
			t.Errorf("titleInBar() CSS missing %s in:\n%s", want, rendered)
		}
	}
}

func relativeLuminance(hex string) float64 {
	hex = strings.TrimPrefix(hex, "#")
	channel := func(i int) float64 {
		v, _ := strconv.ParseUint(hex[i:i+2], 16, 8)
		s := float64(v) / 255
		if s <= 0.03928 {
			return s / 12.92
		}
		return math.Pow((s+0.055)/1.055, 2.4)
	}
	return 0.2126*channel(0) + 0.7152*channel(2) + 0.0722*channel(4)
}

func contrastRatio(a, b string) float64 {
	l1, l2 := relativeLuminance(a), relativeLuminance(b)
	if l1 < l2 {
		l1, l2 = l2, l1
	}
	return (l1 + 0.05) / (l2 + 0.05)
}

func TestPlaceholderContrastRuleAndTokens(t *testing.T) {
	rendered := strings.ReplaceAll(css.RenderGlobalCSS(layout()), " ", "")
	want := `:is(input,textarea)::placeholder{color:var(--fw-muted);opacity:1`
	if !strings.Contains(rendered, want) {
		t.Fatalf("missing placeholder rule %s in:\n%s", want, rendered)
	}
	theme := Theme()
	for _, mode := range []string{"light", "dark"} {
		muted := theme.ValueIn("--fw-muted", mode)
		for _, bg := range []string{"--fw-bg", "--fw-surface", "--fw-surface-elev"} {
			ground := theme.ValueIn(bg, mode)
			if r := contrastRatio(muted, ground); r < 4.5 {
				t.Errorf("%s placeholder contrast %s on %s = %.2f:1, want >= 4.5:1", mode, muted, ground, r)
			}
		}
	}
}

func TestScrollLockPreservesStickyChrome(t *testing.T) {
	rendered := strings.ReplaceAll(css.RenderGlobalCSS(layout()), " ", "")
	want := `body[style*="overflow:hidden"]{overflow:clip!important`
	if !strings.Contains(rendered, want) {
		t.Fatalf("missing scroll-lock sticky fix %s in:\n%s", want, rendered)
	}
}

// R7-7-9, R7-7-10, R7-7-12: empty page buttons start on the left, stacked empty pages sit at the same
// top offset as direct ones, and slider/meter/progress readouts use the body typeface.
func TestEmptyPageLookAndGaugeReadoutFont(t *testing.T) {
	rendered := strings.ReplaceAll(css.RenderGlobalCSS(oneLook()), " ", "")
	for _, want := range []string{
		`--w-empty-justify:flex-start`,
		`[data-page]>div:not(:has([role="tablist"],section,article))[data-align=""][data-layout]:not([data-compact="true"])`,
		`>div>label+span`,
		`font-family:var(--fw-font-body);font-variant-numeric:tabular-numslining-nums;letter-spacing:normal`,
		`@media(max-width:20rem)`,
		`padding-inline:min(var(--fw-space-md),4vw)`,
	} {
		if !strings.Contains(rendered, want) {
			t.Errorf("oneLook() CSS missing %s in:\n%s", want, rendered)
		}
	}
}

// R7B-6-8: at 320-360 px with 200% text (<= 20rem), dock buttons keep overflow-wrap: normal by
// excluding [data-dock] from the generic page-button override and stacking the dock vertically,
// while narrow buttons and notices use hyphens: auto so English and Spanish words never split mid-word.
func TestNarrow200WordWrapRules(t *testing.T) {
	lookCSS := strings.ReplaceAll(css.RenderGlobalCSS(oneLook()), " ", "")
	for _, want := range []string{
		`:not([data-dock]*)`,
		`hyphens:auto`,
		`[data-notice]>span:not(:first-child){flex:11100%;min-inline-size:0;hyphens:auto}`,
	} {
		if !strings.Contains(lookCSS, want) {
			t.Errorf("oneLook() missing R7B-6-8 rule %s in:\n%s", want, lookCSS)
		}
	}
	dockCSS := strings.ReplaceAll(css.RenderGlobalCSS(dockRules()), " ", "")
	for _, want := range []string{
		`@media(max-width:20rem){[data-dock]{flex-direction:column;align-items:stretch}}`,
		`@media(max-width:20rem){[data-dock]>div{flex:11auto;inline-size:100%}}`,
	} {
		if !strings.Contains(dockCSS, want) {
			t.Errorf("dockRules() missing R7B-6-8 rule %s in:\n%s", want, dockCSS)
		}
	}
}

// The actions beside an opening answer stand level with its first line before the answer has come. An
// offset that waits for [data-lead] would add to the one of actionsStyle and move them 3 px down then.
func TestOpeningHeadActionsDoNotWaitForTheAnswer(t *testing.T) {
	for _, rule := range strings.Split(css.RenderGlobalCSS(titleInBar()), "}") {
		selector, declarations, _ := strings.Cut(rule, "{")
		if strings.Contains(selector, "[data-actions]") && strings.Contains(selector, ":has([data-lead])") && strings.Contains(declarations, "padding-block-start") {
			t.Errorf("the actions move when the answer comes: %s}", rule)
		}
	}
}
