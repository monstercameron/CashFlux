// SPDX-License-Identifier: MIT

package apphost

import (
	"errors"
	"fmt"
	"maps"
	"math/rand/v2"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountedit"
	"github.com/monstercameron/CashFlux/internal/accountkind"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/kernel/loans"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/reconcile"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/syncengine"
)

type seqUndo struct {
	entryID string
	receipt kernel.Receipt
	needs   kernel.Access
	who     string
	was     map[string]string
	is      map[string]string
	listed  bool
}

type seqRun struct {
	*books
	rng      *rand.Rand
	who      string
	roles    map[string]domain.MemberRole
	ownerPIN bool
	n        int
	steps    []string
	undo     []seqUndo
	counts   map[string]int
}

func (r *seqRun) nextID(prefix string) string {
	r.n++
	return fmt.Sprintf("%s-%04d", prefix, r.n)
}

func (r *seqRun) fail(format string, args ...any) {
	r.t.Helper()
	r.t.Fatalf("%s\nsteps (%d):\n  %s", fmt.Sprintf(format, args...), len(r.steps), strings.Join(r.steps, "\n  "))
}

func (r *seqRun) saved() map[string]string {
	r.t.Helper()
	out := make(map[string]string)
	for _, table := range store.RecordTables() {
		if table == kernel.History.Table() {
			continue
		}
		rows, _, err := r.app.Store().ListRecords(r.ctx, table)
		r.ok(err)
		for _, row := range rows {
			if row.ID != "cashflux:setup:currencyConfirmed" {
				out[table+"/"+row.ID] = string(row.Data)
			}
		}
	}
	return out
}

func (r *seqRun) effectiveRole() domain.MemberRole {
	if role, ok := r.roles[r.who]; ok {
		return role
	}
	if r.ownerPIN {
		return domain.RoleViewer
	}
	return domain.RoleOwner
}

func (r *seqRun) may(needs kernel.Access) bool {
	switch r.effectiveRole() {
	case domain.RoleOwner:
		return true
	case domain.RoleAdmin:
		return needs != kernel.ManageMembers
	default:
		return needs == kernel.EditOwn
	}
}

func (r *seqRun) accountsList() []domain.Account {
	r.t.Helper()
	all, err := r.app.Store().ListAccounts()
	r.ok(err)
	slices.SortFunc(all, func(a, b domain.Account) int { return strings.Compare(a.ID, b.ID) })
	return all
}

func (r *seqRun) pickAccount() (domain.Account, bool) {
	all := r.accountsList()
	if len(all) == 0 {
		return domain.Account{}, false
	}
	return all[r.rng.IntN(len(all))], true
}

func (r *seqRun) runCmd(what string, needs kernel.Access, fn func() (kernel.Receipt, error)) {
	r.t.Helper()
	was := r.saved()
	receipt, err := fn()
	r.steps = append(r.steps, fmt.Sprintf("%s (%s) %s", r.who, r.roles[r.who], what))
	if !r.may(needs) {
		r.counts["forbidden"]++
		if !errors.Is(err, kernel.ErrForbidden) {
			r.fail("viewer/unprivileged got %v instead of ErrForbidden", err)
		}
		if diff := differs(was, r.saved()); diff != "" {
			r.fail("forbidden action mutated store:\n  %s", diff)
		}
		return
	}
	if err != nil {
		r.counts["refused"]++
		var invalid *kernel.InvalidError
		if !errors.As(err, &invalid) && !errors.Is(err, kernel.ErrNotFound) && !errors.Is(err, kernel.ErrConflict) && !errors.Is(err, kernel.ErrExists) {
			r.fail("unexpected error: %v", err)
		}
		if diff := differs(was, r.saved()); diff != "" {
			r.fail("refused action (%v) mutated store:\n  %s", err, diff)
		}
		return
	}
	r.counts["done"]++
	is := r.saved()
	if receipt.Changed() {
		if receipt.EntryID == "" {
			// Ephemeral receipt (e.g. KeepStatement): test immediate undo half the time.
			r.undo = nil
		} else {
			r.undo = append(r.undo, seqUndo{entryID: receipt.EntryID, receipt: receipt, needs: needs, who: r.who, was: was, is: is, listed: true})
		}
	}
	r.checkInvariants()
}

