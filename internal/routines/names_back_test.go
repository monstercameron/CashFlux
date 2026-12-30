// SPDX-License-Identifier: MIT

package routines_test

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/activity"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/kernel/documents"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/kernel/networth"
	"github.com/monstercameron/CashFlux/internal/kernel/reports"
	"github.com/monstercameron/CashFlux/internal/kernel/rules"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/kernel/tasks"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/prefs"
)

// nameEverything names what the test takes away in every saved view, filter, rule and setting.
func nameEverything(t *testing.T, env *cmdEnv) {
	t.Helper()
	ctx, h := t.Context(), env.host
	done := func(_ kernel.Receipt, err error) { t.Helper(); ok(t, err) }
	limit := usd(100_00)
	done(h.Household.AddPerson(ctx, household.PersonDraft{ID: "dora", Name: "Dora", Role: domain.RoleAdmin}))
	done(h.Categories.Add(ctx, categories.Draft{ID: "cat-side", Name: "Side job", Kind: categories.Income}))
	done(h.Tasks.Add(ctx, tasks.Draft{ID: "tk-dora", Fields: tasks.Fields{Title: "Ask the bank", MemberID: "dora"}}))
	for _, saved := range []struct {
		id   string
		view transactions.View
	}{
		{"account", transactions.View{AccountIDs: []string{"a-empty"}}}, {"accounts", transactions.View{AccountIDs: []string{"a-empty", "a-chk"}}}, {"bank", transactions.View{BankID: "inst-1"}}, {"member", transactions.View{MemberIDs: []string{"dora"}}},
		{"budget", transactions.View{BudgetID: "b-food"}}, {"event", transactions.View{EventID: "ev-1"}}, {"bill", transactions.View{BillID: "rec-manual"}}, {"fun", transactions.View{CategoryIDs: []string{"cat-fun"}}}, {"both", transactions.View{CategoryIDs: []string{"cat-fun", "cat-rent"}}},
	} {
		done(h.Transactions.SaveView(ctx, "tv-"+saved.id, saved.id, saved.view))
	}
	for _, saved := range []struct {
		id   string
		view reports.View
	}{
		{"account", reports.View{AccountIDs: []string{"a-empty", "a-chk"}}}, {"only", reports.View{AccountIDs: []string{"a-empty"}}}, {"bank", reports.View{BankID: "inst-1"}}, {"member", reports.View{MemberIDs: []string{"dora"}}},
	} {
		done(h.Reports.SaveView(ctx, "pv-"+saved.id, saved.id, saved.view))
	}
	done(h.Tasks.SaveView(ctx, "Dora's", tasks.View{MemberID: "dora"}))
	done(h.NetWorth.Choose(ctx, networth.Choice{Months: 6}))
	done(h.Dashboard.PinView(ctx, "us:pin", "tv-fun", "Fun"))
	done(h.Accounts.SetFolded(ctx, "grp-1", true))
	balance := usd(10_00)
	done(h.Accounts.KeepStatement(ctx, "a-empty", accounts.Statement{Balance: &balance, Day: cmdTestToday}))
	done(h.Settings.SetAlert(ctx, settings.AlertEdit{Kind: settings.AlertLarge, On: true, Limit: &limit, MemberID: "dora", Stamp: largeAlert(t, env).Stamp}))
	done(h.Rules.Add(ctx, rules.Draft{ID: "rl-dora", Text: "Barber", Category: "cat-fun", MemberID: "dora"}))
	done(h.Budgets.SetLeftoverRule(ctx, budgets.LeftoverRule{On: true, GoalID: "g-emer", BudgetIDs: []string{"b-food"}}))
	done(h.Goals.SetRoundUps(ctx, goals.RoundUpRule{GoalID: "g-emer", AccountIDs: []string{"a-empty"}}))
	done(h.Allocation.LeaveOut(ctx, "account:a-empty", true))
	done(h.Allocation.LeaveOut(ctx, "goal:g-emer", true))
	_, err := h.Documents.Read(ctx, "im-names", documents.File{Name: "march.csv", MIME: "text/csv", Data: []byte("Date,Description,Amount\n2026-03-10,Barber,-30.00\n2026-03-11,Bakery,-4.20\n"), AccountID: "a-empty"})
	ok(t, err)
	review, err := h.Documents.Review(ctx, "im-names")
	ok(t, err)
	done(h.Documents.Categorize(ctx, "im-names", "cat-fun", review.Lines.New[0].ID))
	for name, raw := range map[string]string{
		"cashflux:networth:choices": `{"m1":{"Months":6},"dora":{"Months":24}}`, "cashflux:tx-filter": `{"accounts":"a-empty","member":"dora","category":"cat-fun,cat-unused"}`,
		"cashflux:nav-menu:dora": `{}`, "cashflux:invest:pools": `[{"name":"Old","accountIds":["a-empty","a-inv"]}]`, "regularSpendOverrides.v1": `{"essentialCategoryIds":["cat-fun"]}`,
	} {
		ok(t, env.app.SetKV(name, raw))
	}
	ok(t, env.app.Store().SetSettingKV("cashflux:standing-instructions", `{"instructions":[{"id":"i","kind":"never_draw_from","subject":"a-empty"}]}`))
	raw, _, err := env.app.Store().GetSettingKV("cashflux:prefs")
	ok(t, err)
	prefs := map[string]any{}
	if raw != "" {
		ok(t, json.Unmarshal([]byte(raw), &prefs))
	}
	prefs["sweepEnabled"], prefs["sweepFromAccountId"], prefs["sweepToAccountId"] = true, "a-chk", "a-empty"
	prefs["budgetIncomeMode"], prefs["budgetIncomeCategoryIds"] = "categories", []string{"cat-pay", "cat-side"}
	changed, err := json.Marshal(prefs)
	ok(t, err)
	ok(t, env.app.Store().SetSettingKV("cashflux:prefs", string(changed)))
	old := `{"schemaVersion":1,"id":"old","surface":"dashboard","spec":{"schemaVersion":1,"id":"old","kind":"native","nativeId":"trend","title":"Fun","settings":{"categoryId":"cat-fun"}},"layout":{}}`
	var tile domain.Placement
	ok(t, json.Unmarshal([]byte(old), &tile))
	ok(t, env.app.Store().PutPlacement(tile))
	amount := usd(800_00)
	done(h.Transactions.Add(ctx, transactions.Draft{ID: "t-sofa", AccountID: "a-chk", CategoryID: "cat-rent", Payee: "Sofa", Amount: &amount, Day: cmdTestToday}))
	_, err = h.Notifications.Check(ctx)
	ok(t, err)
}

