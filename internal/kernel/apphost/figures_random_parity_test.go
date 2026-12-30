// SPDX-License-Identifier: MIT

package apphost_test

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountedit"
	"github.com/monstercameron/CashFlux/internal/accountkind"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/kernel/networth"
	"github.com/monstercameron/CashFlux/internal/kernel/reports"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/kernel/studio"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/widgetcfg"
)

// TestRandomHouseholds_PagesAndStudioFiguresAgree opens seeded random households
// exercising multi-currency (including an unrated currency), archived and left-out
// accounts, locked savings, credit lines, splits with per-line members, linked and
// unlinked money back, and future-dated payments/refunds, then compares every shared
// figure across Home, Reports, Transactions, Categories, Accounts, Net Worth, Budgets,
// and Studio — both for the whole household and for each member.
func TestRandomHouseholds_PagesAndStudioFiguresAgree(t *testing.T) {
	t.Parallel()
	seeds := []uint64{20261227, 42, 1337, 99991, 777777, 314159}
	for _, seed := range seeds {
		t.Run(fmt.Sprintf("seed_%d", seed), func(t *testing.T) {
			t.Logf("random seed = %d", seed)
			e := buildRandomFigureHousehold(t, seed)
			checkRandomIntegrity(t, e, seed)
			checkHouseholdOnlyParity(t, e, seed)
			for _, memberID := range []string{"", "m-alice", "m-bob"} {
				checkMemberAndStudioParity(t, e, seed, memberID)
			}
		})
	}
}

