// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/testkit"
	"github.com/monstercameron/GoWebFrameWerks/web/observers"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/domain"
	copytext "github.com/monstercameron/CashFlux/internal/i18n"
	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

func overspent(name string) design.Sentence { return design.Say("t.over", design.Word("name", name)) }

// The first answer is what the person came to read; only a change of it is announced.
func TestAnswerIsAnnouncedWhenItChanges(t *testing.T) {
	now := rx.New[*design.Opening](nil)
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return design.Page(ctx, design.PageOpts{Title: kit.Msg("t.title"), Opening: now.Get})
	})
	if len(s.QueryAll("[data-answer]")) != 0 {
		t.Error("there is an answer before it is known")
	}
	now.Set(&design.Opening{Answer: []design.Sentence{overspent("Food")}})
	s.Flush()
	region := s.QueryAll("[data-answer]")[0]
	if live, _ := region.Attr("aria-live"); live != "polite" || region.Text() != "Food is over." {
		t.Errorf("%q in a region that is %q", region.Text(), live)
	}
	now.Set(&design.Opening{Answer: []design.Sentence{overspent("Rent")}})
	s.Flush()
	if region.Text() != "Rent is over." {
		t.Errorf("the change is not in the same region: %q", region.Text())
	}
}

// Each tab answers its own question, so the answer stands in the panel that is open.
func TestTheAnswerOfATab(t *testing.T) {
	at := rx.New("food")
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		part := func(text string) func(context.Context) h.Node {
			return func(context.Context) h.Node { return h.P(h.T(text)) }
		}
		return design.Page(ctx, design.PageOpts{
			Title: kit.Msg("t.title"),
			Opening: func(t *rx.Track) *design.Opening {
				return &design.Opening{Answer: []design.Sentence{overspent(at.Get(t))}}
			},
			Tabs: &widgets.TabsOpts{Value: at, Tabs: []widgets.Tab{
				{ID: "food", Label: kit.Lit("Food"), Body: part("What you ate")}, {ID: "rent", Label: kit.Lit("Rent"), Body: part("Where you live")},
			}},
		})
	})
	for id, text := range map[string]string{"food": "What you ate", "rent": "Where you live"} {
		at.Set(id)
		s.Flush()
		answers, open := s.QueryAll("[data-answer]"), s.QueryAll(`[role="tabpanel"][data-active="true"]`)
		if len(answers) != 1 || len(open) != 1 || !strings.Contains(open[0].Text(), id+" is over.") || !strings.Contains(open[0].Text(), text) {
			t.Errorf("%s: %d answers, and %d panels are open: %s", id, len(answers), len(open), s.Text())
		}
	}
}

func TestTheKeysOfAPage(t *testing.T) {
	added, searched := 0, 0
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		// The page stands in a fragment, as it does beside its drawer.
		return h.Fragment(design.Page(ctx, design.PageOpts{Title: kit.Msg("t.title"), Keys: map[string]func(){
			design.KeyAdd: func() { added++ }, design.KeySearch: func() { searched++ },
		}}), h.P(h.T("beside")))
	})
	for _, key := range []string{"n", "/", "n", "x"} {
		s.DispatchDocumentEventData("keydown", testkit.EventData{Key: key})
	}
	if added != 2 || searched != 1 {
		t.Errorf("added %d times and searched %d times", added, searched)
	}
}

func TestOpeningLinks(t *testing.T) {
	pressed := ""
	link := func(id, href string) widgets.Action {
		return widgets.Action{ID: id, Label: kit.Lit("Go to " + id), Href: href, OnClick: func() { pressed = id }}
	}
	var at *router.Context
	s := webuitest.New(t).Open(t, "/t", "/t?month=2026-03", func(ctx context.Context, rc *router.Context) h.Node {
		at = rc
		return design.Page(ctx, design.PageOpts{Title: kit.Msg("t.title"), Opening: rx.Const(&design.Opening{
			Links: []widgets.Action{link("reasons", "?open=why"), link("nothing", "")},
		})})
	}, copyText)
	s.Press("button", "Go to nothing")
	if pressed != "nothing" {
		t.Error("a link without an address does nothing")
	}
	s.Press("link", "Go to reasons")
	if got := at.Location(rx.Untracked()).RawQuery; got != "month=2026-03&open=why" || pressed != "reasons" {
		t.Errorf("went to %q after %q", got, pressed)
	}
}

