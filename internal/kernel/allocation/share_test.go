// SPDX-License-Identifier: MIT

package allocation

import (
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread/fixstep"
	"github.com/monstercameron/CashFlux/internal/money"
)

func refused(t *testing.T, err error, field, code string) *kernel.InvalidError {
	t.Helper()
	var invalid *kernel.InvalidError
	if !errors.As(err, &invalid) || invalid.Problems[0].Field != field || invalid.Problems[0].Code != code {
		t.Fatalf("got %v, want %s at %s", err, code, field)
	}
	return invalid
}

// start is a household in which 50.00 are split over a debt of 20.00 and a goal that lacks 50.00.
func start(t *testing.T) (home, Ask) {
	t.Helper()
	h := household(t, []domain.Account{holds("checking", domain.TypeChecking, usd(50000)), owes("visa", usd(-2000), 20)}, wish("trip", usd(5000)))
	h.rule(t, func(*Rules) {})
	return h, Ask{Amount: some(5000)}
}

func (h home) share(t *testing.T, id string, ask Ask) kernel.Receipt {
	t.Helper()
	receipt, err := h.Share(t.Context(), Share{ID: id, Ask: ask, Stamp: h.plan(t, ask).Stamp})
	ok(t, err)
	return receipt
}

// What is shared out is set aside or on the list, is not free any more, and is not asked for again
// (#570). Undo gives back exactly that (#572).
func TestSharedMoneyIsNotOfferedAgain(t *testing.T) {
	h, ask := start(t)
	before := h.Store.Dump()
	p := h.plan(t, ask)
	if !p.CanShare || p.Source.Free != usd(50000) || p.Available != usd(50000) {
		t.Fatalf("got %+v", p)
	}
	receipt := h.share(t, "s", ask)

	goal := kerneltest.All(t, h.Fixture, kernel.Goals)[0]
	same(t, "set aside", goal.Allocations, []domain.GoalAllocation{{AccountID: "checking", Amount: usd(3000)}})
	same(t, "said when", goal.Contributions, []domain.GoalContribution{{ID: "s/trip", AccountID: "checking", At: on(3, 18), Amount: usd(3000)}})
	if goal.LastReviewedAt.IsZero() || !goal.CurrentAmount.IsZero() || len(kerneltest.All(t, h.Fixture, kernel.Transactions)) != 0 {
		t.Errorf("the goal is %+v", goal)
	}
	listed := kerneltest.All(t, h.Fixture, kernel.Earmarks)
	if len(listed) != 1 || !listed[0].CreatedAt.Equal(h.Now()) {
		t.Fatalf("on the list %+v", listed)
	}
	listed[0].CreatedAt = on(3, 18)
	same(t, "on the list", listed, []domain.Earmark{{ID: "s/visa", FromID: "checking", DestinationID: "visa",
		DestinationKind: domain.EarmarkKindDebt, Amount: usd(2000), Currency: "USD", Arrives: some(2000), CreatedAt: on(3, 18)}})

	after := h.plan(t, Ask{Amount: some(100)})
	same(t, "free", after.Source.Free, usd(50000-3000-2000))
	same(t, "the debt is as good as paid", order(after), []string{"goal:trip"})
	same(t, "the goal needs less", *find(t, after, "goal:trip").Lacks, usd(5000-3000))
	if len(after.Waiting) != 1 || after.Available != usd(50000-3000-2000) {
		t.Fatalf("got %+v", after)
	}
	w := after.Waiting[0]
	w.Stamp = ""
	same(t, "waiting", w, Waiting{ID: "s/visa", AccountID: "visa", Name: "The visa", FromAccountID: "checking", From: "The checking", Amount: usd(2000), Arrives: usd(2000), Since: on(3, 18)})

	_, err := h.Undo(t.Context(), receipt)
	ok(t, err)
	if !reflect.DeepEqual(before, h.withoutHistory()) {
		t.Errorf("undo left %v", h.withoutHistory())
	}
}

func (h home) withoutHistory() map[string]map[string]string {
	out := h.Store.Dump()
	delete(out, kernel.History.Table())
	return out
}

