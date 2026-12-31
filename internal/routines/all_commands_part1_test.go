// SPDX-License-Identifier: MIT

package routines_test

import (
	"encoding/json"
	"testing"

	"github.com/monstercameron/CashFlux/internal/accountedit"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/allocation"
	"github.com/monstercameron/CashFlux/internal/kernel/artifacts"
	"github.com/monstercameron/CashFlux/internal/kernel/assistant"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/money"
)

func commandCasesPart1() map[string]cmdCase {
	today := cmdTestToday
	return map[string]cmdCase{
		// === Accounts (34) ===
		"Accounts.SetFolded": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Accounts.SetFolded(t.Context(), "own:cash", true)
			},
		},
		"Accounts.SetGrouping": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Accounts.SetGrouping(t.Context(), accounts.ByBank)
			},
		},
		"Accounts.Add": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Accounts.Add(t.Context(), accounts.Draft{
					ID: "a-new",
					Details: accountedit.Details{
						Name: "New Vault", Type: domain.TypeSavings, Currency: "USD",
						OwnerID: domain.GroupOwnerID, Opening: usd(250_00),
					},
				})
			},
		},
		"Accounts.Edit": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				form, err := env.host.Accounts.Form(t.Context(), "a-sav")
				ok(t, err)
				edit := accounts.Edit{Draft: form.Draft, Stamp: form.Stamp}
				edit.Name = "Renamed Savings"
				return env.host.Accounts.Edit(t.Context(), edit)
			},
		},
		"Accounts.SetBalance": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Accounts.SetBalance(t.Context(), "a-sav", accounts.BalanceUpdate{
					EntryID: "adj-bal-1", Target: usd(2100_00), Day: today, Description: "Balance check",
				})
			},
		},
		"Accounts.SetArchived": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Accounts.SetArchived(t.Context(), "a-sav", true)
			},
		},
		"Accounts.MoveToBills": {
			prepare: func(t *testing.T, env *cmdEnv) {
				ok(t, env.app.Store().PutAccount(domain.Account{
					ID: "a-util", Name: "City Power", Type: domain.TypeUtilities, Class: domain.ClassLiability,
					LiabilitySign: domain.LiabilityNegativeOwed, OwnerID: domain.GroupOwnerID,
					Currency: "USD", OpeningBalance: usd(0),
				}))
				ok(t, env.app.AfterReversal())
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				form, err := env.host.Accounts.BillMoveForm(t.Context(), "a-util")
				ok(t, err)
				move := form.Draft
				move.RecurringID = "rec-moved-util"
				move.Amount = usd(95_00)
				move.NextDue = today.AddDate(0, 0, 10)
				move.PaidFromID = "a-chk"
				res, err := env.host.Accounts.MoveToBills(t.Context(), move)
				return res.Receipt, err
			},
		},
		"Accounts.Remove": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Accounts.Remove(t.Context(), "a-empty")
			},
		},
		"Accounts.ConfirmBalances": {
			prepare: func(t *testing.T, env *cmdEnv) {
				acct, found, err := env.app.Store().GetAccount("a-chk")
				ok(t, err)
				if !found {
					t.Fatal("a-chk not found")
				}
				acct.BalanceAsOf = today.AddDate(0, 0, -5)
				ok(t, env.app.Store().PutAccount(acct))
				ok(t, env.app.AfterReversal())
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Accounts.ConfirmBalances(t.Context(), "a-chk")
			},
		},
		"Accounts.SeparateCurrencies": {
			prepare: func(t *testing.T, env *cmdEnv) { // as two devices left it that used the account in two currencies
				ok(t, env.app.Store().PutTransaction(domain.Transaction{ID: "t-euro", AccountID: "a-chk", Date: today, Desc: "Bread", Amount: money.New(-5_00, "EUR")}))
				ok(t, env.app.AfterReversal())
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Accounts.SeparateCurrencies(t.Context(), "a-chk")
			},
		},
		"Accounts.SetHouseholdDefault": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Accounts.SetHouseholdDefault(t.Context(), "a-chk")
			},
		},
		"Accounts.SetMemberDefault": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Accounts.SetMemberDefault(t.Context(), "a-chk")
			},
		},
		"Accounts.SetCleared": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Accounts.SetCleared(t.Context(), "a-chk", true, "t-coffee")
			},
		},
		"Accounts.AdjustToStatement": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				target := usd(5100_00)
				stmt := accounts.Statement{Balance: &target, Day: today}
				rec, err := env.host.Accounts.Reconciliation(t.Context(), "a-chk", &stmt)
				ok(t, err)
				return env.host.Accounts.AdjustToStatement(t.Context(), "a-chk", accounts.Adjustment{
					EntryID: "rec-adj-1", Statement: stmt, Difference: rec.Difference, Description: "Statement adj",
				})
			},
		},
		"Accounts.FinishReconciliation": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				target := usd(5000_00)
				stmt := accounts.Statement{Balance: &target, Day: today}
				rec, err := env.host.Accounts.Reconciliation(t.Context(), "a-chk", &stmt)
				ok(t, err)
				diff := rec.Difference
				out, err := env.host.Accounts.FinishReconciliation(t.Context(), "a-chk", accounts.Finish{
					Statement: stmt, Accepted: &diff,
				})
				return out.Receipt, err
			},
		},
		"Accounts.KeepStatement": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				target := usd(5000_00)
				return env.host.Accounts.KeepStatement(t.Context(), "a-chk", accounts.Statement{Balance: &target, Day: today})
			},
		},
		"Accounts.CancelReconciliation": {
			prepare: func(t *testing.T, env *cmdEnv) {
				target := usd(5000_00)
				_, err := env.host.Accounts.KeepStatement(t.Context(), "a-chk", accounts.Statement{Balance: &target, Day: today})
				ok(t, err)
				_, err = env.host.Accounts.SetCleared(t.Context(), "a-chk", true, "t-coffee")
				ok(t, err)
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Accounts.CancelReconciliation(t.Context(), "a-chk", []string{"t-coffee"}, nil)
			},
		},
		"Accounts.ReopenReconciliation": {
			prepare: func(t *testing.T, env *cmdEnv) {
				target := usd(5000_00)
				stmt := accounts.Statement{Balance: &target, Day: today}
				rec, err := env.host.Accounts.Reconciliation(t.Context(), "a-chk", &stmt)
				ok(t, err)
				diff := rec.Difference
				_, err = env.host.Accounts.FinishReconciliation(t.Context(), "a-chk", accounts.Finish{Statement: stmt, Accepted: &diff})
				ok(t, err)
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Accounts.ReopenReconciliation(t.Context(), "a-chk", today)
			},
		},
		"Accounts.Transfer": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				out, err := env.host.Accounts.Transfer(t.Context(), accounts.Transfer{
					ID: "xf-new-1", FromAccountID: "a-chk", ToAccountID: "a-sav",
					Amount: usd(75_00), Day: today, Description: "Move cash",
				})
				return out.Receipt, err
			},
		},
		"Accounts.AddSweepRule": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Accounts.AddSweepRule(t.Context(), accounts.SweepDraft{
					ID: "sw-new", FromAccountID: "a-chk", ToAccountID: "a-sav", Keep: usd(1000_00),
				})
			},
		},
		"Accounts.RemoveSweepRule": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Accounts.RemoveSweepRule(t.Context(), "sw-1")
			},
		},
		"Accounts.ApproveSweep": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				sweeps, err := env.host.Accounts.Sweeps(t.Context())
				ok(t, err)
				if len(sweeps.Suggestions) == 0 {
					t.Fatal("expected at least one sweep suggestion")
				}
				out, err := env.host.Accounts.ApproveSweep(t.Context(), sweeps.Suggestions[0], "Sweep transfer")
				return out.Receipt, err
			},
		},
		"Accounts.DismissSweep": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				sweeps, err := env.host.Accounts.Sweeps(t.Context())
				ok(t, err)
				if len(sweeps.Suggestions) == 0 {
					t.Fatal("expected at least one sweep suggestion")
				}
				return env.host.Accounts.DismissSweep(t.Context(), sweeps.Suggestions[0])
			},
		},
		"Accounts.RunMonthlySweep": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				out, err := env.host.Accounts.RunMonthlySweep(t.Context(), "Surplus sweep")
				return out.Receipt, err
			},
		},
		"Accounts.RunMonthlyRoundUp": {
			prepare: func(t *testing.T, env *cmdEnv) {
				ok(t, env.app.Store().PutTransaction(domain.Transaction{
					ID: "t-feb-coffee", AccountID: "a-chk", Date: today.AddDate(0, -1, 0),
					Amount: usd(-3_25), CategoryID: "cat-food", Payee: "Cafe", Desc: "Feb coffee", Source: domain.TxnSourceManual,
				}))
				ok(t, env.app.Store().SetSettingKV("cashflux:prefs", `{"roundUpEnabled":true,"roundUpFromAccountId":"a-chk","roundUpToAccountId":"a-sav","roundUpLastPeriod":"2026-01","sweepEnabled":true,"sweepFromAccountId":"a-chk","sweepToAccountId":"a-sav","sweepBufferMinor":50000,"sweepLastPeriod":"2026-02"}`))
				ok(t, env.app.AfterReversal())
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				out, err := env.host.Accounts.RunMonthlyRoundUp(t.Context(), "Round-up savings")
				return out.Receipt, err
			},
		},
		"Accounts.AttachDocument": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				ok(t, env.files.Put(t.Context(), kernel.FileContents{ID: "doc-new-1", MIME: "application/pdf", Data: []byte("%PDF-1.4\npdfdata")}))
				return env.host.Accounts.AttachDocument(t.Context(), accounts.DocumentDraft{
					AccountID: "a-sav", FileID: "doc-new-1", Name: "terms.pdf", MIME: "application/pdf",
					Data: []byte("%PDF-1.4\npdfdata"), Kept: true, Label: "Terms", Renews: today.AddDate(0, 1, 0),
				}, accounts.RenewalTask{Title: func(d string) string { return "Renew " + d }, Notes: "Check"})
			},
		},
		"Accounts.RemoveDocument": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Accounts.RemoveDocument(t.Context(), "a-chk", "art-1", accounts.RenewalTask{
					Title: func(d string) string { return "Renew " + d }, Notes: "Check",
				})
			},
		},
		"Accounts.RemindOfRenewals": {
			prepare: func(t *testing.T, env *cmdEnv) {
				acct, found, err := env.app.Store().GetAccount("a-sav")
				ok(t, err)
				if !found {
					t.Fatal("a-sav not found")
				}
				acct.DocRefs = append(acct.DocRefs, domain.AccountDocRef{
					ArtifactID: "art-2", Label: "Bank ID", ExpiresAt: today.AddDate(0, 0, 10),
				})
				ok(t, env.app.Store().PutAccount(acct))
				ok(t, env.app.AfterReversal())
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Accounts.RemindOfRenewals(t.Context(), accounts.RenewalTask{
					Title: func(d string) string { return "Renew " + d }, Notes: "Check",
				})
			},
		},
		"Accounts.DiscardStatement": {
			prepare: func(t *testing.T, env *cmdEnv) {
				b := usd(1_000_00)
				_, err := env.host.Accounts.KeepStatement(t.Context(), "a-chk", accounts.Statement{Balance: &b, Day: today})
				ok(t, err)
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Accounts.DiscardStatement(t.Context(), "a-chk")
			},
		},
		"Accounts.RemoveValuation": {
			prepare: func(t *testing.T, env *cmdEnv) {
				ok(t, env.app.Store().PutAccount(domain.Account{
					ID: "a-home", Name: "Residence", Class: domain.ClassAsset, Type: domain.TypeProperty,
					Currency: "USD", OpeningBalance: usd(200_000_00), BalanceAsOf: today.AddDate(0, -1, 0),
					OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
				}))
				ok(t, env.app.AfterReversal())
				_, err := env.host.Accounts.SetBalance(t.Context(), "a-home", accounts.BalanceUpdate{
					EntryID: "val-1", Target: usd(210_000_00), Day: today.AddDate(0, 0, -2), Description: "Appraisal",
				})
				ok(t, err)
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				det, err := env.host.Accounts.Details(t.Context(), "a-home", 0)
				ok(t, err)
				return env.host.Accounts.RemoveValuation(t.Context(), "a-home", today.AddDate(0, 0, -2), det.Valuations[0].Stamp)
			},
		},
		"Accounts.RepairDebt": {
			prepare: func(t *testing.T, env *cmdEnv) {
				ok(t, env.app.Store().PutAccount(domain.Account{
					ID: "a-old-debt", Name: "Old Card", Class: domain.ClassLiability, Type: domain.TypeCreditCard,
					LiabilitySign: domain.LiabilityPositiveOwed, Currency: "USD",
					OpeningBalance: usd(500_00), BalanceAsOf: today.AddDate(0, 0, -5),
					OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
				}))
				ok(t, env.app.AfterReversal())
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				repairs, err := env.host.Accounts.DebtRepairs(t.Context(), accounts.DebtQuery{})
				ok(t, err)
				for _, row := range repairs.Rows {
					if row.AccountID == "a-old-debt" {
						return env.host.Accounts.RepairDebt(t.Context(), "a-old-debt", accounts.DebtRepair{
							Copy: "backup-before-repair", Reading: accounts.DebtAsTyped, Expected: row.Full.Typed,
						})
					}
				}
				t.Fatalf("expected a-old-debt in DebtRepairs, got %+v", repairs.Rows)
				return kernel.Receipt{}, nil
			},
		},
		"Accounts.AddGroup": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Accounts.AddGroup(t.Context(), accounts.GroupDraft{
					ID: "grp-new", Name: "Savings Group", AccountIDs: []string{"a-sav"},
				})
			},
		},
		"Accounts.EditGroup": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				form, err := env.host.Accounts.GroupForm(t.Context(), "grp-1")
				ok(t, err)
				return env.host.Accounts.EditGroup(t.Context(), accounts.GroupEdit{
					GroupDraft: accounts.GroupDraft{ID: "grp-1", Name: "Daily Accounts", AccountIDs: form.AccountIDs},
					Stamp:      form.Stamp,
				})
			},
		},
		"Accounts.RemoveGroup": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Accounts.RemoveGroup(t.Context(), "grp-1")
			},
		},
		"Accounts.AddInstitution": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Accounts.AddInstitution(t.Context(), accounts.InstitutionDraft{
					ID: "inst-new", Name: "Second Bank", Color: "#336699",
				})
			},
		},
		"Accounts.EditInstitution": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				st := stampOf(t, env.host.Kernel, kernel.Institutions, "inst-1")
				return env.host.Accounts.EditInstitution(t.Context(), accounts.InstitutionEdit{
					InstitutionDraft: accounts.InstitutionDraft{ID: "inst-1", Name: "First Bank Updated"},
					Stamp:            st,
				})
			},
		},
		"Accounts.RemoveInstitution": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Accounts.RemoveInstitution(t.Context(), "inst-1")
			},
		},

		// === Activity (1) ===
		"Activity.Undo": {
			prepare: func(t *testing.T, env *cmdEnv) {
				rec, err := env.host.Accounts.SetHouseholdDefault(t.Context(), "a-chk")
				ok(t, err)
				env.extra["changeID"] = rec.EntryID
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				id := env.extra["changeID"].(string)
				plan, err := env.host.Activity.Plan(t.Context(), id)
				ok(t, err)
				return env.host.Activity.Undo(t.Context(), id, plan.Stamp)
			},
		},

		// === Allocation (7) ===
		"Allocation.Share": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				amt := usd(100_00)
				ask := allocation.Ask{Amount: &amt, FromAccountID: "a-chk"}
				plan, err := env.host.Allocation.Plan(t.Context(), ask)
				ok(t, err)
				return env.host.Allocation.Share(t.Context(), allocation.Share{ID: "share-new", Ask: ask, Stamp: plan.Stamp})
			},
		},
		"Allocation.Transferred": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				st := stampOf(t, env.host.Kernel, kernel.Earmarks, "em-1")
				return env.host.Allocation.Transferred(t.Context(), "em-1", st)
			},
		},
		"Allocation.Forget": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				st := stampOf(t, env.host.Kernel, kernel.Earmarks, "em-1")
				return env.host.Allocation.Forget(t.Context(), "em-1", st)
			},
		},
		"Allocation.LeaveOut": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				plan, err := env.host.Allocation.Plan(t.Context(), allocation.Ask{})
				ok(t, err)
				if len(plan.Places) == 0 {
					t.Fatal("expected at least one allocation place")
				}
				return env.host.Allocation.LeaveOut(t.Context(), plan.Places[0].ID, true)
			},
		},
		"Allocation.SetRules": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				rf, err := env.host.Allocation.Rules(t.Context())
				ok(t, err)
				r := rf.Rules
				r.MixID = allocation.MixSafety
				return env.host.Allocation.SetRules(t.Context(), r)
			},
		},
		"Allocation.AddMix": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Allocation.AddMix(t.Context(), allocation.Mix{
					ID: "mix-new", Name: "Custom Mix",
					Weights: allocation.Weights{Interest: 20, Safe: 20, Access: 20, Debt: 20, Goal: 20},
				})
			},
		},
		"Allocation.RemoveMix": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				st := stampOf(t, env.host.Kernel, kernel.AllocProfiles, "ap-1")
				return env.host.Allocation.RemoveMix(t.Context(), "ap-1", st)
			},
		},

		// === Artifacts (8) ===
		"Artifacts.Add": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Artifacts.Add(t.Context(), artifacts.Draft{
					FileID: "art-new-1",
					Upload: artifacts.Upload{Name: "bill.pdf", MIME: "application/pdf", Data: []byte("%PDF-1.4\nbill-bytes")},
				})
			},
		},
		"Artifacts.Restore": {
			prepare: func(t *testing.T, env *cmdEnv) {
				ok(t, env.app.Store().PutArtifact(domain.Artifact{
					ID: "art-broken", Name: "missing.png", Kind: "image", MIME: "image/png",
					Size: len(minimalValidPNG), CreatedAt: cmdTestNow,
				}))
				ok(t, env.app.AfterReversal())
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Artifacts.Restore(t.Context(), "art-broken", artifacts.Upload{
					Name: "missing.png", MIME: "image/png", Data: minimalValidPNG,
				})
			},
			expectFinal: true,
		},
		"Artifacts.Rename": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				st := stampOf(t, env.host.Kernel, kernel.Artifacts, "art-2")
				return env.host.Artifacts.Rename(t.Context(), "art-2", "coffee-receipt.png", st)
			},
		},
		"Artifacts.Attach": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Artifacts.Attach(t.Context(), "art-2", artifacts.Target{
					Kind: artifacts.ForTransaction, RecordID: "t-coffee",
				})
			},
		},
		"Artifacts.AttachAll": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Artifacts.AttachAll(t.Context(), []string{"art-2"}, artifacts.Target{
					Kind: artifacts.ForTransaction, RecordID: "t-coffee",
				})
			},
		},
		"Artifacts.Detach": {
			prepare: func(t *testing.T, env *cmdEnv) {
				_, err := env.host.Artifacts.Attach(t.Context(), "art-2", artifacts.Target{
					Kind: artifacts.ForTransaction, RecordID: "t-coffee",
				})
				ok(t, err)
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Artifacts.Detach(t.Context(), "art-2", artifacts.Target{
					Kind: artifacts.ForTransaction, RecordID: "t-coffee",
				})
			},
		},
		"Artifacts.Remove": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Artifacts.Remove(t.Context(), []string{"art-2"})
			},
		},
		"Artifacts.RemoveUsed": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Artifacts.RemoveUsed(t.Context(), "art-1", []artifacts.Target{
					{Kind: artifacts.ForAccount, RecordID: "a-chk"},
				})
			},
		},

		// === Assistant (11) ===
		"Assistant.Ask": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				out, err := env.host.Assistant.Ask(t.Context(), assistant.Question{
					ID: "q-1", AnswerID: "ans-1", ConversationID: "conv-new", Text: "What is my net worth?",
				})
				return out.Receipt, err
			},
		},
		"Assistant.Allow": {
			prepare: func(t *testing.T, env *cmdEnv) {
				ok(t, env.app.Store().PutConversation(domain.Conversation{
					ID: "conv-allow", Title: "Talk",
					Messages: []domain.ChatMessage{{ID: "msg-1", Role: "user", Text: "Help"}},
				}))
				ok(t, env.app.AfterReversal())
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Assistant.Allow(t.Context(), "conv-allow", assistant.Totals)
			},
		},
		"Assistant.Approve": {
			prepare: func(t *testing.T, env *cmdEnv) {
				raw, err := json.Marshal(domain.AIProposal{
					ID: "prop-1", ConversationID: "conv-prop",
					Changes: []domain.AIChange{{
						ID: "ch-1", Says: domain.AssistantFact{Kind: string(assistant.ChangeCategory)},
						TransactionIDs: []string{"t-unfiled"}, CategoryID: "cat-food",
					}},
				})
				ok(t, err)
				ok(t, env.app.Store().PutConversation(domain.Conversation{ID: "conv-prop", Title: "Proposals"}))
				ok(t, env.app.Store().SetKV("cashflux:proposal:prop-1", string(raw)))
				ok(t, env.app.AfterReversal())
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				prop, err := env.host.Assistant.Proposal(t.Context(), "prop-1")
				ok(t, err)
				return env.host.Assistant.Approve(t.Context(), assistant.Approval{
					ProposalID: "prop-1", ChangeIDs: []string{"ch-1"}, Stamp: prop.Stamp,
				})
			},
		},
		"Assistant.Decline": {
			prepare: func(t *testing.T, env *cmdEnv) {
				raw, err := json.Marshal(domain.AIProposal{
					ID: "prop-2", ConversationID: "conv-decl",
					Changes: []domain.AIChange{{
						ID: "ch-2", Says: domain.AssistantFact{Kind: string(assistant.ChangeCategory)},
						TransactionIDs: []string{"t-unfiled"}, CategoryID: "cat-food",
					}},
				})
				ok(t, err)
				ok(t, env.app.Store().PutConversation(domain.Conversation{ID: "conv-decl", Title: "Proposals"}))
				ok(t, env.app.Store().SetKV("cashflux:proposal:prop-2", string(raw)))
				ok(t, env.app.AfterReversal())
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Assistant.Decline(t.Context(), "prop-2")
			},
		},
		"Assistant.Rename": {
			prepare: func(t *testing.T, env *cmdEnv) {
				ok(t, env.app.Store().PutConversation(domain.Conversation{ID: "conv-1", Title: "Old Title"}))
				ok(t, env.app.AfterReversal())
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				conv, err := env.host.Assistant.Conversation(t.Context(), "conv-1")
				ok(t, err)
				return env.host.Assistant.Rename(t.Context(), assistant.Title{
					ConversationID: "conv-1", Title: "New Title", Stamp: conv.Stamp,
				})
			},
		},
		"Assistant.Remove": {
			prepare: func(t *testing.T, env *cmdEnv) {
				ok(t, env.app.Store().PutConversation(domain.Conversation{ID: "conv-rm", Title: "Remove me"}))
				ok(t, env.app.AfterReversal())
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Assistant.Remove(t.Context(), "conv-rm")
			},
		},
		"Assistant.Dismiss": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				page, err := env.host.Assistant.Page(t.Context(), assistant.View{})
				ok(t, err)
				if page.First == nil {
					t.Fatal("expected at least one assistant finding")
				}
				return env.host.Assistant.Dismiss(t.Context(), page.First.ID)
			},
		},
		"Assistant.Judge": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Assistant.Judge(t.Context(), "cat-food|2026-03", assistant.OneTime)
			},
		},
		"Assistant.SetCheck": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Assistant.SetCheck(t.Context(), assistant.FoundDuplicate, false)
			},
		},
		"Assistant.SetHelper": {
			prepare: func(t *testing.T, env *cmdEnv) {
				_, err := env.host.Assistant.Allow(t.Context(), string(assistant.HelperWeek), assistant.Detail)
				ok(t, err)
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Assistant.SetHelper(t.Context(), string(assistant.HelperWeek), assistant.Weekly)
			},
		},
		"Assistant.SwitchOn": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Assistant.SwitchOn(t.Context(), string(assistant.HelperWeek), assistant.Detail, assistant.Weekly)
			},
		},
		"Assistant.SetDigest": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Assistant.SetDigest(t.Context(), assistant.Weekly)
			},
		},

		// === Budgets (26) ===
		"Budgets.Add": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				out, err := env.host.Budgets.Add(t.Context(), budgets.Draft{
					ID: "b-rent", Name: "Rent", OwnerID: domain.GroupOwnerID,
					CategoryIDs: []string{"cat-rent"}, Period: budgets.Monthly,
					Amount: usd(1200_00), Day: today,
				})
				return out.Receipt, err
			},
		},
		"Budgets.Edit": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				form, err := env.host.Budgets.Form(t.Context(), "b-fun", today)
				ok(t, err)
				edit := budgets.Edit{Draft: form.Draft, Stamp: form.Stamp}
				edit.Amount = usd(250_00)
				return env.host.Budgets.Edit(t.Context(), edit)
			},
		},
		"Budgets.Remove": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				st := stampOf(t, env.host.Kernel, kernel.Budgets, "b-fun")
				return env.host.Budgets.Remove(t.Context(), "b-fun", st)
			},
		},
		"Budgets.RemoveWithHistory": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				st := stampOf(t, env.host.Kernel, kernel.Budgets, "b-fun")
				return env.host.Budgets.RemoveWithHistory(t.Context(), "b-fun", st)
			},
		},
		"Budgets.SavePlan": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				st := stampOf(t, env.host.Kernel, kernel.Budgets, "b-fun")
				return env.host.Budgets.SavePlan(t.Context(), budgets.Plan{
					Day:     today,
					Changes: []budgets.Change{{ID: "b-fun", Stamp: st, Amount: usd(220_00)}},
				})
			},
		},
		"Budgets.StartNow": {
			prepare: func(t *testing.T, env *cmdEnv) {
				_, err := env.host.Budgets.Add(t.Context(), budgets.Draft{
					ID: "b-future", Name: "Next Month", OwnerID: domain.GroupOwnerID,
					CategoryIDs: []string{"cat-rent"}, Period: budgets.Monthly,
					Amount: usd(100_00), Day: today.AddDate(0, 1, 0),
				})
				ok(t, err)
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Budgets.StartNow(t.Context(), today)
			},
		},
		"Budgets.AdjustAll": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				st1 := stampOf(t, env.host.Kernel, kernel.Budgets, "b-food")
				st2 := stampOf(t, env.host.Kernel, kernel.Budgets, "b-fun")
				out, err := env.host.Budgets.AdjustAll(t.Context(), budgets.Adjustment{
					Day: today, Hundredths: -1000, Stamps: map[string]kernel.Stamp{"b-food": st1, "b-fun": st2},
				})
				return out.Receipt, err
			},
		},
		"Budgets.Raise": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				st := stampOf(t, env.host.Kernel, kernel.Budgets, "b-food")
				return env.host.Budgets.Raise(t.Context(), budgets.Raise{
					ID: "b-food", Stamp: st, Day: today, Amount: usd(50_00),
				})
			},
		},
		"Budgets.Release": {
			prepare: func(t *testing.T, env *cmdEnv) {
				st := stampOf(t, env.host.Kernel, kernel.Budgets, "b-food")
				_, err := env.host.Budgets.Raise(t.Context(), budgets.Raise{ID: "b-food", Stamp: st, Day: today, Amount: usd(50_00)})
				ok(t, err)
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				st := stampOf(t, env.host.Kernel, kernel.Budgets, "b-food")
				return env.host.Budgets.Release(t.Context(), "b-food", st, today)
			},
		},
		"Budgets.CopyRaises": {
			prepare: func(t *testing.T, env *cmdEnv) {
				st := stampOf(t, env.host.Kernel, kernel.Budgets, "b-food")
				_, err := env.host.Budgets.Raise(t.Context(), budgets.Raise{ID: "b-food", Stamp: st, Day: today, Amount: usd(40_00)})
				ok(t, err)
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Budgets.CopyRaises(t.Context(), today, []string{"b-food"})
			},
		},
		"Budgets.Cover": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				st := stampOf(t, env.host.Kernel, kernel.Budgets, "b-food")
				return env.host.Budgets.Cover(t.Context(), budgets.Cover{
					Day: today,
					Moves: []budgets.Move{{
						ToID: "b-food", Stamp: st, From: map[string]money.Money{"b-fun": usd(30_00)},
					}},
				})
			},
		},
		"Budgets.ApplyStandingCovers": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Budgets.ApplyStandingCovers(t.Context())
			},
		},
		"Budgets.StopStandingCover": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Budgets.StopStandingCover(t.Context(), "b-food")
			},
		},
		"Budgets.PauseTarget": {
			prepare: func(t *testing.T, env *cmdEnv) {
				form, err := env.host.Budgets.Form(t.Context(), "b-fun", today)
				ok(t, err)
				edit := budgets.Edit{Draft: form.Draft, Stamp: form.Stamp}
				edit.Saving = true
				edit.Target = budgets.Target{Kind: budgets.SetAside, Amount: usd(1000_00)}
				_, err = env.host.Budgets.Edit(t.Context(), edit)
				ok(t, err)
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Budgets.PauseTarget(t.Context(), "b-fun", true)
			},
		},
		"Budgets.StartCarryOver": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Budgets.StartCarryOver(t.Context(), "b-food", today.AddDate(0, -1, 0))
			},
		},
		"Budgets.SetLeftoverRule": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Budgets.SetLeftoverRule(t.Context(), budgets.LeftoverRule{
					On: true, BudgetIDs: []string{"b-food"}, GoalID: "g-trip",
				})
			},
		},
		"Budgets.MoveLeftover": {
			prepare: func(t *testing.T, env *cmdEnv) {
				prev := today.AddDate(0, -1, 0)
				_, err := env.host.Budgets.Add(t.Context(), budgets.Draft{
					ID: "b-left", Name: "Leftover", OwnerID: domain.GroupOwnerID,
					CategoryIDs: []string{"cat-rent"}, Period: budgets.Monthly,
					Amount: usd(100_00), Day: prev,
				})
				ok(t, err)
				_, err = env.host.Budgets.SetLeftoverRule(t.Context(), budgets.LeftoverRule{
					On: true, BudgetIDs: []string{"b-left"}, GoalID: "g-trip",
				})
				ok(t, err)
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				left, err := env.host.Budgets.Leftover(t.Context(), "")
				ok(t, err)
				if !left.Due {
					t.Fatalf("expected leftover due, got %+v", left)
				}
				return env.host.Budgets.MoveLeftover(t.Context(), budgets.MoveLeftover{
					Month: left.Month, Amount: left.Amount,
				})
			},
		},
		"Budgets.SkipLeftover": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Budgets.SkipLeftover(t.Context(), "", today.AddDate(0, -1, 0))
			},
		},
		"Budgets.SetIncome": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Budgets.SetIncome(t.Context(), budgets.Income{
					Kind: budgets.FixedIncome, Fixed: usd(4000_00),
				})
			},
		},
		"Budgets.RemoveIncome": {
			prepare: func(t *testing.T, env *cmdEnv) {
				_, err := env.host.Budgets.SetIncome(t.Context(), budgets.Income{
					Kind: budgets.FixedIncome, Fixed: usd(4000_00),
				})
				ok(t, err)
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Budgets.RemoveIncome(t.Context())
			},
		},
		"Budgets.SetPoolLeftover": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Budgets.SetPoolLeftover(t.Context(), true)
			},
		},
		"Budgets.SetMethod": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Budgets.SetMethod(t.Context(), budgets.ZeroBased)
			},
		},
		"Budgets.SetFlexAmount": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Budgets.SetFlexAmount(t.Context(), budgets.FlexAmount{
					Day: today, Amount: usd(300_00), ForGood: true,
				})
			},
		},
		"Budgets.Classify": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Budgets.Classify(t.Context(), map[string]budgets.Class{
					"cat-food": budgets.Fixed, "cat-fun": budgets.Flexible,
				})
			},
		},
		"Budgets.SetMonthlySavings": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Budgets.SetMonthlySavings(t.Context(), "a-sav", usd(200_00))
			},
		},
		"Budgets.SpreadSavings": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Budgets.SpreadSavings(t.Context(), budgets.Spread{
					Amount:   usd(400_00),
					Accounts: []budgets.MonthlySavings{{AccountID: "a-sav", Amount: usd(0)}},
				})
			},
		},
		"Budgets.MatchGoal": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Budgets.MatchGoal(t.Context(), "g-trip", usd(150_00))
			},
		},

		// === Categories (7) ===
		"Categories.Add": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Categories.Add(t.Context(), categories.Draft{
					ID: "cat-new", Name: "Utilities", Kind: categories.Spending,
				})
			},
		},
		"Categories.Edit": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				st := stampOf(t, env.host.Kernel, kernel.Categories, "cat-food")
				return env.host.Categories.Edit(t.Context(), categories.Draft{
					ID: "cat-food", Stamp: st, Name: "Groceries & Dining", Kind: categories.Spending,
				})
			},
		},
		"Categories.Merge": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				st := stampOf(t, env.host.Kernel, kernel.Categories, "cat-fun")
				out, err := env.host.Categories.Merge(t.Context(), categories.Merge{
					FromID: "cat-fun", Stamp: st, Into: categories.MergeTarget{ID: "cat-food"},
				})
				return out.Receipt, err
			},
		},
		"Categories.Remove": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				st := stampOf(t, env.host.Kernel, kernel.Categories, "cat-unused")
				out, err := env.host.Categories.Remove(t.Context(), "cat-unused", st)
				return out.Receipt, err
			},
		},
		"Categories.RemoveUnused": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Categories.RemoveUnused(t.Context(), []string{"cat-unused"})
			},
		},
		"Categories.SetIcons": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				form, err := env.host.Categories.Form(t.Context(), "cat-food", "")
				ok(t, err)
				return env.host.Categories.SetIcons(t.Context(), []categories.IconChoice{
					{ID: "cat-food", Stamp: form.Draft.Stamp, Icon: form.Glyphs[0]},
				})
			},
		},
		"Categories.RepairMissing": {
			prepare: func(t *testing.T, env *cmdEnv) {
				ok(t, env.app.Store().PutTransaction(domain.Transaction{
					ID: "t-orphan-cat", AccountID: "a-chk", Date: today.AddDate(0, 0, -1),
					Amount: usd(-10_00), CategoryID: "cat-ghost", Desc: "Ghost", Source: domain.TxnSourceManual,
				}))
				ok(t, env.app.AfterReversal())
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				out, err := env.host.Categories.RepairMissing(t.Context())
				return out.Receipt, err
			},
		},
	}
}
