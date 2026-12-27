// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package studio_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/pages"
	"github.com/monstercameron/CashFlux/internal/kernel/studio"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/studio"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

type failingPages struct {
	somePages
	err error
}

func (f *failingPages) Add(context.Context, pages.Draft) (kernel.Receipt, error) {
	return kernel.Receipt{}, f.err
}

func (f *failingPages) Remove(context.Context, string) (kernel.Receipt, error) {
	return kernel.Receipt{}, f.err
}

type failingMade struct {
	studio.API
	err error
}

func (f failingMade) EditTile(context.Context, studio.Edit) (kernel.Receipt, error) {
	return kernel.Receipt{}, f.err
}

func (f failingMade) RemoveFigure(context.Context, string) (kernel.Receipt, error) {
	return kernel.Receipt{}, f.err
}

// Creating or deleting a page and deleting a figure say so when saving fails (#635).
func TestFailingSavesSaySo(t *testing.T) {
	saveErr := errors.New("disk full")

	t.Run("create page", func(t *testing.T) {
		made := &failingPages{err: saveErr}
		s := webuitest.New(t).Open(t, "/studio", "/studio?view=pages&open=new", page.Page(page.Areas{Made: page.Example(), Pages: made}), page.Copy)
		s.Fill("Name", "Garden")
		s.Press("button", "Save and add tiles")
		s.WaitFor("the error alert", func() bool { return len(s.QueryAll(`[role="alert"]`)) > 0 })
		if got := s.Field("Name").Value(); got != "Garden" {
			t.Errorf("typed name was %q, want Garden", got)
		}
		if len(made.added.list()) != 0 {
			t.Errorf("unexpected added pages: %+v", made.added.list())
		}
	})

	t.Run("delete page", func(t *testing.T) {
		made := &failingPages{err: saveErr}
		s := webuitest.New(t).Open(t, "/studio", "/studio?view=pages", page.Page(page.Areas{Made: page.Example(), Pages: made}), page.Copy)
		s.WaitFor("the pages", has(s, "Portugal"))
		menus := s.QueryAll(`[aria-haspopup="menu"]`)
		s.User.Click(menus[len(menus)-1])
		s.User.Click(s.Find("menuitem", "Delete"))
		s.WaitFor("the error alert", func() bool { return len(s.QueryAll(`[role="alert"]`)) > 0 })
		if !strings.Contains(s.Text(), "Portugal") {
			t.Error("the page vanished after a failed delete")
		}
	})

	t.Run("delete figure", func(t *testing.T) {
		s := open(t, failingMade{API: page.Example(), err: saveErr}, "/studio?view=figures&edit=eating_out_daily")
		s.WaitFor("the delete button", func() bool { return hasButton(s, "Delete figure") })
		s.Press("button", "Delete figure")
		s.WaitFor("the error alert", func() bool { return len(s.QueryAll(`[role="alert"]`)) > 0 })
		if !hasButton(s, "Save figure") {
			t.Error("the figure form closed after a failed delete")
		}
	})

	t.Run("edit tile", func(t *testing.T) {
		s := open(t, failingMade{API: page.Example(), err: saveErr}, "/studio?edit=eating-out")
		s.WaitFor("the form", func() bool { return hasButton(s, "Save tile") })
		s.Fill("Title", "Dinners")
		s.Press("button", "Save tile")
		s.WaitFor("the error alert", func() bool { return len(s.QueryAll(`[role="alert"]`)) > 0 })
		if got := s.Field("Title").Value(); got != "Dinners" {
			t.Errorf("typed title was %q, want Dinners", got)
		}
	})
}

func TestMissingTileLeavesCanvasNotBusy(t *testing.T) {
	s := open(t, page.Example(), "/studio?edit=no-such-tile")
	s.WaitFor("the gone message", has(s, "This no longer exists"))
	s.Flush()
	if busy := s.QueryAll(`[aria-busy="true"]`); len(busy) != 0 {
		t.Fatalf("missing tile left %d busy element(s) on the page", len(busy))
	}
}

func TestMissingRateButtonOpensCurrenciesSettings(t *testing.T) {
	s := open(t, page.Example(), "/studio")
	s.WaitFor("missing rate action", has(s, "Trip money needs an exchange rate for CHF."))
	if links := s.QueryAll(`a[href="/settings?view=currencies"]`); len(links) != 1 {
		var hrefs []string
		for _, a := range s.QueryAll("a[href]") {
			if href, ok := a.Attr("href"); ok && strings.Contains(href, "/settings") {
				hrefs = append(hrefs, href)
			}
		}
		t.Fatalf("expected 1 link to /settings?view=currencies, got %d (settings hrefs: %v)", len(links), hrefs)
	}
}
