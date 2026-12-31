// SPDX-License-Identifier: MIT

package budgets

import (
	"maps"
	"slices"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
)

type poolCheckState struct {
	currencies []string
	contribs   map[string][]budgeting.PoolEvent
	positions  map[string]budgeting.PoolPosition
	ledgers    map[string]domain.OverflowPoolLedger
}

func (s service) capturePoolCheckState(tx *kernel.Tx, in calendar) (poolCheckState, error) {
	all, err := kernelread.BudgetsWithRemoved(tx)
	if err != nil {
		return poolCheckState{}, err
	}
	currencies, err := discoverPoolCurrencies(tx, all, in.base)
	if err != nil || len(currencies) == 0 {
		return poolCheckState{}, err
	}
	snap, err := s.loadPool(tx, in, tx.Today())
	if err != nil {
		return poolCheckState{}, err
	}
	ledgers := make(map[string]domain.OverflowPoolLedger, len(currencies))
	for _, cur := range currencies {
		ledger, _, _, err := readPoolLedgerRaw(tx, cur)
		if err != nil {
			return poolCheckState{}, err
		}
		ledgers[cur] = ledger
	}
	return poolCheckState{
		currencies: currencies,
		contribs:   snap.contribs,
		positions:  snap.positions,
		ledgers:    ledgers,
	}, nil
}

func (s service) checkPoolNoNewDeficit(tx *kernel.Tx, in calendar, before poolCheckState) (*money.Money, error) {
	after, err := s.capturePoolCheckState(tx, in)
	if err != nil {
		return nil, err
	}
	for _, cur := range unionCurrencies(before.currencies, after.currencies) {
		beforeDraws := before.ledgers[cur].Draws
		afterDraws := after.ledgers[cur].Draws
		if len(beforeDraws) == 0 && len(afterDraws) == 0 {
			continue
		}
		ok, err := budgeting.PoolNoNewCheckpointDeficit(cur, before.contribs[cur], beforeDraws, after.contribs[cur], afterDraws, tx.Today())
		if err != nil {
			return nil, err
		}
		if !ok {
			avail := money.New(after.positions[cur].Available, cur)
			return &avail, nil
		}
	}
	return nil, nil
}

func (s service) checkPoolAfterRemove(tx *kernel.Tx, in calendar, before poolCheckState) error {
	short, err := s.checkPoolNoNewDeficit(tx, in, before)
	if err != nil || short == nil {
		return err
	}
	var problems kernel.Problems
	problems.Add("", ProblemPoolUsed)
	return problems.Err()
}

func unionCurrencies(a, b []string) []string {
	if len(a) == 0 && len(b) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(a)+len(b))
	for _, cur := range a {
		seen[cur] = true
	}
	for _, cur := range b {
		seen[cur] = true
	}
	return slices.Sorted(maps.Keys(seen))
}
