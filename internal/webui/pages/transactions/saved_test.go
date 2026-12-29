// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package transactions_test

import (
	"context"
	"sync/atomic"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/transactions"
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

func TestASavedViewWhoseMemberIsGone(t *testing.T) {
	s := real(t, overLimit(t), "/transactions?saved=v&member=gone")
	s.WaitFor("member gone notice", has(s, "That person is no longer in the household, so this shows everyone's."))
	s.WaitFor("view still opens", has(s, "Corner Market"))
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

type spyHome struct {
	pinned []string
	reads  atomic.Int32
}

func (h *spyHome) PinnedViews(context.Context) ([]string, error) {
	h.reads.Add(1)
	return h.pinned, nil
}
func (*spyHome) PinView(context.Context, string, string, string) (kernel.Receipt, error) {
	return kernel.Receipt{}, nil
}
func (*spyHome) UnpinView(context.Context, string) (kernel.Receipt, error) {
	return kernel.Receipt{}, nil
}

// Home.PinnedViews is only queried when an active saved view can be pinned or unpinned.
func TestPinnedViewsDeferredUntilSavedViewActive(t *testing.T) {
	app := overLimit(t)
	h := &spyHome{pinned: []string{"v"}}
	area := transactions.New(app.Kernel)
	s := app.Open(t, "/transactions", "/transactions", page.New(area, page.Receipts{}, h), page.Copy)
	s.WaitFor("the list", has(s, "Corner Market"))
	if n := h.reads.Load(); n != 0 {
		t.Fatalf("PinnedViews called %d times on default /transactions open, want 0", n)
	}
	s = app.Open(t, "/transactions", "/transactions?saved=v&open=filters", page.New(area, page.Receipts{}, h), page.Copy)
	s.WaitFor("take off Home button", has(s, "Take off Home"))
	if n := h.reads.Load(); n == 0 {
		t.Fatalf("PinnedViews not called when saved view is active")
	}
}

func TestSavingAViewUnderATakenName(t *testing.T) {
	app := household(t)
	s := real(t, app, "/transactions?open=filters&q=corner")
	s.Press("button", "Save this view")
	s.Fill("Name", "Groceries")
	s.Press("button", "Save")
	s.WaitFor("saved toast", has(s, "View saved"))

	s.Field("Kind").Change("out")
	s.WaitFor("save button returns", has(s, "Save this view"))
	s.Press("button", "Save this view")
	s.Fill("Name", "groceries")
	s.Press("button", "Save")
	s.WaitFor("replaced toast", has(s, "View groceries replaced"))
}
