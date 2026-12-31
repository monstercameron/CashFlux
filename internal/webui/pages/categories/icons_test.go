// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package categories_test

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/kernelread/caticon"
	"github.com/monstercameron/CashFlux/internal/webui/language"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/categories"
)

type iconFake struct {
	*fake
	mu        sync.Mutex
	setIcons  [][]categories.IconChoice
	offer     categories.Offer
	proposals []categories.IconProposal
	sent      int
}

func (f *iconFake) OfferIcons(context.Context, []string) (categories.Offer, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.offer, nil
}

func (f *iconFake) ProposeIcons(context.Context, []string, categories.Agreed) ([]categories.IconProposal, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sent++
	return slices.Clone(f.proposals), nil
}

func (f *iconFake) SetIcons(ctx context.Context, choices []categories.IconChoice) (kernel.Receipt, error) {
	f.mu.Lock()
	f.setIcons = append(f.setIcons, slices.Clone(choices))
	f.mu.Unlock()
	return f.API.SetIcons(ctx, choices)
}

func TestEveryGlyphHasEnglishAndSpanishText(t *testing.T) {
	es, err := language.Read("es")
	if err != nil {
		t.Fatal(err)
	}
	for _, g := range caticon.All() {
		key := "web.categories.glyph." + g.Name
		if page.Copy.Messages[key] == "" {
			t.Errorf("missing English copy for %s", key)
		}
		if es.Messages[key] == "" {
			t.Errorf("missing Spanish copy for %s", key)
		}
	}
}

func TestNoGlyphJargonInEnglishCopy(t *testing.T) {
	for key, val := range page.Copy.Messages {
		if strings.Contains(strings.ToLower(val), "glyph") {
			t.Errorf("%s contains glyph jargon: %q", key, val)
		}
	}
	for key, form := range page.Copy.Plurals {
		if strings.Contains(strings.ToLower(form.One), "glyph") || strings.Contains(strings.ToLower(form.Other), "glyph") {
			t.Errorf("%s contains glyph jargon: %+v", key, form)
		}
	}
}

func TestRowsShowGlyphsBeforeNames(t *testing.T) {
	s := open(t, page.Example(), "/categories")
	s.WaitFor("the lists", has(s, "Food", "Getting around", "Salary"))
	if got := s.QueryAll(`[data-category-sign="groceries"]`); len(got) == 0 {
		t.Error("expected groceries glyph on Food row")
	}
	if got := s.QueryAll(`[data-category-sign="car"]`); len(got) == 0 {
		t.Error("expected car glyph on Getting around parent row")
	}
	if got := s.QueryAll(`[data-category-sign="salary"]`); len(got) == 0 {
		t.Error("expected salary glyph on Salary row")
	}
}

func TestChooseGlyphByHandAndBackToAutomatic(t *testing.T) {
	f := examples()
	s := open(t, f, "/categories?edit=food")
	s.WaitFor("the icon picker", has(s, "Icon", "Pick an icon to show beside this category.", "Choose automatically"))
	s.Press("button", "Coffee")
	press(s, "Save changes")
	s.WaitFor("the edit", func() bool { return len(told(f, &f.drafts)) == 1 })
	if d := told(f, &f.drafts)[0]; d.Icon != "coffee" {
		t.Fatalf("saved icon = %q, want coffee", d.Icon)
	}

	s = open(t, f, "/categories?edit=food")
	s.WaitFor("the icon picker", has(s, "Icon", "Choose automatically"))
	s.Press("button", "Choose automatically")
	press(s, "Save changes")
	s.WaitFor("clearing back to automatic", func() bool { return len(told(f, &f.drafts)) == 2 })
	if d := told(f, &f.drafts)[1]; d.Icon != "" {
		t.Fatalf("cleared icon = %q, want empty", d.Icon)
	}
}

