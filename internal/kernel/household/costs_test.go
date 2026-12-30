// SPDX-License-Identifier: MIT

package household_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/csvsafe"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestSplitting(t *testing.T) {
	h := open(t)
	byParts := func(minor int64, n map[string]*int) household.CostDraft {
		d := cost("c", usd(minor), "ana", "cleo", "ana", "ben")
		d.How, d.Parts = household.ByParts, n
		return d
	}
	for _, test := range []struct {
		name  string
		draft household.CostDraft
		want  []int64
	}{
		{"the first people get what is left over", cost("c", usd(100), "ana", "cleo", "ana", "ben"), []int64{34, 33, 33}},
		{"yen have no cents", cost("c", usd(2), "ana", "cleo", "ana", "ben"), []int64{1, 1, 0}},
		{"by parts", byParts(1000, map[string]*int{"ana": ptr(2), "ben": ptr(1), "cleo": ptr(1)}), []int64{500, 250, 250}},
		{"the one cut the most gets the cent", byParts(100, map[string]*int{"ana": ptr(1), "ben": ptr(2), "cleo": ptr(4)}), []int64{14, 29, 57}},
		{"and the first when it is the same", byParts(100, map[string]*int{"ana": ptr(1), "ben": ptr(1), "cleo": ptr(4)}), []int64{17, 17, 66}},
		{"a part that is missing is one", byParts(400, map[string]*int{"ana": ptr(2), "ben": nil}), []int64{200, 100, 100}},
		{"somebody can bear nothing", byParts(400, map[string]*int{"ana": ptr(0), "ben": ptr(1), "cleo": ptr(3)}), []int64{0, 100, 300}},
	} {
		got, err := h.Parts(t.Context(), test.draft)
		if err != nil {
			t.Fatalf("%s: %v", test.name, err)
		}
		ids, amounts := parts(got)
		same(t, test.name, ids, []string{"ana", "ben", "cleo"})
		same(t, test.name, amounts, test.want)
	}

	h.split(t, byParts(100, map[string]*int{"ana": ptr(1), "ben": ptr(1), "cleo": ptr(4)}))
	h.split(t, byParts(100, map[string]*int{"ana": ptr(1), "ben": ptr(1), "cleo": ptr(4)}))
	if saved := kerneltest.All(t, h.Fixture, kernel.SharedExpenses); len(saved) != 1 || !saved[0].Date.Equal(h.Today()) || !saved[0].CreatedAt.Equal(h.Now()) {
		t.Errorf("saved twice: %+v", saved)
	}
	details, err := h.Open(t.Context(), "c")
	if err != nil {
		t.Fatal(err)
	}
	_, amounts := parts(details.Cost.Parts)
	same(t, "what was saved", amounts, []int64{17, 17, 66})
}