// The line about looking only says why: a role, or that who is using the app could not be read.
func TestViewOnlySaysWhy(t *testing.T) {
	for _, unread := range []bool{false, true} {
		app, want := webuitest.New(t), "You can look at this page, but not change it."
		app.Identity.Become(domain.RoleViewer)
		if unread {
			app.Identity.BecomeUnread()
			want = copytext.DefaultBundle().T(copytext.English, "kernel.unread")
		}
		s := draw(t, app, func(ctx context.Context) h.Node {
			return design.Page(ctx, design.PageOpts{Title: kit.Msg("t.title"), ViewOnly: rx.Const(true)})
		})
		if want == "" || !strings.Contains(s.Text(), want) {
			t.Errorf("unread %v: %q lacks %q", unread, s.Text(), want)
		}
	}
}

func TestPageMenuFollowsTheData(t *testing.T) {
	entries := rx.NewEqual([]widgets.MenuEntry(nil), func(_, _ []widgets.MenuEntry) bool { return false })
	chosen := ""
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return design.Page(ctx, design.PageOpts{Title: kit.Msg("t.title"), MoreFn: entries.Get, OnMore: func(id string) { chosen = id }})
	})
	if len(s.QueryAll("[data-menu]")) != 0 {
		t.Error("there is an empty menu")
	}
	entries.Set([]widgets.MenuEntry{{ID: "all", Label: kit.Lit("Show all")}})
	s.Flush()
	s.Press("button", "More")
	s.Press("menuitem", "Show all")
	if chosen != "all" {
		t.Errorf("chose %q", chosen)
	}
}

func TestMainActionFollowsItsAddress(t *testing.T) {
	var at *router.Context
	s := webuitest.New(t).Open(t, "/t", "/t?month=2026-03", func(ctx context.Context, rc *router.Context) h.Node {
		at = rc
		return design.Page(ctx, design.PageOpts{Title: kit.Msg("t.title"), Main: &widgets.Action{Label: kit.Lit("Add"), Href: "?open=new"}})
	}, copyText)
	s.Press("button", "Add")
	if got := at.Location(rx.Untracked()); got.Path != "/t" || got.RawQuery != "month=2026-03&open=new" {
		t.Errorf("went to %+v", got)
	}
}

// A menu that is open stays as it is while the data changes, and is drawn anew once it is closed.
func TestAnOpenMenuStaysAsItIs(t *testing.T) {
	var did []string
	entry := func(id string) widgets.MenuEntry {
		return widgets.MenuEntry{ID: id, Label: kit.Lit("Do " + id), OnSelect: func() { did = append(did, id) }}
	}
	entries := rx.NewEqual([]widgets.MenuEntry{entry("all"), entry("old")}, func(_, _ []widgets.MenuEntry) bool { return false })
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return design.Page(ctx, design.PageOpts{Title: kit.Msg("t.title"), MoreFn: entries.Get, OnMore: func(id string) { did = append(did, id+"!") }})
	})
	menu := func() { s.User.Click(s.QueryAll("[data-menu]")[0]) }
	menu()
	entries.Set([]widgets.MenuEntry{entry("new"), entry("all")})
	s.Flush()
	if items := s.QueryAll(`[role="menuitem"]`); len(items) != 2 || items[0].Text() != "Do all" || items[1].Text() != "Do old" {
		t.Fatalf("the open menu has changed to %d entries", len(items))
	}
	s.Press("menuitem", "Do all")
	menu()
	s.Press("menuitem", "Do new")
	if got := strings.Join(did, " "); got != "all all! new new!" {
		t.Errorf("did %q", got)
	}
}

