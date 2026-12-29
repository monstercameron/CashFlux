// SPDX-License-Identifier: MIT

package accounts_test

import (
	"context"
	"errors"
	"math"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

// change runs a command that rewrites one entry, and returns its place in the history.
func change(t *testing.T, f *kerneltest.Fixture, id string, edit func(*domain.Transaction)) (kernel.Receipt, error) {
	t.Helper()
	return f.Kernel.Do(t.Context(), kernel.Command{Name: "test.change", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		if edit == nil {
			_, err := kernel.Delete(tx, kernel.Transactions, id)
			return err
		}
		row, err := kernel.Require(tx, kernel.Transactions, id)
		if err != nil {
			return err
		}
		edit(&row)
		return kernel.Put(tx, kernel.Transactions, row)
	}})
}

func matchOf(on int, minor int64) domain.Reconciliation {
	return domain.Reconciliation{StatementDate: day(on), StatementBalance: usd(minor), At: day(on + 1)}
}

func ticked(on int) func(*domain.Transaction) {
	return func(t *domain.Transaction) { *t = t.MarkCleared(true, day(on)) }
}

// When neither answer is possible the question names what is in the way, and the step it asks for
// leads out: the debt can be converted after it.
func TestEveryDeadEndHasAWayOut(t *testing.T) {
	undoMatches := func(t *testing.T, f *kerneltest.Fixture, api accounts.API, until time.Time) {
		for {
			matches := record(t, f, kernel.Accounts, "card").Reconciliations
			last := matches[len(matches)-1].Through()
			if _, err := api.ReopenReconciliation(t.Context(), "card", last); err != nil {
				t.Fatal(err)
			}
			if last.Equal(until) {
				return
			}
		}
	}
	for name, tt := range map[string]struct {
		converted bool // before the rows come in from another device
		rows      []domain.Transaction
		matches   []domain.Reconciliation
		code      string
		statement time.Time
		step      func(*testing.T, *kerneltest.Fixture, accounts.API)
		left      int // matches that stay
	}{
		"an entry that came in late and was then matched": {
			converted: true,
			rows:      []domain.Transaction{expense("late", 10, 50_00, ticked(11))},
			matches:   []domain.Reconciliation{matchOf(5, -1000_00), matchOf(15, -1050_00), matchOf(20, -1050_00)},
			code:      accounts.ProblemDebtStatement, statement: day(15), left: 1,
			step: func(t *testing.T, f *kerneltest.Fixture, api accounts.API) { undoMatches(t, f, api, day(15)) },
		},
		"a first conversion with an entry that has the one sign already": {
			rows: []domain.Transaction{expense("moved", 3, 50_00, ticked(4), func(t *domain.Transaction) {
				t.DebtMark = &domain.DebtMark{ID: "moved", Read: domain.DebtNew}
			}), expense("typed", 6, 20_00)},
			matches: []domain.Reconciliation{matchOf(5, -950_00)},
			code:    accounts.ProblemDebtStatement, statement: day(5),
			step: func(t *testing.T, f *kerneltest.Fixture, api accounts.API) { undoMatches(t, f, api, day(5)) },
		},
		"an amount that is too large": {
			rows: []domain.Transaction{expense("huge", 3, 0, func(t *domain.Transaction) {
				t.Amount, t.Source = usd(math.MinInt64), domain.TxnSourceScanned
			})},
			code: accounts.ProblemDebtRange,
			step: func(t *testing.T, f *kerneltest.Fixture, _ accounts.API) {
				if _, err := change(t, f, "huge", func(t *domain.Transaction) { t.Amount = usd(12_00) }); err != nil {
					t.Fatal(err)
				}
			},
		},
		"an entry in another currency": {
			rows: []domain.Transaction{expense("euro", 3, 0, func(t *domain.Transaction) { t.Amount = money.New(-7_00, "EUR") })},
			code: accounts.ProblemDebtCurrency,
			step: func(t *testing.T, f *kerneltest.Fixture, _ accounts.API) {
				if _, err := change(t, f, "euro", nil); err != nil {
					t.Fatal(err)
				}
			},
		},
	} {
		t.Run(name, func(t *testing.T) {
			f, api := oldCard(t)
			if tt.converted {
				if _, err := api.RepairDebt(t.Context(), "card", accounts.DebtRepair{Copy: "c"}); err != nil {
					t.Fatal(err)
				}
			}
			kerneltest.Seed(t, f, kernel.Transactions, tt.rows...)
			card := record(t, f, kernel.Accounts, "card")
			card.Reconciliations = tt.matches
			kerneltest.Seed(t, f, kernel.Accounts, card)

			row := repairs(t, api)["card"]
			if row.State != accounts.DebtAsks || row.Shown != nil || row.Typed != nil {
				t.Fatalf("this is no dead end: %+v", row)
			}
			if row.Question != tt.code || !row.Statement.Equal(tt.statement) {
				t.Errorf("the question is %s about %v", row.Question, row.Statement)
			}
			for _, reading := range []accounts.DebtReading{accounts.DebtUndecided, accounts.DebtAsShown, accounts.DebtAsTyped} {
				_, err := api.RepairDebt(t.Context(), "card", accounts.DebtRepair{Copy: "c", Reading: reading})
				if !slices.Equal(problemCodes(t, err), []string{"reading=" + tt.code}) {
					t.Errorf("%q: %v", reading, err)
				}
				var refused *kernel.InvalidError
				if tt.code == accounts.ProblemDebtStatement && errors.As(err, &refused) && !slices.Equal(refused.Problems[0].Args, []any{"Old card", tt.statement}) {
					t.Errorf("%q names %v", reading, refused.Problems[0].Args)
				}
			}

			tt.step(t, f, api)
			answer := accounts.DebtUndecided
			if row := repairs(t, api)["card"]; row.State == accounts.DebtAsks {
				if row.Shown == nil {
					t.Fatalf("the step does not lead out: %+v", row)
				}
				answer = accounts.DebtAsShown
			}
			if _, err := api.RepairDebt(t.Context(), "card", accounts.DebtRepair{Copy: "c", Reading: answer}); err != nil {
				t.Fatalf("the step does not lead out: %v", err)
			}
			if row := repairs(t, api)["card"]; row.State != accounts.DebtDone {
				t.Errorf("not done: %+v", row)
			}
			if left := record(t, f, kernel.Accounts, "card").Reconciliations; len(left) != tt.left {
				t.Errorf("the matches that are left: %+v", left)
			}
		})
	}
}

