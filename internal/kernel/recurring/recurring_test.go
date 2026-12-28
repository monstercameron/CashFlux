// SPDX-License-Identifier: MIT

package recurring

import (
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/billmatch"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

func draft(id string) Draft {
	return Draft{ID: id, Name: " Insurance ", Amount: usd(-60000), Cadence: domain.CadenceYearly, NextDue: day(12, 15),
		AccountID: "chk", CategoryID: "fun", SetAside: true}
}

func goals(t *testing.T, f *kerneltest.Fixture) []domain.Goal {
	return kerneltest.All(t, f, kernel.Goals)
}

func TestAddAndEdit(t *testing.T) {
	f, api := setup(t)
	if _, err := api.Add(t.Context(), draft("ins")); err != nil {
		t.Fatal(err)
	}
	got := item(t, f, "ins")
	if got.Label != "Insurance" || got.Amount != usd(-60000) || !got.NextDue.Equal(day(12, 15)) || !got.SmoothIntoBudgets {
		t.Fatalf("saved %+v", got)
	}
	// An edit used to drop the pause, the service and its provider, and to book in the household's currency.
	service := bill("web", day(3, 31))
	service.DueDay, service.Paused, service.Service, service.Provider = 31, true, true, "Sonic"
	service.Amount, service.AccountID = money.New(-2000, "EUR"), "eur"
	kerneltest.Seed(t, f, kernel.Recurring, service)
	form, err := api.Form(t.Context(), "web")
	if err != nil || !form.Paused {
		t.Fatalf("form = %+v, %v", form, err)
	}
	form.Name = "Internet"
	if _, err := api.Edit(t.Context(), form); err != nil {
		t.Fatal(err)
	}
	service.Label = "Internet"
	if got := item(t, f, "web"); !reflect.DeepEqual(got, service) {
		t.Errorf("an edit of the name made it\n%+v, want\n%+v", got, service)
	}
	if _, err := api.Edit(t.Context(), form); !errors.Is(err, kernel.ErrConflict) {
		t.Errorf("an old form was saved: %v", err)
	}
	if form, err = api.Form(t.Context(), "web"); err != nil {
		t.Fatal(err)
	}
	form.NextDue, form.SetAside = day(4, 10), true
	if _, err := api.Edit(t.Context(), form); err != nil {
		t.Fatal(err)
	}
	if got := item(t, f, "web"); got.DueDay != 0 || !got.NextDue.Equal(day(4, 10)) || got.SmoothIntoBudgets {
		t.Errorf("after moving the date: %+v", got)
	}
	if _, err := api.Form(t.Context(), "nobody"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("form of nothing: %v", err)
	}
	if _, err := api.Pause(t.Context(), "web", false); err != nil || item(t, f, "web").Paused {
		t.Errorf("resume: %v", err)
	}
}

func TestSaveRefuses(t *testing.T) {
	old := bill("old", day(3, 15))
	old.AccountID, old.CategoryID, old.Cadence = "closed", "gone", "fortnightly"
	f, api := setup(t, old)
	for name, tt := range map[string]struct {
		change func(*Draft)
		code   string
	}{
		"no name":           {func(d *Draft) { d.Name = " " }, ProblemName},
		"no amount":         {func(d *Draft) { d.Amount = usd(0) }, ProblemAmount},
		"no currency":       {func(d *Draft) { d.Amount = money.New(5, "") }, ProblemAmount},
		"unknown rhythm":    {func(d *Draft) { d.Cadence = "fortnightly" }, ProblemCadence},
		"no rhythm":         {func(d *Draft) { d.Cadence = "" }, ProblemCadence},
		"unknown account":   {func(d *Draft) { d.AccountID = "closed" }, ProblemAccount},
		"unknown category":  {func(d *Draft) { d.CategoryID = "gone" }, ProblemCategory},
		"nowhere to post":   {func(d *Draft) { d.AccountID, d.PostsItself = "", true }, ProblemNeedsAccount},
		"the wrong account": {func(d *Draft) { d.AccountID, d.PostsItself = "eur", true }, ProblemCurrency},
	} {
		d := draft("new")
		tt.change(&d)
		_, err := api.Add(t.Context(), d)
		t.Log(name)
		refused(t, err, tt.code)
	}
	// What was wrong before does not stop an unrelated edit.
	form, err := api.Form(t.Context(), "old")
	if err != nil {
		t.Fatal(err)
	}
	form.Name = "Older"
	if _, err := api.Edit(t.Context(), form); err != nil || item(t, f, "old").Label != "Older" {
		t.Errorf("edit: %v", err)
	}
	d := draft("today")
	d.NextDue = time.Time{}
	if _, err := api.Add(t.Context(), d); err != nil || !item(t, f, "today").NextDue.Equal(day(3, 18)) {
		t.Errorf("without a date: %v, %s", err, item(t, f, "today").NextDue)
	}
}

func TestSettingAside(t *testing.T) {
	f, api := setup(t)
	if _, err := api.Add(t.Context(), draft("ins")); err != nil {
		t.Fatal(err)
	}
	all := goals(t, f)
	if len(all) != 1 || all[0].Name != "Set aside for Insurance" || !all[0].IsSinkingFund || all[0].TargetAmount != usd(60000) ||
		!all[0].TargetDate.Equal(day(12, 15)) || all[0].CurrentAmount != usd(0) || all[0].CategoryID != "fun" {
		t.Fatalf("goals = %+v", all)
	}
	saved := all[0]
	saved.CurrentAmount = usd(12500)
	kerneltest.Seed(t, f, kernel.Goals, saved)
	edit := func(change func(*Form)) error {
		form, err := api.Form(t.Context(), "ins")
		if err != nil {
			t.Fatal(err)
		}
		change(&form)
		_, err = api.Edit(t.Context(), form)
		return err
	}
	if err := edit(func(form *Form) { form.Amount = usd(-70000) }); err != nil {
		t.Fatal(err)
	}
	if got := goals(t, f)[0]; got.TargetAmount != usd(70000) || got.CurrentAmount != usd(12500) {
		t.Errorf("after a new price: %+v", got)
	}
	if err := edit(func(form *Form) { form.Amount, form.AccountID = money.New(-50000, "EUR"), "eur" }); err != nil {
		t.Fatal(err)
	}
	if got := goals(t, f)[0]; got.TargetAmount != money.New(50000, "EUR") || got.CurrentAmount != money.New(10000, "EUR") {
		t.Errorf("after a new currency: %+v", got)
	}
	refused(t, edit(func(form *Form) { form.Amount = money.New(-50000, "CHF") }), ProblemRate)

	// Paying the bill moves the goal on to the next one.
	f.Clock.Set(day(12, 15))
	if _, err := api.Pay(t.Context(), Payment{ID: "ins", Due: day(12, 15)}); err != nil {
		t.Fatal(err)
	}
	if got := goals(t, f)[0].TargetDate; got.Year() != 2027 {
		t.Errorf("the goal still saves for %s", got)
	}
	// Somebody deletes the goal: it stays away until saving is switched on again.
	mustDo(t, f, func(tx *kernel.Tx) error { _, err := kernel.Delete(tx, kernel.Goals, saved.ID); return err })
	if err := edit(func(form *Form) { form.Name = "Car insurance" }); err != nil || len(goals(t, f)) != 0 {
		t.Errorf("the goal came back: %v", err)
	}
	if err := edit(func(form *Form) { form.SetAside = false }); err != nil {
		t.Fatal(err)
	}
	if err := edit(func(form *Form) { form.SetAside = true }); err != nil || len(goals(t, f)) != 1 {
		t.Errorf("switched on again: %v, %d goals", err, len(goals(t, f)))
	}
	if err := edit(func(form *Form) { form.SetAside = false }); err != nil || len(goals(t, f)) != 0 {
		t.Errorf("switched off: %v, %d goals", err, len(goals(t, f)))
	}
}

func TestRemoveTakesEverythingWithIt(t *testing.T) {
	f, api := setup(t, bill("gym", day(3, 15)))
	if _, err := api.Add(t.Context(), draft("ins")); err != nil {
		t.Fatal(err)
	}
	kerneltest.Seed(t, f, kernel.TxnLinks, matched("ins", day(3, 1), "a", kerneltest.Now), matched("gym", day(3, 1), "b", kerneltest.Now))
	for id, of := range map[string]string{"t1": "ins", "t2": "gym"} {
		if _, err := api.QuestionPrice(t.Context(), PriceQuestion{TaskID: id, ID: of, OldPrice: usd(2500)}); err != nil {
			t.Fatal(err)
		}
	}
	receipt, err := api.Remove(t.Context(), "ins")
	if err != nil {
		t.Fatal(err)
	}
	if len(kerneltest.All(t, f, kernel.Recurring)) != 1 || len(goals(t, f)) != 0 {
		t.Error("the item or its goal is still there")
	}
	if links := kerneltest.All(t, f, kernel.TxnLinks); len(links) != 1 || links[0].RecurringID != "gym" {
		t.Errorf("links = %+v", links)
	}
	for _, task := range kerneltest.All(t, f, kernel.Tasks) {
		if done := task.Status == domain.StatusDone; done != (task.ID == "t1") {
			t.Errorf("task %s: %s", task.ID, task.Status)
		}
	}
	if len(receipt.Notices) != 1 || receipt.Notices[0].Code != NoticeQuestionDone || receipt.Notices[0].Args[0] != "Insurance" {
		t.Errorf("notices = %+v", receipt.Notices)
	}
	if _, err := f.Undo(t.Context(), receipt); err != nil || len(goals(t, f)) != 1 || len(kerneltest.All(t, f, kernel.TxnLinks)) != 2 {
		t.Errorf("undo: %v", err)
	}
	if _, err := api.Remove(t.Context(), "nobody"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("removed nothing: %v", err)
	}
}

// arrive adds a transaction as the bank sends it.
func arrive(t *testing.T, f *kerneltest.Fixture, id string, on time.Time, payee string, amount int64) {
	t.Helper()
	mustDo(t, f, func(tx *kernel.Tx) error {
		return kernel.Create(tx, kernel.Transactions, domain.Transaction{ID: id, AccountID: "chk", Date: on, Desc: payee,
			Amount: usd(amount), Source: domain.TxnSourceImported})
	})
}

func links(t *testing.T, f *kerneltest.Fixture) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, link := range kerneltest.All(t, f, kernel.TxnLinks) {
		if id, due, ok := link.OccurrenceRef(); ok {
			out[billmatch.Key(id, due)] = link.Primary()
		}
	}
	return out
}

