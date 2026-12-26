// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package planning_test

import (
	"context"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/planning"
	"github.com/monstercameron/CashFlux/internal/money"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/planning"
)

func TestViewerBlockedFromPlanFormDrawers(t *testing.T) {
	b := household(t)
	b.app.Identity.Become(domain.RoleViewer)

	s := b.open(t, "/planning?view=year&open=new")
	says(t, s, "You can look here, but not make this change.")
	if len(s.QueryAll(`[role="dialog"] input, [role="dialog"] button[type="submit"]`)) > 0 {
		t.Fatal("viewer saw plan creation form on ?view=year&open=new")
	}

	s = b.open(t, "/planning?view=year&edit=cafe")
	s.WaitFor("read-only plan drawer", func() bool { return len(s.QueryAll(`[role="dialog"] [data-record]`)) > 0 })
	if len(s.QueryAll(`[role="dialog"] input, [role="dialog"] button[type="submit"]`)) > 0 {
		t.Fatal("viewer saw plan edit form on ?view=year&edit=cafe")
	}
}

type manyStartsBooks struct{ *books }

func (m manyStartsBooks) PlanForm(ctx context.Context, id string) (planning.PlanForm, error) {
	f, err := m.books.PlanForm(ctx, id)
	f.Starts = []planning.Start{
		{AccountID: "a1", Name: "Checking 1", Balance: money.New(100_00, "USD")},
		{AccountID: "a2", Name: "Checking 2", Balance: money.New(200_00, "USD")},
		{AccountID: "a3", Name: "Savings 1", Balance: money.New(300_00, "USD")},
		{AccountID: "a4", Name: "Savings 2", Balance: money.New(400_00, "USD")},
	}
	return f, err
}

func TestStartsWithSelectOmitsChooseOne(t *testing.T) {
	b := manyStartsBooks{household(t)}
	s := b.app.Open(t, "/planning", "/planning?view=year&open=new", page.Page(b), page.Copy)
	s.WaitFor("plan form", func() bool { return len(s.QueryAll(`[role="dialog"] select`)) > 0 })
	for _, opt := range s.QueryAll(`[role="dialog"] select option`) {
		if strings.TrimSpace(opt.Text()) == "Choose one" {
			t.Fatalf("unexpected redundant %q option in startsWith select", opt.Text())
		}
	}
}

func TestStaleHeadlinesClearedOnInvalidOrUnreadInput(t *testing.T) {
	b := household(t)

	s := b.open(t, "/planning?view=purchase&amount=100")
	says(t, s, "Yes.")
	s.Field("Price").Input("abc")
	s.WaitFor("purchase URL cleared on unread", func() bool {
		return !strings.Contains(s.Text(), "After paying $100")
	})

	s = b.open(t, "/planning?view=purchase&amount=100")
	says(t, s, "Yes.")
	s.Field("Price").Input("-5")
	s.WaitFor("purchase URL cleared on negative", func() bool {
		return !strings.Contains(s.Text(), "After paying $100")
	})

	s = b.open(t, "/planning?view=year&amount=100")
	says(t, s, "100")
	s.Field("Spend less each month").Input("51,67")
	s.WaitFor("year trim cleared on unread", func() bool {
		return !strings.Contains(s.Text(), "with $100 less")
	})
}
