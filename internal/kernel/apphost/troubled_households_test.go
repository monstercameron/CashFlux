// SPDX-License-Identifier: MIT

package apphost

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
)

// troubledHousehold is a random household whose accounts hold little: some are below zero, some cannot pay their next
// bills, some cards are over their limit, and goals and waiting transfers want more than there is. There are four
// currencies, one of which has no exchange rate, accounts that were put away, are locked or left out of net worth, and accounts
// of one person.
func troubledHousehold(seed uint64) parityHousehold {
	rng := rand.New(rand.NewPCG(seed, seed^0x51ed270b))
	now := time.Date(2026, time.March, 2+rng.IntN(26), 14, 0, 0, 0, time.UTC)
	ds := store.Dataset{SchemaVersion: store.SchemaVersion,
		Settings:   parityBaseSettings("USD", map[string]float64{"EUR": 1.1, "JPY": 0.0067}),
		Members:    []domain.Member{{ID: "ana", Name: "Ana", Role: domain.RoleOwner}, {ID: "ben", Name: "Ben", Role: domain.RoleViewer}},
		Categories: []domain.Category{{ID: "home", Name: "Home", Kind: domain.KindExpense}, {ID: "pay", Name: "Pay", Kind: domain.KindIncome}},
	}
	kinds := []domain.AccountType{domain.TypeChecking, domain.TypeSavings, domain.TypeCreditCard, domain.TypeChecking, domain.TypeCash,
		domain.TypeLineOfCredit, domain.TypeLoan, domain.TypeInvestment, domain.TypeDebit}
	owners := []string{domain.GroupOwnerID, domain.GroupOwnerID, "ana", "ben"}
	for i := range 6 + rng.IntN(5) {
		a := domain.Account{ID: fmt.Sprintf("a%d", i), Name: fmt.Sprintf("Account %d", i), Type: kinds[i%len(kinds)], Class: domain.ClassAsset,
			Currency: oneOf(rng, []string{"USD", "USD", "EUR", "JPY", "CHF"}), OwnerID: oneOf(rng, owners), Scope: domain.ScopeShared,
			BalanceAsOf: parityDay(2026, time.January, 1), Archived: i > 1 && rng.IntN(6) == 0}
		if a.OwnerID != domain.GroupOwnerID {
			a.Scope = domain.ScopeIndividual
		}
		a.OpeningBalance = money.New(int64(rng.IntN(1000_00)-200_00), a.Currency)
		if a.ExcludeFromNetWorth = rng.IntN(7) == 0; rng.IntN(7) == 0 {
			a.LockUntil = parityDay(2027, time.January, 1)
		}
		if a.Type.IsLiability() {
			a.Class, a.LiabilitySign = domain.ClassLiability, domain.LiabilityNegativeOwed
			a.OpeningBalance.Amount = -int64(rng.IntN(1000_00))
			if rng.IntN(4) > 0 {
				a.CreditLimit = money.New(int64(rng.IntN(1000_00)), a.Currency)
			}
			if rng.IntN(2) == 0 {
				a.MinPayment, a.DueDayOfMonth = money.New(int64(1_00+rng.IntN(100_00)), a.Currency), 1+rng.IntN(28)
			}
		}
		ds.Accounts = append(ds.Accounts, a)
	}
	for i := range 3 + rng.IntN(5) {
		on := oneOf(rng, ds.Accounts)
		item := domain.Recurring{ID: fmt.Sprintf("r%d", i), Label: fmt.Sprintf("Bill %d", i), AccountID: on.ID, CategoryID: "home", Cadence: domain.CadenceMonthly,
			Amount: money.New(-int64(1_00+rng.IntN(600_00)), on.Currency), NextDue: parityDay(2026, now.Month(), now.Day()+rng.IntN(40)-5)}
		if rng.IntN(5) == 0 {
			item.Label, item.CategoryID, item.Amount.Amount = fmt.Sprintf("Pay %d", i), "pay", -item.Amount.Amount
		}
		ds.Recurring = append(ds.Recurring, item)
	}
	for i := range rng.IntN(20) {
		on := oneOf(rng, ds.Accounts)
		ds.Transactions = append(ds.Transactions, domain.Transaction{ID: fmt.Sprintf("t%d", i), AccountID: on.ID, CategoryID: "home", Payee: fmt.Sprintf("Shop %d", i),
			Date: parityDay(2026, now.Month(), now.Day()+rng.IntN(50)-40), Amount: money.New(-int64(1_00+rng.IntN(80_00)), on.Currency)})
	}
	cash := slices.DeleteFunc(slices.Clone(ds.Accounts), func(a domain.Account) bool { return a.Class != domain.ClassAsset || a.Type == domain.TypeInvestment })
	for i := range rng.IntN(5) {
		goal := domain.Goal{ID: fmt.Sprintf("g%d", i), Name: fmt.Sprintf("Goal %d", i), OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
			TargetAmount: money.New(5000_00, "USD"), CurrentAmount: money.Zero("USD"), Archived: rng.IntN(6) == 0}
		for _, a := range cash {
			if rng.IntN(3) == 0 {
				goal.Allocations = append(goal.Allocations, domain.GoalAllocation{AccountID: a.ID, Amount: money.New(int64(1+rng.IntN(500_00)), a.Currency)})
			}
		}
		ds.Goals = append(ds.Goals, goal)
	}
	for i := range rng.IntN(5) { // decided on Allocate and not made yet; an older version did not say where the money is
		from, to := oneOf(rng, cash), oneOf(rng, ds.Accounts)
		if from.ID == to.ID {
			continue
		}
		amount := int64(1 + rng.IntN(300_00))
		waits := domain.Earmark{ID: fmt.Sprintf("w%d", i), DestinationID: to.ID, DestinationKind: domain.EarmarkKindAccount, CreatedAt: now, Currency: "USD", Amount: money.New(amount, "USD")}
		if to.Class == domain.ClassLiability {
			waits.DestinationKind = domain.EarmarkKindDebt
		}
		if rng.IntN(2) == 0 && from.Currency == to.Currency {
			waits.FromID, waits.Currency, waits.Amount = from.ID, from.Currency, money.New(amount, from.Currency)
			arrives := waits.Amount
			waits.Arrives = &arrives
		}
		ds.Earmarks = append(ds.Earmarks, waits)
	}
	return parityHousehold{name: fmt.Sprintf("troubled %d", seed), now: now, data: ds}
}