func buildRandomFigureHousehold(t *testing.T, seed uint64) *figEnv {
	t.Helper()
	rng := rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15))
	clocks := []time.Time{
		time.Date(2026, time.March, 20, 23, 30, 0, 0, time.FixedZone("EST", -5*3600)),
		time.Date(2026, time.April, 18, 12, 0, 0, 0, time.UTC),
		time.Date(2026, time.July, 25, 18, 0, 0, 0, time.UTC),
		time.Date(2026, time.December, 22, 15, 0, 0, 0, time.UTC),
	}
	now := clocks[rng.IntN(len(clocks))]
	e := newFigEnv(t, now)
	today := dateutil.CalendarDayUTC(now)

	// Rated currencies (2-dec EUR, 0-dec JPY, 3-dec KWD); CHF intentionally has no rate.
	for _, r := range [][2]string{{"EUR", "1.0837"}, {"JPY", "0.0067"}, {"KWD", "3.261"}} {
		if _, err := e.host.Settings.SetRate(e.ctx, settings.RateEdit{
			RateDraft: settings.RateDraft{Code: r[0], Worth: r[1], Day: today},
		}); err != nil {
			t.Fatalf("seed %d: SetRate %s: %v", seed, r[0], err)
		}
	}

	for _, m := range []household.PersonDraft{
		{ID: "m-alice", Name: "Alice", Role: domain.RoleOwner},
		{ID: "m-bob", Name: "Bob", Role: domain.RoleAdmin},
	} {
		if _, err := e.host.Household.AddPerson(e.ctx, m); err != nil {
			t.Fatalf("seed %d: AddPerson: %v", seed, err)
		}
	}

	// Accounts covering every kind, currency, lock, archive, and exclusion.
	e.addAccount("a-alice-chk", "Alice Checking", domain.TypeChecking, "USD", int64(rng.IntN(4000)+2000)*100, "m-alice")
	e.addAccount("a-bob-eur", "Bob Euro", domain.TypeChecking, "EUR", int64(rng.IntN(2000)+500)*100, "m-bob")
	e.addAccount("a-joint", "Joint Checking", domain.TypeChecking, "USD", int64(rng.IntN(5000)+3000)*100, domain.GroupOwnerID)
	e.addAccount("a-chf-sav", "Swiss Vault", domain.TypeSavings, "CHF", int64(rng.IntN(3000)+500)*100, domain.GroupOwnerID)
	e.addAccount("a-cc", "Joint Visa", domain.TypeCreditCard, "USD", -int64(rng.IntN(800)+100)*100, domain.GroupOwnerID)
	e.addAccount("a-loc", "Alice Credit Line", domain.TypeLineOfCredit, "USD", -int64(rng.IntN(600)+100)*100, "m-alice")
	e.addAccount("a-inv", "Tokyo Broker", domain.TypeInvestment, "JPY", int64(rng.IntN(50000)+10000), domain.GroupOwnerID)
	e.addAccount("a-prop", "Kuwait Plot", domain.TypeProperty, "KWD", int64(rng.IntN(5000)+1000)*1000, domain.GroupOwnerID)
	e.addAccount("a-alice-old", "Alice Old Card", domain.TypeCreditCard, "USD", -150_00, "m-alice")
	e.addAccount("a-leftout", "Side Stash", domain.TypeSavings, "USD", 7500_00, domain.GroupOwnerID)

	// Locked savings / CD (LockUntil in the future).
	if _, err := e.host.Accounts.Add(e.ctx, accounts.Draft{
		ID: "a-cd",
		Details: accountedit.Details{
			Name: "Locked CD", Type: domain.TypeSavings, Currency: "USD",
			OwnerID: domain.GroupOwnerID, LockUntil: today.AddDate(1, 0, 0),
		},
		Start: &accounts.Start{Amount: *figUSD(int64(rng.IntN(4000)+1000) * 100)},
	}); err != nil {
		t.Fatalf("seed %d: Accounts.Add(CD): %v", seed, err)
	}
	// Mark a-leftout excluded from net worth.
	if f, err := e.host.Accounts.Form(e.ctx, "a-leftout"); err == nil {
		f.Details.ExcludeNetWorth = true
		if _, err := e.host.Accounts.Edit(e.ctx, accounts.Edit{Draft: accounts.Draft{ID: "a-leftout", Details: f.Details}, Stamp: f.Stamp}); err != nil {
			t.Fatalf("seed %d: exclude a-leftout: %v", seed, err)
		}
	}
	// On even seeds, also add an overdrawn checking account.
	if seed%2 == 0 {
		e.addAccount("a-overdrawn", "Overdrawn Bank", domain.TypeChecking, "USD", -125_00, domain.GroupOwnerID)
	}

	// Set a household amount-to-keep on odd seeds (must count for household, never for one member).
	if seed%2 == 1 {
		if _, err := e.host.Recurring.SetKeep(e.ctx, *figUSD(500_00)); err != nil {
			t.Fatalf("seed %d: Recurring.SetKeep: %v", seed, err)
		}
	}

	e.addCategory("c-food", "Food", categories.Spending, "")
	e.addCategory("c-dining", "Dining", categories.Spending, "c-food")
	e.addCategory("c-home", "Home", categories.Spending, "")
	e.addCategory("c-sal", "Salary", categories.Income, "")

	if _, err := e.host.Budgets.Add(e.ctx, budgets.Draft{
		ID: "b-food", Name: "Food", OwnerID: budgets.Shared, CategoryIDs: []string{"c-food"},
		Amount: *figUSD(1500_00), Period: budgets.Monthly,
	}); err != nil {
		t.Fatalf("seed %d: Budgets.Add(shared): %v", seed, err)
	}
	if _, err := e.host.Budgets.Add(e.ctx, budgets.Draft{
		ID: "b-alice-home", Name: "Alice Home", OwnerID: "m-alice", CategoryIDs: []string{"c-home"},
		Amount: *figUSD(800_00), Period: budgets.Monthly,
	}); err != nil {
		t.Fatalf("seed %d: Budgets.Add(alice): %v", seed, err)
	}

	acctPool := []struct {
		id  string
		cur string
	}{
		{"a-alice-chk", "USD"}, {"a-bob-eur", "EUR"}, {"a-joint", "USD"},
		{"a-chf-sav", "CHF"}, {"a-cc", "USD"}, {"a-loc", "USD"},
		{"a-alice-old", "USD"}, {"a-leftout", "USD"},
	}
	memberChoices := [][]string{nil, {"m-alice"}, {"m-bob"}, {"m-alice", "m-bob"}}
	payees := []string{"Market", "Cafe", "Hardware", "Bookshop", "Bistro", "Grocery"}

	var usdExpenses []struct {
		id, acct string
		amt      int64
	}
	for i := range 48 {
		ap := acctPool[rng.IntN(len(acctPool))]
		offset := rng.IntN(75) - 60 // covers prior 2 months, this month, and up to +14 days ahead
		d := today.AddDate(0, 0, offset)
		amt := int64(rng.IntN(15000) + 500)
		comesIn := rng.IntN(4) == 0
		mb := comesIn && rng.IntN(2) == 0
		cat := "c-food"
		if comesIn && !mb {
			cat = "c-sal"
		} else if rng.IntN(3) == 0 {
			cat = "c-dining"
		} else if rng.IntN(3) == 0 {
			cat = "c-home"
		}
		tid := fmt.Sprintf("tx-%d", i)
		e.addTxn(transactions.Draft{
			ID: tid, AccountID: ap.id, Day: d, Payee: payees[rng.IntN(len(payees))],
			CategoryID: cat, Amount: figMoney(amt, ap.cur), ComesIn: comesIn, MoneyBack: mb,
			MemberIDs: memberChoices[rng.IntN(len(memberChoices))],
			LeftOut:   rng.IntN(12) == 0,
		})
		if !comesIn && ap.cur == "USD" && !d.After(today) && amt >= 4000 {
			usdExpenses = append(usdExpenses, struct {
				id, acct string
				amt      int64
			}{tid, ap.id, amt})
		}
		// Add splits with per-line members on some expenses.
		if !comesIn && rng.IntN(5) == 0 && amt >= 100 {
			p1 := amt / 2
			if _, err := e.host.Transactions.Split(e.ctx, transactions.Split{
				Ref: e.refOf(tid),
				Lines: []transactions.SplitLine{
					{CategoryID: "c-food", Amount: figMoney(p1, ap.cur), MemberID: "m-alice"},
					{CategoryID: "c-home", MemberID: "m-bob"},
				},
			}); err != nil {
				t.Fatalf("seed %d: Split(%s): %v", seed, tid, err)
			}
		}
	}

	// Add explicit linked refunds: one past, one future-dated (after today), one excluded from reports.
	if len(usdExpenses) >= 3 {
		// 1. Past linked refund
		p0 := usdExpenses[0]
		e.addTxn(transactions.Draft{
			ID: "tx-ref-past", AccountID: p0.acct, Day: today, Payee: "Market",
			CategoryID: "c-food", Amount: figUSD(p0.amt / 2), ComesIn: true,
		})
		if _, err := e.host.Transactions.Link(e.ctx, transactions.Link{
			Transaction: e.refOf("tx-ref-past"), Kind: transactions.LinkRefund, RecordID: p0.id,
		}); err != nil {
			t.Fatalf("seed %d: Link past refund: %v", seed, err)
		}
		// 2. Future-dated linked refund (after today — must not lower purchase yet)
		p1 := usdExpenses[1]
		e.addTxn(transactions.Draft{
			ID: "tx-ref-future", AccountID: p1.acct, Day: today.AddDate(0, 0, 5), Payee: "Market",
			CategoryID: "c-food", Amount: figUSD(p1.amt / 2), ComesIn: true,
		})
		if _, err := e.host.Transactions.Link(e.ctx, transactions.Link{
			Transaction: e.refOf("tx-ref-future"), Kind: transactions.LinkRefund, RecordID: p1.id,
		}); err != nil {
			t.Fatalf("seed %d: Link future refund: %v", seed, err)
		}
		// 3. Report-excluded linked refund (must lower nothing)
		p2 := usdExpenses[2]
		e.addTxn(transactions.Draft{
			ID: "tx-ref-excl", AccountID: p2.acct, Day: today, Payee: "Market",
			CategoryID: "c-food", Amount: figUSD(p2.amt / 2), ComesIn: true, LeftOut: true,
		})
		if _, err := e.host.Transactions.Link(e.ctx, transactions.Link{
			Transaction: e.refOf("tx-ref-excl"), Kind: transactions.LinkRefund, RecordID: p2.id,
		}); err != nil {
			t.Fatalf("seed %d: Link excluded refund: %v", seed, err)
		}
	}

	// Transfers (same currency & cross currency).
	if _, err := e.host.Accounts.Transfer(e.ctx, accounts.Transfer{
		ID: "tr-usd", FromAccountID: "a-joint", ToAccountID: "a-alice-chk",
		Amount: *figUSD(200_00), Day: today.AddDate(0, 0, -2), Description: "Move",
	}); err != nil {
		t.Fatalf("seed %d: Transfer usd: %v", seed, err)
	}
	if _, err := e.host.Accounts.Transfer(e.ctx, accounts.Transfer{
		ID: "tr-fx", FromAccountID: "a-joint", ToAccountID: "a-bob-eur",
		Amount: *figUSD(108_37), Received: figMoney(100_00, "EUR"),
		Day: today.AddDate(0, 0, -4), Description: "Wire",
	}); err != nil {
		t.Fatalf("seed %d: Transfer fx: %v", seed, err)
	}

	// Archive Alice's old card after transactions are booked on it.
	if _, err := e.host.Accounts.SetArchived(e.ctx, "a-alice-old", true); err != nil {
		t.Fatalf("seed %d: SetArchived: %v", seed, err)
	}

	return e
}

