// SPDX-License-Identifier: MIT

package saving_test

import (
	"math"
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread/saving"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/safespend"
)

func toSpend(t *testing.T, b saving.Book, view saving.View) saving.ToSpend {
	t.Helper()
	out, err := b.ToSpend(view)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// dated is a goal that asks for an amount a month: a seventh of what it wants, from March to September.
func dated(id string, owner string, part int64) domain.Goal {
	return domain.Goal{ID: id, Name: id, OwnerID: owner, Scope: domain.ScopeShared, TargetAmount: usd(7 * part), CurrentAmount: usd(0), TargetDate: day(9, 18)}
}

// household has $5,000 in checking and €100 in savings, with something of every part.
func household(t *testing.T) *kerneltest.Fixture {
	t.Helper()
	f := home(t, account("chk", domain.TypeChecking, usd(500000)), account("sav", domain.TypeSavings, in("EUR", 10000)), account("fund", domain.TypeInvestment, usd(900000)))
	kerneltest.Seed(t, f, kernel.Members, domain.Member{ID: "ann", Name: "Ann"}, domain.Member{ID: "ben", Name: "Ben"})
	kerneltest.Seed(t, f, kernel.Recurring, bill("rent", usd(-40000), day(3, 31)), bill("late", usd(-30000), day(3, 10)))
	loose := goal("loose", money.Money{})
	loose.AccountID, loose.CurrentAmount = "chk", usd(80000)
	kerneltest.Seed(t, f, kernel.Goals, goal("car", usd(50000)), dated("trip", "ann", 10000), loose)
	kerneltest.Seed(t, f, kernel.Earmarks, domain.Earmark{ID: "later", FromID: "chk", DestinationID: "fund", DestinationKind: domain.EarmarkKindAccount, Amount: usd(700), Currency: "USD"})
	return f
}

func TestToSpendNamesEveryPart(t *testing.T) {
	s := toSpend(t, read(t, household(t)), saving.View{})
	for name, part := range map[string]struct {
		got  kernel.Total
		want int64
	}{
		"cash": {s.Cash, 512500}, "late": {s.Late, 30000}, "bills": {s.Bills, 40000}, "aside": {s.Aside, 50000}, "goals": {s.Goals, 10000},
		"planned": {s.Planned, 700}, "left": {s.Left, 381800}, "loose": {s.Loose, 80000},
	} {
		if part.got.Amount != usd(part.want) || !part.got.Complete() {
			t.Errorf("%s: %+v, want %d", name, part.got, part.want)
		}
	}
	if s.Verdict != safespend.Free || s.Lacking != usd(0) || !s.Until.Equal(day(3, 31)) || len(s.Accounts) != 2 || len(s.Owed.All()) != 2 {
		t.Errorf("%+v", s)
	}
}

// R7-14-1: overdrawn cash accounts are not part of Cash, come off first as Overdrawn, name any
// missing exchange rate, and follow the member filter.
func TestToSpendTakesOffOverdrawnAccounts(t *testing.T) {
	f := household(t)
	over := account("over", domain.TypeChecking, usd(-182000))
	over.OwnerID = "ann"
	overCHF := account("over-chf", domain.TypeChecking, in("CHF", -500))
	kerneltest.Seed(t, f, kernel.Accounts, over, overCHF)

	b := read(t, f)
	whole := toSpend(t, b, saving.View{})
	if whole.Cash.Amount != usd(512500) || whole.Overdrawn.Amount != usd(182000) ||
		!slices.Equal(whole.Overdrawn.Missing, []string{"CHF"}) || !slices.Equal(whole.Left.Missing, []string{"CHF"}) ||
		whole.Left.Amount != usd(381800-182000) || whole.Verdict != safespend.Free {
		t.Fatalf("whole: %+v", whole)
	}
	if sum := whole.Overdrawn.Amount.Amount + whole.Late.Amount.Amount + whole.Bills.Amount.Amount +
		whole.Aside.Amount.Amount + whole.Goals.Amount.Amount + whole.Planned.Amount.Amount +
		whole.Keep.Amount + whole.Left.Amount.Amount; sum != whole.Cash.Amount.Amount {
		t.Fatalf("whole lines sum to %d, want %d", sum, whole.Cash.Amount.Amount)
	}

	// Ben does not see Ann's overdrawn account, only the shared accounts (including over-chf).
	ben := toSpend(t, b, saving.View{Member: true, Account: func(id string) bool { return id != "over" }})
	if !ben.Overdrawn.Amount.IsZero() || !slices.Equal(ben.Overdrawn.Missing, []string{"CHF"}) || ben.Left.Amount != usd(381800) {
		t.Fatalf("ben: %+v", ben)
	}

	// Only an overdrawn cash account: Cash is $0, Overdrawn is $500, Left is -$500, Verdict is Short.
	onlyOver := toSpend(t, read(t, home(t, account("broke", domain.TypeChecking, usd(-50000)))), saving.View{})
	if !onlyOver.Cash.Amount.IsZero() || onlyOver.Overdrawn.Amount != usd(50000) ||
		onlyOver.Left.Amount != usd(-50000) || onlyOver.Verdict != safespend.Short || onlyOver.Lacking != usd(50000) ||
		len(onlyOver.Accounts) != 0 || len(onlyOver.OverdrawnAccounts) != 1 {
		t.Fatalf("onlyOver: %+v", onlyOver)
	}
}

// A goal that counts on growth asks for less, and what it would ask for without it is named (#712).
func TestToSpendNamesWhatGoalsAskForWithoutGrowth(t *testing.T) {
	f := household(t)
	if s := toSpend(t, read(t, f), saving.View{}); s.GoalsFlat != nil {
		t.Errorf("nothing grows, and it names %v", s.GoalsFlat)
	}
	// $7,500 of $80,000 in 35 months at 5% a year: docs/adr/0002-money.md. The trip asks for $100 beside it.
	house := goal("house", usd(750000))
	house.TargetAmount, house.TargetDate, house.ExpectedReturnBips = usd(8000000), day(3, 1).AddDate(2, 11, 0), 500
	kerneltest.Seed(t, f, kernel.Goals, house)
	s := toSpend(t, read(t, f), saving.View{})
	if s.Goals.Amount != usd(190184+10000) || s.GoalsFlat == nil || *s.GoalsFlat != usd(207143+10000) {
		t.Errorf("the goals ask for %v, and without growth for %v", s.Goals.Amount, s.GoalsFlat)
	}
	// Who does not see that goal does not read of growth.
	s = toSpend(t, read(t, f), saving.View{Goal: func(g domain.Goal) bool { return g.ID != "house" }})
	if s.Goals.Amount != usd(10000) || s.GoalsFlat != nil {
		t.Errorf("without the house it is %v and %v", s.Goals.Amount, s.GoalsFlat)
	}
	// An amount a month that somebody chose is what it is, with growth and without.
	house.MonthlyContribution = usd(100000)
	kerneltest.Seed(t, f, kernel.Goals, house)
	if s = toSpend(t, read(t, f), saving.View{}); s.Goals.Amount != usd(110000) || s.GoalsFlat != nil {
		t.Errorf("with an amount of its own it is %v and %v", s.Goals.Amount, s.GoalsFlat)
	}
}

// The amount to keep stays once every other part has its own. It never makes the answer negative, and
// what is missing of it is named.
func TestToSpendLeavesTheAmountToKeep(t *testing.T) {
	for name, c := range map[string]struct {
		stored                    string
		keep, lacking, left, need int64
		verdict                   safespend.Verdict
	}{
		"nobody set one": {"", 0, 0, 381800, 0, safespend.Free},
		"none":           {`{"Amount":0,"Currency":"USD"}`, 0, 0, 381800, 0, safespend.Free},
		"some":           {`{"Amount":100000,"Currency":"USD"}`, 100000, 0, 281800, 0, safespend.Free},
		"in euros":       {`{"Amount":100000,"Currency":"EUR"}`, 125000, 0, 256800, 0, safespend.Free},
		"to the cent":    {`{"Amount":381800,"Currency":"USD"}`, 381800, 0, 0, 0, safespend.Spent},
		"not enough":     {`{"Amount":400000,"Currency":"USD"}`, 381800, 18200, 0, 18200, safespend.KeepShort},
	} {
		f := household(t)
		if c.stored != "" {
			f.Store.Write(t, "appkv", bills.KeepKey, c.stored)
		}
		b := read(t, f)
		s := toSpend(t, b, saving.View{})
		if s.Keep != usd(c.keep) || s.KeepLacking != usd(c.lacking) || s.Left.Amount != usd(c.left) || s.Lacking != usd(c.need) || s.Verdict != c.verdict || s.Aside.Amount != usd(50000) {
			t.Errorf("%s: %+v", name, s)
		}
		if s = toSpend(t, b, saving.View{Member: true}); s.Keep != usd(0) || s.KeepLacking != usd(0) || s.Left.Amount != usd(381800) || s.Verdict != safespend.Free {
			t.Errorf("%s, for a member: %+v", name, s)
		}
	}
}

// For one member, what is set aside in the accounts in view counts whoever owns the goal, and only the
// goals in view ask for something.
func TestToSpendOfOneMember(t *testing.T) {
	b := read(t, household(t))
	bens := func(g domain.Goal) bool { return g.OwnerID != "ann" }
	s := toSpend(t, b, saving.View{Goal: bens})
	if s.Aside.Amount != usd(50000) || s.Goals.Amount != usd(0) || s.Left.Amount != usd(391800) {
		t.Errorf("without Ann's goals: %+v", s)
	}
	s = toSpend(t, b, saving.View{Account: func(id string) bool { return id == "sav" }, Goal: bens})
	if s.Cash.Amount != usd(12500) || s.Left.Amount != usd(12500) || !s.Loose.Amount.IsZero() || len(s.Accounts) != 1 || len(s.Owed.All()) != 0 {
		t.Errorf("only the savings: %+v", s)
	}
	s = toSpend(t, b, saving.View{Account: func(string) bool { return false }})
	if len(s.Accounts) != 0 || !s.Cash.Amount.IsZero() {
		t.Errorf("no account: %+v", s)
	}
}

// #885: archiving or hiding the funding account of a recurring debt payment must not resurrect the
// debt's raw minimum payment as an open bill.
func TestArchivingAFundingAccountDoesNotResurrectADebtMinimum(t *testing.T) {
	archived := account("old-chk", domain.TypeChecking, usd(500000))
	archived.Archived = true
	live := account("live-chk", domain.TypeChecking, usd(200000))
	other := account("other-chk", domain.TypeChecking, usd(100000))
	loan := account("loan", domain.TypeLoan, usd(-1000000))
	loan.Class, loan.DueDayOfMonth, loan.MinPayment = domain.ClassLiability, 25, usd(32000)
	otherLoan := account("other-loan", domain.TypeLoan, usd(-500000))
	otherLoan.Class, otherLoan.DueDayOfMonth, otherLoan.MinPayment = domain.ClassLiability, 27, usd(15000)
	f := home(t, archived, live, other, loan, otherLoan)
	payLoan := bill("pay-loan", usd(-32000), day(3, 25))
	payLoan.AccountID = "old-chk"
	payOther := bill("pay-other", usd(-15000), day(3, 27))
	payOther.AccountID = "other-chk"
	rent := bill("rent", usd(-40000), day(3, 31))
	rent.AccountID = "live-chk"
	kerneltest.Seed(t, f, kernel.Recurring, payLoan, payOther, rent)

	b := read(t, f)
	whole := toSpend(t, b, saving.View{})
	if whole.Bills.Amount != usd(55000) || len(whole.Owed.Late) != 0 || len(whole.Owed.Open) != 2 {
		t.Fatalf("whole: %+v, owed %+v", whole, whole.Owed)
	}
	for _, b := range whole.Owed.All() {
		if b.AccountID == "loan" || b.AccountID == "recurring:pay-loan" || b.AccountID == "other-loan" {
			t.Errorf("whole resurrected or kept archived-funded debt bill: %+v", b)
		}
	}

	activeOnly := toSpend(t, b, saving.View{Account: func(id string) bool { return id != "old-chk" }})
	if activeOnly.Bills.Amount != usd(55000) || len(activeOnly.Owed.Late) != 0 || len(activeOnly.Owed.Open) != 2 {
		t.Fatalf("activeOnly: %+v, owed %+v", activeOnly, activeOnly.Owed)
	}
	for _, b := range activeOnly.Owed.All() {
		if b.AccountID == "loan" || b.AccountID == "recurring:pay-loan" || b.AccountID == "other-loan" {
			t.Errorf("activeOnly resurrected or kept archived-funded debt bill: %+v", b)
		}
	}

	member := toSpend(t, b, saving.View{Member: true, Account: func(id string) bool { return id == "live-chk" || id == "loan" || id == "other-loan" }})
	if member.Bills.Amount != usd(40000) || len(member.Owed.Late) != 0 || len(member.Owed.Open) != 1 || member.Owed.Open[0].AccountID != "recurring:rent" {
		t.Errorf("member: %+v, owed %+v", member, member.Owed)
	}
}

// Whatever has no exchange rate is named, and never counts as nothing.
func TestToSpendNamesWhatHasNoRate(t *testing.T) {
	f := household(t)
	kerneltest.Seed(t, f, kernel.Accounts, account("swiss", domain.TypeSavings, in("CHF", 700)))
	yen := bill("yen", in("JPY", -900), day(3, 20))
	kerneltest.Seed(t, f, kernel.Recurring, yen)
	kerneltest.Seed(t, f, kernel.Goals, goal("won", in("KRW", 5000)))
	s := toSpend(t, read(t, f), saving.View{})
	if s.Cash.Amount != usd(512500) || !slices.Equal(s.Cash.Missing, []string{"CHF"}) || !slices.Equal(s.Bills.Missing, []string{"JPY"}) ||
		!slices.Equal(s.Aside.Missing, []string{"KRW"}) || !slices.Equal(s.Left.Missing, []string{"CHF", "JPY", "KRW"}) {
		t.Errorf("%+v", s)
	}
	// The amounts that have a rate still count.
	if s.Aside.Amount != usd(50000) || s.Left.Amount != usd(381800) {
		t.Errorf("%+v", s)
	}
}

// Setting money aside this month moves it from what goals ask for to what is set aside, and leaves the
// same to spend.
func TestSettingAsideLeavesTheSameToSpend(t *testing.T) {
	b := read(t, household(t))
	before := toSpend(t, b, saving.View{})
	for _, amount := range []int64{1, 3000, 10000} {
		goals := slices.Clone(b.All)
		i := slices.IndexFunc(goals, func(g domain.Goal) bool { return g.ID == "trip" })
		goals[i].Allocations = []domain.GoalAllocation{{AccountID: "chk", Amount: usd(amount)}}
		goals[i].Contributions = []domain.GoalContribution{{ID: "x", Amount: usd(amount), At: day(3, 18)}}
		with, err := b.With(goals)
		if err != nil {
			t.Fatal(err)
		}
		after := toSpend(t, with, saving.View{})
		if after.Left.Amount != before.Left.Amount || after.Aside.Amount != usd(50000+amount) || after.Goals.Amount != usd(10000-amount) {
			t.Errorf("after setting %d aside: %+v", amount, after)
		}
	}
}

// Goals, Accounts and Home count the same money as set aside: per account what goalplan.Room says, and
// at most what is in it.
func TestRoomAndToSpendAgreeOnWhatIsSetAside(t *testing.T) {
	random := rand.New(rand.NewPCG(5, 84))
	f := home(t, account("a", domain.TypeChecking, usd(100000)), account("b", domain.TypeSavings, usd(20000)), account("c", domain.TypeCash, usd(-500)))
	book := read(t, f)
	for range 400 {
		var all []domain.Goal
		for i := range random.IntN(6) {
			g := goal(string(rune('m'+i)), money.Money{})
			g.Archived = random.IntN(4) == 0
			if random.IntN(4) == 0 {
				g.PausedUntil = day(6, 1)
			}
			if random.IntN(4) == 0 {
				g.TargetAmount = usd(1)
			}
			for _, id := range []string{"a", "b", "c"} {
				if random.IntN(2) == 0 {
					g.Allocations = append(g.Allocations, domain.GoalAllocation{AccountID: id, Amount: in([]string{"USD", "EUR"}[random.IntN(2)], random.Int64N(40000))})
				}
			}
			all = append(all, g)
		}
		b, err := book.With(all)
		if err != nil {
			t.Fatal(err)
		}
		want := int64(0)
		for _, id := range []string{"a", "b", "c"} {
			room, _ := b.Holder(id)
			want += min(max(room.Balance.Amount, 0), room.Aside.Amount)
		}
		if got := toSpend(t, b, saving.View{}).Aside; got.Amount != usd(want) || !got.Complete() {
			t.Fatalf("Goals says %d and Home %+v for %+v", want, got, all)
		}
	}
}

func TestToSpendDoesNotFit(t *testing.T) {
	b, err := read(t, home(t, account("chk", domain.TypeChecking, usd(100)))).With([]domain.Goal{dated("a", "ann", math.MaxInt64/8), dated("b", "ann", math.MaxInt64/8)})
	if err != nil {
		t.Fatal(err)
	}
	b.Goals[0].Needs, b.Goals[1].Needs = usd(math.MaxInt64), usd(math.MaxInt64)
	if _, err := b.ToSpend(saving.View{}); err == nil {
		t.Error("a sum that does not fit is told as if it did")
	}
}

func TestEverydayLeavesTheBillsOut(t *testing.T) {
	f := home(t, account("chk", domain.TypeChecking, usd(500000)))
	usual(t, f, 300000, 100000)
	kerneltest.Seed(t, f, kernel.Recurring, bill("rent", usd(-60000), day(3, 31)))
	var paid []domain.Transaction
	for i, d := range []time.Time{day(-0, 2), day(1, 2), day(2, 2)} {
		id := string(rune('a' + i))
		paid = append(paid, domain.Transaction{ID: "rent-" + id, AccountID: "chk", Date: d, Amount: usd(-60000), Payee: " the RENT "},
			domain.Transaction{ID: "auto-" + id, AccountID: "chk", Date: d, Amount: usd(-3000), Payee: "Net", Source: domain.TxnSourceRecurring})
	}
	kerneltest.Seed(t, f, kernel.Transactions, paid...)
	b := read(t, f)
	everyday, err := b.Everyday()
	if err != nil || everyday == nil || *everyday != usd(100000) || b.Month.Spending != usd(163000) {
		t.Errorf("%v of %v, %v", everyday, b.Month.Spending, err)
	}
	if none, err := read(t, home(t)).Everyday(); err != nil || none != nil {
		t.Errorf("without a usual month: %v, %v", none, err)
	}
}

func TestPaydayIsTheNextIncomeAfterToday(t *testing.T) {
	f := home(t, account("chk", domain.TypeChecking, usd(500000)))
	if at, err := read(t, f).Payday(40); err != nil || !at.IsZero() {
		t.Errorf("without income: %v, %v", at, err)
	}
	kerneltest.Seed(t, f, kernel.Recurring, bill("today", usd(100000), day(3, 18)), bill("pay", usd(100000), day(3, 27)), bill("rent", usd(-60000), day(3, 20)))
	for days, want := range map[int]time.Time{40: day(3, 27), 9: day(3, 27), 8: {}} {
		if at, err := read(t, f).Payday(days); err != nil || !at.Equal(want) {
			t.Errorf("within %d days: %v, %v", days, at, err)
		}
	}
}

func TestToSpendReusedBalancesParity(t *testing.T) {
	f := household(t)
	arch := account("arch", domain.TypeChecking, usd(99999))
	arch.Archived = true
	jpy := account("jpy", domain.TypeSavings, in("JPY", 5000))
	kerneltest.Seed(t, f, kernel.Accounts, arch, jpy)
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "t1", AccountID: "chk", Date: day(3, 10), Amount: usd(-12000), Splits: []domain.CategorySplit{{CategoryID: "a", Amount: usd(-7000)}, {CategoryID: "b", Amount: usd(-5000)}}},
		domain.Transaction{ID: "t2", AccountID: "chk", Date: day(3, 10), Amount: usd(2000)},
		domain.Transaction{ID: "t3", AccountID: "chk", Date: day(4, 5), Amount: usd(-50000)}, // future
		domain.Transaction{ID: "t4", AccountID: "chk", TransferAccountID: "sav", TransferGroupID: "g", Date: day(3, 15), Amount: usd(-10000)},
		domain.Transaction{ID: "t5", AccountID: "sav", TransferAccountID: "chk", TransferGroupID: "g", Date: day(3, 15), Amount: in("EUR", 8000)},
		domain.Transaction{ID: "t6", AccountID: "arch", Date: day(3, 12), Amount: usd(-1000)},
		domain.Transaction{ID: "t7", AccountID: "jpy", Date: day(3, 12), Amount: in("JPY", 1000)},
	)
	b := read(t, f)
	whole := toSpend(t, b, saving.View{})
	chkOnly := toSpend(t, b, saving.View{Account: func(id string) bool { return id == "chk" }})
	savOnly := toSpend(t, b, saving.View{Account: func(id string) bool { return id == "sav" }})
	if whole.Cash.Amount != usd(480000+22500) || !slices.Equal(whole.Cash.Missing, []string{"JPY"}) {
		t.Fatalf("whole cash = %+v", whole.Cash)
	}
	if chkOnly.Cash.Amount != usd(480000) || !chkOnly.Cash.Complete() {
		t.Fatalf("chkOnly cash = %+v", chkOnly.Cash)
	}
	if savOnly.Cash.Amount != usd(22500) || !savOnly.Cash.Complete() {
		t.Fatalf("savOnly cash = %+v", savOnly.Cash)
	}
	// Dollars on an account in euros are left out of the balance, which the app says. They hide no figure.
	f.Broken("bad intentionally stores USD on a EUR account", integrity.CheckCurrencyMismatch)
	kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: "bad", AccountID: "sav", Date: day(3, 12), Amount: usd(100)})
	if got := toSpend(t, read(t, f), saving.View{}).Cash; got.Amount != whole.Cash.Amount || !slices.Equal(got.Missing, whole.Cash.Missing) {
		t.Errorf("with a transaction in another currency the cash = %+v, want %+v", got, whole.Cash)
	}
}
