// SPDX-License-Identifier: MIT

package apphost

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountedit"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/kernel/events"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/kernel/notifications"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/kernel/reports"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/kernel/tasks"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
)

// values are the named values as the pages read them, stored as they are kept.
func (b *leftBooks) values() map[string]string { return b.named(kernel.Value) }
func (b *leftBooks) stored() map[string]string { return b.named(kernel.Stored) }

func (b *leftBooks) named(read func(kernel.Reader, kernel.Keyspace, string) (string, bool, error)) map[string]string {
	b.t.Helper()
	out, err := kernel.Query(b.t.Context(), b.host.Kernel, func(r kernel.Reader) (map[string]string, error) {
		out := map[string]string{}
		for _, space := range []kernel.Keyspace{kernel.Values, kernel.SettingValues} {
			names, err := kernel.Names(r, space)
			if err != nil {
				return nil, err
			}
			for _, name := range names {
				if out[name], _, err = read(r, space, name); err != nil {
					return nil, err
				}
			}
		}
		return out, nil
	})
	b.ok(kernel.Receipt{}, err)
	return out
}

// largeFor turns on the alert for large payments, from $100.00, for somebody.
func (b *leftBooks) largeFor(member string) {
	b.t.Helper()
	limit := money.New(100_00, "USD")
	b.ok(b.host.Settings.SetAlert(b.t.Context(), settings.AlertEdit{Kind: settings.AlertLarge, On: true, Limit: &limit, MemberID: member, Stamp: b.large().Stamp}))
}

func (b *leftBooks) large() settings.AlertRule {
	b.t.Helper()
	all, err := b.host.Settings.Alerts(b.t.Context())
	b.ok(kernel.Receipt{}, err)
	return all.Rules[slices.IndexFunc(all.Rules, func(r settings.AlertRule) bool { return r.Kind == settings.AlertLarge })]
}

// alertsOf is how many alerts of large payments a member sees.
func (b *leftBooks) alertsOf(member string) int {
	b.t.Helper()
	raised, err := b.host.Notifications.Check(b.t.Context())
	b.ok(raised.Receipt, err)
	page, err := b.host.Notifications.Page(b.t.Context(), notifications.Lens{MemberID: member})
	b.ok(kernel.Receipt{}, err)
	count := 0
	for _, entry := range page.Entries {
		for _, alert := range entry.Alerts {
			if alert.RuleID == string(settings.AlertLarge) {
				count++
			}
		}
	}
	return count
}

func (b *leftBooks) bob() {
	b.t.Helper()
	b.ok(b.host.Household.AddPerson(b.t.Context(), household.PersonDraft{ID: "bob-1", Name: "Bob", Role: domain.RoleAdmin}))
}

// An alert for somebody who leaves is for whoever gets their things, or for everybody.
func TestAnAlertOfSomebodyWhoLeft(t *testing.T) {
	for heir, seen := range map[string]string{"m1": "m1", "": ""} {
		b := newLeftBooks(t)
		b.bob()
		b.largeFor("bob-1")
		b.ok(b.host.Tasks.SaveView(t.Context(), "Bob's", tasks.View{MemberID: "bob-1"}))
		leaves := b.ok(b.host.Household.RemovePerson(t.Context(), "bob-1", heir))
		if got := b.large(); got.MemberID != seen || !got.On {
			t.Errorf("heir %q: the alert is for %q, on %v", heir, got.MemberID, got.On)
		}
		if page, err := b.host.Tasks.Page(t.Context(), tasks.View{}); err != nil || page.SavedViews[0].View.MemberID != seen {
			t.Errorf("heir %q: the view of to-dos is for %+v, %v", heir, page.SavedViews, err)
		}
		b.buys("sofa", "checking", 800_00)
		if b.alertsOf("m1") != 1 {
			t.Errorf("heir %q: Alice does not see the alert", heir)
		}
		plan, err := b.host.Activity.Plan(t.Context(), leaves.EntryID)
		b.ok(kernel.Receipt{}, err)
		b.ok(b.host.Activity.Undo(t.Context(), leaves.EntryID, plan.Stamp))
		if got := b.large(); got.MemberID != "bob-1" {
			t.Errorf("heir %q: after undo the alert is for %q", heir, got.MemberID)
		}
	}
}

