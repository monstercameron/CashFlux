// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"context"
	"regexp"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/testkit"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// rowRules returns the rules of a row with everything a phone has little room for.
func rowRules(t *testing.T) func(element, condition string) string {
	t.Helper()
	row := design.Row{ID: "food", Title: "Food", Detail: "Eating out", Course: days(1, 500, 600)(rx.Untracked()),
		Href: "?open=food", Reading: "$38 over", FoldLabel: "Subcategories of Food",
		Rows: []design.Row{{ID: "snacks", Title: "Snacks"}}, Menu: []widgets.MenuEntry{{ID: "edit", Label: kit.Lit("Edit")}}}
	return rulesOf(t, func(ctx context.Context) h.Node {
		return design.Rows(ctx, design.RowsOpts{Title: kit.Lit("Transportation"), Label: kit.Lit("Records"), Rows: rx.Const([]design.Row{row}), OnFold: func(string, bool) {}})
	})
}

// rulesOf draws something and returns a function that finds the declarations of an element under a
// condition, those for its attributes included, or without any condition for an empty one. element is a
// pattern for its opening tag.
func rulesOf(t *testing.T, draw func(context.Context) h.Node) func(element, condition string) string {
	t.Helper()
	mux := router.New()
	mux.Handle("/t", func(ctx context.Context, _ *router.Context) h.Node { return draw(ctx) })
	page := testkit.RenderSSR(t, app.New(mux, app.WithI18n(i18n.Config{DefaultLocale: "en", Supported: []string{"en"}, Bundle: design.Bundle(copyText)})), "/t")
	return func(element, condition string) string {
		t.Helper()
		tag := regexp.MustCompile(element).FindString(page.HTML)
		class := regexp.MustCompile(`class="([^"]*)"`).FindStringSubmatch(tag)
		if class == nil {
			t.Fatalf("there is no %s", element)
		}
		var found []string
		for _, name := range strings.Fields(class[1]) {
			before := condition + "{."
			if condition == "" {
				before = "}."
			}
			for _, rule := range strings.Split(page.CSS, before+name)[1:] {
				rule, _, _ = strings.Cut(rule, "}")
				if _, declarations, ok := strings.Cut(rule, "{"); ok {
					found = append(found, declarations)
				}
			}
		}
		return strings.ReplaceAll(strings.Join(found, ";"), " ", "")
	}
}

func TestAShortWordOnAButtonOfARowIsWideEnoughForAFinger(t *testing.T) {
	rules := rulesOf(t, func(ctx context.Context) h.Node {
		return design.Rows(ctx, design.RowsOpts{Label: kit.Lit("Goals"), Rows: rx.Const([]design.Row{{ID: "trip", Title: "Trip", Actions: []widgets.Action{{ID: "up", Label: kit.Lit("Up")}}}})})
	})
	// Every button has the rule once, for when it is a sign alone.
	if got := rules(`<button[^>]*data-control="action-up"[^>]*>`, "@media (pointer: coarse)"); strings.Count(got, "min-width:var(--fw-touch-target)") < 2 {
		t.Errorf("the button has only these rules on a touch screen: %q", got)
	}
}

func TestButtonsOfARowAreWideEnoughForAFinger(t *testing.T) {
	rules := rowRules(t)
	for name, element := range map[string]string{
		"the arrow": `<button[^>]*aria-label="Subcategories of Food"[^>]*>`,
		"the menu":  `<button[^>]*aria-label="More for Food"[^>]*>`,
	} {
		if got := rules(element, "@media (pointer: coarse)"); !strings.Contains(got, "min-width:var(--fw-touch-target)") {
			t.Errorf("%s has only these rules on a touch screen: %q", name, got)
		}
	}
}

// The arrows that move a tile are buttons with only a picture too.
func TestTheArrowsOfATileAreWideEnoughForAFinger(t *testing.T) {
	bills := []design.BoardChoice{{Placed: design.Placed{ID: "bills", Size: design.TileHalf}, Title: "Bills"}, {Placed: design.Placed{ID: "goals", Size: design.TileHalf}, Title: "Goals"}}
	rules := rulesOf(t, func(ctx context.Context) h.Node {
		return design.Arranger(ctx, design.ArrangerOpts{On: rx.Const(bills), Off: rx.Const([]design.BoardChoice(nil))})
	})
	if got := rules(`<button[^>]*aria-label="Move Bills down"[^>]*>`, "@media (pointer: coarse)"); !strings.Contains(got, "min-width:var(--fw-touch-target)") {
		t.Errorf("an arrow has only these rules on a touch screen: %q", got)
	}
}