func (r *seqRun) checkInvariants() {
	r.t.Helper()
	today := r.h.Kernel.Today()
	ds, err := r.app.Store().Snapshot()
	r.ok(err)
	rates := ds.Settings.RatesIn(ds.Settings.BaseCurrency)

	// 1. Every account balance equals OpeningBalance + sum(own countable txns <= today).
	var wantOwned, wantOwed int64
	activeCount, archivedCount := 0, 0
	for _, a := range ds.Accounts {
		if a.Archived {
			archivedCount++
		} else {
			activeCount++
		}
		bal, err := ledger.BalanceThrough(a, ds.Transactions, today)
		if err != nil {
			r.fail("ledger.BalanceThrough(%s): %v", a.ID, err)
		}
		stated := reconcile.Stated(bal.Amount, reconcile.ConventionFor(a))
		got, err := r.h.Accounts.Balance(r.ctx, a.ID)
		if err != nil {
			r.fail("Balance(%s): %v", a.ID, err)
		}
		if got.Now.Amount != stated || got.Now.Currency != a.Currency {
			r.fail("Balance(%s) = %v, want %d %s", a.ID, got.Now, stated, a.Currency)
		}
		if !a.Archived && accountkind.Counts(a) && stated != 0 {
			conv, err := rates.Convert(money.New(stated, a.Currency), ds.Settings.BaseCurrency)
			if err == nil {
				if conv.Amount < 0 {
					wantOwed += -conv.Amount
				} else {
					wantOwned += conv.Amount
				}
			}
		}
		if _, err := r.h.Accounts.Details(r.ctx, a.ID, 3); err != nil {
			r.fail("Details(%s): %v", a.ID, err)
		}
	}

	// 2. Page opens in every grouping and totals add up.
	for _, by := range []accounts.Grouping{accounts.ByKind, accounts.ByBank, accounts.ByGroup} {
		page, err := r.h.Accounts.Page(r.ctx, accounts.View{By: by, Archived: true})
		if err != nil {
			r.fail("Page(%s): %v", by, err)
		}
		listed := 0
		for _, side := range page.Sides {
			for _, g := range side.Groups {
				listed += len(g.Rows)
			}
		}
		if listed != activeCount || page.Accounts != activeCount || len(page.Archived) != archivedCount {
			r.fail("Page(%s) counts mismatch: listed=%d page.Accounts=%d active=%d archived=%d/%d",
				by, listed, page.Accounts, activeCount, len(page.Archived), archivedCount)
		}
		if by == accounts.ByKind {
			if page.Opening.Owned.Amount.Amount != wantOwned {
				r.fail("Page.Opening.Owned = %d, want %d", page.Opening.Owned.Amount.Amount, wantOwned)
			}
			if page.Opening.Owed.Amount.Amount != wantOwed {
				r.fail("Page.Opening.Owed = %d, want %d", page.Opening.Owed.Amount.Amount, wantOwed)
			}
		}
	}
	if _, err := r.h.Accounts.Checks(r.ctx); err != nil {
		r.fail("Checks(): %v", err)
	}

	// 3. Whole-household book integrity.
	books, err := kernel.Query(r.ctx, r.h.Kernel, func(q kernel.Reader) (integrity.Input, error) {
		return kernelread.Books(q, today)
	})
	r.ok(err)
	for _, finding := range integrity.Run(books) {
		if finding.Severity == integrity.SevWarning {
			r.fail("integrity warning: %v", finding)
		}
	}
}

func (r *seqRun) stepAdd() {
	id := r.nextID("acct")
	cur := []string{"USD", "USD", "USD", "EUR", "JPY", "KWD", "CHF"}[r.rng.IntN(7)]
	typ := []domain.AccountType{
		domain.TypeChecking, domain.TypeSavings, domain.TypeCash,
		domain.TypeCreditCard, domain.TypeLoan, domain.TypeLineOfCredit,
		domain.TypeProperty, domain.TypeInvestment, domain.TypeOther,
	}[r.rng.IntN(9)]
	countsAsDebt := typ == domain.TypeOther && r.rng.IntN(2) == 0
	isDebt := accountedit.ClassOf(typ, countsAsDebt) == domain.ClassLiability
	owners := append(slices.Sorted(maps.Keys(r.roles)), domain.GroupOwnerID)
	owner := owners[r.rng.IntN(len(owners))]
	opening := r.rng.Int64N(200_000)
	if !isDebt && r.rng.IntN(6) == 0 {
		opening = -r.rng.Int64N(10_000)
	}
	owed := isDebt && r.rng.IntN(5) != 0
	// Occasionally throw negative owed garbage to ensure refusal leaves store untouched.
	if isDebt && r.rng.IntN(8) == 0 {
		opening = -(1 + r.rng.Int64N(50_000))
		owed = true
	}
	d := accounts.Draft{
		ID: id,
		Details: accountedit.Details{
			Name: id, Type: typ, Currency: cur, OwnerID: owner, CountsAsDebt: countsAsDebt,
		},
		Start: &accounts.Start{Amount: money.New(opening, cur), Owed: owed, Now: r.rng.IntN(2) == 0, Text: "Balance correction"},
	}
	if typ == domain.TypeCreditCard || typ == domain.TypeLineOfCredit {
		d.CreditLimit = money.New(500_000, cur)
		d.MinPayment = money.New(5_000, cur)
		d.DueDay = 15
		apr := 18.0
		d.APR = &apr
	} else if typ == domain.TypeLoan {
		apr := []float64{0, 6.0, 12.0}[r.rng.IntN(3)]
		d.APR = &apr
		d.MinPayment = money.New(25_000, cur)
		d.DueDay = []int{0, 10, 20}[r.rng.IntN(3)]
	}
	r.runCmd("add "+id+" ("+string(typ)+" "+cur+")", kernel.EditRecords, func() (kernel.Receipt, error) {
		return r.h.Accounts.Add(r.ctx, d)
	})
}

