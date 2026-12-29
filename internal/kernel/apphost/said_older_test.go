// SPDX-License-Identifier: MIT

package apphost_test

import (
	"fmt"
	"math/rand/v2"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
)

// formerly works out by hand what the version before gave a day whose balance was said: that balance, and what was typed
// for the day beyond what there was when somebody said it, whichever entries that is.
func (e *c52Env) formerly(s domain.SaidBalance) int64 {
	typed := int64(0)
	for _, row := range e.app.Transactions() {
		arrived := row.Source == domain.TxnSourceImported || row.Source == domain.TxnSourceScanned
		if row.AccountID == "a" && !arrived && !row.IsBalanceCheckpoint() && row.Date.Day() == s.Day.Day() {
			typed += row.Amount.Amount
		}
	}
	return s.Minor + typed - *s.Entered
}

// throughAnOlderDevice stores Checking as a device with an earlier version writes it back: without the entries that were
// known when a balance was said, or without everything that was said. The corrections are entries, and stay.
func (e *c52Env) throughAnOlderDevice(all bool) {
	e.t.Helper()
	account := e.account("a")
	said := account.SaidBalances
	account.SaidBalances = nil
	for _, s := range said {
		if s.KnownTxnIDs = nil; !all {
			account.SaidBalances = append(account.SaidBalances, s)
		}
	}
	if err := e.app.Store().PutAccount(account); err != nil {
		e.t.Fatal(err)
	}
	if err := e.app.AfterReversal(); err != nil {
		e.t.Fatal(err)
	}
}

// elsewhere enters something that has nothing to do with Checking.
func (e *c52Env) elsewhere(id string) {
	e.now = e.now.Add(time.Minute)
	e.done(e.host.Transactions.Add(e.ctx, transactions.Draft{ID: id, AccountID: "sav", Day: sept(5), Payee: "Store", CategoryID: "food", Amount: c52Money(1000, "USD")}))
}

func (e *c52Env) everyDay() (out [30]int64) {
	for i := range out {
		out[i] = e.heldOn(i + 1)
	}
	return out
}

// closeStep does something at random to Checking within the last three days, mostly about today. Only a balance that is said for
// today has to know what was typed before it.
func (e *c52Env) closeStep(random *rand.Rand, i int) string {
	e.t.Helper()
	day, amount := 28+min(random.IntN(5), 2), int64(1+random.IntN(90_00))
	var typed []domain.Transaction
	for _, row := range e.app.Transactions() {
		if row.AccountID == "a" && !row.IsBalanceCheckpoint() {
			typed = append(typed, row)
		}
	}
	switch what := random.IntN(10); {
	case what < 2:
		e.saysOf(29+min(random.IntN(4), 1), int64(random.IntN(9000_00)))
		return "set"
	case what < 6 || len(typed) == 0:
		e.done(e.host.Transactions.Add(e.ctx, transactions.Draft{ID: fmt.Sprint("typed", i), AccountID: "a", Day: sept(day), Payee: "Store", CategoryID: "food", Amount: c52Money(amount, "USD")}))
		return fmt.Sprint("type ", day)
	case what < 9:
		e.done(e.edited(typed[random.IntN(len(typed))].ID, day, amount))
		return fmt.Sprint("change to ", day)
	default:
		e.done(e.host.Transactions.Remove(e.ctx, []transactions.Ref{e.refOf(typed[random.IntN(len(typed))].ID)}))
		return "delete"
	}
}

// A device with an earlier version drops which entries a balance knew. From then on each of those days has what that
// version gave it, never anything else: the balance that was said while nobody touches what it knew, and otherwise the
// same as if this version had never been there. Losing the list changes no day by itself unless one of the known entries
// had changed before.
func TestWithoutTheEntriesItKnewABalanceIsNoWorseThanBefore(t *testing.T) {
	compared, changed, kept := 0, 0, 0
	for seed := range uint64(120) {
		random := rand.New(rand.NewPCG(seed, 911))
		e := joinHome(t)
		drop := 4 + random.IntN(8)
		for i := range 16 {
			e.now = e.now.Add(time.Minute)
			if i == drop {
				before := e.everyDay()
				same := true
				for _, s := range e.account("a").SaidBalances {
					same = same && (s.Entered == nil || e.heldOn(s.Day.Day()) == e.formerly(s))
				}
				e.throughAnOlderDevice(false)
				if e.everyDay() != before {
					t.Fatalf("seed %d: losing the list changed a balance", seed)
				}
				e.elsewhere("elsewhere")
				if same && e.everyDay() != before {
					t.Fatalf("seed %d: the next entry of another account changed a balance", seed)
				} else if same {
					kept++
				}
			}
			what := e.closeStep(random, i)
			if i < drop {
				continue
			}
			for _, s := range e.account("a").SaidBalances {
				if s.Entered == nil || len(s.KnownTxnIDs) > 0 {
					continue
				}
				compared++
				got, want := e.heldOn(s.Day.Day()), e.formerly(s)
				if got != want {
					t.Fatalf("seed %d, %d %s: Checking held %d on %s, and the version before said %d", seed, i, what, got, s.Day.Format("Jan 2"), want)
				}
				if got != s.Minor {
					changed++
				}
			}
		}
	}
	t.Logf("compared %d, with another balance than was said %d, unchanged when the list went %d", compared, changed, kept)
	if compared < 150 || changed < 120 || kept < 70 {
		t.Error("the households are too much alike")
	}
}

// The first version with said balances did not know them at all and dropped them. The corrections stay, and each holds
// the balance that its day had, whatever is entered for a day before.
func TestWithoutWhatWasSaidTheCorrectionsHoldTheirDays(t *testing.T) {
	held := 0
	for seed := range uint64(30) {
		random := rand.New(rand.NewPCG(seed, 912))
		e, files := joinHome(t), map[string]bool{}
		for i := range 5 + random.IntN(7) {
			e.now = e.now.Add(time.Minute)
			e.saidStep(random, i, files)
		}
		before := e.everyDay()
		e.throughAnOlderDevice(true)
		e.elsewhere("elsewhere")
		if e.everyDay() != before {
			t.Fatalf("seed %d: a balance is another one", seed)
		}
		days := map[int]int64{}
		for _, row := range e.corrections() {
			days[row.Date.Day()] = before[row.Date.Day()-1]
		}
		first := 31
		for day := range days {
			first = min(first, day)
		}
		if first < 2 || first > 30 {
			continue
		}
		e.now = e.now.Add(time.Minute)
		e.done(e.host.Transactions.Add(e.ctx, transactions.Draft{ID: "late", AccountID: "a", Day: sept(1 + random.IntN(first-1)), Payee: "Store", CategoryID: "food", Amount: c52Money(77_00, "USD")}))
		e.heldAll(fmt.Sprint("seed ", seed, ", after an entry for an earlier day"), days)
		held += len(days)
	}
	if held < 20 {
		t.Errorf("only %d days were held", held)
	}
}
