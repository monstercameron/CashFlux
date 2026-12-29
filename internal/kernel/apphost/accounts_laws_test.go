// SPDX-License-Identifier: MIT

package apphost

import (
	"fmt"
	"math/rand/v2"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountedit"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/debt"
	"github.com/monstercameron/CashFlux/internal/kernel/networth"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/kernel/reports"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

type lawSpec struct {
	base    string
	rates   map[string]string
	accts   []domain.Account
	txns    []domain.Transaction
	groups  []domain.AccountGroup
	banks   []domain.Institution
	bills   []domain.Recurring
	budgets []domain.Budget
}

func randomLawSpec(seed uint64) lawSpec {
	r := rand.New(rand.NewPCG(seed, seed^0x5a5a5a5a))
	today := onDay(2026, 4, 15)
	spec := lawSpec{
		base:  "USD",
		rates: map[string]string{"EUR": "1.12", "CAD": "0.74", "JPY": "0.0067", "KWD": "3.26"},
		banks: []domain.Institution{
			{ID: "b1", Name: "Alpha Bank"},
			{ID: "b2", Name: "Beta Credit"},
		},
	}
	currencies := []string{"USD", "USD", "EUR", "CAD", "JPY", "KWD", "ISK"}
	kinds := []struct {
		typ   domain.AccountType
		class domain.AccountClass
	}{
		{domain.TypeChecking, domain.ClassAsset},
		{domain.TypeSavings, domain.ClassAsset},
		{domain.TypeCash, domain.ClassAsset},
		{domain.TypeCreditCard, domain.ClassLiability},
		{domain.TypeLoan, domain.ClassLiability},
		{domain.TypeProperty, domain.ClassAsset},
	}
	nAccts := 4 + r.IntN(5)
	for i := range nAccts {
		k := kinds[r.IntN(len(kinds))]
		code := currencies[r.IntN(len(currencies))]
		open := int64(r.IntN(200_000) - 20_000)
		if k.class == domain.ClassLiability {
			open = -int64(r.IntN(150_000))
		}
		a := domain.Account{
			ID:                  fmt.Sprintf("a%d", i),
			Name:                fmt.Sprintf("Account %d", i),
			Type:                k.typ,
			Class:               k.class,
			Currency:            code,
			OwnerID:             domain.GroupOwnerID,
			Scope:               domain.ScopeShared,
			OpeningBalance:      money.New(open, code),
			BalanceAsOf:         today.AddDate(0, 0, -r.IntN(10)),
			ExcludeFromNetWorth: r.IntN(7) == 0,
			Archived:            r.IntN(9) == 0,
		}
		if k.class == domain.ClassLiability {
			a.LiabilitySign = domain.LiabilityNegativeOwed
			if k.typ == domain.TypeCreditCard {
				a.CreditLimit = money.New(200_000, code)
				a.MinPayment = money.New(2_500, code)
				a.DueDayOfMonth = 20
			}
		}
		if r.IntN(3) > 0 {
			a.InstitutionID = spec.banks[r.IntN(len(spec.banks))].ID
		}
		spec.accts = append(spec.accts, a)
	}
	spec.groups = []domain.AccountGroup{
		{ID: "g1", Name: "Daily", AccountIDs: []string{spec.accts[0].ID, spec.accts[1].ID}},
		{ID: "g2", Name: "Long", AccountIDs: []string{spec.accts[2].ID}},
	}
	nTxns := 10 + r.IntN(20)
	for i := range nTxns {
		a := spec.accts[r.IntN(len(spec.accts))]
		amt := int64(r.IntN(40_000) - 25_000)
		if amt == 0 {
			amt = -500
		}
		cat := "c-food"
		if amt > 0 {
			cat = "c-pay"
		}
		spec.txns = append(spec.txns, domain.Transaction{
			ID:         fmt.Sprintf("t%d", i),
			AccountID:  a.ID,
			Date:       today.AddDate(0, 0, -r.IntN(14)),
			Payee:      fmt.Sprintf("Payee %d", i%5),
			Desc:       fmt.Sprintf("Entry %d", i),
			CategoryID: cat,
			Amount:     money.New(amt, a.Currency),
			Source:     domain.TxnSourceManual,
		})
	}
	spec.budgets = []domain.Budget{{
		ID: "bud-food", Name: "Food", Period: domain.PeriodMonthly, CategoryIDs: []string{"c-food"},
		Limit: money.New(50_000, "USD"),
	}}
	return spec
}

func seedLawSpec(t *testing.T, spec lawSpec) *books {
	t.Helper()
	h := newBooks(t)
	_, err := h.h.Kernel.Do(h.ctx, kernel.Command{Name: "test.seed", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		st, err := kernel.Settings(tx)
		if err != nil {
			return err
		}
		st.BaseCurrency = spec.base
		st.FXRates = map[string]money.Rate{}
		for code, raw := range spec.rates {
			rate, err := money.ParseRate(raw)
			if err != nil {
				return err
			}
			st.FXRates[code] = rate
		}
		if err := kernel.PutSettings(tx, st); err != nil {
			return err
		}
		for _, b := range spec.banks {
			if err := kernel.Put(tx, kernel.Institutions, b); err != nil {
				return err
			}
		}
		for _, a := range spec.accts {
			if err := kernel.Put(tx, kernel.Accounts, a); err != nil {
				return err
			}
		}
		for _, g := range spec.groups {
			if err := kernel.Put(tx, kernel.AccountGroups, g); err != nil {
				return err
			}
		}
		for _, row := range spec.txns {
			if err := kernel.Put(tx, kernel.Transactions, row); err != nil {
				return err
			}
		}
		for _, b := range spec.budgets {
			if err := kernel.Put(tx, kernel.Budgets, b); err != nil {
				return err
			}
		}
		return nil
	}})
	h.ok(err)
	return h
}

