// SPDX-License-Identifier: MIT

package apphost

import (
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/allocation"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

// openDecisions returns the amounts that wait, smallest first, and what Home says can be spent. Allocate says the same.
func openDecisions(t *testing.T, host *Host) ([]int64, int64) {
	t.Helper()
	plan, err := host.Allocation.Plan(t.Context(), allocation.Ask{})
	if err != nil {
		t.Fatal(err)
	}
	home, err := host.Dashboard.Page(t.Context(), dashboard.View{})
	if err != nil {
		t.Fatal(err)
	}
	if home.Spendable.Left.Amount != plan.Spendable {
		t.Errorf("Home says %v can be spent, Allocate %v", home.Spendable.Left.Amount, plan.Spendable)
	}
	var out []int64
	for _, w := range plan.Waiting {
		out = append(out, w.Amount.Amount)
	}
	slices.Sort(out)
	return out, plan.Spendable.Amount
}

func pay(t *testing.T, host *Host, id, to string, minor int64, day time.Time) accounts.Transferred {
	t.Helper()
	made, err := host.Accounts.Transfer(t.Context(), accounts.Transfer{ID: id, FromAccountID: "a-chk", ToAccountID: to, Amount: money.New(minor, "USD"), Day: day})
	if err != nil {
		t.Fatal(err)
	}
	return made
}

func TestATransferOfTheMorningCarriesNoLaterDecisionOut(t *testing.T) {
	for name, zone := range map[string]*time.Location{
		"far west": time.FixedZone("", -11*3600), "New York": time.FixedZone("", -4*3600), "London": time.UTC, "far east": time.FixedZone("", 14*3600),
	} {
		t.Run(name, func(t *testing.T) {
			now := time.Date(2026, time.April, 15, 9, 0, 0, 0, zone)
			today := time.Date(2026, time.April, 15, 0, 0, 0, 0, time.UTC)
			host := newMutableClockWaitingHost(t, func() time.Time { return now })
			morning := pay(t, host, "morning", "a-card", 200_00, today)
			now = now.Add(13 * time.Hour)
			shareToAccount(t, host, "sh", "a-chk", "a-card", 150_00)
			check := func(when string, wantOpen []int64, wantLeft int64) {
				t.Helper()
				if open, left := openDecisions(t, host); !slices.Equal(open, wantOpen) || left != wantLeft {
					t.Errorf("%s: %v wait and %d can be spent, want %v and %d", when, open, left, wantOpen, wantLeft)
				}
			}
			check("decided", []int64{150_00}, 1650_00)

			undone, err := host.Kernel.Undo(t.Context(), morning.Receipt)
			if err != nil {
				t.Fatal(err)
			}
			check("without the transfer", []int64{150_00}, 1850_00)
			if _, err := host.Kernel.Undo(t.Context(), undone); err != nil {
				t.Fatal(err)
			}
			check("with it again", []int64{150_00}, 1650_00)

			evening := pay(t, host, "evening", "a-card", 150_00, today)
			check("carried out", nil, 1650_00)
			if _, err := host.Kernel.Undo(t.Context(), evening.Receipt); err != nil {
				t.Fatal(err)
			}
			check("not carried out after all", []int64{150_00}, 1650_00)
		})
	}
}

func TestADecisionThatIsDoneStaysDone(t *testing.T) {
	now := time.Date(2026, time.April, 15, 18, 0, 0, 0, time.FixedZone("", -4*3600))
	host := newArchivedWaitingHost(t, now)
	shareToAccount(t, host, "s1", "a-chk", "a-card", 60_00)
	shareToAccount(t, host, "s2", "a-chk", "a-card", 40_00)
	pay(t, host, "t", "a-card", 100_00, time.Time{})
	if open, _ := openDecisions(t, host); len(open) != 0 {
		t.Fatalf("%v still wait", open)
	}
	shareToAccount(t, host, "s3", "a-chk", "a-card", 100_00)
	if open, _ := openDecisions(t, host); !slices.Equal(open, []int64{100_00}) {
		t.Errorf("%v wait, want only the new one", open)
	}
}

// A payment that was typed in is found again in a file. The one that stays was there when somebody decided.
func TestMergingCopiesKeepsWhatADecisionKnew(t *testing.T) {
	f, api := withCopies(t, domain.Account{}, typedIn("typed", 10), fromFile("filed", 10))
	kerneltest.Seed(t, f, kernel.Earmarks, domain.Earmark{ID: "e", FromID: "sav", DestinationID: "chk", Amount: money.New(12_00, "USD"),
		Currency: "USD", CreatedAt: inMarch(10), KnownTxnIDs: []string{"typed", "filed", "other"}})
	_, receipt := mergeCopies(t, api, "typed")
	for _, e := range kerneltest.All(t, f, kernel.Earmarks) {
		for _, id := range e.KnownTxnIDs {
			if _, there := find(kerneltest.All(t, f, kernel.Transactions), id); !there && id != "other" {
				t.Errorf("the decision knows of %s, which is gone", id)
			}
		}
		if len(e.KnownTxnIDs) != 2 {
			t.Errorf("the decision knows of %v", e.KnownTxnIDs)
		}
	}
	if _, err := f.Kernel.Undo(t.Context(), receipt); err != nil {
		t.Fatal(err)
	}
	if e := kerneltest.All(t, f, kernel.Earmarks)[0]; len(e.KnownTxnIDs) != 3 {
		t.Errorf("after the undo it knows of %v", e.KnownTxnIDs)
	}
}

func find(all []domain.Transaction, id string) (domain.Transaction, bool) {
	at := slices.IndexFunc(all, func(t domain.Transaction) bool { return t.ID == id })
	if at < 0 {
		return domain.Transaction{}, false
	}
	return all[at], true
}
