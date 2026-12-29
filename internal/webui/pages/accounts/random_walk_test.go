// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package accounts_test

import (
	"context"
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Duplicate document refs on a damaged/synced account and an institution whose ID matches another
// account's bank name key must never emit duplicate list keys or break their drawers.
func TestDuplicateDocRefsAndBankKeysDoNotBreakDrawers(t *testing.T) {
	t.Run("duplicate DocRefs on account", func(t *testing.T) {
		chk := checking()
		chk.DocRefs = []domain.AccountDocRef{
			{ArtifactID: "doc-dup", Label: "Policy v1", AttachedAt: noon(2)},
			{ArtifactID: "doc-dup", Label: "Policy v2", AttachedAt: noon(5)},
		}
		app, api := household(t, chk)
		kerneltest.Seed(t, app.Fixture, kernel.Artifacts, domain.Artifact{ID: "doc-dup", Name: "policy.pdf", Kind: "document", MIME: "application/pdf", Size: 10})
		docs, err := api.Documents(t.Context(), "checking")
		if err != nil {
			t.Fatal(err)
		}
		if len(docs.Rows) != 1 {
			t.Fatalf("Documents returned %d rows with duplicate FileID: %+v", len(docs.Rows), docs.Rows)
		}
		s := open(t, app, api, "/accounts?open=checking")
		s.WaitFor("drawer opened", has(s, "Everyday Checking"))
	})

	t.Run("institution ID colliding with synthetic bank key", func(t *testing.T) {
		chk := checking()
		chk.InstitutionID = ""
		chk.Institution = "Ally"
		app, api := household(t, chk)
		kerneltest.Seed(t, app.Fixture, kernel.Institutions, domain.Institution{ID: "bank:ally", Name: "Chase"})
		banks, err := api.Institutions(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		seen := map[string]bool{}
		for _, row := range banks.Rows {
			if seen[row.Key] {
				t.Fatalf("Institutions emitted duplicate key %q in %+v", row.Key, banks.Rows)
			}
			seen[row.Key] = true
		}
		s := open(t, app, api, "/accounts?open=banks")
		s.WaitFor("banks drawer opened", has(s, "Chase", "Ally"))
	})
}

// TestRandomWalkGarbageAndRights walks random accounts commands with half-senseless arguments as
// owner, member, and viewer, checking after every step that:
//   - refused commands change nothing in the store,
//   - viewers cannot mutate household records (only SetMemberDefault is allowed),
//   - accepted commands undo back to the exact prior store,
//   - the page and open drawers render without errors and with unique keys in every list.
func TestRandomWalkGarbageAndRights(t *testing.T) {
	ctx := t.Context()
	for seed := range uint64(3) {
		rng := rand.New(rand.NewPCG(seed+9001, seed+42))
		app, api := household(t, checking(), savings(), sapphire())
		kerneltest.Seed(t, app.Fixture, kernel.Members,
			domain.Member{ID: "member-owner", Name: "Owner", Role: domain.RoleOwner},
			domain.Member{ID: "member-admin", Name: "Member", Role: domain.RoleAdmin},
			domain.Member{ID: "member-viewer", Name: "Viewer", Role: domain.RoleViewer},
		)
		kerneltest.Seed(t, app.Fixture, kernel.Transactions,
			domain.Transaction{ID: "t1", AccountID: "checking", Date: day(4), Amount: usd(-25_00), Desc: "Groceries"},
			domain.Transaction{ID: "t2", AccountID: "sapphire", Date: day(6), Amount: usd(-40_00), Desc: "Dinner"},
		)

		accepted, refused, viewerRefused := 0, 0, 0
		for step := range 45 {
			role := []domain.MemberRole{domain.RoleOwner, domain.RoleAdmin, domain.RoleViewer}[rng.IntN(3)]
			app.Identity.Become(role)
			before := app.Store.Dump()

			cmdName, ownOnly, receipt, err := runRandomAccountCommand(ctx, api, rng, step)
			if role == domain.RoleViewer && !ownOnly {
				if !errors.Is(err, kernel.ErrForbidden) {
					t.Fatalf("seed %d step %d (%s) as viewer: got err=%v, want ErrForbidden", seed, step, cmdName, err)
				}
				viewerRefused++
			}
			if err != nil {
				refused++
				if !reflect.DeepEqual(app.Store.Dump(), before) {
					t.Fatalf("seed %d step %d (%s, role=%s) refused (%v) but mutated store", seed, step, cmdName, role, err)
				}
				continue
			}
			accepted++
			// Check every query and unique keys after the accepted mutation.
			assertUniqueKeysAndViews(t, ctx, api, seed, step, cmdName)

			// Verify exact Undo back to before, then Redo (or leave undone half the time).
			if receipt.Changed() {
				if _, uerr := app.Kernel.Undo(ctx, receipt); uerr != nil {
					t.Fatalf("seed %d step %d (%s) Undo failed: %v", seed, step, cmdName, uerr)
				}
				if !reflect.DeepEqual(app.Store.Dump(), before) {
					t.Fatalf("seed %d step %d (%s) Undo did not restore store bit-for-bit", seed, step, cmdName)
				}
				// Re-apply half the time so the household evolves across the walk.
				if rng.IntN(2) == 0 {
					_, _, _, _ = runRandomAccountCommand(ctx, api, rng, step+1000)
				}
			}
		}
		// After the walk, open the real page and key drawers as both owner and viewer.
		for _, role := range []domain.MemberRole{domain.RoleOwner, domain.RoleViewer} {
			app.Identity.Become(role)
			for _, addr := range []string{"/accounts", "/accounts?open=checking", "/accounts?open=groups", "/accounts?open=banks", "/accounts?open=spare", "/accounts?open=confirm"} {
				s := open(t, app, api, addr)
				s.WaitFor("page rendered", func() bool { return strings.Contains(s.Text(), "Accounts") })
			}
		}
		if accepted == 0 || refused == 0 || viewerRefused == 0 {
			t.Fatalf("seed %d poor coverage: accepted=%d refused=%d viewerRefused=%d", seed, accepted, refused, viewerRefused)
		}
	}
}

func runRandomAccountCommand(ctx context.Context, api accounts.API, rng *rand.Rand, step int) (name string, ownOnly bool, receipt kernel.Receipt, err error) {
	ids := []string{"checking", "savings", "sapphire", "missing", "", "<b>x</b>"}
	pickID := func() string { return ids[rng.IntN(len(ids))] }
	garbageText := func() string {
		pool := []string{"", "   ", "Normal", "=1+1", "<script>alert(1)</script>", "\u202eRTL", "🏦💳", strings.Repeat("x", 5000)}
		return pool[rng.IntN(len(pool))]
	}
	pickAmount := func() money.Money {
		cur := []string{"USD", "EUR", "", "XXX"}[rng.IntN(4)]
		vals := []int64{0, 1, -1, 50_00, -50_00, money.MaxMinor, money.MaxMinor + 1, math.MinInt64, math.MaxInt64}
		return money.New(vals[rng.IntN(len(vals))], cur)
	}
	pickDay := func() time.Time {
		days := []time.Time{{}, day(5), day(18), day(25), time.Date(1, 1, 2, 0, 0, 0, 0, time.UTC), time.Date(9999, 12, 31, 0, 0, 0, 0, time.UTC)}
		return days[rng.IntN(len(days))]
	}
	switch rng.IntN(16) {
	case 0:
		d := accounts.Draft{ID: fmt.Sprintf("acc-%d", step), Name: garbageText(), Type: domain.TypeChecking, Currency: "USD"}
		if rng.IntN(2) == 0 {
			d.Start = &accounts.Start{Amount: pickAmount()}
		}
		receipt, err = api.Add(ctx, d)
		return "Add", false, receipt, err
	case 1:
		receipt, err = api.SetArchived(ctx, pickID(), rng.IntN(2) == 0)
		return "SetArchived", false, receipt, err
	case 2:
		receipt, err = api.ConfirmBalances(ctx, pickID())
		return "ConfirmBalances", false, receipt, err
	case 3:
		receipt, err = api.SetBalance(ctx, pickID(), accounts.BalanceUpdate{
			EntryID: fmt.Sprintf("bal-%d", step), Target: pickAmount(), Owed: rng.IntN(2) == 0, Day: pickDay(), Description: garbageText(),
		})
		return "SetBalance", false, receipt, err
	case 4:
		var tr accounts.Transferred
		tr, err = api.Transfer(ctx, accounts.Transfer{
			ID: fmt.Sprintf("tr-%d", step), FromAccountID: pickID(), ToAccountID: pickID(), Amount: pickAmount(), Day: pickDay(), Description: garbageText(),
		})
		return "Transfer", false, tr.Receipt, err
	case 5:
		b := pickAmount()
		receipt, err = api.KeepStatement(ctx, pickID(), accounts.Statement{Balance: &b, Owed: rng.IntN(2) == 0, Day: pickDay()})
		return "KeepStatement", false, receipt, err
	case 6:
		receipt, err = api.SetCleared(ctx, pickID(), rng.IntN(2) == 0, []string{"t1", "t2", "missing", ""}[rng.IntN(4)])
		return "SetCleared", false, receipt, err
	case 7:
		b := pickAmount()
		receipt, err = api.AdjustToStatement(ctx, pickID(), accounts.Adjustment{
			EntryID: fmt.Sprintf("adj-%d", step), Statement: accounts.Statement{Balance: &b, Day: pickDay()}, Difference: pickAmount(), Description: garbageText(),
		})
		return "AdjustToStatement", false, receipt, err
	case 8:
		b := pickAmount()
		var fin accounts.Finished
		fin, err = api.FinishReconciliation(ctx, pickID(), accounts.Finish{Statement: accounts.Statement{Balance: &b, Day: pickDay()}})
		return "FinishReconciliation", false, fin.Receipt, err
	case 9:
		receipt, err = api.AddGroup(ctx, accounts.GroupDraft{ID: fmt.Sprintf("grp-%d", step), Name: garbageText(), AccountIDs: []string{pickID()}})
		return "AddGroup", false, receipt, err
	case 10:
		receipt, err = api.AddInstitution(ctx, accounts.InstitutionDraft{ID: fmt.Sprintf("inst-%d", step), Name: garbageText(), SupportURL: garbageText()})
		return "AddInstitution", false, receipt, err
	case 11:
		receipt, err = api.AddSweepRule(ctx, accounts.SweepDraft{
			ID: fmt.Sprintf("sw-%d", step), FromAccountID: pickID(), ToAccountID: pickID(), Keep: pickAmount(), Cadence: accounts.EveryMonth,
		})
		return "AddSweepRule", false, receipt, err
	case 12:
		data := [][]byte{nil, []byte("<svg/>"), []byte("MZ\x90\x00"), []byte("%PDF-1.7\n"), []byte("\xef\xbb\xbf%PDF-1.7\n")}[rng.IntN(5)]
		receipt, err = api.AttachDocument(ctx, accounts.DocumentDraft{
			AccountID: pickID(), FileID: fmt.Sprintf("f-%d", step), Name: []string{"", "x.svg", "scan.pdf"}[rng.IntN(3)],
			MIME: []string{"", "image/svg+xml", "application/pdf"}[rng.IntN(3)], Data: data, Label: garbageText(), Renews: pickDay(),
		}, accounts.RenewalTask{Title: func(d string) string { return "Renew " + d }})
		return "AttachDocument", false, receipt, err
	case 13:
		receipt, err = api.SetHouseholdDefault(ctx, pickID())
		return "SetHouseholdDefault", false, receipt, err
	case 14:
		receipt, err = api.SetMemberDefault(ctx, pickID())
		return "SetMemberDefault", true, receipt, err
	default:
		receipt, err = api.SetGrouping(ctx, []accounts.Grouping{accounts.ByKind, accounts.ByBank, accounts.ByGroup, "bad"}[rng.IntN(4)])
		return "SetGrouping", true, receipt, err
	}
}

func assertUniqueKeysAndViews(t *testing.T, ctx context.Context, api accounts.API, seed uint64, step int, cmd string) {
	t.Helper()
	for _, by := range []accounts.Grouping{accounts.ByKind, accounts.ByBank, accounts.ByGroup} {
		pg, err := api.Page(ctx, accounts.View{By: by, Archived: true})
		if err != nil {
			t.Fatalf("seed %d step %d (%s) Page(%s) err=%v", seed, step, cmd, by, err)
		}
		seenConcern := map[string]bool{}
		for _, c := range pg.Concerns {
			k := string(c.Kind) + "|" + c.AccountID
			if seenConcern[k] {
				t.Fatalf("seed %d step %d (%s) duplicate concern key %q", seed, step, cmd, k)
			}
			seenConcern[k] = true
		}
		for _, side := range pg.Sides {
			seenGroup := map[string]bool{}
			for _, g := range side.Groups {
				if seenGroup[g.ID] {
					t.Fatalf("seed %d step %d (%s) duplicate group key %q in %s", seed, step, cmd, g.ID, by)
				}
				seenGroup[g.ID] = true
				seenRow := map[string]bool{}
				for _, r := range g.Rows {
					if seenRow[r.AccountID] {
						t.Fatalf("seed %d step %d (%s) duplicate row key %q", seed, step, cmd, r.AccountID)
					}
					seenRow[r.AccountID] = true
				}
			}
		}
	}
	if banks, err := api.Institutions(ctx); err == nil {
		seen := map[string]bool{}
		for _, b := range banks.Rows {
			if seen[b.Key] {
				t.Fatalf("seed %d step %d (%s) duplicate bank key %q", seed, step, cmd, b.Key)
			}
			seen[b.Key] = true
		}
	}
	if sw, err := api.Sweeps(ctx); err == nil {
		seen := map[string]bool{}
		for _, s := range sw.Suggestions {
			if seen[s.ID] {
				t.Fatalf("seed %d step %d (%s) duplicate sweep suggestion key %q", seed, step, cmd, s.ID)
			}
			seen[s.ID] = true
		}
	}
}
