// SPDX-License-Identifier: MIT

package apphost

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/customfields"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/assistant"
	"github.com/monstercameron/CashFlux/internal/money"
)

// What the assistant offers to do with accounts and goals can be approved: it knows what the forms refuse.
func TestTheAssistantOffersNoMoveThatTheFormsRefuse(t *testing.T) {
	service := &aiService{state: assistant.Ready}
	_, h := assistedHost(t, false, service)
	today := h.Kernel.Today()
	day := today.Format(time.DateOnly)
	in := func(minor int64, code string) money.Money { return money.New(minor, code) }
	account := func(id string, kind domain.AccountType, opening money.Money) domain.Account {
		a := domain.Account{ID: id, Name: id, Type: kind, Class: domain.ClassAsset, OwnerID: domain.GroupOwnerID, Currency: opening.Currency, OpeningBalance: opening, BalanceAsOf: today}
		if kind == domain.TypeCreditCard || kind == domain.TypeLoan {
			a.Class, a.LiabilitySign, a.DebtRepair = domain.ClassLiability, domain.LiabilityNegativeOwed, &domain.DebtRepair{At: today, Copy: "c"}
		}
		return a
	}
	goal := func(id string, target money.Money) domain.Goal {
		return domain.Goal{ID: id, Name: id, TargetAmount: target, CurrentAmount: money.Zero(target.Currency), OwnerID: domain.GroupOwnerID}
	}
	pays := goal("Pay off the card", in(20000, "USD"))
	pays.AccountID = "Card"
	learn := goal("Learn to swim", in(0, "USD"))
	learn.Kind = domain.GoalKindHabit
	if _, err := h.Kernel.Do(t.Context(), kernel.Command{Name: "test.seed", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		if err := addAll(tx, kernel.Accounts, []domain.Account{
			account("Checking", domain.TypeChecking, in(100000, "USD")), account("Savings", domain.TypeSavings, in(50000, "USD")),
			account("Francs", domain.TypeSavings, in(50000, "CHF")), account("Card", domain.TypeCreditCard, in(-20000, "USD")),
			account("House", domain.TypeProperty, in(9000000, "USD")), account("Car", domain.TypeVehicle, in(900000, "USD")),
			account("Broker", domain.TypeInvestment, in(70000, "USD")), account("Loan", domain.TypeLoan, in(-70000, "USD")),
		}); err != nil {
			return err
		}
		return addAll(tx, kernel.Goals, []domain.Goal{goal("Trip", in(100000, "USD")), goal("Alps", in(100000, "CHF")), pays, learn})
	}}); err != nil {
		t.Fatal(err)
	}
	service.wished(t, h, "first", toolCall("add_task", `{"title":""}`))
	var sheet struct {
		Accounts, Goals []struct{ Ref, Name string }
	}
	if err := json.Unmarshal([]byte(service.data), &sheet); err != nil {
		t.Fatal(err)
	}
	offered := 0
	try := func(says, tool, input string) {
		p := service.wished(t, h, fmt.Sprint("q", says), toolCall(tool, input))
		if p == nil {
			return
		}
		offered++
		if err := approve(t, h, p); err != nil {
			t.Errorf("%s is offered and cannot be approved: %v", says, err)
		}
	}
	for _, a := range sheet.Accounts {
		for _, b := range sheet.Accounts {
			try(a.Name+" to "+b.Name, "move_money", fmt.Sprintf(`{"from":%q,"to":%q,"amount":"1","day":%q}`, a.Ref, b.Ref, day))
		}
		for _, g := range sheet.Goals {
			try(a.Name+" for "+g.Name, "set_aside", fmt.Sprintf(`{"goal":%q,"account":%q,"amount":"1"}`, g.Ref, a.Ref))
		}
		for _, amount := range []string{"3", "99999999999999"} {
			try(a.Name+" pays "+amount, "add_payment", fmt.Sprintf(`{"name":"Shop","amount":%q,"day":%q,"account":%q}`, amount, day, a.Ref))
			try(a.Name+" gets "+amount, "add_income", fmt.Sprintf(`{"name":"Shop","amount":%q,"day":%q,"account":%q}`, amount, day, a.Ref))
			try(a.Name+" holds "+amount, "set_balance", fmt.Sprintf(`{"amount":%q,"account":%q}`, amount, a.Ref))
			try(a.Name+" owes "+amount, "set_balance", fmt.Sprintf(`{"amount":"-%s","account":%q}`, amount, a.Ref))
		}
	}
	if offered < 20 {
		t.Errorf("only %d changes were offered", offered)
	}
}

// A payment that needs a field of the household's own is for a person to add, so the service is not told that it can.
func TestTheAssistantAddsNoPaymentThatNeedsAField(t *testing.T) {
	service, _, h := formBooks(t)
	call := toolCall("add_payment", fmt.Sprintf(`{"name":"Shop","amount":"3","day":%q,"account":"a1"}`, h.Kernel.Today().Format(time.DateOnly)))
	if service.wished(t, h, "before", call) == nil {
		t.Fatal("no payment is offered")
	}
	if _, err := h.Kernel.Do(t.Context(), kernel.Command{Name: "test.field", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.Put(tx, kernel.CustomFields, customfields.Def{ID: "f", Key: "project", Label: "Project", EntityType: "transaction", Type: customfields.TypeText, Required: true})
	}}); err != nil {
		t.Fatal(err)
	}
	if p := service.wished(t, h, "after", call); p != nil {
		t.Errorf("%+v is offered; approving it says %v", p.Changes[0].Says, approve(t, h, p))
	}
}