func TestTheSameShareTwiceIsOne(t *testing.T) {
	h, ask := start(t)
	stamp := h.plan(t, ask).Stamp
	h.share(t, "s", ask)
	before := h.withoutHistory()
	receipt, err := h.Share(t.Context(), Share{ID: "s", Ask: ask, Stamp: stamp})
	if err != nil || receipt.Changed() || !reflect.DeepEqual(before, h.withoutHistory()) {
		t.Errorf("the second one: %+v, %v", receipt, err)
	}
	if _, err := h.Share(t.Context(), Share{ID: "t", Ask: ask, Stamp: stamp}); !errors.Is(err, kernel.ErrConflict) {
		t.Errorf("another one with the old plan: %v", err)
	}
}

func TestWhatShareRefuses(t *testing.T) {
	h, ask := start(t)
	try := func(id string, ask Ask) error {
		_, err := h.Share(t.Context(), Share{ID: id, Ask: ask, Stamp: h.plan(t, ask).Stamp})
		return err
	}
	refused(t, try("", ask), "id", ProblemAmount)
	refused(t, try("s", Ask{}), "amount", ProblemAmount)
	refused(t, try("s", Ask{Amount: some(-5)}), "amount", ProblemAmount)
	euros := money.New(500, "EUR")
	refused(t, try("s", Ask{Amount: &euros}), "amount", ProblemAmount)
	refused(t, try("s", Ask{Amount: some(5), FromAccountID: "visa"}), "from", ProblemFrom)
	refused(t, try("s", Ask{Amount: some(5000), Fixed: map[string]money.Money{"account:visa": usd(2001)}}), "fixed", ProblemFixed)
	refused(t, try("s", Ask{Amount: some(5000), Fixed: map[string]money.Money{"goal:trip": usd(5000), "account:visa": usd(1)}}), "fixed", ProblemFixed)
	same(t, "names and amounts", refused(t, try("s", Ask{Amount: some(50001)}), "amount", ProblemFree).Problems[0].Args, []any{"The checking", usd(50000)})
	if p := h.plan(t, Ask{Amount: some(50001)}); p.CanShare || p.Concern.Kind != ConcernShort || p.Concern.Amount != usd(1) || *p.Concern.Use != usd(50000) {
		t.Errorf("too much: %+v", p.Concern)
	}
	_, err := h.LeaveOut(t.Context(), "goal:trip", true)
	ok(t, err)
	refused(t, try("s", Ask{Amount: some(500), Fixed: map[string]money.Money{"account:visa": usd(0)}}), "amount", ProblemNothing)
	if len(kerneltest.All(t, h.Fixture, kernel.Earmarks)) != 0 {
		t.Error("something was written")
	}

	h.Identity.Become(domain.RoleViewer)
	if err := try("s", ask); !errors.Is(err, kernel.ErrForbidden) {
		t.Errorf("a viewer: %v", err)
	}
	if p := h.plan(t, ask); p.CanEdit || p.CanShare {
		t.Error("a viewer may share")
	}
	none := household(t, nil)
	_, err = none.Share(t.Context(), Share{ID: "s", Ask: Ask{Amount: some(5)}})
	refused(t, err, "from", ProblemFrom)
}

// A plan made on another device in between may come out differently.
func TestAChangedPlanIsNotCarriedOut(t *testing.T) {
	for name, change := range map[string]func(*testing.T, home){
		"a debt was paid in part": func(t *testing.T, h home) {
			kerneltest.Seed(t, h.Fixture, kernel.Transactions, domain.Transaction{ID: "p", AccountID: "visa", Amount: usd(500), Date: on(3, 18)})
		},
		"other rules": func(t *testing.T, h home) { h.rule(t, func(r *Rules) { r.Most = some(1500) }) },
		"a place left out": func(t *testing.T, h home) {
			_, err := h.LeaveOut(t.Context(), "goal:trip", true)
			ok(t, err)
		},
	} {
		h, ask := start(t)
		stamp := h.plan(t, ask).Stamp
		change(t, h)
		if _, err := h.Share(t.Context(), Share{ID: "s", Ask: ask, Stamp: stamp}); !errors.Is(err, kernel.ErrConflict) {
			t.Errorf("%s: %v", name, err)
		}
	}
	h, ask := start(t)
	stamp := h.plan(t, ask).Stamp
	do(t, h.Fixture, func(tx *kernel.Tx) error {
		trip, err := kernel.Require(tx, kernel.Goals, "trip")
		trip.Name = "Rome"
		return errors.Join(err, kernel.Put(tx, kernel.Goals, trip))
	})
	if _, err := h.Share(t.Context(), Share{ID: "s", Ask: ask, Stamp: stamp}); err != nil {
		t.Errorf("a new name changes nothing: %v", err)
	}
}