// In a wide list the buttons stand on the line of the amount.
func TestTheMenuStandsBesideTheFigure(t *testing.T) {
	if got := rowRules(t)(`<div[^>]*data-control="menu"[^>]*>`, "@container (min-width: 37rem)"); !strings.Contains(got, "height:1lh") {
		t.Errorf("the menu has these rules in a wide list: %q", got)
	}
}

func TestARowIsHighEnoughForAFinger(t *testing.T) {
	if got := rowRules(t)(`<li[^>]*data-row="snacks"[^>]*>`, "@media (pointer: coarse)"); !strings.Contains(got, "min-height:calc(var(--fw-touch-target)+var(--fw-border-width))") {
		t.Errorf("a row with only a title has these rules on a touch screen: %q", got)
	}
}

// A long word in any text of a row is divided with a hyphen, and a short one is not divided.
func TestLongWordsAreDividedInASlimList(t *testing.T) {
	got := rowRules(t)(`<li[^>]*data-row="food"[^>]*>`, "@container (max-width: 14rem)")
	for _, want := range []string{"hyphens:auto", "hyphenate-limit-chars:1254"} {
		if !strings.Contains(got, want) {
			t.Errorf("a row has %q in a slim list, want %q", got, want)
		}
	}
}

// With large text on a phone the title has the first line for itself, so that it breaks between words.
func TestATitleHasItsOwnLineInASlimList(t *testing.T) {
	rules, slim := rowRules(t), "@container (max-width: 14rem)"
	for name, want := range map[string][2]string{
		"the title":  {`<div[^>]*>(?:<[^/][^>]*>)*<a[^>]*href="[^"]*open=food"`, "grid-column:2/-1"},
		"the figure": {`<div[^>]*>(?:<[^/][^>]*>)*\$38 over`, "grid-row:2"},
		"the menu":   {`<div[^>]*data-control="menu"[^>]*>`, "grid-row:2"},
		"the detail": {`<div[^>]*data-beside="true"[^>]*>`, "grid-column:2/-1"},
		"the course": {`<svg[^>]*data-course[^>]*>`, "grid-row:4"},
	} {
		if got := rules(want[0], slim); !strings.Contains(got, want[1]) {
			t.Errorf("%s has %q in a slim list, want %q", name, got, want[1])
		}
	}
}

// In a wide list with its facts abreast every part of a row is on its first line. Before that the
// facts share the second line with the buttons, and no column is kept free for these.
func TestARowWithItsFactsAbreast(t *testing.T) {
	row := design.Row{ID: "shop", Title: "Corner shop", Facts: []design.Fact{{}, {Text: "Checking"}}, Reading: "$8", Actions: []widgets.Action{action("file", "Choose category", nil)}}
	rules := rulesOf(t, func(ctx context.Context) h.Node {
		return design.Rows(ctx, design.RowsOpts{Label: kit.Lit("Payments"), Abreast: true, Rows: rx.Const([]design.Row{row})})
	})
	const wide, abreast = "@container (min-width: 37rem)", "@container (min-width: 58rem)"
	for name, want := range map[string][3]string{
		"the list":               {`<div[^>]*data-abreast="true"[^>]*><ul`, abreast, "repeat(5,auto)"},
		"the buttons":            {`<div[^>]*role="group"[^>]*>`, abreast, "grid-column:var(--place);justify-self:start;grid-row:1"},
		"a fact":                 {`<span[^>]*data-none="false"[^>]*>`, abreast, "grid-column:var(--place);grid-row:1"},
		"the line under a title": {`<div[^>]*data-abreast="true"[^>]*><div`, wide, "display:flex;grid-column:2/6"},
	} {
		if got := rules(want[0], want[1]); !strings.Contains(got, want[2]) {
			t.Errorf("%s has %q, want %q", name, got, want[2])
		}
	}
}

// With large text on a phone a long word or an amount is still shorter than a line, because the text
// gives way with the list.
func TestTheTextOfASlimListGivesWay(t *testing.T) {
	rules, slim := rowRules(t), "@container (max-width: 14rem)"
	for name, want := range map[string][2]string{
		"the title of the list":           {`<h2[^>]*>`, "font-size:min(var(--fw-text-lg),8cqi)"},
		"a row, its title and its figure": {`<li[^>]*data-row="food"[^>]*>`, "font-size:min(var(--fw-text-base),8cqi)"},
		"the detail":                      {`<span[^>]*>(?:<!--[^>]*-->)*Eating out`, "font-size:min(var(--fw-text-md),9cqi)"},
	} {
		if got := rules(want[0], slim); !strings.Contains(got, want[1]) {
			t.Errorf("%s has %q in a slim list, want %q", name, got, want[1])
		}
	}
}