func largeAlert(t *testing.T, env *cmdEnv) settings.AlertRule {
	t.Helper()
	all, err := env.host.Settings.Alerts(t.Context())
	ok(t, err)
	return all.Rules[slices.IndexFunc(all.Rules, func(r settings.AlertRule) bool { return r.Kind == settings.AlertLarge })]
}

// step is something that somebody does, or that the app does. It can be refused.
type step struct {
	name string
	do   func(t *testing.T, env *cmdEnv) (kernel.Receipt, error)
}

// leaving are the ways in which something goes that nameEverything names, by its id and who gets its things.
var leaving = []step{
	{"dora", func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
		return env.host.Household.RemovePerson(t.Context(), "dora", "")
	}},
	{"dora to m1", func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
		return env.host.Household.RemovePerson(t.Context(), "dora", "m1")
	}},
	{"a-empty", func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
		return env.host.Accounts.Remove(t.Context(), "a-empty")
	}},
	{"inst-1", func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
		return env.host.Accounts.RemoveInstitution(t.Context(), "inst-1")
	}},
	{"g-emer", func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
		out, err := env.host.Goals.Remove(t.Context(), "g-emer")
		return out.Receipt, err
	}},
	{"b-food", func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
		return env.host.Budgets.Remove(t.Context(), "b-food", stampOf(t, env.host.Kernel, kernel.Budgets, "b-food"))
	}},
	{"ev-1", func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
		return env.host.Events.Remove(t.Context(), "ev-1")
	}},
	{"rec-manual", func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
		return env.host.Recurring.Remove(t.Context(), "rec-manual")
	}},
	{"cat-fun to cat-food", func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
		out, err := env.host.Categories.Merge(t.Context(), categories.Merge{FromID: "cat-fun", Stamp: stampOf(t, env.host.Kernel, kernel.Categories, "cat-fun"), Into: categories.MergeTarget{ID: "cat-food"}})
		return out.Receipt, err
	}},
	{"cat-side to cat-pay", func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
		out, err := env.host.Categories.Merge(t.Context(), categories.Merge{FromID: "cat-side", Stamp: stampOf(t, env.host.Kernel, kernel.Categories, "cat-side"), Into: categories.MergeTarget{ID: "cat-pay"}})
		return out.Receipt, err
	}},
	{"cat-unused", func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
		out, err := env.host.Categories.Remove(t.Context(), "cat-unused", stampOf(t, env.host.Kernel, kernel.Categories, "cat-unused"))
		return out.Receipt, err
	}},
}