func TestWhatStaysChangesNothing(t *testing.T) {
	h := household(t, []domain.Account{holds("checking", domain.TypeChecking, usd(50000), earns(1))})
	p := h.plan(t, Ask{Amount: some(100)})
	if p.CanShare || p.Opening.Case != CaseOne || p.Opening.First.Does != Stay {
		t.Errorf("stay-only plan: CanShare=%v opening=%+v, want CanShare=false", p.CanShare, p.Opening)
	}
	_, err := h.Share(t.Context(), Share{ID: "s", Ask: Ask{Amount: some(100)}, Stamp: p.Stamp})
	refused(t, err, "amount", ProblemNothing)

	// Exact R7-S8-3 household: one checking account with $2,300, Deductibles answered "No", Ask $500.
	h2 := household(t, []domain.Account{holds("checking", domain.TypeChecking, usd(230000))})
	do(t, h2.Fixture, func(tx *kernel.Tx) error {
		return kernel.SetValue(tx, kernel.Values, fixstep.AnswerKey(fixstep.Deductibles), string(fixstep.No))
	})
	p2 := h2.plan(t, Ask{Amount: some(50000)})
	if p2.CanShare || p2.Opening.Case != CaseOne || p2.Opening.First.Does != Stay {
		t.Errorf("deductibles stay-only: CanShare=%v opening=%+v, want CanShare=false", p2.CanShare, p2.Opening)
	}
	_, err = h2.Share(t.Context(), Share{ID: "s2", Ask: Ask{Amount: some(50000)}, Stamp: p2.Stamp})
	refused(t, err, "amount", ProblemNothing)
}

// pay moves money from the bank account to the card today.
func (h home) pay(t *testing.T, id string, amount int64) kernel.Receipt {
	t.Helper()
	receipt, err := h.Do(t.Context(), kernel.Command{Name: "test.do", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return errors.Join(
			kernel.Create(tx, kernel.Transactions, domain.Transaction{ID: id + "-out", AccountID: "checking", TransferAccountID: "visa", TransferGroupID: id, Amount: usd(-amount), Date: on(3, 18)}),
			kernel.Create(tx, kernel.Transactions, domain.Transaction{ID: id + "-in", AccountID: "visa", TransferAccountID: "checking", TransferGroupID: id, Amount: usd(amount), Date: on(3, 18)}))
	}})
	ok(t, err)
	return receipt
}

// A transfer from before is no answer to what is decided after it, also when both are of the same day.
func TestATransferThatWasThereDoesNotCarryADecisionOut(t *testing.T) {
	h := household(t, []domain.Account{holds("checking", domain.TypeChecking, usd(50000)), owes("visa", usd(-6000), 20)})
	h.rule(t, func(*Rules) {})
	h.pay(t, "earlier", 4000)
	h.share(t, "s", Ask{Amount: some(2000)})
	if known := kerneltest.All(t, h.Fixture, kernel.Earmarks)[0].KnownTxnIDs; !slices.Equal(known, []string{"earlier-in"}) {
		t.Errorf("the decision knows %v", known)
	}
	if waiting := h.plan(t, Ask{}).Waiting; len(waiting) != 1 {
		t.Errorf("%d transfers wait, want the one that was decided", len(waiting))
	}
}