// Beside a bar and buttons with long words the name keeps room for a few words: the bar gives way.
func TestTheNameKeepsItsRoomBesideABar(t *testing.T) {
	row := design.Row{ID: "wedding", Title: "Wedding", Detail: "The hall is booked", Meter: &design.Meter{Percent: 54},
		Actions: []widgets.Action{action("choose", "30 payments on its days: choose", nil)}}
	rules := rulesOf(t, func(ctx context.Context) h.Node {
		return design.Rows(ctx, design.RowsOpts{Label: kit.Lit("Events"), Rows: rx.Const([]design.Row{row})})
	})
	const wide = "@container (min-width: 37rem)"
	if got := rules(`<div[^>]*><ul`, wide); !strings.Contains(got, "minmax(min(12rem,26cqi),1fr)") {
		t.Errorf("the columns of a wide list are %q, without a least width for the name", got)
	}
	if got := rules(`<div[^>]*>(?:<!--[^>]*-->)*<div[^>]*role="meter"`, wide); !strings.Contains(got, "min-width:8rem") {
		t.Errorf("the bar has %q, and does not give way", got)
	}
}

// A row with buttons and no detail line keeps the buttons on row 2 in narrow lists instead of leaving empty gaps.
func TestActionRowWithoutDetailsUsesSecondLine(t *testing.T) {
	row := design.Row{ID: "gifts", Title: "Gifts", Reading: "$440.00", Actions: []widgets.Action{action("give", "Make a budget", nil)}}
	mux := router.New()
	mux.Handle("/t", func(ctx context.Context, _ *router.Context) h.Node {
		return design.Rows(ctx, design.RowsOpts{Label: kit.Lit("Unbudgeted"), Rows: rx.Const([]design.Row{row})})
	})
	page := testkit.RenderSSR(t, app.New(mux, app.WithI18n(i18n.Config{DefaultLocale: "en", Supported: []string{"en"}, Bundle: design.Bundle(copyText)})), "/t")
	if !strings.Contains(page.HTML, `data-under-title="true"`) {
		t.Fatalf("expected data-under-title=true on row actions without details")
	}
	if !strings.Contains(strings.ReplaceAll(page.CSS, " ", ""), `[data-under-title="true"]{grid-row:calc(2+var(--moved,0))}`) {
		t.Errorf("expected data-under-title rule to place buttons on row 2")
	}
}

// Brief journal rows (such as Activity) own their own wide grid columns so mounting longer facts
// off-screen on a deferred rowMount wave never widens earlier rows and wraps their titles (F-6).
func TestBriefRowsOwnTheirWideColumns(t *testing.T) {
	row := design.Row{ID: "entry", Title: "Transactions changed: Blue Bottle Coffee and 7 more", Brief: true, Facts: []design.Fact{{Text: "By itself"}, {Text: "9:09 AM"}}}
	rules := rulesOf(t, func(ctx context.Context) h.Node {
		return design.Rows(ctx, design.RowsOpts{Label: kit.Lit("Activity"), Rows: rx.Const([]design.Row{row})})
	})
	got := rules(`<li[^>]*data-row="entry"[^>]*data-brief="true"[^>]*>`, "@container (min-width: 37rem)")
	if !strings.Contains(got, "minmax(min(12rem,26cqi),1fr)") {
		t.Fatalf("brief row did not own its wide columns (subgrid leaks late row widths): %q", got)
	}
}

// Below wideList, a list with row menus reserves column 6 width so rows without menus and the group
// header total keep their figures aligned with rows that have a menu.
func TestMenusReserveColumnWidthBelowWideList(t *testing.T) {
	rules := rowRules(t)
	list := rules(`<div[^>]*data-menus="true"[^>]*>`, "")
	if !strings.Contains(list, "--menu-room:") {
		t.Errorf("list with menus does not define --menu-room: %q", list)
	}
	row := rules(`<li[^>]*data-row="snacks"[^>]*>`, "")
	if !strings.Contains(row, "minmax(var(--menu-room,0px),auto)") {
		t.Errorf("row columns do not reserve --menu-room: %q", row)
	}
}

// Nested rows become their own size container on phones so level-2 and level-3 rows trigger narrowList
// and slimList instead of overflowing the viewport.
func TestNestedRowsAreSizeContainerOnPhones(t *testing.T) {
	rules := rowRules(t)
	nested := rules(`<ul[^>]*aria-label="Food"[^>]*>`, "@media "+ds.BelowMD)
	if !strings.Contains(nested, "container-type:inline-size") {
		t.Errorf("nested rows do not set container-type: inline-size on phones: %q", nested)
	}
}
