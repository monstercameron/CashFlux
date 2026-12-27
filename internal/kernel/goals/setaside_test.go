// SPDX-License-Identifier: MIT

package goals

import (
	"errors"
	"math"
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
	"github.com/monstercameron/CashFlux/internal/transfer"
)

func trip(loose int64, set ...domain.GoalAllocation) domain.Goal {
	return domain.Goal{ID: "trip", Name: "Trip", TargetAmount: usd(100000), CurrentAmount: usd(loose), Allocations: set}
}

func at(accountID string, amount int64) domain.GoalAllocation {
	return domain.GoalAllocation{AccountID: accountID, Amount: usd(amount)}
}

func some(amount int64) *money.Money { m := usd(amount); return &m }

func euros(amount int64) *money.Money { m := money.New(amount, "EUR"); return &m }

// move is money that comes from checking and is set aside in savings.
func move(amount int64) SetAside {
	return SetAside{ID: "m1", GoalID: "trip", FromID: "checking", AccountID: "savings", Amount: some(amount)}
}

func withEuroAccount(t *testing.T, f *kerneltest.Fixture, rate float64) {
	t.Helper()
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "euro", Name: "Euro", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "EUR", OpeningBalance: money.New(50000, "EUR")})
	if rate == 0 {
		return
	}
	if _, err := do(t, f, func(tx *kernel.Tx) error {
		return kernel.PutSettings(tx, settings.Settings{BaseCurrency: "USD", FXRates: currency.Quotes(map[string]float64{"EUR": rate})})
	}); err != nil {
		t.Fatal(err)
	}
}

// balances returns what each account holds and what they hold together.
func balances(t *testing.T, f *kerneltest.Fixture) (each map[string]int64, all int64) {
	t.Helper()
	each = map[string]int64{}
	transactions := kerneltest.All(t, f, kernel.Transactions)
	for _, account := range kerneltest.All(t, f, kernel.Accounts) {
		balance, err := ledger.Balance(account, transactions)
		if err != nil {
			t.Fatal(err)
		}
		each[account.ID] = balance.Amount
		all += balance.Amount
	}
	return each, all
}

func codes(err error) []string {
	var invalid *kernel.InvalidError
	var out []string
	if errors.As(err, &invalid) {
		for _, p := range invalid.Problems {
			out = append(out, p.Field+" "+p.Code)
		}
	}
	return out
}

func refused(t *testing.T, err error, want ...string) {
	t.Helper()
	if !reflect.DeepEqual(codes(err), want) {
		t.Errorf("got %v (%v), want %v", codes(err), err, want)
	}
}

// Money saved for a goal does not make the household poorer (#586).
func TestMovingMoneyKeepsNetWorth(t *testing.T) {
	f := fixture(t, trip(0))
	area := service{f.Kernel}
	start := f.Store.Dump()
	_, worth := balances(t, f)

	saved, err := area.Save(t.Context(), move(30000))
	if err != nil {
		t.Fatal(err)
	}
	each, now := balances(t, f)
	if now != worth || each["checking"] != 170000 || each["savings"] != 530000 {
		t.Errorf("the accounts hold %v, together %d instead of %d", each, now, worth)
	}
	goal := stored(t, f, "trip")
	if want := []domain.GoalAllocation{at("savings", 30000)}; !reflect.DeepEqual(goal.Allocations, want) || !goal.CurrentAmount.IsZero() {
		t.Errorf("set aside %v and %v without an account, want %v", goal.Allocations, goal.CurrentAmount, want)
	}
	if saved.Milestone != 25 || saved.Reached {
		t.Errorf("said that %d%% was passed, reached: %v", saved.Milestone, saved.Reached)
	}
	for _, txn := range kerneltest.All(t, f, kernel.Transactions) {
		if !txn.IsTransfer() || txn.Desc != "Trip" {
			t.Errorf("%s is not one side of the transfer: %+v", txn.ID, txn)
		}
	}
	again, err := area.SetAside(t.Context(), move(30000))
	if err != nil || again.Changed() {
		t.Errorf("sent twice: %+v, %v", again, err)
	}
	if _, err := f.Undo(t.Context(), saved.Receipt); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(f.Store.Dump(), start) {
		t.Error("undo left something behind")
	}
}

