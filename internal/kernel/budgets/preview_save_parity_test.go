// SPDX-License-Identifier: MIT

package budgets_test

import (
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

type parityEnv struct {
	name   string
	method budgets.Method
	cur    string
	unit   int64 // 1 for JPY (0 dec), 100 for USD (2 dec), 1000 for KWD (3 dec)
	pool   bool
}

func (e parityEnv) amt(whole int64) money.Money { return money.New(whole*e.unit, e.cur) }

// seedParityHousehold builds a multi-month household with a capped rollover budget + boost (food),
// a transfer-paid loan bill (transport), an overspent budget (dining), a boosted source (fun),
// a savings budget + account + goal (rainy), and an untracked category with history (coffee).
func seedParityHousehold(t *testing.T, env parityEnv) (*kerneltest.Fixture, budgets.API) {
	t.Helper()
	f := kerneltest.New(t)
	fxByBase := map[string]map[string]float64{
		"USD": {"EUR": 1.13, "JPY": 0.0067, "KWD": 3.25},
		"JPY": {"USD": 150, "EUR": 165, "KWD": 485},
		"KWD": {"USD": 0.308, "EUR": 0.348, "JPY": 0.00206},
	}
	if _, err := f.Do(t.Context(), kernel.Command{Name: "test.setup", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		if err := kernel.PutSettings(tx, settings.Settings{BaseCurrency: env.cur, BudgetMethodology: string(env.method), FXRates: currency.Quotes(fxByBase[env.cur])}); err != nil {
			return err
		}
		if env.pool {
			return kernel.SetValue(tx, kernel.SettingValues, "cashflux:prefs", `{"poolRollover":true}`)
		}
		return nil
	}}); err != nil {
		t.Fatal(err)
	}
	seedParityRecords(t, f, env)
	api := budgets.New(f.Kernel)
	if _, err := api.SetIncome(t.Context(), budgets.Income{Kind: budgets.FixedIncome, Fixed: env.amt(2000)}); err != nil {
		t.Fatal(err)
	}
	if env.method == budgets.Flex {
		if _, err := api.SetFlexAmount(t.Context(), budgets.FlexAmount{Amount: env.amt(800), ForGood: true}); err != nil {
			t.Fatal(err)
		}
	}
	return f, api
}

func seedParityRecords(t *testing.T, f *kerneltest.Fixture, env parityEnv) {
	t.Helper()
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense, CategoryClass: domain.ClassFlex},
		domain.Category{ID: "transport", Name: "Transport", Kind: domain.KindExpense, CategoryClass: domain.ClassFixed},
		domain.Category{ID: "dining", Name: "Dining", Kind: domain.KindExpense, CategoryClass: domain.ClassFlex},
		domain.Category{ID: "fun", Name: "Fun", Kind: domain.KindExpense, CategoryClass: domain.ClassFlex},
		domain.Category{ID: "rainy", Name: "Rainy", Kind: domain.KindExpense, CategoryClass: domain.ClassNonMonthly},
		domain.Category{ID: "coffee", Name: "Coffee", Kind: domain.KindExpense, CategoryClass: domain.ClassFlex},
	)
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: env.cur, OwnerID: budgets.Shared, OpeningBalance: env.amt(5000)},
		domain.Account{ID: "sav", Name: "Savings", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: env.cur, OwnerID: budgets.Shared, OpeningBalance: env.amt(1000), MonthlySavings: env.amt(100)},
		domain.Account{ID: "loan", Name: "Auto Loan", Class: domain.ClassLiability, Type: domain.TypeLoan, LiabilitySign: domain.LiabilityNegativeOwed, Currency: env.cur, OwnerID: budgets.Shared},
	)
	kerneltest.Seed(t, f, kernel.Goals,
		domain.Goal{ID: "g1", Name: "Emergency", OwnerID: budgets.Shared, Scope: domain.ScopeShared, AccountID: "sav", TargetAmount: env.amt(5000), CurrentAmount: env.amt(200)},
	)
	mk := func(id, cat string, whole int64) domain.Budget {
		return domain.Budget{
			ID: id, Name: id, CategoryID: cat, OwnerID: budgets.Shared, Scope: domain.ScopeShared,
			Period: domain.PeriodMonthly, Limit: env.amt(whole), EffectiveFrom: date(time.January, 1),
		}
	}
	food := mk("food", "food", 200)
	food.Rollover, food.RolloverCapPeriods, food.RolloverStart = true, 1, date(time.January, 1)
	food.PeriodBoosts = map[string]int64{"2026-02-01": 20 * env.unit, "2026-03-01": 30 * env.unit}
	food.PeriodTopups = map[string]int64{"2026-02-01": 20 * env.unit, "2026-03-01": 30 * env.unit}

	transport := mk("transport", "transport", 500)
	dining := mk("dining", "dining", 150)
	fun := mk("fun", "fun", 300)
	fun.PeriodBoosts = map[string]int64{"2026-03-01": -20 * env.unit}
	rainy := mk("rainy", "rainy", 100)
	rainy.Direction = domain.DirectionSave
	kerneltest.Seed(t, f, kernel.Budgets, food, transport, dining, fun, rainy)

	seedParityTransactions(t, f, env)
}

