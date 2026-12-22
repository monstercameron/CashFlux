// SPDX-License-Identifier: MIT

package worksheet

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/provisional"
)

func d(y int, m time.Month, day int) time.Time {
	return time.Date(y, m, day, 0, 0, 0, 0, time.UTC)
}

var (
	julyStart = d(2026, time.July, 1)
	julyEnd   = d(2026, time.August, 1)
)

func chk(openingMinor int64) domain.Account {
	return domain.Account{
		ID: "chk", Name: "SCCU Checkings", Class: domain.ClassAsset, Type: domain.TypeChecking,
		Currency: "USD", OpeningBalance: money.New(openingMinor, "USD"),
	}
}

func row(id string, minor int64, day int) domain.Transaction {
	return domain.Transaction{ID: id, AccountID: "chk", Desc: id,
		Amount: money.New(minor, "USD"), Date: d(2026, time.July, day)}
}

// C690's acceptance case: July checking, opening $3,210.20, closing $4,493.95.
// The worksheet's job is to show the arithmetic that gets from one to the other
// and land on zero left over.
func TestJulyCheckingAddsUp(t *testing.T) {
	acc := chk(321020)
	txns := []domain.Transaction{
		row("salary", 500000, 3),
		row("rent", -220000, 5),
		row("groceries", -151625, 12),
	}

	r := Build([]domain.Account{acc}, txns, julyStart, julyEnd)
	l := r.Lines[0]

	if l.Opening != 321020 {
		t.Errorf("Opening = %d, want 321020", l.Opening)
	}
	if l.In != 500000 {
		t.Errorf("In = %d, want 500000", l.In)
	}
	if l.Out != 371625 {
		t.Errorf("Out = %d, want 371625", l.Out)
	}
	if l.Computed != 449395 {
		t.Errorf("Computed = %d, want the statement's 449395", l.Computed)
	}
}

// The computed closing must equal what the rest of the app would say the balance
// is. A worksheet that disagrees with the account card is a third opinion, which
// is worse than the two that already disagreed.
func TestComputedClosingMatchesTheLedger(t *testing.T) {
	acc := chk(321020)
	txns := []domain.Transaction{
		row("salary", 500000, 3),
		row("rent", -220000, 5),
		row("sweep", -50000, 20),
	}
	txns[2].TransferAccountID = "sav"

	l := Build([]domain.Account{acc}, txns, julyStart, julyEnd).Lines[0]
	bal, err := ledger.Balance(acc, txns)
	if err != nil {
		t.Fatalf("Balance: %v", err)
	}
	if l.Computed != bal.Amount {
		t.Errorf("worksheet says %d, the ledger says %d", l.Computed, bal.Amount)
	}
}

// Transfers are their own term. Folding them into income or spending is the
// mistake this whole line of work started from.
func TestTransfersAreTheirOwnTerm(t *testing.T) {
	acc := chk(100000)
	out := row("sweep-out", -50000, 10)
	out.TransferAccountID = "sav"
	in := row("sweep-in", 20000, 12)
	in.TransferAccountID = "sav"

	l := Build([]domain.Account{acc}, []domain.Transaction{out, in}, julyStart, julyEnd).Lines[0]
	if l.In != 0 || l.Out != 0 {
		t.Errorf("In/Out = %d/%d, want transfers kept out of both", l.In, l.Out)
	}
	if l.Transfers != -30000 {
		t.Errorf("Transfers = %d, want -30000 net", l.Transfers)
	}
	if l.Computed != 70000 {
		t.Errorf("Computed = %d, want 70000 — transfers still move the balance", l.Computed)
	}
}

