// SPDX-License-Identifier: MIT

package assistant

import (
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

// both answers what a conversation says, once as people get it and once with all books of the household
// read, as it was worked out before.
func both(t *testing.T, h *home, id string) (got, want Conversation) {
	t.Helper()
	s := service{k: h.Kernel, outside: Outside{Talker: h.service}}
	c, err := s.connection(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	want, err = ask(t.Context(), s, func(b *books) (Conversation, error) { return s.conversation(b, c, id) })
	if err != nil {
		t.Fatal(err)
	}
	if got, err = s.Conversation(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	return got, want
}

// A conversation says the same without the money records: with proposals that are open, approved, undone,
// approved again and declined, with an answer of the device, for a viewer, and for what was kept earlier.
func TestAConversationNeedsNoBooks(t *testing.T) {
	h := household(t)
	h.Clock.Set(h.Clock.Now().Add(9 * time.Hour))
	kerneltest.Seed(t, h.Fixture, kernel.Accounts, account("chf", "Swiss Vault", domain.TypeSavings, money.New(50000, "CHF")))
	same := func(id string, state ProposalState) {
		t.Helper()
		got, want := both(t, h, id)
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %+v\nwith the books: %+v", state, got, want)
		}
		if state == "" {
			return
		}
		for _, m := range got.Messages {
			if m.Proposal != nil && m.Proposal.State == state {
				return
			}
		}
		t.Errorf("no proposal is %s: %+v", state, got.Messages)
	}

	open := h.propose(t, "p", Detail, call("set_category", `{"payment":"p1","category":"Fun"}`))
	same("c-p", Open)
	receipt := must(h.Approve(t.Context(), Approval{ProposalID: open.ID, Stamp: open.Stamp, ChangeIDs: []string{open.Changes[0].ID}}))(t)
	same("c-p", Approved)
	undone := must(h.Kernel.Undo(t.Context(), receipt))(t)
	same("c-p", Undone)
	must(h.Kernel.Undo(t.Context(), undone))(t)
	same("c-p", Approved)

	other := h.propose(t, "o", Detail, call("set_category", `{"payment":"p1","category":"Rent"}`))
	must(h.Decline(t.Context(), other.ID))(t)
	same("c-o", Declined)

	h.put(t, "c-device", "q", "what can we spend")
	same("c-device", "")
	kerneltest.Seed(t, h.Fixture, kernel.SavedInsights, domain.SavedInsight{ID: "pin", Text: "An answer", CreatedAt: h.Clock.Now()})
	same(keptID, "")
	h.Identity.Become(domain.RoleViewer)
	same("c-p", Approved)
	same(keptID, "")
}

// BenchmarkConversation opens a conversation with a proposal among ten years of payments.
func BenchmarkConversation(b *testing.B) {
	h := household(b)
	list := make([]domain.Transaction, 3000)
	for i := range list {
		list[i] = domain.Transaction{ID: fmt.Sprintf("many-%04d", i), AccountID: "chk", Date: day(3, 1).AddDate(0, 0, -i*6/5), Payee: fmt.Sprintf("Shop %d", i%40),
			Desc: fmt.Sprintf("Shop %d", i%40), Amount: usd(int64(-1000 - i%700)), CategoryID: "food", Reviewed: true}
	}
	kerneltest.Seed(b, h.Fixture, kernel.Transactions, list...)
	h.do(b, func(tx *kernel.Tx) error {
		return keep(tx, kernel.Values, keyProposal+"p", domain.AIProposal{ID: "p", Changes: []domain.AIChange{{ID: "1"}}})
	})
	kerneltest.Seed(b, h.Fixture, kernel.Conversations, domain.Conversation{ID: "c", Title: "Talk", Messages: []domain.ChatMessage{
		{ID: "q", Role: roleUser, Text: "Sort it", CreatedAt: h.Clock.Now()}, {ID: "a", Role: roleAssistant, By: string(ByService), Text: "Like this", ProposalID: "p", CreatedAt: h.Clock.Now()}}})
	s := service{k: h.Kernel, outside: Outside{Talker: h.service}}
	c, err := s.connection(b.Context())
	if err != nil {
		b.Fatal(err)
	}
	b.Run("all books", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if _, err := ask(b.Context(), s, func(all *books) (Conversation, error) { return s.conversation(all, c, "c") }); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("as it is", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if _, err := s.Conversation(b.Context(), "c"); err != nil {
				b.Fatal(err)
			}
		}
	})
}