// Books of an earlier version, and an undo of adding the person, leave a name that leads nowhere. Settings and
// Notifications both take it for everybody.
func TestANameThatLeadsNowhereMeansTheSameEverywhere(t *testing.T) {
	b := newLeftBooks(t)
	joins := b.ok(b.host.Household.AddPerson(t.Context(), household.PersonDraft{ID: "bob-1", Name: "Bob", Role: domain.RoleAdmin}))
	b.largeFor("bob-1")
	if _, err := b.host.Kernel.Undo(t.Context(), joins); err != nil {
		t.Fatal(err)
	}
	if b.large().MemberID != "" {
		t.Errorf("Settings says it is for %q", b.large().MemberID)
	}
	b.buys("sofa", "checking", 800_00)
	if b.alertsOf("m1") != 1 {
		t.Error("Alice does not see the alert")
	}
}

func TestRoundingUpForAnAccountThatGoes(t *testing.T) {
	b := newLeftBooks(t)
	ctx := t.Context()
	set := func(rule goals.RoundUpRule) error { _, err := b.host.Goals.SetRoundUps(ctx, rule); return err }
	rule := func() goals.RoundUpRule {
		got, err := b.host.Goals.RoundUps(ctx)
		b.ok(kernel.Receipt{}, err)
		return got.Rule
	}
	b.ok(kernel.Receipt{}, set(goals.RoundUpRule{On: true, GoalID: "trip", AccountIDs: []string{"card", "checking"}}))
	b.ok(b.host.Accounts.Remove(ctx, "card"))
	if got := rule(); !got.On || !slices.Equal(got.AccountIDs, []string{"checking"}) {
		t.Errorf("with one account left: %+v", got)
	}
	gone := b.ok(b.host.Accounts.Remove(ctx, "checking"))
	got := rule()
	if got.On || len(got.AccountIDs) != 0 || got.GoalID != "trip" {
		t.Errorf("without its accounts: %+v", got)
	}
	got.GoalID = "bike"
	b.ok(kernel.Receipt{}, set(got))
	got.On, got.AccountIDs = true, []string{"checking", "savings"} // the page was open and still names the old one
	b.ok(kernel.Receipt{}, set(got))
	if now := rule(); !now.On || !slices.Equal(now.AccountIDs, []string{"savings"}) {
		t.Errorf("with another account: %+v", now)
	}
	got.AccountIDs = []string{"checking"}
	if set(got) == nil {
		t.Error("only the old account means all accounts")
	}
	if _, err := b.host.Kernel.Undo(ctx, gone); err == nil {
		t.Error("the undo wrote over the later choice")
	}
}

// What earlier versions left behind can be read, changed and turned off.
func TestOldRoundingUpForAnAccountThatIsGone(t *testing.T) {
	b := newLeftBooks(t)
	b.ok(kernel.Receipt{}, b.app.SetKV("cashflux:goals:roundupconfig", `{"enabled":true,"targetGoalId":"trip","accountIds":["visa"],"since":"2026-04-01"}`))
	b.buys("bakery", "checking", 4_30)
	got, err := b.host.Goals.RoundUps(t.Context())
	if err != nil || got.Rule.On || b.jar() != 0 {
		t.Errorf("got %+v, %v", got, err)
	}
	got.Rule.GoalID = "bike"
	b.ok(b.host.Goals.SetRoundUps(t.Context(), got.Rule))
	b.ok(b.host.Workflows.Add(t.Context(), b.ready(true))) // so it does not stand in the way of the workflow
}

