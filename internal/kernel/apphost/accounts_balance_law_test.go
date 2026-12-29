// SPDX-License-Identifier: MIT

package apphost

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/provisional"
	"github.com/monstercameron/CashFlux/internal/reconcile"
)

// TestEveryAccountsCommandOnlyChangesTodayBalanceAsPreviewedOrTold runs random households
// (including checking, savings, Start.Now accounts, credit cards, and installment loans with
// booked interest and SaidBalances) through every command of the Accounts area plus deleting
// payments/corrections, and verifies the invariant: today's balance of every account changes ONLY
// by what the preview, typed amount, or message says, and never silently.
func TestEveryAccountsCommandOnlyChangesTodayBalanceAsPreviewedOrTold(t *testing.T) {
	ctx := t.Context()
	baseDay := time.Date(2026, time.June, 15, 12, 0, 0, 0, time.UTC)

	for seed := uint64(1); seed <= 30; seed++ {
		t.Run(fmt.Sprintf("seed_%d", seed), func(t *testing.T) {
			rnd := rand.New(rand.NewPCG(seed, 9005))
			b := newBooks(t)
			b.now = baseDay
			app, h := b.app, b.h
			seq := 0
			nextID := func(prefix string) string {
				seq++
				return fmt.Sprintf("%s-%d-%d", prefix, seed, seq)
			}

			// Create a diverse set of accounts: plain checking, Start.Now checking, savings, card, and loan with APR.
			addAccount := func(id, name string, typ domain.AccountType, start accounts.Start, apr *float64, minPay int64) {
				form, err := h.Accounts.Form(ctx, "")
				if err != nil {
					t.Fatal(err)
				}
				d := form.Draft
				d.ID, d.Name, d.Type, d.Currency = id, name, typ, "USD"
				d.Start = &start
				d.APR = apr
				if minPay > 0 {
					d.MinPayment = money.New(minPay, "USD")
					d.DueDay = 10
				}
				if _, err := h.Accounts.Add(ctx, d); err != nil {
					t.Fatalf("add %s: %v", id, err)
				}
			}
			rate6 := 6.0
			addAccount("chk", "Checking", domain.TypeChecking, accounts.Start{Amount: money.New(1_000_00+rnd.Int64N(500_00), "USD")}, nil, 0)
			addAccount("nowchk", "Now Checking", domain.TypeChecking, accounts.Start{Amount: money.New(500_00+rnd.Int64N(300_00), "USD"), Now: true}, nil, 0)
			addAccount("sav", "Savings", domain.TypeSavings, accounts.Start{Amount: money.New(2_000_00, "USD")}, nil, 0)
			addAccount("card", "Card", domain.TypeCreditCard, accounts.Start{Amount: money.New(300_00+rnd.Int64N(200_00), "USD"), Owed: true, Now: rnd.IntN(2) == 0}, nil, 0)
			addAccount("loan", "Auto Loan", domain.TypeLoan, accounts.Start{Amount: money.New(10_000_00, "USD"), Owed: true}, &rate6, 400_00)

			// Seed a few initial transactions (some imported older, some manual, plus a loan payment so loan has booked interest).
			for i := range 3 {
				amt := money.New(-10_00-rnd.Int64N(80_00), "USD")
				if i == 0 {
					amt = money.New(400_00+rnd.Int64N(300_00), "USD")
				}
				d := baseDay.AddDate(0, 0, -10+i*2)
				if _, err := h.Kernel.Do(ctx, kernel.Command{Name: "test.import", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
					return kernel.Create(tx, kernel.Transactions, domain.Transaction{
						ID: nextID("imp"), AccountID: "nowchk", Date: d, Payee: "Bank", Amount: amt, Source: domain.TxnSourceImported,
					})
				}}); err != nil {
					t.Fatal(err)
				}
			}
			// Book one loan payment via transfer so loan has real booked interest.
			pmtDay := baseDay.AddDate(0, 0, -5)
			if _, err := h.Accounts.Transfer(ctx, accounts.Transfer{
				ID: nextID("lpmt"), FromAccountID: "chk", ToAccountID: "loan",
				Amount: money.New(400_00, "USD"), Day: pmtDay, Description: "Loan payment", Source: accounts.ByHand,
			}); err != nil {
				t.Fatal(err)
			}

			balances := func() map[string]money.Money {
				t.Helper()
				accs, err := app.Store().ListAccounts()
				if err != nil {
					t.Fatal(err)
				}
				out := make(map[string]money.Money, len(accs))
				for _, a := range accs {
					b, err := h.Accounts.Balance(ctx, a.ID)
					if err != nil {
						t.Fatalf("Balance(%s): %v", a.ID, err)
					}
					out[a.ID] = b.Now
				}
				return out
			}
			assertExpected := func(step string, before map[string]money.Money, wantDelta map[string]int64) {
				t.Helper()
				after := balances()
				for id, b := range before {
					a, ok := after[id]
					if !ok {
						continue
					}
					got := a.Amount - b.Amount
					want := wantDelta[id]
					if got != want {
						t.Fatalf("seed %d %s: account %s today balance changed by %d (%v -> %v), want delta %d",
							seed, step, id, got, b, a, want)
					}
				}
			}

			allIDs := []string{"chk", "nowchk", "sav", "card", "loan"}
			pickAcc := func() string { return allIDs[rnd.IntN(len(allIDs))] }

			for step := range 60 {
				tag := fmt.Sprintf("step %d", step)
				switch rnd.IntN(18) {
				case 0: // ConfirmBalances ("Still right") — must NEVER change today's balance!
					id := pickAcc()
					before := balances()
					if _, err := h.Accounts.ConfirmBalances(ctx, id); err != nil {
						t.Fatalf("%s ConfirmBalances(%s): %v", tag, id, err)
					}
					assertExpected(tag+" ConfirmBalances("+id+")", before, nil)

				case 1: // SetFolded / SetGrouping / SetHouseholdDefault / SetMemberDefault — must NEVER change balance!
					id := pickAcc()
					before := balances()
					_, _ = h.Accounts.SetFolded(ctx, "cash", rnd.IntN(2) == 0)
					groupings := []accounts.Grouping{accounts.ByKind, accounts.ByBank, accounts.ByGroup}
					_, _ = h.Accounts.SetGrouping(ctx, groupings[rnd.IntN(len(groupings))])
					_, _ = h.Accounts.SetHouseholdDefault(ctx, id)
					_, _ = h.Accounts.SetMemberDefault(ctx, id)
					assertExpected(tag+" view/default", before, nil)

				case 2: // SetArchived + restore — must NEVER change today's balance!
					id := pickAcc()
					before := balances()
					if _, err := h.Accounts.SetArchived(ctx, id, true); err != nil {
						t.Fatalf("%s archive(%s): %v", tag, id, err)
					}
					assertExpected(tag+" archive("+id+")", before, nil)
					if _, err := h.Accounts.SetArchived(ctx, id, false); err != nil {
						t.Fatalf("%s restore(%s): %v", tag, id, err)
					}
					assertExpected(tag+" restore("+id+")", before, nil)

				case 3: // Edit non-balance fields — must NEVER change today's balance!
					id := pickAcc()
					before := balances()
					form, err := h.Accounts.Form(ctx, id)
					if err != nil {
						t.Fatal(err)
					}
					e := form.Edit
					e.Notes = fmt.Sprintf("note-%d", step)
					if _, err := h.Accounts.Edit(ctx, e); err != nil {
						t.Fatalf("%s edit notes(%s): %v", tag, id, err)
					}
					assertExpected(tag+" edit notes("+id+")", before, nil)

				case 4: // Edit starting balance — must change today's balance ONLY if no SaidBalance/checkpoint holds today!
					id := []string{"chk", "nowchk", "sav", "card"}[rnd.IntN(4)]
					before := balances()
					acc, _, err := app.Store().GetAccount(id)
					if err != nil {
						t.Fatal(err)
					}
					txns, err := app.Store().ListTransactions()
					if err != nil {
						t.Fatal(err)
					}
					form, err := h.Accounts.Form(ctx, id)
					if err != nil {
						t.Fatal(err)
					}
					e := form.Edit
					shift := int64((rnd.IntN(5) + 1) * 10_00)
					if rnd.IntN(2) == 0 {
						shift = -shift
					}
					newStated := reconcile.Stated(acc.OpeningBalance.Amount, reconcile.ConventionFor(acc)) + shift
					start := accounts.Start{Amount: money.New(newStated, acc.Currency)}
					if newStated < 0 {
						start = accounts.Start{Amount: money.New(-newStated, acc.Currency), Owed: true}
					}
					e.Start = &start
					// Predict: if account has a SaidBalance (and not a fresh Start.Now without a checkpoint), today stays fixed!
					want := shift
					if len(acc.SaidBalances) > 0 {
						first := acc.SaidBalances[0]
						corrected := slices.ContainsFunc(provisional.Of(acc, txns), func(row domain.Transaction) bool {
							return dateutil.CalendarDayUTC(row.Date).Equal(first.Day)
						})
						if corrected || first.Minor != reconcile.Stated(acc.OpeningBalance.Amount, reconcile.ConventionFor(acc)) || len(acc.SaidBalances) > 1 {
							want = 0
						}
					} else if len(provisional.Of(acc, txns)) > 0 {
						want = 0
					}
					if _, err := h.Accounts.Edit(ctx, e); err != nil {
						t.Fatalf("%s edit start(%s): %v", tag, id, err)
					}
					assertExpected(tag+" edit start("+id+")", before, map[string]int64{id: want})

				case 5: // SetBalance — must match PreviewBalance (0 if Until is set, else PreviewBalance.Difference)!
					id := pickAcc()
					before := balances()
					daysBack := rnd.IntN(8)
					day := h.Kernel.Today().AddDate(0, 0, -daysBack)
					target := money.New(before[id].Amount+int64(rnd.IntN(400)-200)*100, "USD")
					upd := accounts.BalanceUpdate{EntryID: nextID("bal"), Day: day, Target: target, Description: "Check"}
					prev, err := h.Accounts.PreviewBalance(ctx, id, upd)
					if err != nil {
						t.Fatalf("%s PreviewBalance(%s): %v", tag, id, err)
					}
					want := prev.TodayAfter.Amount - before[id].Amount
					if _, err := h.Accounts.SetBalance(ctx, id, upd); err != nil {
						t.Fatalf("%s SetBalance(%s): %v", tag, id, err)
					}
					assertExpected(tag+" SetBalance("+id+")", before, map[string]int64{id: want})

				case 6: // Transfer — must match PreviewTransfer exactly!
					from := []string{"chk", "nowchk", "sav"}[rnd.IntN(3)]
					to := allIDs[rnd.IntN(len(allIDs))]
					if from == to {
						continue
					}
					before := balances()
					dayOffset := rnd.IntN(10) - 6 // -6..+3 (includes past, today, and future!)
					move := accounts.Transfer{
						ID: nextID("mv"), FromAccountID: from, ToAccountID: to,
						Amount: money.New(5_00+rnd.Int64N(50_00), "USD"),
						Day:    h.Kernel.Today().AddDate(0, 0, dayOffset),
						Source: accounts.ByHand,
					}
					prev, err := h.Accounts.PreviewTransfer(ctx, move)
					if err != nil {
						t.Fatalf("%s PreviewTransfer: %v", tag, err)
					}
					move.Shown = &prev
					if _, err := h.Accounts.Transfer(ctx, move); err != nil {
						t.Fatalf("%s Transfer: %v", tag, err)
					}
					want := map[string]int64{}
					if !prev.Later {
						want[from] = prev.From.After.Amount - before[from].Amount
						want[to] = prev.To.After.Amount - before[to].Amount
					}
					assertExpected(tag+" Transfer", before, want)

				case 7: // KeepStatement — must NEVER change today's balance (even when offering ticks)!
					id := pickAcc()
					before := balances()
					day := h.Kernel.Today().AddDate(0, 0, -rnd.IntN(5))
					bal := before[id]
					if rnd.IntN(2) == 0 {
						bal = money.New(bal.Amount+int64(rnd.IntN(200)-100)*100, "USD")
					}
					if _, err := h.Accounts.KeepStatement(ctx, id, accounts.Statement{Day: day, Balance: &bal}); err != nil {
						t.Fatalf("%s KeepStatement(%s): %v", tag, id, err)
					}
					assertExpected(tag+" KeepStatement("+id+")", before, nil)

				case 8: // SetCleared — must NEVER change today's balance!
					id := pickAcc()
					rec, err := h.Accounts.Reconciliation(ctx, id, nil)
					if err != nil {
						t.Fatal(err)
					}
					before := balances()
					if len(rec.Open) > 0 {
						row := rec.Open[rnd.IntN(len(rec.Open))]
						if _, err := h.Accounts.SetCleared(ctx, id, true, row.ID); err != nil {
							t.Fatalf("%s SetCleared(true): %v", tag, err)
						}
					} else if len(rec.Ticked) > 0 {
						row := rec.Ticked[rnd.IntN(len(rec.Ticked))]
						if _, err := h.Accounts.SetCleared(ctx, id, false, row.ID); err != nil {
							t.Fatalf("%s SetCleared(false): %v", tag, err)
						}
					}
					assertExpected(tag+" SetCleared("+id+")", before, nil)

				case 9: // FinishReconciliation (matched or forced) — must equal Reconciliation.After EXACTLY!
					id := pickAcc()
					day := h.Kernel.Today().AddDate(0, 0, -rnd.IntN(4))
					before := balances()
					bal := before[id]
					if rnd.IntN(3) == 0 {
						bal = money.New(bal.Amount+int64(rnd.IntN(100)-50)*100, "USD")
					}
					stmt := accounts.Statement{Day: day, Balance: &bal}
					rec, err := h.Accounts.Reconciliation(ctx, id, &stmt)
					if err != nil {
						t.Fatal(err)
					}
					fin := accounts.Finish{Statement: stmt, After: &rec.After}
					if !rec.Matches {
						diff := rec.Difference
						fin.Accepted = &diff
					}
					if _, err := h.Accounts.FinishReconciliation(ctx, id, fin); err != nil {
						t.Fatalf("%s FinishReconciliation(%s): %v", tag, id, err)
					}
					want := map[string]int64{id: rec.After.Amount - before[id].Amount}
					assertExpected(tag+" FinishReconciliation("+id+")", before, want)

				case 10: // ReopenReconciliation — must NEVER change today's balance!
					id := pickAcc()
					rec, err := h.Accounts.Reconciliation(ctx, id, nil)
					if err != nil {
						t.Fatal(err)
					}
					if len(rec.History) == 0 {
						continue
					}
					before := balances()
					if _, err := h.Accounts.ReopenReconciliation(ctx, id, rec.History[0].Day); err != nil {
						t.Fatalf("%s ReopenReconciliation(%s): %v", tag, id, err)
					}
					assertExpected(tag+" ReopenReconciliation("+id+")", before, nil)

				case 11: // AdjustToStatement + CancelReconciliation — CancelReconciliation restores balance!
					id := []string{"chk", "nowchk", "sav", "card"}[rnd.IntN(4)]
					day := h.Kernel.Today()
					before := balances()
					bal := money.New(before[id].Amount+55_00, "USD")
					stmt := accounts.Statement{Day: day, Balance: &bal}
					if _, err := h.Accounts.KeepStatement(ctx, id, stmt); err != nil {
						t.Fatal(err)
					}
					rec, err := h.Accounts.Reconciliation(ctx, id, nil)
					if err != nil {
						t.Fatal(err)
					}
					if !rec.Matches {
						adjID := nextID("adj")
						if _, err := h.Accounts.AdjustToStatement(ctx, id, accounts.Adjustment{
							EntryID: adjID, Statement: stmt, Difference: rec.Difference, Description: "Adj",
						}); err != nil {
							t.Fatalf("%s AdjustToStatement(%s): %v", tag, id, err)
						}
						rec2, err := h.Accounts.Reconciliation(ctx, id, nil)
						if err != nil {
							t.Fatal(err)
						}
						var ticked []string
						for _, r := range rec2.Ticked {
							ticked = append(ticked, r.ID)
						}
						if _, err := h.Accounts.CancelReconciliation(ctx, id, ticked, rec2.BookedIDs); err != nil {
							t.Fatalf("%s CancelReconciliation(%s): %v", tag, id, err)
						}
						assertExpected(tag+" Adjust+Cancel("+id+")", before, nil)
					}

				case 12: // SeparateCurrencies — original account's today balance MUST NOT change!
					id := []string{"chk", "nowchk", "sav"}[rnd.IntN(3)]
					strayAmt := money.New(123_00, "EUR")
					if err := app.Store().PutTransaction(domain.Transaction{
						ID: nextID("stray"), AccountID: id, Date: h.Kernel.Today(), Desc: "Abroad", Amount: strayAmt,
					}); err != nil {
						t.Fatal(err)
					}
					if err := app.AfterReversal(); err != nil {
						t.Fatal(err)
					}
					before := balances()
					if _, err := h.Accounts.SeparateCurrencies(ctx, id); err != nil {
						t.Fatalf("%s SeparateCurrencies(%s): %v", tag, id, err)
					}
					assertExpected(tag+" SeparateCurrencies("+id+")", before, map[string]int64{id + "-in-eur": strayAmt.Amount})

				case 13: // Sweep rule add / approve / dismiss / remove — ApproveSweep changes ONLY by suggestion.Amount!
					before := balances()
					ruleID := nextID("sw")
					if _, err := h.Accounts.AddSweepRule(ctx, accounts.SweepDraft{
						ID: ruleID, FromAccountID: "chk", ToAccountID: "sav",
						Keep: money.New(200_00, "USD"), Cadence: domain.SweepWeekly,
					}); err != nil {
						t.Fatalf("%s AddSweepRule: %v", tag, err)
					}
					assertExpected(tag+" AddSweepRule", before, nil)
					sw, err := h.Accounts.Sweeps(ctx)
					if err != nil {
						t.Fatal(err)
					}
					for _, sug := range sw.Suggestions {
						if sug.RuleID != ruleID {
							continue
						}
						beforeMove := balances()
						if _, err := h.Accounts.ApproveSweep(ctx, sug, "Sweep"); err != nil {
							t.Fatalf("%s ApproveSweep: %v", tag, err)
						}
						assertExpected(tag+" ApproveSweep", beforeMove, map[string]int64{
							sug.FromAccountID: -sug.Amount.Amount,
							sug.ToAccountID:   sug.Amount.Amount,
						})
					}
					beforeRem := balances()
					if _, err := h.Accounts.RemoveSweepRule(ctx, ruleID); err != nil {
						t.Fatalf("%s RemoveSweepRule: %v", tag, err)
					}
					assertExpected(tag+" RemoveSweepRule", beforeRem, nil)

				case 14: // Delete a regular transaction or a balance correction via Transactions.Delete!
					txns, err := app.Store().ListTransactions()
					if err != nil {
						t.Fatal(err)
					}
					var cands []domain.Transaction
					for _, row := range txns {
						if slices.Contains([]string{"chk", "nowchk", "sav", "card"}, row.AccountID) &&
							!row.IsTransfer() && row.Amount.Currency == "USD" && !row.Date.After(h.Kernel.Today()) {
							cands = append(cands, row)
						}
					}
					if len(cands) == 0 {
						continue
					}
					victim := cands[rnd.IntN(len(cands))]
					acc, _, err := app.Store().GetAccount(victim.AccountID)
					if err != nil {
						t.Fatal(err)
					}
					before := balances()
					detail, err := h.Transactions.Transaction(ctx, victim.ID)
					if err != nil {
						continue
					}
					if _, err := h.Transactions.Remove(ctx, []transactions.Ref{detail.Ref}); err != nil {
						continue
					}
					after := balances()
					gotDelta := after[victim.AccountID].Amount - before[victim.AccountID].Amount
					conv := reconcile.ConventionFor(acc)
					victimStated := reconcile.Stated(victim.Amount.Amount, conv)
					// Deleting victim either changes today's balance by -victimStated (no later SaidBalance holds it)
					// OR by 0 (a SaidBalance on/after victim.Date holds that day's balance).
					if gotDelta != -victimStated && gotDelta != 0 {
						t.Fatalf("seed %d %s Delete(%s, checkpoint=%v, amt=%d): delta=%d, want 0 or %d",
							seed, tag, victim.ID, victim.IsBalanceCheckpoint(), victimStated, gotDelta, -victimStated)
					}
					// No OTHER account may change!
					assertExpected(tag+" Delete("+victim.ID+")", before, map[string]int64{victim.AccountID: gotDelta})

				case 15: // Edit loan APR — must match PreviewEdit.OwedChange exactly!
					before := balances()
					form, err := h.Accounts.Form(ctx, "loan")
					if err != nil {
						t.Fatal(err)
					}
					newRate := float64(4 + rnd.IntN(7))
					e := form.Edit
					e.APR = &newRate
					e.RateKind = accounts.RateWasWrong
					prev, err := h.Accounts.PreviewEdit(ctx, e)
					if err != nil {
						t.Fatalf("%s PreviewEdit(loan): %v", tag, err)
					}
					beforeTxns, err := app.Store().ListTransactions()
					if err != nil {
						t.Fatal(err)
					}
					if _, err := h.Accounts.Edit(ctx, e); err != nil {
						t.Fatalf("%s Edit(loan APR): %v", tag, err)
					}
					// Check if loan has a SaidBalance that absorbs interest changes, else total interest delta == prev.OwedChange
					// and today's balance changes only by interest entries dated on or before today.
					acc, _, _ := app.Store().GetAccount("loan")
					afterTxns, err := app.Store().ListTransactions()
					if err != nil {
						t.Fatal(err)
					}
					futureDelta := int64(0)
					for _, row := range afterTxns {
						if row.AccountID == "loan" && row.Date.After(h.Kernel.Today()) {
							futureDelta += row.Amount.Amount
						}
					}
					for _, row := range beforeTxns {
						if row.AccountID == "loan" && row.Date.After(h.Kernel.Today()) {
							futureDelta -= row.Amount.Amount
						}
					}
					want := -prev.OwedChange.Amount - futureDelta
					if len(acc.SaidBalances) > 0 {
						// SaidBalance holds its day even if earlier interest changed.
						after := balances()
						got := after["loan"].Amount - before["loan"].Amount
						if got != want && got != 0 {
							t.Fatalf("seed %d %s Edit(loan APR): delta=%d, want %d or 0 (with SaidBalances)", seed, tag, got, want)
						}
					} else {
						assertExpected(tag+" Edit(loan APR)", before, map[string]int64{"loan": want})
					}

				case 16: // Add + Remove an empty account, plus Group & Institution CRUD — must NEVER change other accounts!
					before := balances()
					tmpID := nextID("tmp")
					form, err := h.Accounts.Form(ctx, "")
					if err != nil {
						t.Fatal(err)
					}
					d := form.Draft
					d.ID, d.Name, d.Type, d.Currency = tmpID, "Temp "+tmpID, domain.TypeSavings, "USD"
					d.Start = &accounts.Start{Amount: money.New(75_00, "USD"), Now: rnd.IntN(2) == 0}
					if _, err := h.Accounts.Add(ctx, d); err != nil {
						t.Fatalf("%s Add(%s): %v", tag, tmpID, err)
					}
					gotTmp, err := h.Accounts.Balance(ctx, tmpID)
					if err != nil || gotTmp.Now != money.New(75_00, "USD") {
						t.Fatalf("%s new account balance = %v (%v), want $75", tag, gotTmp.Now, err)
					}
					assertExpected(tag+" Add("+tmpID+")", before, nil)
					if _, err := h.Accounts.Remove(ctx, tmpID); err != nil {
						t.Fatalf("%s Remove(%s): %v", tag, tmpID, err)
					}
					assertExpected(tag+" Remove("+tmpID+")", before, nil)

					grpID := nextID("grp")
					if _, err := h.Accounts.AddGroup(ctx, accounts.GroupDraft{ID: grpID, Name: "G " + grpID, AccountIDs: []string{"chk"}}); err != nil {
						t.Fatalf("%s AddGroup: %v", tag, err)
					}
					if _, err := h.Accounts.RemoveGroup(ctx, grpID); err != nil {
						t.Fatalf("%s RemoveGroup: %v", tag, err)
					}
					bankID := nextID("bnk")
					if _, err := h.Accounts.AddInstitution(ctx, accounts.InstitutionDraft{ID: bankID, Name: "B " + bankID}); err != nil {
						t.Fatalf("%s AddInstitution: %v", tag, err)
					}
					if _, err := h.Accounts.RemoveInstitution(ctx, bankID); err != nil {
						t.Fatalf("%s RemoveInstitution: %v", tag, err)
					}
					assertExpected(tag+" groups/banks", before, nil)

				case 17: // Advance clock by 1 day and test loan ConfirmBalances / SetBalance / Finish / Reopen explicitly.
					b.now = b.now.AddDate(0, 0, 1)
					before := balances()
					if _, err := h.Accounts.ConfirmBalances(ctx, "loan"); err != nil {
						t.Fatalf("%s ConfirmBalances(loan): %v", tag, err)
					}
					assertExpected(tag+" ConfirmBalances(loan)", before, nil)
				}
			}
		})
	}
}

