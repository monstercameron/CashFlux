// SPDX-License-Identifier: MIT

package design

import (
	"math"
	"strconv"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/css"
)

// TestTitleInBarRequiresWideMedia ensures browser text scaling drops the page title back into flow
// instead of clamping it to 0 px inside the fixed top bar.
func TestTitleInBarRequiresWideMedia(t *testing.T) {
	rendered := strings.ReplaceAll(css.RenderGlobalCSS(titleInBar()), " ", "")
	if !strings.Contains(rendered, "@media(min-width:56.25rem){") {
		t.Errorf("titleInBar() must be guarded by (min-width: 56.25rem):\n%s", rendered)
	}
}

func TestPrintStopsHeadingGlyphAnimation(t *testing.T) {
	rendered := strings.ReplaceAll(css.RenderGlobalCSS(paperCSS(Theme())), " ", "")
	if !strings.Contains(rendered, `@mediaprint{[data-page]>header>h1[data-anim],[data-page]>header>h1[data-anim]*{animation:none!important;`) {
		t.Errorf("paperCSS must disable heading glyph animations in print:\n%s", rendered)
	}
}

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

// The amount of a transfer without an account stood to the right of all other fields, beside an empty sign.
func TestAFieldWithoutASignHasNoRoomForOne(t *testing.T) {
	if rendered := strings.ReplaceAll(css.RenderGlobalCSS(oneLook()), " ", ""); !strings.Contains(rendered, "span:empty:has(+input){display:none}") {
		t.Error("an empty sign before a field keeps its room")
	}
}

// "Clear" under a chosen file was filled like "Attach document", so that a drawer had two main buttons.
func TestTheButtonThatEmptiesAFieldForFilesIsQuiet(t *testing.T) {
	const rule = `div:has(>input[type="file"])+button{align-self:flex-start;border-color:transparent;background:none`
	if rendered := strings.ReplaceAll(css.RenderGlobalCSS(oneLook()), " ", ""); !strings.Contains(rendered, rule) {
		t.Errorf("no rule %s", rule)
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

func TestLargeTextTitleTakesOwnLine(t *testing.T) {
	rendered := strings.ReplaceAll(css.RenderGlobalCSS(titleInBar()), " ", "")
	want := `:root:has([data-large-text="true"])[data-page]>header>h1{flex-basis:100%`
	if !strings.Contains(rendered, want) {
		t.Fatalf("titleInBar() missing large-text full-line heading rule %s in:\n%s", want, rendered)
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

func TestMobileScopeChipsStayCompact(t *testing.T) {
	rendered := strings.ReplaceAll(css.RenderGlobalCSS(layout()), " ", "")
	for _, want := range []string{
		`[data-scope]>[data-row="true"]>:has(>button[id$="-remove"]){flex:01auto;inline-size:fit-content;max-inline-size:100%`,
		`[data-scope]:has(>button[id$="-remove"])>button[id$="-remove"]{flex:00auto`,
	} {
		if !strings.Contains(rendered, want) {
			t.Errorf("layout() CSS missing %s in:\n%s", want, rendered)
		}
	}
}
