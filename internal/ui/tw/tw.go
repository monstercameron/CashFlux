// SPDX-License-Identifier: MIT

// Package tw is CashFlux's typed, Tailwind-compatible utility vocabulary, built on
// the GoWebComponents css engine (Layer-1 css + the css/u utilities). It exists to
// retire the runtime Tailwind CDN (C91): every utility class the app used as a
// string is recreated here as a typed Go symbol that emits the *exact same* CSS
// the Tailwind v3 default config produced, via the css registry/Sink (so the CSS
// is injected at runtime into <style id="gwc-css"> with no external dependency and
// works offline).
//
// Usage at a call site mirrors the old string form, mixing semantic app classes
// (kept as literal strings — they live in the hand-written design-system stylesheet)
// with typed utilities:
//
//	// before: ClassStr("btn btn-primary inline-flex items-center gap-1.5")
//	css.Class("btn btn-primary", tw.InlineFlex, tw.ItemsCenter, tw.Gap15)
//
// Values match Tailwind's defaults exactly (spacing = n×0.25rem, the type scale's
// font-size+line-height pairs, etc.) so the migration is visually lossless. Custom
// palette tokens (base/tile/line/hover/fg/dim/faint/up/down/warn) use the exact
// hex from the former inline tailwind.config; switching them to theme CSS vars is a
// deliberate follow-up (theming reconciliation), kept separate to keep this change
// parity-safe. Border utilities re-include border-style:solid because dropping the
// CDN also drops Tailwind's preflight (which set border-style globally).
package tw

import (
	"github.com/monstercameron/CashFlux/internal/tokens"
	"github.com/monstercameron/GoWebComponents/v8/css"
)

// raw is a brief alias for css.Raw (an exact property:value declaration).
func raw(prop, val string) css.Rule { return css.Raw(prop, val) }

// --- display & layout ---------------------------------------------------------
var (
	Block       = css.Display.Block
	InlineBlock = css.Display.InlineBlock
	Flex        = css.Display.Flex
	InlineFlex  = css.Display.InlineFlex
	Grid        = css.Display.Grid

	FlexCol  = css.FlexDir.Col
	FlexWrap = raw("flex-wrap", "wrap")
	Flex1    = raw("flex", "1 1 0%")

	GridCols2 = raw("grid-template-columns", "repeat(2, minmax(0, 1fr))")
	GridCols3 = raw("grid-template-columns", "repeat(3, minmax(0, 1fr))")

	ItemsStart       = css.Items.Start
	ItemsCenter      = css.Items.Center
	ItemsEnd         = css.Items.End
	JustifyStart     = css.Justify.Start
	JustifyCenter    = css.Justify.Center
	JustifyBetween   = css.Justify.Between
	JustifyEnd       = raw("justify-content", "flex-end")
	ContentStart     = raw("align-content", "flex-start")
	PlaceItemsCenter = raw("place-items", "center")
	SelfStart        = raw("align-self", "flex-start")

	Relative = css.Position.Relative
	Absolute = css.Position.Absolute
	Sticky   = css.Position.Sticky
	Top0     = raw("top", "0")
	TopFull  = raw("top", "100%")
	Right1   = raw("right", "0.25rem")
	Z20      = raw("z-index", "20")
	Z30      = raw("z-index", "30")
)

// --- flex/grid gap (shared internal/tokens scale) -----------------------------
var (
	Gap05 = raw("gap", tokens.Space1)
	Gap1  = raw("gap", tokens.Space1)
	Gap15 = raw("gap", tokens.Space2)
	Gap2  = raw("gap", tokens.Space2)
	Gap25 = raw("gap", tokens.Space3)
	Gap3  = raw("gap", tokens.Space3)
	Gap4  = raw("gap", tokens.Space4)
	Gap5  = raw("gap", tokens.Space5)

	GapX4 = raw("column-gap", tokens.Space4)
	GapX7 = raw("column-gap", tokens.Space6)
	GapY1 = raw("row-gap", tokens.Space1)
)