func seedParityTransactions(t *testing.T, f *kerneltest.Fixture, env parityEnv) {
	t.Helper()
	tx := func(id, cat string, d time.Time, whole int64) domain.Transaction {
		return domain.Transaction{ID: id, AccountID: "chk", CategoryID: cat, Date: d, Amount: money.New(-whole*env.unit, env.cur)}
	}
	kerneltest.Seed(t, f, kernel.Recurring, domain.Recurring{
		ID: "rec-car", Label: "Car payment", Amount: money.New(-400*env.unit, env.cur),
		Cadence: domain.CadenceMonthly, NextDue: date(time.February, 5), AccountID: "chk", CategoryID: "transport", Autopost: true,
	})
	kerneltest.Seed(t, f, kernel.Transactions,
		tx("feb-food", "food", date(time.February, 10), 50),
		tx("mar-dining", "dining", date(time.March, 6), 210),
		tx("mar-food", "food", date(time.March, 8), 80),
		tx("jan-coffee", "coffee", date(time.January, 12), 40),
		tx("feb-coffee", "coffee", date(time.February, 12), 40),
		domain.Transaction{ID: "tr-out", AccountID: "chk", TransferAccountID: "loan", Date: date(time.March, 5), Desc: "Car payment", Amount: money.New(-400*env.unit, env.cur), Source: domain.TxnSourceRecurring},
		domain.Transaction{ID: "tr-in", AccountID: "loan", TransferAccountID: "chk", Date: date(time.March, 5), Desc: "Car payment", Amount: env.amt(400), Source: domain.TxnSourceRecurring},
	)
	billsPaid(t, f)
}

func assertUndoExact(t *testing.T, f *kerneltest.Fixture, api budgets.API, rec kernel.Receipt, beforeDump map[string]map[string]string, beforePage budgets.Page, view budgets.View) {
	t.Helper()
	if _, err := f.Undo(t.Context(), rec); err != nil {
		t.Fatalf("Undo: %v", err)
	}
	if !reflect.DeepEqual(beforeDump, f.Store.Dump()) {
		t.Fatal("Undo did not restore exact store dump")
	}
	afterUndo := page(t, api, view)
	if !reflect.DeepEqual(beforePage, afterUndo) {
		t.Fatalf("Page after Undo differs from before:\nbefore=%+v\nafter=%+v", beforePage, afterUndo)
	}
}

func TestPreviewSavePageUndoParityAllMethods(t *testing.T) {
	envs := []parityEnv{
		{name: "zero-based/USD", method: budgets.ZeroBased, cur: "USD", unit: 100},
		{name: "zero-based/JPY", method: budgets.ZeroBased, cur: "JPY", unit: 1},
		{name: "zero-based/KWD", method: budgets.ZeroBased, cur: "KWD", unit: 1000},
		{name: "zero-based-pool/USD", method: budgets.ZeroBased, cur: "USD", unit: 100, pool: true},
		{name: "simple/USD", method: budgets.Simple, cur: "USD", unit: 100},
		{name: "simple/JPY", method: budgets.Simple, cur: "JPY", unit: 1},
		{name: "envelope/KWD", method: budgets.Envelope, cur: "KWD", unit: 1000},
		{name: "flex/USD", method: budgets.Flex, cur: "USD", unit: 100},
		{name: "flex/JPY", method: budgets.Flex, cur: "JPY", unit: 1},
	}
	for _, env := range envs {
		t.Run(env.name, func(t *testing.T) {
			t.Run("AdjustAll-this-period", func(t *testing.T) { checkAdjustParity(t, env, -2000, false) })
			t.Run("AdjustAll-for-good", func(t *testing.T) { checkAdjustParity(t, env, 1500, true) })
			t.Run("Cover-from-others", func(t *testing.T) { checkCoverParity(t, env) })
			t.Run("Proposal-SavePlan", func(t *testing.T) { checkProposalParity(t, env) })
			t.Run("Closing-CopyRaises", func(t *testing.T) { checkClosingCopyRaisesParity(t, env) })
			t.Run("Why-Release", func(t *testing.T) { checkWhyReleaseParity(t, env) })
			t.Run("SpreadSavings", func(t *testing.T) { checkSpreadParity(t, env) })
		})
	}
}