func TestATransferThatIsMadeLeavesTheList(t *testing.T) {
	h, ask := start(t)
	h.share(t, "s", ask)
	left := func() int { return len(h.plan(t, Ask{}).Waiting) }
	if h.pay(t, "half", 1000); left() != 1 {
		t.Error("half of it made it true")
	}
	receipt := h.pay(t, "all", 2000)
	if left() != 0 {
		t.Error("it is still on the list")
	}
	_, err := h.Undo(t.Context(), receipt)
	ok(t, err)
	if left() != 1 {
		t.Error("without the transfer it waits again")
	}

	w := h.plan(t, Ask{}).Waiting[0]
	if _, err := h.Forget(t.Context(), w.ID, "old"); !errors.Is(err, kernel.ErrConflict) {
		t.Errorf("an old stamp: %v", err)
	}
	receipt, err = h.Transferred(t.Context(), w.ID, w.Stamp)
	ok(t, err)
	_, err = h.Undo(t.Context(), receipt)
	ok(t, err)
	free := h.plan(t, Ask{}).Source.Free
	_, err = h.Forget(t.Context(), w.ID, w.Stamp)
	ok(t, err)
	if now := h.plan(t, Ask{}); len(now.Waiting) != 0 || now.Source.Free.Amount != free.Amount+2000 {
		t.Errorf("forgotten money is free again: %v, before %v", now.Source.Free, free)
	}
	if _, err := h.Transferred(t.Context(), w.ID, w.Stamp); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("it is gone: %v", err)
	}
}

func TestATransferNobodyCanMakeLeavesTheList(t *testing.T) {
	h, ask := start(t)
	kerneltest.Seed(t, h.Fixture, kernel.Accounts, holds("other", domain.TypeSavings, usd(0)))
	h.share(t, "s", ask)
	kerneltest.Seed(t, h.Fixture, kernel.Earmarks, domain.Earmark{ID: "old", DestinationID: "other", Amount: usd(5), Currency: "USD"})
	remove := func(id string) {
		do(t, h.Fixture, func(tx *kernel.Tx) error {
			if id == "checking" {
				trip, err := kernel.Require(tx, kernel.Goals, "trip")
				trip.Allocations = nil
				if err := errors.Join(err, kernel.Put(tx, kernel.Goals, trip)); err != nil {
					return err
				}
			}
			_, err := kernel.Delete(tx, kernel.Accounts, id)
			return err
		})
	}
	remove("other")
	if all := kerneltest.All(t, h.Fixture, kernel.Earmarks); len(all) != 1 || all[0].ID != "s/visa" {
		t.Errorf("left %+v", all)
	}
	remove("checking")
	if all := kerneltest.All(t, h.Fixture, kernel.Earmarks); len(all) != 0 {
		t.Errorf("left %+v", all)
	}
}

// Entries of older versions were shown nowhere. They do not say where their money is.
func TestOldEntriesAreOnTheList(t *testing.T) {
	h, _ := start(t)
	kerneltest.Seed(t, h.Fixture, kernel.Earmarks,
		domain.Earmark{ID: "a", DestinationID: "visa", DestinationKind: domain.EarmarkKindDebt, Amount: usd(500), Currency: "USD", CreatedAt: on(1, 5)},
		domain.Earmark{ID: "b", DestinationID: "visa", DestinationKind: domain.EarmarkKindDebt, Amount: usd(300), Currency: "USD", CreatedAt: on(2, 5)})
	p := h.plan(t, Ask{})
	if len(p.Waiting) != 2 || p.Waiting[0].ID != "b" || p.Waiting[1].FromAccountID != "" || !p.Waiting[1].Since.Equal(on(1, 5)) {
		t.Errorf("waiting %+v", p.Waiting)
	}
	same(t, "the debt needs less", *find(t, p, "account:visa").Lacks, usd(1200))
	same(t, "but nobody knows from where", p.Source.Free, usd(50000))
}