// around are steps on what names records, and on what they stand in, while one of them is gone.
var around = []step{
	{"save a report", func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
		return env.host.Reports.SaveView(t.Context(), "pv-new", "New", reports.View{AccountIDs: []string{"a-chk"}})
	}},
	{"save the open report again", func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
		return env.host.Reports.SaveView(t.Context(), "pv-new", "Newer", reports.View{BankID: "bank"})
	}},
	{"forget a report", func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
		return env.host.Reports.ForgetView(t.Context(), "pv-only")
	}},
	{"choose the time of reports", func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
		return env.host.Reports.Choose(t.Context(), reports.Time{Kind: reports.Months, Months: 3}, reports.None)
	}},
	{"save a view of to-dos", func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
		return env.host.Tasks.SaveView(t.Context(), "Urgent", tasks.View{Priority: tasks.High})
	}},
	{"remove a view of to-dos", func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
		return env.host.Tasks.RemoveView(t.Context(), "Urgent")
	}},
	{"choose the time of net worth", func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
		return env.host.NetWorth.Choose(t.Context(), networth.Choice{Months: 12})
	}},
	{"look for alerts", func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
		out, err := env.host.Notifications.Check(t.Context())
		return out.Receipt, err
	}},
	{"read an alert", func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
		return env.host.Notifications.SetRead(t.Context(), true, "default-large@txn:t-sofa")
	}},
	{"put an alert off", func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
		return env.host.Notifications.Snooze(t.Context(), 2, "default-large@txn:t-pair-out")
	}},
	{"throw an alert away", func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
		out, err := env.host.Notifications.Dismiss(t.Context(), "default-large@txn:t-pair-out")
		return out.Receipt, err
	}},
	{"look at the alerts", func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
		return env.host.Notifications.Visit(t.Context())
	}},
	{"file a line of the import", func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
		review, err := env.host.Documents.Review(t.Context(), "im-names")
		if err != nil || len(review.Lines.New) < 2 {
			return kernel.Receipt{}, fmt.Errorf("no second line: %w", err)
		}
		return env.host.Documents.Categorize(t.Context(), "im-names", "cat-rent", review.Lines.New[1].ID)
	}},
	{"leave a line of the import out", func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
		review, err := env.host.Documents.Review(t.Context(), "im-names")
		if err != nil || len(review.Lines.New) < 2 {
			return kernel.Receipt{}, fmt.Errorf("no second line: %w", err)
		}
		return env.host.Documents.Decide(t.Context(), "im-names", documents.Decision{Kind: documents.Leave}, review.Lines.New[1].ID)
	}},
	{"keep a statement", func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
		balance := usd(10_00)
		return env.host.Accounts.KeepStatement(t.Context(), "a-chk", accounts.Statement{Balance: &balance, Day: cmdTestToday})
	}},
	{"fold a group", func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
		return env.host.Accounts.SetFolded(t.Context(), "grp-1", true)
	}},
	{"buy something large", func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
		amount := usd(400_00)
		return env.host.Transactions.Add(t.Context(), transactions.Draft{ID: "t-lamp", AccountID: "a-chk", CategoryID: "cat-rent", Payee: "Lamp", Amount: &amount, Day: cmdTestToday})
	}},
	{"add a person", func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
		return env.host.Household.AddPerson(t.Context(), household.PersonDraft{ID: "eve", Name: "Eve", Role: domain.RoleViewer})
	}},
	{"start weeks on Monday", func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
		return env.host.Settings.SetWeekStart(t.Context(), prefs.WeekMonday)
	}},
	{"let the app tidy up", func(_ *testing.T, env *cmdEnv) (kernel.Receipt, error) {
		env.own.Look()
		env.computer.pass(0)
		return kernel.Receipt{}, nil
	}},
}

// TestAnUndoFromActivityBringsEveryNameBack takes away what saved views, filters, rules and settings name, does
// up to ten other things, and takes the removal back from Activity, which knows only what the history records.
func TestAnUndoFromActivityBringsEveryNameBack(t *testing.T) {
	tmpl, all := buildBaselineTemplate(t), everyQuestion()
	steps := append(slices.Clone(around), leaving...)
	compared := 0
	for i, gone := range leaving {
		t.Run(gone.name, func(t *testing.T) {
			rng := rand.New(rand.NewPCG(uint64(i), 11))
			var others []step
			for range 10 {
				others = append(others, steps[rng.IntN(len(steps))])
			}
			got := takeAwayAndBack(t, tmpl, all, gone, others)
			if got.blocked != activity.NotBlocked {
				t.Errorf("the Undo is refused: %+v", got)
			}
			compared += len(got.did)
		})
	}
	if compared < 3*len(leaving) {
		t.Errorf("only %d steps were left to compare", compared)
	}
}