func checkAdjustParity(t *testing.T, env parityEnv, hundredths int, forGood bool) {
	f, api := seedParityHousehold(t, env)
	view := budgets.View{}
	beforeDump, beforePage := f.Store.Dump(), page(t, api, view)

	adj := budgets.Adjustment{Hundredths: hundredths, ForGood: forGood}
	prev, err := api.AdjustPreview(t.Context(), adj)
	if err != nil {
		t.Fatalf("AdjustPreview: %v", err)
	}
	adj.Stamps = prev.Stamps
	done, err := api.AdjustAll(t.Context(), adj)
	if err != nil {
		t.Fatalf("AdjustAll: %v", err)
	}
	afterPage := page(t, api, view)
	for _, ch := range prev.Changes {
		l := line(t, afterPage, ch.ID)
		if forGood {
			if l.Base != ch.After || form(t, api, ch.ID, time.Time{}).Amount != ch.After {
				t.Fatalf("%s forGood: preview After=%v, page Base=%v", ch.ID, ch.After, l.Base)
			}
		} else {
			if l.Limit != ch.After {
				t.Fatalf("%s this-period: preview After=%v, page Limit=%v (base=%v carry=%v raised=%v)",
					ch.ID, ch.After, l.Limit, l.Base, l.CarriedIn, l.Raised)
			}
		}
	}
	assertUndoExact(t, f, api, done.Receipt, beforeDump, beforePage, view)
}

func checkCoverParity(t *testing.T, env parityEnv) {
	f, api := seedParityHousehold(t, env)
	view := budgets.View{}
	beforeDump, beforePage := f.Store.Dump(), page(t, api, view)
	beforeByID := map[string]budgets.Line{}
	for _, l := range beforePage.Budgets {
		beforeByID[l.ID] = l
	}

	offer, err := api.CoverOffer(t.Context(), budgets.CoverAsk{To: map[string]money.Money{"dining": env.amt(60)}})
	if err != nil {
		t.Fatalf("CoverOffer: %v", err)
	}
	if offer.Total.Amount != env.amt(60) || !offer.Short.Amount.IsZero() {
		t.Fatalf("offer total=%v short=%v, want 60/0", offer.Total.Amount, offer.Short.Amount)
	}
	rec, err := api.Cover(t.Context(), budgets.Cover{Moves: offer.Moves})
	if err != nil {
		t.Fatalf("Cover: %v", err)
	}
	afterPage := page(t, api, view)
	for _, src := range offer.Sources {
		if !src.Gives.IsPositive() {
			continue
		}
		al := line(t, afterPage, src.ID)
		if al.Free != src.After {
			t.Fatalf("source %s: offer After=%v, page Free=%v", src.ID, src.After, al.Free)
		}
		if beforeByID[src.ID].Limit.Amount-al.Limit.Amount != src.Gives.Amount {
			t.Fatalf("source %s: limit drop=%d, offer Gives=%d",
				src.ID, beforeByID[src.ID].Limit.Amount-al.Limit.Amount, src.Gives.Amount)
		}
	}
	dl := line(t, afterPage, "dining")
	if dl.Limit.Amount-beforeByID["dining"].Limit.Amount != offer.Total.Amount.Amount {
		t.Fatalf("dest dining: limit gain=%d, offer Total=%d",
			dl.Limit.Amount-beforeByID["dining"].Limit.Amount, offer.Total.Amount.Amount)
	}
	if env.method == budgets.ZeroBased && !reflect.DeepEqual(beforePage.Unassigned, afterPage.Unassigned) {
		t.Fatalf("ZeroBased Unassigned changed on Cover: %v -> %v", beforePage.Unassigned, afterPage.Unassigned)
	}
	assertUndoExact(t, f, api, rec, beforeDump, beforePage, view)
}

