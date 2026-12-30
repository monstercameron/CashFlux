// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package recurring_test

import (
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/recurring"
)

func TestMakeBillStartCurrencyWithoutMatchingAccountLeavesAmountEmpty(t *testing.T) {
	app := household(t, 2_380_00, bills()...)
	href := "/recurring?open=new&startTitle=Berlin+Gym&startAmount=85.00&startCurrency=EUR&startDay=2027-01-11&startWay=out&startPaidWith=t1"
	s := open(t, app, href)
	s.WaitFor("form open", func() bool { return s.Field("Name").Value() == "Berlin Gym" })
	if val := s.Field("Amount").Value(); val != "" {
		t.Errorf("EUR prefill with only USD accounts set Amount = %q, want empty", val)
	}
	// Closing drawer must clear start* params and leave Bills unfiltered.
	s.Press("button", "Cancel")
	s.Flush()
	q := s.Router().Location(rx.Untracked()).RawQuery
	for _, key := range []string{"startTitle", "startAmount", "startCurrency", "startDay", "startWay", "startAccount", "startCategory", "startPaidWith"} {
		if strings.Contains(q, key) {
			t.Errorf("closing drawer left %q in query: %q", key, q)
		}
	}
}

func TestMakeBillStartCurrencyMatchesAccountInSameCurrency(t *testing.T) {
	app := household(t, 2_380_00, bills()...)
	kerneltest.Seed(t, app.Fixture, kernel.Accounts, domain.Account{
		ID: "eur-chk", Name: "Euro Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "EUR",
	})
	href := "/recurring?open=new&startTitle=Berlin+Gym&startAmount=85.00&startCurrency=EUR&startDay=2027-01-11&startWay=out"
	s := open(t, app, href)
	s.WaitFor("form open", func() bool { return s.Field("Name").Value() == "Berlin Gym" })
	if val := s.Field("Amount").Value(); val != "85.00" {
		t.Errorf("EUR prefill with EUR account set Amount = %q, want 85.00", val)
	}
	_ = page.Copy
}