func TestSmartProposalsAcceptedInPart(t *testing.T) {
	f := &iconFake{
		fake: examples(),
		offer: categories.Offer{
			Agreed: "ok", Service: "OpenAI", Through: categories.OwnKey, Lines: 2, Names: []string{"Pets", "Gifts"},
		},
		proposals: []categories.IconProposal{
			{ID: "pets", Stamp: "s1", Name: "Pets", OldIcon: "other", NewIcon: "pets"},
			{ID: "gifts", Stamp: "s2", Name: "Gifts", OldIcon: "other", NewIcon: "gifts"},
		},
	}
	s := open(t, f, "/categories?open=icons")
	s.WaitFor("what is sent", has(s, "OpenAI with your own key", "2 category names", "No amounts or dates are shared."))
	press(s, "Send category names")
	s.WaitFor("proposals", has(s, "Nothing is saved yet. Tick the icons you want to use, then save.", "Use 2 icons", "Pets", "Gifts"))
	if badges := s.QueryAll(`[data-smart="true"]`); len(badges) != 2 {
		t.Errorf("got %d Smart+ badges, want 2", len(badges))
	}
	s.Press("checkbox", "Use Gifts instead of Other for Gifts")
	s.WaitFor("updated count", has(s, "Use 1 icon"))
	press(s, "Use 1 icon")
	s.WaitFor("batch save", func() bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		return len(f.setIcons) == 1
	})
	f.mu.Lock()
	defer f.mu.Unlock()
	if got := f.setIcons[0]; len(got) != 1 || got[0].ID != "pets" || got[0].Icon != "pets" {
		t.Errorf("saved choices = %+v, want only pets", got)
	}
}

func TestNoServiceHidesSmartButtonsAndExplainsInDrawer(t *testing.T) {
	f := examples()
	f.page = func(p *categories.Page) { p.CanAsk = false }
	s := open(t, f, "/categories")
	s.WaitFor("the lists", has(s, "Spending"))
	s.User.Click(s.QueryAll("header button[aria-haspopup=menu]")[0])
	if strings.Contains(s.Text(), "Suggest icons with Smart+") {
		t.Error("menu offers Smart+ icons without a configured service")
	}

	noService := &iconFake{
		fake:  examples(),
		offer: categories.Offer{Blocked: categories.BlockedKey, Lines: 2, Names: []string{"Pets", "Gifts"}},
	}
	s = open(t, noService, "/categories?open=icons")
	s.WaitFor("blocked message", has(s, "This needs a key for an AI service.", "Add an AI key"))
}

// The button in the form of a category says what goes where, and only "Send" sends it.
func TestAFormSendsTheNameOnlyAfterAYes(t *testing.T) {
	f := &iconFake{
		fake:      examples(),
		offer:     categories.Offer{Agreed: "ok", Service: "OpenAI", Through: categories.OwnKey, Lines: 1, Names: []string{"Pets"}},
		proposals: []categories.IconProposal{{ID: "pets", Stamp: "s1", Name: "Pets", OldIcon: "other", NewIcon: "pets"}},
	}
	sent := func() int {
		f.mu.Lock()
		defer f.mu.Unlock()
		return f.sent
	}
	s := open(t, f, "/categories?edit=pets")
	s.WaitFor("the glyph picker", has(s, "Suggest with Smart+"))
	press(s, "Suggest with Smart+")
	s.WaitFor("what is sent", has(s, "OpenAI with your own key", "The category name “Pets”", "No amounts or dates are shared."))
	press(s, "Not now")
	s.WaitFor("the question to go", func() bool { return !strings.Contains(s.Text(), "OpenAI with your own key") })
	if n := sent(); n != 0 {
		t.Fatalf("the name was sent %d times before anybody agreed", n)
	}
	press(s, "Suggest with Smart+")
	s.WaitFor("what is sent", has(s, "OpenAI with your own key"))
	press(s, "Send category name")
	s.WaitFor("the answer", func() bool { return sent() == 1 && !strings.Contains(s.Text(), "OpenAI with your own key") })
	press(s, "Save changes")
	s.WaitFor("the edit", func() bool { return len(told(f.fake, &f.drafts)) == 1 })
	if d := told(f.fake, &f.drafts)[0]; d.Icon != "pets" {
		t.Errorf("saved icon = %q, want pets", d.Icon)
	}
}

// A category that is not there yet has no name to send.
func TestANewCategoryOffersNoSuggestion(t *testing.T) {
	s := open(t, page.Example(), "/categories?open=new")
	s.WaitFor("the glyph picker", has(s, "Choose automatically"))
	if strings.Contains(s.Text(), "Suggest with Smart+") {
		t.Error("a new category offers a suggestion that can only fail")
	}
}