func checkProposalParity(t *testing.T, env parityEnv) {
	f, api := seedParityHousehold(t, env)
	nextMonth := date(time.April, 1)
	nextView := budgets.View{From: nextMonth, To: date(time.April, 30)}
	beforeDump, beforePage := f.Store.Dump(), page(t, api, nextView)

	ask := budgets.PlanAsk{Day: nextMonth, Start: budgets.StartUsual, IncludeIDs: []string{"coffee"}}
	if env.method == budgets.ZeroBased {
		ask.RestID = "fun" // Plan every last unit to Unassigned == 0!
	}
	prop, err := api.Proposal(t.Context(), ask)
	if err != nil {
		t.Fatalf("Proposal: %v", err)
	}
	if env.method == budgets.ZeroBased && (prop.Unassigned == nil || !prop.Unassigned.IsZero()) {
		t.Fatalf("ZeroBased Proposal with RestID has Unassigned=%v, want 0", prop.Unassigned)
	}
	rec, err := api.SavePlan(t.Context(), prop.Plan)
	if err != nil {
		t.Fatalf("SavePlan: %v", err)
	}
	afterPage := page(t, api, nextView)
	if !reflect.DeepEqual(prop.Unassigned, afterPage.Unassigned) {
		t.Fatalf("Unassigned mismatch: proposal=%v, page=%v", prop.Unassigned, afterPage.Unassigned)
	}
	savedTotal := afterPage.Planned.Amount.Amount + afterPage.Saved.Amount.Amount
	if prop.Total.Amount.Amount != savedTotal {
		t.Fatalf("Total mismatch: proposal=%d, page Planned+Saved=%d", prop.Total.Amount.Amount, savedTotal)
	}
	for _, row := range prop.Rows {
		if !row.Included {
			continue
		}
		if !row.New {
			if got := line(t, afterPage, row.ID).Base; got != row.Amount {
				t.Fatalf("row %s: proposal Amount=%v, page Base=%v", row.ID, row.Amount, got)
			}
		}
	}
	assertUndoExact(t, f, api, rec, beforeDump, beforePage, nextView)
}

func checkClosingCopyRaisesParity(t *testing.T, env parityEnv) {
	f, api := seedParityHousehold(t, env)
	nextView := budgets.View{From: date(time.April, 1), To: date(time.April, 30)}
	beforeDump, beforeNext := f.Store.Dump(), page(t, api, nextView)
	beforeFood := line(t, beforeNext, "food")

	closing, err := api.Closing(t.Context(), date(time.March, 18), "")
	if err != nil {
		t.Fatalf("Closing: %v", err)
	}
	if len(closing.Raises) != 1 || closing.Raises[0].ID != "food" || closing.Raises[0].Amount != env.amt(30) {
		t.Fatalf("Closing.Raises = %+v, want food=%v", closing.Raises, env.amt(30))
	}
	rec, err := api.CopyRaises(t.Context(), date(time.March, 18), []string{"food"})
	if err != nil {
		t.Fatalf("CopyRaises: %v", err)
	}
	afterNext := page(t, api, nextView)
	afterFood := line(t, afterNext, "food")
	if afterFood.Raised != env.amt(30) || afterFood.Limit.Amount-beforeFood.Limit.Amount != env.amt(30).Amount {
		t.Fatalf("April food after CopyRaises: raised=%v limit=%v (before=%v)", afterFood.Raised, afterFood.Limit, beforeFood.Limit)
	}
	closingAfter, err := api.Closing(t.Context(), date(time.March, 18), "")
	if err != nil || len(closingAfter.Raises) != 0 {
		t.Fatalf("Closing.Raises after copy = %+v, err=%v", closingAfter.Raises, err)
	}
	assertUndoExact(t, f, api, rec, beforeDump, beforeNext, nextView)
}

func checkWhyReleaseParity(t *testing.T, env parityEnv) {
	f, api := seedParityHousehold(t, env)
	view := budgets.View{}
	beforeDump, beforePage := f.Store.Dump(), page(t, api, view)

	// Check transport (has $400 PaidByTransfer out of $500 limit -> $100 truly left).
	why, err := api.Why(t.Context(), "transport", time.Time{})
	if err != nil {
		t.Fatalf("Why transport: %v", err)
	}
	if !why.CanRelease {
		t.Fatal("expected transport CanRelease=true")
	}
	rec, err := api.Release(t.Context(), "transport", why.Line.Stamp, time.Time{})
	if err != nil {
		t.Fatalf("Release transport: %v", err)
	}
	afterLine := line(t, page(t, api, view), "transport")
	trulyLeft, err := budgeting.PeriodLeft(afterLine.Left, afterLine.PaidByTransfer)
	if err != nil || !trulyLeft.IsZero() {
		t.Fatalf("transport after Release: left=%v paidByTransfer=%v trulyLeft=%v err=%v",
			afterLine.Left, afterLine.PaidByTransfer, trulyLeft, err)
	}
	whyAfter, err := api.Why(t.Context(), "transport", time.Time{})
	if err != nil || whyAfter.CanRelease {
		t.Fatalf("Why after Release: CanRelease=%v err=%v", whyAfter.CanRelease, err)
	}
	assertUndoExact(t, f, api, rec, beforeDump, beforePage, view)
}

