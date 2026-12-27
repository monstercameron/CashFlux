// SPDX-License-Identifier: MIT

package household_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/customfields"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/rules"
)

func asset(id, owner string, opening money.Money) domain.Account {
	return domain.Account{ID: id, Name: id, OwnerID: owner, Scope: domain.ScopeIndividual, Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: opening.Currency, OpeningBalance: opening}
}

func spend(id string, on time.Time, minor int64, members ...string) domain.Transaction {
	return domain.Transaction{ID: id, AccountID: "wallet", Desc: id, CategoryID: "food", Date: on, Amount: usd(-minor), MemberIDs: members}
}

func (h *home) member(t *testing.T, id string) domain.Member {
	t.Helper()
	for _, m := range kerneltest.All(t, h.Fixture, kernel.Members) {
		if m.ID == id {
			return m
		}
	}
	t.Fatalf("no person %s", id)
	return domain.Member{}
}

// The people and what is shared add up to the household's net worth, to the cent, also with rates.
func TestWorth(t *testing.T) {
	h := open(t)
	h.Broken("percentages that do not reach 100 leave a rest that is shared", integrity.CheckOwnership)
	shared := asset("shared", domain.GroupOwnerID, usd(10000))
	house := asset("house", "ana", usd(101))
	house.OwnershipShares = map[string]int{"ana": 50, "ben": 50}
	rest := asset("rest", "ana", usd(1000))
	rest.OwnershipShares = map[string]int{"ana": 30, "gone": 20}
	card := asset("card", "ben", usd(-3000))
	card.Class, card.Type, card.OpeningBalance = domain.ClassLiability, domain.TypeCreditCard, usd(3000)
	kerneltest.Seed(t, h.Fixture, kernel.Accounts, shared, house, rest, card, asset("euro", "cleo", eur(33)), asset("franc", "cleo", money.New(5, "CHF")))
	page := h.page(t)
	sum := page.Shared.Amount.Amount
	for _, p := range page.People {
		sum += p.Worth.Amount.Amount
	}
	if sum != page.Worth.Amount.Amount {
		t.Errorf("the parts add up to %d, the household has %v", sum, page.Worth.Amount)
	}
	same(t, "household", page.Worth, kernel.Total{Amount: usd(10000 + 101 + 1000 - 3000 + 66), Missing: []string{"CHF"}})
	same(t, "ana", page.People[0].Worth, kernel.Total{Amount: usd(51 + 300)})
	same(t, "ben", page.People[1].Worth, kernel.Total{Amount: usd(50 - 3000)})
	same(t, "cleo", page.People[2].Worth, kernel.Total{Amount: usd(66), Missing: []string{"CHF"}})
	same(t, "shared", page.Shared, kernel.Total{Amount: usd(10000 + 700)})
}

func TestMonth(t *testing.T) {
	h := open(t)
	kerneltest.Seed(t, h.Fixture, kernel.Categories, domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense}, domain.Category{ID: "pay", Name: "Pay", Kind: domain.KindIncome})
	kerneltest.Seed(t, h.Fixture, kernel.Accounts, asset("wallet", domain.GroupOwnerID, usd(0)), asset("francs", domain.GroupOwnerID, money.New(0, "CHF")))
	split := spend("lines", day(time.March, 3), 300, "ana")
	split.CategoryID = ""
	split.Splits = []domain.CategorySplit{{CategoryID: "food", Amount: usd(-100)}, {CategoryID: "food", Amount: usd(-200), MemberID: "ben"}}
	income := spend("salary", day(time.March, 1), 0, "ana")
	income.Amount, income.CategoryID = usd(5000), "pay"
	franc := spend("fondue", day(time.March, 2), 0, "cleo")
	franc.AccountID, franc.Amount = "francs", money.New(-40, "CHF")
	kerneltest.Seed(t, h.Fixture, kernel.Transactions, split, income, franc,
		spend("both", day(time.March, 4), 101, "ana", "ben"), spend("nobody", day(time.March, 5), 70), spend("gone", day(time.March, 6), 7, "eve"),
		spend("later", day(time.March, 19), 9999, "ana"), spend("before", day(time.February, 10), 40, "ben"))
	page := h.page(t)
	total := func(minor int64, missing ...string) *kernel.Total {
		return &kernel.Total{Amount: usd(minor), Missing: missing}
	}
	same(t, "income", page.People[0].Month.Income, total(5000))
	// Each has their own line of the split and half of the 101 they share, whose odd cent goes to one of them.
	same(t, "ana", page.People[0].Month.Spent, total(100+51))
	same(t, "ben", page.People[1].Month.Spent, total(200+50))
	same(t, "ben has no income", page.People[1].Month.Income, nil)
	same(t, "cleo", page.People[2].Month.Spent, total(0, "CHF"))
	if u := page.Unassigned; u == nil || u.Count != 2 || !reflect.DeepEqual(u.Flow.Spent, total(77)) || !u.From.Equal(day(time.March, 1)) || !u.To.Equal(day(time.March, 18)) {
		t.Errorf("unassigned %+v", u)
	}
	ben, err := h.Open(t.Context(), "ben")
	if err != nil {
		t.Fatal(err)
	}
	same(t, "ben last month", ben.Person.LastMonth.Spent, total(40))
	same(t, "the records began in it", ben.Person.LastFrom, day(time.February, 10))
	for _, c := range []struct{ first, want time.Time }{{first: day(time.February, 1)}, {first: day(time.January, 20)}} {
		kerneltest.Seed(t, h.Fixture, kernel.Transactions, spend("first", c.first, 1, "ana"))
		if ben, err = h.Open(t.Context(), "ben"); err != nil {
			t.Fatal(err)
		}
		same(t, "with records from "+c.first.Format(time.DateOnly), ben.Person.LastFrom, c.want)
	}
}