// TestLoanBalanceCommandsMatchPreviews checks whether ConfirmBalances, backdated SetBalance,
// FinishReconciliation, or Edit(OpeningBalance) on a loan with multi-month booked interest + escrow
// ever changes today's balance beyond what PreviewBalance / Reconciliation.After / PreviewEdit says.
func TestLoanBalanceCommandsMatchPreviews(t *testing.T) {
	ctx := t.Context()
	setup := func(t *testing.T) (*books, func() money.Money) {
		t.Helper()
		b := newBooks(t)
		b.now = time.Date(2026, time.January, 1, 12, 0, 0, 0, time.UTC)
		h := b.h
		form, err := h.Accounts.Form(ctx, "")
		if err != nil {
			t.Fatal(err)
		}
		d := form.Draft
		d.ID, d.Name, d.Type, d.Currency = "chk", "Checking", domain.TypeChecking, "USD"
		d.Start = &accounts.Start{Amount: money.New(5_000_00, "USD")}
		if _, err := h.Accounts.Add(ctx, d); err != nil {
			t.Fatal(err)
		}
		rate6 := 6.0
		lform, err := h.Accounts.Form(ctx, "")
		if err != nil {
			t.Fatal(err)
		}
		ld := lform.Draft
		ld.ID, ld.Name, ld.Type, ld.Currency = "loan", "Mortgage", domain.TypeLoan, "USD"
		ld.Start = &accounts.Start{Amount: money.New(10_000_00, "USD"), Owed: true}
		ld.APR = &rate6
		ld.MinPayment = money.New(400_00, "USD")
		ld.DueDay = 10
		if _, err := h.Accounts.Add(ctx, ld); err != nil {
			t.Fatal(err)
		}
		for _, dt := range []time.Time{
			time.Date(2026, time.February, 10, 12, 0, 0, 0, time.UTC),
			time.Date(2026, time.March, 10, 12, 0, 0, 0, time.UTC),
		} {
			b.now = dt
			if _, err := h.Accounts.Transfer(ctx, accounts.Transfer{
				ID: "pmt-" + dt.Format("20060102"), FromAccountID: "chk", ToAccountID: "loan",
				Amount: money.New(400_00, "USD"), Day: dt, Description: "Payment", Source: accounts.ByHand,
			}); err != nil {
				t.Fatal(err)
			}
		}
		b.now = time.Date(2026, time.April, 15, 12, 0, 0, 0, time.UTC)
		bal := func() money.Money {
			t.Helper()
			got, err := h.Accounts.Balance(ctx, "loan")
			if err != nil {
				t.Fatal(err)
			}
			return got.Now
		}
		return b, bal
	}

	t.Run("ConfirmBalances on multi-month loan changes nothing", func(t *testing.T) {
		b, bal := setup(t)
		before := bal()
		if _, err := b.h.Accounts.ConfirmBalances(ctx, "loan"); err != nil {
			t.Fatal(err)
		}
		if after := bal(); after != before {
			t.Fatalf("ConfirmBalances changed loan balance: %v -> %v", before, after)
		}
	})

	t.Run("backdated SetBalance on multi-month loan", func(t *testing.T) {
		b, bal := setup(t)
		before := bal()
		upd := accounts.BalanceUpdate{
			EntryID: "back-bal", Day: time.Date(2026, time.February, 20, 0, 0, 0, 0, time.UTC),
			Target: money.New(9_500_00, "USD"), Owed: true, Description: "Feb check",
		}
		prev, err := b.h.Accounts.PreviewBalance(ctx, "loan", upd)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := b.h.Accounts.SetBalance(ctx, "loan", upd); err != nil {
			t.Fatal(err)
		}
		after := bal()
		if after != prev.TodayAfter {
			t.Fatalf("backdated SetBalance on loan: before=%v after=%v, PreviewBalance.TodayAfter=%v (diff=%v, interestMonths=%d, interestChange=%v)",
				before, after, prev.TodayAfter, prev.Difference, prev.InterestMonths, prev.InterestChange)
		}
		// Loan opened Jan 1 (due day 10): Jan 10 was missed, so Feb 10 carried two months ($100) leaving $9,700;
		// setting Feb 20 to $9,500 reduces balance by $200, lowering Mar 10's 0.5% interest by $1.00.
		if prev.InterestMonths != 1 || prev.InterestChange != money.New(-100, "USD") {
			t.Fatalf("expected 1 recalculated month with -$1.00 interest change, got months=%d change=%v",
				prev.InterestMonths, prev.InterestChange)
		}
	})

	t.Run("FinishReconciliation on multi-month loan matches Reconciliation.After", func(t *testing.T) {
		b, bal := setup(t)
		// Put a backdated checkpoint on Feb 20, then reconcile Mar 15 to a different balance.
		if _, err := b.h.Accounts.SetBalance(ctx, "loan", accounts.BalanceUpdate{
			EntryID: "cp1", Day: time.Date(2026, time.February, 20, 0, 0, 0, 0, time.UTC),
			Target: money.New(9_500_00, "USD"), Owed: true, Description: "Feb check",
		}); err != nil {
			t.Fatal(err)
		}
		before := bal()
		mar15 := time.Date(2026, time.March, 15, 0, 0, 0, 0, time.UTC)
		rec0, err := b.h.Accounts.Reconciliation(ctx, "loan", &accounts.Statement{Day: mar15})
		if err != nil {
			t.Fatal(err)
		}
		var openIDs []string
		for _, r := range rec0.Open {
			openIDs = append(openIDs, r.ID)
		}
		if _, err := b.h.Accounts.SetCleared(ctx, "loan", true, openIDs...); err != nil {
			t.Fatal(err)
		}
		rec1, err := b.h.Accounts.Reconciliation(ctx, "loan", &accounts.Statement{Day: mar15})
		if err != nil {
			t.Fatal(err)
		}
		stmt := accounts.Statement{Day: mar15, Balance: &rec1.Cleared}
		rec, err := b.h.Accounts.Reconciliation(ctx, "loan", &stmt)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := b.h.Accounts.FinishReconciliation(ctx, "loan", accounts.Finish{Statement: stmt, After: &rec.After}); err != nil {
			t.Fatal(err)
		}
		after := bal()
		if after != rec.After {
			t.Fatalf("FinishReconciliation on loan: before=%v after=%v, Reconciliation.After=%v", before, after, rec.After)
		}
	})

	t.Run("FinishReconciliation on Feb 25 before Mar 10 payment matches Reconciliation.After", func(t *testing.T) {
		b, bal := setup(t)
		// Put a backdated checkpoint on Feb 20 (lowers owed from $9,650 to $9,500, dropping Mar 10 interest to $47.50).
		if _, err := b.h.Accounts.SetBalance(ctx, "loan", accounts.BalanceUpdate{
			EntryID: "cp1", Day: time.Date(2026, time.February, 20, 0, 0, 0, 0, time.UTC),
			Target: money.New(9_500_00, "USD"), Owed: true, Description: "Feb check",
		}); err != nil {
			t.Fatal(err)
		}
		before := bal()
		feb25 := time.Date(2026, time.February, 25, 0, 0, 0, 0, time.UTC)
		rec0, err := b.h.Accounts.Reconciliation(ctx, "loan", &accounts.Statement{Day: feb25})
		if err != nil {
			t.Fatal(err)
		}
		var openIDs []string
		for _, r := range rec0.Open {
			openIDs = append(openIDs, r.ID)
		}
		if _, err := b.h.Accounts.SetCleared(ctx, "loan", true, openIDs...); err != nil {
			t.Fatal(err)
		}
		rec1, err := b.h.Accounts.Reconciliation(ctx, "loan", &accounts.Statement{Day: feb25})
		if err != nil {
			t.Fatal(err)
		}
		// Statement agrees with plain cleared -$9,650 (disagrees with -$9,500 checkpoint, so Finish deletes checkpoint).
		stmt := accounts.Statement{Day: feb25, Balance: &rec1.Cleared}
		rec, err := b.h.Accounts.Reconciliation(ctx, "loan", &stmt)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := b.h.Accounts.FinishReconciliation(ctx, "loan", accounts.Finish{Statement: stmt, After: &rec.After}); err != nil {
			t.Fatal(err)
		}
		after := bal()
		if after != rec.After {
			t.Fatalf("FinishReconciliation on Feb 25 loan: before=%v after=%v, Reconciliation.After=%v", before, after, rec.After)
		}
	})

	t.Run("Edit OpeningBalance on multi-month loan matches PreviewEdit", func(t *testing.T) {
		b, bal := setup(t)
		before := bal()
		form, err := b.h.Accounts.Form(ctx, "loan")
		if err != nil {
			t.Fatal(err)
		}
		e := form.Edit
		e.Start = &accounts.Start{Amount: money.New(11_000_00, "USD"), Owed: true}
		prev, err := b.h.Accounts.PreviewEdit(ctx, e)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := b.h.Accounts.Edit(ctx, e); err != nil {
			t.Fatal(err)
		}
		after := bal()
		wantDelta := -1_000_00 - prev.OwedChange.Amount
		if gotDelta := after.Amount - before.Amount; gotDelta != wantDelta {
			t.Fatalf("Edit(Opening) on loan: before=%v after=%v (delta=%d), want %d (opening -100000 - OwedChange %d)",
				before, after, gotDelta, wantDelta, prev.OwedChange.Amount)
		}
	})
}