func checkSpreadParity(t *testing.T, env parityEnv) {
	f, api := seedParityHousehold(t, env)
	view := budgets.View{}
	beforeDump, beforePage := f.Store.Dump(), page(t, api, view)
	if beforePage.Unassigned == nil || !beforePage.Unassigned.IsPositive() {
		t.Fatalf("expected positive Unassigned before SpreadSavings, got %v", beforePage.Unassigned)
	}
	var accts []budgets.MonthlySavings
	for _, s := range beforePage.Savings {
		accts = append(accts, budgets.MonthlySavings{AccountID: s.ID, Amount: s.Monthly})
	}
	rec, err := api.SpreadSavings(t.Context(), budgets.Spread{Amount: *beforePage.Unassigned, Accounts: accts})
	if err != nil {
		t.Fatalf("SpreadSavings: %v", err)
	}
	afterPage := page(t, api, view)
	if afterPage.Unassigned == nil || !afterPage.Unassigned.IsZero() {
		t.Fatalf("Unassigned after base-currency SpreadSavings = %v, want 0", afterPage.Unassigned)
	}
	assertUndoExact(t, f, api, rec, beforeDump, beforePage, view)
}

func TestZeroBasedDeepestPreviewSavePageUndoParity(t *testing.T) {
	t.Run("ZeroBased mixed currencies and cadences with Max and RestID", checkZeroBasedMixedProposal)
	t.Run("Leftover -> MoveLeftover parity with PaidByTransfer", checkLeftoverMoveParity)
	t.Run("CoverOffer FromNext -> Cover and Undo across 0/2/3-decimal currencies", checkCoverFromNextParity)
	t.Run("Cover ForGood permanent move matches Page Base and Undo", checkCoverForGoodParity)
	t.Run("CoverOffer -> Cover on transfer-paid overage from capped rollover", checkTransferOverCoverAndUndo)
	t.Run("Why OfferUsual -> Edit matches page and Undo", checkWhyOfferUsualParity)
	t.Run("Flex SetFlexAmount parity and Undo", checkFlexAmountParity)
}

func checkZeroBasedMixedProposal(t *testing.T) {
	f, api := seedParityHousehold(t, parityEnv{name: "zb-mixed", method: budgets.ZeroBased, cur: "USD", unit: 100})
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "eurcat", Name: "EuroTrip", Kind: domain.KindExpense},
		domain.Category{ID: "jpycat", Name: "Tokyo", Kind: domain.KindExpense},
		domain.Category{ID: "kwdcat", Name: "Kuwait", Kind: domain.KindExpense},
	)
	kerneltest.Seed(t, f, kernel.Budgets,
		domain.Budget{ID: "b-eur", Name: "EuroTrip", CategoryID: "eurcat", OwnerID: budgets.Shared, Scope: domain.ScopeShared, Period: domain.PeriodWeekly, Limit: money.New(5000, "EUR"), EffectiveFrom: date(time.January, 1)},
		domain.Budget{ID: "b-jpy", Name: "Tokyo", CategoryID: "jpycat", OwnerID: budgets.Shared, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: money.New(15000, "JPY"), EffectiveFrom: date(time.January, 1)},
		domain.Budget{ID: "b-kwd", Name: "Kuwait", CategoryID: "kwdcat", OwnerID: budgets.Shared, Scope: domain.ScopeShared, Period: domain.PeriodQuarterly, Limit: money.New(90000, "KWD"), EffectiveFrom: date(time.January, 1)},
	)
	nextMonth := date(time.April, 1)
	nextView := budgets.View{From: nextMonth, To: date(time.April, 30)}
	beforeDump, beforePage := f.Store.Dump(), page(t, api, nextView)
	capAmt := usd(180000)
	prop, err := api.Proposal(t.Context(), budgets.PlanAsk{
		Day: nextMonth, Start: budgets.StartSplit, Max: &capAmt, RestID: "fun",
	})
	if err != nil {
		t.Fatalf("Proposal StartSplit+Max+RestID: %v", err)
	}
	if prop.Total.Amount.Amount > capAmt.Amount {
		t.Fatalf("Proposal Total=%d exceeds Max=%d", prop.Total.Amount.Amount, capAmt.Amount)
	}
	rec, err := api.SavePlan(t.Context(), prop.Plan)
	if err != nil {
		t.Fatalf("SavePlan: %v", err)
	}
	afterPage := page(t, api, nextView)
	if !reflect.DeepEqual(prop.Unassigned, afterPage.Unassigned) {
		t.Fatalf("ZeroBased mixed Unassigned: proposal=%v, page=%v", prop.Unassigned, afterPage.Unassigned)
	}
	if gotTot := afterPage.Planned.Amount.Amount + afterPage.Saved.Amount.Amount; gotTot != prop.Total.Amount.Amount {
		t.Fatalf("ZeroBased mixed Total: proposal=%d, page=%d", prop.Total.Amount.Amount, gotTot)
	}
	assertUndoExact(t, f, api, rec, beforeDump, beforePage, nextView)
}

