// SPDX-License-Identifier: MIT

package documents

import (
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
)

// changeAccount stores an account as its own page would, or removes it.
func (h home) changeAccount(id string, edit func(*domain.Account)) {
	h.Helper()
	h.ok(h.Kernel.Do(h.Context(), kernel.Command{Name: "test.account", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		if edit == nil {
			_, err := kernel.Delete(tx, kernel.Accounts, id)
			return err
		}
		a, err := kernel.Require(tx, kernel.Accounts, id)
		if err != nil {
			return err
		}
		edit(&a)
		return kernel.Put(tx, kernel.Accounts, a)
	}}))
}

// A file was read into savings, and before its lines were added somebody changed that account. What a person had looked at
// does not hold any more, so nothing is booked with it; an account that is gone or put away is asked for again.
func TestTheAccountOfAWaitingFileChanges(t *testing.T) {
	for name, c := range map[string]struct {
		edit func(*domain.Account)
		asks bool // which account it is
	}{
		"removed":  {nil, true},
		"archived": {func(a *domain.Account) { a.Archived = true }, true},
		"another currency": {func(a *domain.Account) {
			a.Currency, a.OpeningBalance = "JPY", money.New(0, "JPY")
		}, false},
		"a debt": {func(a *domain.Account) {
			a.Type, a.Class, a.LiabilitySign = domain.TypeCreditCard, domain.ClassLiability, domain.LiabilityNegativeOwed
		}, false},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHome(t)
			seen := h.read("july", "savings", "07/01/2026,GROCER,-12.50\n07/01/2026,PAY,100.00\n").Stamp
			h.changeAccount("savings", c.edit)
			before := h.Store.Dump()
			if _, err := h.s.Add(h.Context(), "july", seen); !errors.Is(err, kernel.ErrConflict) && !errors.Is(err, kernel.ErrInvalid) {
				t.Errorf("adding what was seen before: %v", err)
			}
			if !reflect.DeepEqual(h.Store.Dump(), before) {
				t.Error("a refusal changed something")
			}
			question := h.question("july", QuestionAccount)
			offered := slices.ContainsFunc(question.Options, func(o Choice) bool { return o.ID == "savings" })
			if question.Open != c.asks || offered == c.asks {
				t.Errorf("the question about the account is %+v", question)
			}
		})
	}
}