func checkRandomIntegrity(t *testing.T, e *figEnv, seed uint64) {
	t.Helper()
	s := e.app.Store()
	accts, _ := s.ListAccounts()
	txns, _ := s.ListTransactions()
	buds, _ := s.ListBudgets()
	gls, _ := s.ListGoals()
	recs, _ := s.ListRecurring()
	links, _ := s.ListTxnLinks()
	st, _ := s.GetSettings()
	findings := integrity.Run(integrity.Input{
		Accounts: accts, Transactions: txns, Budgets: buds, Goals: gls,
		Recurring: recs, Links: links, Rates: st.RatesIn(st.BaseCurrency),
		Today: dateutil.CalendarDayUTC(e.now),
	})
	for _, f := range findings {
		if f.Severity == integrity.SevWarning {
			t.Errorf("seed %d: integrity warning: %+v", seed, f)
		}
	}
}

func checkHouseholdOnlyParity(t *testing.T, e *figEnv, seed uint64) {
	t.Helper()
	nw, err := e.host.NetWorth.Page(e.ctx, networth.View{})
	if err != nil {
		t.Fatalf("seed %d: NetWorth.Page: %v", seed, err)
	}
	ap, err := e.host.Accounts.Page(e.ctx, accounts.View{})
	if err != nil {
		t.Fatalf("seed %d: Accounts.Page: %v", seed, err)
	}
	catp, err := e.host.Categories.Page(e.ctx, categories.View{})
	if err != nil {
		t.Fatalf("seed %d: Categories.Page: %v", seed, err)
	}
	rep12, err := e.host.Reports.Page(e.ctx, reports.View{Time: reports.Time{Kind: reports.Months, Months: 12}})
	if err != nil {
		t.Fatalf("seed %d: Reports.Page(12m): %v", seed, err)
	}
	dash, err := e.host.Dashboard.Page(e.ctx, dashboard.View{Tiles: map[string]widgetcfg.Config{dashboard.TileWorth: {}}})
	if err != nil {
		t.Fatalf("seed %d: Dashboard.Page: %v", seed, err)
	}

	// Net Worth vs Home Worth vs Accounts
	assertTotalEq(t, fmt.Sprintf("seed %d household NetWorth.Net vs Home", seed), nw.Net, dash.Tiles.Worth.Net)
	if nw.Own.Total.Amount != ap.Opening.Owned.Amount {
		t.Errorf("seed %d household NetWorth.Own (%v) != Accounts.Owned (%v)", seed, nw.Own.Total.Amount, ap.Opening.Owned.Amount)
	}
	if nw.Owe.Total.Amount != ap.Opening.Owed.Amount {
		t.Errorf("seed %d household NetWorth.Owe (%v) != Accounts.Owed (%v)", seed, nw.Owe.Total.Amount, ap.Opening.Owed.Amount)
	}
	if nw.Reserve.Cash != ap.Opening.Cash.Amount {
		t.Errorf("seed %d: NetWorth.Reserve.Cash (%v) != Accounts.Opening.Cash (%v)", seed, nw.Reserve.Cash, ap.Opening.Cash.Amount)
	}
	// Reserve.Missing must name unrated CHF cash account.
	if !slices.Contains(nw.Reserve.Missing, "CHF") {
		t.Errorf("seed %d: NetWorth.Reserve.Missing = %v, want CHF included", seed, nw.Reserve.Missing)
	}
	// Net Worth bridge ties out.
	var stepSum int64
	for _, st := range nw.Steps {
		stepSum += st.Amount.Amount
	}
	if nw.Start.Amount+stepSum != nw.Net.Amount.Amount {
		t.Errorf("seed %d: NetWorth bridge Start(%d)+Steps(%d) != Net(%d)", seed, nw.Start.Amount, stepSum, nw.Net.Amount.Amount)
	}
	// Net Worth asset buckets vs Studio networth_*
	nwPart := func(side networth.Side, k accountkind.Kind) int64 {
		for _, p := range side.Parts {
			if p.Kind == k {
				return p.Amount.Amount
			}
		}
		return 0
	}
	if got := nwPart(nw.Owe, accountkind.Cards); got != ap.Opening.Cards.Amount.Amount {
		t.Errorf("seed %d: NetWorth Owe cards (%d) != Accounts Opening.Cards (%d)", seed, got, ap.Opening.Cards.Amount.Amount)
	}
	studioVal := func(name string) studio.FigureDetails {
		fig, err := e.host.Studio.Figure(e.ctx, name)
		if err != nil {
			t.Fatalf("seed %d: Studio.Figure(%s): %v", seed, name, err)
		}
		return fig
	}
	if fig := studioVal("networth_cash"); fig.Value == nil || fig.Value.Money.Amount != nwPart(nw.Own, accountkind.Cash) {
		t.Errorf("seed %d: Studio networth_cash (%+v) != NetWorth cash (%d)", seed, fig.Value, nwPart(nw.Own, accountkind.Cash))
	}
	if fig := studioVal("networth_invested"); fig.Value == nil || fig.Value.Money.Amount != nwPart(nw.Own, accountkind.Invested) {
		t.Errorf("seed %d: Studio networth_invested (%+v) != NetWorth invested (%d)", seed, fig.Value, nwPart(nw.Own, accountkind.Invested))
	}
	if fig := studioVal("networth_property"); fig.Value == nil || fig.Value.Money.Amount != nwPart(nw.Own, accountkind.Property) {
		t.Errorf("seed %d: Studio networth_property (%+v) != NetWorth property (%d)", seed, fig.Value, nwPart(nw.Own, accountkind.Property))
	}
	var bucketSum int64
	for _, n := range []string{"networth_cash", "networth_invested", "networth_property", "networth_other_assets"} {
		bucketSum += studioVal(n).Value.Money.Amount
	}
	if bucketSum != nw.Own.Total.Amount.Amount {
		t.Errorf("seed %d: sum(Studio networth_* buckets) = %d != NetWorth Own.Total (%d)", seed, bucketSum, nw.Own.Total.Amount.Amount)
	}

	// Categories 12m vs Reports 12m (both spending and income, including missing currencies).
	assertTotalEq(t, fmt.Sprintf("seed %d Categories 12m Spending vs Reports 12m Out", seed), catp.Spending.Total, rep12.Out)
	assertTotalEq(t, fmt.Sprintf("seed %d Categories 12m Income vs Reports 12m In", seed), catp.Income.Total, rep12.In)

	// Budgets vs Studio budget_*_spent / _limit.
	bp, err := e.host.Budgets.Page(e.ctx, budgets.View{})
	if err != nil {
		t.Fatalf("seed %d: Budgets.Page: %v", seed, err)
	}
	for _, line := range bp.Budgets {
		var prefix string
		switch line.ID {
		case "b-food":
			prefix = "budget_food_"
		case "b-alice-home":
			prefix = "budget_alice_home_"
		default:
			continue
		}
		fSpent := studioVal(prefix + "spent")
		fLim := studioVal(prefix + "limit")
		if line.State == budgets.Unavailable {
			if !slices.Equal(fSpent.Missing, line.Missing) {
				t.Errorf("seed %d: unavailable Studio %sspent missing=%v, want Budgets.Page missing=%v", seed, prefix, fSpent.Missing, line.Missing)
			}
			continue
		}
		if fSpent.Value == nil || fSpent.Value.Money != line.Spent {
			t.Errorf("seed %d: Studio %sspent = %+v, want Budgets.Page %v", seed, prefix, fSpent.Value, line.Spent)
		}
		if fLim.Value == nil || fLim.Value.Money != line.Limit {
			t.Errorf("seed %d: Studio %slimit = %+v, want Budgets.Page %v", seed, prefix, fLim.Value, line.Limit)
		}
	}
}