// Money that stays where it is is only set aside, without a transaction.
func TestSettingAsideWithoutMoving(t *testing.T) {
	f := fixture(t, trip(1000, at("savings", 20000)), repairs(0, at("savings", 80000)))
	area := service{f.Kernel}
	aside := SetAside{ID: "a", GoalID: "trip", AccountID: "savings", Amount: some(400001)}
	_, err := area.SetAside(t.Context(), aside)
	refused(t, err, "amount "+ProblemTooMuch)
	var invalid *kernel.InvalidError
	if !errors.As(err, &invalid) || !reflect.DeepEqual(invalid.Problems[0].Args, []any{"Savings", usd(400000)}) {
		t.Errorf("said %v", invalid)
	}
	aside.Amount = some(400000)
	done, err := area.SetAside(t.Context(), aside)
	if err != nil || !done.Reached {
		t.Errorf("the goal has its target: %+v, %v", done, err)
	}
	loose := SetAside{ID: "b", GoalID: "trip", Amount: some(500), Day: f.Today().AddDate(0, 0, -3)}
	if done, err = area.SetAside(t.Context(), loose); err != nil || done.Reached {
		t.Errorf("it was reached before: %+v, %v", done, err)
	}
	goal := stored(t, f, "trip")
	if goal.CurrentAmount != usd(1500) || goal.Allocations[0].Amount != usd(420000) || len(goal.Contributions) != 2 {
		t.Errorf("it has %v and %v after %d entries", goal.CurrentAmount, goal.Allocations, len(goal.Contributions))
	}
	if day := goal.Contributions[1].At; day.Day() != 15 {
		t.Errorf("the day is %v", day)
	}
	if rows := kerneltest.All(t, f, kernel.Transactions); len(rows) != 0 {
		t.Errorf("%d transactions were booked", len(rows))
	}
}

func TestMovingBetweenCurrencies(t *testing.T) {
	f := fixture(t, trip(0))
	area := service{f.Kernel}
	withEuroAccount(t, f, 0)
	aside := move(0)
	aside.AccountID, aside.Amount = "euro", euros(10000)
	_, err := area.SetAside(t.Context(), aside)
	refused(t, err, "amount "+ProblemRate)

	f = fixture(t, trip(0))
	area = service{f.Kernel}
	withEuroAccount(t, f, 1.1)
	saved, err := area.Save(t.Context(), aside)
	if err != nil || saved.Milestone != 0 {
		t.Fatalf("%+v: %v", saved, err)
	}
	if each, _ := balances(t, f); each["checking"] != 189000 || each["euro"] != 60000 {
		t.Errorf("the accounts hold %v", each)
	}
	if _, err := area.TakeBack(t.Context(), "trip", "m1"); err != nil {
		t.Fatal(err)
	}
	if each, _ := balances(t, f); each["checking"] != 200000 || each["euro"] != 50000 {
		t.Errorf("after taking it back the accounts hold %v", each)
	}
}

// Money that cannot be counted for a goal is not set aside for it, and no transfer is booked: the
// household would see neither the goal nor any total with it (#711).
func TestMoneyThatCannotBeCountedIsRefused(t *testing.T) {
	full := trip(math.MaxInt64)
	full.TargetAmount = usd(math.MaxInt64)
	foreign := trip(0)
	foreign.CurrentAmount, foreign.TargetAmount = money.New(100, "EUR"), money.New(1000, "EUR")
	for name, tt := range map[string]struct {
		goal domain.Goal
		want string
	}{
		// Report R7-squad-2-9: oversized totals report ProblemTooLarge instead of ProblemEmpty.
		"more than can be counted": {full, "amount " + ProblemTooLarge},
		"no rate for the goal":     {foreign, "amount " + ProblemRate},
	} {
		for way, fromID := range map[string]string{"moved": "checking", "already there": ""} {
			t.Run(name+", "+way, func(t *testing.T) {
				f := fixture(t, tt.goal)
				before := f.Store.Dump()
				aside := move(1)
				aside.FromID = fromID
				_, err := service{f.Kernel}.Save(t.Context(), aside)
				refused(t, err, tt.want)
				if !reflect.DeepEqual(f.Store.Dump(), before) {
					t.Error("a refused command changed something")
				}
				if _, err := (service{f.Kernel}).Page(t.Context(), View{}); err != nil {
					t.Errorf("the page afterwards: %v", err)
				}
			})
		}
	}
}