func TestMatchingFollowsTheBank(t *testing.T) {
	f, api := setup(t, bill("gym", day(3, 15)))
	arrive(t, f, "income", day(3, 15), "Gym", 3000)
	arrive(t, f, "other", day(3, 15), "Bakery", -3000)
	arrive(t, f, "march", day(3, 16), "GYM", -3050)
	if got := links(t, f); len(got) != 1 || got["gym|2026-03-15"] != "march" {
		t.Fatalf("links = %v", got)
	}
	// It is not that bill after all. It used to be matched again by the next transaction.
	if _, err := api.Unmatch(t.Context(), Match{TransactionID: "march"}); err != nil {
		t.Fatal(err)
	}
	arrive(t, f, "more", day(3, 17), "Bakery", -900)
	if got := links(t, f); len(got) != 0 {
		t.Fatalf("matched again: %v", got)
	}
	arrive(t, f, "real", day(3, 17), "Gym", -3000)
	if got := links(t, f); got["gym|2026-03-15"] != "real" {
		t.Errorf("the real payment: %v", got)
	}
	_, err := api.Unmatch(t.Context(), Match{TransactionID: "more"})
	refused(t, err, ProblemMatched)

	// What the app booked is not looked for at the bank.
	f, api = setup(t, bill("gym", day(3, 15)))
	if _, err := api.Pay(t.Context(), Payment{ID: "gym", Due: day(3, 15)}); err != nil {
		t.Fatal(err)
	}
	arrive(t, f, "march", day(3, 16), "GYM", -3000)
	if got := links(t, f); len(got) != 0 {
		t.Errorf("booked and matched: %v", got)
	}
	// Matching can be asked for, and says nothing when there is nothing to do.
	if receipt, err := api.Match(t.Context()); err != nil || receipt.Changed() {
		t.Errorf("match: %+v, %v", receipt, err)
	}
	f.Store.Write(t, "appkv", billmatch.RefusedKey, "{")
	if _, err := api.Match(t.Context()); err == nil {
		t.Error("matched without knowing what was taken apart")
	}
}

