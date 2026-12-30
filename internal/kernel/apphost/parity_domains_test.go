// SPDX-License-Identifier: MIT

package apphost

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountkind"
	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/capgains"
	"github.com/monstercameron/CashFlux/internal/categorytree"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/esttax"
	"github.com/monstercameron/CashFlux/internal/goals"
	"github.com/monstercameron/CashFlux/internal/goalview"
	"github.com/monstercameron/CashFlux/internal/holdings"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	kbudgets "github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/debt"
	kgoals "github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/kernel/investments"
	"github.com/monstercameron/CashFlux/internal/kernel/networth"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	kreports "github.com/monstercameron/CashFlux/internal/kernel/reports"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/networthview"
	"github.com/monstercameron/CashFlux/internal/payoff"
	"github.com/monstercameron/CashFlux/internal/periodview"
	"github.com/monstercameron/CashFlux/internal/reconcile"
	"github.com/monstercameron/CashFlux/internal/repay"
	"github.com/monstercameron/CashFlux/internal/reports"
	"github.com/monstercameron/CashFlux/internal/schedulec"
	"github.com/monstercameron/CashFlux/internal/taxgather"
	"github.com/monstercameron/CashFlux/internal/widgetcfg"
)

// parityDiff records one observed discrepancy between today's app code and the new kernel.
type parityDiff struct {
	household string
	domain    string
	figure    string
	oldVal    string
	kernelVal string
	delta     string
	wantedID  string // empty if unexpected (causes test failure)
}

type parityChecker struct {
	t         *testing.T
	household string
	now       time.Time
	today     time.Time
	oldApp    *appstate.App
	host      *Host
	rates     currency.Rates
	diffs     []parityDiff
}

func (p *parityChecker) record(dom, figure, oldVal, kernelVal, delta, wantedID string) {
	p.diffs = append(p.diffs, parityDiff{
		household: p.household,
		domain:    dom,
		figure:    figure,
		oldVal:    oldVal,
		kernelVal: kernelVal,
		delta:     delta,
		wantedID:  wantedID,
	})
}

func (p *parityChecker) cmpMoney(dom, figure string, oldM, kernelM money.Money, wantedID string) {
	if oldM == kernelM {
		return
	}
	delta := "currency mismatch"
	if oldM.Currency == kernelM.Currency {
		delta = fmt.Sprintf("%+d minor", kernelM.Amount-oldM.Amount)
	}
	p.record(dom, figure, oldM.String(), kernelM.String(), delta, wantedID)
}

func (p *parityChecker) cmpInt(dom, figure string, oldV, kernelV int64, wantedID string) {
	if oldV == kernelV {
		return
	}
	p.record(dom, figure, fmt.Sprintf("%d", oldV), fmt.Sprintf("%d", kernelV), fmt.Sprintf("%+d", kernelV-oldV), wantedID)
}

func (p *parityChecker) cmpStrings(dom, figure string, oldV, kernelV []string, wantedID string) {
	a := slices.Clone(oldV)
	b := slices.Clone(kernelV)
	slices.Sort(a)
	slices.Sort(b)
	if slices.Equal(a, b) {
		return
	}
	p.record(dom, figure, strings.Join(a, ","), strings.Join(b, ","), "set differs", wantedID)
}

func (p *parityChecker) compareAll() {
	p.compareBalances()
	p.compareNetWorth()
	p.compareIncomeAndSpending()
	p.compareBudgets()
	p.compareGoals()
	p.compareDebtPayoff()
	p.compareBillsDue()
	p.compareReports()
	p.compareInvestments()
	p.compareTax()
	p.compareConversions()
}

// 1. Account balances (current + cleared + archived + legacy sign conventions).
func (p *parityChecker) compareBalances() {
	accts := p.oldApp.Accounts()
	txns := p.oldApp.Transactions()
	oldBals, err := ledger.BalancesThrough(accts, txns, p.now)
	if err != nil {
		p.t.Fatalf("%s: old ledger.BalancesThrough: %v", p.household, err)
	}
	page, err := p.host.Accounts.Page(p.t.Context(), accounts.View{Archived: true})
	if err != nil {
		p.t.Fatalf("%s: kernel Accounts.Page: %v", p.household, err)
	}
	kernelBals := map[string]money.Money{}
	for _, side := range page.Sides {
		for _, grp := range side.Groups {
			for _, row := range grp.Rows {
				if row.Amount == nil {
					continue
				}
				amt := *row.Amount
				if side.Kind == accounts.YouOwe {
					amt = amt.Neg()
				}
				kernelBals[row.AccountID] = amt
			}
		}
	}
	for _, row := range page.Archived {
		if row.Amount != nil {
			kernelBals[row.AccountID] = *row.Amount
		}
	}
	acctByID := map[string]domain.Account{}
	for _, a := range accts {
		acctByID[a.ID] = a
		ob, okOld := oldBals[a.ID]
		kb, okKernel := kernelBals[a.ID]
		if !okOld || !okKernel {
			p.record("balances", "account "+a.ID+" presence", fmt.Sprintf("%v", okOld), fmt.Sprintf("%v", okKernel), "missing", "")
			continue
		}
		if ob != kb {
			// W1 (#530): Legacy positive-owed debt must reconcile to exact cent via reconcile.Stated.
			stated := money.New(reconcile.Stated(ob.Amount, reconcile.ConventionFor(a)), ob.Currency)
			if a.LiabilitySign == domain.LiabilityPositiveOwed && stated == kb {
				p.cmpMoney("balances", fmt.Sprintf("account %s (%s)", a.ID, a.Name), ob, kb, "W1")
			} else {
				p.cmpMoney("balances", fmt.Sprintf("account %s (%s)", a.ID, a.Name), ob, kb, "")
			}
		}
	}

	// Cleared balances (non-archived accounts) vs OldDashboard cleared accounts tile.
	oldCleared, err := ledger.ClearedBalancesThrough(accts, txns, p.now)
	if err == nil {
		monthStart := time.Date(p.today.Year(), p.today.Month(), 1, 0, 0, 0, 0, time.UTC)
		oldDash, err := p.host.OldDashboard.OldPage(p.t.Context(), dashboard.OldView{
			Start: monthStart, End: monthStart.AddDate(0, 1, 0),
			Tiles: map[string]widgetcfg.Config{dashboard.TileAccounts: {"display": "scroll", "cleared": "true"}},
		})
		if err == nil && oldDash.Tiles.Accounts != nil {
			for _, row := range oldDash.Tiles.Accounts.Rows {
				oc, ok := oldCleared[row.ID]
				if !ok || oc == row.Balance {
					continue
				}
				a := acctByID[row.ID]
				stated := money.New(reconcile.Stated(oc.Amount, reconcile.ConventionFor(a)), oc.Currency)
				if a.LiabilitySign == domain.LiabilityPositiveOwed && stated == row.Balance {
					p.cmpMoney("balances", "cleared account "+row.ID, oc, row.Balance, "W1")
				} else {
					p.cmpMoney("balances", "cleared account "+row.ID, oc, row.Balance, "")
				}
			}
		}
	}
}