// On a phone a title of one word takes the room it has and no more, and "To-do" does not break at its hyphen.
// Long unbroken titles are allowed to wrap so they never push past the header or cause horizontal overflow.
func TestATitleOfOneWordStaysWhole(t *testing.T) {
	long := strings.Repeat("Supercalifragilistic", 3)
	for title, want := range map[string][2]string{"To-do": {"0", "nowrap"}, "Net worth": {"9", "normal"}, long: {"0", "normal"}} {
		s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
			return design.Page(ctx, design.PageOpts{Title: kit.Lit(title), Body: func(context.Context) h.Node { return h.Fragment() }})
		})
		letters, _ := s.QueryAll("h1")[0].CSSVar("--letters")
		breaks, _ := s.QueryAll("h1")[0].CSSVar("--breaks")
		if got := [2]string{letters, breaks}; got != want {
			t.Errorf("%s has %v, want %v", title, got, want)
		}
	}
}

// The filters follow the title and the buttons end the line. With little room the filters come last, for
// the eye and for the Tab key.
func TestHeadKeepsFiltersAndButtonsApart(t *testing.T) {
	for _, c := range []struct {
		roomy bool
		want  []string
	}{{true, []string{"h1", "scope", "actions"}}, {false, []string{"h1", "actions", "scope"}}} {
		window := observers.NewMocks()
		window.SetMediaQuery("(min-width: "+ds.Value("--fw-bp-split")+")", c.roomy)
		s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
			return design.Page(observers.WithMocks(ctx, window), design.PageOpts{
				Title: kit.Msg("t.title"), Main: &widgets.Action{Label: kit.Lit("Add"), Href: "?open=new"},
				Scope: func(context.Context) h.Node { return h.Span(h.T("filters")) },
			})
		})
		var got []string
		for _, part := range s.QueryAll("header h1, header [data-scope], header [data-actions]") {
			name := "h1"
			for _, side := range []string{"scope", "actions"} {
				if _, there := part.Attr("data-" + side); there {
					name = side
				}
			}
			got = append(got, name)
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("roomy %v: the head is %v, not %v", c.roomy, got, c.want)
		}
	}
}

func TestHeadWithoutButtonsHasNoPlaceForThem(t *testing.T) {
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return design.Page(ctx, design.PageOpts{Title: kit.Msg("t.title")})
	})
	if len(s.QueryAll("[data-actions], [data-scope]")) != 0 {
		t.Error("the head has an empty part")
	}
}