func checkMemberAndStudioParity(t *testing.T, e *figEnv, seed uint64, memberID string) {
	t.Helper()
	who := memberID
	if who == "" {
		who = "household"
	}
	tag := fmt.Sprintf("seed %d [%s]", seed, who)
	today := dateutil.CalendarDayUTC(e.now)
	monthStart := dateutil.MonthStart(today)
	monthEnd := dateutil.AddMonths(monthStart, 1).AddDate(0, 0, -1)

	var memberIDs []string
	if memberID != "" {
		memberIDs = []string{memberID}
	}

	dash, err := e.host.Dashboard.Page(e.ctx, dashboard.View{
		MemberID: memberID,
		Tiles:    map[string]widgetcfg.Config{dashboard.TileMonth: {}, dashboard.TileWorth: {}},
	})
	if err != nil {
		t.Fatalf("%s: Dashboard.Page: %v", tag, err)
	}
	rep, err := e.host.Reports.Page(e.ctx, reports.View{
		Time:      reports.Time{Kind: reports.Month, From: monthStart},
		MemberIDs: memberIDs,
	})
	if err != nil {
		t.Fatalf("%s: Reports.Page: %v", tag, err)
	}
	repShop, err := e.host.Reports.Page(e.ctx, reports.View{
		Time:      reports.Time{Kind: reports.Month, From: monthStart},
		By:        reports.ByShop,
		MemberIDs: memberIDs,
	})
	if err != nil {
		t.Fatalf("%s: Reports.Page(ByShop): %v", tag, err)
	}
	txp, err := e.host.Transactions.Page(e.ctx, transactions.View{
		Time:      transactions.Time{Kind: transactions.ThisMonth},
		MemberIDs: memberIDs,
	})
	if err != nil {
		t.Fatalf("%s: Transactions.Page: %v", tag, err)
	}
	ap, err := e.host.Accounts.Page(e.ctx, accounts.View{MemberID: memberID})
	if err != nil {
		t.Fatalf("%s: Accounts.Page: %v", tag, err)
	}

	// Cross-page flow parity: Home == Reports == Transactions.
	assertTotalEq(t, tag+" Spending Home vs Reports", dash.Tiles.Month.Spending, rep.Out)
	txNetSpent := txp.Answer.Spent.Amount.Amount - txp.Answer.Back.Amount.Amount
	if txNetSpent != rep.Out.Amount.Amount {
		t.Errorf("%s: Transactions net spent (%d) != Reports.Out (%v)", tag, txNetSpent, rep.Out.Amount)
	}
	txOutMissing := slices.Compact(slices.Sorted(slices.Values(slices.Concat(txp.Answer.Spent.Missing, txp.Answer.Back.Missing))))
	if !slices.Equal(txOutMissing, rep.Out.Missing) {
		t.Errorf("%s: Transactions spent missing (%v) != Reports.Out.Missing (%v)", tag, txOutMissing, rep.Out.Missing)
	}
	assertTotalEq(t, tag+" Income Home vs Reports", dash.Tiles.Month.Income, rep.In)
	assertTotalEq(t, tag+" Income Transactions vs Reports", txp.Answer.In, rep.In)
	if dash.Tiles.Month.Net.Amount != rep.Kept {
		t.Errorf("%s: Home Net (%v) != Reports Kept (%v)", tag, dash.Tiles.Month.Net.Amount, rep.Kept)
	}

	// Cross-page balance parity: Home == Accounts.
	if dash.Tiles.Worth.Own.Amount != ap.Opening.Owned.Amount {
		t.Errorf("%s: Owned Home (%v) != Accounts (%v)", tag, dash.Tiles.Worth.Own.Amount, ap.Opening.Owned.Amount)
	}
	if dash.Tiles.Worth.Owe.Amount != ap.Opening.Owed.Amount {
		t.Errorf("%s: Owed Home (%v) != Accounts (%v)", tag, dash.Tiles.Worth.Owe.Amount, ap.Opening.Owed.Amount)
	}
	assertTotalEq(t, tag+" Cash Home vs Accounts", dash.Spendable.Cash, ap.Opening.Cash)
	assertTotalEq(t, tag+" CardsOwed Home vs Accounts", dash.Spendable.CardsOwed, ap.Opening.Cards)

	// Studio figures compared with their pages via Preview (supports both household and MemberID!).
	view := studio.View{From: monthStart, To: monthEnd, MemberID: memberID}
	studioPreview := func(formula string) studio.LineShown {
		shown, err := e.host.Studio.Preview(e.ctx, studio.Draft{
			ID: "custom:p-" + formula, Title: formula, Kind: studio.Figure, Time: studio.OnPage, Width: studio.Half,
			Lines: []studio.Line{{Formula: formula}},
		}, view)
		if err != nil {
			t.Fatalf("%s: Studio.Preview(%s): %v", tag, formula, err)
		}
		if len(shown.Lines) != 1 {
			t.Fatalf("%s: Studio.Preview(%s) returned %d lines", tag, formula, len(shown.Lines))
		}
		return shown.Lines[0]
	}

	checkMoneyFig := func(name string, want kernel.Total) {
		line := studioPreview(name)
		if line.Value.Money != want.Amount || !slices.Equal(line.Missing, want.Missing) {
			t.Errorf("%s: Studio %s = %v (missing %v), want %v (missing %v)",
				tag, name, line.Value.Money, line.Missing, want.Amount, want.Missing)
		}
	}
	checkCountFig := func(name string, want int) {
		line := studioPreview(name)
		if got := int(line.Value.Hundredths / 100); got != want {
			t.Errorf("%s: Studio %s = %d, want %d", tag, name, got, want)
		}
	}

	// Flow figures
	checkMoneyFig("expense", rep.Out)
	checkMoneyFig("assistant_spend_mtd", rep.Out)
	checkMoneyFig("income", rep.In)
	checkMoneyFig("cashflow_net", dash.Tiles.Month.Net)
	checkCountFig("income_count", dash.Tiles.Month.IncomeCount)
	checkCountFig("expense_count", dash.Tiles.Month.SpendingCount)

	// Balance & Spendable figures
	checkMoneyFig("net_worth", dash.Tiles.Worth.Net)
	checkMoneyFig("assets", ap.Opening.Owned)
	checkMoneyFig("liabilities", ap.Opening.Owed)
	checkMoneyFig("liquid_cash", dash.Spendable.Cash)
	checkMoneyFig("networth_cash", dash.Spendable.Cash)
	checkMoneyFig("overdrawn_cash", dash.Spendable.Overdrawn)
	checkMoneyFig("safe_to_spend", dash.Spendable.Left)
	checkMoneyFig("bills_due", kernel.Total{
		Amount:  dash.Spendable.BillsTotal,
		Missing: slices.Compact(slices.Sorted(slices.Values(slices.Concat(dash.Spendable.Bills.Missing, dash.Spendable.Late.Missing)))),
	})
	checkMoneyFig("aside_in_cash", dash.Spendable.Aside)
	checkMoneyFig("goal_needs", dash.Spendable.Goals)
	checkMoneyFig("planned_transfers", dash.Spendable.Planned)
	if line := studioPreview("kept_back"); line.Value.Money != dash.Spendable.Keep {
		t.Errorf("%s: Studio kept_back = %+v, want Home Spendable.Keep = %v", tag, line.Value, dash.Spendable.Keep)
	}
	if memberID != "" && dash.Spendable.Keep.Amount != 0 {
		t.Errorf("%s: member Home Spendable.Keep = %v, want 0", tag, dash.Spendable.Keep)
	}

	// Reports Rhythm & top payee vs Studio report_*
	checkCountFig("report_no_spend_days", rep.Rhythm.FreeDays)
	if avg := studioPreview("report_avg_expense"); avg.Value.Money != rep.Rhythm.Average {
		t.Errorf("%s: Studio report_avg_expense = %+v, want Reports Rhythm.Average = %v", tag, avg.Value, rep.Rhythm.Average)
	}
	if med := studioPreview("report_median_expense"); med.Value.Money != rep.Rhythm.Middle {
		t.Errorf("%s: Studio report_median_expense = %+v, want Reports Rhythm.Middle = %v", tag, med.Value, rep.Rhythm.Middle)
	}
	var wantTopShop money.Money
	wantTopShop = money.Zero("USD")
	for _, l := range repShop.Went.Lines {
		if l.Kind != reports.NoRate && l.Kind != reports.NoValue {
			if l.Amount.IsPositive() {
				wantTopShop = l.Amount
			}
			break
		}
	}
	if top := studioPreview("report_top_payee_spend"); top.Value.Money != wantTopShop || !slices.Equal(top.Missing, repShop.Went.Total.Missing) {
		t.Errorf("%s: Studio report_top_payee_spend = %+v (missing %v), want %v (missing %v)",
			tag, top.Value, top.Missing, wantTopShop, repShop.Went.Total.Missing)
	}

	// Studio Steps spending sum == Reports.Out (including missing currencies!).
	stepsShown, err := e.host.Studio.Preview(e.ctx, studio.Draft{
		ID: "custom:steps-spent", Title: "Spent", Kind: studio.Steps, Time: studio.OnPage, Width: studio.Half,
		Steps: []studio.Step{
			{ID: "s1", Kind: studio.Take, Of: studio.Transactions},
			{ID: "s2", Kind: studio.Keep, Column: "kind", Test: studio.Is, Value: "spending"},
			{ID: "s3", Kind: studio.AddUp, Column: "amount", Sum: studio.Added},
			{ID: "s4", Kind: studio.Show, As: studio.Figure},
		},
	}, view)
	if err != nil {
		t.Fatalf("%s: Studio.Preview(Steps): %v", tag, err)
	}
	if len(stepsShown.Lines) != 1 ||
		stepsShown.Lines[0].Value.Money != rep.Out.Amount || !slices.Equal(stepsShown.Lines[0].Missing, rep.Out.Missing) {
		t.Errorf("%s: Studio Steps spending = %+v (missing %v), want Reports.Out = %v (missing %v)",
			tag, stepsShown.Lines, stepsShown.Missing, rep.Out.Amount, rep.Out.Missing)
	}
}

func assertTotalEq(t *testing.T, label string, got, want kernel.Total) {
	t.Helper()
	if got.Amount != want.Amount || !slices.Equal(got.Missing, want.Missing) {
		t.Errorf("%s: got %v (missing %v), want %v (missing %v)",
			label, got.Amount, got.Missing, want.Amount, want.Missing)
	}
}