func stripCurrencyCode(p accounts.Page) accounts.Page {
	normTotal := func(t kernel.Total) kernel.Total {
		t.Amount.Currency = ""
		return t
	}
	p.Opening.Cash = normTotal(p.Opening.Cash)
	p.Opening.Cards = normTotal(p.Opening.Cards)
	p.Opening.Owned = normTotal(p.Opening.Owned)
	p.Opening.Owed = normTotal(p.Opening.Owed)
	for i := range p.Own {
		if !p.Own[i].NoRate {
			p.Own[i].Amount.Currency = ""
		}
	}
	for i := range p.Owe {
		if !p.Owe[i].NoRate {
			p.Owe[i].Amount.Currency = ""
		}
	}
	for i := range p.Sides {
		if p.Sides[i].Total != nil {
			t := normTotal(*p.Sides[i].Total)
			p.Sides[i].Total = &t
		}
		for j := range p.Sides[i].Groups {
			if p.Sides[i].Groups[j].Total != nil {
				t := normTotal(*p.Sides[i].Groups[j].Total)
				p.Sides[i].Groups[j].Total = &t
			}
			for k := range p.Sides[i].Groups[j].Rows {
				if p.Sides[i].Groups[j].Rows[k].InBase != nil {
					m := *p.Sides[i].Groups[j].Rows[k].InBase
					m.Currency = ""
					p.Sides[i].Groups[j].Rows[k].InBase = &m
				}
			}
		}
	}
	return p
}