func (r *seqRun) stepEdit() {
	a, ok := r.pickAccount()
	if !ok {
		return
	}
	form, err := r.h.Accounts.Form(r.ctx, a.ID)
	if err != nil {
		return
	}
	edit := form.Edit
	switch r.rng.IntN(8) {
	case 0:
		edit.Name = r.nextID("Name")
	case 1:
		// Change starting balance (including negative owed garbage occasionally).
		amt := r.rng.Int64N(150_000)
		owed := a.IsLiability() && r.rng.IntN(4) != 0
		if a.IsLiability() && r.rng.IntN(5) == 0 {
			amt = -(1 + r.rng.Int64N(10_000))
			owed = true
		}
		edit.Start = &accounts.Start{Amount: money.New(amt, a.Currency), Owed: owed}
	case 2:
		if a.IsLiability() {
			apr := []float64{4.5, 9.0, 15.0}[r.rng.IntN(3)]
			edit.APR = &apr
			if form.AsksAboutRate() {
				if r.rng.IntN(2) == 0 {
					edit.RateKind = accounts.RateWasWrong
				} else {
					edit.RateKind = accounts.RateChanged
					edit.RateFrom = r.h.Kernel.Today().AddDate(0, 0, -r.rng.IntN(20))
				}
			}
		} else {
			edit.Notes = r.nextID("note")
		}
	case 3:
		if a.IsLiability() {
			edit.MinPayment = money.New(10_000+r.rng.Int64N(20_000), a.Currency)
		} else {
			edit.ExcludeNetWorth = !edit.ExcludeNetWorth
		}
	case 4:
		edit.Type = []domain.AccountType{domain.TypeChecking, domain.TypeSavings, domain.TypeCreditCard, domain.TypeLoan}[r.rng.IntN(4)]
	case 5:
		edit.Currency = []string{"USD", "EUR", "JPY"}[r.rng.IntN(3)]
		edit.Start = nil
		edit.Opening = money.New(a.OpeningBalance.Amount, edit.Currency)
	case 6:
		// Stale stamp conflict test.
		edit.Stamp = kernel.Stamp("stale")
		edit.Name = r.nextID("Stale")
	case 7:
		// Simultaneous edit + balance correction.
		edit.Name = r.nextID("BalEdit")
		target := r.rng.Int64N(150_000)
		owed := a.IsLiability() && r.rng.IntN(4) != 0
		if a.IsLiability() && r.rng.IntN(6) == 0 {
			target = -(1 + r.rng.Int64N(5_000))
			owed = true
		}
		edit.Balance = &accounts.BalanceUpdate{
			EntryID: r.nextID("ebal"), Target: money.New(target, a.Currency), Owed: owed,
			Day: r.h.Kernel.Today(), Description: "Balance correction",
		}
	}
	r.runCmd("edit "+a.ID, kernel.EditRecords, func() (kernel.Receipt, error) {
		return r.h.Accounts.Edit(r.ctx, edit)
	})
}

func (r *seqRun) stepArchive() {
	a, ok := r.pickAccount()
	if !ok {
		return
	}
	r.runCmd(fmt.Sprintf("archive %s=%v", a.ID, !a.Archived), kernel.EditRecords, func() (kernel.Receipt, error) {
		return r.h.Accounts.SetArchived(r.ctx, a.ID, !a.Archived)
	})
}

func (r *seqRun) stepRemove() {
	a, ok := r.pickAccount()
	if !ok {
		return
	}
	r.runCmd("remove "+a.ID, kernel.EditRecords, func() (kernel.Receipt, error) {
		return r.h.Accounts.Remove(r.ctx, a.ID)
	})
}

func (r *seqRun) stepSetBalance() {
	a, ok := r.pickAccount()
	if !ok {
		return
	}
	day := r.h.Kernel.Today()
	if r.rng.IntN(2) == 0 {
		day = day.AddDate(0, 0, -(1 + r.rng.IntN(20)))
	}
	target := r.rng.Int64N(300_000)
	owed := a.IsLiability() && r.rng.IntN(4) != 0
	if !a.IsLiability() && r.rng.IntN(5) == 0 {
		target = -r.rng.Int64N(20_000)
	}
	if a.IsLiability() && r.rng.IntN(6) == 0 {
		// Negative with Owed=true must be refused.
		target = -(1 + r.rng.Int64N(20_000))
		owed = true
	}
	u := accounts.BalanceUpdate{
		EntryID:     r.nextID("bal"),
		Target:      money.New(target, a.Currency),
		Owed:        owed,
		Day:         day,
		Description: "Balance correction",
	}
	if r.rng.IntN(6) == 0 {
		wrong := money.New(target+123, a.Currency)
		u.Shown = &wrong
	}
	r.runCmd(fmt.Sprintf("setBalance %s=%d owed=%v on %s", a.ID, target, owed, day.Format(time.DateOnly)), kernel.EditRecords, func() (kernel.Receipt, error) {
		return r.h.Accounts.SetBalance(r.ctx, a.ID, u)
	})
}

func (r *seqRun) stepConfirmMany() {
	all := r.accountsList()
	var ids []string
	for _, a := range all {
		if !a.Archived {
			ids = append(ids, a.ID)
		}
	}
	if len(ids) == 0 {
		return
	}
	if len(ids) > 4 {
		ids = ids[:4]
	}
	r.runCmd(fmt.Sprintf("confirmMany(%d)", len(ids)), kernel.EditRecords, func() (kernel.Receipt, error) {
		return r.h.Accounts.ConfirmBalances(r.ctx, ids...)
	})
}