func checkLeftoverMoveParity(t *testing.T) {
	f, api := seedParityHousehold(t, parityEnv{name: "zb-leftover", method: budgets.ZeroBased, cur: "USD", unit: 100})
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "feb-tr-out", AccountID: "chk", TransferAccountID: "loan", Date: date(time.February, 5), Desc: "Car payment", Amount: usd(-40000), Source: domain.TxnSourceRecurring},
		domain.Transaction{ID: "feb-tr-in", AccountID: "loan", TransferAccountID: "chk", Date: date(time.February, 5), Desc: "Car payment", Amount: usd(40000), Source: domain.TxnSourceRecurring},
	)
	if _, err := api.SetLeftoverRule(t.Context(), budgets.LeftoverRule{On: true, BudgetIDs: []string{"transport"}, GoalID: "g1"}); err != nil {
		t.Fatal(err)
	}
	beforeDump := f.Store.Dump()
	lo, err := api.Leftover(t.Context(), "")
	if err != nil || !lo.Due || lo.Amount != usd(10000) {
		t.Fatalf("Leftover = %+v, err=%v; want Due=true Amount=$100", lo, err)
	}
	rec, err := api.MoveLeftover(t.Context(), budgets.MoveLeftover{Month: lo.Month, Amount: lo.Amount})
	if err != nil {
		t.Fatalf("MoveLeftover: %v", err)
	}
	loAfter, err := api.Leftover(t.Context(), "")
	if err != nil || loAfter.Due {
		t.Fatalf("Leftover after move: Due=%v err=%v", loAfter.Due, err)
	}
	goalsAfter := kerneltest.All(t, f, kernel.Goals)
	if len(goalsAfter[0].Allocations) != 1 || goalsAfter[0].Allocations[0].Amount != usd(10000) ||
		len(goalsAfter[0].Contributions) != 1 || goalsAfter[0].Contributions[0].Amount != usd(10000) {
		t.Fatalf("Goal after MoveLeftover: allocations=%+v contributions=%+v, want $100", goalsAfter[0].Allocations, goalsAfter[0].Contributions)
	}
	if _, err := f.Undo(t.Context(), rec); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(beforeDump, f.Store.Dump()) {
		t.Fatal("Undo MoveLeftover did not restore exact store")
	}
}

func checkCoverFromNextParity(t *testing.T) {
	for _, env := range []parityEnv{
		{name: "zb-USD", method: budgets.ZeroBased, cur: "USD", unit: 100},
		{name: "simple-JPY", method: budgets.Simple, cur: "JPY", unit: 1},
		{name: "flex-KWD", method: budgets.Flex, cur: "KWD", unit: 1000},
	} {
		f, api := seedParityHousehold(t, env)
		curView := budgets.View{}
		nextView := budgets.View{From: date(time.April, 1), To: date(time.April, 30)}
		beforeDump, beforeCur, beforeNext := f.Store.Dump(), page(t, api, curView), page(t, api, nextView)
		offer, err := api.CoverOffer(t.Context(), budgets.CoverAsk{
			To: map[string]money.Money{"dining": env.amt(60)}, FromNext: true,
		})
		if err != nil || offer.Total.Amount != env.amt(60) {
			t.Fatalf("%s CoverOffer(FromNext): %+v, %v", env.name, offer, err)
		}
		rec, err := api.Cover(t.Context(), budgets.Cover{Moves: offer.Moves})
		if err != nil {
			t.Fatalf("%s Cover(FromNext): %v", env.name, err)
		}
		curAfter := line(t, page(t, api, curView), "dining")
		nextAfter := line(t, page(t, api, nextView), "dining")
		if curAfter.Limit.Amount-line(t, beforeCur, "dining").Limit.Amount != env.amt(60).Amount {
			t.Fatalf("%s current dining limit did not increase by 60", env.name)
		}
		if line(t, beforeNext, "dining").Limit.Amount-nextAfter.Limit.Amount != env.amt(60).Amount {
			t.Fatalf("%s next dining limit did not decrease by 60", env.name)
		}
		assertUndoExact(t, f, api, rec, beforeDump, beforeCur, curView)
		if !reflect.DeepEqual(beforeNext, page(t, api, nextView)) {
			t.Fatalf("%s April page did not restore on Undo", env.name)
		}
	}
}