func TestACostThatIsRefused(t *testing.T) {
	h := open(t)
	kerneltest.Seed(t, h.Fixture, kernel.Accounts, domain.Account{ID: "yen", Name: "Yen", OwnerID: "ana", Currency: "JPY", Class: domain.ClassAsset, Type: domain.TypeChecking, OpeningBalance: money.New(0, "JPY")})
	for _, test := range []struct {
		name   string
		change func(*household.CostDraft)
		want   []string
	}{
		{"no amount", func(d *household.CostDraft) { d.Amount = nil }, []string{"amount amount"}},
		{"zero", func(d *household.CostDraft) { d.Amount = ptr(usd(0)) }, []string{"amount amount"}},
		{"below zero", func(d *household.CostDraft) { d.Amount = ptr(usd(-1)) }, []string{"amount amount"}},
		{"another currency than its own", func(d *household.CostDraft) { d.Currency = "JPY" }, []string{"currency currency"}},
		{"a currency nobody uses", func(d *household.CostDraft) { d.Amount, d.Currency = ptr(money.New(1, "CHF")), "CHF" }, []string{"currency currency"}},
		{"nobody paid", func(d *household.CostDraft) { d.PayerID = "" }, []string{"payerId payer"}},
		{"a stranger paid", func(d *household.CostDraft) { d.PayerID = "eve" }, []string{"payerId personGone"}},
		{"nobody shares it", func(d *household.CostDraft) { d.SharedBy = nil }, []string{"sharedBy sharedBy"}},
		{"a stranger shares it", func(d *household.CostDraft) { d.SharedBy = []string{"ana", "eve"} }, []string{"sharedBy personGone"}},
		{"only the payer", func(d *household.CostDraft) { d.SharedBy = []string{"ana"} }, []string{"sharedBy onlyPayer"}},
		{"only the payer bears a cent", func(d *household.CostDraft) { d.Amount = ptr(usd(1)) }, []string{"amount splitTooSmall"}},
		{"tomorrow", func(d *household.CostDraft) { d.Day = day(time.March, 19) }, []string{"day futureDay"}},
		{"too long", func(d *household.CostDraft) { d.What = strings.Repeat("ä", 201) }, []string{"what long"}},
		{"no such division", func(d *household.CostDraft) { d.How = "" }, []string{"how division"}},
		{"as saved, which it never was", func(d *household.CostDraft) { d.How = household.AsSaved }, []string{"how division"}},
		{"parts out of range", func(d *household.CostDraft) {
			d.How, d.Parts = household.ByParts, map[string]*int{"ana": ptr(-1), "ben": ptr(1001)}
		}, []string{"parts.ana partsRange", "parts.ben partsRange"}},
		{"no parts at all", func(d *household.CostDraft) {
			d.How, d.Parts = household.ByParts, map[string]*int{"ana": ptr(0), "ben": ptr(0)}
		}, []string{"parts.ana partsNone"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			draft := cost("c", usd(100), "ana", "ana", "ben")
			test.change(&draft)
			before := h.Store.Dump()
			_, err := h.Parts(t.Context(), draft)
			refused(t, err, test.want...)
			_, err = h.Split(t.Context(), draft)
			refused(t, err, test.want...)
			same(t, "saved data", h.Store.Dump(), before)
		})
	}
	h.split(t, cost("yen", money.New(100, "JPY"), "ana", "ana", "ben"))
}

// Nobody's part moves by a cent when only the words of a cost change, whoever joined since.
func TestEditingACost(t *testing.T) {
	h := open(t)
	draft := cost("c", usd(100), "ana", "ana", "ben", "cleo")
	h.split(t, draft)
	edit := func(change func(*household.CostDraft)) error {
		form, err := h.CostForm(t.Context(), "c")
		if err != nil {
			t.Fatal(err)
		}
		change(&form.Edit.CostDraft)
		_, err = h.EditCost(t.Context(), form.Edit)
		return err
	}
	saved := func() []int64 {
		details, err := h.Open(t.Context(), "c")
		if err != nil {
			t.Fatal(err)
		}
		_, amounts := parts(details.Cost.Parts)
		return amounts
	}
	// Ana has the cent. Now she comes last, and would not get it.
	ana := kerneltest.All(t, h.Fixture, kernel.Members)[0]
	ana.Order = 9
	kerneltest.Seed(t, h.Fixture, kernel.Members, ana)
	if err := edit(func(d *household.CostDraft) { d.What, d.Day = "  Dinner ", day(time.March, 1) }); err != nil {
		t.Fatal(err)
	}
	same(t, "ben, cleo, ana", saved(), []int64{33, 33, 34})
	got := kerneltest.All(t, h.Fixture, kernel.SharedExpenses)[0]
	same(t, "what", got.Desc, "Dinner")
	if !got.CreatedAt.Equal(h.Now()) {
		t.Errorf("created at %v", got.CreatedAt)
	}
	if err := edit(func(d *household.CostDraft) { d.Amount = ptr(usd(200)) }); err != nil {
		t.Fatal(err)
	}
	same(t, "a new amount is divided anew", saved(), []int64{67, 67, 66})

	form, err := h.CostForm(t.Context(), "c")
	if err != nil {
		t.Fatal(err)
	}
	if err := edit(func(d *household.CostDraft) { d.What = "Lunch" }); err != nil {
		t.Fatal(err)
	}
	if _, err := h.EditCost(t.Context(), form.Edit); !errors.Is(err, kernel.ErrConflict) {
		t.Errorf("an old stamp: %v", err)
	}
}

