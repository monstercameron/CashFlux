// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package webui

import (
	"context"
	"errors"
	"io"
	"reflect"
	"slices"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/web/device"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/kernel/setup"
	"github.com/monstercameron/CashFlux/internal/money"
	setuppage "github.com/monstercameron/CashFlux/internal/webui/pages/setup"
)

func emptyHousehold(t *testing.T) setupArea {
	t.Helper()
	state, err := appstate.New(io.Discard, false)
	if err != nil {
		t.Fatal(err)
	}
	host, err := apphost.New(state, apphost.Options{})
	if err != nil {
		t.Fatal(err)
	}
	area, ok := newSetupArea(host, false).(setupArea)
	if !ok {
		t.Fatal("the page has no answers")
	}
	var _ setuppage.Area = area
	return area
}

func do(t *testing.T) func(kernel.Receipt, error) {
	return func(_ kernel.Receipt, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
}

// Everything the page asks for ends up where the other pages look for it, and the setup sees it.
func TestSetupOnRealAnswers(t *testing.T) {
	area := emptyHousehold(t)
	ctx := t.Context()
	form, err := area.AccountForm(ctx)
	if err != nil {
		t.Fatal(err)
	}
	draft := form.Edit.Draft
	draft.ID, draft.Name = "everyday", "Everyday Checking"
	draft.Start = &accounts.Start{Amount: money.New(243118, form.Currency)}
	do(t)(area.AddAccount(ctx, draft))
	before, err := area.Page(ctx, setup.View{})
	if err != nil {
		t.Fatal(err)
	}
	day := before.Today.AddDate(0, 0, 2)
	do(t)(area.AddPay(ctx, recurring.Draft{ID: "job", Name: "Paycheck", Amount: money.New(215000, "USD"), Cadence: "biweekly", NextDue: day, AccountID: "everyday"}))
	do(t)(area.AddBill(ctx, recurring.Draft{ID: "rent", Name: "Rent", Amount: money.New(140000, "USD"), Cadence: "monthly", NextDue: day, AccountID: "everyday"}))
	got, err := area.Page(ctx, setup.View{})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Pay) != 1 || !got.Pay[0].Amount.Equal(money.New(215000, "USD")) || len(got.Bills) != 1 || !got.Bills[0].Amount.Equal(money.New(140000, "USD")) {
		t.Errorf("pay %+v, bills %+v", got.Pay, got.Bills)
	}
	if books, err := area.Accounts(ctx); err != nil || books.Accounts != 1 || books.Opening.Cash.Amount.Amount != 243118 {
		t.Errorf("accounts = %+v, %v", books.Opening, err)
	}
}

// The first account settles the currency, and what can be spent is what Home says, before and after a
// bill.
func TestTheFirstAccountAnswers(t *testing.T) {
	area := emptyHousehold(t)
	ctx := t.Context()
	form, err := area.AccountForm(ctx)
	if err != nil {
		t.Fatal(err)
	}
	draft := form.Edit.Draft
	draft.ID, draft.Name, draft.Currency = "first", "Checking", "CHF"
	draft.Start = &accounts.Start{Amount: money.New(-1, "CHF")}
	if _, err := area.AddFirstAccount(ctx, "monday", draft); !errors.As(err, new(*kernel.InvalidError)) {
		t.Errorf("a minus: %v", err)
	}
	draft.Start.Amount = money.New(243118, "CHF")
	if _, err := area.AddFirstAccount(ctx, "monday", withCurrency(draft, "nonsense")); !errors.As(err, new(*kernel.InvalidError)) {
		t.Errorf("no such currency: %v", err)
	}
	nameless := draft
	nameless.Name = ""
	if _, err := area.AddFirstAccount(ctx, "monday", nameless); !errors.As(err, new(*kernel.InvalidError)) {
		t.Errorf("no name: %v", err)
	}
	if page, err := area.Page(ctx, setup.View{}); err != nil || page.Currency == "CHF" || page.WeekStart == "monday" {
		t.Errorf("an account that was refused chose %s and %s, %v", page.Currency, page.WeekStart, err)
	}
	do(t)(area.AddFirstAccount(ctx, "monday", draft))
	page, err := area.Page(ctx, setup.View{})
	if err != nil || page.Currency != "CHF" || !page.CurrencyFixed || page.WeekStart != "monday" || page.Next != setup.Bills {
		t.Errorf("%+v, %v", page, err)
	}
	home := func(want int64) {
		t.Helper()
		got, err := area.Spendable(ctx)
		if err != nil {
			t.Fatal(err)
		}
		all, err := area.home.Page(ctx, dashboard.View{})
		if err != nil || !got.Left.Amount.Equal(money.New(want, "CHF")) || !reflect.DeepEqual(got, all.Spendable) {
			t.Errorf("setup says %+v, Home %+v, %v", got.Left, all.Spendable.Left, err)
		}
	}
	home(243118)
	do(t)(area.AddBill(ctx, recurring.Draft{ID: "rent", Name: "Rent", Amount: money.New(140000, "CHF"), Cadence: "monthly", NextDue: page.Today, AccountID: "first"}))
	home(103118)
}

