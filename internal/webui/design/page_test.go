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
func TestATitleOfOneWordStaysWhole(t *testing.T) {
	for title, want := range map[string][2]string{"To-do": {"0", "nowrap"}, "Net worth": {"9", "normal"}} {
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

func TestSecondActionSitsBeforeMainAndMovesToMenuOnPhones(t *testing.T) {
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
	wide := build(false, true, nil)
	buttons := wide.QueryAll("header [data-actions] button")
	if len(buttons) != 2 || strings.TrimSpace(buttons[0].Text()) != "Import statement" || strings.TrimSpace(buttons[1].Text()) != "Add" {
		t.Fatalf("wide head has %d buttons", len(buttons))
	}
	if title, _ := buttons[0].Attr("title"); title != "Reads your bank statement with Smart+" {
		t.Errorf("second button title = %q", title)
	}
	if smart, _ := buttons[0].Attr("data-smart"); smart != "true" {
		t.Errorf("second button missing data-smart")
	}
	wide.User.Click(buttons[0])
	if pressed != "second" {
		t.Errorf("pressed = %q, want second", pressed)
	}

	pressed = ""
	phone := build(true, true, []widgets.MenuEntry{{ID: "other", Label: kit.Lit("Other")}})
	if got := phone.QueryAll("header [data-actions] button#second"); len(got) != 0 {
		t.Errorf("phone still draws second as a button")
	}
	phone.User.Click(phone.QueryAll("header button[aria-haspopup=menu]")[0])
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