func TestAsSaved(t *testing.T) {
	h := open(t)
	old := domain.SharedExpense{ID: "c", PayerID: "ana", Date: day(time.March, 2), Shares: []domain.SharedExpenseShare{{MemberID: "ben", Amount: usd(70)}, {MemberID: "ana", Amount: usd(30)}}}
	kerneltest.Seed(t, h.Fixture, kernel.SharedExpenses, old)
	form, err := h.CostForm(t.Context(), "c")
	if err != nil {
		t.Fatal(err)
	}
	if form.Edit.How != household.AsSaved || !form.AsSaved {
		t.Fatalf("form %+v", form)
	}
	form.Edit.What = "Dinner"
	if _, err := h.EditCost(t.Context(), form.Edit); err != nil {
		t.Fatal(err)
	}
	details, err := h.Open(t.Context(), "c")
	if err != nil {
		t.Fatal(err)
	}
	_, amounts := parts(details.Cost.Parts)
	same(t, "parts", amounts, []int64{30, 70})

	for name, change := range map[string]func(*household.CostDraft){
		"another amount": func(d *household.CostDraft) { d.Amount = ptr(usd(101)) },
		"another person": func(d *household.CostDraft) { d.SharedBy = []string{"ana", "cleo"} },
		"one more":       func(d *household.CostDraft) { d.SharedBy = append(d.SharedBy, "cleo") },
	} {
		form, err := h.CostForm(t.Context(), "c")
		if err != nil {
			t.Fatal(err)
		}
		change(&form.Edit.CostDraft)
		_, err = h.EditCost(t.Context(), form.Edit)
		t.Log(name)
		refused(t, err, "how division")
	}
}

// The numbers of parts are shown only while they explain the amounts.
func TestHowACostWasDivided(t *testing.T) {
	h := open(t)
	for _, test := range []struct {
		name    string
		amounts [2]int64
		parts   map[string]int
		want    household.Division
	}{
		{"equal", [2]int64{50, 50}, nil, household.Equally},
		{"a cent apart", [2]int64{50, 51}, nil, household.Equally},
		{"two cents apart", [2]int64{50, 52}, nil, household.AsSaved},
		{"parts that fit", [2]int64{67, 33}, map[string]int{"ana": 2, "ben": 1}, household.ByParts},
		{"parts that do not fit", [2]int64{60, 40}, map[string]int{"ana": 2, "ben": 1}, household.AsSaved},
		{"parts of somebody else", [2]int64{67, 33}, map[string]int{"ana": 2, "cleo": 1}, household.AsSaved},
		{"parts of one", [2]int64{67, 33}, map[string]int{"ana": 2}, household.AsSaved},
		{"parts of zero", [2]int64{67, 33}, map[string]int{"ana": 0, "ben": 0}, household.AsSaved},
		{"parts below zero", [2]int64{67, 33}, map[string]int{"ana": -2, "ben": 3}, household.AsSaved},
		{"no parts and an amount", [2]int64{99, 1}, map[string]int{"ana": 1, "ben": 0}, household.AsSaved},
	} {
		kerneltest.Seed(t, h.Fixture, kernel.SharedExpenses, domain.SharedExpense{ID: "c", PayerID: "ana", Parts: test.parts,
			Shares: []domain.SharedExpenseShare{{MemberID: "ana", Amount: usd(test.amounts[0])}, {MemberID: "ben", Amount: usd(test.amounts[1])}}})
		form, err := h.CostForm(t.Context(), "c")
		if err != nil {
			t.Fatal(err)
		}
		same(t, test.name, form.Edit.How, test.want)
		if test.want == household.ByParts && (*form.Edit.Parts["ana"] != 2 || *form.Edit.Parts["ben"] != 1) {
			t.Errorf("%s: parts %v", test.name, form.Edit.Parts)
		}
	}
}

func TestTheFormOfANewCost(t *testing.T) {
	h := open(t)
	kerneltest.Seed(t, h.Fixture, kernel.Accounts,
		domain.Account{ID: "yen", Name: "Yen", OwnerID: "ana", Currency: "JPY", Class: domain.ClassAsset, Type: domain.TypeChecking, OpeningBalance: money.New(0, "JPY")},
		domain.Account{ID: "euro", Name: "Euro", OwnerID: "ana", Currency: "EUR", Class: domain.ClassAsset, Type: domain.TypeChecking, OpeningBalance: eur(0)})
	form, err := h.CostForm(t.Context(), "")
	if err != nil {
		t.Fatal(err)
	}
	same(t, "currencies", form.Currencies, []string{"USD", "EUR", "JPY"})
	same(t, "draft", form.Edit.CostDraft, household.CostDraft{Currency: "USD", PayerID: "ana", SharedBy: []string{"ana", "ben", "cleo"}, How: household.Equally})
	kerneltest.Seed(t, h.Fixture, kernel.Members, domain.Member{ID: "member-owner", Name: "Dan", Order: 4, Role: domain.RoleOwner})
	if form, err = h.CostForm(t.Context(), ""); err != nil || form.Edit.PayerID != "member-owner" {
		t.Errorf("the person using the app: %v %v", form.Edit.PayerID, err)
	}
	if _, err := h.CostForm(t.Context(), "nothing"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("no such cost: %v", err)
	}
}