// 2. Net worth (assets, liabilities, net, cash reserve, missing FX).
func (p *parityChecker) compareNetWorth() {
	accts := p.oldApp.Accounts()
	txns := p.oldApp.Transactions()
	oldNW := networthview.BuildAsOf(accts, txns, p.rates, p.now)
	if oldNW.Err != nil {
		p.t.Fatalf("%s: old networthview.BuildAsOf: %v", p.household, oldNW.Err)
	}
	kNW, err := p.host.NetWorth.Page(p.t.Context(), networth.View{Months: 1, Adjustment: corrected})
	if err != nil {
		p.t.Fatalf("%s: kernel NetWorth.Page: %v", p.household, err)
	}
	p.cmpMoney("networth", "total assets", oldNW.Assets, kNW.Own.Total.Amount, "")
	p.cmpMoney("networth", "total liabilities", oldNW.Liabilities, kNW.Owe.Total.Amount, "")
	p.cmpMoney("networth", "net worth", oldNW.Net, kNW.Net.Amount, "")
	p.cmpStrings("networth", "missing currencies", oldNW.MissingCurrencies, kNW.Net.Missing, "")

	// Liquid cash reserve: verify raw old LiquidFromBalances and exact W2 reconciliation
	// (ExcludeFromNetWorth and overdrawn cash accounts excluded by accountkind.Spendable).
	oldBals, err := ledger.BalancesThrough(accts, txns, p.now)
	if err == nil {
		if oldCash, err := ledger.LiquidFromBalances(accts, oldBals, p.rates); err == nil && oldCash != kNW.Reserve.Cash {
			var expectedSpendable int64
			for _, a := range accts {
				bal, ok := oldBals[a.ID]
				if !ok {
					continue
				}
				stated := reconcile.Stated(bal.Amount, reconcile.ConventionFor(a))
				if !accountkind.Spendable(a, stated, p.today) {
					continue
				}
				if conv, err := p.rates.Convert(money.New(stated, a.Currency), p.rates.Base); err == nil {
					expectedSpendable += conv.Amount
				}
			}
			wanted := ""
			if money.New(expectedSpendable, p.rates.Base) == kNW.Reserve.Cash {
				wanted = "W2"
			}
			p.cmpMoney("networth", "liquid cash reserve", oldCash, kNW.Reserve.Cash, wanted)
		}
	}
}

// 3. Income and spending per month and category (periodview + reports vs kernel Dashboard + Reports).
func (p *parityChecker) compareIncomeAndSpending() {
	txns := p.oldApp.Transactions()
	links := p.oldApp.TxnLinks()
	cats := p.oldApp.Categories()
	catByID := map[string]domain.Category{}
	for _, c := range cats {
		catByID[c.ID] = c
	}

	monthStart := time.Date(p.today.Year(), p.today.Month(), 1, 0, 0, 0, 0, time.UTC)
	todayEnd := p.today.AddDate(0, 0, 1)

	kRep, err := p.host.Reports.Page(p.t.Context(), kreports.View{
		Time: kreports.Time{Kind: kreports.Month, From: p.today},
	})
	if err != nil {
		p.t.Fatalf("%s: kernel Reports.Page(month): %v", p.household, err)
	}
	kHome, err := p.host.Dashboard.Page(p.t.Context(), dashboard.View{})
	if err != nil {
		p.t.Fatalf("%s: kernel Dashboard.Page: %v", p.household, err)
	}

	hasRefundLinks := slices.ContainsFunc(links, func(l domain.TxnLink) bool { return l.Kind == domain.TxnLinkRefundPair })

	// Old app path A: legacy periodview.BuildTotals (no TxnLinks refund netting -> W3 when refund links exist).
	oldPV := periodview.BuildTotals(txns, monthStart, todayEnd, p.rates)
	if oldPV.Known {
		w3 := ""
		if hasRefundLinks {
			w3 = "W3"
		}
		p.cmpMoney("income-spending", "periodview month income", oldPV.Income, kRep.In.Amount, w3)
		p.cmpMoney("income-spending", "periodview month spending", oldPV.Expense, kRep.Out.Amount, w3)
		p.cmpMoney("income-spending", "periodview month net", oldPV.Net, kRep.Kept, w3)
	} else if kRep.In.Complete() && kRep.Out.Complete() {
		p.record("income-spending", "periodview availability", fmt.Sprintf("err: %v", oldPV.Error), "complete", "error vs complete", "")
	}

	// Old app path B: netted ledger + reports.IncomeExpenseSeriesFromLedger (MUST match both Reports and Home!).
	netted := budgeting.NewNettedLedgerWithLater(txns, links)
	oldFlows, oldFlowErr := reports.IncomeExpenseSeriesFromLedger(netted, []time.Time{monthStart, todayEnd}, p.rates)
	if oldFlowErr == nil && len(oldFlows) == 1 {
		p.cmpMoney("income-spending", "reports netted month income", money.New(oldFlows[0].Income, p.rates.Base), kRep.In.Amount, "")
		p.cmpMoney("income-spending", "reports netted month spending", money.New(oldFlows[0].Expense, p.rates.Base), kRep.Out.Amount, "")
		p.cmpMoney("income-spending", "home tile month income", money.New(oldFlows[0].Income, p.rates.Base), kHome.Tiles.Month.Income.Amount, "")
		p.cmpMoney("income-spending", "home tile month spending", money.New(oldFlows[0].Expense, p.rates.Base), kHome.Tiles.Month.Spending.Amount, "")
	}

	// Category breakdown rolled up to parent.
	oldCats, oldCatErr := reports.SpendingByCategoryChecked(netted, monthStart, todayEnd, p.rates)
	if oldCatErr == nil {
		oldRolled := map[string]int64{}
		for _, row := range oldCats {
			id := rootCategoryID(row.CategoryID, catByID)
			oldRolled[id] += row.Amount
		}
		kernelRolled := map[string]int64{}
		for _, line := range kRep.Went.Lines {
			if line.Kind == kreports.NoRate {
				continue
			}
			id := line.ID
			if id == "" {
				id = kreports.None
			}
			kernelRolled[id] += line.Amount.Amount
		}
		// Compute exact positive credit lines inside expense splits (W4) and foreign split count (W5) per root category.
		creditByRoot := map[string]int64{}
		fxSplitsByRoot := map[string]int64{}
		for _, t := range netted {
			if !t.CountsInReports() || t.IsTransfer() || !t.IsExpense() || !t.HasSplits() || !dateutil.InRange(t.Date, monthStart, todayEnd) {
				continue
			}
			for _, sp := range t.Splits {
				root := rootCategoryID(sp.CategoryID, catByID)
				if sp.Amount.Amount > 0 {
					if cv, err := p.rates.Convert(sp.Amount, p.rates.Base); err == nil {
						creditByRoot[root] += cv.Amount
					}
				}
				if t.Amount.Currency != p.rates.Base {
					fxSplitsByRoot[root]++
				}
			}
		}

		allIDs := map[string]bool{}
		for k := range oldRolled {
			allIDs[k] = true
		}
		for k := range kernelRolled {
			allIDs[k] = true
		}
		for id := range allIDs {
			ov, kv := oldRolled[id], kernelRolled[id]
			if ov == kv {
				continue
			}
			wanted := ""
			if credit := creditByRoot[id]; credit > 0 && ov-credit == kv {
				wanted = "W4"
			} else if fx := fxSplitsByRoot[id]; fx > 0 && abs64(ov-kv) <= fx {
				wanted = "W5"
			}
			p.cmpMoney("income-spending", "month category "+id, money.New(ov, p.rates.Base), money.New(kv, p.rates.Base), wanted)
		}
	}
}

