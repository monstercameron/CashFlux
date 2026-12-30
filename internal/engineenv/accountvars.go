// SPDX-License-Identifier: MIT

package engineenv

import (
	"cmp"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountflow"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// AccountVarFields are the per-account metric suffixes exposed on the surface. Shared
// with the widget/formula catalog so the picker matches the surface.
var AccountVarFields = []string{"balance", "cleared", "earmarked", "free", "overearmarked", "in", "out"}

// AccountVarBase pairs an account with the disambiguated variable prefix its values are
// keyed under ("account_<slug>_"). Single source of truth for per-account naming —
// both the surface builder and the catalog build from it.
type AccountVarBase struct {
	Account domain.Account
	Prefix  string // e.g. "account_checking_"
}

// AccountVarBases returns one entry per named account, in stable order, with same-name
// accounts disambiguated by a numeric suffix. Accounts whose name yields no slug are
// skipped. An explicit VarName wins over the display name (stable across renames).
func AccountVarBases(accounts []domain.Account) []AccountVarBase {
	named := names{}
	out := make([]AccountVarBase, 0, len(accounts))
	for _, a := range accounts {
		slug := named.next(cmp.Or(a.VarName, a.Name))
		if slug == "" {
			continue
		}
		out = append(out, AccountVarBase{Account: a, Prefix: "account_" + slug + "_"})
	}
	return out
}

// AccountVarSlug exposes the slugging used for per-account variable names, so the UI can
// preview the handle a name/var-name will produce (must match what the surface resolves).
func AccountVarSlug(s string) string { return budgetVarSlug(s) }

// addAccountVars exposes each account as its own named variables, so a formula or widget
// can reference a specific account — e.g. account_checking_balance. Each account
// contributes, keyed by a slug of its name (or explicit VarName):
//
//   - account_<slug>_balance   the account's current balance (major units, base currency)
//   - account_<slug>_cleared   the balance counting only cleared transactions
//   - account_<slug>_earmarked how much of this account is reserved toward goals (no txn)
//   - account_<slug>_free      balance minus earmarks — what's not spoken for (≥ 0)
//
// Balances are FX-converted to the base currency (same as net worth) so accounts in
// different currencies compare on one scale. Name collisions are disambiguated with a
// numeric suffix (…_2, …_3) in stable account order.
func addAccountVars(out map[string]float64, d Data, major func(int64) float64, rates currency.Rates, bals, clearedBals map[string]money.Money) {
	// How much of each account is virtually earmarked toward goals (base minor units),
	// precomputed once so a formula can ask "how much of this account is spoken for?".
	earmarkByAcct := map[string]int64{}
	earmarkErr := map[string]error{}
	knownAccounts := make(map[string]bool, len(d.Accounts))
	for _, a := range d.Accounts {
		knownAccounts[a.ID] = true
	}
	for _, g := range d.Goals {
		for _, al := range g.Allocations {
			if al.AccountID != "" && knownAccounts[al.AccountID] {
				converted, err := checkedToBase(al.Amount.Amount, al.Amount.Currency, rates)
				if err == nil {
					earmarkByAcct[al.AccountID], err = money.Add(earmarkByAcct[al.AccountID], converted)
				}
				if err != nil {
					earmarkErr[al.AccountID] = err
				}
			}
		}
	}
	for _, base := range AccountVarBases(d.Accounts) {
		a := base.Account
		var balBase int64
		balanceKnown := false
		if bal, ok := bals[a.ID]; ok {
			if converted, err := checkedToBase(bal.Amount, bal.Currency, rates); err == nil {
				balBase = converted
				balanceKnown = true
				out[base.Prefix+"balance"] = major(converted)
			}
		}
		if cl, ok := clearedBals[a.ID]; ok {
			if converted, err := checkedToBase(cl.Amount, cl.Currency, rates); err == nil {
				out[base.Prefix+"cleared"] = major(converted)
			}
		}
		earmarkKnown := earmarkErr[a.ID] == nil
		if earmarkKnown {
			earmarked := earmarkByAcct[a.ID]
			out[base.Prefix+"earmarked"] = major(earmarked)
			if balanceKnown {
				if free, err := money.Sub(balBase, earmarked); err == nil {
					out[base.Prefix+"free"] = major(max(free, 0))
				}
				if over, err := money.Sub(earmarked, max(balBase, 0)); err == nil {
					out[base.Prefix+"overearmarked"] = major(max(over, 0)) // Money that is owed does not add to it.
				}
			}
		}
	}
}

// addAccountFlowVars exposes each account's this-period cash flow as
// account_<slug>_in / _out variables (AC9): non-transfer money in and out over the
// active period, FX-converted to the base currency. Transfers are excluded — a move
// between your own accounts is not income or spending — so these answer "which
// account is bleeding?" without a transfer masquerading as a paycheck. Slugging
// matches AccountVarBases so the flow figures share an account's variable family.
func addAccountFlowVars(out map[string]float64, d Data, major func(int64) float64, rates currency.Rates, start, end time.Time) {
	for _, base := range AccountVarBases(d.Accounts) {
		f, err := accountflow.PeriodFlowChecked(base.Account, d.Transactions, start, end)
		if err != nil {
			continue
		}
		in, err := checkedToBase(f.In.Amount, f.In.Currency, rates)
		if err != nil {
			continue
		}
		outflow, err := checkedToBase(f.Out.Amount, f.Out.Currency, rates)
		if err != nil {
			continue
		}
		out[base.Prefix+"in"] = major(in)
		out[base.Prefix+"out"] = major(outflow)
	}
}
