// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package transactions_test

import (
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/transactions"
)

// TestTagWithCommaIsFound checks that a tag containing a comma links to a filter address that
// finds the entry instead of splitting it into two tags, while old comma-separated addresses such
// as tag=Paris,2026 still match either of those two tags.
func TestTagWithCommaIsFound(t *testing.T) {
	app := household(t)
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		domain.Transaction{ID: "hotel", AccountID: "checking", Date: march(8), Payee: "Hotel", Desc: "Hotel", CategoryID: "home", Tags: []string{"Paris, 2026"}, Amount: usd(-80_00)},
		domain.Transaction{ID: "train", AccountID: "checking", Date: march(9), Payee: "Train", Desc: "Train", CategoryID: "home", Tags: []string{"Paris"}, Amount: usd(-30_00)},
	)
	api := transactions.New(app.Kernel)
	s := app.Open(t, "/transactions", "/transactions?months=all&open=hotel", page.Page(api), page.Copy)
	s.WaitFor("drawer", has(s, "Paris, 2026"))
	var href string
	for _, a := range s.QueryAll("a") {
		if h, _ := a.Attr("href"); strings.Contains(h, "tag=") {
			href = h
			break
		}
	}
	if href == "" {
		t.Fatal("expected tag link in drawer")
	}
	s.Router().Navigate(href)
	s.Rest()
	text := s.Text()
	if !strings.Contains(text, "Hotel") {
		t.Fatalf("after opening tag link %q, expected Hotel in list:\n%s", href, text)
	}
	if strings.Contains(text, "Corner Market") || strings.Contains(text, "Train") {
		t.Fatalf("after opening tag link %q, expected only Hotel", href)
	}

	// Old addresses with unescaped commas still mean separate tags.
	s.Router().Navigate("/transactions?months=all&tag=Paris,2026")
	s.Rest()
	text = s.Text()
	if !strings.Contains(text, "Train") {
		t.Fatalf("legacy tag=Paris,2026 should match Train")
	}
	if strings.Contains(text, "Hotel") {
		t.Fatalf("legacy tag=Paris,2026 should not match single tag 'Paris, 2026'")
	}
}