// The course of the month ends with the figures of the month, and the parts leave what is kept on
// every day, also while more came back than was spent.
func TestTheCourseOfTheMonth(t *testing.T) {
	h := open(t)
	same(t, "nothing yet", h.page(t).Course, nil)
	kerneltest.Seed(t, h.Fixture, kernel.Categories, domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense}, domain.Category{ID: "pay", Name: "Pay", Kind: domain.KindIncome})
	kerneltest.Seed(t, h.Fixture, kernel.Accounts, asset("wallet", domain.GroupOwnerID, usd(0)), asset("francs", domain.GroupOwnerID, money.New(0, "CHF")))
	pay := spend("salary", day(time.March, 5), 0, "ana")
	pay.Amount, pay.CategoryID = usd(5000), "pay"
	// A bill with a deposit for Ben on it: he got 2.00 more back than he spent.
	deposit := spend("deposit", day(time.March, 2), 100, "ana")
	deposit.CategoryID = ""
	deposit.Splits = []domain.CategorySplit{{CategoryID: "food", Amount: usd(-300)}, {CategoryID: "food", Amount: usd(200), MemberID: "ben"}}
	franc := spend("fondue", day(time.March, 2), 0, "cleo")
	franc.AccountID, franc.Amount = "francs", money.New(-40, "CHF")
	kerneltest.Seed(t, h.Fixture, kernel.Transactions, pay, deposit, franc,
		spend("both", day(time.March, 4), 101, "ana", "ben"),
		spend("shoes", day(time.March, 9), 1300, "ben"), spend("nobody", day(time.March, 5), 70), spend("later", day(time.March, 19), 9999, "ana"))
	page := h.page(t)
	c := page.Course
	if c == nil || len(c.Days) != 18 || !c.Days[0].Equal(day(time.March, 1)) || !c.Days[17].Equal(day(time.March, 18)) || len(c.Parts) != 3 {
		t.Fatalf("course %+v", c)
	}
	same(t, "whose", []household.Who{c.Parts[0].Who, c.Parts[1].Who, c.Parts[2].Who}, []household.Who{{ID: "ana", Name: "Ana"}, {ID: "ben", Name: "Ben"}, {}})
	same(t, "left out", c.Missing, []string{"CHF"})
	for i := range c.Days {
		var kept int64
		for _, part := range c.Parts {
			if part.In[i].IsNegative() || part.Out[i].IsNegative() {
				t.Errorf("%v: below zero: %+v", c.Days[i], part)
			}
			kept += part.In[i].Amount - part.Out[i].Amount
		}
		same(t, c.Days[i].String(), c.Kept[i], usd(kept))
	}
	ben := c.Parts[1]
	same(t, "what came back", [2]money.Money{ben.In[1], ben.Out[1]}, [2]money.Money{usd(200), usd(0)})
	last := len(c.Days) - 1
	net := func(flow household.Flow) (sum int64) {
		if flow.Income != nil {
			sum += flow.Income.Amount.Amount
		}
		if flow.Spent != nil {
			sum -= flow.Spent.Amount.Amount
		}
		return sum
	}
	for i, flow := range []household.Flow{page.People[0].Month, page.People[1].Month, page.Unassigned.Flow} {
		same(t, "the last day is the month", c.Parts[i].In[last].Amount-c.Parts[i].Out[last].Amount, net(flow))
	}
}

