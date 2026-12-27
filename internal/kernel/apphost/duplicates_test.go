// SPDX-License-Identifier: MIT

package apphost

import (
	"errors"
	"math/rand/v2"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/duplicates"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Merging copies touches accounts, goals, bills and links. These tests run it with what every area does
// after a command.

func inMarch(d int) time.Time { return time.Date(2026, time.March, d, 0, 0, 0, 0, time.UTC) }

func paid(id string, d int, source domain.TxnSource, doc string) domain.Transaction {
	return domain.Transaction{ID: id, AccountID: "chk", Payee: "Shop", Date: inMarch(d), Amount: money.New(-12_00, "USD"), Source: source, SourceDocID: doc}
}

func typedIn(id string, d int) domain.Transaction { return paid(id, d, domain.TxnSourceManual, "") }
func fromFile(id string, d int) domain.Transaction {
	return paid(id, d, domain.TxnSourceImported, "march")
}

func withCopies(t *testing.T, checking domain.Account, rows ...domain.Transaction) (*kerneltest.Fixture, duplicates.API) {
	t.Helper()
	f := kerneltest.New(t, func(c *kernel.Config) { c.Reactions, c.Invariants = reactions(), invariants() })
	checking.ID, checking.Name, checking.Currency = "chk", "Checking", "USD"
	kerneltest.Seed(t, f, kernel.Accounts, checking, domain.Account{ID: "sav", Name: "Savings", Currency: "USD"})
	kerneltest.Seed(t, f, kernel.Documents, domain.Document{ID: "march", Filename: "March.csv"})
	kerneltest.Seed(t, f, kernel.Transactions, rows...)
	return f, duplicates.New(f.Kernel)
}

func mergeCopies(t *testing.T, api duplicates.API, id string) (duplicates.Comparison, kernel.Receipt) {
	t.Helper()
	c, err := api.Compare(t.Context(), id, nil)
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := api.Merge(t.Context(), duplicates.Merge{Group: c.Entries, TickedIDs: c.Ticked})
	if err != nil {
		t.Fatal(err)
	}
	return c, receipt
}

func TestMergingOpensAMatchThatIsNotTrueAnyMore(t *testing.T) { // #583
	ticked := func(t domain.Transaction) domain.Transaction { return t.MarkCleared(true, inMarch(13)) }
	f, api := withCopies(t, domain.Account{OpeningBalance: money.New(100_00, "USD"), Reconciliations: []domain.Reconciliation{
		{At: inMarch(14), StatementDate: inMarch(11), StatementBalance: money.New(76_00, "USD")}}}, ticked(typedIn("typed", 10)), ticked(fromFile("filed", 10)))
	if c, _ := mergeCopies(t, api, "typed"); !c.Effects[0].Reopens.Equal(inMarch(11)) {
		t.Errorf("did not say that the match is opened: %+v", c.Effects)
	}
	for _, a := range kerneltest.All(t, f, kernel.Accounts) {
		if len(a.Reconciliations) != 0 {
			t.Errorf("the match is still there: %+v", a.Reconciliations)
		}
	}
}

func TestMergingGivesAFundBackWhatItPaidTwice(t *testing.T) { // #582
	typed, filed := typedIn("typed", 10), fromFile("filed", 10)
	typed.CategoryID, filed.CategoryID = "food", "food"
	f, api := withCopies(t, domain.Account{OpeningBalance: money.New(100_00, "USD")}, typed, filed)
	kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense})
	kerneltest.Seed(t, f, kernel.Goals, domain.Goal{ID: "dinner", Name: "Dinners", IsSinkingFund: true, CategoryID: "food",
		TargetAmount: money.New(100_00, "USD"), CurrentAmount: money.New(26_00, "USD"),
		Spent: []domain.GoalSpending{{TransactionID: "typed", Amount: money.New(12_00, "USD")}, {TransactionID: "filed", Amount: money.New(12_00, "USD")}}})
	c, _ := mergeCopies(t, api, "typed")
	goal := kerneltest.All(t, f, kernel.Goals)[0]
	if goal.CurrentAmount.Amount != 38_00 || len(goal.Spent) != 1 || len(c.Funds) != 1 || c.Funds[0].Back.Amount != 12_00 {
		t.Errorf("the fund is %+v after %+v", goal, c.Funds)
	}
}

// A cost that the household shares follows its payment into the entry that stays, or the entry could be
// split a second time. When both were split, the second cost loses its payment.
func TestMergingKeepsTheSharedCost(t *testing.T) {
	cost := func(id, payment string) domain.SharedExpense {
		half := money.New(6_00, "USD")
		return domain.SharedExpense{ID: id, Desc: "Shop", Date: inMarch(10), PayerID: "ana", TransactionID: payment,
			Shares: []domain.SharedExpenseShare{{MemberID: "ana", Amount: half}, {MemberID: "ben", Amount: half}}}
	}
	for name, tc := range map[string]struct {
		costs []domain.SharedExpense
		want  []string
	}{
		"the one that goes was split": {[]domain.SharedExpense{cost("a", "filed"), cost("b", "")}, []string{"a typed", "b "}},
		"the one that stays was":      {[]domain.SharedExpense{cost("a", "typed")}, []string{"a typed"}},
		"both were":                   {[]domain.SharedExpense{cost("a", "filed"), cost("b", "typed")}, []string{"a ", "b typed"}},
	} {
		t.Run(name, func(t *testing.T) {
			f, api := withCopies(t, domain.Account{OpeningBalance: money.New(100_00, "USD")}, typedIn("typed", 10), fromFile("filed", 12))
			kerneltest.Seed(t, f, kernel.Members, domain.Member{ID: "ana", Name: "Ana"}, domain.Member{ID: "ben", Name: "Ben"})
			kerneltest.Seed(t, f, kernel.SharedExpenses, tc.costs...)
			before := f.Store.Dump()
			_, receipt := mergeCopies(t, api, "typed")
			var got []string
			for _, c := range kerneltest.All(t, f, kernel.SharedExpenses) {
				got = append(got, c.ID+" "+c.TransactionID)
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("the costs are %q, want %q", got, tc.want)
			}
			if _, err := f.Undo(t.Context(), receipt); err != nil {
				t.Fatal(err)
			}
			if after := f.Store.Dump(); !reflect.DeepEqual(after, before) {
				t.Errorf("undo left\n%v\nwant\n%v", after, before)
			}
		})
	}
}

