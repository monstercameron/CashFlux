// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package transactions_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/transactions"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// entries are the names in the menu that is open.
func entries(s *webuitest.Screen) []string {
	var out []string
	for _, entry := range s.QueryAll("[role=menuitem]") {
		out = append(out, strings.TrimSpace(entry.Text()))
	}
	return out
}

func TestImportsComeFirstInTheMenu(t *testing.T) {
	s := open(t, page.Example(), "/transactions")
	s.WaitFor("the list", has(s, "Greenleaf Foods"))
	menus := s.QueryAll("header button[aria-haspopup=menu]")
	if len(menus) != 1 {
		t.Fatalf("the page has %d menus beside its button", len(menus))
	}
	s.User.Click(menus[0])
	want := []string{"Import a CSV, PDF or photo", "Take an import back"}
	if got := entries(s); len(got) < 2 || !slices.Equal(got[:2], want) {
		t.Fatalf("the menu starts with %q, want %q", got, want)
	}
}

func TestTheTransactionsOfOneImportCanBeTakenBack(t *testing.T) {
	link := func(s *webuitest.Screen) string {
		for _, a := range s.QueryAll("a") {
			if strings.TrimSpace(a.Text()) == "Take this import back" {
				href, _ := a.Attr("href")
				return href
			}
		}
		return ""
	}
	f := examples()
	s := open(t, f, "/transactions?document=june")
	s.WaitFor("the way back", func() bool { return link(s) == "/documents?takeback=june" })
	f.page = func(p *transactions.Page) { p.CanEdit = false }
	s = open(t, f, "/transactions?document=june")
	s.WaitFor("the search", func() bool { return len(s.QueryAll("input[type=search], [role=searchbox]")) > 0 })
	if link(s) != "" {
		t.Error("a viewer is offered to take the import back")
	}
}