// Checkpoints are their own term too: absent from every report, present in the
// balance, and therefore the usual answer to "why does my balance not match my
// spending".
func TestCheckpointsAreTheirOwnTerm(t *testing.T) {
	acc := chk(100000)
	cp, ok := provisional.New("cp", "chk", "Balance checkpoint", 0, 25000, "USD",
		d(2026, time.July, 20), d(2026, time.July, 20))
	if !ok {
		t.Fatal("fixture produced no checkpoint")
	}
	spend := row("groceries", -4000, 3)

	l := Build([]domain.Account{acc}, []domain.Transaction{cp, spend}, julyStart, julyEnd).Lines[0]
	if l.Checkpoints != 25000 {
		t.Errorf("Checkpoints = %d, want 25000", l.Checkpoints)
	}
	if l.In != 0 {
		t.Errorf("In = %d — a checkpoint was counted as income", l.In)
	}
	if l.Computed != 121000 {
		t.Errorf("Computed = %d, want 121000", l.Computed)
	}
}

// Everything before the period is opening balance, whatever it was; everything
// after is somebody else's period.
func TestOnlyThePeriodCountsAsMovement(t *testing.T) {
	acc := chk(0)
	txns := []domain.Transaction{
		{ID: "june", AccountID: "chk", Desc: "june", Amount: money.New(10000, "USD"), Date: d(2026, time.June, 20)},
		row("july", 5000, 10),
		{ID: "aug", AccountID: "chk", Desc: "aug", Amount: money.New(99999, "USD"), Date: d(2026, time.August, 2)},
	}
	l := Build([]domain.Account{acc}, txns, julyStart, julyEnd).Lines[0]
	if l.Opening != 10000 {
		t.Errorf("Opening = %d, want June folded into it", l.Opening)
	}
	if l.In != 5000 {
		t.Errorf("In = %d, want only July's movement", l.In)
	}
	if l.Computed != 15000 {
		t.Errorf("Computed = %d, want August left out", l.Computed)
	}
}

// A debt's line reads the way the account card and the reconcile dialog read it,
// whichever sign the account happens to store — otherwise the worksheet is a
// fourth convention in an app that already had two.
func TestALiabilityLineReadsInTheStatedConvention(t *testing.T) {
	for _, openingStored := range []int64{50000, -50000} {
		card := domain.Account{
			ID: "chk", Name: "Card", Class: domain.ClassLiability, Type: domain.TypeCreditCard,
			Currency: "USD", OpeningBalance: money.New(openingStored, "USD"),
		}
		// A $200 purchase, in whichever sign this account stores debt.
		purchase := row("purchase", 20000, 5)
		if openingStored < 0 {
			purchase.Amount = money.New(-20000, "USD")
		}

		l := Build([]domain.Account{card}, []domain.Transaction{purchase}, julyStart, julyEnd).Lines[0]
		if l.Opening != -50000 {
			t.Errorf("opening stored %d: Opening = %d, want -50000 owed", openingStored, l.Opening)
		}
		if l.Computed != -70000 {
			t.Errorf("opening stored %d: Computed = %d, want -70000 owed", openingStored, l.Computed)
		}
	}
}

func TestAccountsWithNoActivityStillGetALine(t *testing.T) {
	acc := chk(321020)
	r := Build([]domain.Account{acc}, nil, julyStart, julyEnd)
	if len(r.Lines) != 1 {
		t.Fatalf("got %d lines, want one per account", len(r.Lines))
	}
	if r.Lines[0].Computed != 321020 {
		t.Errorf("Computed = %d, want the opening balance unchanged", r.Lines[0].Computed)
	}
}

// One account's transactions must never leak into another's line.
func TestAccountsAreKeptApart(t *testing.T) {
	a := chk(0)
	b := domain.Account{ID: "sav", Name: "Savings", Class: domain.ClassAsset,
		Type: domain.TypeSavings, Currency: "USD", OpeningBalance: money.New(0, "USD")}
	txns := []domain.Transaction{
		row("chk-pay", 10000, 3),
		{ID: "sav-int", AccountID: "sav", Desc: "interest", Amount: money.New(500, "USD"), Date: d(2026, time.July, 9)},
	}
	r := Build([]domain.Account{a, b}, txns, julyStart, julyEnd)
	if r.Lines[0].In != 10000 || r.Lines[1].In != 500 {
		t.Errorf("in = %d / %d, want 10000 and 500", r.Lines[0].In, r.Lines[1].In)
	}
}