func oneOf[T any](rng *rand.Rand, from []T) T { return from[rng.IntN(len(from))] }

// opened is a household in an app of its own.
func opened(t *testing.T, h parityHousehold) *Host {
	t.Helper()
	return answered(New(loadParityApp(t, h.data, h.now), Options{}))(t)
}

// TestAccountsAndGoalsSayTheSameIsSetAside adds up what goals have set aside in each account from the records, and asks
// Goals and Accounts for it: transfers that wait are no part of it, whoever is asked, and an account below zero holds nothing.
func TestAccountsAndGoalsSayTheSameIsSetAside(t *testing.T) {
	over, waits := 0, 0
	for seed := range uint64(150) {
		h := troubledHousehold(seed)
		host := opened(t, h)
		for _, account := range h.data.Accounts {
			sum := money.Zero(account.Currency)
			for _, goal := range h.data.Goals {
				for _, a := range goal.Allocations {
					if a.AccountID == account.ID {
						sum.Amount += a.Amount.Amount
					}
				}
			}
			page := answered(host.Goals.Page(t.Context(), goals.View{AccountID: account.ID}))(t)
			place := goals.Place{Amount: kernel.Total{Amount: money.Zero(account.Currency)}}
			if len(page.Places) > 0 {
				place = page.Places[0]
			}
			if place.Amount.Amount != sum || page.Opening != nil && page.Opening.Amount.Amount != sum {
				t.Errorf("%s, %s: Goals says %v is set aside, and it is %v", h.name, account.ID, place.Amount.Amount, sum)
			}
			details := answered(host.Accounts.Details(t.Context(), account.ID, 0))(t)
			listed := money.Zero(account.Currency)
			for _, aside := range details.Aside {
				if aside.GoalID != "" {
					listed.Amount += aside.Amount.Amount
				} else {
					waits++
				}
			}
			if listed != sum {
				t.Errorf("%s, %s: the drawer lists %v for goals, and it is %v", h.name, account.ID, listed, sum)
			}
			said := slices.IndexFunc(details.Concerns, func(c accounts.Concern) bool { return c.Kind == accounts.Overbooked })
			if want := place.Over != nil && !account.Archived; (said >= 0) != want {
				t.Errorf("%s, %s: Accounts says too much is set aside: %v, Goals: %v", h.name, account.ID, said >= 0, want)
			}
			if said >= 0 {
				over++
				if c := details.Concerns[said]; c.Amount != sum || place.Over != nil && *place.Over != money.New(sum.Amount-max(0, c.Balance.Amount), account.Currency) {
					t.Errorf("%s, %s: Accounts says %v of %v, and Goals that %v is set aside and %v too much", h.name, account.ID, c.Amount, c.Balance, sum, place.Over)
				}
			}
		}
	}
	if over < 20 || waits < 20 {
		t.Errorf("only %d accounts with too much set aside and %d waiting transfers", over, waits)
	}
}