// Whoever enters pay or a bill before the first account settles the currency with it (#464).
func TestTheFirstAmountSettlesTheCurrency(t *testing.T) {
	for name, add := range map[string]func(setupArea, context.Context, recurring.Draft) (kernel.Receipt, error){"pay": setupArea.AddPay, "bill": setupArea.AddBill} {
		t.Run(name, func(t *testing.T) {
			area := emptyHousehold(t)
			ctx := device.WithMock(t.Context(), &device.Mock{Languages: []string{"de-DE"}})
			page, err := area.Page(ctx, setup.View{Languages: []string{"de-DE"}})
			if err != nil {
				t.Fatal(err)
			}
			draft := recurring.Draft{ID: "first", Name: "First", Amount: money.New(250000, ""), Cadence: "monthly", NextDue: page.Today.AddDate(0, 0, 2)}
			if _, err := add(area, ctx, draft); !errors.As(err, new(*kernel.InvalidError)) {
				t.Errorf("an amount in no currency: %v", err)
			}
			draft.Amount = money.New(250000, "EUR")
			for range 2 { // a second press changes nothing
				do(t)(add(area, ctx, draft))
			}
			if page, err = area.Page(ctx, setup.View{}); err != nil || page.Currency != "EUR" || !page.CurrencyFixed || page.WeekStart != "monday" || len(page.Pay)+len(page.Bills) != 1 {
				t.Errorf("%+v, %v", page, err)
			}
			draft.ID, draft.Amount = "second", money.New(100, "USD")
			var invalid *kernel.InvalidError
			if _, err := add(area, ctx, draft); !errors.As(err, &invalid) || invalid.Problems[0].Code != setup.ProblemCurrencyFixed {
				t.Errorf("another currency afterwards: %v", err)
			}
		})
	}
}

func withCurrency(draft accounts.Draft, code string) accounts.Draft {
	draft.Currency = code
	return draft
}