// Both accounts keep what is set aside in them for other goals.
func TestMovingLeavesOtherGoalsAlone(t *testing.T) {
	f := fixture(t, trip(0), repairs(0, at("checking", 190000)))
	_, err := service{f.Kernel}.SetAside(t.Context(), move(10001))
	refused(t, err, "amount "+ProblemTooMuch)

	f = fixture(t, trip(0), repairs(0, at("savings", 500100)))
	f.Broken("more is set aside in savings than there is", integrity.CheckReserved)
	_, err = service{f.Kernel}.SetAside(t.Context(), move(50))
	refused(t, err, "amount "+ProblemTooMuch)
	var invalid *kernel.InvalidError
	if !errors.As(err, &invalid) || !reflect.DeepEqual(invalid.Problems[0].Args, []any{"Savings", usd(0)}) {
		t.Errorf("said %v", invalid)
	}
}

func TestRefusals(t *testing.T) {
	old := trip(0, at("savings", 100))
	old.ID, old.Archived = "old", true
	habit := domain.Goal{ID: "habit", Name: "Walk", Kind: domain.GoalKindHabit}
	open := func(t *testing.T) *kerneltest.Fixture {
		f := fixture(t, trip(300, at("savings", 100)), old, habit)
		kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "house", Name: "House", Class: domain.ClassAsset, Type: domain.TypeProperty, Currency: "USD"})
		return f
	}
	for name, tt := range map[string]struct {
		change func(*SetAside)
		want   string
	}{
		"no id":           {func(a *SetAside) { a.ID = "" }, "id " + ProblemEmpty},
		"one account":     {func(a *SetAside) { a.FromID = "savings" }, "from " + ProblemSame},
		"into a house":    {func(a *SetAside) { a.AccountID = "house" }, "account " + ProblemAccount},
		"out of a house":  {func(a *SetAside) { a.FromID = "house" }, "from " + ProblemAccount},
		"into nowhere":    {func(a *SetAside) { a.AccountID = "" }, "account " + ProblemEmpty},
		"tomorrow":        {func(a *SetAside) { a.Day = kerneltest.Now.AddDate(0, 0, 2) }, "day " + ProblemFuture},
		"an empty field":  {func(a *SetAside) { a.Amount = nil }, "amount " + ProblemEmpty},
		"nothing":         {func(a *SetAside) { a.Amount = some(0) }, "amount " + ProblemEmpty},
		"less than zero":  {func(a *SetAside) { a.Amount = some(-5) }, "amount " + ProblemEmpty},
		"foreign amount":  {func(a *SetAside) { a.Amount = euros(5) }, "amount " + ProblemCurrency},
		"foreign loose":   {func(a *SetAside) { a.Amount, a.AccountID, a.FromID = euros(5), "", "" }, "amount " + ProblemCurrency},
		"a habit":         {func(a *SetAside) { a.GoalID = "habit" }, "goal " + ProblemKind},
		"an archived one": {func(a *SetAside) { a.GoalID = "old" }, "goal " + ProblemFinished},
	} {
		t.Run(name, func(t *testing.T) {
			f := open(t)
			before := f.Store.Dump()
			aside := move(100)
			tt.change(&aside)
			_, err := service{f.Kernel}.SetAside(t.Context(), aside)
			refused(t, err, tt.want)
			if !reflect.DeepEqual(f.Store.Dump(), before) {
				t.Error("a refused command changed something")
			}
		})
	}
	f := open(t)
	area := service{f.Kernel}
	takeOut := func(id, goal, account string, amount *money.Money) error {
		_, err := area.TakeOut(t.Context(), TakeOut{ID: id, GoalID: goal, AccountID: account, Amount: amount})
		return err
	}
	refused(t, takeOut("x", "trip", "savings", some(101)), "amount "+ProblemHasLess)
	refused(t, takeOut("x", "trip", "checking", some(1)), "amount "+ProblemHasLess)
	refused(t, takeOut("x", "trip", "", some(301)), "amount "+ProblemHasLess)
	refused(t, takeOut("", "old", "savings", nil), "id "+ProblemEmpty, "goal "+ProblemFinished, "amount "+ProblemEmpty)
	locate := func(goal, account string, amount *money.Money) error {
		_, err := area.Locate(t.Context(), Locate{ID: "x", GoalID: goal, AccountID: account, Amount: amount})
		return err
	}
	refused(t, locate("trip", "savings", some(301)), "amount "+ProblemHasLess)
	refused(t, locate("trip", "savings", nil), "amount "+ProblemEmpty)
	refused(t, locate("trip", "house", some(5)), "account "+ProblemAccount)
	for _, err := range []error{
		takeOut("x", "gone", "", some(1)), locate("gone", "savings", some(1)), locate("trip", "gone", some(1)),
		func() error { _, err := area.TakeBack(t.Context(), "gone", "x"); return err }(),
		func() error { _, err := area.TakeBack(t.Context(), "trip", "x"); return err }(),
		func() error { _, err := area.TakeBackLast(t.Context(), "gone"); return err }(),
		func() error { a := move(1); a.GoalID = "gone"; _, err := area.SetAside(t.Context(), a); return err }(),
		func() error { a := move(1); a.FromID = "gone"; _, err := area.SetAside(t.Context(), a); return err }(),
		func() error { a := move(1); a.AccountID = "gone"; _, err := area.SetAside(t.Context(), a); return err }(),
	} {
		if !errors.Is(err, kernel.ErrNotFound) {
			t.Errorf("something that is gone: %v", err)
		}
	}
	f.Identity.Become(domain.RoleViewer)
	for _, err := range []error{
		takeOut("x", "trip", "", some(1)), locate("trip", "savings", some(1)),
		func() error { _, err := area.TakeBack(t.Context(), "trip", "x"); return err }(),
		func() error { _, err := area.SetAside(t.Context(), move(1)); return err }(),
	} {
		if !errors.Is(err, kernel.ErrForbidden) {
			t.Errorf("somebody who may only look: %v", err)
		}
	}
}