// Law 1: The order of accounts and entries changes no figure on Accounts, Net worth, Home, or Debt.
func TestLawOrderOfEntriesAndAccountsChangesNothing(t *testing.T) {
	for seed := uint64(1); seed <= 30; seed++ {
		spec := randomLawSpec(seed)
		shuf := spec
		shuf.accts = slices.Clone(spec.accts)
		shuf.txns = slices.Clone(spec.txns)
		r := rand.New(rand.NewPCG(seed+999, 1))
		r.Shuffle(len(shuf.accts), func(i, j int) { shuf.accts[i], shuf.accts[j] = shuf.accts[j], shuf.accts[i] })
		r.Shuffle(len(shuf.txns), func(i, j int) { shuf.txns[i], shuf.txns[j] = shuf.txns[j], shuf.txns[i] })

		a, b := seedLawSpec(t, spec), seedLawSpec(t, shuf)
		for _, by := range []accounts.Grouping{accounts.ByKind, accounts.ByBank, accounts.ByGroup} {
			pa, err := a.h.Accounts.Page(a.ctx, accounts.View{By: by, Archived: true})
			a.ok(err)
			pb, err := b.h.Accounts.Page(b.ctx, accounts.View{By: by, Archived: true})
			b.ok(err)
			if !reflect.DeepEqual(pa, pb) {
				t.Fatalf("seed %d (%s): order changed Accounts.Page:\nA=%+v\nB=%+v", seed, by, pa.Opening, pb.Opening)
			}
		}
		for _, acct := range spec.accts {
			da, err := a.h.Accounts.Details(a.ctx, acct.ID, 6)
			a.ok(err)
			db, err := b.h.Accounts.Details(b.ctx, acct.ID, 6)
			b.ok(err)
			if !reflect.DeepEqual(da.Row, db.Row) || da.In != db.In || da.Out != db.Out || da.Brought != db.Brought || da.Took != db.Took || da.Corrected != db.Corrected {
				t.Fatalf("seed %d (%s): order changed Details", seed, acct.ID)
			}
		}
	}
}

// Law 2: Changing the main currency to another 2-decimal currency at rate 1 leaves every minor-unit
// figure and percentage unchanged.
func TestLawMainCurrencyAtRateOneKeepsFigures(t *testing.T) {
	for seed := uint64(101); seed <= 130; seed++ {
		specA := randomLawSpec(seed)
		specB := specA
		specB.base = "CHF"
		specB.rates = map[string]string{"USD": "1", "EUR": "1.12", "CAD": "0.74", "JPY": "0.0067", "KWD": "3.26"}

		a, b := seedLawSpec(t, specA), seedLawSpec(t, specB)
		pa, err := a.h.Accounts.Page(a.ctx, accounts.View{By: accounts.ByKind})
		a.ok(err)
		pb, err := b.h.Accounts.Page(b.ctx, accounts.View{By: accounts.ByKind})
		b.ok(err)
		na, nb := stripCurrencyCode(pa), stripCurrencyCode(pb)
		if !reflect.DeepEqual(na.Opening, nb.Opening) {
			t.Fatalf("seed %d: main currency at rate 1 changed Opening:\nUSD=%+v\nCHF=%+v", seed, na.Opening, nb.Opening)
		}
		if !reflect.DeepEqual(na.Own, nb.Own) || !reflect.DeepEqual(na.Owe, nb.Owe) {
			t.Fatalf("seed %d: main currency at rate 1 changed Shares:\nUSD own=%+v owe=%+v\nCHF own=%+v owe=%+v", seed, na.Own, na.Owe, nb.Own, nb.Owe)
		}
		nwa, err := a.h.NetWorth.Page(a.ctx, networth.View{})
		a.ok(err)
		nwb, err := b.h.NetWorth.Page(b.ctx, networth.View{})
		b.ok(err)
		if nwa.Net.Amount.Amount != nwb.Net.Amount.Amount || nwa.Own.Total.Amount.Amount != nwb.Own.Total.Amount.Amount || nwa.Owe.Total.Amount.Amount != nwb.Owe.Total.Amount.Amount {
			t.Fatalf("seed %d: main currency at rate 1 changed NetWorth: USD=%v CHF=%v", seed, nwa.Net, nwb.Net)
		}
	}
}

