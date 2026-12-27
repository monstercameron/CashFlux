// SPDX-License-Identifier: MIT

package dashboard

import (
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/billmatch"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/leanvectors"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

func aheadHome(t *testing.T, accounts ...domain.Account) *kerneltest.Fixture {
	t.Helper()
	f := kerneltest.New(t)
	if _, err := f.Do(t.Context(), kernel.Command{Name: "test.settings", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.PutSettings(tx, settings.Settings{BaseCurrency: "USD"})
	}}); err != nil {
		t.Fatal(err)
	}
	kerneltest.Seed(t, f, kernel.Accounts, accounts...)
	return f
}

func cashAhead(t *testing.T, f *kerneltest.Fixture) *Forecast {
	t.Helper()
	out, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (*Forecast, error) {
		facts, err := read(r, f.Clock.Now(), f.Today(), "")
		if err != nil {
			return nil, err
		}
		return facts.forecast()
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func checkingWith(id string, minor int64) domain.Account {
	return domain.Account{ID: id, Name: id, Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(minor, "USD"),
		OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared}
}

// TestTheCashAheadMatchesTheProvedModel compares the cash of the coming months on Home with
// formal/lean/CashFlux/HomeAhead.lean: `state:day:paid on:amount` for each bill or income of a year's rhythm,
// where state is 0 open, 1 marked as paid, 2 paid with a transaction that is matched to it, and 3 a
// transaction that is only entered.
func TestTheCashAheadMatchesTheProvedModel(t *testing.T) {
	for i, line := range leanvectors.Lines(t, "home-ahead.tsv") {
		cells := strings.Split(line, "\t")
		if len(cells) != 6 {
			t.Fatalf("line %d has %d columns", i+1, len(cells))
		}
		t.Run(fmt.Sprintf("line %d", i+1), func(t *testing.T) {
			number := func(cell string) int64 {
				n, err := strconv.ParseInt(cell, 10, 64)
				if err != nil {
					t.Fatal(err)
				}
				return n
			}
			f := aheadHome(t, checkingWith("checking", number(cells[0])))
			on := func(day int64) time.Time { return f.Today().AddDate(0, 0, int(day)) }
			marked := []string{}
			if cells[1] != "-" {
				for n, spec := range strings.Split(cells[1], ",") {
					v := strings.Split(spec, ":")
					id, due, amount := fmt.Sprint("item", n), on(number(v[1])), money.New(number(v[3]), "USD")
					if v[0] != "3" {
						kerneltest.Seed(t, f, kernel.Recurring, domain.Recurring{ID: id, Label: id, Amount: amount, Cadence: domain.CadenceYearly, NextDue: due, AccountID: "checking"})
					}
					switch v[0] {
					case "1":
						marked = append(marked, fmt.Sprintf(`"recurring:%s|%s":1`, id, due.Format("2006-01-02")))
					case "2":
						kerneltest.Seed(t, f, kernel.TxnLinks, domain.TxnLink{ID: "billmatch-" + billmatch.Key(id, due), Kind: domain.TxnLinkBillMatch,
							TxnIDs: []string{"paid-" + id}, RecurringID: id, OccurrenceDate: due, CreatedAt: on(0)})
						fallthrough
					case "3":
						kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: "paid-" + id, AccountID: "checking", Date: on(number(v[2])), Desc: id, Amount: amount})
					}
				}
			}
			if _, err := f.Do(t.Context(), kernel.Command{Name: "test.paid", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
				return kernel.SetValue(tx, kernel.Values, "cashflux:occurrences:paid", "{"+strings.Join(marked, ",")+"}")
			}}); err != nil {
				t.Fatal(err)
			}
			got := cashAhead(t, f)
			for at, total := range []kernel.Total{got.Today, got.In30, got.In60, got.In90} {
				if want := number(cells[2+at]); total.Amount != money.New(want, "USD") {
					t.Errorf("in %d days there are %v, want %d", 30*at, total.Amount, want)
				}
			}
		})
	}
}