func TestActionOrderMainSecondMoreAndPhoneMenu(t *testing.T) {
	pressed := ""
	build := func(phone bool, allowed bool, more []widgets.MenuEntry) *webuitest.Screen {
		window := observers.NewMocks()
		window.SetMediaQuery(ds.BelowMD, phone)
		return draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
			second := design.SmartWith(ctx, widgets.Action{
				ID: "second", Label: kit.Lit("Import statement"), OnClick: func() { pressed = "second" },
			}, "web.smart.import")
			return design.Page(observers.WithMocks(ctx, window), design.PageOpts{
				Title:    kit.Msg("t.title"),
				Second:   &second,
				Main:     &widgets.Action{ID: "main", Label: kit.Lit("Add"), OnClick: func() { pressed = "main" }},
				MainWhen: rx.Const(allowed),
				More:     more,
			})
		})
	}
	// Wide with Main + Second + More: [Main, Second, More].
	wideWithMore := build(false, true, []widgets.MenuEntry{{ID: "other", Label: kit.Lit("Other")}})
	moreButtons := wideWithMore.QueryAll("header [data-actions] button")
	if len(moreButtons) != 3 || strings.TrimSpace(moreButtons[0].Text()) != "Add" || strings.TrimSpace(moreButtons[1].Text()) != "Import statement" {
		t.Fatalf("wide head with more has %d buttons", len(moreButtons))
	}
	if popup, _ := moreButtons[2].Attr("aria-haspopup"); popup != "menu" {
		t.Errorf("last wide button aria-haspopup = %q, want menu", popup)
	}

	// Wide with Main + Second (no More): [Main, Second].
	wide := build(false, true, nil)
	buttons := wide.QueryAll("header [data-actions] button")
	if len(buttons) != 2 || strings.TrimSpace(buttons[0].Text()) != "Add" || strings.TrimSpace(buttons[1].Text()) != "Import statement" {
		t.Fatalf("wide head has %d buttons", len(buttons))
	}
	if title, _ := buttons[1].Attr("title"); title != "Reads your bank statement with Smart+" {
		t.Errorf("second button title = %q", title)
	}
	if smart, _ := buttons[1].Attr("data-smart"); smart != "true" {
		t.Errorf("second button missing data-smart")
	}
	wide.User.Click(buttons[1])
	if pressed != "second" {
		t.Errorf("pressed = %q, want second", pressed)
	}

	// Phone with Main + Second + More: [Main, More], with Second folded into More.
	pressed = ""
	phone := build(true, true, []widgets.MenuEntry{{ID: "other", Label: kit.Lit("Other")}})
	phoneButtons := phone.QueryAll("header [data-actions] button")
	if len(phoneButtons) != 2 || strings.TrimSpace(phoneButtons[0].Text()) != "Add" {
		t.Fatalf("phone head has %d buttons, want [Main, More]", len(phoneButtons))
	}
	if popup, _ := phoneButtons[1].Attr("aria-haspopup"); popup != "menu" {
		t.Errorf("last phone button aria-haspopup = %q, want menu", popup)
	}
	if got := phone.QueryAll("header [data-actions] button#second"); len(got) != 0 {
		t.Errorf("phone still draws second as a button")
	}
	phone.User.Click(phoneButtons[1])
	items := phone.QueryAll("[role=menuitem]")
	if len(items) != 2 || strings.TrimSpace(items[0].Text()) != "Import statement" || strings.TrimSpace(items[1].Text()) != "Other" {
		t.Fatalf("phone menu has %d items", len(items))
	}
	phone.User.Click(items[0])
	if pressed != "second" {
		t.Errorf("phone menu pressed = %q, want second", pressed)
	}

	// Duplicate ID already present in More is not added twice on phones.
	dedup := build(true, true, []widgets.MenuEntry{
		design.SmartEntry(widgets.MenuEntry{ID: "second", Label: kit.Lit("Import a statement with Smart+")}),
		{ID: "other", Label: kit.Lit("Other")},
	})
	dedup.User.Click(dedup.QueryAll("header button[aria-haspopup=menu]")[0])
	items = dedup.QueryAll("[role=menuitem]")
	if len(items) != 2 || strings.TrimSpace(items[0].Text()) != "Import a statement with Smart+" {
		t.Fatalf("phone menu duplicated or reordered: %d items", len(items))
	}
	if smart, _ := items[0].Attr("data-smart"); smart != "true" {
		t.Errorf("menu entry missing data-smart")
	}

	// Follows MainWhen on both wide and narrow windows.
	viewerWide := build(false, false, nil)
	if len(viewerWide.QueryAll("header [data-actions] button")) != 0 {
		t.Errorf("viewer sees head buttons on wide screen")
	}
	viewerPhone := build(true, false, nil)
	if len(viewerPhone.QueryAll("header [data-menu]")) != 0 {
		t.Errorf("viewer sees menu created only for second on phone")
	}
}