func checkCoverForGoodParity(t *testing.T) {
	for _, env := range []parityEnv{
		{name: "zb-USD", method: budgets.ZeroBased, cur: "USD", unit: 100},
		{name: "envelope-JPY", method: budgets.Envelope, cur: "JPY", unit: 1},
		{name: "simple-KWD", method: budgets.Simple, cur: "KWD", unit: 1000},
	} {
		f, api := seedParityHousehold(t, env)
		curView := budgets.View{}
		nextView := budgets.View{From: date(time.April, 1), To: date(time.April, 30)}
		beforeDump, beforeCur, beforeNext := f.Store.Dump(), page(t, api, curView), page(t, api, nextView)
		offer, err := api.CoverOffer(t.Context(), budgets.CoverAsk{
			To: map[string]money.Money{"dining": env.amt(60)}, FromIDs: []string{"fun"},
		})
		if err != nil || offer.Total.Amount != env.amt(60) {
			t.Fatalf("%s CoverOffer(ForGood): %+v, %v", env.name, offer, err)
		}
		rec, err := api.Cover(t.Context(), budgets.Cover{Moves: offer.Moves, ForGood: true})
		if err != nil {
			t.Fatalf("%s Cover(ForGood): %v", env.name, err)
		}
		curAfter, nextAfter := page(t, api, curView), page(t, api, nextView)
		if line(t, curAfter, "dining").Base != env.amt(210) || line(t, curAfter, "fun").Base != env.amt(240) {
			t.Fatalf("%s current Base after ForGood Cover: dining=%v fun=%v", env.name, line(t, curAfter, "dining").Base, line(t, curAfter, "fun").Base)
		}
		if line(t, nextAfter, "dining").Base != env.amt(210) || line(t, nextAfter, "fun").Base != env.amt(240) {
			t.Fatalf("%s April Base after ForGood Cover: dining=%v fun=%v", env.name, line(t, nextAfter, "dining").Base, line(t, nextAfter, "fun").Base)
		}
		if env.method == budgets.ZeroBased && !reflect.DeepEqual(beforeCur.Unassigned, curAfter.Unassigned) {
			t.Fatalf("%s ZeroBased Unassigned changed on ForGood Cover: %v -> %v", env.name, beforeCur.Unassigned, curAfter.Unassigned)
		}
		assertUndoExact(t, f, api, rec, beforeDump, beforeCur, curView)
		if !reflect.DeepEqual(beforeNext, page(t, api, nextView)) {
			t.Fatalf("%s April page did not restore on Undo", env.name)
		}
	}
}

func checkWhyOfferUsualParity(t *testing.T) {
	env := parityEnv{name: "zb-usual", method: budgets.ZeroBased, cur: "USD", unit: 100}
	f, api := seedParityHousehold(t, env)
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "jan-din", AccountID: "chk", CategoryID: "dining", Date: date(time.January, 10), Amount: usd(-21000)},
		domain.Transaction{ID: "feb-din", AccountID: "chk", CategoryID: "dining", Date: date(time.February, 10), Amount: usd(-21000)},
	)
	view := budgets.View{}
	beforeDump, beforePage := f.Store.Dump(), page(t, api, view)
	why, err := api.Why(t.Context(), "dining", time.Time{})
	if err != nil || !why.OfferUsual || why.EarlierAverage == nil || *why.EarlierAverage != usd(21000) {
		t.Fatalf("Why OfferUsual: offer=%v avg=%v err=%v", why.OfferUsual, why.EarlierAverage, err)
	}
	draft := why.Form.Draft
	draft.Amount = *why.EarlierAverage
	rec, err := api.Edit(t.Context(), budgets.Edit{Draft: draft, Stamp: why.Form.Stamp})
	if err != nil {
		t.Fatalf("Edit to usual: %v", err)
	}
	if got := line(t, page(t, api, view), "dining").Base; got != *why.EarlierAverage {
		t.Fatalf("page dining Base=%v, want %v", got, *why.EarlierAverage)
	}
	assertUndoExact(t, f, api, rec, beforeDump, beforePage, view)
}

