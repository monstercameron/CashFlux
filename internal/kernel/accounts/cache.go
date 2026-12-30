// SPDX-License-Identifier: MIT

package accounts

import (
	"maps"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/goalplan"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/dues"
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
	kernel.Categories.Table(),
	kernel.Goals.Table(),
	kernel.Earmarks.Table(),
	kernel.Recurring.Table(),
	kernel.Cancellations.Table(),
	kernel.TxnLinks.Table(),
	kernel.PayeeAliases.Table(),
	kernel.AccountGroups.Table(),
	kernel.Institutions.Table(),
	kernel.Members.Table(),
	kernel.SweepRules.Table(),
	kernel.Workflows.Table(), // what they move by themselves
	kernel.WorkflowRuns.Table(),
	kernel.History.Table(),
}

// readPageBooks is readBooks for the pages that need no single transaction: everything that is worked
// out from them is kept, for all the ways to look at the accounts and for each account that is opened, and they are not.
func readPageBooks(r kernel.Reader, now, today time.Time) (*books, error) {
	b, err := kernel.Cached(r, pageBaseCacheName, dateutil.DayZoneKey(now), pageBaseDeps, clonePageBase, func() (books, error) {
		return buildPageBase(r, now, today)
	})
	if err != nil {
		return nil, err
	}
	b.r, b.now, b.today = r, now, today
	return &b, nil
}

// readOutlooks is where the balances of all accounts in use go. The page does not show it and opens without: it looks three
// times as far ahead. The first account that is opened works it out, for the others too.
func readOutlooks(r kernel.Reader, now, today time.Time) (map[string]outlook, error) {
	return kernel.Cached(r, "accounts.outlooks", dateutil.DayZoneKey(now), pageBaseDeps, maps.Clone, func() (map[string]outlook, error) {
		b := books{r: r, now: now, today: today}
		var err error
		if b.holdings, err = readHoldings(r, today); err != nil {
			return nil, err
		}
		if err := kernel.Turn(r); err != nil {
			return nil, err
		}
		if b.dues, err = b.readDues(r, now); err != nil {
			return nil, err
		}
		out := map[string]outlook{}
		for _, account := range b.accountList {
			if err := kernel.Turn(r); err != nil {
				return nil, err
			}
			out[account.ID] = b.outlookOf(account)
		}
		return out, nil
	})
}

func buildPageBase(r kernel.Reader, now, today time.Time) (books, error) {
	b, err := readBooks(r, now, today)
	if err != nil {
		return books{}, err
	}
	rooms := map[string]goalplan.Room{}
	for _, account := range b.inUse {
		if room, ok := b.room(account); ok {
			rooms[account.ID] = room
		}
	}
	aside := map[string][]Aside{}
	for _, account := range b.accountList {
		aside[account.ID] = b.asideIn(account)
	}
	short := map[string]Concern{}
	for _, account := range b.inUse {
		if balance, ok := b.stated(account); ok && transfer.CanSend(account) && !balance.IsNegative() {
			if err := kernel.Turn(r); err != nil {
				return books{}, err
			}
			if c, ok, err := b.runsShort(account); err != nil {
				return books{}, err
			} else if ok {
				short[account.ID] = c
			}
		}
	}
	if err := kernel.Turn(r); err != nil {
		return books{}, err
	}
	bills, err := b.billsByDebt()
	if err != nil {
		return books{}, err
	}
	if err := kernel.Turn(r); err != nil {
		return books{}, err
	}
	b.cachedPasts, b.cachedShort, b.cachedRooms, b.cachedBills = b.pasts(b.accountList), short, rooms, bills
	b.cachedAside = aside
	b.r, b.dues = nil, dues.Book{}
	b.accountList, b.transactions, b.goals, b.earmarks = nil, nil, nil, nil
	return *b, nil
}

func clonePageBase(in books) books {
	out := in
	out.accounts = maps.Clone(in.accounts)
	out.inUse = slices.Clone(in.inUse)
	out.away = slices.Clone(in.away)
	out.rates.Rates = maps.Clone(in.rates.Rates)
	out.stored = maps.Clone(in.stored)
	out.groups = slices.Clone(in.groups)
	out.members = slices.Clone(in.members)
	out.cachedPasts = maps.Clone(in.cachedPasts)
	for id, past := range out.cachedPasts {
		out.cachedPasts[id] = slices.Clone(past)
	}
	out.cachedBills = maps.Clone(in.cachedBills)
	for id, bills := range out.cachedBills {
		out.cachedBills[id] = debtBills{slices.Clone(bills.open), bills.err}
	}
	out.strays = maps.Clone(in.strays)
	out.cachedShort = maps.Clone(in.cachedShort)
	out.cachedRooms = maps.Clone(in.cachedRooms)
	out.cachedAside = maps.Clone(in.cachedAside) // Details copies the lists
	out.sweeps.Suggestions = slices.Clone(in.sweeps.Suggestions)
	out.sweeps.Overdrawn = slices.Clone(in.sweeps.Overdrawn)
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