func TestAPersonsDetails(t *testing.T) {
	h := open(t)
	old := asset("old", "ben", usd(0))
	old.Archived = true
	kerneltest.Seed(t, h.Fixture, kernel.Accounts, asset("wallet", "ben", usd(0)), old, asset("euro", "ana", eur(0)))
	kerneltest.Seed(t, h.Fixture, kernel.Budgets, domain.Budget{ID: "b", Name: "Food", OwnerID: "ben", Period: domain.PeriodMonthly, Limit: usd(1)})
	kerneltest.Seed(t, h.Fixture, kernel.Goals, domain.Goal{ID: "g", Name: "Trip", OwnerID: "ben", TargetAmount: usd(1), CurrentAmount: usd(0)})
	kerneltest.Seed(t, h.Fixture, kernel.Tasks, domain.Task{ID: "t", Title: "Call", MemberID: "ben", Status: domain.StatusOpen}, domain.Task{ID: "d", Title: "Done", MemberID: "ben", Status: domain.StatusDone})
	kerneltest.Seed(t, h.Fixture, kernel.CustomFields, customfields.Def{ID: "f", EntityType: "member", Key: "shoe", Label: "Shoe size", Type: customfields.TypeText}, customfields.Def{ID: "x", EntityType: "account", Key: "iban", Label: "IBAN", Type: customfields.TypeText})
	h.split(t, cost("a", usd(300), "ana", "ana", "ben", "cleo"))
	ben := func() household.PersonDetails {
		d, err := h.Open(t.Context(), "ben")
		if err != nil {
			t.Fatal(err)
		}
		return *d.Person
	}
	p := ben()
	same(t, "counts", []int{p.Accounts, p.Budgets, p.Goals, p.Tasks}, []int{1, 1, 1, 1})
	same(t, "fields", len(p.Fields), 1)
	same(t, "owes", []any{p.Standing, p.Open, owes(p.Debts)}, []any{household.Owes, usd(100), "ben>ana 100 USD"})
	ana, err := h.Open(t.Context(), "ana")
	if err != nil {
		t.Fatal(err)
	}
	same(t, "owed by two", []any{ana.Person.Standing, ana.Person.Open}, []any{household.Owed, usd(200)})
	h.split(t, cost("b", eur(200), "ana", "ana", "ben"))
	same(t, "mixed", ben().Standing, household.Mixed)
	if _, err := h.Open(t.Context(), "nothing"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("no such thing: %v", err)
	}
}

func person(id, name string, role domain.MemberRole) household.PersonDraft {
	return household.PersonDraft{ID: id, Name: name, Role: role}
}

func TestAddingPeople(t *testing.T) {
	h := empty(t)
	form, err := h.PersonForm(t.Context(), "")
	if err != nil || form.Edit.Role != domain.RoleOwner {
		t.Fatalf("the first person: %+v, %v", form.Edit, err)
	}
	add := func(d household.PersonDraft) error { _, err := h.AddPerson(t.Context(), d); return err }
	refused(t, add(person("ana", "Ana", domain.RoleAdmin)), "role lastOwner")
	for range 2 {
		if err := add(person("ana", " Ana ", domain.RoleOwner)); err != nil {
			t.Fatal(err)
		}
		if err := add(person("ben", "Ben", domain.RoleAdmin)); err != nil {
			t.Fatal(err)
		}
	}
	page := h.page(t)
	if len(page.People) != 2 || page.People[0].Name != "Ana" || !page.People[0].Default || page.People[1].Default {
		t.Errorf("people %+v", page.People)
	}
	refused(t, add(person("x", " ", "king")), "name name", "role role")
	refused(t, add(person("x", "bEN ", domain.RoleViewer)), "name nameTaken")
	draft := person("x", "Cleo", domain.RoleViewer)
	draft.AccountID, draft.DateStyle = "none", "backwards"
	refused(t, add(draft), "accountId account", "dateStyle dateStyle")
	if form, err = h.PersonForm(t.Context(), ""); err != nil || form.Edit.Role != domain.RoleAdmin {
		t.Errorf("everybody else: %+v, %v", form.Edit, err)
	}
}