// While something is gone, a value that keeps its name is no damage: not for the check of the books in Settings, and
// not for the list of missing categories. A backup keeps the name too, so that the Undo works after it is read in.
func TestAKeptNameIsNoDamageAndStaysInABackup(t *testing.T) {
	tmpl := buildBaselineTemplate(t)
	for _, gone := range leaving {
		t.Run(gone.name, func(t *testing.T) {
			env := newCmdEnv(t, tmpl)
			nameEverything(t, env)
			wrong := func() string {
				books, err := kernel.Query(t.Context(), env.host.Kernel, func(r kernel.Reader) (integrity.Input, error) { return kernelread.Books(r, env.computer.now) })
				ok(t, err)
				missing, err := env.host.Categories.Missing(t.Context())
				ok(t, err)
				found, err := env.home.Checks(t.Context())
				ok(t, err)
				return fmt.Sprintf("%+v %+v %+v", integrity.Run(books), missing, found)
			}
			named, before := storedValues(t, env), wrong()
			taken, err := gone.do(t, env)
			ok(t, err)
			if got := wrong(); got != before {
				t.Errorf("something is wrong with the books: %s\nand was %s", got, before)
			}

			backup, err := env.home.Backup(t.Context(), "")
			ok(t, err)
			read, err := env.home.Read(t.Context(), backup.Name, backup.Data, "")
			ok(t, err)
			_, err = env.home.Accept(t.Context(), read.ID)
			ok(t, err)
			plan, err := env.host.Activity.Plan(t.Context(), taken.EntryID)
			ok(t, err)
			_, err = env.host.Activity.Undo(t.Context(), taken.EntryID, plan.Stamp)
			ok(t, err)
			after := storedValues(t, env)
			for name, raw := range named {
				if strings.HasPrefix(name, "artifacts/") {
					continue // a backup carries the contents of files in them
				}
				if after[name] != raw {
					t.Errorf("%s%s", name, apartAt(after[name], raw))
				}
			}
		})
	}
}

// storedValues are the records and named values as they are stored, whatever order their fields are in.
func storedValues(t *testing.T, env *cmdEnv) map[string]string {
	t.Helper()
	out := map[string]string{}
	tables := dumpNonHistoryTables(t, env.app.Store())
	for table, rows := range tables {
		for _, row := range rows {
			text := string(row.Data)
			var value any
			if table == "appkv" || table == "settingskv" {
				ok(t, json.Unmarshal(row.Data, &text))
			}
			if json.Unmarshal([]byte(text), &value) == nil {
				raw, err := json.Marshal(value)
				ok(t, err)
				text = string(raw)
			}
			out[table+"/"+row.ID] = text
		}
	}
	return out
}

// tried is what became of one round of the search.
type tried struct {
	did     []string
	blocked activity.Reason
	also    int
}

// standsFor writes what is gone as what it stands for meanwhile, so that a step that only sees the one instead of
// the other counts as the same.
var standsFor = strings.NewReplacer("cat-fun", "cat-food", "cat-side", "cat-pay", "dora", "m1")

// trial is one of the two households that takeAwayAndBack compares.
type trial struct {
	*cmdEnv
	worked []bool   // which steps were done
	wrote  []string // what each step changed, in the order it did
	from   []int    // how many changes the history had before each step
}

// history lists the changes from the oldest on.
func (h *trial) history(t *testing.T) []auditlog.Entry {
	t.Helper()
	all, err := h.app.AuditTrail()
	ok(t, err)
	slices.Reverse(all)
	return all
}

func (h *trial) minute() { h.computer.now = h.computer.now.Add(time.Minute) }