// What was changed before the conversion is not taken back through the history afterwards: the old
// values have the old sign. Where the conversion changed the entry as well it goes back with it. Where it did
// not, the entry would come back as it was, and that is refused.
func TestHistoryFromBeforeTheConversion(t *testing.T) {
	to := func(account string) func(*domain.Transaction) {
		return func(t *domain.Transaction) { t.AccountID = account }
	}
	for name, tt := range map[string]struct {
		edit func(*domain.Transaction)
		on   string // the account it is on before the edit
		want string
	}{
		"the amount":         {edit: func(t *domain.Transaction) { t.Amount = usd(-90_00) }, on: "card"},
		"moved to the debt":  {edit: to("card"), on: "bank"},
		"moved off the debt": {edit: to("bank"), on: "card", want: accounts.ProblemDebtRestore},
		"deleted":            {edit: nil, on: "card", want: accounts.ProblemDebtRestore},
	} {
		t.Run(name, func(t *testing.T) {
			f, api := oldCard(t, expense("shop", 3, 50_00, onAccount(tt.on)), expense("other", 4, 10_00))
			// An earlier version let entries leave such a debt.
			card := record(t, f, kernel.Accounts, "card")
			card.LiabilitySign = domain.LiabilityNegativeOwed
			kerneltest.Seed(t, f, kernel.Accounts, card)
			receipt, err := change(t, f, "shop", tt.edit)
			if err != nil {
				t.Fatal(err)
			}
			card.LiabilitySign = domain.LiabilityPositiveOwed
			kerneltest.Seed(t, f, kernel.Accounts, card)
			f.Clock.Set(f.Clock.Now().Add(time.Hour))
			if _, err := api.RepairDebt(t.Context(), "card", accounts.DebtRepair{Copy: "c"}); err != nil {
				t.Fatal(err)
			}
			before := f.Store.Dump()
			if tt.want == "" {
				if _, err := f.Kernel.Reverse(t.Context(), receipt.EntryID, agreed); err != nil {
					t.Fatal(err)
				}
				if shop, card := record(t, f, kernel.Transactions, "shop"), record(t, f, kernel.Accounts, "card"); shop.AccountID != tt.on || shop.Amount != usd(-50_00) ||
					shop.DebtMark != nil || card.DebtRepair != nil || card.LiabilitySign != domain.LiabilityPositiveOwed {
					t.Errorf("it is not as it was: %+v on %+v", shop, card)
				}
				return
			}
			if _, err := f.Kernel.Reverse(t.Context(), receipt.EntryID, agreed); !slices.Equal(problemCodes(t, err), []string{"=" + tt.want}) {
				t.Errorf("undone from the history: %v", err)
			}
			if _, err := f.Kernel.Undo(t.Context(), receipt); err == nil {
				t.Error("undone right away")
			}
			if after := f.Store.Dump(); !reflect.DeepEqual(after, before) {
				t.Error("a refused undo changed something")
			}
		})
	}
}