func TestConcerns(t *testing.T) {
	rent := domain.Recurring{ID: "rent", Label: "Rent", Amount: usd(-20000), Cadence: domain.CadenceMonthly, NextDue: on(3, 28), AccountID: "bills"}
	open := func(t *testing.T, all ...domain.Goal) home {
		h := household(t, []domain.Account{holds("checking", domain.TypeChecking, usd(50000)), holds("bills", domain.TypeChecking, usd(0)), owes("visa", usd(-90000), 20)}, all...)
		h.rule(t, func(r *Rules) { r.Split = Order })
		return h
	}
	h := open(t)
	if p := h.plan(t, Ask{Amount: some(50000)}); p.Concern != nil || p.Available != usd(50000) {
		t.Errorf("nothing is in the way: %+v", p.Concern)
	}
	// The bill is paid from an account without money, so Home says less than the source has free.
	kerneltest.Seed(t, h.Fixture, kernel.Recurring, rent)
	p := h.plan(t, Ask{Amount: some(40000)})
	if c := p.Concern; c == nil || c.Kind != ConcernSpoken || c.Amount != usd(10000) || !c.Until.Equal(on(3, 31)) || *c.Use != usd(30000) || !p.CanShare {
		t.Errorf("spoken for: %+v", c)
	}
	same(t, "available", p.Available, usd(30000))

	// What stays in cash was compared with the amount instead of with the cash there is (#567).
	h = open(t)
	h.set(t, bills.KeepKey, usd(45000))
	p = h.plan(t, Ask{Amount: some(8000)})
	if p.Keep == nil || *p.Keep != usd(45000) {
		t.Fatalf("keeps %v", p.Keep)
	}
	if c := p.Concern; c == nil || c.Kind != ConcernKeep || c.Amount != usd(42000) || *c.Use != usd(5000) {
		t.Errorf("keep: %+v", c)
	}
	same(t, "available", p.Available, usd(5000))
	if p := h.plan(t, Ask{Amount: some(5000)}); p.Concern != nil {
		t.Errorf("exactly enough stays: %+v", p.Concern)
	}
	h.share(t, "s", Ask{Amount: some(5000)})
	if p := h.plan(t, Ask{Amount: some(1)}); p.Concern == nil || p.Concern.Kind != ConcernKeep || p.Concern.Use != nil || p.Available != usd(0) {
		t.Errorf("what waits is gone from cash: %+v", p.Concern)
	}

	trip := wish("trip", usd(120000))
	trip.TargetDate = on(6, 30)
	h = open(t, trip)
	if p := h.plan(t, Ask{}); p.Concern == nil || p.Concern.Kind != ConcernGoals || p.Concern.Amount != usd(30000) || p.Concern.Use != nil || p.Available != usd(20000) {
		t.Errorf("goals: %+v, %v", p.Concern, p.Available)
	}
	// Bills and goals need $300 of the $500, and visa comes first and takes all.
	if c := h.plan(t, Ask{Amount: some(25000)}).Concern; c.Kind != ConcernSpoken || c.Amount != usd(5000) || *c.Use != usd(20000) {
		t.Errorf("more than can be spent: %+v", c)
	}
	if c := h.plan(t, Ask{Amount: some(20000)}).Concern; c.Kind != ConcernGoals || c.Amount != usd(30000) {
		t.Errorf("the goals can still have their part: %+v", c)
	}
	// All of the $500 is right when the goal gets its $300 of them, and $10 more to it are not.
	to := func(amount int64) Ask {
		return Ask{Amount: some(50000), Fixed: map[string]money.Money{"goal:trip": usd(amount), "account:visa": usd(50000 - amount)}}
	}
	if c := h.plan(t, to(30000)).Concern; c.Kind != ConcernGoals {
		t.Errorf("the goal gets its part: %+v", c)
	}
	if c := h.plan(t, to(29000)).Concern; c.Kind != ConcernSpoken || c.Amount != usd(1000) {
		t.Errorf("$10 are missing: %+v", c)
	}
	if p := h.plan(t, Ask{Amount: some(50001)}); p.Concern.Kind != ConcernShort {
		t.Errorf("short comes first: %+v", p.Concern)
	}
}

func TestWhereMoneyMayBeTakenFrom(t *testing.T) {
	h := household(t, []domain.Account{holds("checking", domain.TypeChecking, usd(100)), holds("rainy", domain.TypeSavings, usd(90000)),
		holds("cd", domain.TypeSavings, usd(100000), func(a *domain.Account) { a.LockUntil = on(9, 1) }), holds("fund", domain.TypeInvestment, usd(5))})
	h.rule(t, func(r *Rules) { r.NeverFromIDs = []string{"rainy"} })
	all, err := h.Sources(t.Context(), "")
	ok(t, err)
	same(t, "sources", all, []Source{{"checking", "The checking", usd(100)}})
	same(t, "rules", h.plan(t, Ask{FromAccountID: "rainy"}).Source.AccountID, "checking")
}