// --- space-y (margin-top on every non-first child) ----------------------------
var (
	SpaceY15 = css.Child(css.Sel("* + *"), raw("margin-top", tokens.Space2))
	SpaceY25 = css.Child(css.Sel("* + *"), raw("margin-top", tokens.Space3))
	SpaceY4  = css.Child(css.Sel("* + *"), raw("margin-top", tokens.Space4))
)

// --- margin (shared internal/tokens scale) ------------------------------------
var (
	MlN1   = raw("margin-left", "calc("+tokens.Space1+" * -1)")
	M3     = raw("margin", tokens.Space3)
	MAuto  = css.Margin(css.Auto)
	Mb1    = raw("margin-bottom", tokens.Space1)
	Mb2    = raw("margin-bottom", tokens.Space2)
	Mb3    = raw("margin-bottom", tokens.Space3)
	MlAuto = raw("margin-left", "auto")
	Mr2    = raw("margin-right", tokens.Space2)
	Mt05   = raw("margin-top", tokens.Space1)
	Mt1    = raw("margin-top", tokens.Space1)
	Mt15   = raw("margin-top", tokens.Space2)
	Mt2    = raw("margin-top", tokens.Space2)
	Mt3    = raw("margin-top", tokens.Space3)
	Mt5    = raw("margin-top", tokens.Space5)
	Mt045  = raw("margin-top", tokens.Space2)
	MtAuto = raw("margin-top", "auto")
	Mx3    = css.MarginX(css.Length(tokens.Space3))
	MxAuto = css.MarginX(css.Auto)
	My2    = css.MarginY(css.Length(tokens.Space2))
)

// --- padding (shared internal/tokens scale) -----------------------------------
var (
	P1    = raw("padding", tokens.Space1)
	P3    = raw("padding", tokens.Space3)
	P10px = raw("padding", tokens.Space3)
	Pb1   = raw("padding-bottom", tokens.Space1)
	Pb2   = raw("padding-bottom", tokens.Space2)
	Pr1   = raw("padding-right", tokens.Space1)
	Pr3   = raw("padding-right", tokens.Space3)
	Pt15  = raw("padding-top", tokens.Space2)
	Pt2   = raw("padding-top", tokens.Space2)
	Pt3   = raw("padding-top", tokens.Space3)
	Pt4   = raw("padding-top", tokens.Space4)
	Px1   = css.PaddingX(css.Length(tokens.Space1))
	Px15  = css.PaddingX(css.Length(tokens.Space2))
	Px2   = css.PaddingX(css.Length(tokens.Space2))
	Px3   = css.PaddingX(css.Length(tokens.Space3))
	Px35  = css.PaddingX(css.Length(tokens.Space4))
	Px5   = css.PaddingX(css.Length(tokens.Space5))
	Px6   = css.PaddingX(css.Length(tokens.Space5))
	Py05  = css.PaddingY(css.Length(tokens.Space1))
	Py1   = css.PaddingY(css.Length(tokens.Space1))
	Py15  = css.PaddingY(css.Length(tokens.Space2))
	Py2   = css.PaddingY(css.Length(tokens.Space2))
	Py25  = css.PaddingY(css.Length(tokens.Space3))
)

// --- sizing (w/h n×0.25rem; named fractions/keywords as Tailwind) -------------
var (
	W2    = css.W(css.Rem(0.5))
	W25   = css.W(css.Rem(0.625))
	W3    = css.W(css.Rem(0.75))
	W35   = css.W(css.Rem(0.875))
	W4    = css.W(css.Rem(1))
	W5    = css.W(css.Rem(1.25))
	W7    = css.W(css.Rem(1.75))
	W8    = css.W(css.Rem(2))
	W9    = css.W(css.Rem(2.25))
	W10   = css.W(css.Rem(2.5))
	W16   = css.W(css.Rem(4))
	W24   = css.W(css.Rem(6))
	W18px = css.W(css.Px(18))
	WFull = css.W(css.Full)

	H2      = css.H(css.Rem(0.5))
	H25     = css.H(css.Rem(0.625))
	H3      = css.H(css.Rem(0.75))
	H35     = css.H(css.Rem(0.875))
	H4      = css.H(css.Rem(1))
	H5      = css.H(css.Rem(1.25))
	H7      = css.H(css.Rem(1.75))
	H8      = css.H(css.Rem(2))
	H9      = css.H(css.Rem(2.25))
	H10     = css.H(css.Rem(2.5))
	H14     = css.H(css.Rem(3.5))
	H18px   = css.H(css.Px(18))
	HFull   = css.H(css.Full)
	HScreen = raw("height", "100vh")

	MinW0    = raw("min-width", "0")
	MinW150  = raw("min-width", "150px")
	MaxH55vh = raw("max-height", "55vh")
	MaxHFull = raw("max-height", "100%")
	MaxW160  = raw("max-width", "160px")
	MaxW85   = raw("max-width", "85%")
	MaxWFull = raw("max-width", "100%")
)