func TestPaying(t *testing.T) {
	h := open(t)
	kerneltest.Seed(t, h.Fixture, kernel.Accounts, asset("euro", "ana", eur(0)))
	h.split(t, cost("dinner", usd(9000), "ana", "ana", "ben", "cleo"))
	h.split(t, cost("hotel", eur(4000), "ben", "ana", "ben"))
	page := h.page(t)
	if got, want := owes(page.Payments), "ben>ana 3000 USD, cleo>ana 3000 USD, ana>ben 2000 EUR"; got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
	pay := func(p household.PaymentDraft) error { _, err := h.Pay(t.Context(), p); return err }
	ben, cleo := page.Payments[0].ID, page.Payments[1].ID
	refused(t, pay(household.PaymentDraft{DebtID: ben, Amount: ptr(usd(3001))}), "amount tooMuch")
	refused(t, pay(household.PaymentDraft{DebtID: ben, Amount: ptr(usd(0))}), "amount amount")
	refused(t, pay(household.PaymentDraft{DebtID: ben, Amount: ptr(eur(1))}), "amount currency")
	refused(t, pay(household.PaymentDraft{DebtID: ben, Day: day(time.March, 19)}), "day futureDay")
	refused(t, pay(household.PaymentDraft{DebtID: "nothing"}), "debtId debtChanged")

	if err := pay(household.PaymentDraft{DebtID: ben, Amount: ptr(usd(1000)), Day: day(time.March, 17)}); err != nil {
		t.Fatal(err)
	}
	refused(t, pay(household.PaymentDraft{DebtID: ben}), "debtId paid")
	// Somebody else's payment leaves this one alone, so both can be marked one after the other.
	if err := pay(household.PaymentDraft{DebtID: cleo}); err != nil {
		t.Fatal(err)
	}
	page = h.page(t)
	if got, want := owes(page.Payments), "ben>ana 2000 USD, ana>ben 2000 EUR"; got != want {
		t.Fatalf("after two payments: got %s, want %s", got, want)
	}
	if page.Payments[0].ID == ben {
		t.Error("what is left has the id of the debt that was paid")
	}
	entry, err := h.Open(t.Context(), "paid-"+cleo)
	if err != nil {
		t.Fatal(err)
	}
	if p := entry.Payment; p == nil || p.From.ID != "cleo" || p.To.ID != "ana" || p.Amount != usd(3000) || !p.Day.Equal(day(time.March, 18)) {
		t.Errorf("payment %+v", p)
	}
	h.split(t, cost("lunch", usd(200), "ana", "ana", "ben"))
	refused(t, pay(household.PaymentDraft{DebtID: page.Payments[0].ID}), "debtId debtChanged")
}

// The same amount owed again is a new debt, and a payment that is deleted brings back the old one.
func TestADebtThatComesBack(t *testing.T) {
	h := open(t)
	h.split(t, cost("march", usd(200), "ana", "ana", "ben"))
	first := h.page(t).Payments[0].ID
	receipt, err := h.Pay(t.Context(), household.PaymentDraft{DebtID: first})
	if err != nil {
		t.Fatal(err)
	}
	h.split(t, cost("april", usd(200), "ana", "ana", "ben"))
	second := h.page(t).Payments[0]
	if second.ID == first || second.Amount != usd(100) {
		t.Errorf("second debt %+v, first %s", second, first)
	}
	if _, err := h.RemoveEntry(t.Context(), "april"); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Undo(t.Context(), receipt); err != nil {
		t.Fatal(err)
	}
	if got := h.page(t).Payments[0].ID; got != first {
		t.Errorf("got %s, want %s", got, first)
	}
	if _, err := h.Pay(t.Context(), household.PaymentDraft{DebtID: first}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.RemoveEntry(t.Context(), "paid-"+first); err != nil {
		t.Fatal(err)
	}
	if _, err := h.RemoveEntry(t.Context(), "paid-"+first); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("deleted twice: %v", err)
	}
}