func TestTakeOutAndLocate(t *testing.T) {
	f := fixture(t, trip(30000, at("savings", 5000)))
	area := service{f.Kernel}
	out := TakeOut{ID: "o", GoalID: "trip", AccountID: "savings", Amount: some(5000)}
	for range 2 {
		if _, err := area.TakeOut(t.Context(), out); err != nil {
			t.Fatal(err)
		}
	}
	where := Locate{ID: "l", GoalID: "trip", AccountID: "checking", Amount: some(20000)}
	for range 2 {
		if _, err := area.Locate(t.Context(), where); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := area.TakeOut(t.Context(), TakeOut{ID: "p", GoalID: "trip", Amount: some(1000)}); err != nil {
		t.Fatal(err)
	}
	goal := stored(t, f, "trip")
	if !reflect.DeepEqual(goal.Allocations, []domain.GoalAllocation{at("checking", 20000)}) || goal.CurrentAmount != usd(9000) {
		t.Errorf("it has %v and %v", goal.Allocations, goal.CurrentAmount)
	}
	var kinds []domain.GoalMoveKind
	for _, m := range goal.Moves {
		kinds = append(kinds, m.Kind)
	}
	if want := []domain.GoalMoveKind{domain.GoalMoveOut, domain.GoalMoveLocated, domain.GoalMoveOut}; !reflect.DeepEqual(kinds, want) {
		t.Errorf("remembered %v, want %v", kinds, want)
	}
	where.ID, where.Amount = "l2", some(9000)
	kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: "rent", AccountID: "checking", Date: f.Today(), Amount: usd(-175000)})
	_, err := area.Locate(t.Context(), where)
	refused(t, err, "amount "+ProblemTooMuch)
}

func TestTakeBackLast(t *testing.T) {
	f := fixture(t, trip(0, at("savings", 5000)))
	area := NewOld(f.Kernel)
	if _, err := area.Save(t.Context(), move(30000)); err != nil {
		t.Fatal(err)
	}
	back, err := area.TakeBackLast(t.Context(), "trip")
	if err != nil || back.Amount == nil || *back.Amount != usd(30000) {
		t.Fatalf("took back %v: %v", back.Amount, err)
	}
	goal := stored(t, f, "trip")
	if want := []domain.GoalAllocation{at("savings", 5000)}; !reflect.DeepEqual(goal.Allocations, want) || len(goal.Contributions) != 0 {
		t.Errorf("left %v and %v", goal.Allocations, goal.Contributions)
	}
	if left := kerneltest.All(t, f, kernel.Transactions); len(left) != 0 {
		t.Errorf("left the transactions %v", left)
	}
	again, err := area.TakeBackLast(t.Context(), "trip")
	if err != nil || again.Amount != nil || again.Changed() {
		t.Errorf("took back %v from an empty list: %v", again.Amount, err)
	}
}