// Without its payment a due date is open again, even when the app had moved on.
func TestADeletedPaymentReopensTheDueDate(t *testing.T) {
	rent := bill("rent", day(3, 1))
	rent.Autopost = true
	f, api := setup(t, rent)
	arrive(t, f, "march", day(3, 2), "Gym", -3000)
	if posted, err := api.PostDue(t.Context()); err != nil || posted.Count != 0 {
		t.Fatalf("the bank paid already, but posted %+v, %v", posted, err)
	}
	if next := item(t, f, "rent").NextDue; !next.Equal(day(4, 1)) {
		t.Fatalf("next due %s", next)
	}
	mustDo(t, f, func(tx *kernel.Tx) error { _, err := kernel.Delete(tx, kernel.Transactions, "march"); return err })
	if next := item(t, f, "rent").NextDue; !next.Equal(day(3, 1)) || len(links(t, f)) != 0 {
		t.Errorf("next due %s, links %v", next, links(t, f))
	}

	// A match from long ago changes nothing: its due dates are history.
	old, yearly := bill("old", day(4, 1)), bill("yearly", day(1, 5).AddDate(1, 0, 0))
	yearly.Cadence = domain.CadenceYearly
	f, _ = setup(t, old, yearly)
	kerneltest.Seed(t, f, kernel.TxnLinks, matched("yearly", day(1, 5), "v", kerneltest.Now))
	kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: "v"})
	kerneltest.Seed(t, f, kernel.TxnLinks, matched("old", day(1, 1), "x", kerneltest.Now), matched("old", day(2, 20), "y", kerneltest.Now),
		matched("old", day(3, 1), "z", kerneltest.Now), matched("nobody", day(3, 1), "q", kerneltest.Now))
	kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: "x"}, domain.Transaction{ID: "y"}, domain.Transaction{ID: "q"})
	mustDo(t, f, func(tx *kernel.Tx) error {
		for _, id := range []string{"v", "x", "y", "q"} {
			if _, err := kernel.Delete(tx, kernel.Transactions, id); err != nil {
				return err
			}
		}
		return nil
	})
	if next := item(t, f, "yearly").NextDue; next.Year() != 2027 {
		t.Errorf("the bill of January is next again: %s", next)
	}
	if next := item(t, f, "old").NextDue; !next.Equal(day(4, 1)) || len(links(t, f)) != 1 {
		t.Errorf("next due %s, links %v", next, links(t, f))
	}
}