// Desktop unified header places the opening answer top-left, only actions top-right, and scope +
// quiet opening links in a sub-row below, while attention stays below the header.
func TestUnifiedDesktopOpeningHeader(t *testing.T) {
	window := observers.NewMocks()
	window.SetMediaQuery("(min-width: "+ds.Value("--fw-bp-split")+")", true)
	now := rx.New[*design.Opening](nil)
	clicked, scopeMounts, mainMounts := 0, 0, 0
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return design.Page(observers.WithMocks(ctx, window), design.PageOpts{
			Title: kit.Msg("t.title"),
			Scope: func(context.Context) h.Node {
				return h.Button(h.Type("button"), h.OnMount(func(context.Context, *h.ElRef) { scopeMounts++ }), h.T("Everyone"))
			},
			Main: &widgets.Action{
				ID: "add", Label: kit.Lit("Add"), OnClick: func() { clicked++ },
				Attrs: []h.Item{h.OnMount(func(context.Context, *h.ElRef) { mainMounts++ })},
			},
			Opening: now.Get,
		})
	})

	if got := s.QueryAll(`header[data-opening-head="true"]`); len(got) != 1 {
		t.Fatalf("expected header[data-opening-head=true], got %d", len(got))
	}
	scopeBefore := s.QueryAll("header [data-subrow] [data-scope] button")
	actionsBefore := s.QueryAll("header [data-actions] button")
	if len(scopeBefore) != 1 || len(actionsBefore) != 1 {
		t.Fatalf("controls missing while opening is nil: scope=%d actions=%d", len(scopeBefore), len(actionsBefore))
	}
	if len(s.QueryAll("header [data-actions] [data-scope]")) != 0 {
		t.Error("scope must not sit inside actions")
	}
	if len(s.QueryAll("header [data-lead], [data-answer], header [data-links]")) != 0 {
		t.Error("answer or links rendered while opening is nil")
	}
	s.User.Click(actionsBefore[0])
	if clicked != 1 {
		t.Errorf("main action not interactive while opening is nil: clicked=%d", clicked)
	}

	now.Set(&design.Opening{
		Answer: []design.Sentence{overspent("Food")},
		Links:  []widgets.Action{{ID: "look", Label: kit.Lit("2 things to look at"), Href: "?open=look"}},
		Attention: []design.Attention{{
			ID: "fix-food", Tone: design.Bad, Text: overspent("Food"),
			Action: widgets.Action{Label: kit.Msg("t.move")},
		}},
	})
	s.Flush()

	if len(s.QueryAll("header [data-lead] [data-answer]")) != 1 {
		t.Error("opening answer not inside desktop header lead")
	}
	// It keeps its room for the switch below it, see TestTheAnswerKeepsItsRoomForTheSwitchBelowIt.
	if held, _ := s.QueryAll("header [data-lead]")[0].CSSVar("--held"); held != "0.0px" {
		t.Errorf("the answer above the scope keeps %q, want a room that can grow", held)
	}
	if len(s.QueryAll("header [data-lead] a")) != 0 {
		t.Error("opening links must sit in the sub-row, not inside lead")
	}
	if len(s.QueryAll("header [data-subrow] [data-links] a")) != 1 {
		t.Error("opening links not inside desktop header sub-row")
	}
	if len(s.QueryAll("header #fix-food")) != 0 || len(s.QueryAll("[data-page] ul #fix-food")) != 1 {
		t.Error("attention must render below the desktop header, not inside it")
	}
	var order []string
	for _, part := range s.QueryAll("header h1, header [data-lead], header [data-actions], header [data-subrow]") {
		name := "h1"
		for _, kind := range []string{"lead", "actions", "subrow"} {
			if _, ok := part.Attr("data-" + kind); ok {
				name = kind
			}
		}
		order = append(order, name)
	}
	if !slices.Equal(order, []string{"h1", "lead", "actions", "subrow"}) {
		t.Errorf("desktop header order = %v, want [h1 lead actions subrow]", order)
	}
	if scopeMounts != 1 || mainMounts != 1 {
		t.Errorf("scope/main remounted when opening arrived: scope=%d main=%d", scopeMounts, mainMounts)
	}

	now.Set(nil)
	s.Flush()
	if len(s.QueryAll("header [data-lead], header [data-links]")) != 0 {
		t.Error("lead or links still rendered after opening returned to nil")
	}
	if len(s.QueryAll("header [data-subrow] [data-scope] button")) != 1 || len(s.QueryAll("header [data-actions] button")) != 1 {
		t.Error("scope or actions vanished when opening returned to nil")
	}
	if scopeMounts != 1 || mainMounts != 1 {
		t.Errorf("scope/main remounted when opening returned to nil: scope=%d main=%d", scopeMounts, mainMounts)
	}
}