// What a purchase has used cannot be taken back, or the goal would hold less than nothing.
func TestTakeBackRefusesWhatIsUsed(t *testing.T) {
	f := fixture(t, repairs(0))
	area := service{f.Kernel}
	aside := move(3000)
	aside.GoalID = "repairs"
	if _, err := area.SetAside(t.Context(), aside); err != nil {
		t.Fatal(err)
	}
	put(t, f, purchase(f, "tyres", 1000))
	before := f.Store.Dump()
	_, err := area.TakeBack(t.Context(), "repairs", "m1")
	refused(t, err, "amount "+ProblemUsed)
	if !reflect.DeepEqual(f.Store.Dump(), before) {
		t.Error("a refused command changed something")
	}
	remove(t, f, "tyres")
	if _, err := area.TakeBack(t.Context(), "repairs", "m1"); err != nil {
		t.Errorf("after the purchase was deleted: %v", err)
	}
	if left := stored(t, f, "repairs").Allocations; len(left) != 0 {
		t.Errorf("left %v", left)
	}
}

// Entries from before #586 were only written down, some with one transaction. Taking one back also
// deletes what points to that transaction.
func TestTakeBackOfOldEntries(t *testing.T) {
	goal := trip(5700)
	goal.Contributions = []domain.GoalContribution{
		{Amount: usd(700), Opening: true, At: kerneltest.Now}, {Amount: usd(5000), TxnID: "debit", At: kerneltest.Now},
	}
	f := fixture(t, goal)
	row := func(id string) domain.Transaction {
		return domain.Transaction{ID: id, AccountID: "checking", Date: f.Today(), Amount: usd(-5000)}
	}
	kerneltest.Seed(t, f, kernel.Transactions, row("debit"), row("a"), row("b"))
	kerneltest.Seed(t, f, kernel.TxnLinks,
		domain.TxnLink{ID: "order", Kind: domain.TxnLinkOrderGroup, TxnIDs: []string{"a", "debit", "b"}},
		domain.TxnLink{ID: "refund", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"a", "debit"}},
		domain.TxnLink{ID: "other", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"a", "b"}})
	kerneltest.Seed(t, f, kernel.DebtPayments,
		domain.DebtPaymentLink{ID: "payment", TransactionIDs: []string{"debit"}},
		domain.DebtPaymentLink{ID: "unrelated", TransactionIDs: []string{"b"}})

	area := service{f.Kernel}
	if _, err := area.TakeBackLast(t.Context(), "trip"); err != nil {
		t.Fatal(err)
	}
	after := stored(t, f, "trip")
	if after.CurrentAmount != usd(700) || len(after.Contributions) != 1 || !after.Contributions[0].Opening {
		t.Fatalf("left %v and %v", after.CurrentAmount, after.Contributions)
	}
	links := map[string]int{}
	for _, link := range kerneltest.All(t, f, kernel.TxnLinks) {
		links[link.ID] = len(link.TxnIDs)
	}
	if want := map[string]int{"order": 2, "other": 2}; !reflect.DeepEqual(links, want) {
		t.Errorf("left the links %v, want %v", links, want)
	}
	if payments := kerneltest.All(t, f, kernel.DebtPayments); len(payments) != 1 || payments[0].ID != "unrelated" {
		t.Errorf("left the payments %v", payments)
	}
	if rows := kerneltest.All(t, f, kernel.Transactions); len(rows) != 2 {
		t.Errorf("left %d transactions", len(rows))
	}
	if _, err := area.TakeBack(t.Context(), "trip", idOf(after.Contributions[0])); err != nil {
		t.Errorf("the page may take back what older versions wrote down: %v", err)
	}
	if idOf(goal.Contributions[1]) != "transaction-debit" {
		t.Errorf("the id is %q", idOf(goal.Contributions[1]))
	}
}

func TestTakeBackRefusesDamagedEntries(t *testing.T) {
	for name, damaged := range map[string]domain.GoalContribution{
		"less than nothing":  {Amount: usd(-5)},
		"another currency":   {Amount: *euros(5)},
		"a foreign place":    {Amount: *euros(5), AccountID: "savings"},
		"nothing left there": {Amount: usd(5), AccountID: "checking"},
	} {
		t.Run(name, func(t *testing.T) {
			goal := trip(1000, at("savings", 1000))
			goal.Contributions = []domain.GoalContribution{damaged}
			f := fixture(t, goal)
			if _, err := NewOld(f.Kernel).TakeBackLast(t.Context(), "trip"); !errors.Is(err, kernel.ErrInvalid) {
				t.Errorf("got %v", err)
			}
		})
	}
}