func TestEditingAPerson(t *testing.T) {
	h := open(t)
	old := asset("old", "ben", usd(0))
	old.Archived = true
	kerneltest.Seed(t, h.Fixture, kernel.Accounts, asset("wallet", "ben", usd(0)), asset("Bank", "ben", usd(0)), old)
	kerneltest.Seed(t, h.Fixture, kernel.CustomFields, customfields.Def{ID: "f", EntityType: "member", Key: "age", Label: "Age", Type: customfields.TypeNumber})
	ben := h.member(t, "ben")
	ben.Color, ben.Prefs.DefaultAccountID, ben.Prefs.DateStyle = "teal", "old", "odd"
	kerneltest.Seed(t, h.Fixture, kernel.Members, ben)
	form, err := h.PersonForm(t.Context(), "ben")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, c := range form.Accounts {
		names = append(names, c.Name)
	}
	same(t, "accounts", names, []string{"Bank", "old", "wallet"})
	form.Edit.Name, form.Edit.Role = "Benjamin", domain.RoleViewer
	if _, err := h.EditPerson(t.Context(), form.Edit); err != nil {
		t.Fatal(err)
	}
	got := h.member(t, "ben")
	if got.Name != "Benjamin" || got.Color != "teal" || got.Prefs.DefaultAccountID != "old" || got.Order != 2 || got.Role != domain.RoleViewer {
		t.Errorf("saved %+v", got)
	}
	if _, err := h.EditPerson(t.Context(), form.Edit); !errors.Is(err, kernel.ErrConflict) {
		t.Errorf("an old stamp: %v", err)
	}
	ana, err := h.PersonForm(t.Context(), "ana")
	if err != nil {
		t.Fatal(err)
	}
	ana.Edit.Role, ana.Edit.AccountID, ana.Edit.Custom = domain.RoleAdmin, "old", map[string]any{"age": "old"}
	_, err = h.EditPerson(t.Context(), ana.Edit)
	refused(t, err, "role lastOwner", "accountId account", "custom.age custom")
	if _, err := h.PersonForm(t.Context(), "nobody"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("nobody: %v", err)
	}
}

// Whom new entries belong to never changes what anybody may do, also for people saved without a role.
func TestUseForNewKeepsRoles(t *testing.T) {
	h := empty(t)
	kerneltest.Seed(t, h.Fixture, kernel.Members,
		domain.Member{ID: "ana", Name: "Ana", Order: 1, IsDefault: true}, domain.Member{ID: "ben", Name: "Ben", Order: 2}, domain.Member{ID: "cleo", Name: "Cleo", Order: 3, IsDefault: true, Role: domain.RoleViewer})
	h.Identity.Become(domain.RoleAdmin)
	receipt, err := h.UseForNew(t.Context(), "ben")
	if err != nil {
		t.Fatal(err)
	}
	page := h.page(t)
	for i, want := range []household.Person{{Role: domain.RoleOwner}, {Role: domain.RoleAdmin, Default: true}, {Role: domain.RoleViewer}} {
		if got := page.People[i]; got.Role != want.Role || got.Default != want.Default {
			t.Errorf("%s: %s %v", got.Name, got.Role, got.Default)
		}
	}
	if _, err := h.UseForNew(t.Context(), "nobody"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("nobody: %v", err)
	}
	if _, err := h.Undo(t.Context(), receipt); err != nil {
		t.Fatal(err)
	}
}