func checkFlexAmountParity(t *testing.T) {
	for _, forGood := range []bool{false, true} {
		f, api := seedParityHousehold(t, parityEnv{name: "flex-kwd", method: budgets.Flex, cur: "KWD", unit: 1000})
		view := budgets.View{}
		beforeDump, beforePage := f.Store.Dump(), page(t, api, view)
		want := money.New(950000, "KWD")
		rec, err := api.SetFlexAmount(t.Context(), budgets.FlexAmount{Amount: want, ForGood: forGood})
		if err != nil {
			t.Fatalf("SetFlexAmount(forGood=%v): %v", forGood, err)
		}
		afterPage := page(t, api, view)
		if afterPage.Pool == nil || afterPage.Pool.Monthly != want || afterPage.Pool.Target != want {
			t.Fatalf("Pool after SetFlexAmount = %+v, want Monthly=Target=%v", afterPage.Pool, want)
		}
		assertUndoExact(t, f, api, rec, beforeDump, beforePage, view)
	}
}

func checkTransferOverCoverAndUndo(t *testing.T) {
	f, api := seedParityHousehold(t, parityEnv{name: "zb-transfer-cover", method: budgets.ZeroBased, cur: "USD", unit: 100})
	// Raise the Car payment transfer bill to $600 against transport's $500 limit -> $100 over solely by PaidByTransfer.
	kerneltest.Seed(t, f, kernel.Recurring, domain.Recurring{
		ID: "rec-car", Label: "Car payment", Amount: usd(-60000),
		Cadence: domain.CadenceMonthly, NextDue: date(time.February, 5), AccountID: "chk", CategoryID: "transport", Autopost: true,
	})
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "tr-out", AccountID: "chk", TransferAccountID: "loan", Date: date(time.March, 5), Desc: "Car payment", Amount: usd(-60000), Source: domain.TxnSourceRecurring},
		domain.Transaction{ID: "tr-in", AccountID: "loan", TransferAccountID: "chk", Date: date(time.March, 5), Desc: "Car payment", Amount: usd(60000), Source: domain.TxnSourceRecurring},
	)
	billsPaid(t, f)
	view := budgets.View{}
	beforeDump, beforePage := f.Store.Dump(), page(t, api, view)
	whyBefore, err := api.Why(t.Context(), "transport", time.Time{})
	if err != nil || whyBefore.Reason != budgets.BillsPaidByTransfer || whyBefore.By != usd(10000) {
		t.Fatalf("Why before cover = (%q, %v, %v), want (%q, $100)", whyBefore.Reason, whyBefore.By, err, budgets.BillsPaidByTransfer)
	}
	offer, err := api.CoverOffer(t.Context(), budgets.CoverAsk{To: map[string]money.Money{"transport": {}}, FromIDs: []string{"food"}})
	if err != nil || offer.Total.Amount != usd(10000) || !offer.Short.Amount.IsZero() {
		t.Fatalf("CoverOffer = %+v, %v", offer, err)
	}
	rec, err := api.Cover(t.Context(), budgets.Cover{Moves: offer.Moves})
	if err != nil {
		t.Fatalf("Cover: %v", err)
	}
	afterPage := page(t, api, view)
	if fl := line(t, afterPage, "food"); fl.CarriedIn != usd(20000) || line(t, beforePage, "food").Limit.Amount-fl.Limit.Amount != 10000 {
		t.Fatalf("capped food after giving $100: carry=%v limit=%v", fl.CarriedIn, fl.Limit)
	}
	if tl := line(t, afterPage, "transport"); tl.Standing == budgets.OverLimit || tl.Limit != usd(60000) {
		t.Fatalf("transport after cover: standing=%q limit=%v", tl.Standing, tl.Limit)
	}
	if whyAfter, err := api.Why(t.Context(), "transport", time.Time{}); err != nil || whyAfter.Reason != budgets.NoReason {
		t.Fatalf("Why after cover = (%q, %v), want NoReason", whyAfter.Reason, err)
	}
	assertUndoExact(t, f, api, rec, beforeDump, beforePage, view)
}