// Goals of old versions can lack a currency where they have nothing, and have one that the
// household no longer has a rate for.
func TestOldGoals(t *testing.T) {
	bare := domain.Goal{ID: "trip", Name: "Trip", TargetAmount: usd(1000)}
	f := fixture(t, bare)
	if _, err := (service{f.Kernel}).SetAside(t.Context(), SetAside{ID: "a", GoalID: "trip", Amount: some(5)}); err != nil {
		t.Error(err)
	}
	if got := stored(t, f, "trip").CurrentAmount; got != usd(5) {
		t.Errorf("it has %v", got)
	}
	if goalCurrency(domain.Goal{CurrentAmount: *euros(1)}) != "EUR" {
		t.Error("a goal without a target has the currency of what it has")
	}

	f = fixture(t, trip(0, domain.GoalAllocation{AccountID: "savings", Amount: *euros(5)}))
	_, err := service{f.Kernel}.SetAside(t.Context(), SetAside{ID: "a", GoalID: "trip", AccountID: "savings", Amount: some(5)})
	refused(t, err, "amount "+ProblemRate)
	saved, err := service{f.Kernel}.Save(t.Context(), SetAside{ID: "a", GoalID: "trip", Amount: some(90000)})
	if err != nil || saved.Milestone != 0 || saved.Reached {
		t.Errorf("nobody knows how far it is: %+v, %v", saved, err)
	}
}

// A record that cannot be read, or an amount that does not fit, stops the command as a whole.
func TestCommandsStopAtDamage(t *testing.T) {
	saved := trip(10, at("savings", 5))
	saved.Contributions = []domain.GoalContribution{{Amount: usd(5), AccountID: "savings", TxnID: "out", ID: "m0"}}
	moveIt := func(f *kerneltest.Fixture) error {
		_, err := service{f.Kernel}.SetAside(t.Context(), move(100))
		return err
	}
	locate := func(f *kerneltest.Fixture) error {
		_, err := service{f.Kernel}.Locate(t.Context(), Locate{ID: "l", GoalID: "trip", AccountID: "savings", Amount: some(5)})
		return err
	}
	takeBack := func(f *kerneltest.Fixture) error {
		_, err := service{f.Kernel}.TakeBack(t.Context(), "trip", "m0")
		return err
	}
	buy := func(f *kerneltest.Fixture) error {
		_, err := do(t, f, func(tx *kernel.Tx) error { return kernel.Put(tx, kernel.Transactions, purchase(f, "tyres", 100)) })
		return err
	}
	for _, tt := range []struct {
		name, table, id string
		run             func(*kerneltest.Fixture) error
	}{
		{"moving with an unreadable setting", "settings", "app", moveIt},
		{"moving with an unreadable transaction", kernel.Transactions.Table(), "x", moveIt},
		{"moving with an unreadable goal", kernel.Goals.Table(), "x", moveIt},
		{"locating with an unreadable setting", "settings", "app", locate},
		{"locating with an unreadable transaction", kernel.Transactions.Table(), "x", locate},
		{"taking back with an unreadable link", kernel.TxnLinks.Table(), "x", takeBack},
		{"taking back with an unreadable payment", kernel.DebtPayments.Table(), "x", takeBack},
		{"buying with an unreadable account", kernel.Accounts.Table(), "x", buy},
		{"buying with an unreadable goal", kernel.Goals.Table(), "x", buy},
		{"buying with an unreadable setting", "settings", "app", buy},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := fixture(t, saved, repairs(1000))
			f.Unreadable("a record is damaged on purpose")
			f.Store.Write(t, tt.table, tt.id, "damaged")
			before := f.Store.Dump()
			if err := tt.run(f); err == nil {
				t.Error("nothing was said")
			}
			if !reflect.DeepEqual(f.Store.Dump(), before) {
				t.Error("something was changed")
			}
		})
	}
	t.Run("more than fits", func(t *testing.T) {
		f := fixture(t, trip(math.MaxInt64))
		_, err := service{f.Kernel}.SetAside(t.Context(), SetAside{ID: "a", GoalID: "trip", Amount: some(1)})
		refused(t, err, "amount "+ProblemEmpty)
	})
	t.Run("an id that somebody else used", func(t *testing.T) {
		f := fixture(t, trip(0))
		kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: transfer.RowID("m1", "out"), AccountID: "checking", Date: f.Today(), Amount: usd(-1)})
		if err := moveIt(f); !errors.Is(err, kernel.ErrExists) {
			t.Errorf("got %v", err)
		}
	})
}