func TestOneMatchPerDueDateAndPayment(t *testing.T) {
	f, _ := setup(t, bill("gym", day(3, 15)))
	kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: "a", AccountID: "chk", Payee: "Fitness", Date: day(3, 14), Amount: usd(-3000)})
	kerneltest.Seed(t, f, kernel.TxnLinks, matched("gym", day(3, 15), "a", kerneltest.Now))
	for name, c := range map[string]struct {
		link domain.TxnLink
		want kernel.Problem
	}{
		"the same payment": {matched("gym", day(2, 15), "a", kerneltest.Now),
			kernel.Problem{Field: "transaction", Code: RulePaysTwo, Args: []any{"Fitness", day(3, 14)}}},
		"the same due date": {domain.TxnLink{ID: "other", Kind: domain.TxnLinkBillMatch, TxnIDs: []string{"b"}, RecurringID: "gym", OccurrenceDate: day(3, 15)},
			kernel.Problem{Field: "transaction", Code: RuleMatch, Args: []any{"Gym", day(3, 15)}}},
	} {
		_, err := f.Do(t.Context(), kernel.Command{Name: "test.link", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
			return kernel.Put(tx, kernel.TxnLinks, c.link)
		}})
		var invalid *kernel.InvalidError
		if !errors.As(err, &invalid) || !reflect.DeepEqual(invalid.Problems[0], c.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	mustDo(t, f, func(tx *kernel.Tx) error {
		return kernel.Put(tx, kernel.TxnLinks, domain.TxnLink{ID: "group", Kind: domain.TxnLinkOrderGroup, TxnIDs: []string{"a", "b"}})
	})
}

