// SPDX-License-Identifier: MIT

package apphost

import (
	"bytes"
	"embed"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
)

// recorded are the figures of the example household on the evening of 18 March 2026, as they were
// when somebody last looked them over. When a figure changes on purpose, the failing test prints the
// new text.
//
//go:embed testdata/example
var recorded embed.FS

const corrected = "Balance adjustment"

// example is the example household on that day, in the real storage and with the real rules.
type example struct {
	*kernel.Kernel
	store.Dataset
	tomorrow time.Time
	rates    currency.Rates
}

func theExample(t *testing.T) *example {
	t.Helper()
	db, err := store.NewMemory()
	if err != nil {
		t.Fatal(err)
	}
	clock, owner := new(kerneltest.Clock), new(kerneltest.Identity)
	clock.Set(kerneltest.Now)
	owner.Become(domain.RoleOwner)
	k, err := kernel.New(kernel.Config{Storage: storage{db}, Clock: clock, Identity: owner, Reactions: reactions(), Invariants: invariants()})
	if err != nil {
		t.Fatal(err)
	}
	data := store.SampleDatasetAt(k.Today())
	if err := db.Load(data); err != nil {
		t.Fatal(err)
	}
	return &example{Kernel: k, Dataset: data, tomorrow: k.Today().AddDate(0, 0, 1), rates: currency.Rates{Base: data.Settings.BaseCurrency, Rates: data.Settings.FXRates}}
}

// balance adds up by itself what an account adds to net worth when a day begins: the example keeps
// every debt as an amount below zero, so no sign has to be turned.
func (e *example) balance(account domain.Account, day time.Time, counts func(domain.Transaction) bool) int64 {
	sum := account.OpeningBalance.Amount
	for _, one := range e.Transactions {
		if one.AccountID == account.ID && one.Date.Before(day) && (counts == nil || counts(one)) {
			sum += one.Amount.Amount
		}
	}
	return sum
}

// sheet adds up by itself what is owned and what is owed when a day begins.
func (e *example) sheet(t *testing.T, day time.Time) (own, owe int64) {
	t.Helper()
	for _, account := range e.Accounts {
		if account.Archived || account.ExcludeFromNetWorth {
			continue
		}
		worth, err := e.rates.ToBase(money.New(e.balance(account, day, nil), account.Currency))
		if err != nil {
			t.Fatal(err)
		}
		if worth.IsNegative() {
			owe -= worth.Amount
		} else {
			own += worth.Amount
		}
	}
	return own, owe
}

func (e *example) usd(amount int64) money.Money { return money.New(amount, e.rates.Base) }

// day writes a day, and nothing for none.
func day(at time.Time) string {
	if at.IsZero() {
		return "-"
	}
	return at.Format(time.DateOnly)
}

// total writes an amount and the currencies that it leaves out.
func total(sum kernel.Total) string {
	if sum.Complete() {
		return sum.Amount.String()
	}
	return fmt.Sprintf("%v without %v", sum.Amount, sum.Missing)
}

func compareWithRecorded(t *testing.T, name string, out *bytes.Buffer) {
	t.Helper()
	text, err := recorded.ReadFile("testdata/example/" + name)
	if err != nil {
		t.Fatal(err)
	}
	got, want := strings.Split(out.String(), "\n"), strings.Split(strings.ReplaceAll(string(text), "\r\n", "\n"), "\n")
	for i := range max(len(got), len(want)) {
		if i >= len(got) || i >= len(want) || got[i] != want[i] {
			t.Errorf("line %d of %s is not what is recorded. All of it:\n%s", i+1, name, out)
			return
		}
	}
}
