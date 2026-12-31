// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package transactions_test

import (
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/transactions"
)

// TestTheListComesAfterTheTools shows that the page can be used before the list is drawn, so that a tap does
// not wait for both, and that nothing is missing at the end.
func TestTheListComesAfterTheTools(t *testing.T) {
	whole := household(t)
	s := whole.Open(t, "/transactions", "/transactions", page.Page(transactions.New(whole.Kernel)), page.Copy)
	s.WaitFor("the list", has(s, "Corner Market", "Paint Barn"))
	s.Rest()
	want := s.Text()
	// On phones the closed daily-spending disclosure mounts eagerly without steps and lazily
	// under MountFolded in stepped mode; replace the full disclosure text with its summary alone.
	if disc, sum := s.QueryAll("details#days-disclosure"), s.QueryAll("details#days-disclosure > summary"); len(disc) == 1 && len(sum) == 1 {
		full := strings.ReplaceAll(disc[0].Text(), "\u00a0", " ")
		want = strings.Replace(want, full, sum[0].Text(), 1)
	}
	app := household(t)
	app.InSteps = true
	s = app.Open(t, "/transactions", "/transactions", page.Page(transactions.New(app.Kernel)), page.Copy)
	s.WaitFor("the tools", has(s, "Filters"))
	if strings.Contains(s.Text(), "Paint Barn") {
		t.Fatalf("the list was drawn with the tools:\n%s", s.Text())
	}
	s.Rest()
	s.WaitFor("the list", has(s, "Corner Market", "Paint Barn"))
	if got := s.Text(); got != want {
		t.Fatalf("stepped page differs:\ngot:  %q\nwant: %q", got, want)
	}
}