// estate gives Ben something of everything.
func estate(t *testing.T) *home {
	h := open(t)
	joint := asset("joint", "ben", usd(0))
	joint.OwnershipShares = map[string]int{"ben": 40, "ana": 60}
	third := asset("third", "ana", usd(0))
	third.OwnershipShares = map[string]int{"ben": 30, "ana": 30, "cleo": 40}
	kerneltest.Seed(t, h.Fixture, kernel.Accounts, asset("wallet", "ben", usd(0)), joint, third)
	kerneltest.Seed(t, h.Fixture, kernel.Categories, domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense})
	kerneltest.Seed(t, h.Fixture, kernel.Budgets, domain.Budget{ID: "b", Name: "Food", OwnerID: "ben", Scope: domain.ScopeIndividual, Period: domain.PeriodMonthly, Limit: usd(1)})
	kerneltest.Seed(t, h.Fixture, kernel.Goals,
		domain.Goal{ID: "g", Name: "Trip", OwnerID: "ben", Scope: domain.ScopeIndividual, TargetAmount: usd(1), CurrentAmount: usd(0)},
		domain.Goal{ID: "h", Name: "House", OwnerID: "ana", TargetAmount: usd(1), CurrentAmount: usd(20), Pledges: map[string]money.Money{"ben": usd(5), "ana": usd(7)}, Contributions: []domain.GoalContribution{{ID: "k", MemberID: "ben", Amount: usd(20), At: day(time.March, 1)}}})
	split := spend("lines", day(time.March, 3), 300, "ana")
	split.CategoryID = ""
	split.Splits = []domain.CategorySplit{{CategoryID: "food", Amount: usd(-100)}, {CategoryID: "food", Amount: usd(-200), MemberID: "ben"}}
	kerneltest.Seed(t, h.Fixture, kernel.Transactions, split, spend("own", day(time.March, 4), 50, "ben"), spend("both", day(time.March, 4), 100, "ana", "ben"))
	kerneltest.Seed(t, h.Fixture, kernel.Tasks, domain.Task{ID: "t", Title: "Call", MemberID: "ben", Status: domain.StatusOpen})
	kerneltest.Seed(t, h.Fixture, kernel.Rules, rules.Rule{ID: "r", Match: "shop", SetMemberID: "ben"})
	kerneltest.Seed(t, h.Fixture, kernel.Documents, domain.Document{ID: "d", MemberID: "ben"})
	cleo := h.member(t, "cleo")
	cleo.Prefs.DefaultMemberID = "ben"
	kerneltest.Seed(t, h.Fixture, kernel.Members, cleo)
	return h
}

func TestLeaving(t *testing.T) {
	h := estate(t)
	got, err := h.Leaving(t.Context(), "ben")
	if err != nil {
		t.Fatal(err)
	}
	same(t, "leaving", got, household.Leaving{
		ID: "ben", Name: "Ben", Accounts: []household.Holding{{Name: "joint", Percent: 40}, {Name: "third", Percent: 30}, {Name: "wallet", Percent: 100}},
		Budgets: []string{"Food"}, Goals: []string{"Trip"}, Transactions: 3, Tasks: 1, Heirs: []household.Choice{{ID: "ana", Name: "Ana"}, {ID: "cleo", Name: "Cleo"}},
	})
	ana, err := h.Leaving(t.Context(), "ana")
	if err != nil || !ana.LastOwner {
		t.Errorf("ana %+v, %v", ana, err)
	}
	h2 := open(t)
	if cleo, err := h2.Leaving(t.Context(), "cleo"); err != nil || !cleo.Nothing {
		t.Errorf("cleo %+v, %v", cleo, err)
	}
	if _, err := h.Leaving(t.Context(), "nobody"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("nobody: %v", err)
	}
}

// Everything goes to the heir in one change, nobody else's figures move, and undoing brings it back.
func TestRemovingAPerson(t *testing.T) {
	for _, heir := range []string{"ana", ""} {
		t.Run("to "+heir, func(t *testing.T) {
			h := estate(t)
			before, figures := h.Store.Dump(), h.page(t)
			receipt, err := h.RemovePerson(t.Context(), "ben", heir)
			if err != nil {
				t.Fatal(err)
			}
			for table, rows := range h.Store.Dump() {
				for id, raw := range rows {
					if strings.Contains(raw, `"ben"`) {
						t.Errorf("%s %s still names them: %s", table, id, raw)
					}
				}
			}
			after := h.page(t)
			same(t, "household", after.Worth, figures.Worth)
			same(t, "cleo", after.People[1].Month, figures.People[2].Month)
			spent := func(p household.Person) int64 { return p.Month.Spent.Amount.Amount }
			owner := heir
			if heir == "" {
				owner = domain.GroupOwnerID
				same(t, "ana's own spending", spent(after.People[0]), spent(figures.People[0]))
				same(t, "nobody's spending", after.Unassigned.Flow.Spent.Amount.Amount, spent(figures.People[1]))
			} else {
				same(t, "ana has both", spent(after.People[0]), spent(figures.People[0])+spent(figures.People[1]))
			}
			for _, a := range kerneltest.All(t, h.Fixture, kernel.Accounts) {
				switch a.ID {
				case "wallet":
					same(t, "wallet", a.OwnerID, owner)
				case "joint":
					if heir == "ana" && (a.OwnerID != "ana" || a.OwnershipShares != nil) {
						t.Errorf("joint %+v", a)
					}
				case "third":
					want := map[string]int{"ana": 60, "cleo": 40}
					if heir == "" {
						want = map[string]int{"ana": 30, "cleo": 40, "group": 30}
					}
					same(t, "third", a.OwnershipShares, want)
				}
			}
			for _, g := range kerneltest.All(t, h.Fixture, kernel.Goals) {
				if g.ID == "h" {
					want := map[string]money.Money{"ana": usd(12)}
					if heir == "" {
						want["ana"] = usd(7)
					}
					same(t, "pledges", g.Pledges, want)
				}
			}
			if _, err := h.Undo(t.Context(), receipt); err != nil {
				t.Fatal(err)
			}
			same(t, "undone", h.Store.Dump(), before)
		})
	}
}

