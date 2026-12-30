// SPDX-License-Identifier: MIT

package dashboard_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Pay that did not come in is one need, however much of it is missing. A member is asked about their own, and a
// missing rate leaves the sum out instead of making it too small.
func TestMissingPayIsOneNeed(t *testing.T) {
	f := kerneltest.New(t)
	f.Clock.Set(time.Date(2026, time.March, 28, 12, 0, 0, 0, time.UTC))
	march := func(day int) time.Time { return time.Date(2026, time.March, day, 0, 0, 0, 0, time.UTC) }
	kerneltest.Seed(t, f, kernel.Members, domain.Member{ID: "ana", Name: "Ana"}, domain.Member{ID: "ben", Name: "Ben"}, domain.Member{ID: "cleo", Name: "Cleo"})
	for id, code := range map[string]string{"ana": "USD", "ben": "JPY", "cleo": "USD"} {
		kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: id + "s", Name: id, OwnerID: id, Scope: domain.ScopeIndividual, Class: domain.ClassAsset,
			Type: domain.TypeChecking, Currency: code, OpeningBalance: money.New(3_000_00, code)})
	}
	wages := func(id, account string, day int, amount money.Money) domain.Recurring {
		return domain.Recurring{ID: id, Label: id, Amount: amount, Cadence: domain.CadenceMonthly, NextDue: march(day), AccountID: account}
	}
	kerneltest.Seed(t, f, kernel.Recurring, wages("wages", "anas", 10, usd(900_00)), wages("lessons", "anas", 12, usd(100_00)), wages("yen", "bens", 14, money.New(50_000, "JPY")))
	api := dashboard.New(f.Kernel)

	for name, c := range map[string]struct {
		member string
		want   []dashboard.Need
	}{
		"both of Ana, together":        {"ana", []dashboard.Need{{Kind: dashboard.NeedIncome, Level: dashboard.Now, Count: 2, Amount: usd(1_000_00)}}},
		"the one of Ben, in yen":       {"ben", []dashboard.Need{{Kind: dashboard.NeedIncome, Level: dashboard.Now, Count: 1, RecordID: "yen", Name: "yen", Amount: money.New(50_000, "JPY"), Day: march(14)}}},
		"nothing of Cleo":              {"cleo", nil},
		"all three, no rate for a sum": {"", []dashboard.Need{{Kind: dashboard.NeedIncome, Level: dashboard.Now, Count: 3}}},
	} {
		var got []dashboard.Need
		for _, need := range home(t, api, c.member).Needs {
			if need.Kind == dashboard.NeedIncome {
				got = append(got, need)
			}
		}
		if len(got) != len(c.want) || len(got) == 1 && got[0] != c.want[0] {
			t.Errorf("%s: %+v", name, got)
		}
	}
}