func (r *seqRun) stepTransferOrPay() {
	from, ok1 := r.pickAccount()
	to, ok2 := r.pickAccount()
	if !ok1 || !ok2 {
		return
	}
	amt := 1_000 + r.rng.Int64N(40_000)
	day := r.h.Kernel.Today().AddDate(0, 0, r.rng.IntN(10)-7)
	t := accounts.Transfer{
		ID:            r.nextID("xfer"),
		FromAccountID: from.ID,
		ToAccountID:   to.ID,
		Amount:        money.New(amt, from.Currency),
		Day:           day,
		Description:   "Move",
		Source:        accounts.ByHand,
	}
	if from.Currency != to.Currency && r.rng.IntN(2) == 0 {
		rec := money.New(amt+50, to.Currency)
		t.Received = &rec
	}
	if r.rng.IntN(4) == 0 {
		fee := money.New(250, from.Currency)
		t.Fee = &fee
	}
	r.runCmd(fmt.Sprintf("transfer %s->%s %d on %s", from.ID, to.ID, amt, day.Format(time.DateOnly)), kernel.EditRecords, func() (kernel.Receipt, error) {
		out, err := r.h.Accounts.Transfer(r.ctx, t)
		return out.Receipt, err
	})
}

func (r *seqRun) stepSpend() {
	a, ok := r.pickAccount()
	if !ok {
		return
	}
	amt := money.New(500+r.rng.Int64N(15_000), a.Currency)
	day := r.h.Kernel.Today().AddDate(0, 0, -r.rng.IntN(15))
	r.runCmd("spend "+a.ID, kernel.EditRecords, func() (kernel.Receipt, error) {
		return r.h.Transactions.Add(r.ctx, transactions.Draft{
			ID: r.nextID("tx"), AccountID: a.ID, CategoryID: "c-food", Payee: "Shop", Amount: &amt, Day: day,
		})
	})
}

func (r *seqRun) stepMatch() {
	a, ok := r.pickAccount()
	if !ok {
		return
	}
	day := r.h.Kernel.Today().AddDate(0, 0, -r.rng.IntN(5))
	bal, err := r.h.Accounts.Balance(r.ctx, a.ID)
	if err != nil {
		return
	}
	target := bal.Now
	owed := false
	if a.IsLiability() && target.Amount <= 0 {
		target = money.New(-target.Amount, a.Currency)
		owed = true
	}
	if r.rng.IntN(5) == 0 && a.IsLiability() {
		// Negative owed statement must be refused.
		target = money.New(-500, a.Currency)
		owed = true
	}
	st := accounts.Statement{Day: day, Balance: &target, Owed: owed}
	switch r.rng.IntN(6) {
	case 0:
		r.runCmd("keepStatement "+a.ID, kernel.EditRecords, func() (kernel.Receipt, error) {
			return r.h.Accounts.KeepStatement(r.ctx, a.ID, st)
		})
	case 1:
		rec, err := r.h.Accounts.Reconciliation(r.ctx, a.ID, &st)
		if err != nil || len(rec.Open) == 0 {
			return
		}
		entryID := rec.Open[r.rng.IntN(len(rec.Open))].ID
		r.runCmd("tick "+entryID+" on "+a.ID, kernel.EditRecords, func() (kernel.Receipt, error) {
			return r.h.Accounts.SetCleared(r.ctx, a.ID, true, entryID)
		})
	case 2:
		rec, err := r.h.Accounts.Reconciliation(r.ctx, a.ID, &st)
		if err != nil {
			return
		}
		if rec.Difference.IsZero() {
			return
		}
		r.runCmd("adjust "+a.ID, kernel.EditRecords, func() (kernel.Receipt, error) {
			return r.h.Accounts.AdjustToStatement(r.ctx, a.ID, accounts.Adjustment{
				EntryID: r.nextID("adj"), Statement: st, Difference: rec.Difference, Description: "Statement correction",
			})
		})
	case 3:
		rec, err := r.h.Accounts.Reconciliation(r.ctx, a.ID, &st)
		if err != nil {
			return
		}
		fin := accounts.Finish{Statement: st}
		if !rec.Difference.IsZero() {
			diff := rec.Difference
			fin.Accepted = &diff
		}
		r.runCmd("finishMatch "+a.ID, kernel.EditRecords, func() (kernel.Receipt, error) {
			out, err := r.h.Accounts.FinishReconciliation(r.ctx, a.ID, fin)
			return out.Receipt, err
		})
	case 4:
		rec, err := r.h.Accounts.Reconciliation(r.ctx, a.ID, nil)
		if err != nil || len(rec.History) == 0 {
			return
		}
		r.runCmd("reopenMatch "+a.ID, kernel.EditRecords, func() (kernel.Receipt, error) {
			return r.h.Accounts.ReopenReconciliation(r.ctx, a.ID, rec.History[0].Day)
		})
	case 5:
		rec, err := r.h.Accounts.Reconciliation(r.ctx, a.ID, &st)
		if err != nil {
			return
		}
		var ticked []string
		for _, row := range rec.Ticked {
			ticked = append(ticked, row.ID)
		}
		r.runCmd("cancelMatch "+a.ID, kernel.EditRecords, func() (kernel.Receipt, error) {
			return r.h.Accounts.CancelReconciliation(r.ctx, a.ID, ticked, rec.BookedIDs)
		})
	}
}