func rootCategoryID(id string, catByID map[string]domain.Category) string {
	if c, ok := catByID[id]; ok && c.ParentID != "" {
		id = c.ParentID
	}
	if id == "" {
		return kreports.None
	}
	return id
}

func abs64(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}

// yearPaidByTransfer adds up what a spending budget's bills took by transfer, month by month up to today (W11).
func (p *parityChecker) yearPaidByTransfer(id string, covers map[string]bool) int64 {
	all := p.oldApp.Budgets()
	b := all[slices.IndexFunc(all, func(b domain.Budget) bool { return b.ID == id })]
	if b.IsSaving() || b.TrackingOnly {
		return 0
	}
	b.CategoryIDs = budgeting.ScopeOf(b, covers).CategoryIDs
	total := int64(0)
	for m := time.January; m <= p.today.Month(); m++ {
		start := time.Date(p.today.Year(), m, 1, 0, 0, 0, 0, time.UTC)
		end := start.AddDate(0, 1, 0)
		booked := slices.DeleteFunc(slices.Clone(p.oldApp.Transactions()), func(t domain.Transaction) bool {
			return t.Date.Before(start) || !t.Date.Before(end) || t.Date.After(p.now)
		})
		paid, err := budgeting.PaidByTransferWithAccounts(b, p.oldApp.Recurring(), booked, budgeting.Known{Accounts: p.oldApp.Accounts(), Categories: p.oldApp.Categories()}, start, end, p.rates.Base, p.rates)
		if err != nil {
			return 0
		}
		total += paid.Amount
	}
	return total
}

