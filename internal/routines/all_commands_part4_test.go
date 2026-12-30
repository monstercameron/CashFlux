// SPDX-License-Identifier: MIT

package routines_test

import (
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/artifacts"
	"github.com/monstercameron/CashFlux/internal/kernel/reports"
	"github.com/monstercameron/CashFlux/internal/kernel/rules"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/kernel/setup"
	"github.com/monstercameron/CashFlux/internal/kernel/studio"
	"github.com/monstercameron/CashFlux/internal/kernel/tasks"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/kernel/workflows"
	"github.com/monstercameron/CashFlux/internal/store"
)

func commandCasesPart4() map[string]cmdCase {
	today := cmdTestToday
	return map[string]cmdCase{
		// === Reports (5) ===
		"Reports.Choose": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Reports.Choose(t.Context(), reports.Time{Kind: reports.Months, Months: 6}, reports.None)
			},
		},
		"Reports.SaveView": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Reports.SaveView(t.Context(), "rv-new", "Food Report", reports.View{
					Time: reports.Time{Kind: reports.Months, Months: 3},
				})
			},
		},
		"Reports.ForgetView": {
			prepare: func(t *testing.T, env *cmdEnv) {
				_, err := env.host.Reports.SaveView(t.Context(), "rv-rm", "Temp Report", reports.View{
					Time: reports.Time{Kind: reports.Months, Months: 3},
				})
				ok(t, err)
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Reports.ForgetView(t.Context(), "rv-rm")
			},
		},
		"Reports.EditTax": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				tax, err := env.host.Reports.Tax(t.Context(), today.Year())
				ok(t, err)
				rate := 2500
				return env.host.Reports.EditTax(t.Context(), reports.TaxEdit{
					TaxDraft: reports.TaxDraft{
						Year: today.Year(), IncomeCategoryIDs: []string{"cat-pay"}, Rate: &rate,
					},
					Stamp: tax.Stamp,
				})
			},
		},
		"Reports.RemoveCopy": {
			prepare: func(t *testing.T, env *cmdEnv) {
				ok(t, env.app.Store().SetKV("cashflux:report-snapshots", `[{"id":"tc-1","label":"Q1","base":"USD","income":100000,"expense":50000,"takenAt":"2026-03-01T00:00:00Z"}]`))
				ok(t, env.app.AfterReversal())
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Reports.RemoveCopy(t.Context(), "tc-1")
			},
		},

		// === Rules (9) ===
		"Rules.Add": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Rules.Add(t.Context(), rules.Draft{
					ID: "rl-new", Text: "Bakery", Category: "cat-food",
				})
			},
		},
		"Rules.Edit": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				st := stampOf(t, env.host.Kernel, kernel.Rules, "rl-1")
				return env.host.Rules.Edit(t.Context(), rules.Draft{
					ID: "rl-1", Stamp: st, Text: "Coffee Shop", Category: "cat-food",
				})
			},
		},
		"Rules.Remove": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Rules.Remove(t.Context(), "rl-1")
			},
		},
		"Rules.Move": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Rules.Move(t.Context(), "rl-2", "rl-1")
			},
		},
		"Rules.FilePast": {
			prepare: func(t *testing.T, env *cmdEnv) {
				// Add a rule matching Corner Shop so FilePast categorizes t-unfiled.
				_, err := env.host.Rules.Add(t.Context(), rules.Draft{
					ID: "rl-corner", Text: "Corner Shop", Category: "cat-food",
				})
				ok(t, err)
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Rules.FilePast(t.Context(), rules.Past{Since: rules.Always, How: rules.Fill})
			},
		},
		"Rules.Accept": {
			prepare: func(t *testing.T, env *cmdEnv) {
				// Seed repeated categorized payee transactions so Rules suggests a rule.
				for _, id := range []string{"t-sug-1", "t-sug-2", "t-sug-3"} {
					ok(t, env.app.Store().PutTransaction(domain.Transaction{
						ID: id, AccountID: "a-chk", Date: today.AddDate(0, 0, -2),
						Amount: usd(-9_00), CategoryID: "cat-fun", Payee: "Arcade", Desc: "Arcade", Source: domain.TxnSourceManual,
					}))
				}
				ok(t, env.app.AfterReversal())
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				page, err := env.host.Rules.Page(t.Context(), rules.View{})
				ok(t, err)
				if len(page.Suggestions) == 0 {
					t.Fatal("expected at least one rule suggestion")
				}
				return env.host.Rules.Accept(t.Context(), page.Suggestions[0].Key, "rl-acc-1")
			},
		},
		"Rules.Dismiss": {
			prepare: func(t *testing.T, env *cmdEnv) {
				for _, id := range []string{"t-dis-1", "t-dis-2", "t-dis-3"} {
					ok(t, env.app.Store().PutTransaction(domain.Transaction{
						ID: id, AccountID: "a-chk", Date: today.AddDate(0, 0, -2),
						Amount: usd(-9_00), CategoryID: "cat-fun", Payee: "Arcade", Desc: "Arcade", Source: domain.TxnSourceManual,
					}))
				}
				ok(t, env.app.AfterReversal())
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				page, err := env.host.Rules.Page(t.Context(), rules.View{})
				ok(t, err)
				if len(page.Suggestions) == 0 {
					t.Fatal("expected at least one rule suggestion")
				}
				return env.host.Rules.Dismiss(t.Context(), page.Suggestions[0].Key)
			},
		},
		"Rules.SaveName": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Rules.SaveName(t.Context(), rules.NameDraft{
					ID: "pa-new", Raw: "AMZN MKTP US", Shown: "Amazon",
				})
			},
		},
		"Rules.RemoveName": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Rules.RemoveName(t.Context(), "pa-1")
			},
		},

		// === Settings (17) ===
		"Settings.SetRate": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Settings.SetRate(t.Context(), settings.RateEdit{
					RateDraft: settings.RateDraft{Code: "GBP", Worth: "1.27", Day: today},
				})
			},
		},
		"Settings.RemoveRate": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				m, err := env.host.Settings.Currencies(t.Context())
				ok(t, err)
				for _, r := range m.Rates {
					if r.Code == "EUR" {
						return env.host.Settings.RemoveRate(t.Context(), "EUR", r.Stamp)
					}
				}
				t.Fatal("EUR rate not found")
				return kernel.Receipt{}, nil
			},
		},
		"Settings.SaveProposals": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Settings.SaveProposals(t.Context(), []settings.Proposal{{
					Code: "GBP", Worth: mustRate(t, 127, 100), Base: "USD", Day: today,
				}})
			},
		},
		"Settings.SetBase": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				prev, err := env.host.Settings.PreviewBase(t.Context(), settings.BaseDraft{Code: "EUR"})
				ok(t, err)
				return env.host.Settings.SetBase(t.Context(), settings.BaseDraft{Code: "EUR"}, prev.Stamp)
			},
		},
		"Settings.Renew": {
			prepare: func(t *testing.T, env *cmdEnv) {
				ok(t, env.app.Store().SetKV("cashflux:occurrences:paid", "{"))
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Settings.Renew(t.Context(), "cashflux:occurrences:paid")
			},
		},
		"Settings.NameAssumed": {
			prepare: func(t *testing.T, env *cmdEnv) {
				assumed := usd(80_00)
				bill := domain.Recurring{ID: "older", Label: "Older bill", Amount: assumed, Assumed: &assumed, AccountID: "a-chk", Cadence: domain.CadenceMonthly, NextDue: today.AddDate(0, 0, 9)}
				ok(t, env.app.Store().PutRecurring(bill))
				ok(t, env.app.AfterReversal())
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				all, err := env.host.Settings.Assumed(t.Context())
				ok(t, err)
				return env.host.Settings.NameAssumed(t.Context(), settings.Answer{Currency: "JPY", Then: "USD"}, all.Stamp)
			},
		},
		"Settings.SetWeekStart": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Settings.SetWeekStart(t.Context(), settings.WeekStart("monday"))
			},
		},
		"Settings.SetPayday": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Settings.SetPayday(t.Context(), today)
			},
		},
		"Settings.SetDateStyle": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Settings.SetDateStyle(t.Context(), settings.DateStyle("iso"))
			},
		},
		"Settings.SetLanguage": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Settings.SetLanguage(t.Context(), "es")
			},
		},
		"Settings.AddField": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Settings.AddField(t.Context(), settings.FieldDraft{
					ID: "cf-new", For: "transaction", Name: "Client", Kind: settings.FieldText,
				})
			},
		},
		"Settings.EditField": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				st := stampOf(t, env.host.Kernel, kernel.CustomFields, "cf-1")
				return env.host.Settings.EditField(t.Context(), settings.FieldEdit{
					FieldDraft: settings.FieldDraft{
						ID: "cf-1", For: "transaction", Name: "Project Code", Kind: settings.FieldText,
					},
					Stamp: st,
				})
			},
		},
		"Settings.RemoveField": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Settings.RemoveField(t.Context(), "cf-1")
			},
		},
		"Settings.SetLook": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Settings.SetLook(t.Context(), settings.Look{
					Scale: 110, Compact: true, Still: true,
				})
			},
		},
		"Settings.SetPageHidden": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Settings.SetPageHidden(t.Context(), "debt", true)
			},
		},
		"Settings.SwitchAlert": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Settings.SwitchAlert(t.Context(), settings.AlertBills, false)
			},
		},
		"Settings.SetAlert": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				a, err := env.host.Settings.Alerts(t.Context())
				ok(t, err)
				var st kernel.Stamp
				for _, rule := range a.Rules {
					if rule.Kind == settings.AlertLarge {
						st = rule.Stamp
						break
					}
				}
				limit := usd(750_00)
				return env.host.Settings.SetAlert(t.Context(), settings.AlertEdit{
					Kind: settings.AlertLarge, On: true, Limit: &limit, Stamp: st,
				})
			},
		},
		"Settings.SetQuiet": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Settings.SetQuiet(t.Context(), settings.Quiet{On: true, From: 22, Until: 7})
			},
		},
		"Settings.SetAge": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Settings.SetAge(t.Context(), string(domain.TypeChecking), 14)
			},
		},
		"Settings.SetAILimit": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				limit := usd(25_00)
				return env.host.Settings.SetAILimit(t.Context(), &limit)
			},
		},
		"Settings.SetAIText": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Settings.SetAIText(t.Context(), settings.AIText{
					Instructions: "Keep answers brief.",
					Facts:        []string{"We budget monthly."},
				})
			},
		},

		// === Setup (5) ===
		"Setup.SetCurrency": {
			prepare: func(t *testing.T, env *cmdEnv) {
				// Currency can only be changed via Setup before any amounts or exchange rates exist;
				// keep waiting errands, workflows, and non-monetary round-up prefs.
				ds, err := env.app.Store().Snapshot()
				ok(t, err)
				ds.Accounts, ds.Transactions, ds.Budgets, ds.Goals, ds.Recurring, ds.Holdings = nil, nil, nil, nil, nil, nil
				ds.RealizedSales, ds.BalanceSnapshots, ds.Earmarks, ds.Plans, ds.SharedExpenses = nil, nil, nil, nil, nil
				ds.Settlements, ds.SweepRules = nil, nil
				ds.Settings.FXRates, ds.Settings.FXUpdatedAt = nil, nil
				ds.KV = nil
				if ds.SettingsKV != nil {
					ds.SettingsKV["cashflux:prefs"] = `{"roundUpEnabled":true,"roundUpFromAccountId":"a-chk","roundUpToAccountId":"a-sav","roundUpLastPeriod":"2026-02"}`
				}
				ok(t, env.app.Store().Load(ds))
				ok(t, env.app.AfterReversal())
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Setup.SetCurrency(t.Context(), "EUR", setup.WeekStart("monday"))
			},
		},
		"Setup.Skip": {
			prepare: func(t *testing.T, env *cmdEnv) {
				// Skip applies to an incomplete setup step (e.g. Bills when no recurring items exist).
				ds, err := env.app.Store().Snapshot()
				ok(t, err)
				ds.Recurring = nil
				ok(t, env.app.Store().Load(ds))
				ok(t, env.app.AfterReversal())
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Setup.Skip(t.Context(), setup.Bills)
			},
		},
		"Setup.AddCategories": {
			prepare: func(t *testing.T, env *cmdEnv) {
				ds, err := env.app.Store().Snapshot()
				ok(t, err)
				ds.Categories, ds.Transactions, ds.Budgets, ds.Recurring, ds.Rules = nil, nil, nil, nil, nil
				ok(t, env.app.Store().Load(ds))
				ok(t, env.app.AfterReversal())
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				p, err := env.host.Setup.Page(t.Context(), setup.View{})
				ok(t, err)
				if len(p.Starters) == 0 {
					t.Fatal("expected starter categories")
				}
				return env.host.Setup.AddCategories(t.Context(), p.Starters[:1])
			},
		},
		"Setup.StartOwn": {
			prepare: func(t *testing.T, env *cmdEnv) {
				// Mark the rich household as sample so StartOwn clears it (keeping waiting errands/bills/etc. before StartOwn!).
				ok(t, env.app.Store().SetKV("cashflux:sampleActive", "1"))
				ok(t, env.app.AfterReversal())
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				p, err := env.host.Setup.Page(t.Context(), setup.View{})
				ok(t, err)
				return env.host.Setup.StartOwn(t.Context(), p.Own.Mark)
			},
		},
		"Setup.LoadSample": {
			prepare: func(t *testing.T, env *cmdEnv) {
				// LoadSample refuses unless the household is completely empty (no records, amounts, FX rates, or named members).
				ds, err := env.app.Store().Snapshot()
				ok(t, err)
				empty := store.Dataset{
					Settings: ds.Settings,
				}
				empty.Settings.FXRates = nil
				empty.Settings.FXUpdatedAt = nil
				ok(t, env.app.Store().Load(empty))
				ok(t, env.app.AfterReversal())
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Setup.LoadSample(t.Context())
			},
		},

		// === Studio (7) ===
		"Studio.AddTile": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Studio.AddTile(t.Context(), studio.Draft{
					ID: "custom:new", Title: "Cash Tile", Kind: studio.Figure, Width: studio.Half,
					Lines: []studio.Line{{Formula: "100 + 50", Shown: studio.Number}},
				})
			},
		},
		"Studio.EditTile": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				form, err := env.host.Studio.Form(t.Context(), studio.Seed{TileID: "custom:st1"})
				ok(t, err)
				return env.host.Studio.EditTile(t.Context(), studio.Edit{
					Draft: studio.Draft{
						ID: "custom:st1", Title: "Updated Tile", Kind: studio.Figure, Width: studio.Full,
						Lines: []studio.Line{{Formula: "2 + 3", Shown: studio.Number}},
					},
					Stamp: form.Stamp,
				})
			},
		},
		"Studio.RemoveTile": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Studio.RemoveTile(t.Context(), "custom:st1")
			},
		},
		"Studio.Press": {
			prepare: func(t *testing.T, env *cmdEnv) {
				_, err := env.host.Studio.AddTile(t.Context(), studio.Draft{
					ID: "custom:btn", Title: "Run Button", Kind: studio.Steps, Width: studio.Half,
					Steps: []studio.Step{{ID: "step-1", Kind: studio.Button, Press: studio.AddTask, Value: "Button task"}},
				})
				ok(t, err)
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Studio.Press(t.Context(), "custom:btn", "step-1", "press-1")
			},
		},
		"Studio.AddFigure": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Studio.AddFigure(t.Context(), studio.FigureDraft{
					Name: "my_fig", Title: "My Figure", Formula: "10 + 20", Shown: studio.Number,
				})
			},
		},
		"Studio.EditFigure": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				fig, err := env.host.Studio.Figure(t.Context(), "mol_1")
				ok(t, err)
				return env.host.Studio.EditFigure(t.Context(), studio.FigureEdit{
					FigureDraft: studio.FigureDraft{
						Name: "mol_1", Title: "Triple Cash", Formula: "300 + 300", Shown: studio.Number,
					},
					Stamp: fig.Stamp,
				})
			},
		},
		"Studio.RemoveFigure": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Studio.RemoveFigure(t.Context(), "mol_1")
			},
		},

		// === Tasks (15) ===
		"Tasks.Add": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Tasks.Add(t.Context(), tasks.Draft{
					ID: "tk-new", Fields: tasks.Fields{Title: "Pay water bill", Due: today.AddDate(0, 0, 3)},
				})
			},
		},
		"Tasks.AddChecklist": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				lists, err := env.host.Tasks.Checklists(t.Context())
				ok(t, err)
				if len(lists) == 0 {
					t.Fatal("expected ready-made checklists")
				}
				draft := tasks.ChecklistDraft{ID: "chk-1", Key: lists[0].Key, Title: "Month Close"}
				for _, step := range lists[0].Steps {
					draft.Steps = append(draft.Steps, "Do "+step.Key)
				}
				out, err := env.host.Tasks.AddChecklist(t.Context(), draft)
				return out.Receipt, err
			},
		},
		"Tasks.Edit": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				st := stampOf(t, env.host.Kernel, kernel.Tasks, "tk-1")
				return env.host.Tasks.Edit(t.Context(), tasks.Edit{
					ID: "tk-1", Stamp: st, Fields: tasks.Fields{Title: "Review all bills", Priority: tasks.High},
				})
			},
		},
		"Tasks.Complete": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				out, err := env.host.Tasks.Complete(t.Context(), "tk-1")
				return out.Receipt, err
			},
		},
		"Tasks.Reopen": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				out, err := env.host.Tasks.Reopen(t.Context(), "tk-2")
				return out.Receipt, err
			},
		},
		"Tasks.Remove": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				out, err := env.host.Tasks.Remove(t.Context(), "tk-1")
				return out.Receipt, err
			},
		},
		"Tasks.Prioritize": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				out, err := env.host.Tasks.Prioritize(t.Context(), tasks.High, "tk-1")
				return out.Receipt, err
			},
		},
		"Tasks.Assign": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				out, err := env.host.Tasks.Assign(t.Context(), "m2", "tk-1")
				return out.Receipt, err
			},
		},
		"Tasks.Reschedule": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				out, err := env.host.Tasks.Reschedule(t.Context(), tasks.NextWeek, "tk-1")
				return out.Receipt, err
			},
		},
		"Tasks.RescheduleTo": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				out, err := env.host.Tasks.RescheduleTo(t.Context(), today.AddDate(0, 0, 10), "tk-1")
				return out.Receipt, err
			},
		},
		"Tasks.Move": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Tasks.Move(t.Context(), "tk-3", "tk-1")
			},
		},
		"Tasks.Separate": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Tasks.Separate(t.Context(), "tk-step")
			},
		},
		"Tasks.AcceptSuggestion": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				sugs, err := env.host.Tasks.Suggestions(t.Context())
				ok(t, err)
				if len(sugs) == 0 {
					t.Fatal("expected at least one task suggestion")
				}
				return env.host.Tasks.AcceptSuggestion(t.Context(), sugs[0].Key, "tk-sug-1", "Follow up suggestion")
			},
		},
		"Tasks.DismissSuggestion": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				sugs, err := env.host.Tasks.Suggestions(t.Context())
				ok(t, err)
				if len(sugs) == 0 {
					t.Fatal("expected at least one task suggestion")
				}
				return env.host.Tasks.DismissSuggestion(t.Context(), sugs[0].Key)
			},
		},
		"Tasks.SaveView": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Tasks.SaveView(t.Context(), "Urgent", tasks.View{Priority: tasks.High})
			},
		},
		"Tasks.RemoveView": {
			prepare: func(t *testing.T, env *cmdEnv) {
				_, err := env.host.Tasks.SaveView(t.Context(), "TempView", tasks.View{Priority: tasks.High})
				ok(t, err)
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Tasks.RemoveView(t.Context(), "TempView")
			},
		},

		// === Transactions (26) ===
		"Transactions.Add": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				amt := usd(18_50)
				return env.host.Transactions.Add(t.Context(), transactions.Draft{
					ID: "t-new", Amount: &amt, Payee: "TriggerMe Diner",
					CategoryID: "cat-food", AccountID: "a-chk", Day: today,
				})
			},
		},
		"Transactions.AddLine": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Transactions.AddLine(t.Context(), "t-line", "12.50 Coffee at Cafe", false)
			},
		},
		"Transactions.Edit": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				st := stampOf(t, env.host.Kernel, kernel.Transactions, "t-coffee")
				amt := usd(4_50)
				return env.host.Transactions.Edit(t.Context(), transactions.Edit{
					Draft: transactions.Draft{
						ID: "t-coffee", Amount: &amt, Payee: "Cafe Deluxe",
						CategoryID: "cat-food", AccountID: "a-chk", Day: today.AddDate(0, 0, -2),
					},
					Stamp: st,
				})
			},
		},
		"Transactions.Remove": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				st := stampOf(t, env.host.Kernel, kernel.Transactions, "t-coffee")
				return env.host.Transactions.Remove(t.Context(), []transactions.Ref{{ID: "t-coffee", Stamp: st}})
			},
		},
		"Transactions.Categorize": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				st := stampOf(t, env.host.Kernel, kernel.Transactions, "t-unfiled")
				return env.host.Transactions.Categorize(t.Context(), transactions.Categorized{
					Transactions: []transactions.Ref{{ID: "t-unfiled", Stamp: st}},
					CategoryID:   "cat-food",
				})
			},
		},
		"Transactions.CategorizeAll": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				st := stampOf(t, env.host.Kernel, kernel.Transactions, "t-unfiled")
				return env.host.Transactions.CategorizeAll(t.Context(), []transactions.Categorized{{
					Transactions: []transactions.Ref{{ID: "t-unfiled", Stamp: st}},
					CategoryID:   "cat-food",
				}})
			},
		},
		"Transactions.Accept": {
			prepare: func(t *testing.T, env *cmdEnv) {
				// Seed a transaction filed by the app (unreviewed) so Accept marks it reviewed.
				_, err := env.host.Rules.Add(t.Context(), rules.Draft{ID: "rl-acc-tmp", Text: "Corner Shop", Category: "cat-food"})
				ok(t, err)
				_, err = env.host.Rules.FilePast(t.Context(), rules.Past{Since: rules.Always, How: rules.Fill})
				ok(t, err)
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				st := stampOf(t, env.host.Kernel, kernel.Transactions, "t-unfiled")
				return env.host.Transactions.Accept(t.Context(), []transactions.Ref{{ID: "t-unfiled", Stamp: st}})
			},
		},
		"Transactions.Unfile": {
			prepare: func(t *testing.T, env *cmdEnv) {
				ok(t, env.app.Store().PutTransaction(domain.Transaction{
					ID: "t-app-filed", AccountID: "a-chk", Date: today.AddDate(0, 0, -2),
					Amount: usd(-19_00), CategoryID: "cat-food", Payee: "AutoCafe", Desc: "AutoCafe",
					Source: domain.TxnSourceImported, Filing: domain.FiledByApp, Reviewed: false,
				}))
				ok(t, env.app.AfterReversal())
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				st := stampOf(t, env.host.Kernel, kernel.Transactions, "t-app-filed")
				return env.host.Transactions.Unfile(t.Context(), []transactions.Ref{{ID: "t-app-filed", Stamp: st}})
			},
		},
		"Transactions.FileOld": {
			prepare: func(t *testing.T, env *cmdEnv) {
				// Add a rule matching OldShop so FileOld actually files t-old-unfiled (not a no-op).
				_, err := env.host.Rules.Add(t.Context(), rules.Draft{ID: "rl-old", Text: "OldShop", Category: "cat-food"})
				ok(t, err)
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				out, err := env.host.Transactions.FileOld(t.Context())
				return out.Receipt, err
			},
			keepAppKV: func(id string) bool { return id == "transactions:old-filed" },
		},
		"Transactions.Snooze": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				st := stampOf(t, env.host.Kernel, kernel.Transactions, "t-unfiled")
				return env.host.Transactions.Snooze(t.Context(), []transactions.Ref{{ID: "t-unfiled", Stamp: st}})
			},
		},
		"Transactions.Split": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				st := stampOf(t, env.host.Kernel, kernel.Transactions, "t-groc")
				a1, a2 := usd(50_00), usd(35_00)
				return env.host.Transactions.Split(t.Context(), transactions.Split{
					Ref: transactions.Ref{ID: "t-groc", Stamp: st},
					Lines: []transactions.SplitLine{
						{ID: "s1", CategoryID: "cat-food", Amount: &a1},
						{ID: "s2", CategoryID: "cat-fun", Amount: &a2},
					},
				})
			},
		},
		"Transactions.MakeTransfer": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				st1 := stampOf(t, env.host.Kernel, kernel.Transactions, "t-pair-out")
				st2 := stampOf(t, env.host.Kernel, kernel.Transactions, "t-pair-in")
				other := transactions.Ref{ID: "t-pair-in", Stamp: st2}
				return env.host.Transactions.MakeTransfer(t.Context(), transactions.Pairing{
					Transaction: transactions.Ref{ID: "t-pair-out", Stamp: st1},
					Other:       &other,
				})
			},
		},
		"Transactions.MakeTransfers": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				st1 := stampOf(t, env.host.Kernel, kernel.Transactions, "t-pair-out")
				st2 := stampOf(t, env.host.Kernel, kernel.Transactions, "t-pair-in")
				other := transactions.Ref{ID: "t-pair-in", Stamp: st2}
				return env.host.Transactions.MakeTransfers(t.Context(), []transactions.Pairing{{
					Transaction: transactions.Ref{ID: "t-pair-out", Stamp: st1},
					Other:       &other,
				}})
			},
		},
		"Transactions.EndTransfer": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				var xfID string
				for _, tx := range env.app.Transactions() {
					if tx.IsTransfer() {
						xfID = tx.ID
						break
					}
				}
				if xfID == "" {
					t.Fatal("expected seeded transfer transaction")
				}
				st := stampOf(t, env.host.Kernel, kernel.Transactions, xfID)
				return env.host.Transactions.EndTransfer(t.Context(), transactions.Ref{ID: xfID, Stamp: st})
			},
		},
		"Transactions.Link": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				st := stampOf(t, env.host.Kernel, kernel.Transactions, "t-refund")
				return env.host.Transactions.Link(t.Context(), transactions.Link{
					Transaction: transactions.Ref{ID: "t-refund", Stamp: st},
					Kind:        transactions.LinkRefund,
					RecordID:    "t-groc",
				})
			},
		},
		"Transactions.Unlink": {
			prepare: func(t *testing.T, env *cmdEnv) {
				st := stampOf(t, env.host.Kernel, kernel.Transactions, "t-refund")
				_, err := env.host.Transactions.Link(t.Context(), transactions.Link{
					Transaction: transactions.Ref{ID: "t-refund", Stamp: st},
					Kind:        transactions.LinkRefund,
					RecordID:    "t-groc",
				})
				ok(t, err)
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				st := stampOf(t, env.host.Kernel, kernel.Transactions, "t-refund")
				return env.host.Transactions.Unlink(t.Context(), transactions.Link{
					Transaction: transactions.Ref{ID: "t-refund", Stamp: st},
					Kind:        transactions.LinkRefund,
					RecordID:    "t-groc",
				})
			},
		},
		"Transactions.Group": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				st1 := stampOf(t, env.host.Kernel, kernel.Transactions, "t-coffee")
				st2 := stampOf(t, env.host.Kernel, kernel.Transactions, "t-groc")
				return env.host.Transactions.Group(t.Context(), "tgrp-1", []transactions.Ref{
					{ID: "t-coffee", Stamp: st1}, {ID: "t-groc", Stamp: st2},
				})
			},
		},
		"Transactions.Change": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				st := stampOf(t, env.host.Kernel, kernel.Transactions, "t-coffee")
				cat := "cat-fun"
				return env.host.Transactions.Change(t.Context(), transactions.Change{
					Transactions: []transactions.Ref{{ID: "t-coffee", Stamp: st}},
					CategoryID:   &cat,
				})
			},
		},
		"Transactions.SetLeftOut": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				st := stampOf(t, env.host.Kernel, kernel.Transactions, "t-coffee")
				return env.host.Transactions.SetLeftOut(t.Context(), transactions.Ref{ID: "t-coffee", Stamp: st}, true)
			},
		},
		"Transactions.SetMoneyBack": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				st := stampOf(t, env.host.Kernel, kernel.Transactions, "t-refund")
				return env.host.Transactions.SetMoneyBack(t.Context(), transactions.Ref{ID: "t-refund", Stamp: st}, true)
			},
		},
		"Transactions.SetAdjustment": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				st := stampOf(t, env.host.Kernel, kernel.Transactions, "t-coffee")
				return env.host.Transactions.SetAdjustment(t.Context(), transactions.Ref{ID: "t-coffee", Stamp: st}, true)
			},
		},
		"Transactions.AttachReceipt": {
			prepare: func(t *testing.T, env *cmdEnv) {
				_, err := env.host.Artifacts.Add(t.Context(), artifacts.Draft{
					FileID: "rcpt-new", Upload: artifacts.Upload{Name: "cafe.png", MIME: "image/png", Data: minimalValidPNG},
				})
				ok(t, err)
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Transactions.AttachReceipt(t.Context(), "t-coffee", transactions.Receipt{
					FileID: "rcpt-new", Name: "cafe.png", MIME: "image/png",
				})
			},
		},
		"Transactions.TakeOffReceipt": {
			prepare: func(t *testing.T, env *cmdEnv) {
				_, err := env.host.Artifacts.Add(t.Context(), artifacts.Draft{
					FileID: "rcpt-rm", Upload: artifacts.Upload{Name: "cafe.png", MIME: "image/png", Data: minimalValidPNG},
				})
				ok(t, err)
				_, err = env.host.Transactions.AttachReceipt(t.Context(), "t-coffee", transactions.Receipt{
					FileID: "rcpt-rm", Name: "cafe.png", MIME: "image/png",
				})
				ok(t, err)
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Transactions.TakeOffReceipt(t.Context(), "t-coffee", "rcpt-rm")
			},
		},
		"Transactions.SaveTemplate": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Transactions.SaveTemplate(t.Context(), "tpl-new", "t-coffee")
			},
		},
		"Transactions.RemoveTemplate": {
			prepare: func(t *testing.T, env *cmdEnv) {
				_, err := env.host.Transactions.SaveTemplate(t.Context(), "tpl-rm", "t-coffee")
				ok(t, err)
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Transactions.RemoveTemplate(t.Context(), "tpl-rm")
			},
		},
		"Transactions.SaveView": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Transactions.SaveView(t.Context(), "sv-new", "Coffee View", transactions.View{Search: "Cafe"})
			},
		},
		"Transactions.ForgetView": {
			prepare: func(t *testing.T, env *cmdEnv) {
				_, err := env.host.Transactions.SaveView(t.Context(), "sv-rm", "Temp View", transactions.View{Search: "Cafe"})
				ok(t, err)
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Transactions.ForgetView(t.Context(), "sv-rm")
			},
		},
		"Transactions.RemoveLimit": {
			prepare: func(t *testing.T, env *cmdEnv) {
				ok(t, env.app.Store().SetSettingKV("cashflux:saved-txn-views", `{"sv-lim":"{\"id\":\"sv-lim\",\"name\":\"Limited\",\"threshold\":10000}"}`))
				ok(t, env.app.AfterReversal())
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Transactions.RemoveLimit(t.Context(), "sv-lim")
			},
		},

		// === Workflows (6) ===
		"Workflows.Add": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Workflows.Add(t.Context(), workflows.Draft{
					ID: "wf-new", Name: "Manual Reminder", On: true,
					Start:   workflows.Start{Kind: workflows.StartManual},
					Actions: []workflows.Action{{Kind: workflows.ActionCreateTask, Title: "Check balances"}},
				})
			},
		},
		"Workflows.Edit": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				st := stampOf(t, env.host.Kernel, kernel.Workflows, "wf-sched")
				return env.host.Workflows.Edit(t.Context(), workflows.Edit{
					Draft: workflows.Draft{
						ID: "wf-sched", Name: "Weekly Review Edited", On: true,
						Start:   workflows.Start{Kind: workflows.StartScheduled, Every: workflows.Weekly, FirstDay: today},
						Actions: []workflows.Action{{Kind: workflows.ActionCreateTask, Title: "Weekly check edited"}},
					},
					Stamp: st,
				})
			},
		},
		"Workflows.SetOn": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Workflows.SetOn(t.Context(), "wf-sched", false)
			},
		},
		"Workflows.Remove": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Workflows.Remove(t.Context(), "wf-bill")
			},
		},
		"Workflows.Run": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				out, err := env.host.Workflows.Run(t.Context(), "wf-sched", "press-1")
				return out.Receipt, err
			},
		},
		"Workflows.RunDue": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				out, err := env.host.Workflows.RunDue(t.Context())
				return out.Receipt, err
			},
			keepAppKV: func(id string) bool { return id == "workflow-bills" || strings.HasPrefix(id, "workflow-handled:") },
		},
	}
}