func TestSetupRefusesASign(t *testing.T) {
	area := emptyHousehold(t)
	minus := money.New(-140000, "USD")
	for name, call := range map[string]func(context.Context) (kernel.Receipt, error){
		"account": func(ctx context.Context) (kernel.Receipt, error) {
			return area.AddAccount(ctx, accounts.Draft{ID: "a", Start: &accounts.Start{Amount: minus, Owed: true}})
		},
		"pay": func(ctx context.Context) (kernel.Receipt, error) {
			return area.AddPay(ctx, recurring.Draft{ID: "p", Name: "Pay", Amount: minus})
		},
		"bill": func(ctx context.Context) (kernel.Receipt, error) {
			return area.AddBill(ctx, recurring.Draft{ID: "b", Name: "Rent", Amount: minus})
		},
	} {
		if _, err := call(t.Context()); !errors.As(err, new(*kernel.InvalidError)) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// people stands in for the household area and writes down what it is asked.
type people struct {
	household.API
	added  []household.PersonDraft
	edited []household.PersonEdit
}

func (p *people) PersonForm(_ context.Context, id string) (household.PersonForm, error) {
	var form household.PersonForm
	form.Edit.ID, form.Edit.Role = id, domain.RoleAdmin
	if id != "" {
		form.Edit.Name, form.Edit.Stamp = "You", "stamp"
	}
	return form, nil
}

func (p *people) AddPerson(_ context.Context, draft household.PersonDraft) (kernel.Receipt, error) {
	p.added = append(p.added, draft)
	return kernel.Receipt{}, nil
}

func (p *people) EditPerson(_ context.Context, edit household.PersonEdit) (kernel.Receipt, error) {
	p.edited = append(p.edited, edit)
	return kernel.Receipt{}, nil
}

// unnamed is a household that still has the member it started with.
type unnamed struct {
	setup.API
	id string
}

func (u unnamed) Page(context.Context, setup.View) (setup.Page, error) {
	return setup.Page{Unnamed: u.id, Steps: []setup.StepState{{Step: setup.Bills}, {Step: setup.People}}, Next: setup.People}, nil
}

func TestTheFirstNameIsForWhoIsThereAlready(t *testing.T) {
	p := &people{}
	do(t)(setupArea{API: unnamed{id: "m-you"}, household: p}.AddPerson(t.Context(), "new", "Maya"))
	if len(p.added) != 0 || len(p.edited) != 1 || p.edited[0].ID != "m-you" || p.edited[0].Name != "Maya" || p.edited[0].Stamp != "stamp" {
		t.Errorf("added %+v, edited %+v", p.added, p.edited)
	}
	do(t)(setupArea{API: unnamed{}, household: p}.AddPerson(t.Context(), "new", "Ben"))
	if len(p.edited) != 1 || len(p.added) != 1 || p.added[0].ID != "new" || p.added[0].Name != "Ben" || p.added[0].Role != domain.RoleAdmin {
		t.Errorf("added %+v, edited %+v", p.added, p.edited)
	}
}

func TestNobodyIsAskedForPeopleWhileNothingAddsThem(t *testing.T) {
	asked := func(area setupArea) bool {
		got, err := area.Page(t.Context(), setup.View{})
		if err != nil {
			t.Fatal(err)
		}
		return got.Next == setup.People || slices.ContainsFunc(got.Steps, func(s setup.StepState) bool { return s.Step == setup.People })
	}
	if asked(setupArea{API: unnamed{}}) || !asked(setupArea{API: unnamed{}, household: &people{}}) {
		t.Error("the question about people is there without the area, or missing with it")
	}
}

func TestSetupAndStartReportWhetherWindowSaves(t *testing.T) {
	state, err := appstate.New(io.Discard, false)
	if err != nil {
		t.Fatal(err)
	}
	host, err := apphost.New(state, apphost.Options{})
	if err != nil {
		t.Fatal(err)
	}

	savingSetup, ok := newSetupArea(host, true).(setupArea)
	if !ok || !savingSetup.Kept() {
		t.Fatalf("newSetupArea(host, true).Kept() = %v (ok=%v), want true", savingSetup.Kept(), ok)
	}
	savingStart := newStart(host, true)
	if savingStart == nil || !savingStart.Kept() {
		t.Fatalf("newStart(host, true).Kept() = %v, want true", savingStart != nil && savingStart.Kept())
	}

	emptySetup, ok := newSetupArea(host, false).(setupArea)
	if !ok || emptySetup.Kept() {
		t.Fatalf("newSetupArea(host, false).Kept() = %v (ok=%v), want false", emptySetup.Kept(), ok)
	}
	emptyStart := newStart(host, false)
	if emptyStart == nil || emptyStart.Kept() {
		t.Fatalf("newStart(host, false).Kept() = %v, want false", emptyStart != nil && emptyStart.Kept())
	}
}