// 4. Budgets with rollover, annual grid, and member scoping.
func (p *parityChecker) compareBudgets() {
	allBudgets := p.oldApp.Budgets()
	if len(allBudgets) == 0 {
		return
	}
	txns := p.oldApp.Transactions()
	links := p.oldApp.TxnLinks()
	cats := p.oldApp.Categories()
	recs := p.oldApp.Recurring()
	netted := budgeting.NewNettedLedgerWithLater(txns, links)

	monthStart := time.Date(p.today.Year(), p.today.Month(), 1, 0, 0, 0, 0, time.UTC)
	monthEnd := monthStart.AddDate(0, 1, 0)
	vp := budgeting.ResolveViewPeriod(monthStart, monthEnd, p.now, time.Sunday, time.Time{})
	in := budgeting.ViewInput{
		Ledger:       &netted,
		Period:       vp,
		Transactions: txns,
		Categories:   cats,
		Recurring:    recs,
		Rates:        p.rates,
		Base:         p.rates.Base,
	}

	kPage, err := p.host.Budgets.Page(p.t.Context(), kbudgets.View{})
	if err != nil {
		p.t.Fatalf("%s: kernel Budgets.Page: %v", p.household, err)
	}
	kLines := map[string]kbudgets.Line{}
	for _, line := range kPage.Budgets {
		kLines[line.ID] = line
	}

	for _, b := range allBudgets {
		oldRes := budgeting.EvaluateViewBudget(b, in)
		kLine, ok := kLines[b.ID]
		if !ok {
			p.record("budgets", "budget "+b.ID+" presence", "present", "absent", "missing", "")
			continue
		}
		if !oldRes.Valid || kLine.State == kbudgets.Unavailable {
			if oldRes.Valid != (kLine.State != kbudgets.Unavailable) {
				p.record("budgets", "budget "+b.ID+" availability", fmt.Sprintf("valid=%v err=%v", oldRes.Valid, oldRes.Error), fmt.Sprintf("state=%s missing=%v", kLine.State, kLine.Missing), "availability differs", "")
			}
			continue
		}
		p.cmpMoney("budgets", "budget "+b.ID+" effective limit", oldRes.Status.Limit, kLine.Limit, "")
		p.cmpMoney("budgets", "budget "+b.ID+" spent", oldRes.Status.Spent, kLine.Spent, "")
		p.cmpMoney("budgets", "budget "+b.ID+" remaining", oldRes.Status.Remaining, kLine.Left, "")
		if oldRes.HasCarry {
			p.cmpMoney("budgets", "budget "+b.ID+" carry-in", oldRes.Carry, kLine.CarriedIn, "")
		}
	}

	covers := map[string]map[string]bool{}
	for _, b := range allBudgets {
		covers[b.ID] = categorytree.DescendantsOfAll(cats, b.TrackedCategoryIDs())
	}
	if oldGrid, err := budgeting.BuildAnnualGrid(allBudgets, netted, p.today.Year(), p.rates, time.Sunday, p.now, covers); err == nil {
		if kYear, err := p.host.Budgets.Year(p.t.Context(), p.today.Year(), ""); err == nil {
			kByID := map[string]kbudgets.YearLine{}
			for _, r := range kYear.Budgets {
				kByID[r.ID] = r
			}
			for _, r := range oldGrid.Rows {
				if r.Error != nil {
					continue
				}
				kr, ok := kByID[r.BudgetID]
				if !ok || len(kr.Missing) > 0 {
					continue
				}
				wanted := ""
				if paid := p.yearPaidByTransfer(r.BudgetID, covers[r.BudgetID]); paid > 0 && kr.Spent.Amount-r.ActualTotal.Amount == paid {
					wanted = "W11"
				}
				p.cmpMoney("budgets", "annual "+r.BudgetID+" total spent", r.ActualTotal, kr.Spent, wanted)
				p.cmpMoney("budgets", "annual "+r.BudgetID+" total limit", r.PlanTotal, kr.Planned, "")
			}
		}
	}

	if members := p.oldApp.Members(); len(members) > 1 {
		mid := members[0].ID
		if kMemPage, err := p.host.Budgets.Page(p.t.Context(), kbudgets.View{MemberID: mid}); err == nil {
			kMemLines := map[string]kbudgets.Line{}
			for _, l := range kMemPage.Budgets {
				kMemLines[l.ID] = l
			}
			for _, b := range allBudgets {
				if b.OwnerID != "" && b.OwnerID != domain.GroupOwnerID && b.OwnerID != mid {
					continue
				}
				oldRes := budgeting.EvaluateViewBudget(b, in)
				kl, ok := kMemLines[b.ID]
				if !ok || !oldRes.Valid || kl.State == kbudgets.Unavailable {
					continue
				}
				p.cmpMoney("budgets", "member "+mid+" budget "+b.ID+" spent", oldRes.Status.Spent, kl.Spent, "")
			}
		}
	}
}

// 5. Goals (have/funded, target, monthly needed, growth, missed/late standing).
func (p *parityChecker) compareGoals() {
	allGoals := p.oldApp.Goals()
	if len(allGoals) == 0 {
		return
	}
	accts := p.oldApp.Accounts()
	acctByID := map[string]domain.Account{}
	for _, a := range accts {
		acctByID[a.ID] = a
	}
	oldGV := goalview.Build(goalview.Input{
		Base: p.rates.Base, Rates: p.rates,
		Goals: allGoals, Accounts: accts, Members: p.oldApp.Members(),
		Categories: p.oldApp.Categories(), Tasks: p.oldApp.Tasks(), Transactions: p.oldApp.Transactions(),
		Now: p.now,
	})
	kPage, err := p.host.Goals.Page(p.t.Context(), kgoals.View{Finished: true})
	if err != nil {
		p.t.Fatalf("%s: kernel Goals.Page: %v", p.household, err)
	}
	kRows := map[string]kgoals.Row{}
	for _, grp := range kPage.Groups {
		for _, r := range grp.Rows {
			kRows[r.ID] = r
		}
	}
	for _, g := range allGoals {
		if !g.IsFinancial() {
			continue
		}
		oldRow, okOld := oldGV.Rows[g.ID]
		kRow, okK := kRows[g.ID]
		if !okOld || !okK {
			p.record("goals", "goal "+g.ID+" presence", fmt.Sprintf("%v", okOld), fmt.Sprintf("%v", okK), "missing", "")
			continue
		}
		if kRow.Have != nil {
			p.cmpMoney("goals", "goal "+g.ID+" have/funded", oldRow.Evaluation.Coverage.Covered, *kRow.Have, "")
		}
		if kRow.Target != nil {
			p.cmpMoney("goals", "goal "+g.ID+" target", g.TargetAmount, *kRow.Target, "")
		}
		if oldRow.Evaluation.HasMonthlyNeeded && kRow.Monthly != nil {
			wanted := ""
			// W6 (#734, #780): loan-linked goals compute monthly need from start-of-month debt balance.
			if a, ok := acctByID[g.AccountID]; ok && a.IsLiability() && kRow.Pays != nil {
				wanted = "W6"
			}
			p.cmpMoney("goals", "goal "+g.ID+" monthly needed", oldRow.Evaluation.MonthlyNeeded, *kRow.Monthly, wanted)
		} else if oldRow.Evaluation.HasMonthlyNeeded != (kRow.Monthly != nil) && !g.Archived && oldRow.Evaluation.State != goals.StateCompleted && kRow.Standing != kgoals.Reached && kRow.Standing != kgoals.Finished {
			p.record("goals", "goal "+g.ID+" has monthly", fmt.Sprintf("%v (%v)", oldRow.Evaluation.HasMonthlyNeeded, oldRow.Evaluation.MonthlyNeeded), fmt.Sprintf("%v (%v)", kRow.Monthly != nil, kRow.Monthly), "presence differs", "")
		}
		oldMissed := oldRow.Evaluation.State == goals.StateMissed
		kLate := kRow.Standing == kgoals.Late
		if oldMissed != kLate {
			wanted := ""
			if !g.TargetDate.IsZero() && dateutil.CalendarDayUTC(g.TargetDate).Equal(p.today) && oldMissed && !kLate {
				wanted = "W7"
			}
			p.record("goals", "goal "+g.ID+" missed/late standing", fmt.Sprintf("missed=%v (%s)", oldMissed, oldRow.Evaluation.State), fmt.Sprintf("late=%v (%s)", kLate, kRow.Standing), "standing differs", wanted)
		}
	}
}