func TestAcceptPrice(t *testing.T) {
	stream, daily := bill("stream", day(3, 15)), bill("daily", day(3, 15))
	stream.CategoryID, daily.CategoryID, daily.Cadence = "tv", "tv", domain.CadenceDaily
	f, api := setup(t, stream, daily)
	budget := func(id, category string, amount int64) domain.Budget {
		return domain.Budget{ID: id, Name: id, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, CategoryID: category,
			Period: domain.PeriodWeekly, Limit: usd(amount)}
	}
	kerneltest.Seed(t, f, kernel.Budgets, budget("a-fun", "fun", 20000), budget("z-tv", "tv", 1000))
	if _, err := api.AcceptPrice(t.Context(), PriceChange{ID: "stream", Price: usd(3500)}); err != nil {
		t.Fatal(err)
	}
	if got := item(t, f, "stream").Amount; got != usd(-3500) {
		t.Errorf("amount = %v", got)
	}
	if _, err := api.AcceptPrice(t.Context(), PriceChange{ID: "stream", Price: usd(4800), BudgetID: "z-tv"}); err != nil {
		t.Fatal(err)
	}
	for _, b := range kerneltest.All(t, f, kernel.Budgets) {
		// 13.00 more a month is 3.00 more a week.
		if want := map[string]int64{"a-fun": 20000, "z-tv": 1300}[b.ID]; b.Limit.Amount != want {
			t.Errorf("%s = %v, want %d", b.ID, b.Limit, want)
		}
	}
	before := item(t, f, "stream")
	for name, tt := range map[string]struct {
		change PriceChange
		code   string
	}{
		"another currency": {PriceChange{ID: "stream", Price: money.New(1, "EUR")}, ProblemItemCurrency},
		"nothing":          {PriceChange{ID: "stream", Price: usd(0)}, ProblemAmount},
		"daily":            {PriceChange{ID: "daily", Price: usd(9900), BudgetID: "z-tv"}, ProblemBudget},
		"below zero":       {PriceChange{ID: "stream", Price: usd(1), BudgetID: "z-tv"}, ""},
	} {
		_, err := api.AcceptPrice(t.Context(), tt.change)
		t.Log(name)
		if tt.code != "" {
			refused(t, err, tt.code)
		} else if err != nil {
			t.Error(err)
		}
	}
	kerneltest.Seed(t, f, kernel.Recurring, before)
	if _, err := api.AcceptPrice(t.Context(), PriceChange{ID: "stream", Price: usd(5000), BudgetID: "a-fun"}); !errors.Is(err, kernel.ErrConflict) {
		t.Errorf("another budget than the one shown: %v", err)
	}
	if got := item(t, f, "stream"); !reflect.DeepEqual(got, before) {
		t.Errorf("a refused change was saved: %+v", got)
	}
}

func TestQuestionPrice(t *testing.T) {
	f, api := setup(t, bill("gym", day(3, 15)))
	if _, err := api.QuestionPrice(t.Context(), PriceQuestion{TaskID: "t", ID: "gym", OldPrice: usd(2000)}); err != nil {
		t.Fatal(err)
	}
	task := kerneltest.All(t, f, kernel.Tasks)[0]
	if task.Title != "Review the price of Gym" || task.Resolve == nil || task.Resolve.MatchAmountMinor != 2000 ||
		task.Resolve.MatchToleranceMinor != 40 || task.Resolve.MatchPayee != "Gym" || task.Resolve.MatchCurrency != "USD" {
		t.Errorf("task = %+v", task)
	}
	if task.Custom["titleKey"] != "pricecreep.taskTitle" {
		t.Errorf("titleKey = %v, want pricecreep.taskTitle", task.Custom["titleKey"])
	}
	_, err := api.QuestionPrice(t.Context(), PriceQuestion{TaskID: "u", ID: "gym", OldPrice: usd(-1)})
	refused(t, err, ProblemAmount)
}

