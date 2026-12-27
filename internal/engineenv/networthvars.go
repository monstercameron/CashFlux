// SPDX-License-Identifier: MIT

package engineenv

// This file exposes the net-worth page's derived figures as engine variables:
// the monthly change, the asset-class composition (cash / invested / property /
// other), and the liquid share — as networth_* variables usable in any formula
// or dashboard widget. Everything is computed from the fundamental Data fields
// already fed to Vars (accounts, transactions, rates, Now) via the same ledger
// calls the /networth surface renders, so a networth_* figure always matches
// the page. (net_worth itself stays the assets−liabilities molecule.)

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/accountkind"
	"github.com/monstercameron/CashFlux/internal/balancesheet"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/nwchange"
)

// NetWorthVarNames are the fixed net-worth variables addNetWorthVars exposes,
// in a stable order. Money figures are major units of the base currency.
var NetWorthVarNames = []string{
	"networth_change",       // net-worth change this month so far (now vs the month start)
	"networth_change_pct",   // that change as a percent of the month-start figure
	"networth_cash",         // Σ money owned in cash-type accounts (checking/debit/savings/cash)
	"networth_invested",     // Σ money owned in investment/retirement/crypto accounts
	"networth_property",     // Σ money owned in property/vehicle accounts
	"networth_other_assets", // Σ money owned in every other asset account
	"networth_liquid_pct",   // cash-type money as a percent of everything owned
}

func init() { Names = append(Names, NetWorthVarNames...) }

// netWorthKindParts names the variable of each part of what is owned, matching accountkind.Of
// so locked cash/savings never count as spendable cash.
var netWorthKindParts = map[accountkind.Kind]string{
	accountkind.Cash:     "networth_cash",
	accountkind.Invested: "networth_invested",
	accountkind.Property: "networth_property",
}

// ownedPart returns the variable an account's balance belongs to, or "" when it is money owed, and
// what the account adds to net worth. The net worth page draws the same line via accountkind.Of,
// so networth_cash excludes locked savings and the parts add up to total assets.
func ownedPart(a domain.Account, balance int64, day time.Time) (string, int64, error) {
	stated, err := money.Mul(balance, a.InflowSign())
	if err != nil {
		return "networth_other_assets", 0, err
	}
	owned, _ := balancesheet.SideOf(a, stated)
	if !owned {
		return "", 0, nil
	}
	if part, ok := netWorthKindParts[accountkind.Of(a, day)]; ok {
		return part, stated, nil
	}
	return "networth_other_assets", stated, nil
}

// addNetWorthVars derives the networth_* variables: the month-to-date change
// from a two-point NetWorthSeries, and the asset composition by summing FX-converted
// per-account balances into type buckets. A bucket is unavailable if one of its
// included balances cannot be read or converted; independent buckets remain usable.
func addNetWorthVars(out map[string]float64, d Data, major func(int64) float64, toBase func(int64, string) int64, bals map[string]money.Money) {
	// Month-to-date change, read through the app's one net-worth-change seam
	// (C341) so a formula or custom widget bound to networth_change cannot
	// disagree with the dashboard hero that inspired it.
	if c, err := nwchange.MonthToDateChange(d.Accounts, d.Transactions, d.Rates, d.Now); err == nil && c.Known {
		if delta, err := c.DeltaMinorChecked(); err == nil {
			out["networth_change"] = major(delta)
		}
		if pct, ok, err := c.PercentChangeChecked(); err == nil && ok {
			out["networth_change_pct"] = float64(pct)
		}
	}

	// Composition: publish each bucket only if every included account in that
	// bucket has a known balance and converts to base currency. A missing FX rate
	// must not make the bucket look like a real zero or a partial total.
	parts := []string{"networth_cash", "networth_invested", "networth_property", "networth_other_assets"}
	totals := make(map[string]int64, len(parts))
	unknown := map[string]bool{}
	day := dateutil.CalendarDayUTC(d.Now)
	for _, a := range d.Accounts {
		if !accountkind.Counts(a) {
			continue
		}
		balance, ok := bals[a.ID]
		part, stated, err := ownedPart(a, balance.Amount, day)
		if part == "" {
			continue
		}
		if err == nil && ok {
			stated, err = checkedToBase(stated, balance.Currency, d.Rates)
		}
		if err == nil && ok {
			totals[part], err = money.Add(totals[part], stated)
		}
		if err != nil || !ok {
			unknown[part] = true
		}
	}
	for _, name := range parts {
		if !unknown[name] {
			out[name] = major(totals[name])
		}
	}
	if len(unknown) > 0 {
		return
	}
	owned, err := money.SumMinor(totals[parts[0]], totals[parts[1]], totals[parts[2]], totals[parts[3]])
	if err == nil && owned > 0 {
		out["networth_liquid_pct"] = float64(totals["networth_cash"]) / float64(owned) * 100
	}
}