// 6. Debt payoff (total owed, avalanche & snowball months and total interest).
func (p *parityChecker) compareDebtPayoff() {
	accts := p.oldApp.Accounts()
	txns := p.oldApp.Transactions()
	oldBals, err := ledger.BalancesThrough(accts, txns, p.now)
	if err != nil {
		return
	}
	kOldDebt, err := p.host.OldDebt.OldPage(p.t.Context())
	if err != nil {
		p.t.Fatalf("%s: kernel OldDebt.OldPage: %v", p.household, err)
	}
	kDebt, err := p.host.Debt.Page(p.t.Context(), debt.View{})
	if err != nil {
		p.t.Fatalf("%s: kernel Debt.Page: %v", p.household, err)
	}

	var oldDebtsRaw, oldDebtsStated []payoff.Debt
	var oldTotalOwedRaw, oldTotalOwedStated int64
	hasLegacySign := false
	for _, a := range accts {
		if a.Archived || a.ExcludeFromNetWorth {
			continue
		}
		bal, ok := oldBals[a.ID]
		if !ok {
			continue
		}
		if a.LiabilitySign == domain.LiabilityPositiveOwed {
			hasLegacySign = true
		}
		convRaw, err := p.rates.Convert(bal, p.rates.Base)
		if err != nil {
			continue
		}
		statedAmt := reconcile.Stated(bal.Amount, reconcile.ConventionFor(a))
		convStated, err := p.rates.Convert(money.New(statedAmt, a.Currency), p.rates.Base)
		if err != nil {
			continue
		}
		owedRaw := max(int64(0), -convRaw.Amount)
		owedStated := max(int64(0), -convStated.Amount)
		oldTotalOwedRaw += owedRaw
		oldTotalOwedStated += owedStated

		inPlan := a.Type != domain.TypeMortgage
		if a.IncludeInPayoff != nil {
			inPlan = *a.IncludeInPayoff
		}
		if !inPlan || a.InterestRateAPR == nil || a.MinPayment.Amount <= 0 {
			continue
		}
		minConv, err := p.rates.Convert(a.MinPayment.Abs(), p.rates.Base)
		if err != nil {
			continue
		}
		if owedRaw > 0 {
			oldDebtsRaw = append(oldDebtsRaw, payoff.Debt{
				ID: a.ID, Name: a.Name, Balance: owedRaw, AprPercent: *a.InterestRateAPR, MinPayment: minConv.Amount,
			})
		}
		if owedStated > 0 {
			oldDebtsStated = append(oldDebtsStated, payoff.Debt{
				ID: a.ID, Name: a.Name, Balance: owedStated, AprPercent: *a.InterestRateAPR, MinPayment: minConv.Amount,
			})
		}
	}

	if money.New(oldTotalOwedRaw, p.rates.Base) != kOldDebt.Owed.Amount {
		wanted := ""
		if hasLegacySign && money.New(oldTotalOwedStated, p.rates.Base) == kOldDebt.Owed.Amount {
			wanted = "W1"
		}
		p.cmpMoney("debt", "total owed", money.New(oldTotalOwedRaw, p.rates.Base), kOldDebt.Owed.Amount, wanted)
	}

	if len(oldDebtsRaw) > 0 && kDebt.Plan != nil {
		extra := kDebt.Plan.Edit.Extra.Amount
		// Read kernel's exact planned debt terms to verify whether any difference is purely W8 (Ahead/MoreMonths/Term/Escrow) or W1 (legacy sign).
		planned, err := kernel.Query(p.t.Context(), p.host.Kernel, func(r kernel.Reader) ([]kernelread.PlannedDebt, error) {
			d, err := kernelread.ReadDebts(r, p.now)
			if err != nil {
				return nil, err
			}
			return d.PlannedDebts()
		})
		var kPayoffDebts, converted []payoff.Debt
		hasRepayTerms, waits := false, false
		if err == nil {
			planned = slices.DeleteFunc(planned, func(pd kernelread.PlannedDebt) bool { return pd.Outside != kernelread.InPlan })
			for _, pd := range planned {
				for _, other := range planned {
					pd.Own.Starts = max(pd.Own.Starts, repay.Months(other.Terms.First, pd.Terms.First))
				}
				waits = waits || pd.Own.Starts > 0
				kPayoffDebts, converted = append(kPayoffDebts, pd.Own), append(converted, pd.InBase)
				if pd.InBase.Ahead != 0 || pd.InBase.Adds != 0 || pd.InBase.MoreMonths != 0 || pd.InBase.Term > 0 || pd.Account.MinPayment.Amount != pd.Terms.Payment {
					hasRepayTerms = true
				}
			}
		}

		saved := payoff.Avalanche
		if kDebt.Plan.Edit.By == debt.ByBalance {
			saved = payoff.Snowball
		}
		if target := payoff.Target(kPayoffDebts, saved); target >= 0 {
			kPayoffDebts[target].TakesExtra = true
		}
		// payments is how many payments the last debt of a plan takes (debt.OldOrder.Months).
		payments := func(plan payoff.Plan) (most int) {
			for _, d := range plan.Debts {
				most = max(most, d.Month)
			}
			return most
		}
		// ownCurrency reports whether a plan differs only because each debt is planned in its own currency.
		ownCurrency := func(old payoff.Plan, order debt.OldOrder, strat payoff.Strategy) bool {
			own, ownOK, ownErr := payoff.BuildPlanChecked(kPayoffDebts, extra, strat)
			first, firstOK, firstErr := payoff.BuildPlanChecked(converted, extra, strat)
			return ownErr == nil && ownOK && firstErr == nil && firstOK && payments(own) == order.Months && money.New(own.TotalInterest, p.rates.Base) == order.Interest &&
				first.Months == old.Months && first.TotalInterest == old.TotalInterest
		}
		checkStrategy := func(name string, strat payoff.Strategy, kOrder debt.OldOrder) {
			rawPlan, rawOK, rawErr := payoff.BuildPlanChecked(oldDebtsRaw, extra, strat)
			if rawErr != nil || !rawOK || !kOrder.Ends {
				return
			}
			if int64(rawPlan.Months) != int64(kOrder.Months) {
				wanted := ""
				if kPlan, kOK, kErr := payoff.BuildPlanChecked(kPayoffDebts, extra, strat); kErr == nil && kOK && payments(kPlan) == kOrder.Months {
					if waits {
						wanted = "W13"
					} else if hasLegacySign && !hasRepayTerms {
						wanted = "W1"
					} else if hasRepayTerms {
						wanted = "W8"
					} else if ownCurrency(rawPlan, kOrder, strat) {
						wanted = "W12"
					}
				}
				p.cmpInt("debt", name+" months", int64(rawPlan.Months), int64(kOrder.Months), wanted)
			}
			if money.New(rawPlan.TotalInterest, p.rates.Base) != kOrder.Interest {
				wanted := ""
				if stPlan, stOK, stErr := payoff.BuildPlanChecked(oldDebtsStated, extra, strat); stErr == nil && stOK && money.New(stPlan.TotalInterest, p.rates.Base) == kOrder.Interest && hasLegacySign {
					wanted = "W1"
				} else if kPlan, kOK, kErr := payoff.BuildPlanChecked(kPayoffDebts, extra, strat); kErr == nil && kOK && money.New(kPlan.TotalInterest, p.rates.Base) == kOrder.Interest && (waits || hasRepayTerms) {
					wanted = "W8"
					if waits {
						wanted = "W13"
					}
				} else if ownCurrency(rawPlan, kOrder, strat) {
					wanted = "W12"
				}
				p.cmpMoney("debt", name+" total interest", money.New(rawPlan.TotalInterest, p.rates.Base), kOrder.Interest, wanted)
			}
		}
		checkStrategy("avalanche", payoff.Avalanche, kOldDebt.Rate)
		checkStrategy("snowball", payoff.Snowball, kOldDebt.Balance)
	}
}

