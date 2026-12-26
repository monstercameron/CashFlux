// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package transactions_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
)

// Another page leads to a saved view by its id. The page is then as if it was chosen here: its search
// is in the field.
func TestASavedViewByItsID(t *testing.T) {
	s := real(t, overLimit(t), "/transactions?saved=v")
	s.WaitFor("only what it shows", func() bool { return has(s, "Corner Market")() && without(s, "Paint Barn")() })
	s.WaitFor("its search in the field", func() bool { return s.Find("searchbox", "Search transactions").Value() == "corner" })
}

func TestASavedViewThatIsGone(t *testing.T) {
	s := real(t, overLimit(t), "/transactions?saved=gone")
	s.WaitFor("the page as it opens", has(s, "Corner Market", "Paint Barn"))
}

// A tile on Home is about the member that is chosen there. The page has to come to the same amount.
func TestASavedViewForOneMember(t *testing.T) {
	app := overLimit(t)
	kerneltest.Seed(t, app.Fixture, kernel.Members, domain.Member{ID: "ann", Name: "Ann"}, domain.Member{ID: "ben", Name: "Ben"})
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		domain.Transaction{ID: "anns", AccountID: "checking", Date: march(11), Payee: "Corner Bakery", Desc: "Corner Bakery", Amount: usd(-7_00), CategoryID: "food", MemberIDs: []string{"ann"}},
		domain.Transaction{ID: "bens", AccountID: "checking", Date: march(11), Payee: "Corner Books", Desc: "Corner Books", Amount: usd(-9_00), CategoryID: "food", MemberIDs: []string{"ben"}})
	s := real(t, app, "/transactions?saved=v&member=ann")
	s.WaitFor("only what is for Ann", func() bool { return has(s, "Corner Bakery")() && without(s, "Corner Books")() })
}

// A view that names its members is about them, whoever is chosen on Home.
func TestASavedViewWithMembersOfItsOwn(t *testing.T) {
	app := household(t)
	kerneltest.Seed(t, app.Fixture, kernel.Members, domain.Member{ID: "ann", Name: "Ann"}, domain.Member{ID: "ben", Name: "Ben"})
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		domain.Transaction{ID: "anns", AccountID: "checking", Date: march(11), Payee: "Corner Bakery", Desc: "Corner Bakery", Amount: usd(-7_00), CategoryID: "food", MemberIDs: []string{"ann"}},
		domain.Transaction{ID: "bens", AccountID: "checking", Date: march(11), Payee: "Corner Books", Desc: "Corner Books", Amount: usd(-9_00), CategoryID: "food", MemberIDs: []string{"ben"}})
	if _, err := transactions.New(app.Kernel).SaveView(t.Context(), "bens", "Ben reads", transactions.View{Search: "corner", MemberIDs: []string{"ben"}}); err != nil {
		t.Fatal(err)
	}
	s := real(t, app, "/transactions?saved=bens&member=ann")
	s.WaitFor("only what is for Ben", func() bool { return has(s, "Corner Books")() && without(s, "Corner Bakery")() })
}

func TestUnknownTagFilterShowsName(t *testing.T) {
	s := real(t, household(t), "/transactions?tag=nothing")
	s.WaitFor("unknown tag chip", has(s, "nothing"))
}
