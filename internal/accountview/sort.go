// SPDX-License-Identifier: MIT

package accountview

import (
	"sort"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/acctsort"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/freshness"
	"github.com/monstercameron/CashFlux/internal/money"
)

// SortMode names a user-selectable ordering for the accounts list.
type SortMode string

const (
	// SortAttention puts stale accounts first, then largest net-worth contribution
	// descending (the page's default risk-first ordering).
	SortAttention SortMode = "attention"
	// SortType groups accounts by their visual archetype (cash, retirement,
	// investments, held assets, monthly bills, credit statements, loans & mortgages).
	SortType SortMode = "type"
	// SortBalanceDesc orders by signed net-worth contribution high to low
	// (largest assets first, largest debts last).
	SortBalanceDesc SortMode = "balance_desc"
	// SortBalanceAsc orders by signed net-worth contribution low to high
	// (largest debts first, largest assets last).
	SortBalanceAsc SortMode = "balance_asc"
	// SortName orders alphabetically A–Z by account name (case-insensitive).
	SortName SortMode = "name"
	// SortDueDate puts accounts with a monthly due day first (1st → 31st), followed
	// by accounts without a due day in attention order.
	SortDueDate SortMode = "due"
	// SortAPRDesc puts accounts carrying an interest rate first (highest APR down),
	// followed by accounts without an APR in attention order.
	SortAPRDesc SortMode = "apr_desc"
	// SortStaleOldest puts never-updated and oldest-updated balances first.
	SortStaleOldest SortMode = "stale_oldest"
)

// NormalizeSortMode maps an empty or unknown stored key back to SortAttention.
func NormalizeSortMode(raw string) SortMode {
	switch SortMode(strings.TrimSpace(raw)) {
	case SortAttention:
		return SortAttention
	case SortType:
		return SortType
	case SortBalanceDesc:
		return SortBalanceDesc
	case SortBalanceAsc:
		return SortBalanceAsc
	case SortName:
		return SortName
	case SortDueDate:
		return SortDueDate
	case SortAPRDesc:
		return SortAPRDesc
	case SortStaleOldest:
		return SortStaleOldest
	default:
		return SortAttention
	}
}

// archetypeRank returns the canonical display order for SortType, matching the
// hero's Asset Composition progression followed by recurring bills and debts.
func archetypeRank(t domain.AccountType) int {
	switch BuildAccountProfile(domain.Account{Type: t}, money.Money{}).Archetype {
	case ArchetypeCash:
		return 0
	case ArchetypeRetirement:
		return 1
	case ArchetypeInvest:
		return 2
	case ArchetypeHeld:
		return 3
	case ArchetypeBill:
		return 4
	case ArchetypeRevolving:
		return 5
	case ArchetypeLoan:
		if t == domain.TypeMortgage {
			return 7
		}
		return 6
	default:
		return 8
	}
}

// Sort orders accounts in place according to mode. Per-account freshness, base
// currency conversion, archetype rank, APR, and normalized name are computed once
// up front so comparisons never re-scan or re-convert.
func Sort(accounts []domain.Account, mode SortMode, balances map[string]money.Money, windows map[domain.AccountType]int, rates currency.Rates, base string, now time.Time) {
	mode = NormalizeSortMode(string(mode))
	if mode == SortAttention {
		SortRiskFirst(accounts, balances, windows, rates, base, now)
		return
	}

	type meta struct {
		stale       bool
		value       int64
		nameLower   string
		typeRank    int
		hasDue      bool
		dueDay      int
		hasAPR      bool
		apr         float64
		hasUpdated  bool
		updatedUnix int64
	}
	info := make(map[string]meta, len(accounts))
	for _, a := range accounts {
		apr, hasAPR := a.RateAPR()
		hasDue := a.DueDayOfMonth >= 1 && a.DueDayOfMonth <= 31
		m := meta{
			stale:      freshness.IsStale(a, windows, now),
			value:      Contribution(a, balances[a.ID], rates, base),
			nameLower:  strings.ToLower(a.Name),
			typeRank:   archetypeRank(a.Type),
			hasDue:     hasDue,
			dueDay:     a.DueDayOfMonth,
			hasAPR:     hasAPR && apr > 0,
			apr:        apr,
			hasUpdated: !a.BalanceAsOf.IsZero(),
		}
		if m.hasUpdated {
			m.updatedUnix = a.BalanceAsOf.UnixNano()
		}
		info[a.ID] = m
	}

	tieBreak := func(ai, aj domain.Account, mi, mj meta) bool {
		if mi.nameLower != mj.nameLower {
			return mi.nameLower < mj.nameLower
		}
		return ai.ID < aj.ID
	}

	sort.SliceStable(accounts, func(i, j int) bool {
		ai, aj := accounts[i], accounts[j]
		mi, mj := info[ai.ID], info[aj.ID]
		switch mode {
		case SortType:
			if mi.typeRank != mj.typeRank {
				return mi.typeRank < mj.typeRank
			}
			if mi.value != mj.value {
				return mi.value > mj.value
			}
			return tieBreak(ai, aj, mi, mj)

		case SortBalanceDesc:
			if mi.value != mj.value {
				return mi.value > mj.value
			}
			return tieBreak(ai, aj, mi, mj)

		case SortBalanceAsc:
			if mi.value != mj.value {
				return mi.value < mj.value
			}
			return tieBreak(ai, aj, mi, mj)

		case SortName:
			return tieBreak(ai, aj, mi, mj)

		case SortDueDate:
			if mi.hasDue != mj.hasDue {
				return mi.hasDue
			}
			if mi.hasDue && mi.dueDay != mj.dueDay {
				return mi.dueDay < mj.dueDay
			}
			if mi.stale != mj.stale || mi.value != mj.value {
				return acctsort.RiskFirstLess(mi.stale, mj.stale, mi.value, mj.value)
			}
			return tieBreak(ai, aj, mi, mj)

		case SortAPRDesc:
			if mi.hasAPR != mj.hasAPR {
				return mi.hasAPR
			}
			if mi.hasAPR && mi.apr != mj.apr {
				return mi.apr > mj.apr
			}
			if mi.stale != mj.stale || mi.value != mj.value {
				return acctsort.RiskFirstLess(mi.stale, mj.stale, mi.value, mj.value)
			}
			return tieBreak(ai, aj, mi, mj)

		case SortStaleOldest:
			if mi.hasUpdated != mj.hasUpdated {
				// Never-updated accounts sort before accounts with a known check date.
				return !mi.hasUpdated
			}
			if mi.hasUpdated && mi.updatedUnix != mj.updatedUnix {
				return mi.updatedUnix < mj.updatedUnix
			}
			if mi.value != mj.value {
				return mi.value > mj.value
			}
			return tieBreak(ai, aj, mi, mj)

		default:
			return acctsort.RiskFirstLess(mi.stale, mj.stale, mi.value, mj.value)
		}
	})
}