// paidLater reports whether the money that is entered for the days from tomorrow until a bill of a debt is due brings as much
// to the debt as the bill asks for.
func (p *parityChecker) paidLater(b bills.Bill) bool {
	brings := int64(0)
	for _, t := range p.oldApp.Transactions() {
		day := dateutil.CalendarDayUTC(t.Date)
		if t.AccountID == b.AccountID && t.Amount.IsPositive() && day.After(p.today) && !day.After(b.DueDate) && t.Amount.Currency == b.Amount.Currency {
			brings += t.Amount.Abs().Amount
		}
	}
	return brings >= b.Amount.Abs().Amount
}

// 7. Bills due (upcoming occurrences in next 30 days, totals, missing currencies).
func (p *parityChecker) compareBillsDue() {
	accts := p.oldApp.Accounts()
	recs := p.oldApp.Recurring()
	until := p.today.AddDate(0, 0, 30)

	oldOcc := bills.DedupeObligations(bills.OccurrencesWithin(accts, recs, p.now, until, currency.Rates{}), recs)
	var oldSum int64
	oldMissing := map[string]bool{}
	oldCount := 0
	for _, b := range oldOcc {
		if b.DueDate.Before(p.today) || b.DueDate.After(until) {
			continue
		}
		oldCount++
		conv, err := p.rates.Convert(b.Amount.Abs(), p.rates.Base)
		if err != nil {
			oldMissing[b.Amount.Currency] = true
			continue
		}
		oldSum += conv.Amount
	}

	kRec, err := p.host.Recurring.Page(p.t.Context(), recurring.View{From: p.today, To: until})
	if err != nil {
		p.t.Fatalf("%s: kernel Recurring.Page: %v", p.household, err)
	}
	var kSum int64
	kMissing := map[string]bool{}
	settledMissing := map[string]bool{}
	kCount := 0
	settledCount := 0
	var settledOrPartialSum int64
	// Index legacy occurrence amounts by (billID, dueDay) to measure exact partial-payment Rest reductions (W9).
	oldByKey := map[string]money.Money{}
	for _, b := range oldOcc {
		if b.DueDate.Before(p.today) || b.DueDate.After(until) {
			continue
		}
		oldByKey[b.AccountID+"|"+b.Named().Format(time.DateOnly)] = b.Amount.Abs()
	}
	listed := map[string]bool{}
	for _, d := range kRec.Agenda.Dues {
		listed[d.BillID+"|"+d.Named().Format(time.DateOnly)] = true
		if d.State == recurring.Nothing {
			d.Amount = oldByKey[d.BillID+"|"+d.Named().Format(time.DateOnly)].Neg()
		}
		if d.Amount.Amount >= 0 {
			continue
		}
		if d.State == recurring.Settled || d.State == recurring.Nothing {
			settledCount++
			if conv, err := p.rates.Convert(d.Amount.Abs(), p.rates.Base); err == nil {
				settledOrPartialSum += conv.Amount
			} else {
				settledMissing[d.Amount.Currency] = true
			}
			continue
		}
		if d.State != recurring.Open {
			continue
		}
		kCount++
		conv, err := p.rates.Convert(d.Amount.Abs(), p.rates.Base)
		if err != nil {
			kMissing[d.Amount.Currency] = true
			continue
		}
		kSum += conv.Amount
		if d.DebtID != "" {
			if full, ok := oldByKey[d.BillID+"|"+d.Named().Format(time.DateOnly)]; ok && full.Amount > d.Amount.Abs().Amount {
				// Each sum converts whole amounts, so the difference is one of two converted amounts too.
				if whole, err := p.rates.Convert(full, p.rates.Base); err == nil {
					settledOrPartialSum += whole.Amount - conv.Amount
				}
			}
		}
	}

	// A bill of a debt that is paid by then with money entered for an earlier day is that money in the list.
	for _, b := range oldOcc {
		if listed[b.AccountID+"|"+b.Named().Format(time.DateOnly)] || b.DueDate.Before(p.today) || b.DueDate.After(until) || !p.paidLater(b) {
			continue
		}
		settledCount++
		if conv, err := p.rates.Convert(b.Amount.Abs(), p.rates.Base); err == nil {
			settledOrPartialSum += conv.Amount
		}
	}

	if oldCount != kCount {
		wanted := ""
		if oldCount-settledCount == kCount {
			wanted = "W9"
		}
		p.cmpInt("bills", "open upcoming bill count (30d)", int64(oldCount), int64(kCount), wanted)
	}
	if oldSum != kSum {
		wanted := ""
		if oldSum-settledOrPartialSum == kSum {
			wanted = "W9"
		}
		p.cmpMoney("bills", "open upcoming bills total (30d)", money.New(oldSum, p.rates.Base), money.New(kSum, p.rates.Base), wanted)
	}
	var om, km, kmWithSettled []string
	for c := range oldMissing {
		om = append(om, c)
	}
	for c := range kMissing {
		km = append(km, c)
	}
	combined := map[string]bool{}
	for c := range kMissing {
		combined[c] = true
	}
	for c := range settledMissing {
		combined[c] = true
	}
	for c := range combined {
		kmWithSettled = append(kmWithSettled, c)
	}
	slices.Sort(om)
	slices.Sort(km)
	slices.Sort(kmWithSettled)
	wantedMissing := ""
	if !slices.Equal(om, km) && slices.Equal(om, kmWithSettled) {
		wantedMissing = "W9"
	}
	p.cmpStrings("bills", "upcoming bills missing currencies", om, km, wantedMissing)
}