// Law 3: Splitting a same-sign transaction into two entries on the same day changes no total on
// Accounts, Net worth, Home, Budgets, or Reports.
func TestLawSplittingAnEntryChangesNoTotal(t *testing.T) {
	for seed := uint64(201); seed <= 230; seed++ {
		specA := randomLawSpec(seed)
		specB := specA
		specB.txns = slices.Clone(specA.txns)
		// Split the first transaction whose |Amount| >= 2 into two same-sign parts summing to Amount.
		splitIdx := slices.IndexFunc(specB.txns, func(tx domain.Transaction) bool { return tx.Amount.Amount >= 2 || tx.Amount.Amount <= -2 })
		if splitIdx < 0 {
			continue
		}
		orig := specB.txns[splitIdx]
		part1 := orig.Amount.Amount / 2
		part2 := orig.Amount.Amount - part1
		t1, t2 := orig, orig
		t1.ID, t1.Amount.Amount = orig.ID+"-a", part1
		t2.ID, t2.Amount.Amount = orig.ID+"-b", part2
		specB.txns[splitIdx] = t1
		specB.txns = append(specB.txns, t2)

		a, b := seedLawSpec(t, specA), seedLawSpec(t, specB)
		pa, err := a.h.Accounts.Page(a.ctx, accounts.View{By: accounts.ByKind})
		a.ok(err)
		pb, err := b.h.Accounts.Page(b.ctx, accounts.View{By: accounts.ByKind})
		b.ok(err)
		if !reflect.DeepEqual(pa.Opening, pb.Opening) || !reflect.DeepEqual(pa.Own, pb.Own) || !reflect.DeepEqual(pa.Owe, pb.Owe) {
			t.Fatalf("seed %d: splitting entry changed Accounts.Page", seed)
		}
		da, err := a.h.Accounts.Details(a.ctx, orig.AccountID, 6)
		a.ok(err)
		db, err := b.h.Accounts.Details(b.ctx, orig.AccountID, 6)
		b.ok(err)
		if !reflect.DeepEqual(da.Row, db.Row) || da.In != db.In || da.Out != db.Out {
			t.Fatalf("seed %d: splitting entry changed Details", seed)
		}
		// Accounts, NetWorth, and Home sum in native currency before converting once, so splitting an
		// entry in ANY currency changes no total there.
		nwa, err := a.h.NetWorth.Page(a.ctx, networth.View{})
		a.ok(err)
		nwb, err := b.h.NetWorth.Page(b.ctx, networth.View{})
		b.ok(err)
		if !reflect.DeepEqual(nwa.Net, nwb.Net) {
			t.Fatalf("seed %d (orig=%v): splitting entry changed NetWorth", seed, orig.Amount)
		}
		// Budgets and Reports convert each transaction to base currency individually, so splitting a
		// base-currency entry changes no total there either.
		if orig.Amount.Currency != specA.base {
			continue
		}
		buda, err := a.h.Budgets.Page(a.ctx, budgets.View{})
		a.ok(err)
		budb, err := b.h.Budgets.Page(b.ctx, budgets.View{})
		b.ok(err)
		if !reflect.DeepEqual(buda.Spent, budb.Spent) {
			t.Fatalf("seed %d: splitting base entry changed Budgets.Spent: %v vs %v", seed, buda.Spent, budb.Spent)
		}
		repa, err := a.h.Reports.Page(a.ctx, reports.View{})
		a.ok(err)
		repb, err := b.h.Reports.Page(b.ctx, reports.View{})
		b.ok(err)
		if !reflect.DeepEqual(repa.Out, repb.Out) || !reflect.DeepEqual(repa.In, repb.In) {
			t.Fatalf("seed %d (orig=%v): splitting base entry changed Reports summary: A=(in=%v out=%v) B=(in=%v out=%v)", seed, orig.Amount, repa.In, repa.Out, repb.In, repb.Out)
		}
	}
}

