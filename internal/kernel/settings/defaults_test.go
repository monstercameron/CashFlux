// SPDX-License-Identifier: MIT

package settings_test

import (
	"fmt"
	"reflect"
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/money"
)

// What each setting is before anybody chose something. A household that never opened Settings lives
// with these, so a new one here changes its warnings and its weeks (docs/port/pages/settings.md, #440).
func TestWhatIsSetBeforeAnybodyChose(t *testing.T) {
	f := kerneltest.New(t)
	account := func(kind domain.AccountType, class domain.AccountClass) domain.Account {
		return domain.Account{ID: string(kind), Name: string(kind), Currency: "USD", Class: class, Type: kind, OpeningBalance: money.New(0, "USD")}
	}
	for _, kind := range []domain.AccountType{domain.TypeChecking, domain.TypeSavings, domain.TypeCash, domain.TypeInvestment, domain.TypeProperty} {
		kerneltest.Seed(t, f, kernel.Accounts, account(kind, domain.ClassAsset))
	}
	for _, kind := range []domain.AccountType{domain.TypeCreditCard, domain.TypeLoan, domain.TypeMortgage} {
		kerneltest.Seed(t, f, kernel.Accounts, account(kind, domain.ClassLiability))
	}
	api := settings.NewWithHost(f.Kernel, &host{})

	rates := must(t, api.Currencies)
	calendar := must(t, api.Calendar)
	fields := must(t, api.Fields)
	look := must(t, api.Appearance)
	alerts := must(t, api.Alerts)
	assistant := must(t, api.Service)
	got := []string{
		fmt.Sprintf("currency %s, %d rates", rates.Base, len(rates.Rates)),
		fmt.Sprintf("week from %s, payday %t, days as %s, language %s", calendar.WeekStart, !calendar.Payday.IsZero(), calendar.DateStyles[0].Example, calendar.Language),
		fmt.Sprintf("look %+v", look.Look),
		fmt.Sprintf("quiet hours %t, %d to %d", alerts.Quiet.On, alerts.Quiet.From, alerts.Quiet.Until),
		fmt.Sprintf("assistant limit %v, instructions %q, facts %d", assistant.Limit, assistant.Text.Instructions, len(assistant.Text.Facts)),
	}
	for _, rule := range alerts.Rules {
		line := fmt.Sprintf("alert %s %t", rule.Kind, rule.On)
		switch rule.Asks {
		case settings.AsksAmount:
			line += fmt.Sprintf(" %d %s", rule.Limit.Amount, rule.Limit.Currency)
		case settings.AsksDays:
			line += fmt.Sprintf(" %d days", rule.Days)
		case settings.AsksRhythm:
			line += " " + string(rule.Rhythm)
		}
		got = append(got, line+rule.Member)
	}
	for _, age := range alerts.Ages {
		got = append(got, fmt.Sprintf("balance of %s old after %d days", age.AccountType, age.Days))
	}
	want := []string{
		"currency USD, 0 rates",
		"week from sunday, payday false, days as Mar 18, 2026, language en",
		// Without an accent it is the violet of CashFlux (#441).
		"look {Theme: Accent: Scale:100 Compact:false Corners: Typeface: Still:false Own:<nil>}",
		"quiet hours false, 1320 to 420",
		`assistant limit <nil>, instructions "", facts 0`,
		"alert default-bill-due true 14 days",
		"alert default-budget true",
		"alert default-low-balance true 10000 USD",
		"alert default-runs-short true",
		"alert default-over-limit true",
		"alert default-large true 50000 USD",
		"alert default-unusual true 5000 USD",
		"alert default-paycheck true 50000 USD",
		"alert default-pay-absent true",
		"alert default-stale true",
		"alert default-task-reminder true",
		"alert default-digest true weekly",
		"alert default-backup true monthly",
		"alert missing-rate true",
	}
	ages := []string{
		"balance of cash old after 30 days", "balance of checking old after 30 days", "balance of credit_card old after 14 days",
		"balance of investment old after 120 days", "balance of loan old after 14 days", "balance of mortgage old after 14 days",
		"balance of property old after 90 days", "balance of savings old after 45 days",
	}
	slices.Sort(got[min(len(want), len(got)):]) // the order of the kinds of account is the page's
	if want = append(want, ages...); !reflect.DeepEqual(got, want) {
		t.Errorf("got\n%q\nwant\n%q", got, want)
	}
	if calendar.DateStyle != "" && calendar.DateStyle != calendar.DateStyles[0].Style {
		t.Errorf("days are written as %q", calendar.DateStyle)
	}
	for _, page := range look.Pages {
		if page.Hidden {
			t.Errorf("%s is hidden", page.ID)
		}
	}
	if len(fields.Groups) != 0 {
		t.Errorf("fields %+v", fields.Groups)
	}
}