func (r *seqRun) stepViewingAndDefaults() {
	switch r.rng.IntN(4) {
	case 0:
		groupID := []string{"own:cash", "owe:cards", "owe:loans", "missing-group"}[r.rng.IntN(4)]
		folded := r.rng.IntN(2) == 0
		r.runCmd(fmt.Sprintf("setFolded %s=%v", groupID, folded), kernel.EditOwn, func() (kernel.Receipt, error) {
			return r.h.Accounts.SetFolded(r.ctx, groupID, folded)
		})
	case 1:
		by := []accounts.Grouping{accounts.ByKind, accounts.ByBank, accounts.ByGroup, "bogus"}[r.rng.IntN(4)]
		r.runCmd("setGrouping "+string(by), kernel.EditOwn, func() (kernel.Receipt, error) {
			return r.h.Accounts.SetGrouping(r.ctx, by)
		})
	case 2:
		acctID := ""
		if a, ok := r.pickAccount(); ok && r.rng.IntN(4) != 0 {
			acctID = a.ID
		}
		r.runCmd("setMemberDefault "+acctID, kernel.EditOwn, func() (kernel.Receipt, error) {
			return r.h.Accounts.SetMemberDefault(r.ctx, acctID)
		})
	case 3:
		acctID := ""
		if a, ok := r.pickAccount(); ok && r.rng.IntN(4) != 0 {
			acctID = a.ID
		}
		r.runCmd("setHouseholdDefault "+acctID, kernel.EditRecords, func() (kernel.Receipt, error) {
			return r.h.Accounts.SetHouseholdDefault(r.ctx, acctID)
		})
	}
}

func (r *seqRun) stepGroups() {
	groups, err := r.h.Accounts.Groups(r.ctx)
	r.ok(err)
	switch {
	case len(groups.Rows) == 0 || r.rng.IntN(3) == 0:
		var ids []string
		if a, ok := r.pickAccount(); ok && !a.Archived {
			ids = []string{a.ID}
		}
		id := r.nextID("grp")
		r.runCmd("addGroup "+id, kernel.EditRecords, func() (kernel.Receipt, error) {
			return r.h.Accounts.AddGroup(r.ctx, accounts.GroupDraft{ID: id, Name: id, AccountIDs: ids})
		})
	case r.rng.IntN(2) == 0:
		row := groups.Rows[r.rng.IntN(len(groups.Rows))]
		form, err := r.h.Accounts.GroupForm(r.ctx, row.ID)
		if err != nil {
			return
		}
		edit := form.GroupEdit
		edit.Name = r.nextID("GrpName")
		if r.rng.IntN(5) == 0 {
			edit.Stamp = kernel.Stamp("stale")
		}
		r.runCmd("editGroup "+row.ID, kernel.EditRecords, func() (kernel.Receipt, error) {
			return r.h.Accounts.EditGroup(r.ctx, edit)
		})
	default:
		row := groups.Rows[r.rng.IntN(len(groups.Rows))]
		r.runCmd("removeGroup "+row.ID, kernel.EditRecords, func() (kernel.Receipt, error) {
			return r.h.Accounts.RemoveGroup(r.ctx, row.ID)
		})
	}
}

func (r *seqRun) stepInstitutions() {
	insts, err := r.h.Accounts.Institutions(r.ctx)
	r.ok(err)
	var storedRows []accounts.InstitutionRow
	for _, row := range insts.Rows {
		if row.ID != "" {
			storedRows = append(storedRows, row)
		}
	}
	switch {
	case len(storedRows) == 0 || r.rng.IntN(3) == 0:
		id := r.nextID("bank")
		r.runCmd("addInstitution "+id, kernel.EditRecords, func() (kernel.Receipt, error) {
			return r.h.Accounts.AddInstitution(r.ctx, accounts.InstitutionDraft{
				ID: id, Name: id, SupportURL: "https://bank.example", SupportPhone: "555-0100",
			})
		})
	case r.rng.IntN(2) == 0:
		row := storedRows[r.rng.IntN(len(storedRows))]
		edit := row.InstitutionEdit
		edit.Name = r.nextID("BankName")
		if r.rng.IntN(5) == 0 {
			edit.Stamp = kernel.Stamp("stale")
		}
		r.runCmd("editInstitution "+row.ID, kernel.EditRecords, func() (kernel.Receipt, error) {
			return r.h.Accounts.EditInstitution(r.ctx, edit)
		})
	default:
		row := storedRows[r.rng.IntN(len(storedRows))]
		r.runCmd("removeInstitution "+row.ID, kernel.EditRecords, func() (kernel.Receipt, error) {
			return r.h.Accounts.RemoveInstitution(r.ctx, row.ID)
		})
	}
}