// newTrial names everything, takes something away when gone says so, and does the other steps.
func newTrial(t *testing.T, tmpl baselineTemplate, gone *step, others []step) (*trial, kernel.Receipt) {
	t.Helper()
	h := &trial{cmdEnv: newCmdEnv(t, tmpl)}
	nameEverything(t, h.cmdEnv)
	h.minute()
	var taken kernel.Receipt
	if gone != nil {
		var err error
		taken, err = gone.do(t, h.cmdEnv)
		ok(t, err)
	}
	for _, other := range others {
		h.minute()
		h.from = append(h.from, len(h.history(t)))
		_, err := other.do(t, h.cmdEnv)
		h.worked = append(h.worked, err == nil)
		wrote := ""
		now := h.history(t)
		if len(now) < h.from[len(h.from)-1] { // everything was replaced
			h.worked[len(h.worked)-1] = false
			now = nil
			h.from[len(h.from)-1] = 0
		}
		for _, entry := range now[h.from[len(h.from)-1]:] {
			wrote += entry.Command
			for _, change := range entry.Changes {
				wrote += " " + change.Table + "/" + change.ID
				if !strings.HasSuffix(change.Table, "kv") { // a named value can differ by what was taken away
					wrote += change.Before + change.After
				}
			}
		}
		told, _, err := h.app.Store().GetKV("cashflux:notify:delivered") // alerts, which no history records
		ok(t, err)
		wrote += told
		h.wrote = append(h.wrote, standsFor.Replace(minted.ReplaceAllString(wrote, "-")))
	}
	h.minute()
	return h, taken
}

// takeAwayAndBack takes something away, does other things, and takes the removal back from Activity. Every page
// and every named value are then as in the same household where nothing was taken away, and where the changes
// that went with the removal are taken back too. Steps that do something else without what was taken away, such
// as raising every budget, are left out, because no Undo makes up for them.
func takeAwayAndBack(t *testing.T, tmpl baselineTemplate, all []question, gone step, others []step) tried {
	t.Helper()
	env, taken := newTrial(t, tmpl, &gone, others)
	same, _ := newTrial(t, tmpl, nil, others)
	var alike []step
	out := tried{}
	for i, other := range others {
		if env.worked[i] && same.worked[i] && env.wrote[i] == same.wrote[i] {
			alike, out.did = append(alike, other), append(out.did, other.name)
		}
	}
	if len(alike) < len(others) {
		return takeAwayAndBack(t, tmpl, all, gone, alike)
	}
	plan, err := env.host.Activity.Plan(t.Context(), taken.EntryID)
	ok(t, err)
	if plan.Blocked != activity.NotBlocked {
		out.blocked = plan.Blocked
		return out
	}
	out.also = len(plan.Also)
	history, past := env.history(t), same.history(t)
	removal := slices.IndexFunc(history, func(e auditlog.Entry) bool { return e.ID == taken.EntryID })
	for _, change := range plan.Also {
		at := slices.IndexFunc(history, func(e auditlog.Entry) bool { return e.ID == change.ID })
		twin := past[at-1] // the removal is not among them
		if at <= removal || twin.Command != history[at].Command {
			t.Fatalf("%s, then %v: %s is not %s", gone.name, out.did, twin.Command, history[at].Command)
		}
		again, err := same.host.Activity.Plan(t.Context(), twin.ID)
		ok(t, err)
		if len(again.Also) > 0 {
			t.Logf("SKIP %s, then %v: %s takes %d along", gone.name, out.did, twin.Command, len(again.Also))
			return out
		}
		_, err = same.host.Activity.Undo(t.Context(), twin.ID, again.Stamp)
		ok(t, err)
	}
	_, err = env.host.Activity.Undo(t.Context(), taken.EntryID, plan.Stamp)
	ok(t, err)

	tell := func(what string, got, want map[string]string) {
		for name, raw := range want {
			if got[name] != raw {
				t.Errorf("%s, then %v (%d go too): %s %s%s", gone.name, out.did, out.also, what, name, apartAt(got[name], raw))
			}
		}
		for name := range got {
			if _, known := want[name]; !known {
				t.Errorf("%s, then %v: %s %s is new: %s", gone.name, out.did, what, name, got[name])
			}
		}
	}
	// What the app raised meanwhile is for whoever got the alerts then, until it looks for alerts again, which it
	// does after the next change.
	got, want := storedValues(t, env.cmdEnv), storedValues(t, same.cmdEnv)
	delete(got, "appkv/cashflux:notify:feed")
	delete(want, "appkv/cashflux:notify:feed")
	tell("value", got, want)
	for _, h := range []*trial{env, same} {
		_, err := h.host.Notifications.Check(t.Context())
		ok(t, err)
	}
	tell("value", storedValues(t, env.cmdEnv), storedValues(t, same.cmdEnv))
	tell("page", answers(t, env.cmdEnv, all), answers(t, same.cmdEnv, all))
	return out
}

// apartAt shows where two texts begin to differ.
func apartAt(got, want string) string {
	i := 0
	for i < len(got) && i < len(want) && got[i] == want[i] {
		i++
	}
	from := max(0, i-120)
	return fmt.Sprintf("\n  got  …%s\n  want …%s", got[from:min(len(got), i+160)], want[from:min(len(want), i+160)])
}