// 8. Reports (YTD totals).
func (p *parityChecker) compareReports() {
	txns := p.oldApp.Transactions()
	links := p.oldApp.TxnLinks()
	netted := budgeting.NewNettedLedgerWithLater(txns, links)

	yearStart := time.Date(p.today.Year(), time.January, 1, 0, 0, 0, 0, time.UTC)
	todayEnd := p.today.AddDate(0, 0, 1)

	kYear, err := p.host.Reports.Page(p.t.Context(), kreports.View{
		Time: kreports.Time{Kind: kreports.Year, From: p.today},
	})
	if err != nil {
		p.t.Fatalf("%s: kernel Reports.Page(year): %v", p.household, err)
	}
	oldFlows, err := reports.IncomeExpenseSeriesFromLedger(netted, []time.Time{yearStart, todayEnd}, p.rates)
	if err == nil && len(oldFlows) == 1 {
		p.cmpMoney("reports", "YTD income", money.New(oldFlows[0].Income, p.rates.Base), kYear.In.Amount, "")
		p.cmpMoney("reports", "YTD spending", money.New(oldFlows[0].Expense, p.rates.Base), kYear.Out.Amount, "")
		p.cmpMoney("reports", "YTD kept/net", money.New(oldFlows[0].Income-oldFlows[0].Expense, p.rates.Base), kYear.Kept, "")
	}
}

// 9. Investments (account balances, holdings value/cost/gain).
func (p *parityChecker) compareInvestments() {
	allHoldings := p.oldApp.Holdings()
	accts := p.oldApp.Accounts()
	acctMap := map[string]domain.Account{}
	hasInv := false
	for _, a := range accts {
		acctMap[a.ID] = a
		if !a.Archived && (a.Type == domain.TypeInvestment || a.Type == domain.TypeRetirement || a.Type == domain.TypeCrypto) {
			hasInv = true
		}
	}
	if !hasInv && len(allHoldings) == 0 {
		return
	}
	kInv, err := p.host.OldInvestments.OldPage(p.t.Context(), investments.View{Months: 12, Adjustment: corrected})
	if err != nil {
		p.t.Fatalf("%s: kernel OldInvestments.OldPage: %v", p.household, err)
	}
	var oldInvested, oldCost, oldGain int64
	for _, h := range allHoldings {
		a, ok := acctMap[h.AccountID]
		if !ok || a.Archived || a.ExcludeFromNetWorth {
			continue
		}
		code, known := holdings.Currency(h.Currency, h.Entered, a.Currency, p.rates.First())
		if !known {
			continue
		}
		pos, err := holdings.Read(h, code, p.rates.TwoDecimals)
		if err != nil {
			continue
		}
		if val, priced, err := pos.Value(); err == nil && priced {
			if cv, err := p.rates.Convert(val, p.rates.Base); err == nil {
				oldInvested += cv.Amount
			}
		}
		if pos.Cost != nil {
			if cc, err := p.rates.Convert(money.New(*pos.Cost, pos.Currency), p.rates.Base); err == nil {
				oldCost += cc.Amount
			}
		}
		if g, okG, err := pos.Gain(); err == nil && okG {
			if cg, err := p.rates.Convert(g, p.rates.Base); err == nil {
				oldGain += cg.Amount
			}
		}
	}
	p.cmpMoney("investments", "total holdings value", money.New(oldInvested, p.rates.Base), kInv.Invested.Amount, "")
	p.cmpMoney("investments", "total holdings cost", money.New(oldCost, p.rates.Base), kInv.Cost.Amount, "")
	if kInv.Opening.Way == investments.Up || kInv.Opening.Way == investments.Down || kInv.Opening.Way == investments.Same {
		kSignedGain := kInv.Opening.Gain.Amount.Amount
		if kInv.Opening.Way == investments.Down {
			kSignedGain = -kSignedGain
		}
		p.cmpMoney("investments", "total unrealized gain", money.New(oldGain, p.rates.Base), money.New(kSignedGain, p.rates.Base), "")
	}
}