func TestTrack(t *testing.T) {
	f, api := setup(t, bill("gym", day(3, 15)))
	for id, on := range map[string]time.Time{"jan": day(1, 9), "feb": day(2, 11), "feb2": day(2, 12), "mar": day(3, 10), "taken": day(3, 11)} {
		kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: id, AccountID: "eur", Date: on, Desc: "Radio", Amount: money.New(-800, "EUR")})
	}
	kerneltest.Seed(t, f, kernel.TxnLinks, matched("gym", day(3, 15), "taken", kerneltest.Now))
	charge := Charge{ID: "radio", Name: "Radio", Amount: usd(-1000), Cadence: domain.CadenceMonthly, LastSeen: day(3, 10),
		AccountID: "eur", TransactionIDs: []string{"mar", "feb", "feb2", "jan", "taken", "deleted"}}
	receipt, err := api.Track(t.Context(), charge)
	if err != nil {
		t.Fatal(err)
	}
	got := item(t, f, "radio")
	if got.Amount != money.New(-800, "EUR") || !got.NextDue.Equal(day(4, 10)) || got.Label != "Radio" {
		t.Errorf("tracked %+v", got)
	}
	want := map[string]string{"gym|2026-03-15": "taken", "radio|2026-03-10": "mar", "radio|2026-02-10": "feb", "radio|2026-01-10": "jan"}
	found := links(t, f)
	if len(found) != len(want) {
		t.Errorf("links = %v", found)
	}
	for key, id := range want {
		if found[key] != id {
			t.Errorf("%s is paid by %q, want %s", key, found[key], id)
		}
	}
	if _, err := f.Undo(t.Context(), receipt); err != nil || len(links(t, f)) != 1 {
		t.Errorf("undo: %v, %v", err, links(t, f))
	}
	charge.Amount = money.New(-1000, "CHF")
	_, err = api.Track(t.Context(), charge)
	refused(t, err, ProblemRate)
	charge.Amount, charge.Name = usd(-1000), ""
	_, err = api.Track(t.Context(), charge)
	refused(t, err, ProblemName)
}

func TestCancelledAndIgnoredSubscriptions(t *testing.T) {
	f, api := setup(t)
	kerneltest.Seed(t, f, kernel.Cancellations, domain.SubscriptionCancellation{ID: "old", SubName: "Radio ", CancelledOn: day(1, 1)})
	if _, err := api.Cancel(t.Context(), "radio", "News", " news "); err != nil {
		t.Fatal(err)
	}
	all := kerneltest.All(t, f, kernel.Cancellations)
	if len(all) != 2 || !all[0].CancelledOn.Equal(kerneltest.Now) || !all[1].CancelledOn.Equal(kerneltest.Now) {
		t.Errorf("cancelled = %+v", all)
	}
	if _, err := api.Uncancel(t.Context(), "RADIO"); err != nil || len(kerneltest.All(t, f, kernel.Cancellations)) != 1 {
		t.Errorf("uncancel: %v", err)
	}
	if receipt, err := api.Uncancel(t.Context(), "radio"); err != nil || receipt.Changed() {
		t.Errorf("uncancel twice: %v", err)
	}
	for range 2 {
		if _, err := api.Ignore(t.Context(), "Bakery"); err != nil {
			t.Fatal(err)
		}
	}
	if len(kerneltest.All(t, f, kernel.Ignores)) != 1 {
		t.Error("ignored twice")
	}
	if _, err := api.Unignore(t.Context(), "bakery "); err != nil || len(kerneltest.All(t, f, kernel.Ignores)) != 0 {
		t.Errorf("unignore: %v", err)
	}
	if receipt, err := api.Unignore(t.Context(), "bakery "); err != nil || receipt.Changed() {
		t.Errorf("unignore twice: %v", err)
	}
	for name, call := range map[string]func() error{
		"cancel":   func() error { _, err := api.Cancel(t.Context(), "News", ""); return err },
		"uncancel": func() error { _, err := api.Uncancel(t.Context(), " "); return err },
		"ignore":   func() error { _, err := api.Ignore(t.Context(), ""); return err },
	} {
		t.Log(name)
		refused(t, call(), ProblemName)
	}
}