// The file is written by formal/lean/generate/Duplicates.lean, whose definitions are the ones the
// properties are proved about.
func TestMergingDoesWhatTheProvedModelSays(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "formal", "lean", "vectors", "merges.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	lines := 0
	for line := range strings.Lines(string(raw)) {
		parts := strings.Split(strings.TrimSpace(line), "\t")
		if len(parts) != 8 {
			t.Fatalf("%q has %d fields", line, len(parts))
		}
		var n [7]int64
		for i := range n {
			if n[i], err = strconv.ParseInt(parts[i], 10, 64); err != nil {
				t.Fatal(err)
			}
		}
		lines++
		other := typedIn("other", 3)
		other.Amount.Amount = n[1]
		rows := []domain.Transaction{other}
		for i := range n[3] {
			copied := typedIn("copy"+strconv.FormatInt(i, 10), 10)
			copied.Amount.Amount = n[2]
			rows = append(rows, copied)
		}
		_, api := withCopies(t, domain.Account{OpeningBalance: money.New(n[0], "USD")}, rows...)
		c, _ := mergeCopies(t, api, "copy0")
		e := c.Effects[0]
		change := e.Change.Amount
		if !e.Higher {
			change = -change
		}
		if e.Before.Amount != n[4] || e.After.Amount != n[5] || change != n[6] || string(e.Case) != parts[7] {
			t.Errorf("%q: got %+v", line, e)
		}
	}
	if lines < 300 {
		t.Errorf("only %d lines", lines)
	}
}

// Whatever is merged in whatever order, a merge changes the balance by what it said it would, leaves no
// link to a record that is gone, and undoing it restores the household.
func TestAnyMergeDoesWhatItSays(t *testing.T) {
	random := rand.New(rand.NewPCG(1, 2))
	for range 150 {
		var rows []domain.Transaction
		for i := range 2 + random.IntN(4) {
			id := string(rune('a' + i))
			d := 8 + random.IntN(4)
			switch random.IntN(5) {
			case 0:
				from, to := typedIn(id+"-out", d), typedIn(id+"-in", d)
				from.TransferAccountID, to.AccountID, to.TransferAccountID, to.Amount = "sav", "sav", "chk", to.Amount.Neg()
				rows = append(rows, from, to)
			case 1, 2:
				rows = append(rows, fromFile(id, d))
			default:
				rows = append(rows, typedIn(id, d))
			}
		}
		f, api := withCopies(t, domain.Account{OpeningBalance: money.New(100_00, "USD")}, rows...)
		kerneltest.Seed(t, f, kernel.Events, domain.Event{ID: "trip", Name: "Lisbon", Start: inMarch(1), End: inMarch(20)})
		for _, row := range rows {
			if !row.IsTransfer() && random.IntN(2) == 0 {
				kerneltest.Seed(t, f, kernel.TxnLinks, domain.EventLink("trip", row.ID, inMarch(1)))
			}
		}
		page, err := api.Page(t.Context(), duplicates.View{})
		if err != nil {
			t.Fatal(err)
		}
		for _, group := range slices.Concat(page.Likely, page.Unclear) {
			before, was := f.Store.Dump(), balances(t, f)
			if _, err := api.Compare(t.Context(), group.ID, nil); errors.Is(err, kernel.ErrNotFound) {
				continue // an earlier merge settled it
			}
			c, receipt := mergeCopies(t, api, group.ID)
			for id, balance := range balances(t, f) {
				var said int64
				for _, e := range c.Effects {
					if e.AccountID == id {
						said = e.Change.Amount
						if !e.Higher {
							said = -said
						}
					}
				}
				if balance-was[id] != said {
					t.Fatalf("%s changed by %d, not by %d as was said: %+v", id, balance-was[id], said, rows)
				}
			}
			there := map[string]bool{}
			for _, row := range kerneltest.All(t, f, kernel.Transactions) {
				there[row.ID] = true
			}
			for _, link := range kerneltest.All(t, f, kernel.TxnLinks) {
				if !there[link.Primary()] {
					t.Fatalf("%+v points at nothing", link)
				}
			}
			if random.IntN(2) == 0 {
				if _, err := f.Undo(t.Context(), receipt); err != nil {
					t.Fatal(err)
				}
				if after := f.Store.Dump(); !reflect.DeepEqual(after, before) {
					t.Fatalf("undo left %v, want %v", after, before)
				}
			}
		}
	}
}

func balances(t *testing.T, f *kerneltest.Fixture) map[string]int64 {
	out := map[string]int64{}
	for _, row := range kerneltest.All(t, f, kernel.Transactions) {
		out[row.AccountID] += row.Amount.Amount
	}
	return out
}
