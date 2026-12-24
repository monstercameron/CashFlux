// SPDX-License-Identifier: MIT

package kerneltest_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

// ended is a test that keeps its failures, so that this test can look at them.
type ended struct {
	testing.TB
	failures []string
	cleanups []func()
}

func (e *ended) Helper()          {}
func (e *ended) Cleanup(f func()) { e.cleanups = append(e.cleanups, f) }
func (e *ended) Errorf(format string, args ...any) {
	e.failures = append(e.failures, fmt.Sprintf(format, args...))
}

// Every test ends with a check of the books it leaves behind, and only says otherwise by name.
func TestBooksAreCheckedWhenATestEnds(t *testing.T) {
	account := domain.Account{ID: "checking", Name: "Checking", Currency: "USD", OpeningBalance: money.New(1000, "USD")}
	lost := domain.Transaction{ID: "lost", AccountID: "elsewhere", Amount: money.New(-500, "USD")}
	for _, tt := range []struct {
		name string
		test func(tb testing.TB, f *kerneltest.Fixture)
		want string
	}{
		{"books that tie out", func(tb testing.TB, f *kerneltest.Fixture) { kerneltest.Seed(tb, f, kernel.Accounts, account) }, ""},
		{"a row without its account", func(tb testing.TB, f *kerneltest.Fixture) { kerneltest.Seed(tb, f, kernel.Transactions, lost) }, "orphan-account: transaction lost"},
		{"broken on purpose", func(tb testing.TB, f *kerneltest.Fixture) {
			f.Broken("the row is lost on purpose", integrity.CheckOrphanAccount)
			kerneltest.Seed(tb, f, kernel.Transactions, lost)
		}, ""},
		{"an exception without a reason to be there", func(_ testing.TB, f *kerneltest.Fixture) {
			f.Broken("nothing is lost", integrity.CheckOrphanAccount)
		}, "nothing is wrong with orphan-account"},
		{"a damaged record", func(tb testing.TB, f *kerneltest.Fixture) {
			f.Store.Write(tb, kernel.Accounts.Table(), "checking", "not an account")
		}, "the books cannot be checked"},
		{"damaged on purpose", func(tb testing.TB, f *kerneltest.Fixture) {
			f.Unreadable("the account is damaged on purpose")
			f.Store.Write(tb, kernel.Accounts.Table(), "checking", "not an account")
		}, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			e := &ended{TB: t}
			tt.test(e, kerneltest.New(e))
			for _, cleanup := range e.cleanups {
				cleanup()
			}
			switch {
			case tt.want == "" && len(e.failures) > 0:
				t.Errorf("failed with %q", e.failures)
			case tt.want != "" && (len(e.failures) != 1 || !strings.Contains(e.failures[0], tt.want)):
				t.Errorf("failed with %q, want one failure with %q", e.failures, tt.want)
			}
		})
	}
}