// 10. Tax (Schedule C deductibles, realized capital gains, quarterly estimate).
func (p *parityChecker) compareTax() {
	year := p.today.Year()
	from := time.Date(year, time.January, 1, 0, 0, 0, 0, time.UTC)
	to := from.AddDate(1, 0, 0)
	until := p.today.AddDate(0, 0, 1)

	kTax, err := p.host.Reports.Tax(p.t.Context(), year)
	if err != nil {
		p.t.Fatalf("%s: kernel Reports.Tax(%d): %v", p.household, year, err)
	}

	// Old Schedule C (MUST match kernel Reports.Tax to the cent!).
	oldSched, err := schedulec.Group(schedulec.Input{
		Transactions: p.oldApp.Transactions(),
		Links:        p.oldApp.TxnLinks(),
		Categories:   p.oldApp.Categories(),
		From:         from,
		To:           until,
		Rates:        p.rates,
	})
	if err != nil {
		p.t.Fatalf("%s: old schedulec.Group: %v", p.household, err)
	}
	oldDedTotal := oldSched.Total + oldSched.UnassignedMinor
	p.cmpMoney("tax", "deductible spending total", money.New(oldDedTotal, p.rates.Base), kTax.Deductible.Amount, "")
	p.cmpStrings("tax", "deductible missing currencies", oldSched.NoRate, kTax.Deductible.Missing, "")

	// Old taxgather.NetIncomeWithLinks vs kernel deductible (may differ by <= 1 minor unit per FX split -> W5).
	oldNI, oldNIErr := taxgather.NetIncomeWithLinks(taxgather.NetIncomeInput{
		Transactions: p.oldApp.Transactions(),
		Categories:   p.oldApp.Categories(),
		Links:        p.oldApp.TxnLinks(),
		Year:         year,
		From:         from,
		To:           until,
		Rates:        p.rates,
	})
	if oldNIErr == nil && money.New(oldNI.DeductibleMinor, p.rates.Base) != kTax.Deductible.Amount {
		var fxSplits int64
		for _, t := range p.oldApp.Transactions() {
			if t.HasSplits() && t.Amount.Currency != p.rates.Base && dateutil.InRange(t.Date, from, until) {
				fxSplits++
			}
		}
		wanted := ""
		if fxSplits > 0 && abs64(oldNI.DeductibleMinor-kTax.Deductible.Amount.Amount) <= fxSplits {
			wanted = "W5"
		}
		p.cmpMoney("tax", "taxgather deductible vs kernel", money.New(oldNI.DeductibleMinor, p.rates.Base), kTax.Deductible.Amount, wanted)
	}

	// Old Capital Gains (MUST match kernel Reports.Tax.Sales to the cent!).
	acctCurs := map[string]string{}
	for _, a := range p.oldApp.Accounts() {
		acctCurs[a.ID] = a.Currency
	}
	oldCG, err := capgains.Gather(p.oldApp.RealizedSales(), capgains.Books{Rates: p.rates, Accounts: acctCurs}, from, to)
	if err != nil {
		p.t.Fatalf("%s: old capgains.Gather: %v", p.household, err)
	}
	if len(oldCG.Sales) > 0 || kTax.Sales != nil {
		if kTax.Sales == nil {
			p.record("tax", "realized sales presence", fmt.Sprintf("%d sales", len(oldCG.Sales)), "nil", "missing", "")
		} else {
			p.cmpMoney("tax", "short-term capital gain", money.New(oldCG.ShortTermMinor, p.rates.Base), kTax.Sales.ShortGain, "")
			p.cmpMoney("tax", "long-term capital gain", money.New(oldCG.LongTermMinor, p.rates.Base), kTax.Sales.LongGain, "")
			p.cmpStrings("tax", "capital gains missing currencies", oldCG.Missing, kTax.Sales.Missing, "")
		}
	}

	// Quarterly tax estimate (esttax.ForPercent vs kernel Reports.Tax.Estimate) when configured.
	if kTax.Estimate != nil && kTax.Draft.Rate != nil && p.rates.Base == "USD" && oldNIErr == nil {
		var lastTax, lastIncome *int64
		if kTax.Draft.LastTax != nil {
			v := kTax.Draft.LastTax.Amount
			lastTax = &v
		}
		if kTax.Draft.LastIncome != nil {
			v := kTax.Draft.LastIncome.Amount
			lastIncome = &v
		}
		var sent int64
		for _, s := range kTax.Draft.Sent {
			if s != nil {
				sent += s.Amount
			}
		}
		oldEst, err := esttax.ForPercent(float64(*kTax.Draft.Rate)/100.0, esttax.Inputs{
			Year: year, Net: oldNI.NetMinor, LastTax: lastTax, LastIncome: lastIncome,
			Separate: kTax.Draft.Separate, Sent: sent, Today: p.today,
		})
		if err == nil {
			wanted := ""
			// W10: When oldNI includes income outside TaxDraft.IncomeCategoryIDs, verify esttax with kernel's selected income reconciles exactly.
			if oldNI.IncomeMinor != kTax.Estimate.Income.Amount {
				selectedNet := kTax.Estimate.Income.Amount - oldNI.DeductibleMinor
				if adjEst, err := esttax.ForPercent(float64(*kTax.Draft.Rate)/100.0, esttax.Inputs{
					Year: year, Net: selectedNet, LastTax: lastTax, LastIncome: lastIncome,
					Separate: kTax.Draft.Separate, Sent: sent, Today: p.today,
				}); err == nil && money.New(adjEst.Tax, "USD") == kTax.Estimate.YearTax {
					wanted = "W10"
				}
			}
			p.cmpMoney("tax", "estimated annual tax", money.New(oldEst.Tax, "USD"), kTax.Estimate.YearTax, wanted)
			if oldEst.Safe != nil && kTax.Estimate.Safe != nil {
				p.cmpMoney("tax", "estimated safe harbor", money.New(*oldEst.Safe, "USD"), *kTax.Estimate.Safe, "")
			}
			p.cmpMoney("tax", "estimated payment due now", money.New(max(0, oldEst.Now), "USD"), kTax.Estimate.Due, wanted)
		}
	}
}

// 11. Conversions (exact rational FX rates, zero-decimal JPY, missing-rate error contract, timezone day).
func (p *parityChecker) compareConversions() {
	for code := range p.rates.Rates {
		sample := money.New(12345, code)
		a, errA := p.rates.ToBase(sample)
		b, errB := p.rates.Convert(sample, p.rates.Base)
		if (errA != nil) != (errB != nil) || a != b {
			p.record("conversions", "ToBase vs Convert "+code, fmt.Sprintf("%v (%v)", a, errA), fmt.Sprintf("%v (%v)", b, errB), "conversion mismatch", "")
		}
	}
	if _, ok := p.rates.Rates["CHF"]; !ok && p.rates.Base != "CHF" {
		if got, err := p.rates.ToBase(money.New(100_00, "CHF")); err == nil {
			p.record("conversions", "unrated CHF fallback", "error", got.String(), "silent fallback", "")
		}
	}
	kHome, err := p.host.Dashboard.Page(p.t.Context(), dashboard.View{})
	if err == nil {
		oldDay := dateutil.CalendarDayUTC(p.now)
		if !oldDay.Equal(kHome.Today) {
			p.record("conversions", "calendar today", oldDay.Format(time.DateOnly), kHome.Today.Format(time.DateOnly), "day differs", "")
		}
	}
}