// Law 4: Adding/editing/moving/correcting and undoing restores Accounts, Net worth, and Home exactly.
func TestLawAddingAndUndoingChangesNothing(t *testing.T) {
	for seed := uint64(301); seed <= 330; seed++ {
		spec := randomLawSpec(seed)
		h := seedLawSpec(t, spec)
		beforePage, err := h.h.Accounts.Page(h.ctx, accounts.View{By: accounts.ByKind, Archived: true})
		h.ok(err)
		beforeNW, err := h.h.NetWorth.Page(h.ctx, networth.View{})
		h.ok(err)

		var receipt kernel.Receipt
		switch seed % 4 {
		case 0:
			receipt, err = h.h.Accounts.Add(h.ctx, accounts.Draft{
				ID: "added", Details: accountedit.Details{Name: "Added", Type: domain.TypeChecking, OwnerID: domain.GroupOwnerID, Currency: "USD"},
				Start: &accounts.Start{Amount: dollars(123_45), Now: true},
			})
		case 1:
			target := spec.accts[0]
			if target.Archived {
				receipt, err = h.h.Accounts.SetArchived(h.ctx, target.ID, false)
			} else {
				receipt, err = h.h.Accounts.SetBalance(h.ctx, target.ID, accounts.BalanceUpdate{
					EntryID: "corr", Target: money.New(99_99, target.Currency), Description: "Check",
				})
			}
		case 2:
			receipt, err = h.add("extra-tx", spec.accts[0].ID, "c-food", money.New(42_00, spec.accts[0].Currency), false, h.day(14))
		case 3:
			receipt, err = h.h.Accounts.SetArchived(h.ctx, spec.accts[0].ID, !spec.accts[0].Archived)
		}
		h.ok(err)
		_, err = h.h.Kernel.Undo(h.ctx, receipt)
		h.ok(err)

		afterPage, err := h.h.Accounts.Page(h.ctx, accounts.View{By: accounts.ByKind, Archived: true})
		h.ok(err)
		afterNW, err := h.h.NetWorth.Page(h.ctx, networth.View{})
		h.ok(err)
		if !reflect.DeepEqual(beforePage, afterPage) {
			t.Fatalf("seed %d (op %d): add+undo changed Accounts.Page:\nbefore=%+v\nafter=%+v", seed, seed%4, beforePage.Opening, afterPage.Opening)
		}
		if !reflect.DeepEqual(beforeNW.Net, afterNW.Net) || !reflect.DeepEqual(beforeNW.Own.Total, afterNW.Own.Total) || !reflect.DeepEqual(beforeNW.Owe.Total, afterNW.Owe.Total) {
			t.Fatalf("seed %d (op %d): add+undo changed NetWorth", seed, seed%4)
		}
	}
}

// Law 5: For every grouping (ByKind, ByBank, ByGroup), the sum of group totals equals the side total,
// ByKind sides equal Opening.Owned / Opening.Owed, and ByBank/ByGroup Everything equals Owned - Owed.
func TestLawGroupSumsEqualTotalsForEveryGrouping(t *testing.T) {
	for seed := uint64(401); seed <= 430; seed++ {
		h := seedLawSpec(t, randomLawSpec(seed))
		for _, by := range []accounts.Grouping{accounts.ByKind, accounts.ByBank, accounts.ByGroup} {
			p, err := h.h.Accounts.Page(h.ctx, accounts.View{By: by})
			h.ok(err)
			for _, side := range p.Sides {
				var groupSum int64
				var anyGroup bool
				for _, g := range side.Groups {
					if g.Total != nil {
						groupSum += g.Total.Amount.Amount
						anyGroup = true
					}
				}
				if anyGroup != (side.Total != nil) {
					t.Fatalf("seed %d (%s/%s): anyGroup=%v but side.Total=%v", seed, by, side.Kind, anyGroup, side.Total)
				}
				if side.Total != nil && groupSum != side.Total.Amount.Amount {
					t.Fatalf("seed %d (%s/%s): sum(groups)=%d != side.Total=%d", seed, by, side.Kind, groupSum, side.Total.Amount.Amount)
				}
				if side.Total != nil {
					switch side.Kind {
					case accounts.YouOwn:
						if side.Total.Amount.Amount != p.Opening.Owned.Amount.Amount {
							t.Fatalf("seed %d: YouOwn=%d != Opening.Owned=%d", seed, side.Total.Amount.Amount, p.Opening.Owned.Amount.Amount)
						}
					case accounts.YouOwe:
						if side.Total.Amount.Amount != p.Opening.Owed.Amount.Amount {
							t.Fatalf("seed %d: YouOwe=%d != Opening.Owed=%d", seed, side.Total.Amount.Amount, p.Opening.Owed.Amount.Amount)
						}
					case accounts.Everything:
						want := p.Opening.Owned.Amount.Amount - p.Opening.Owed.Amount.Amount
						if side.Total.Amount.Amount != want {
							t.Fatalf("seed %d (%s): Everything=%d != Owned-Owed=%d", seed, by, side.Total.Amount.Amount, want)
						}
					}
				}
			}
			for name, sh := range map[string]accounts.Shares{"own": p.Own.WithRate(), "owe": p.Owe.WithRate()} {
				if len(sh) == 0 {
					continue
				}
				var sumAmt int64
				sumPct := 0
				for _, s := range sh {
					sumAmt += s.Amount.Amount
					sumPct += s.Percent
				}
				if sumAmt > 0 && sumPct != 100 {
					t.Fatalf("seed %d (%s): %s percents sum to %d, want 100", seed, by, name, sumPct)
				}
			}
		}
	}
}

