// SPDX-License-Identifier: MIT

package household_test

import (
	"context"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// kept is a household whose rules between records are kept, and in which ana is the only owner.
func kept(t *testing.T) *home {
	t.Helper()
	h := &home{Fixture: kerneltest.New(t, func(c *kernel.Config) { c.Invariants = household.Invariants() }), device: &device{}}
	h.API = household.New(h.Kernel, h.device, func(context.Context, string) {})
	kerneltest.Seed(t, h.Fixture, kernel.Members,
		domain.Member{ID: "ana", Name: "Ana", Order: 1, IsDefault: true, Role: domain.RoleOwner},
		domain.Member{ID: "ben", Name: "Ben", Order: 2, Role: domain.RoleAdmin})
	return h
}

func (h *home) edit(t *testing.T, id string, change func(*household.PersonDraft)) kernel.Receipt {
	t.Helper()
	form, err := h.PersonForm(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	change(&form.Edit.PersonDraft)
	receipt, err := h.EditPerson(t.Context(), form.Edit)
	if err != nil {
		t.Fatal(err)
	}
	return receipt
}

func (h *home) reverse(t *testing.T, r kernel.Receipt) error {
	t.Helper()
	_, err := h.Reverse(t.Context(), r.EntryID, func(*kernel.Tx, kernel.Reversal) error { return nil })
	return err
}

func TestAnUndoLeavesAnOwnerInTheHousehold(t *testing.T) {
	h := kept(t)
	up := h.edit(t, "ben", func(d *household.PersonDraft) { d.Role = domain.RoleOwner })
	down := h.edit(t, "ana", func(d *household.PersonDraft) { d.Role = domain.RoleViewer })
	refused(t, h.reverse(t, up), "role "+household.RuleOwner)
	if err := h.reverse(t, down); err != nil {
		t.Fatal(err)
	}
	if err := h.reverse(t, up); err != nil {
		t.Errorf("ana is an owner again: %v", err)
	}
}

func TestAnUndoGivesNoTwoPeopleOneName(t *testing.T) {
	h := kept(t)
	renamed := h.edit(t, "ben", func(d *household.PersonDraft) { d.Name = "Benjamin" })
	if _, err := h.AddPerson(t.Context(), household.PersonDraft{ID: "new", Name: "BEN", Role: domain.RoleViewer}); err != nil {
		t.Fatal(err)
	}
	refused(t, h.reverse(t, renamed), "name "+household.RuleName)
}

// Two devices each added a Ben before they synced.
func TestTwoOfANameCanStillBeChanged(t *testing.T) {
	h := kept(t)
	kerneltest.Seed(t, h.Fixture, kernel.Members, domain.Member{ID: "other", Name: "ben", Order: 3, Role: domain.RoleViewer})
	h.edit(t, "other", func(d *household.PersonDraft) { d.Role = domain.RoleAdmin })
	h.edit(t, "other", func(d *household.PersonDraft) { d.Name = "Benny" })
	form, err := h.PersonForm(t.Context(), "other")
	if err != nil {
		t.Fatal(err)
	}
	form.Edit.Name = "Ana"
	_, err = h.EditPerson(t.Context(), form.Edit)
	refused(t, err, "name nameTaken")
}
