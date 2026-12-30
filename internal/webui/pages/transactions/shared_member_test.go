// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package transactions_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	people "github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/transactions"
)

// TestSharedEntryAfterMemberLeft checks that after a co-owner leaves the household, the drawer and
// list show "the household" alongside the remaining member, the edit form offers "The household"
// ticked so the user can remove it, and removing it makes the full amount count for Alex on
// Household. An entry without the household group owner does not show that choice.
func TestSharedEntryAfterMemberLeft(t *testing.T) {
	app := household(t)
	kerneltest.Seed(t, app.Fixture, kernel.Members,
		domain.Member{ID: "a", Name: "Alex"},
		domain.Member{ID: "b", Name: "Sam"},
		domain.Member{ID: "c", Name: "Kim"},
	)
	shared := domain.Transaction{ID: "shared", AccountID: "checking", Date: march(9), Payee: "Market", Desc: "Market", CategoryID: "food", Reviewed: true, Amount: usd(-50_00)}
	shared.SetOwners([]string{"a", "c"})
	solo := domain.Transaction{ID: "solo", AccountID: "checking", Date: march(9), Payee: "Cafe", Desc: "Cafe", CategoryID: "food", Reviewed: true, Amount: usd(-10_00)}
	solo.SetOwners([]string{"a"})
	kerneltest.Seed(t, app.Fixture, kernel.Transactions, shared, solo)

	hh := people.New(app.Kernel, &people.Memory{}, func(context.Context, string) {})
	if _, err := hh.RemovePerson(t.Context(), "c", ""); err != nil {
		t.Fatal(err)
	}
	api := transactions.New(app.Kernel)

	// List shows "For Alex and the household".
	s := app.Open(t, "/transactions", "/transactions", page.Page(api), page.Copy)
	s.WaitFor("list", has(s, "Market"))
	if !strings.Contains(s.Text(), "Alex and the household") {
		t.Fatalf("list should show 'Alex and the household':\n%s", s.Text())
	}

	// Drawer shows Alex and the household.
	s.Router().Navigate("/transactions?open=shared")
	s.WaitFor("drawer", has(s, "Market", "For"))
	if !strings.Contains(s.Text(), "The household") {
		t.Fatalf("drawer should show 'The household':\n%s", s.Text())
	}

	openMore := func() {
		if btn := s.Find("button", "More choices"); btn != nil {
			if expanded, _ := btn.Attr("aria-expanded"); expanded == "false" {
				s.User.Click(btn)
			}
		}
		s.WaitFor("more choices", has(s, "Note"))
	}

	// Form for an entry without group hides "The household".
	s = app.Open(t, "/transactions", "/transactions?edit=solo", page.Page(api), page.Copy)
	waitDialogForm(s)
	openMore()
	if strings.Contains(s.Text(), "The household") {
		t.Fatalf("solo entry form should not offer 'The household'")
	}

	// Form for the shared entry shows "The household" ticked; unticking and saving leaves only ["a"].
	s = app.Open(t, "/transactions", "/transactions?edit=shared", page.Page(api), page.Copy)
	waitDialogForm(s)
	openMore()
	var groupBox *struct{ found bool }
	var seenVals []string
	for _, o := range s.QueryAll("[role=dialog] input[type=checkbox]") {
		v, _ := o.Attr("value")
		seenVals = append(seenVals, v)
		if v == domain.GroupOwnerID {
			groupBox = &struct{ found bool }{true}
			s.User.Click(o)
			break
		}
	}
	if groupBox == nil {
		f, _ := api.Form(t.Context(), "shared", transactions.Seed{})
		t.Fatalf("shared entry form did not offer a checkbox for %q (draft.MemberIDs=%q, members=%+v, checkboxes=%q, text=%s)",
			domain.GroupOwnerID, f.Draft.MemberIDs, f.Members, seenVals, s.Text())
	}
	press(t, s, "Save changes")
	s.WaitFor("saved", has(s, "Changes saved"))
	got, err := kernel.Query(context.Background(), app.Kernel, func(r kernel.Reader) (domain.Transaction, error) {
		return kernel.Require(r, kernel.Transactions, "shared")
	})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got.Owners(), []string{"a"}) {
		t.Fatalf("owners after unticking household = %q, want [a]", got.Owners())
	}
	det, err := hh.Open(context.Background(), "a")
	if err != nil {
		t.Fatal(err)
	}
	if det.Person.Month.Spent == nil || det.Person.Month.Spent.Amount.Amount != 60_00 { // 50 Market + 10 Cafe
		t.Fatalf("Alex spent = %+v, want 60.00", det.Person.Month.Spent)
	}
}