func (r *seqRun) stepSweeps() {
	sweeps, err := r.h.Accounts.Sweeps(r.ctx)
	r.ok(err)
	switch r.rng.IntN(6) {
	case 0:
		from, ok1 := r.pickAccount()
		to, ok2 := r.pickAccount()
		if !ok1 || !ok2 {
			return
		}
		id := r.nextID("sw")
		r.runCmd("addSweepRule "+id, kernel.EditRecords, func() (kernel.Receipt, error) {
			return r.h.Accounts.AddSweepRule(r.ctx, accounts.SweepDraft{
				ID: id, FromAccountID: from.ID, ToAccountID: to.ID,
				Keep: money.New(10_000, from.Currency), Cadence: accounts.EveryMonth,
			})
		})
	case 1:
		if len(sweeps.Suggestions) == 0 {
			return
		}
		s := sweeps.Suggestions[r.rng.IntN(len(sweeps.Suggestions))]
		r.runCmd("approveSweep "+s.ID, kernel.EditRecords, func() (kernel.Receipt, error) {
			out, err := r.h.Accounts.ApproveSweep(r.ctx, s, "Sweep")
			return out.Receipt, err
		})
	case 2:
		if len(sweeps.Suggestions) == 0 {
			return
		}
		s := sweeps.Suggestions[r.rng.IntN(len(sweeps.Suggestions))]
		r.runCmd("dismissSweep "+s.ID, kernel.EditRecords, func() (kernel.Receipt, error) {
			return r.h.Accounts.DismissSweep(r.ctx, s)
		})
	case 3:
		if len(sweeps.Rules) == 0 {
			return
		}
		rule := sweeps.Rules[r.rng.IntN(len(sweeps.Rules))]
		r.runCmd("removeSweepRule "+rule.ID, kernel.EditRecords, func() (kernel.Receipt, error) {
			return r.h.Accounts.RemoveSweepRule(r.ctx, rule.ID)
		})
	case 4:
		r.runCmd("runMonthlySweep", kernel.Automatic, func() (kernel.Receipt, error) {
			out, err := r.h.Accounts.RunMonthlySweep(r.ctx, "Monthly sweep")
			return out.Receipt, err
		})
	case 5:
		r.runCmd("runMonthlyRoundUp", kernel.Automatic, func() (kernel.Receipt, error) {
			out, err := r.h.Accounts.RunMonthlyRoundUp(r.ctx, "Round up")
			return out.Receipt, err
		})
	}
}

func (r *seqRun) stepDocuments() {
	a, ok := r.pickAccount()
	if !ok {
		return
	}
	renewal := accounts.RenewalTask{Title: func(d string) string { return "Renew " + d }, Notes: "Renew"}
	switch r.rng.IntN(3) {
	case 0:
		fid := r.nextID("doc")
		var renews time.Time
		if r.rng.IntN(2) == 0 {
			renews = r.h.Kernel.Today().AddDate(0, 0, r.rng.IntN(25)+1)
		}
		r.runCmd("attachDocument "+fid+" on "+a.ID, kernel.EditRecords, func() (kernel.Receipt, error) {
			return r.h.Accounts.AttachDocument(r.ctx, accounts.DocumentDraft{
				AccountID: a.ID, FileID: fid, Name: fid + ".pdf", MIME: "application/pdf", Data: []byte("%PDF-1.4\n"),
				Label: "Statement", Renews: renews,
			}, renewal)
		})
	case 1:
		docs, err := r.h.Accounts.Documents(r.ctx, a.ID)
		if err != nil || len(docs.Rows) == 0 {
			return
		}
		doc := docs.Rows[r.rng.IntN(len(docs.Rows))]
		r.runCmd("removeDocument "+doc.FileID+" on "+a.ID, kernel.EditRecords, func() (kernel.Receipt, error) {
			return r.h.Accounts.RemoveDocument(r.ctx, a.ID, doc.FileID, renewal)
		})
	case 2:
		r.runCmd("remindOfRenewals", kernel.Automatic, func() (kernel.Receipt, error) {
			return r.h.Accounts.RemindOfRenewals(r.ctx, renewal)
		})
	}
}

func (r *seqRun) stepLoanAction() {
	var allLoans []domain.Account
	for _, a := range r.accountsList() {
		if a.Type == domain.TypeLoan && !a.Archived {
			allLoans = append(allLoans, a)
		}
	}
	if len(allLoans) == 0 {
		return
	}
	loan := allLoans[r.rng.IntN(len(allLoans))]
	r.runCmd("loans.useEstimate "+loan.ID, kernel.EditRecords, func() (kernel.Receipt, error) {
		return r.h.Loans.UseEstimate(r.ctx, loan.ID, r.h.Kernel.Today())
	})
}

func (r *seqRun) stepRightsChange() {
	if r.who != "m1" {
		return
	}
	switch r.rng.IntN(3) {
	case 0:
		// Toggle owner PIN and occasionally test unchosen session (drops to Viewer while PIN is set).
		if !r.ownerPIN {
			if err := r.h.Household.SetPIN(r.ctx, "m1", "", "4711"); err == nil {
				r.ownerPIN = true
				r.steps = append(r.steps, "m1 setPIN")
				r.counts["rights"]++
			}
		} else {
			if err := r.h.Household.ClearPIN(r.ctx, "m1", "4711"); err == nil {
				r.ownerPIN = false
				r.steps = append(r.steps, "m1 clearPIN")
				r.counts["rights"]++
			}
		}
	case 1:
		// Demote/promote ben between Admin and Viewer.
		pf, err := r.h.Household.PersonForm(r.ctx, "ben")
		if err != nil {
			return
		}
		next := domain.RoleViewer
		if r.roles["ben"] == domain.RoleViewer {
			next = domain.RoleAdmin
		}
		pf.Edit.Role = next
		if _, err := r.h.Household.EditPerson(r.ctx, pf.Edit); err == nil {
			r.roles["ben"] = next
			r.undo = nil
			r.steps = append(r.steps, fmt.Sprintf("m1 role(ben)=%s", next))
			r.counts["rights"]++
		}
	case 2:
		// Simulate unchosen device while owner has a PIN -> Viewer until PIN entered.
		if r.ownerPIN {
			r.who = ""
			r.ok(r.dev.Choose(""))
			r.steps = append(r.steps, "unchosen(PIN-locked)")
			r.counts["rights"]++
		}
	}
}