// --- typography (shared internal/tokens scale) --------------------------------
var (
	FontXS   = css.FontSize(css.Length(tokens.FontSizeXS))
	FontSM   = css.FontSize(css.Length(tokens.FontSizeSM))
	FontMD   = css.FontSize(css.Length(tokens.FontSizeMD))
	FontLG   = css.FontSize(css.Length(tokens.FontSizeLG))
	FontXL   = css.FontSize(css.Length(tokens.FontSizeXL))
	Font2XL  = css.FontSize(css.Length(tokens.FontSize2XL))
	FontHero = css.FontSize(css.Length(tokens.FontSizeHero))

	// Semantic font-size + line-height pairs
	TextXs   = []css.Rule{FontXS, raw("line-height", "1rem")}
	TextBase = []css.Rule{FontLG, raw("line-height", "1.5rem")}
	TextLg   = []css.Rule{FontXL, raw("line-height", "1.75rem")}

	TextCenter = raw("text-align", "center")
	TextLeft   = raw("text-align", "left")
	TextRight  = raw("text-align", "right")

	// Canonical font-family tokens (3)
	FontSans    = raw("font-family", tokens.FontSans)
	FontSerif   = raw("font-family", tokens.FontSerif)
	FontMono    = raw("font-family", tokens.FontMono)
	FontDisplay = FontSerif

	// Canonical font-weight tokens (3)
	WeightRegular  = raw("font-weight", tokens.FontWeightRegular)
	WeightMedium   = raw("font-weight", tokens.FontWeightMedium)
	WeightSemibold = raw("font-weight", tokens.FontWeightSemibold)
	FontMedium     = WeightMedium
	FontSemibold   = WeightSemibold

	LeadingNone   = raw("line-height", "1")
	LeadingTight  = raw("line-height", "1.25")
	TrackingTight = raw("letter-spacing", "-0.025em")
	Tracking008   = raw("letter-spacing", "0.08em")
	Uppercase     = raw("text-transform", "uppercase")
	Underline     = raw("text-decoration-line", "underline")

	Truncate          = []css.Rule{raw("overflow", "hidden"), raw("text-overflow", "ellipsis"), raw("white-space", "nowrap")}
	WhitespacePreWrap = raw("white-space", "pre-wrap")
	// LineClamp2 truncates multi-line text to two lines with a clean ellipsis at a
	// word boundary (vs Truncate, which clips a single line mid-word).
	LineClamp2 = []css.Rule{raw("display", "-webkit-box"), raw("-webkit-line-clamp", "2"), raw("-webkit-box-orient", "vertical"), raw("overflow", "hidden")}
)