func TestAnAmountThatCannotBeCountedIsAnError(t *testing.T) {
	h, _ := start(t)
	most := usd(1<<63 - 1)
	other, _ := start(t)
	kerneltest.Seed(t, other.Fixture, kernel.Goals, wish("car", usd(5000)))
	if _, err := other.Plan(t.Context(), Ask{Amount: &most, Fixed: map[string]money.Money{"account:visa": most, "goal:trip": most, "goal:car": most}}); !errors.Is(err, money.ErrOverflow) {
		t.Errorf("got %v", err)
	}
	if p := h.plan(t, Ask{Amount: &most}); p.Rest.Amount != most.Amount-7000 || p.CanShare {
		t.Errorf("the most there can be: %v", p.Rest)
	}
}

// Nothing is answered or written from records that cannot be read.
func TestDamagedRecordsStopEverything(t *testing.T) {
	reads := map[string]func(home) error{
		"sources": func(h home) error { _, err := h.Sources(t.Context(), ""); return err },
		"plan":    func(h home) error { _, err := h.Plan(t.Context(), Ask{Amount: some(100)}); return err },
		"rules":   func(h home) error { _, err := h.Rules(t.Context()); return err },
	}
	share := func(h home) error {
		_, err := h.Share(t.Context(), Share{ID: "s", Ask: Ask{Amount: some(100)}})
		return err
	}
	add := func(h home) error {
		_, err := h.AddMix(t.Context(), Mix{ID: "m", Name: "M", Weights: Weights{Debt: 1}})
		return err
	}
	remove := func(tx *kernel.Tx) error { _, err := kernel.Delete(tx, kernel.Accounts, "visa"); return err }
	cmd := func(plan func(*kernel.Tx) error) func(home) error {
		return func(h home) error {
			_, err := h.Do(t.Context(), kernel.Command{Name: "test.do", Needs: kernel.EditRecords, Plan: plan})
			return err
		}
	}
	for _, tt := range []struct {
		table, id string
		run       map[string]func(home) error
	}{
		{"accounts", "x", reads}, {"goals", "x", reads}, {"transactions", "x", reads}, {"earmarks", "x", reads}, {"allocprofiles", "x", reads}, {"settings", "app", reads},
		{"members", "x", map[string]func(home) error{"plan": reads["plan"], "share": share}},
		{"earmarks", "x", map[string]func(home) error{"share": share, "an account removed": cmd(remove)}},
		{"settings", "app", map[string]func(home) error{"add": add}},
		{"accounts", "x", map[string]func(home) error{"add": add}},
		{"allocprofiles", "x", map[string]func(home) error{"add": add}},
	} {
		for name, run := range tt.run {
			t.Run(tt.table+" "+name, func(t *testing.T) {
				h, ask := start(t)
				h.share(t, "first", ask)
				h.Unreadable("a record is damaged on purpose")
				h.Store.Write(t, tt.table, tt.id, "damaged")
				before := h.Store.Dump()
				if err := run(h); err == nil {
					t.Error("nothing was said")
				}
				if !reflect.DeepEqual(h.Store.Dump(), before) {
					t.Error("something was changed")
				}
			})
		}
	}
}

// Amounts that cannot be added up are an error, and nobody is told a wrong one.
func TestTransfersInCurrenciesWithoutARate(t *testing.T) {
	h, _ := start(t)
	h.Unreadable("yen have no rate")
	kerneltest.Seed(t, h.Fixture, kernel.Accounts, holds("tokyo", domain.TypeSavings, money.New(5, "JPY")))
	kerneltest.Seed(t, h.Fixture, kernel.Earmarks, domain.Earmark{ID: "a", DestinationID: "tokyo", Amount: usd(500)}, domain.Earmark{ID: "b", DestinationID: "gone", Amount: money.New(7, "")})
	p := h.plan(t, Ask{})
	got := map[string]money.Money{}
	for _, w := range p.Waiting {
		got[w.ID] = w.Arrives
	}
	same(t, "as much as is known", got, map[string]money.Money{"a": usd(500), "b": usd(7)})
}

