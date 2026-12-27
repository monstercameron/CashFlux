// SPDX-License-Identifier: MIT

package routines_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/debt"
	"github.com/monstercameron/CashFlux/internal/kernel/documents"
	"github.com/monstercameron/CashFlux/internal/kernel/duplicates"
	"github.com/monstercameron/CashFlux/internal/kernel/events"
	"github.com/monstercameron/CashFlux/internal/kernel/fixplan"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/widgetcfg"
)

// minimalValidPNG is a real 1x1 PNG image so goals.AddPhoto's image decoder accepts it.
var minimalValidPNG = []byte{
	0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a,
	0x00, 0x00, 0x00, 0x0d, 0x49, 0x48, 0x44, 0x52,
	0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
	0x08, 0x02, 0x00, 0x00, 0x00, 0x90, 0x77, 0x53,
	0xde, 0x00, 0x00, 0x00, 0x0c, 0x49, 0x44, 0x41,
	0x54, 0x08, 0xd7, 0x63, 0xf8, 0xcf, 0xc0, 0x00,
	0x00, 0x03, 0x01, 0x01, 0x00, 0x18, 0xdd, 0x8d,
	0xb0, 0x00, 0x00, 0x00, 0x00, 0x49, 0x45, 0x4e,
	0x44, 0xae, 0x42, 0x60, 0x82,
}