// --- color (shared internal/tokens semantic palette) --------------------------
var (
	BgBase     = css.Bg(css.Color(tokens.ColorBg))
	BgFg       = css.Bg(css.Color(tokens.ColorText))
	BgAccent   = css.Bg(css.Color(tokens.ColorAccent))
	BgDown     = css.Bg(css.Color(tokens.ColorDown))
	BgUp       = css.Bg(css.Color(tokens.ColorUp))
	TextFg     = css.TextColor(css.Color(tokens.ColorText))
	TextDim    = css.TextColor(css.Color(tokens.ColorTextDim))
	TextFaint  = css.TextColor(css.Color(tokens.ColorTextFaint))
	TextDown   = css.TextColor(css.Color(tokens.ColorDown))
	TextUp     = css.TextColor(css.Color(tokens.ColorUp))
	TextWarn   = css.TextColor(css.Color(tokens.ColorWarn))
	TextDanger = css.TextColor(css.Color(tokens.ColorDanger))

	// tinted backgrounds / borders (theme-adaptive via color-mix)
	BgAmber10     = css.Bg(css.Color("color-mix(in srgb, " + tokens.ColorWarn + " 12%, transparent)"))
	BorderAmber50 = raw("border-color", "color-mix(in srgb, "+tokens.ColorWarn+" 50%, transparent)")
	BgSky10       = css.Bg(css.Color("color-mix(in srgb, " + tokens.ColorBrand + " 12%, transparent)"))
	BgBlack04     = css.Bg(css.Color(tokens.ColorTintSubtle))

	HoverBgHover = css.Hover(css.Bg(css.Color(tokens.ColorHover)))
	HoverTextFg  = css.Hover(css.TextColor(css.Color(tokens.ColorText)))
)

// --- border & radius (shared internal/tokens) ---------------------------------
var (
	Border         = []css.Rule{raw("border-width", "1px"), raw("border-style", "solid")}
	BorderB        = []css.Rule{raw("border-bottom-width", "1px"), raw("border-bottom-style", "solid")}
	BorderT        = []css.Rule{raw("border-top-width", "1px"), raw("border-top-style", "solid")}
	BorderHairline = raw("border", tokens.BorderHairline)
	BorderSubtle   = raw("border", tokens.BorderSubtle)
	BorderStrong   = raw("border", tokens.BorderStrong)
	BorderDashed   = raw("border", tokens.BorderDashed)

	BorderLine   = raw("border-color", tokens.ColorBorder)
	BorderLine70 = raw("border-color", tokens.ColorBorderSubtle)

	Radius0     = raw("border-radius", tokens.Radius0)
	RadiusSM    = raw("border-radius", tokens.RadiusSM)
	RadiusMD    = raw("border-radius", tokens.RadiusMD)
	RadiusLG    = raw("border-radius", tokens.RadiusLG)
	RadiusPill  = raw("border-radius", tokens.RadiusPill)
	Rounded     = RadiusSM
	Rounded4    = RadiusSM
	RoundedXl   = RadiusLG
	Rounded2xl  = RadiusLG
	RoundedFull = RadiusPill
)

// --- effects & motion (shared internal/tokens) --------------------------------
var (
	ShadowSM  = raw("box-shadow", tokens.ShadowSM)
	ShadowMD  = raw("box-shadow", tokens.ShadowMD)
	ShadowLg  = raw("box-shadow", tokens.ShadowMD)
	Opacity0  = css.OpacityNum(css.Num(0))
	Opacity60 = css.OpacityNum(css.Num(0.6))

	HoverOpacity100             = css.Hover(css.OpacityNum(css.Num(1)))
	GroupHoverOpacity100        = css.DefineVariant(".group:hover &")(css.OpacityNum(css.Num(1)))
	GroupFocusWithinOpacity100  = css.DefineVariant(".group:focus-within &")(css.OpacityNum(css.Num(1)))
	MotionSafeTransitionOpacity = css.Media(css.RawMedia("(prefers-reduced-motion: no-preference)"), raw("transition-property", "opacity"), raw("transition-duration", tokens.MotionFast))
)

// --- misc ---------------------------------------------------------------------
var (
	CursorGrab     = raw("cursor", "grab")
	CursorPointer  = raw("cursor", "pointer")
	OverflowHidden = raw("overflow", "hidden")
	OverflowYAuto  = raw("overflow-y", "auto")
	ObjectContain  = raw("object-fit", "contain")
	ObjectCover    = raw("object-fit", "cover")

	// sr-only: visually hidden but screen-reader accessible.
	SrOnly = []css.Rule{
		raw("position", "absolute"), raw("width", "1px"), raw("height", "1px"),
		raw("padding", "0"), raw("margin", "-1px"), raw("overflow", "hidden"),
		raw("clip", "rect(0, 0, 0, 0)"), raw("white-space", "nowrap"), raw("border-width", "0"),
	}
)
