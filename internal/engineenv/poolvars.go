// SPDX-License-Identifier: MIT

package engineenv

import (
	"cmp"
	"slices"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// PoolDef is a named group of account IDs, passed in from the wasm layer (which holds the
// persisted pool config), so the pure engine can expose a pool's combined value.
type PoolDef struct {
	Name       string
	VarName    string
	AccountIDs []string
}

// AccountGroupDef is a named group of account IDs (an /accounts grouping, AC1),
// passed in from the wasm layer, so the pure engine can expose a group's net
// subtotal as group_<slug>_total. Same shape as PoolDef; separate type so the two
// variable families stay independent.
type AccountGroupDef struct {
	ID         string
	Name       string
	VarName    string
	AccountIDs []string
}

// PoolVarFields are the per-pool metric suffixes exposed on the surface.
var PoolVarFields = []string{"value"}

// PoolVarBase pairs a pool with the disambiguated variable prefix its values are keyed
// under ("pool_<slug>_"). Single source of truth for per-pool variable naming.
type PoolVarBase struct {
	Pool   PoolDef
	Prefix string // e.g. "pool_retirement_"
}

// PoolVarBases returns one entry per named pool, in stable order, with same-name pools
// disambiguated by a numeric suffix. An explicit VarName wins over the display name.
func PoolVarBases(pools []PoolDef) []PoolVarBase {
	named := names{}
	out := make([]PoolVarBase, 0, len(pools))
	for _, p := range pools {
		slug := named.next(cmp.Or(p.VarName, p.Name))
		if slug == "" {
			continue
		}
		out = append(out, PoolVarBase{Pool: p, Prefix: "pool_" + slug + "_"})
	}
	return out
}

// GroupVarFields are the per-group metric suffixes exposed on the surface.
var GroupVarFields = []string{"total"}

// GroupVarBase pairs a group with the disambiguated variable prefix its values are
// keyed under ("group_<slug>_"). Single source of truth for per-group naming.
type GroupVarBase struct {
	Group  AccountGroupDef
	Prefix string // e.g. "group_shared_"
}

// GroupVarBases returns one entry per named group, in stable order, with same-name
// groups disambiguated by a numeric suffix. An explicit VarName wins over the name.
func GroupVarBases(groups []AccountGroupDef) []GroupVarBase {
	named := names{}
	out := make([]GroupVarBase, 0, len(groups))
	for _, g := range groups {
		slug := named.next(cmp.Or(g.VarName, g.Name))
		if slug == "" {
			continue
		}
		out = append(out, GroupVarBase{Group: g, Prefix: "group_" + slug + "_"})
	}
	return out
}

// addPoolVars exposes each account pool as a pool_<slug>_value variable: the combined
// current balance of its member accounts (FX-converted to base), so a custom group like
// "Retirement" (401k + Roth IRA) can be referenced by name in any formula or widget.
func addPoolVars(out map[string]float64, d Data, major func(int64) float64, rates currency.Rates, bals map[string]money.Money) {
	for _, base := range PoolVarBases(d.Pools) {
		held := func(_ domain.Account, balance int64) (int64, error) { return balance, nil }
		if total, ok := totalOf(base.Pool.AccountIDs, d.Accounts, rates, bals, held); ok {
			out[base.Prefix+"value"] = major(total)
		}
	}
}

// addGroupVars exposes each /accounts group as a group_<slug>_total variable: the
// group's NET subtotal in the base currency — member assets add, member
// liabilities subtract (by magnitude) — so a grouping like "Shared" or "Property"
// contributes a single signed figure a formula or widget can reference by name.
// Archived members and unknown IDs are skipped.
func addGroupVars(out map[string]float64, d Data, major func(int64) float64, rates currency.Rates, bals map[string]money.Money) {
	for _, base := range GroupVarBases(d.Groups) {
		if total, ok := totalOf(base.Group.AccountIDs, d.Accounts, rates, bals, netOf); ok {
			out[base.Prefix+"total"] = major(total)
		}
	}
}

// netOf is what an account adds to what somebody owns. A debt can be stored as a positive amount owed.
func netOf(a domain.Account, balance int64) (int64, error) {
	if a.Class != domain.ClassLiability {
		return balance, nil
	}
	opposite, err := money.Neg(balance)
	if a.InflowSign() < 0 {
		balance = opposite
	}
	return balance, err
}

// totalOf adds up some accounts in the base currency, each as worth says. Archived and unknown ones are left
// out. ok is false when a balance or an exchange rate is missing.
func totalOf(ids []string, accounts []domain.Account, rates currency.Rates, bals map[string]money.Money, worth func(domain.Account, int64) (int64, error)) (total int64, ok bool) {
	for _, id := range ids {
		at := slices.IndexFunc(accounts, func(a domain.Account) bool { return a.ID == id })
		if at < 0 || accounts[at].Archived {
			continue
		}
		balance, known := bals[id]
		if !known {
			return 0, false
		}
		amount, err := checkedToBase(balance.Amount, balance.Currency, rates)
		if err == nil {
			amount, err = worth(accounts[at], amount)
		}
		if err == nil {
			total, err = money.Add(total, amount)
		}
		if err != nil {
			return 0, false
		}
	}
	return total, true
}