func TestALimitInACurrencyThatIsGone(t *testing.T) {
	h, _ := start(t)
	h.rule(t, func(r *Rules) { r.Most = some(100) })
	h.Unreadable("dollars lose their rate")
	do(t, h.Fixture, func(tx *kernel.Tx) error {
		household, err := kernel.Settings(tx)
		household.BaseCurrency, household.FXRates = "EUR", nil
		return errors.Join(err, kernel.PutSettings(tx, household))
	})
	p := h.plan(t, Ask{})
	if len(p.Places) != 0 || p.Source != nil || len(p.Opening.Missing) != 1 {
		t.Errorf("nothing can be compared: %+v", p)
	}
	kerneltest.Seed(t, h.Fixture, kernel.Accounts, holds("konto", domain.TypeChecking, money.New(900, "EUR")), holds("glas", domain.TypeChecking, money.New(0, "EUR")))
	if p := h.plan(t, Ask{}); find(t, p, "account:glas").Most != nil {
		t.Errorf("the limit is not known: %+v", p.Places)
	}
}

// One step is enough: the suggested amount used to be all that is in the account, and pressing it brought
// up the next warning. What a person chose for a place stays when an amount fits with that.
func TestTheSuggestedAmountRaisesNoOtherConcern(t *testing.T) {
	h := household(t, []domain.Account{holds("checking", domain.TypeChecking, usd(500000)), owes("visa", usd(-900000), 20), owes("loan", usd(-900000), 9)})
	h.rule(t, func(r *Rules) { r.Split = Order })
	kerneltest.Seed(t, h.Fixture, kernel.Recurring, rentOf(120000))
	h.set(t, bills.KeepKey, usd(100000))
	for _, tt := range []struct {
		name  string
		ask   Ask
		kind  ConcernKind
		use   int64
		again bool
	}{
		{"more than there is", Ask{Amount: some(600000)}, ConcernShort, 280000, false},
		{"less than is kept would stay", Ask{Amount: some(370000)}, ConcernKeep, 280000, false},
		{"with a part that fits", Ask{Amount: some(370000), Fixed: map[string]money.Money{"account:loan": usd(70000)}}, ConcernKeep, 280000, false},
		{"with a part that is too much", Ask{Amount: some(370000), Fixed: map[string]money.Money{"account:loan": usd(300000)}}, ConcernKeep, 280000, true},
	} {
		c := h.plan(t, tt.ask).Concern
		if c == nil || c.Kind != tt.kind || c.Use == nil || *c.Use != usd(tt.use) || c.Anew != tt.again {
			t.Errorf("%s: %+v", tt.name, c)
			continue
		}
		next := Ask{Amount: c.Use, Fixed: tt.ask.Fixed}
		if c.Anew {
			next.Fixed = nil
		}
		if better := h.plan(t, next); better.Concern != nil || better.Over != nil {
			t.Errorf("%s: the suggested %v raises %+v", tt.name, c.Use, better.Concern)
		}
	}
}

// When every amount raises a warning, the one about too little in the account still says how much there is.
func TestTheSuggestedAmountWhenNoneIsWithoutConcern(t *testing.T) {
	h := household(t, []domain.Account{holds("checking", domain.TypeChecking, usd(500000)), owes("visa", usd(-900000), 20)})
	h.rule(t, func(*Rules) {})
	h.set(t, bills.KeepKey, usd(600000))
	c := h.plan(t, Ask{Amount: some(500001)}).Concern
	if c == nil || c.Kind != ConcernShort || c.Use == nil || *c.Use != usd(500000) {
		t.Fatalf("got %+v", c)
	}
	if next := h.plan(t, Ask{Amount: c.Use}).Concern; next == nil || next.Kind != ConcernKeep || next.Use != nil {
		t.Errorf("then %+v", next)
	}
}