func TestHistoryAndBalances(t *testing.T) {
	h := open(t)
	kerneltest.Seed(t, h.Fixture, kernel.SharedExpenses,
		domain.SharedExpense{ID: "undated", PayerID: "ana", Shares: []domain.SharedExpenseShare{{MemberID: "ben", Amount: usd(1)}}},
		domain.SharedExpense{ID: "feb", PayerID: "ana", Date: day(time.February, 28), Shares: []domain.SharedExpenseShare{{MemberID: "ben", Amount: usd(100)}, {MemberID: "ben", Amount: usd(20)}}},
		domain.SharedExpense{ID: "early", PayerID: "ana", Date: day(time.March, 2), CreatedAt: h.Now(), Shares: []domain.SharedExpenseShare{{MemberID: "ben", Amount: usd(10)}}},
		domain.SharedExpense{ID: "late", PayerID: "ben", Date: day(time.March, 2), CreatedAt: h.Now().Add(time.Hour), Shares: []domain.SharedExpenseShare{{MemberID: "ana", Amount: usd(1)}}})
	kerneltest.Seed(t, h.Fixture, kernel.Settlements, domain.Settlement{ID: "paid", FromID: "ben", ToID: "ana", Date: day(time.March, 3), Amount: usd(30)})
	page, err := h.Page(t.Context(), household.View{History: 4})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, month := range page.History {
		for _, entry := range month.Entries {
			got = append(got, month.First.Format("Jan ")+entry.ID)
		}
	}
	same(t, "history", got, []string{"Mar paid", "Mar late", "Mar early", "Feb feb"})
	same(t, "older", page.Older, 1)
	ana := page.Balances[0]
	same(t, "ana", ana, household.Balance{Who: household.Who{ID: "ana", Name: "Ana"}, Standing: household.Owed, Open: usd(100), Lines: []household.Line{
		{Kind: household.LinePaid, Amount: usd(131)}, {Kind: household.LinePart, Amount: usd(1)}, {Kind: household.LineGot, Amount: usd(30)},
	}})
	same(t, "ben", page.Balances[1].Standing, household.Owes)
	whole := h.page(t)
	if last := whole.History[len(whole.History)-1]; !last.First.IsZero() || last.Entries[0].ID != "undated" {
		t.Errorf("without a day: %+v", last)
	}
}

func TestOpenings(t *testing.T) {
	h := empty(t)
	opening := func() household.Opening { return h.page(t).Opening }
	same(t, "nobody", opening().Case, household.Nobody)
	kerneltest.Seed(t, h.Fixture, kernel.Members, domain.Member{ID: "ana", Name: "Ana", Order: 1})
	same(t, "alone", opening(), household.Opening{Case: household.Alone, Name: "Ana"})
	kerneltest.Seed(t, h.Fixture, kernel.Members, domain.Member{ID: "ben", Name: "Ben", Order: 2})
	same(t, "no costs", opening().Case, household.NoCosts)
	kerneltest.Seed(t, h.Fixture, kernel.Accounts, domain.Account{ID: "euro", Name: "Euro", OwnerID: "ana", Currency: "EUR", Class: domain.ClassAsset, Type: domain.TypeChecking, OpeningBalance: eur(0)},
		domain.Account{ID: "franc", Name: "Franc", OwnerID: "ana", Currency: "CHF", Class: domain.ClassAsset, Type: domain.TypeChecking, OpeningBalance: money.New(0, "CHF")})
	h.split(t, cost("dinner", usd(300), "ana", "ana", "ben"))
	first := opening()
	if first.Case != household.One || first.Count != 1 || first.Largest.Amount != usd(150) {
		t.Errorf("one: %+v", first)
	}
	h.split(t, cost("hotel", eur(200), "ben", "ana", "ben")) // 1.00 euro is 2.00 dollars.
	several := opening()
	if several.Case != household.Several || several.Count != 2 || several.Largest.Amount != eur(100) {
		t.Errorf("several: %+v", several)
	}
	h.split(t, cost("train", money.New(100000, "CHF"), "ben", "ana", "ben"))
	if got := opening().Largest.Amount; got != usd(150) {
		t.Errorf("without a rate it is the first payment, got %v", got)
	}
	for _, debt := range h.page(t).Payments {
		if _, err := h.Pay(t.Context(), household.PaymentDraft{DebtID: debt.ID}); err != nil {
			t.Fatal(err)
		}
	}
	same(t, "even", opening(), household.Opening{Case: household.Even, LastSplit: h.Today()})
}