func agreed(*kernel.Tx, kernel.Reversal) error { return nil }

// Entries that came in late have the old sign until they are converted. Deleting one and taking that
// back is no way around the conversion, so it is allowed. The same goes for what was changed after it.
func TestHistoryFromAfterTheConversion(t *testing.T) {
	f, api := oldCard(t, expense("shop", 3, 50_00))
	if _, err := api.RepairDebt(t.Context(), "card", accounts.DebtRepair{Copy: "c"}); err != nil {
		t.Fatal(err)
	}
	f.Clock.Set(f.Clock.Now().Add(time.Hour))
	kerneltest.Seed(t, f, kernel.Transactions, expense("late", 5, 7_00, func(t *domain.Transaction) { t.Source = "" }))
	for _, id := range []string{"shop", "late"} {
		was := record(t, f, kernel.Transactions, id)
		receipt, err := change(t, f, id, nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.Kernel.Reverse(context.Background(), receipt.EntryID, agreed); err != nil {
			t.Errorf("%s: %v", id, err)
		}
		if got := record(t, f, kernel.Transactions, id); got.Amount != was.Amount || (got.DebtMark == nil) != (was.DebtMark == nil) {
			t.Errorf("%s came back as %+v", id, got)
		}
	}
	if row := repairs(t, api)["card"]; row.State != accounts.DebtAsks || len(row.Open) != 1 {
		t.Errorf("the late entry is not asked about: %+v", row)
	}
}

// What decides is when the record itself went, and not what happened to others: a recorded balance and an entry that
// went before the conversion would come back with the old sign, and those that went after it have been converted.
func TestWhatWentBeforeTheConversionDoesNotComeBack(t *testing.T) {
	start := domain.BalanceSnapshot{ID: "start", AccountID: "card", BalanceMinor: 1000_00, Currency: "USD", AsOf: day(1)}
	remove := map[string]func(*kernel.Tx) error{
		"an entry":  func(tx *kernel.Tx) error { _, err := kernel.Delete(tx, kernel.Transactions, "shop"); return err },
		"a balance": func(tx *kernel.Tx) error { _, err := kernel.Delete(tx, kernel.BalanceSnapshots, "start"); return err },
	}
	for name, plan := range remove {
		for _, first := range []bool{true, false} { // removed first, or converted first
			f, api := oldCard(t, expense("shop", 3, 50_00), expense("other", 4, 10_00))
			kerneltest.Seed(t, f, kernel.BalanceSnapshots, start)
			var gone kernel.Receipt
			steps := []func() error{
				func() (err error) {
					gone, err = f.Kernel.Do(t.Context(), kernel.Command{Name: "test.remove", Needs: kernel.EditRecords, Plan: plan})
					return err
				},
				func() error {
					_, err := api.RepairDebt(t.Context(), "card", accounts.DebtRepair{Copy: "c"})
					return err
				},
			}
			if !first {
				slices.Reverse(steps)
			}
			steps = append(steps, func() error {
				_, err := change(t, f, "other", func(t *domain.Transaction) { t.Desc = "Later" })
				return err
			})
			for _, step := range steps {
				f.Clock.Set(f.Clock.Now().Add(time.Hour))
				if err := step(); err != nil {
					t.Fatal(err)
				}
			}
			_, err := f.Kernel.Reverse(t.Context(), gone.EntryID, agreed)
			if !first && err != nil {
				t.Errorf("%s that went after the conversion stays away: %v", name, err)
			}
			if first && !slices.Equal(problemCodes(t, err), []string{"=" + accounts.ProblemDebtRestore}) {
				t.Errorf("%s that went before the conversion comes back: %v", name, err)
			}
		}
	}
}

// A debt that was converted, taken back and converted again is not one that somebody took back.
func TestTheLastConversionDecidesWhetherItWasTakenBack(t *testing.T) {
	f, api := oldCard(t, expense("shop", 3, 50_00))
	for _, want := range []accounts.DebtState{accounts.DebtLeft, accounts.DebtLeft} {
		f.Clock.Set(f.Clock.Now().Add(time.Hour))
		receipt, err := api.RepairDebt(t.Context(), "card", accounts.DebtRepair{Copy: "c"})
		if err != nil {
			t.Fatal(err)
		}
		if got := repairs(t, api)["card"].State; got != accounts.DebtDone {
			t.Errorf("after the conversion it is %s", got)
		}
		if _, err := f.Kernel.Undo(t.Context(), receipt); err != nil {
			t.Fatal(err)
		}
		if got := repairs(t, api)["card"].State; got != want {
			t.Errorf("after Undo it is %s, want %s", got, want)
		}
	}
}