func commandCasesPart2() map[string]cmdCase {
	today := cmdTestToday
	csvSample := []byte("Date,Description,Amount\n2026-03-17,Bakery,-14.50\n2026-03-16,Bookshop,-22.00\n")
	return map[string]cmdCase{
		// === Dashboard (13) ===
		"Dashboard.Move": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Dashboard.Move(t.Context(), dashboard.TileWorth, 0)
			},
		},
		"Dashboard.Resize": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Dashboard.Resize(t.Context(), dashboard.TileWorth, dashboard.Full, 1)
			},
		},
		"Dashboard.SetHidden": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Dashboard.SetHidden(t.Context(), []string{dashboard.TileWorth}, true)
			},
		},
		"Dashboard.Focus": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Dashboard.Focus(t.Context(), dashboard.FocusPayday)
			},
		},
		"Dashboard.Configure": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Dashboard.Configure(t.Context(), dashboard.TileWorth, widgetcfg.Config{widgetcfg.AccentKey: "#336699"})
			},
		},
		"Dashboard.AddTile": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Dashboard.AddTile(t.Context(), dashboard.NewTile{
					ID:     "custom:tile1",
					Spec:   &domain.WidgetSpec{SchemaVersion: 1, ID: "custom:tile1", Kind: domain.KindKPI, Title: "Custom", Scalar: &domain.ScalarBind{Expr: "1 + 1"}},
					Width:  1,
					Height: 1,
				})
			},
		},
		"Dashboard.RemoveTile": {
			prepare: func(t *testing.T, env *cmdEnv) {
				_, err := env.host.Dashboard.AddTile(t.Context(), dashboard.NewTile{
					ID:     "custom:tilerm",
					Spec:   &domain.WidgetSpec{SchemaVersion: 1, ID: "custom:tilerm", Kind: domain.KindKPI, Title: "Custom", Scalar: &domain.ScalarBind{Expr: "1 + 1"}},
					Width:  1,
					Height: 1,
				})
				ok(t, err)
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Dashboard.RemoveTile(t.Context(), "custom:tilerm")
			},
		},
		"Dashboard.PinView": {
			prepare: func(t *testing.T, env *cmdEnv) {
				_, err := env.host.Transactions.SaveView(t.Context(), "sv-pin", "Food View", transactions.View{CategoryIDs: []string{"cat-food"}})
				ok(t, err)
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Dashboard.PinView(t.Context(), "us:pin1", "sv-pin", "Food View")
			},
		},
		"Dashboard.UnpinView": {
			prepare: func(t *testing.T, env *cmdEnv) {
				_, err := env.host.Transactions.SaveView(t.Context(), "sv-unpin", "Food View", transactions.View{CategoryIDs: []string{"cat-food"}})
				ok(t, err)
				_, err = env.host.Dashboard.PinView(t.Context(), "us:pin2", "sv-unpin", "Food View")
				ok(t, err)
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Dashboard.UnpinView(t.Context(), "sv-unpin")
			},
		},
		"Dashboard.DismissUnconfirmed": {
			prepare: func(t *testing.T, env *cmdEnv) {
				acct, found, err := env.app.Store().GetAccount("a-chk")
				ok(t, err)
				if !found {
					t.Fatal("a-chk missing")
				}
				acct.BalanceAsOf = today.AddDate(0, -2, 0)
				ok(t, env.app.Store().PutAccount(acct))
				ok(t, env.app.AfterReversal())
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Dashboard.DismissUnconfirmed(t.Context())
			},
		},
		"Dashboard.DismissSetup": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Dashboard.DismissSetup(t.Context())
			},
		},
		"Dashboard.Visit": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Dashboard.Visit(t.Context())
			},
		},
		"Dashboard.CaughtUp": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Dashboard.CaughtUp(t.Context())
			},
		},

		// === Debt (2) ===
		"Debt.SetPlan": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				p, err := env.host.Debt.Page(t.Context(), debt.View{})
				ok(t, err)
				edit := p.Plan.Edit
				edit.Extra = usd(200_00)
				edit.By = debt.ByBalance
				return env.host.Debt.SetPlan(t.Context(), edit)
			},
		},
		"Debt.SetInPlan": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Debt.SetInPlan(t.Context(), "a-loan", false)
			},
		},

		// === Documents (12) ===
		"Documents.Read": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				out, err := env.host.Documents.Read(t.Context(), "imp-read", documents.File{
					Name: "march.csv", MIME: "text/csv", Data: csvSample, AccountID: "a-chk",
				})
				return out.Receipt, err
			},
		},
		"Documents.ReadWithService": {
			prepare: func(t *testing.T, env *cmdEnv) {
				env.ai.sendReply = `{"kind":"receipt","shop":"Corner Market","day":"2026-03-17","total":"4.50","currency":"USD","accounts":[],"rows":[{"day":"","text":"Bread","amount":"3.20","category":"Food","currency":""}]}`
				_, err := env.host.Documents.Read(t.Context(), "imp-ai", documents.File{
					Name: "receipt.png", MIME: "image/png", Data: minimalValidPNG, AccountID: "a-chk",
				})
				ok(t, err)
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				offer, err := env.host.Documents.Offer(t.Context(), "imp-ai", documents.AskRead)
				ok(t, err)
				out, err := env.host.Documents.ReadWithService(t.Context(), "imp-ai", offer.Agreed)
				return out.Receipt, err
			},
			ignoreAISpend: true,
		},
		"Documents.Answer": {
			prepare: func(t *testing.T, env *cmdEnv) {
				// Omit AccountID so Documents asks QuestionAccount.
				_, err := env.host.Documents.Read(t.Context(), "imp-ans", documents.File{
					Name: "march.csv", MIME: "text/csv", Data: csvSample,
				})
				ok(t, err)
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Documents.Answer(t.Context(), "imp-ans", documents.QuestionAccount, "a-chk")
			},
		},
		"Documents.SetColumns": {
			prepare: func(t *testing.T, env *cmdEnv) {
				_, err := env.host.Documents.Read(t.Context(), "imp-cols", documents.File{
					Name: "march.csv", MIME: "text/csv", Data: csvSample, AccountID: "a-chk",
				})
				ok(t, err)
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Documents.SetColumns(t.Context(), "imp-cols", map[documents.Column]int{
					documents.ColumnDay: 0, documents.ColumnText: 1, documents.ColumnAmount: 2,
				})
			},
		},
		"Documents.SetStatement": {
			prepare: func(t *testing.T, env *cmdEnv) {
				_, err := env.host.Documents.Read(t.Context(), "imp-stmt", documents.File{
					Name: "march.csv", MIME: "text/csv", Data: csvSample, AccountID: "a-chk",
				})
				ok(t, err)
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				start, end := usd(5000_00), usd(4963_50)
				return env.host.Documents.SetStatement(t.Context(), "imp-stmt", &start, &end)
			},
		},
		"Documents.Decide": {
			prepare: func(t *testing.T, env *cmdEnv) {
				_, err := env.host.Documents.Read(t.Context(), "imp-dec", documents.File{
					Name: "march.csv", MIME: "text/csv", Data: csvSample, AccountID: "a-chk",
				})
				ok(t, err)
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				rev, err := env.host.Documents.Review(t.Context(), "imp-dec")
				ok(t, err)
				return env.host.Documents.Decide(t.Context(), "imp-dec", documents.Decision{Kind: documents.Leave}, rev.Lines.New[0].ID)
			},
		},
		"Documents.EditLine": {
			prepare: func(t *testing.T, env *cmdEnv) {
				_, err := env.host.Documents.Read(t.Context(), "imp-edit", documents.File{
					Name: "march.csv", MIME: "text/csv", Data: csvSample, AccountID: "a-chk",
				})
				ok(t, err)
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				rev, err := env.host.Documents.Review(t.Context(), "imp-edit")
				ok(t, err)
				amt := usd(-15_00)
				return env.host.Documents.EditLine(t.Context(), "imp-edit", documents.LineEdit{
					ID: rev.Lines.New[0].ID, Day: today.AddDate(0, 0, -1), Text: "Corner Bakery", Amount: &amt, CategoryID: "cat-food",
				})
			},
		},
		"Documents.Categorize": {
			prepare: func(t *testing.T, env *cmdEnv) {
				_, err := env.host.Documents.Read(t.Context(), "imp-cat", documents.File{
					Name: "march.csv", MIME: "text/csv", Data: csvSample, AccountID: "a-chk",
				})
				ok(t, err)
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				rev, err := env.host.Documents.Review(t.Context(), "imp-cat")
				ok(t, err)
				return env.host.Documents.Categorize(t.Context(), "imp-cat", "cat-food", rev.Lines.New[0].ID)
			},
		},
		"Documents.FileRest": {
			prepare: func(t *testing.T, env *cmdEnv) {
				env.ai.sendReply = `{"kind":"receipt","shop":"Corner Market","day":"2026-03-17","total":"4.50","currency":"USD","accounts":[],"rows":[{"day":"","text":"Bread","amount":"3.20","category":"Food","currency":""}]}`
				_, err := env.host.Documents.Read(t.Context(), "imp-rest", documents.File{
					Name: "receipt.png", MIME: "image/png", Data: minimalValidPNG, AccountID: "a-chk",
				})
				ok(t, err)
				offer, err := env.host.Documents.Offer(t.Context(), "imp-rest", documents.AskRead)
				ok(t, err)
				_, err = env.host.Documents.ReadWithService(t.Context(), "imp-rest", offer.Agreed)
				ok(t, err)
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Documents.FileRest(t.Context(), "imp-rest", "cat-food")
			},
		},
		"Documents.Add": {
			prepare: func(t *testing.T, env *cmdEnv) {
				_, err := env.host.Documents.Read(t.Context(), "imp-add", documents.File{
					Name: "march.csv", MIME: "text/csv", Data: csvSample, AccountID: "a-chk",
				})
				ok(t, err)
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				rev, err := env.host.Documents.Review(t.Context(), "imp-add")
				ok(t, err)
				return env.host.Documents.Add(t.Context(), "imp-add", rev.Stamp)
			},
		},
		"Documents.TakeBack": {
			prepare: func(t *testing.T, env *cmdEnv) {
				_, err := env.host.Documents.Read(t.Context(), "imp-tb", documents.File{
					Name: "march.csv", MIME: "text/csv", Data: csvSample, AccountID: "a-chk",
				})
				ok(t, err)
				rev, err := env.host.Documents.Review(t.Context(), "imp-tb")
				ok(t, err)
				_, err = env.host.Documents.Add(t.Context(), "imp-tb", rev.Stamp)
				ok(t, err)
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Documents.TakeBack(t.Context(), "imp-tb", documents.ChangedRemove)
			},
		},
		"Documents.Discard": {
			prepare: func(t *testing.T, env *cmdEnv) {
				_, err := env.host.Documents.Read(t.Context(), "imp-disc", documents.File{
					Name: "march.csv", MIME: "text/csv", Data: csvSample, AccountID: "a-chk",
				})
				ok(t, err)
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Documents.Discard(t.Context(), "imp-disc")
			},
		},

		// === Duplicates (3) ===
		"Duplicates.Merge": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				page, err := env.host.Duplicates.Page(t.Context(), duplicates.View{})
				ok(t, err)
				all := append(append([]duplicates.Group{}, page.Likely...), page.Unclear...)
				if len(all) == 0 {
					t.Fatal("expected duplicate group")
				}
				g := all[0]
				entries := make([]duplicates.Entry, len(g.Entries))
				ids := make([]string, len(g.Entries))
				for i, e := range g.Entries {
					entries[i] = duplicates.Entry{TransactionID: e.TransactionID, Stamp: e.Stamp}
					ids[i] = e.TransactionID
				}
				return env.host.Duplicates.Merge(t.Context(), duplicates.Merge{Group: entries, TickedIDs: ids})
			},
		},
		"Duplicates.KeepApart": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				page, err := env.host.Duplicates.Page(t.Context(), duplicates.View{})
				ok(t, err)
				all := append(append([]duplicates.Group{}, page.Likely...), page.Unclear...)
				if len(all) == 0 {
					t.Fatal("expected duplicate group")
				}
				g := all[0]
				entries := make([]duplicates.Entry, len(g.Entries))
				for i, e := range g.Entries {
					entries[i] = duplicates.Entry{TransactionID: e.TransactionID, Stamp: e.Stamp}
				}
				return env.host.Duplicates.KeepApart(t.Context(), entries)
			},
		},
		"Duplicates.AskAgain": {
			prepare: func(t *testing.T, env *cmdEnv) {
				page, err := env.host.Duplicates.Page(t.Context(), duplicates.View{})
				ok(t, err)
				all := append(append([]duplicates.Group{}, page.Likely...), page.Unclear...)
				if len(all) == 0 {
					t.Fatal("expected duplicate group")
				}
				g := all[0]
				entries := make([]duplicates.Entry, len(g.Entries))
				for i, e := range g.Entries {
					entries[i] = duplicates.Entry{TransactionID: e.TransactionID, Stamp: e.Stamp}
				}
				_, err = env.host.Duplicates.KeepApart(t.Context(), entries)
				ok(t, err)
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Duplicates.AskAgain(t.Context(), "t-dup-1")
			},
		},

		// === Events (5) ===
		"Events.Add": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				planned := usd(500_00)
				out, err := env.host.Events.Add(t.Context(), events.Draft{
					ID: "ev-new", Name: "Summer Trip", FirstDay: today, LastDay: today.AddDate(0, 0, 7), Planned: &planned,
				})
				return out.Receipt, err
			},
		},
		"Events.Edit": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				st := stampOf(t, env.host.Kernel, kernel.Events, "ev-1")
				out, err := env.host.Events.Edit(t.Context(), events.Edit{
					Draft: events.Draft{ID: "ev-1", Name: "Spring Holiday", FirstDay: today.AddDate(0, 0, -5), LastDay: today.AddDate(0, 0, 5)},
					Stamp: st,
				})
				return out.Receipt, err
			},
		},
		"Events.Choose": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				st := stampOf(t, env.host.Kernel, kernel.Transactions, "t-coffee")
				out, err := env.host.Events.Choose(t.Context(), events.Choice{
					EventID: "ev-1",
					Leave:   []events.Ref{{ID: "t-coffee", Stamp: st}},
				})
				return out.Receipt, err
			},
		},
		"Events.Remove": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Events.Remove(t.Context(), "ev-1")
			},
		},
		"Events.SetTagged": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Events.SetTagged(t.Context(), "ev-1", "t-old-unfiled", true)
			},
		},

		// === FixPlan (2) ===
		"FixPlan.Answer": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.FixPlan.Answer(t.Context(), fixplan.Match, fixplan.Yes)
			},
		},
		"FixPlan.Choose": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.FixPlan.Choose(t.Context(), fixplan.BabySteps)
			},
		},

		// === Goals (22) ===
		"Goals.SetAsideAll": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				stGoal := stampOf(t, env.host.Kernel, kernel.Goals, "g-trip")
				stAcct := stampOf(t, env.host.Kernel, kernel.Accounts, "a-sav")
				return env.host.Goals.SetAsideAll(t.Context(), goals.Plan{
					ID:     "ga-plan-1",
					Parts:  []goals.PlanPart{{GoalID: "g-trip", AccountID: "a-sav", Amount: usd(50_00)}},
					Stamps: map[string]kernel.Stamp{"g-trip": stGoal, "a-sav": stAcct},
				})
			},
		},
		"Goals.SetAside": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				amt := usd(100_00)
				out, err := env.host.Goals.SetAside(t.Context(), goals.SetAside{
					ID: "aside-1", GoalID: "g-trip", AccountID: "a-sav", Amount: &amt, Day: today,
				})
				return out.Receipt, err
			},
		},
		"Goals.TakeOut": {
			prepare: func(t *testing.T, env *cmdEnv) {
				amt := usd(100_00)
				_, err := env.host.Goals.SetAside(t.Context(), goals.SetAside{
					ID: "aside-take", GoalID: "g-trip", AccountID: "a-sav", Amount: &amt, Day: today,
				})
				ok(t, err)
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				amt := usd(40_00)
				return env.host.Goals.TakeOut(t.Context(), goals.TakeOut{
					ID: "take-1", GoalID: "g-trip", AccountID: "a-sav", Amount: &amt,
				})
			},
		},
		"Goals.Locate": {
			prepare: func(t *testing.T, env *cmdEnv) {
				ok(t, env.app.Store().PutGoal(domain.Goal{
					ID: "g-loose", Name: "Loose Goal", TargetAmount: usd(500_00), CurrentAmount: usd(100_00),
					OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
				}))
				ok(t, env.app.AfterReversal())
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				amt := usd(100_00)
				return env.host.Goals.Locate(t.Context(), goals.Locate{
					ID: "loc-1", GoalID: "g-loose", AccountID: "a-sav", Amount: &amt,
				})
			},
		},
		"Goals.TakeBack": {
			prepare: func(t *testing.T, env *cmdEnv) {
				amt := usd(80_00)
				_, err := env.host.Goals.SetAside(t.Context(), goals.SetAside{
					ID: "aside-tb", GoalID: "g-trip", AccountID: "a-sav", Amount: &amt, Day: today,
				})
				ok(t, err)
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Goals.TakeBack(t.Context(), "g-trip", "aside-tb")
			},
		},
		"Goals.Add": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				target := usd(600_00)
				return env.host.Goals.Add(t.Context(), goals.Draft{
					ID: "g-new", Name: "New Laptop", Measure: goals.Money, Currency: "USD",
					Target: &target, AccountID: "a-sav", OwnerID: domain.GroupOwnerID,
				})
			},
		},
		"Goals.Edit": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				st := stampOf(t, env.host.Kernel, kernel.Goals, "g-trip")
				target := usd(1200_00)
				return env.host.Goals.Edit(t.Context(), goals.Edit{
					Draft: goals.Draft{
						ID: "g-trip", Name: "Big Vacation", Measure: goals.Money, Currency: "USD",
						Target: &target, AccountID: "a-sav", Day: today.AddDate(0, 6, 0), OwnerID: domain.GroupOwnerID,
					},
					Stamp: st,
				})
			},
		},
		"Goals.Remove": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				out, err := env.host.Goals.Remove(t.Context(), "g-emer")
				return out.Receipt, err
			},
		},
		"Goals.AnswerDebt": {
			prepare: func(t *testing.T, env *cmdEnv) {
				ok(t, env.app.Store().PutGoal(domain.Goal{
					ID: "g-debt", Name: "Pay Card", TargetAmount: usd(400_00), AccountID: "a-card",
					OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
				}))
				ok(t, env.app.AfterReversal())
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				out, err := env.host.Goals.AnswerDebt(t.Context(), "g-debt", "a-card", false)
				return out.Receipt, err
			},
		},
		"Goals.SetPlan": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				m := usd(150_00)
				return env.host.Goals.SetPlan(t.Context(), "g-trip", &m)
			},
		},
		"Goals.SetDay": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Goals.SetDay(t.Context(), "g-trip", today.AddDate(1, 0, 0))
			},
		},
		"Goals.Pause": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Goals.Pause(t.Context(), "g-trip", today.AddDate(0, 1, 0))
			},
		},
		"Goals.Resume": {
			prepare: func(t *testing.T, env *cmdEnv) {
				_, err := env.host.Goals.Pause(t.Context(), "g-trip", today.AddDate(0, 1, 0))
				ok(t, err)
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Goals.Resume(t.Context(), "g-trip")
			},
		},
		"Goals.Finish": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				out, err := env.host.Goals.Finish(t.Context(), "g-trip")
				return out.Receipt, err
			},
		},
		"Goals.Reopen": {
			prepare: func(t *testing.T, env *cmdEnv) {
				_, err := env.host.Goals.Finish(t.Context(), "g-trip")
				ok(t, err)
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Goals.Reopen(t.Context(), "g-trip")
			},
		},
		"Goals.SetDone": {
			prepare: func(t *testing.T, env *cmdEnv) {
				_, err := env.host.Goals.Add(t.Context(), goals.Draft{
					ID: "g-once", Name: "Write Will", Measure: goals.Once, OwnerID: domain.GroupOwnerID,
				})
				ok(t, err)
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Goals.SetDone(t.Context(), "g-once", true)
			},
		},
		"Goals.CheckIn": {
			prepare: func(t *testing.T, env *cmdEnv) {
				cnt := 4
				_, err := env.host.Goals.Add(t.Context(), goals.Draft{
					ID: "g-check", Name: "Review Budget", Measure: goals.Checks,
					Count: &cnt, Rhythm: goals.Monthly, OwnerID: domain.GroupOwnerID,
				})
				ok(t, err)
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Goals.CheckIn(t.Context(), "g-check")
			},
		},
		"Goals.AddPhoto": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Goals.AddPhoto(t.Context(), "g-trip", goals.Photo{
					FileID: "photo-1", Name: "beach.png", MIME: "image/png", Data: minimalValidPNG, Text: "Beach",
				})
			},
		},
		"Goals.SetPhoto": {
			prepare: func(t *testing.T, env *cmdEnv) {
				_, err := env.host.Goals.AddPhoto(t.Context(), "g-trip", goals.Photo{
					FileID: "photo-2", Name: "beach.png", MIME: "image/png", Data: minimalValidPNG, Text: "Beach",
				})
				ok(t, err)
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Goals.SetPhoto(t.Context(), "g-emer", "photo-2")
			},
		},
		"Goals.SetPhotoText": {
			prepare: func(t *testing.T, env *cmdEnv) {
				_, err := env.host.Goals.AddPhoto(t.Context(), "g-trip", goals.Photo{
					FileID: "photo-3", Name: "beach.png", MIME: "image/png", Data: minimalValidPNG, Text: "Old text",
				})
				ok(t, err)
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Goals.SetPhotoText(t.Context(), "g-trip", "Sunny coast")
			},
		},
		"Goals.SetOrder": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Goals.SetOrder(t.Context(), []string{"g-emer", "g-trip"})
			},
		},
		"Goals.SetRoundUps": {
			prepare: func(t *testing.T, env *cmdEnv) {
				// Goals.SetRoundUps refuses while account-level roundUpEnabled is on; turn only that flag off
				// while keeping sweep, waiting errands, due autopost bills, waiting transfers, and workflows.
				ok(t, env.app.Store().SetSettingKV("cashflux:prefs", `{"roundUpEnabled":false,"sweepEnabled":true,"sweepFromAccountId":"a-chk","sweepToAccountId":"a-sav","sweepBufferMinor":50000,"sweepLastPeriod":"2026-02"}`))
				ok(t, env.app.AfterReversal())
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Goals.SetRoundUps(t.Context(), goals.RoundUpRule{
					On: true, GoalID: "g-trip", AccountIDs: []string{"a-chk"},
				})
			},
		},

		// === Household (8) ===
		"Household.Split": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				amt := usd(80_00)
				return env.host.Household.Split(t.Context(), household.CostDraft{
					ID: "se-new", Amount: &amt, Currency: "USD",
					PayerID: "m1", SharedBy: []string{"m1", "m2"}, How: household.Equally,
					Day: today, What: "Groceries",
				})
			},
		},
		"Household.EditCost": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				st := stampOf(t, env.host.Kernel, kernel.SharedExpenses, "se-1")
				amt := usd(70_00)
				return env.host.Household.EditCost(t.Context(), household.CostEdit{
					CostDraft: household.CostDraft{
						ID: "se-1", Amount: &amt, Currency: "USD",
						PayerID: "m1", SharedBy: []string{"m1", "m2"}, How: household.Equally,
						Day: today.AddDate(0, 0, -1), What: "Dinner edited",
					},
					Stamp: st,
				})
			},
		},
		"Household.Pay": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				page, err := env.host.Household.Page(t.Context(), household.View{})
				ok(t, err)
				if len(page.Payments) == 0 {
					t.Fatal("expected household debt between m1 and m2")
				}
				return env.host.Household.Pay(t.Context(), household.PaymentDraft{
					DebtID: page.Payments[0].ID, Day: today,
				})
			},
		},
		"Household.RemoveEntry": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Household.RemoveEntry(t.Context(), "se-1")
			},
		},
		"Household.AddPerson": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Household.AddPerson(t.Context(), household.PersonDraft{
					ID: "m3", Name: "Cleo", Role: domain.RoleViewer,
				})
			},
		},
		"Household.EditPerson": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				st := stampOf(t, env.host.Kernel, kernel.Members, "m2")
				return env.host.Household.EditPerson(t.Context(), household.PersonEdit{
					PersonDraft: household.PersonDraft{ID: "m2", Name: "Robert", Role: domain.RoleAdmin},
					Stamp:       st,
				})
			},
		},
		"Household.UseForNew": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Household.UseForNew(t.Context(), "m2")
			},
		},
		"Household.RemovePerson": {
			prepare: func(t *testing.T, env *cmdEnv) {
				_, err := env.host.Household.AddPerson(t.Context(), household.PersonDraft{
					ID: "m3", Name: "Cleo", Role: domain.RoleViewer,
				})
				ok(t, err)
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Household.RemovePerson(t.Context(), "m3", "m1")
			},
		},
	}
}