// The opening says what the payments are for: the costs since everyone was last even, each currency on
// its own.
func TestWhatIsOwedFor(t *testing.T) {
	h := open(t)
	kerneltest.Seed(t, h.Fixture, kernel.Accounts, asset("euro", "ana", eur(0)))
	on := func(draft household.CostDraft, day time.Time) household.CostDraft {
		draft.Day = day
		return draft
	}
	is := func(name string, costs int, since time.Time) {
		t.Helper()
		if got := h.page(t).Opening; got.Costs != costs || !got.Since.Equal(since) {
			t.Errorf("%s: %d since %v, want %d since %v", name, got.Costs, got.Since, costs, since)
		}
	}
	payAll := func() {
		t.Helper()
		for _, debt := range h.page(t).Payments {
			if _, err := h.Pay(t.Context(), household.PaymentDraft{DebtID: debt.ID}); err != nil {
				t.Fatal(err)
			}
		}
	}
	is("nothing yet", 0, time.Time{})
	h.split(t, on(cost("rent", usd(900), "ana", "ana", "ben"), day(time.February, 1)))
	h.split(t, on(cost("food", usd(300), "ben", "ana", "ben"), day(time.February, 9)))
	is("two costs", 2, day(time.February, 1))
	h.split(t, on(cost("train", eur(500), "ben", "ana", "ben"), day(time.January, 20)))
	is("two currencies", 3, day(time.January, 20))
	payAll()
	is("even", 0, time.Time{})
	h.Clock.Set(h.Clock.Now().Add(time.Minute)) // Entries of one day are in the order they were made.
	h.split(t, on(cost("lunch", usd(80), "ben", "ana", "ben"), h.Today()))
	h.split(t, on(cost("taxi", usd(60), "cleo", "ana", "cleo"), h.Today()))
	is("after the payments", 2, h.Today())
	kerneltest.Seed(t, h.Fixture, kernel.SharedExpenses, domain.SharedExpense{ID: "old", PayerID: "ana", Shares: []domain.SharedExpenseShare{{MemberID: "ben", Amount: eur(100)}}})
	if got := h.page(t).Opening; !got.Since.IsZero() || got.Costs < 3 {
		t.Errorf("a cost without a day: %+v", got)
	}
}

// Parts nobody can add up are shown, and nobody owes anything until they are gone (#611).
func TestUnclearCosts(t *testing.T) {
	share := func(id string, amount money.Money) domain.SharedExpenseShare {
		return domain.SharedExpenseShare{MemberID: id, Amount: amount}
	}
	for name, shares := range map[string][]domain.SharedExpenseShare{
		"two currencies": {share("ana", usd(100)), share("ben", eur(100))},
		"below zero":     {share("ana", usd(100)), share("ben", usd(-100))},
		"no parts":       nil,
		"of nobody":      {share("", usd(100))},
		"no currency":    {share("ben", money.New(100, ""))},
		"too large":      {share("ana", usd(1<<62)), share("ben", usd(1<<62))},
	} {
		t.Run(name, func(t *testing.T) {
			h := open(t)
			h.split(t, cost("fine", usd(100), "ana", "ana", "ben"))
			kerneltest.Seed(t, h.Fixture, kernel.SharedExpenses, domain.SharedExpense{ID: "odd", Desc: "Odd", PayerID: "ana", Date: day(time.March, 1), Shares: shares})
			page := h.page(t)
			if page.Opening.Case != household.Unclear || len(page.Unclear) != 1 || page.Unclear[0].ID != "odd" || len(page.Payments)+len(page.Balances) != 0 || len(page.History[0].Entries) != 2 {
				t.Errorf("page %+v", page)
			}
			details, err := h.Open(t.Context(), "odd")
			if err != nil || !details.Cost.Unclear || details.Cost.Parts != nil {
				t.Errorf("details %+v, %v", details, err)
			}
			if _, err := h.CostForm(t.Context(), "odd"); !errors.Is(err, kernel.ErrNotFound) {
				t.Errorf("form: %v", err)
			}
			_, err = h.Parts(t.Context(), cost("odd", usd(100), "ana", "ben"))
			if !errors.Is(err, kernel.ErrNotFound) {
				t.Errorf("parts: %v", err)
			}
			leaving, err := h.Leaving(t.Context(), "ben")
			if err != nil || !leaving.Unclear {
				t.Errorf("leaving %+v, %v", leaving, err)
			}
			_, err = h.RemovePerson(t.Context(), "ben", "")
			refused(t, err, "personId unclear")
			if _, err := h.RemoveEntry(t.Context(), "odd"); err != nil {
				t.Fatal(err)
			}
			if got := owes(h.page(t).Payments); got != "ben>ana 50 USD" {
				t.Errorf("afterwards: %s", got)
			}
		})
	}
	h := open(t)
	kerneltest.Seed(t, h.Fixture, kernel.Settlements, domain.Settlement{ID: "self", FromID: "ana", ToID: "ana", Amount: usd(5)})
	same(t, "a payment to oneself", h.page(t).Opening.Case, household.Unclear)
}