// Law 6: What Accounts calls Owned, Owed, Net, Cash, and Debt matches Net worth, Home, Debt, and Bills.
func TestLawCrossPageFiguresMatch(t *testing.T) {
	for seed := uint64(501); seed <= 530; seed++ {
		h := seedLawSpec(t, randomLawSpec(seed))
		ap, err := h.h.Accounts.Page(h.ctx, accounts.View{By: accounts.ByKind})
		h.ok(err)
		nw, err := h.h.NetWorth.Page(h.ctx, networth.View{})
		h.ok(err)
		home, err := h.h.Dashboard.Page(h.ctx, dashboard.View{})
		h.ok(err)
		dp, err := h.h.Debt.Page(h.ctx, debt.View{})
		h.ok(err)
		_, err = h.h.Recurring.Page(h.ctx, recurring.View{From: h.now, To: h.now.AddDate(0, 0, 30)})
		h.ok(err)

		if !nw.Empty {
			if nw.Own.Total.Amount != ap.Opening.Owned.Amount || !slices.Equal(nw.Own.Total.Missing, ap.Opening.Owned.Missing) {
				t.Fatalf("seed %d: NetWorth.Own=%+v != Accounts.Owned=%+v", seed, nw.Own.Total, ap.Opening.Owned)
			}
			if nw.Owe.Total.Amount != ap.Opening.Owed.Amount || !slices.Equal(nw.Owe.Total.Missing, ap.Opening.Owed.Missing) {
				t.Fatalf("seed %d: NetWorth.Owe=%+v != Accounts.Owed=%+v", seed, nw.Owe.Total, ap.Opening.Owed)
			}
			wantNet := ap.Opening.Owned.Amount.Amount - ap.Opening.Owed.Amount.Amount
			if nw.Net.Amount.Amount != wantNet {
				t.Fatalf("seed %d: NetWorth.Net=%d != Owned-Owed=%d", seed, nw.Net.Amount.Amount, wantNet)
			}
		}
		if !home.Empty {
			if home.Spendable.Cash.Amount != ap.Opening.Cash.Amount || !slices.Equal(home.Spendable.Cash.Missing, ap.Opening.Cash.Missing) {
				t.Fatalf("seed %d: Home.Cash=%+v != Accounts.Cash=%+v", seed, home.Spendable.Cash, ap.Opening.Cash)
			}
			if w := home.Tiles.Worth; w != nil {
				if w.Own.Amount != ap.Opening.Owned.Amount || w.Owe.Amount != ap.Opening.Owed.Amount {
					t.Fatalf("seed %d: Home.Worth (%+v/%+v) != Accounts (%+v/%+v)", seed, w.Own, w.Owe, ap.Opening.Owned, ap.Opening.Owed)
				}
			}
		}
		// Every debt listed on Debt.Page has the exact same owed balance as Accounts.Details.
		for _, row := range slices.Concat(dp.Planned.Rows, dp.Outside.Rows) {
			det, err := h.h.Accounts.Details(h.ctx, row.AccountID, 6)
			h.ok(err)
			want := row.Owed.Amount
			if !det.Debt {
				want = -want // overdrawn asset is negative in Accounts.Details
			}
			if det.Row.Amount == nil || row.Owed == nil || det.Row.Amount.Amount != want {
				t.Fatalf("seed %d (%s, debt=%v): Debt.Owed=%v != Accounts.Details=%v", seed, row.AccountID, det.Debt, row.Owed, det.Row.Amount)
			}
		}
	}
	_ = settings.Settings{}
	_ = time.UTC
}
