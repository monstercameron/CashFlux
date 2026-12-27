// SPDX-License-Identifier: MIT

package accounts

import (
	"cmp"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/freshness"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/transfer"
)

const pageBaseCacheName = "accounts.pageBase"

// pageBaseDeps lists every storage table read by buildPageBase (including lazy History reads in
// dues.ReadFromDebts -> TakenBack).
var pageBaseDeps = []string{
	kernel.SettingsTable,
	kernel.SettingValues.Table(),
	kernel.Values.Table(),
	kernel.Accounts.Table(),
	kernel.Transactions.Table(),
	kernel.Goals.Table(),
	kernel.Earmarks.Table(),
	kernel.Recurring.Table(),
	kernel.Cancellations.Table(),
	kernel.TxnLinks.Table(),
	kernel.AccountGroups.Table(),
	kernel.Institutions.Table(),
	kernel.Members.Table(),
	kernel.SweepRules.Table(),
	kernel.History.Table(),
}

// pageBase holds the transaction-derived summaries shared across Accounts.Page (including view
// switches, grouping, member filters, archived toggles, and search) and Accounts.Checks without
// retaining the raw transactions slice in memory.
type pageBase struct {
	accounts map[string]domain.Account
	inUse    []domain.Account
	away     []domain.Account
	rates    currency.Rates
	windows  freshness.Windows
	stored   map[string]money.Money
	known    map[string]holding
	groups   []domain.AccountGroup
	banks    map[string]domain.Institution
	members  []domain.Member
	pasts    map[string][]DayBalance
	short    map[string]Concern
	sweeps   Sweeps
}

func readPageBooks(r kernel.Reader, now, today time.Time) (*books, error) {
	base, err := kernel.Cached(r, pageBaseCacheName, dateutil.DayZoneKey(now), pageBaseDeps, clonePageBase, func() (pageBase, error) {
		return buildPageBase(r, now, today)
	})
	if err != nil {
		return nil, err
	}
	return &books{
		holdings: holdings{
			accounts:  base.accounts,
			rates:     base.rates,
			through:   dateutil.CalendarDayUTC(today),
			stored:    base.stored,
			known:     base.known,
			knownOnly: true,
		},
		r:           r,
		now:         now,
		today:       today,
		inUse:       base.inUse,
		away:        base.away,
		groups:      base.groups,
		banks:       base.banks,
		members:     base.members,
		windows:     base.windows,
		sweeps:      base.sweeps,
		cachedPasts: base.pasts,
		cachedShort: base.short,
	}, nil
}

func buildPageBase(r kernel.Reader, now, today time.Time) (pageBase, error) {
	b := &books{r: r, now: now, today: today}
	settings, err := kernel.Settings(r)
	if err != nil {
		return pageBase{}, err
	}
	b.windows = kernelread.FreshnessWindows(settings)
	all, err := loadHoldings(r, today, &b.holdings)
	if err != nil {
		return pageBase{}, err
	}
	slices.SortFunc(all, func(x, y domain.Account) int {
		return cmp.Or(cmp.Compare(strings.ToLower(x.Name), strings.ToLower(y.Name)), cmp.Compare(x.ID, y.ID))
	})
	b.stored, _ = ledger.BalancesThrough(all, b.transactions, b.today)
	for _, account := range all {
		if account.Archived {
			b.away = append(b.away, account)
		} else {
			b.inUse = append(b.inUse, account)
		}
	}
	var banks []domain.Institution
	for _, read := range []func() error{
		func() error { return load(r, kernel.AccountGroups, &b.groups) },
		func() error { return load(r, kernel.Institutions, &banks) },
		func() error { return load(r, kernel.Members, &b.members) },
	} {
		if err := read(); err != nil {
			return pageBase{}, err
		}
	}
	slices.SortFunc(b.groups, func(x, y domain.AccountGroup) int {
		return cmp.Or(cmp.Compare(x.Order, y.Order), cmp.Compare(x.Name, y.Name), cmp.Compare(x.ID, y.ID))
	})
	b.banks = domain.InstitutionByID(banks)
	if b.dues, err = readDuesWithAccounts(r, now, all, b.transactions); err != nil {
		return pageBase{}, err
	}
	rules, err := kernel.List(r, kernel.SweepRules)
	if err != nil {
		return pageBase{}, err
	}
	b.sweeps = suggest(rules, b.holdings, b.today)

	// Precompute reserved holdings, sparklines, and short-term cash shortages so the cached base
	// drops the raw transactions and dues slices.
	for _, account := range b.inUse {
		_, _ = b.of(account)
	}
	pasts := b.pasts(all)
	short := map[string]Concern{}
	for _, account := range b.inUse {
		if balance, ok := b.stated(account); ok && transfer.CanSend(account) && !balance.IsNegative() {
			if c, ok, err := b.runsShort(account); err != nil {
				return pageBase{}, err
			} else if ok {
				short[account.ID] = c
			}
		}
	}
	return pageBase{
		accounts: b.accounts,
		inUse:    b.inUse,
		away:     b.away,
		rates:    b.rates,
		windows:  b.windows,
		stored:   b.stored,
		known:    b.known,
		groups:   b.groups,
		banks:    b.banks,
		members:  b.members,
		pasts:    pasts,
		short:    short,
		sweeps:   b.sweeps,
	}, nil
}

func clonePageBase(in pageBase) pageBase {
	out := in
	out.accounts = maps.Clone(in.accounts)
	out.inUse = slices.Clone(in.inUse)
	out.away = slices.Clone(in.away)
	out.rates.Rates = maps.Clone(in.rates.Rates)
	out.stored = maps.Clone(in.stored)
	out.known = maps.Clone(in.known)
	out.groups = slices.Clone(in.groups)
	out.banks = maps.Clone(in.banks)
	out.members = slices.Clone(in.members)
	if in.pasts != nil {
		out.pasts = make(map[string][]DayBalance, len(in.pasts))
		for k, v := range in.pasts {
			out.pasts[k] = slices.Clone(v)
		}
	}
	out.short = maps.Clone(in.short)
	out.sweeps.Suggestions = slices.Clone(in.sweeps.Suggestions)
	out.sweeps.Rules = slices.Clone(in.sweeps.Rules)
	for i := range out.sweeps.Rules {
		if p := out.sweeps.Rules[i].Problem; p != nil {
			cp := *p
			cp.Args = slices.Clone(p.Args)
			out.sweeps.Rules[i].Problem = &cp
		}
	}
	return out
}