// A record that cannot be read stops a command before it writes anything: guessing would book a
// payment twice or forget one.
func TestUnreadableRecordsStopACommand(t *testing.T) {
	commands := map[string]func(*testing.T, API) error{
		"pay": func(t *testing.T, api API) error {
			_, err := api.Pay(t.Context(), Payment{ID: "gym", Due: day(3, 15)})
			return err
		},
		"post":   func(t *testing.T, api API) error { _, err := api.PostDue(t.Context()); return err },
		"match":  func(t *testing.T, api API) error { _, err := api.Match(t.Context()); return err },
		"remove": func(t *testing.T, api API) error { _, err := api.Remove(t.Context(), "gym"); return err },
		"pause":  func(t *testing.T, api API) error { _, err := api.Pause(t.Context(), "gym", true); return err },
		"cancel": func(t *testing.T, api API) error { _, err := api.Cancel(t.Context(), "Gym"); return err },
		"track": func(t *testing.T, api API) error {
			_, err := api.Track(t.Context(), Charge{ID: "new", Name: "Radio", Amount: usd(-1000), Cadence: domain.CadenceMonthly,
				LastSeen: day(3, 10), AccountID: "eur", TransactionIDs: []string{"bank"}})
			return err
		},
		"price": func(t *testing.T, api API) error {
			_, err := api.AcceptPrice(t.Context(), PriceChange{ID: "gym", Price: usd(4000), BudgetID: "tv"})
			return err
		},
		"plain price": func(t *testing.T, api API) error {
			_, err := api.AcceptPrice(t.Context(), PriceChange{ID: "gym", Price: usd(4000)})
			return err
		},
		"amount": func(t *testing.T, api API) error {
			form, err := api.Form(t.Context(), "gym")
			if err != nil {
				return err
			}
			form.Amount = usd(-4000)
			_, err = api.Edit(t.Context(), form)
			return err
		},
		"next date": func(t *testing.T, api API) error {
			form, err := api.Form(t.Context(), "gym")
			if err != nil {
				return err
			}
			form.NextDue = day(4, 15)
			_, err = api.Edit(t.Context(), form)
			return err
		},
	}
	for table, stops := range map[string][]string{
		"recurring":        {"post", "match"},
		"accounts":         {"pay", "price"},
		"categories":       {"price"},
		"budgets":          {"price"},
		"txnlinks":         {"pay", "post", "match", "remove", "track", "next date"},
		"payeealiases":     {"match"},
		"transactions":     {"match"},
		"goals":            {"pay", "remove", "pause", "track"},
		"tasks":            {"remove"},
		"subcancellations": {"cancel"},
	} {
		for _, name := range stops {
			gym := bill("gym", day(3, 15))
			gym.Autopost, gym.CategoryID = true, "tv"
			f, api := setup(t, gym)
			kerneltest.Seed(t, f, kernel.Budgets, domain.Budget{ID: "tv", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
				CategoryID: "tv", Period: domain.PeriodMonthly, Limit: usd(5000)})
			f.Unreadable("a command stops at a record it cannot read")
			f.Store.Write(t, table, "damaged", "not a record")
			before := fmt.Sprint(f.Store.Dump())
			if err := commands[name](t, api); err == nil {
				t.Errorf("%s went on without reading %s", name, table)
			}
			if fmt.Sprint(f.Store.Dump()) != before {
				t.Errorf("%s wrote something although %s could not be read", name, table)
			}
		}
	}
}