// everythingNamed makes something of every kind and names it wherever a page lets somebody.
func everythingNamed(b *leftBooks) {
	ctx := b.t.Context()
	b.bob()
	b.ok(b.host.Accounts.AddInstitution(ctx, accounts.InstitutionDraft{ID: "bank-1", Name: "Credit union"}))
	b.ok(b.host.Accounts.Add(ctx, accounts.Draft{ID: "visa-1", Details: accountedit.Details{Name: "Visa", Type: domain.TypeCreditCard, Currency: "USD", OwnerID: domain.GroupOwnerID}}))
	target := money.New(500_00, "USD")
	b.ok(b.host.Goals.Add(ctx, goals.Draft{ID: "boat-1", Name: "Boat", Measure: goals.Money, Currency: "USD", Target: &target, AccountID: "savings", OwnerID: domain.GroupOwnerID}))
	added, err := b.host.Budgets.Add(ctx, budgets.Draft{ID: "groceries-1", Name: "Groceries", OwnerID: domain.GroupOwnerID, CategoryIDs: []string{"food"}, Period: budgets.Monthly, Amount: money.New(300_00, "USD"), Day: b.now})
	b.ok(added.Receipt, err)
	tagged, err := b.host.Events.Add(ctx, events.Draft{ID: "party-1", Name: "Party", FirstDay: time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC)})
	b.ok(tagged.Receipt, err)
	b.ok(b.host.Recurring.Add(ctx, recurring.Draft{ID: "gym-1", Name: "Gym", Amount: money.New(-45_00, "USD"), Cadence: domain.CadenceMonthly, NextDue: time.Date(2026, 4, 20, 0, 0, 0, 0, time.UTC), AccountID: "checking"}))

	for id, view := range map[string]transactions.View{
		"account": {AccountIDs: []string{"visa-1"}}, "accounts": {AccountIDs: []string{"visa-1", "checking"}}, "bank": {BankID: "bank-1"}, "member": {MemberIDs: []string{"bob-1"}},
		"budget": {BudgetID: "groceries-1"}, "event": {EventID: "party-1"}, "bill": {BillID: "gym-1"},
	} {
		b.ok(b.host.Transactions.SaveView(ctx, id, id, view))
	}
	b.ok(b.host.Reports.SaveView(ctx, "visa", "Visa", reports.View{AccountIDs: []string{"visa-1"}}))
	b.ok(b.host.Reports.SaveView(ctx, "bank", "Bank", reports.View{BankID: "bank-1"}))
	b.ok(b.host.Reports.SaveView(ctx, "bob", "Bob", reports.View{MemberIDs: []string{"bob-1"}}))
	b.ok(b.host.Tasks.SaveView(ctx, "Bob's", tasks.View{MemberID: "bob-1"}))
	b.largeFor("bob-1")
	b.ok(b.host.Allocation.LeaveOut(ctx, "account:visa-1", true))
	b.ok(b.host.Allocation.LeaveOut(ctx, "goal:boat-1", true))
	b.ok(b.host.Budgets.SetLeftoverRule(ctx, budgets.LeftoverRule{On: true, GoalID: "boat-1", BudgetIDs: []string{"groceries-1"}}))
	b.ok(b.host.Goals.SetRoundUps(ctx, goals.RoundUpRule{On: true, GoalID: "boat-1", AccountIDs: []string{"visa-1"}}))
	for name, raw := range map[string]string{
		"cashflux:standing-instructions": `{"instructions":[{"id":"i","kind":"never_draw_from","subject":"visa-1"}]}`,
		"cashflux:taxes":                 `{"2026":{"incomeCategoryIds":["food"],"sent":[null,null,null,null]}}`,
	} {
		b.ok(kernel.Receipt{}, b.app.Store().SetSettingKV(name, raw))
	}
	for name, raw := range map[string]string{
		"cashflux:nav-menu:bob-1": `{}`, "cashflux:networth:choices": `{"bob-1":{"Months":6}}`, "cashflux:invest:pools": `[{"name":"Old","accountIds":["visa-1"]}]`,
		"cashflux:tx-filter": `{"accounts":"visa-1","member":"bob-1"}`, "cashflux:import-account:visa": "visa-1", "regularSpendOverrides.v1": `{"essentialCategoryIds":["food"]}`,
	} {
		b.ok(kernel.Receipt{}, b.app.SetKV(name, raw))
	}
}

// takeAway are the ways in which what everythingNamed made goes.
var takeAway = map[string]func(b *leftBooks) (kernel.Receipt, error){
	"bob-1": func(b *leftBooks) (kernel.Receipt, error) {
		return b.host.Household.RemovePerson(b.t.Context(), "bob-1", "")
	},
	"visa-1": func(b *leftBooks) (kernel.Receipt, error) { return b.host.Accounts.Remove(b.t.Context(), "visa-1") },
	"bank-1": func(b *leftBooks) (kernel.Receipt, error) {
		return b.host.Accounts.RemoveInstitution(b.t.Context(), "bank-1")
	},
	"boat-1": func(b *leftBooks) (kernel.Receipt, error) {
		freed, err := b.host.Goals.Remove(b.t.Context(), "boat-1")
		return freed.Receipt, err
	},
	"groceries-1": func(b *leftBooks) (kernel.Receipt, error) {
		form, err := b.host.Budgets.Form(b.t.Context(), "groceries-1", b.now)
		if err != nil {
			return kernel.Receipt{}, err
		}
		return b.host.Budgets.Remove(b.t.Context(), "groceries-1", form.Stamp)
	},
	"party-1": func(b *leftBooks) (kernel.Receipt, error) { return b.host.Events.Remove(b.t.Context(), "party-1") },
	"gym-1":   func(b *leftBooks) (kernel.Receipt, error) { return b.host.Recurring.Remove(b.t.Context(), "gym-1") },
}