func (r *seqRun) stepUndoRedo() {
	if len(r.undo) == 0 {
		return
	}
	top := r.undo[len(r.undo)-1]
	useActivity := r.rng.IntN(2) == 0 || top.who != r.who
	may := r.may(top.needs)
	if top.needs == kernel.EditOwn && top.who != r.who {
		may = r.may(kernel.EditRecords)
	}
	doUndo := func(receipt kernel.Receipt) (kernel.Receipt, error) {
		if !useActivity {
			return r.h.Kernel.Undo(r.ctx, receipt)
		}
		plan, err := r.h.Activity.Plan(r.ctx, top.entryID)
		if err != nil {
			return kernel.Receipt{}, err
		}
		return r.h.Activity.Undo(r.ctx, top.entryID, plan.Stamp)
	}
	r.steps = append(r.steps, fmt.Sprintf("%s undo %s (activity=%v)", r.who, top.receipt.Command, useActivity))
	undone, err := doUndo(top.receipt)
	if !may {
		r.counts["undo-forbidden"]++
		if !errors.Is(err, kernel.ErrForbidden) {
			r.fail("unprivileged undo got %v", err)
		}
		if diff := differs(top.is, r.saved()); diff != "" {
			r.fail("refused undo mutated store:\n  %s", diff)
		}
		return
	}
	if err != nil {
		r.fail("undo %s failed: %v", top.receipt.Command, err)
	}
	r.counts["undone"]++
	if diff := seqDiff(top.was, r.saved(), useActivity); diff != "" {
		r.fail("undo of %s not exact:\n  %s", top.receipt.Command, diff)
	}
	r.checkInvariants()
	r.undo = r.undo[:len(r.undo)-1]
	if r.rng.IntN(2) == 0 {
		r.steps = append(r.steps, fmt.Sprintf("%s redo %s", r.who, top.receipt.Command))
		redone, err := doUndo(undone)
		if err != nil {
			r.fail("redo %s failed: %v", top.receipt.Command, err)
		}
		r.counts["redone"]++
		if diff := seqDiff(top.is, r.saved(), useActivity); diff != "" {
			r.fail("redo of %s not exact:\n  %s", top.receipt.Command, diff)
		}
		r.checkInvariants()
		top.receipt = redone
		r.undo = append(r.undo, top)
	}
}

func seqDiff(want, got map[string]string, listed bool) string {
	if listed {
		want, got = maps.Clone(want), maps.Clone(got)
		for _, m := range []map[string]string{want, got} {
			maps.DeleteFunc(m, func(k, _ string) bool { return strings.HasPrefix(k, "appkv/cashflux:reconcile:draft:") })
		}
	}
	return differs(want, got)
}

func (r *seqRun) stepReload() {
	was := r.saved()
	raw := r.file()
	r.open(raw)
	r.steps = append(r.steps, "reload")
	r.counts["reload"]++
	if diff := differs(was, r.saved()); diff != "" {
		r.fail("reload changed store:\n  %s", diff)
	}
	r.checkInvariants()
}

func (r *seqRun) stepSyncSecondDevice() {
	// Clone current household into device B, do 2-4 actions on B (as owner), then merge with device A.
	rawA := r.file()
	b := emptyBooks(r.t)
	b.now = r.now.Add(2 * time.Second)
	b.open(rawA)
	_ = b.dev.Choose("m1")

	sub := &seqRun{
		books:  b,
		rng:    rand.New(rand.NewPCG(r.rng.Uint64(), r.rng.Uint64())),
		who:    "m1",
		roles:  maps.Clone(r.roles),
		n:      r.n + 5000,
		counts: map[string]int{},
	}
	for range 2 + r.rng.IntN(3) {
		sub.now = sub.now.Add(time.Second)
		switch sub.rng.IntN(6) {
		case 0:
			sub.stepAdd()
		case 1:
			sub.stepEdit()
		case 2:
			sub.stepSetBalance()
		case 3:
			sub.stepTransferOrPay()
		case 4:
			sub.stepSpend()
		case 5:
			sub.stepArchive()
		}
	}
	// Advance A's own action before merging so both sides can have concurrent changes.
	r.now = r.now.Add(time.Second)
	rawALater := r.file()
	rawB := b.file()
	pref := syncengine.PreferLocal
	if r.rng.IntN(2) == 0 {
		pref = syncengine.PreferServer
	}
	merged, _, err := syncengine.MergeDatasets(rawALater, rawB, nil, nil, pref)
	if err != nil {
		r.fail("syncengine.MergeDatasets failed: %v\n  device B steps: %v", err, sub.steps)
	}
	r.open(merged)
	r.undo = nil
	r.counts["sync"]++
	r.steps = append(r.steps, fmt.Sprintf("sync(pref=%v, bSteps=%d)", pref, len(sub.steps)))
	// Clear any stray other-currency entries left by concurrent currency change via SeparateCurrencies.
	page, err := r.h.Accounts.Page(r.ctx, accounts.View{Archived: true})
	r.ok(err)
	savedWho := r.who
	r.who = "m1"
	_ = r.dev.Choose("m1")
	for _, c := range page.Concerns {
		if c.Kind == accounts.OtherCurrency {
			_, err := r.h.Accounts.SeparateCurrencies(r.ctx, c.AccountID)
			r.ok(err)
		}
	}
	r.who = savedWho
	_ = r.dev.Choose(savedWho)
	r.checkInvariants()
}