// Narrow windows keep the stacked mobile order and place the opening below the header.
func TestNarrowOpeningHeaderAndTabbedExclusion(t *testing.T) {
	window := observers.NewMocks()
	split := "(min-width: " + ds.Value("--fw-bp-split") + ")"
	window.SetMediaQuery(split, false)
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return design.Page(observers.WithMocks(ctx, window), design.PageOpts{
			Title:   kit.Msg("t.title"),
			Scope:   func(context.Context) h.Node { return h.Span(h.T("filters")) },
			Main:    &widgets.Action{Label: kit.Lit("Add"), Href: "?open=new"},
			Opening: rx.Const(&design.Opening{Answer: []design.Sentence{overspent("Rent")}}),
		})
	})
	if len(s.QueryAll(`header[data-opening-head="false"]`)) != 1 {
		t.Fatal("expected header[data-opening-head=false] on narrow window")
	}
	if len(s.QueryAll("header [data-subrow], header [data-lead], header [data-answer]")) != 0 {
		t.Error("narrow header must not include desktop unified parts")
	}
	if len(s.QueryAll("[data-page] [data-answer]")) != 1 {
		t.Error("narrow page missing opening answer below header")
	}

	// Resizing to desktop moves the opening into the header without duplicating controls.
	window.SetMediaQuery(split, true)
	s.Flush()
	if len(s.QueryAll("header [data-lead] [data-answer]")) != 1 || len(s.QueryAll("[data-answer]")) != 1 {
		t.Errorf("after resize to desktop: header=%d total=%d", len(s.QueryAll("header [data-lead] [data-answer]")), len(s.QueryAll("[data-answer]")))
	}
	if len(s.QueryAll("[data-scope]")) != 1 || len(s.QueryAll("[data-actions]")) != 1 {
		t.Errorf("after resize to desktop: scope=%d actions=%d", len(s.QueryAll("[data-scope]")), len(s.QueryAll("[data-actions]")))
	}

	// A unified opening header with no scope, actions or links omits subrow and actions.
	bare := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return design.Page(observers.WithMocks(ctx, window), design.PageOpts{
			Title:   kit.Msg("t.title"),
			Opening: rx.Const(&design.Opening{Answer: []design.Sentence{overspent("Travel")}}),
		})
	})
	if len(bare.QueryAll("header [data-lead] [data-answer]")) != 1 {
		t.Error("bare unified header missing opening answer")
	}
	if len(bare.QueryAll("[data-subrow], [data-scope], [data-actions]")) != 0 {
		t.Error("bare unified header rendered empty subrow or actions")
	}

	// Tabbed pages keep their existing header and answer inside the open tabpanel.
	tabAt := rx.New("a")
	tabbed := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return design.Page(observers.WithMocks(ctx, window), design.PageOpts{
			Title:   kit.Msg("t.title"),
			Opening: rx.Const(&design.Opening{Answer: []design.Sentence{overspent("Food")}}),
			Tabs: &widgets.TabsOpts{Value: tabAt, Tabs: []widgets.Tab{
				{ID: "a", Label: kit.Lit("A"), Body: func(context.Context) h.Node { return h.P(h.T("body")) }},
			}},
		})
	})
	if len(tabbed.QueryAll("header[data-opening-head]")) != 0 {
		t.Error("tabbed page must not use unified opening header")
	}
	if len(tabbed.QueryAll(`[role="tabpanel"][data-active="true"] [data-answer]`)) != 1 {
		t.Error("tabbed page opening must remain in active tabpanel")
	}
}