// Codes that older versions kept as they were typed are the same currency.
func TestCurrencyCodesAsTyped(t *testing.T) {
	h := open(t)
	kerneltest.Seed(t, h.Fixture, kernel.SharedExpenses, domain.SharedExpense{ID: "old", PayerID: "ana", Date: day(time.March, 1), Shares: []domain.SharedExpenseShare{{MemberID: "ben", Amount: money.New(100, " usd")}}})
	h.split(t, cost("new", usd(100), "ana", "ben"))
	if got := owes(h.page(t).Payments); got != "ben>ana 200 USD" {
		t.Errorf("got %s", got)
	}
}

func TestSumsThatDoNotFit(t *testing.T) {
	h := open(t)
	for _, id := range []string{"a", "b", "c"} {
		kerneltest.Seed(t, h.Fixture, kernel.SharedExpenses, domain.SharedExpense{ID: id, PayerID: "ana", Shares: []domain.SharedExpenseShare{{MemberID: "ben", Amount: usd(1 << 62)}}})
	}
	_, first := h.Page(t.Context(), household.View{})
	_, second := h.Open(t.Context(), "ben")
	_, third := h.Leaving(t.Context(), "ben")
	_, fourth := h.Pay(t.Context(), household.PaymentDraft{DebtID: "x"})
	_, fifth := h.RemovePerson(t.Context(), "ben", "")
	for i, err := range []error{first, second, third, fourth, fifth} {
		if !errors.Is(err, money.ErrOverflow) {
			t.Errorf("%d: %v", i, err)
		}
	}
}

func TestExport(t *testing.T) {
	h := open(t)
	draft := cost("dinner", usd(1001), "ana", "ana", "ben")
	draft.What, draft.Day = "=Dinner, wine", day(time.March, 1)
	h.split(t, draft)
	if _, err := h.Pay(t.Context(), household.PaymentDraft{DebtID: h.page(t).Payments[0].ID}); err != nil {
		t.Fatal(err)
	}
	kerneltest.Seed(t, h.Fixture, kernel.SharedExpenses, domain.SharedExpense{ID: "odd", PayerID: "gone", Desc: "Odd", Shares: []domain.SharedExpenseShare{{MemberID: "ana", Amount: money.New(300, "JPY")}, {MemberID: "ben", Amount: usd(-5)}}})
	file, err := h.Export(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	same(t, "name", file.Name+" "+file.MIME, "shared-costs.csv text/csv")
	want := []string{
		csvsafe.Mark + "Day,Kind,What for,Paid by,For,Amount,Currency",
		",cost,Odd,gone,Ana,300,JPY",
		",cost,Odd,gone,Ben,-0.05,USD",
		`2026-03-01,cost,"'=Dinner, wine",Ana,Ana,5.01,USD`,
		`2026-03-01,cost,"'=Dinner, wine",Ana,Ben,5.00,USD`,
		"2026-03-18,payment,,Ben,Ana,5.00,USD", "",
	}
	if got := strings.Split(string(file.Data), "\n"); !slices.Equal(got, want) {
		t.Errorf("got\n%s", file.Data)
	}
}