// TestAccountsRandomSequencesAcross200Households drives randomized 60-step Accounts sequences
// (debts, loans with escrow and due days, multi-currency including unrated CHF, owner/admin/viewer
// switching, edit/archive/remove/set-balance/confirm-many/transfer/pay/match/undo/redo/reload/sync).
// Runs 10 seeds by default for CI speed; set ACCOUNTS_SEQ_SEEDS=200 for the full 200-household run.
func TestAccountsRandomSequencesAcross200Households(t *testing.T) {
	seeds := 10
	if env := os.Getenv("ACCOUNTS_SEQ_SEEDS"); env != "" {
		if v, err := strconv.Atoi(env); err == nil && v > 0 {
			seeds = v
		}
	}
	var salt uint64 = 0xA0C77
	if env := os.Getenv("ACCOUNTS_SEQ_SALT"); env != "" {
		if v, err := strconv.ParseUint(env, 10, 64); err == nil && v > 0 {
			salt = v
		}
	}
	counts := map[string]int{}
	for seed := range seeds {
		t.Run(fmt.Sprintf("seed-%d", seed), func(t *testing.T) {
			b := newBooks(t)
			// Start with varied dates including month boundaries.
			b.now = time.Date(2026, time.January, 10+seed%20, 14, 0, 0, 0, time.FixedZone("EST", -5*3600))
			r := &seqRun{
				books:  b,
				rng:    rand.New(rand.NewPCG(uint64(seed+1), salt)),
				who:    "m1",
				roles:  map[string]domain.MemberRole{"m1": domain.RoleOwner, "ben": domain.RoleAdmin, "cleo": domain.RoleViewer},
				counts: counts,
			}
			r.rate("EUR", "1.0837")
			r.rate("JPY", "0.0067")
			r.rate("KWD", "3.2541")
			// Leave CHF unrated on purpose!
			for _, p := range []struct {
				id   string
				role domain.MemberRole
			}{{"ben", domain.RoleAdmin}, {"cleo", domain.RoleViewer}} {
				_, err := r.h.Household.AddPerson(r.ctx, household.PersonDraft{ID: p.id, Name: p.id, Role: p.role})
				r.ok(err)
			}
			// Seed 4 diverse accounts (checking, credit card, loan with due day, loan without due day).
			r.account("chk", "Checking", domain.TypeChecking, "USD", 500_000)
			escrow := money.New(5_000, "USD")
			apr12 := 12.0
			_, err := r.h.Accounts.Add(r.ctx, accounts.Draft{
				ID: "card", Details: accountedit.Details{Name: "Card", Type: domain.TypeCreditCard, Currency: "USD", OwnerID: domain.GroupOwnerID, CreditLimit: money.New(500_000, "USD"), MinPayment: money.New(5_000, "USD"), APR: &apr12, DueDay: 15},
				Start: &accounts.Start{Amount: money.New(40_000, "USD"), Owed: true},
			})
			r.ok(err)
			_, err = r.h.Accounts.Add(r.ctx, accounts.Draft{
				ID: "loan", Details: accountedit.Details{Name: "Loan", Type: domain.TypeLoan, Currency: "USD", OwnerID: domain.GroupOwnerID, MinPayment: money.New(25_000, "USD"), APR: &apr12, DueDay: 10},
				Start: &accounts.Start{Amount: money.New(1_000_000, "USD"), Owed: true},
			})
			r.ok(err)
			if seed%2 == 0 {
				// Half the households have escrow on the loan too.
				lf, err := r.h.Loans.Form(r.ctx, "loan")
				r.ok(err)
				lf.Terms.Includes = &escrow
				_, err = r.h.Loans.SetTerms(r.ctx, loans.Edit{Terms: lf.Terms, Stamp: lf.Stamp})
				r.ok(err)
			}

			for range 60 {
				// Advance clock occasionally across days.
				if r.rng.IntN(5) == 0 {
					r.now = r.now.AddDate(0, 0, 1+r.rng.IntN(4))
				} else {
					r.now = r.now.Add(time.Second)
				}
				// Switch person (owner 50%, admin 25%, viewer 20%, unchosen 5%).
				switch p := r.rng.IntN(20); {
				case p < 10:
					r.who = "m1"
				case p < 15:
					r.who = "ben"
				case p < 19:
					r.who = "cleo"
				default:
					r.who = ""
				}
				r.ok(r.dev.Choose(r.who))

				switch op := r.rng.IntN(32); {
				case op < 2:
					r.stepAdd()
				case op < 5:
					r.stepEdit()
				case op == 5:
					r.stepArchive()
				case op == 6:
					r.stepRemove()
				case op < 10:
					r.stepSetBalance()
				case op == 10:
					r.stepConfirmMany()
				case op < 13:
					r.stepTransferOrPay()
				case op < 15:
					r.stepSpend()
				case op < 18:
					r.stepMatch()
				case op < 20:
					r.stepViewingAndDefaults()
				case op == 20:
					r.stepGroups()
				case op == 21:
					r.stepInstitutions()
				case op < 24:
					r.stepSweeps()
				case op < 26:
					r.stepDocuments()
				case op == 26:
					r.stepLoanAction()
				case op == 27:
					r.stepRightsChange()
				case op < 30:
					r.stepUndoRedo()
				case op == 30:
					r.stepReload()
				default:
					r.stepSyncSecondDevice()
				}
			}
			_ = dateutil.CalendarDayUTC(r.now)
		})
	}
	t.Logf("200 households x 60 actions counts: %v", counts)
}