// TabsWhen toggles between Tabs (with the opening inside the open panel) and Body.
func TestTabsWhenSwitchesBetweenTabsAndBody(t *testing.T) {
	showTabs, tabAt := rx.New(true), rx.New("a")
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return design.Page(ctx, design.PageOpts{
			Title:    kit.Msg("t.title"),
			Opening:  rx.Const(&design.Opening{Answer: []design.Sentence{overspent("Food")}}),
			TabsWhen: showTabs.Get,
			Tabs: &widgets.TabsOpts{Value: tabAt, Tabs: []widgets.Tab{
				{ID: "a", Label: kit.Lit("A"), Body: func(context.Context) h.Node { return h.P(h.T("tab body")) }},
			}},
			Body: func(context.Context) h.Node { return h.P(h.T("fallback body")) },
		})
	})
	if len(s.QueryAll(`[role="tablist"]`)) != 1 || len(s.QueryAll(`[role="tabpanel"][data-active="true"] [data-answer]`)) != 1 {
		t.Fatalf("expected tabs with opening inside panel, got tabs=%d answers=%d", len(s.QueryAll(`[role="tablist"]`)), len(s.QueryAll(`[role="tabpanel"][data-active="true"] [data-answer]`)))
	}
	showTabs.Set(false)
	s.Flush()
	if len(s.QueryAll(`[role="tablist"]`)) != 0 || !strings.Contains(s.Text(), "fallback body") {
		t.Fatalf("expected fallback body without tabs, got tabs=%d text=%q", len(s.QueryAll(`[role="tablist"]`)), s.Text())
	}
}

// TestPageHeaderKeepsTouchHeightAndAlignedActions verifies F-8: coarse-pointer page headers
// reserve the 44 px touch target height so mounting/unmounting a header button never shifts tabs
// by 5 px, and desktop unified headers top-align actions with leadControlOffset so actions never
// jump +4 px when the opening answer arrives.
func TestPageHeaderKeepsTouchHeightAndAlignedActions(t *testing.T) {
	window := observers.NewMocks()
	window.SetMediaQuery("(min-width: "+ds.Value("--fw-bp-split")+")", true)
	rules := rulesOf(t, func(ctx context.Context) h.Node {
		ctx = design.Provide(ctx, &design.Runtime{Commits: design.NewCommits().Version()})
		return design.Page(observers.WithMocks(ctx, window), design.PageOpts{
			Title:   kit.Msg("t.title"),
			Main:    &widgets.Action{ID: "add", Label: kit.Lit("Add"), Href: "?open=new"},
			Opening: rx.Const(&design.Opening{Answer: []design.Sentence{overspent("Food")}}),
		})
	})
	if got := rules(`<header[^>]*>`, "@media (pointer: coarse)"); !strings.Contains(got, "min-block-size:max(var(--fw-control-icon),var(--fw-touch-target))") {
		t.Fatalf("touch header missing min-block-size touch target rule: %q", got)
	}
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return design.Page(observers.WithMocks(ctx, window), design.PageOpts{
			Title:   kit.Msg("t.title"),
			Main:    &widgets.Action{ID: "add", Label: kit.Lit("Add"), Href: "?open=new"},
			Opening: rx.Const(&design.Opening{Answer: []design.Sentence{overspent("Food")}}),
		})
	})
	actions := s.QueryAll(`header [data-actions][data-unified="true"]`)
	if len(actions) != 1 {
		t.Fatalf("expected data-unified=true on desktop unified actions container, got %d", len(actions))
	}
}