func TestWhoCannotBeRemoved(t *testing.T) {
	h := open(t)
	remove := func(id, heir string) error { _, err := h.RemovePerson(t.Context(), id, heir); return err }
	refused(t, remove("ana", ""), "personId lastOwner")
	refused(t, remove("ben", "ben"), "heirId personGone")
	refused(t, remove("ben", "eve"), "heirId personGone")
	if err := remove("eve", ""); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("nobody: %v", err)
	}
	h.split(t, cost("c", usd(100), "ana", "ana", "ben"))
	refused(t, remove("ben", ""), "personId openDebts")
	if _, err := h.Pay(t.Context(), household.PaymentDraft{DebtID: h.page(t).Payments[0].ID}); err != nil {
		t.Fatal(err)
	}
	if err := remove("ben", ""); err != nil {
		t.Fatal(err)
	}
	// What was shared stays, with the name, and can still be corrected.
	details, err := h.Open(t.Context(), "c")
	if err != nil {
		t.Fatal(err)
	}
	same(t, "ben", details.Cost.Parts[1].Who, household.Who{ID: "ben", Name: "Ben", Left: true})
	form, err := h.CostForm(t.Context(), "c")
	if err != nil {
		t.Fatal(err)
	}
	same(t, "people", form.People, []household.Who{{ID: "ana", Name: "Ana"}, {ID: "cleo", Name: "Cleo"}, {ID: "ben", Name: "Ben", Left: true}})
	form.Edit.What = "Dinner"
	if _, err := h.EditCost(t.Context(), form.Edit); err != nil {
		t.Errorf("edit: %v", err)
	}
}

// When the person used for new entries goes, the first owner is used, and nobody's role changes.
func TestTheNextPersonForNewEntries(t *testing.T) {
	h := empty(t)
	kerneltest.Seed(t, h.Fixture, kernel.Members,
		domain.Member{ID: "ana", Name: "Ana", Order: 1}, domain.Member{ID: "ben", Name: "Ben", Order: 2, IsDefault: true}, domain.Member{ID: "cleo", Name: "Cleo", Order: 3, Role: domain.RoleOwner})
	if _, err := h.RemovePerson(t.Context(), "ben", ""); err != nil {
		t.Fatal(err)
	}
	page := h.page(t)
	if p := page.People[0]; p.Default || p.Role != domain.RoleAdmin {
		t.Errorf("ana %+v", p)
	}
	if p := page.People[1]; !p.Default || p.Role != domain.RoleOwner {
		t.Errorf("cleo %+v", p)
	}
}

func TestRemovePersonReplacesAllDuplicateOwners(t *testing.T) {
	h := open(t)
	kerneltest.Seed(t, h.Fixture, kernel.Accounts, asset("wallet", "ana", usd(0)))
	kerneltest.Seed(t, h.Fixture, kernel.Transactions, spend("dup", day(time.March, 4), 100, "ben", "ben", "ana"))
	if _, err := h.RemovePerson(t.Context(), "ben", ""); err != nil {
		t.Fatal(err)
	}
	txns := kerneltest.All(t, h.Fixture, kernel.Transactions)
	if len(txns) != 1 {
		t.Fatalf("got %d transactions", len(txns))
	}
	for _, owner := range txns[0].Owners() {
		if owner == "" || owner == "ben" {
			t.Errorf("unexpected owner %q in %v", owner, txns[0].Owners())
		}
	}
}