// undoFromActivity takes a change back from the page Activity, which knows only what the history records.
func (b *leftBooks) undoFromActivity(change kernel.Receipt) {
	b.t.Helper()
	plan, err := b.host.Activity.Plan(b.t.Context(), change.EntryID)
	b.ok(kernel.Receipt{}, err)
	b.ok(b.host.Activity.Undo(b.t.Context(), change.EntryID, plan.Stamp))
}

// No page reads the name of something that is gone. A value that the history records lets go of it in the step
// in which it is removed, and one that it leaves out keeps it. Either Undo brings it all back. What is new and
// stored and names something fails here, or in TestEveryNamedValueSaysWhatItNames.
func TestNothingReadNamesWhatIsGone(t *testing.T) {
	past := regexp.MustCompile(`^cashflux:household:left:`) // says who left
	for id, take := range takeAway {
		for _, activity := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s activity %v", id, activity), func(t *testing.T) {
				b := newLeftBooks(t)
				everythingNamed(b)
				before, named := b.stored(), 0
				for name, raw := range before {
					if strings.Contains(name+raw, id) {
						named++
					}
				}
				if named == 0 {
					t.Fatal("nothing names it, so this shows nothing")
				}
				receipt := b.ok(take(b))
				read := b.values()
				for name, raw := range b.stored() {
					keeps := kernel.KeepsNames(kernel.Values.Table(), name) || kernel.KeepsNames(kernel.SettingValues.Table(), name)
					if !keeps && strings.Contains(name+raw, id) && !past.MatchString(name) {
						t.Errorf("%s still names it: %s", name, raw)
					}
					// Each choice for net worth is read only for the person it is of.
					if keeps && name != "cashflux:networth:choices" && strings.Contains(read[name], id) {
						t.Errorf("%s is read with it: %s", name, read[name])
					}
				}
				if activity {
					b.undoFromActivity(receipt)
				} else if _, err := b.host.Kernel.Undo(t.Context(), receipt); err != nil {
					t.Fatal(err)
				}
				after := b.stored()
				for name, raw := range before {
					if after[name] != raw {
						t.Errorf("after undo %s is %s\nand was %s", name, after[name], raw)
					}
				}
			})
		}
	}
}

// A view of an account that is gone finds nothing, on every page, and one of a person shows everybody. A limit
// for one person's payments is none for all of them.
func TestSavedViewsOfWhatIsGone(t *testing.T) {
	for _, removed := range []bool{true, false} { // or left there by an earlier version
		b := newLeftBooks(t)
		ctx := t.Context()
		b.buys("sofa", "checking", 800_00)
		visa, bob := "visa-1", "bob-1"
		if removed {
			everythingNamed(b)
			b.ok(b.host.Accounts.Remove(ctx, visa))
			b.ok(b.host.Household.RemovePerson(ctx, bob, ""))
		} else {
			b.ok(kernel.Receipt{}, b.app.Store().SetSettingKV("cashflux:saved-txn-views", `{"account":"{\"id\":\"account\",\"name\":\"account\",\"view\":{\"time\":{},\"accounts\":[\"visa-1\"]},\"threshold\":100}",`+
				`"member":"{\"id\":\"member\",\"name\":\"member\",\"view\":{\"time\":{},\"members\":[\"bob-1\"]},\"threshold\":100}"}`))
			b.ok(kernel.Receipt{}, b.app.SetKV("cashflux:reports", `{"m1":{"time":{},"views":[{"id":"visa","name":"Visa","time":{},"accountIds":["visa-1"]},{"id":"bob","name":"Bob","time":{},"memberIds":["bob-1"]}]}}`))
		}
		got, err := b.host.Transactions.SavedAnswers(ctx, []string{"account", "member"}, "")
		b.ok(kernel.Receipt{}, err)
		if a := got["account"]; a.Answer.Count != 0 || a.Answer.Spent.Amount.Amount != 0 {
			t.Errorf("removed %v: the view of the account finds %+v", removed, a.Answer)
		}
		if a := got["member"]; a.Answer.Spent.Amount.Amount != 800_00 || a.Limit != nil {
			t.Errorf("removed %v: the view of the person finds %+v with the limit %v", removed, a.Answer, a.Limit)
		}
		page, err := b.host.Reports.Page(ctx, reports.View{})
		b.ok(kernel.Receipt{}, err)
		for _, saved := range page.Views {
			report, err := b.host.Reports.Page(ctx, saved.View)
			b.ok(kernel.Receipt{}, err)
			if want := map[string]int64{"visa": 0, "bank": 0, "bob": 800_00}[saved.ID]; report.Out.Amount.Amount != want {
				t.Errorf("removed %v: the report %s has %v, want %d", removed, saved.Name, report.Out, want)
			}
		}
	}
}

// The app looks for alerts while somebody is gone. The ones that were theirs are for the heir or for everybody
// then, and theirs again after an Undo from Activity, before the app looks again.
func TestAnAlertIsForThePersonAgainAfterAnUndo(t *testing.T) {
	const feed = "cashflux:notify:feed"
	for heir, seen := range map[string]string{"m1": "m1", "": ""} {
		b := newLeftBooks(t)
		b.bob()
		b.largeFor("bob-1")
		b.buys("sofa", "checking", 800_00)
		whose := func() string {
			raised, err := b.host.Notifications.Check(t.Context())
			b.ok(raised.Receipt, err)
			page, err := b.host.Notifications.Page(t.Context(), notifications.Lens{})
			b.ok(kernel.Receipt{}, err)
			for _, entry := range page.Entries {
				for _, alert := range entry.Alerts {
					if alert.RuleID == string(settings.AlertLarge) {
						return alert.MemberID
					}
				}
			}
			return "no alert"
		}
		if got := whose(); got != "bob-1" {
			t.Fatalf("the alert is for %q", got)
		}
		before := b.stored()[feed]
		leaves := b.ok(b.host.Household.RemovePerson(t.Context(), "bob-1", heir))
		if got := whose(); got != seen {
			t.Errorf("heir %q: the alert is for %q", heir, got)
		}
		b.undoFromActivity(leaves)
		if got := b.stored()[feed]; got != before {
			t.Errorf("heir %q: the alerts are %s\nand were %s", heir, got, before)
		}
	}
}

// Preferences of an earlier version can name an account that is gone, and a category that went into another one.
// Every page takes them alike: a monthly transfer without its account is off, and income is that of the other
// category.
func TestOldPreferencesMeanTheSameEverywhere(t *testing.T) {
	b := newLeftBooks(t)
	ctx := t.Context()
	b.ok(b.host.Categories.Add(ctx, categories.Draft{ID: "job", Name: "Job", Kind: categories.Income}))
	b.ok(kernel.Receipt{}, b.app.SetKV(kernel.MergesKey, `{"old-job":"job"}`))
	b.ok(kernel.Receipt{}, b.app.Store().SetSettingKV("cashflux:prefs", `{"budgetIncomeMode":"categories","budgetIncomeCategoryIds":["old-job"],`+
		`"roundUpEnabled":true,"roundUpFromAccountId":"visa-1","roundUpToAccountId":"savings","sweepEnabled":true,"sweepFromAccountId":"visa-1","sweepToAccountId":"savings"}`))
	b.buys("bakery", "checking", 4_30)

	page, err := b.host.Workflows.Page(ctx)
	b.ok(kernel.Receipt{}, err)
	if len(page.On) != 0 || len(page.Failed) != 0 || len(page.Off) != 2 {
		t.Errorf("Workflows: on %+v, failed %+v, off %+v", page.On, page.Failed, page.Off)
	}
	if moved := b.monthly(); moved != 0 {
		t.Errorf("Accounts moved %d", moved)
	}
	swept, err := b.host.Accounts.RunMonthlySweep(ctx, "Surplus sweep")
	if b.ok(swept.Receipt, err); swept.Amount.Amount != 0 {
		t.Errorf("Accounts moved %v", swept.Amount)
	}
	b.ok(b.inGoals(true)) // it is on in no other place
	rules, err := b.host.Budgets.Rules(ctx)
	b.ok(kernel.Receipt{}, err)
	if !slices.Equal(rules.Income.CategoryIDs, []string{"job"}) {
		t.Errorf("Budgets counts the income of %v", rules.Income.CategoryIDs)
	}
	details, err := b.host.Categories.Category(ctx, "job")
	b.ok(kernel.Receipt{}, err)
	if !slices.ContainsFunc(details.Uses, func(u categories.Use) bool { return u.Kind == categories.UsedByIncome }) {
		t.Errorf("Categories does not say that Budgets counts it as income: %+v", details.Uses)
	}
	if missing, err := b.host.Categories.Missing(ctx); err != nil || len(missing) != 0 {
		t.Errorf("Categories calls %+v missing, %v", missing, err)
	}
}
