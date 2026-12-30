// SPDX-License-Identifier: MIT

package accounts_test

import (
	"errors"
	"fmt"
	"maps"
	"math"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountedit"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

// call is a command with what it is given after the context, as a form would send it.
type call struct {
	command string
	with    []any
}

// busy is the household of organised with a finished match, and one that is half done.
func busy(t *testing.T) (*kerneltest.Fixture, accounts.API) {
	t.Helper()
	f, api := organised(t)
	seedActors(t, f)
	said := statement(700_00, 4)
	now := against(t, api, "held", said)
	if _, err := api.FinishReconciliation(t.Context(), "held", accounts.Finish{Statement: said, Accepted: &now.Difference}); err != nil {
		t.Fatal(err)
	}
	if _, err := api.KeepStatement(t.Context(), "savings", said); err != nil {
		t.Fatal(err)
	}
	now = against(t, api, "savings", said)
	if _, err := api.AdjustToStatement(t.Context(), "savings", accounts.Adjustment{EntryID: "first", Statement: said, Difference: now.Difference}); err != nil {
		t.Fatal(err)
	}
	return f, api
}

// calls returns every command of the area at least once, for the household of busy.
func calls(t *testing.T, api accounts.API) []call {
	t.Helper()
	form := func(id string) accounts.Edit {
		change := edit(t, api, id)
		opened, err := api.Form(t.Context(), id)
		if err != nil {
			t.Fatal(err)
		}
		change.Start = &opened.Opened
		return change
	}
	group, err := api.GroupForm(t.Context(), "daily")
	if err != nil {
		t.Fatal(err)
	}
	directory, err := api.Institutions(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	extra, said := sweeps(t, api).Suggestions[0], statement(50_00, 5)
	matched := against(t, api, "checking", said)
	amount := usd(12_34)
	account := accounts.Draft{ID: "new", Start: &accounts.Start{Amount: amount}, Details: accountedit.Details{
		Name: "New", Type: domain.TypeSavings, Currency: "USD", OwnerID: "ana", Shares: map[string]int{"ana": 100},
	}}
	card := account
	card.APR, card.MinPayment, card.CreditLimit, card.DueDay, card.Type = aprPtr(9), amount, usd(900_00), 3, domain.TypeCreditCard
	corrected := form("savings")
	corrected.Balance = &accounts.BalanceUpdate{EntryID: "entry", Target: amount}
	return []call{
		{"Add", []any{account}}, {"Add", []any{card}}, {"Edit", []any{corrected}}, {"Edit", []any{form("card")}},
		{"SetBalance", []any{"checking", accounts.BalanceUpdate{EntryID: "entry", Target: amount, Day: day(5)}}},
		{"RemoveValuation", []any{"checking", day(5), kernel.Stamp("")}},
		{"SetArchived", []any{"spare", true}}, {"Remove", []any{"spare"}}, {"ConfirmBalances", []any{[]string{"spare", "savings"}}},
		{"SeparateCurrencies", []any{"spare"}},
		{"SetHouseholdDefault", []any{"savings"}}, {"SetMemberDefault", []any{"savings"}}, {"SetFolded", []any{"daily", true}},
		{"SetGrouping", []any{accounts.ByBank}}, {"SetCleared", []any{"checking", true, []string{"coffee"}}}, {"KeepStatement", []any{"checking", said}},
		{"DiscardStatement", []any{"checking"}},
		{"AdjustToStatement", []any{"checking", accounts.Adjustment{EntryID: "entry", Statement: said, Difference: matched.Difference}}},
		{"FinishReconciliation", []any{"checking", accounts.Finish{Statement: said, Accepted: &matched.Difference}}},
		{"CancelReconciliation", []any{"savings", []string{}, []string{"first"}}}, {"ReopenReconciliation", []any{"held", day(4)}},
		{"Transfer", []any{accounts.Transfer{ID: "pay", FromAccountID: "checking", ToAccountID: "card", Amount: amount, Received: &amount, Fee: &amount, Day: day(9), Bill: &accounts.BillDue{ID: "card", Day: day(9)}}}},
		{"AddSweepRule", []any{accounts.SweepDraft{ID: "more", FromAccountID: "spare", ToAccountID: "savings", Keep: amount, Cadence: domain.SweepWeekly}}},
		{"RemoveSweepRule", []any{"rest"}}, {"ApproveSweep", []any{extra, "Extra"}}, {"DismissSweep", []any{extra}}, {"RunMonthlySweep", []any{"Extra"}},
		{"RunMonthlyRoundUp", []any{"Change"}}, {"AttachDocument", []any{pdf("spare", "policy", day(30)), renewal}}, {"RemoveDocument", []any{"held", "title", renewal}},
		{"RemindOfRenewals", []any{renewal}}, {"RepairDebt", []any{"card", accounts.DebtRepair{}}},
		{"AddGroup", []any{accounts.GroupDraft{ID: "new", Name: "New", AccountIDs: []string{"card", "checking"}}}}, {"EditGroup", []any{group.GroupEdit}},
		{"RemoveGroup", []any{"daily"}}, {"AddInstitution", []any{accounts.InstitutionDraft{ID: "new", Name: "Credit union", Color: "#abc", SupportURL: "https://bank.example"}}},
		{"EditInstitution", []any{directory.Rows[0].InstitutionEdit}}, {"RemoveInstitution", []any{"bank"}},
	}
}

// send runs a command. The last of its arguments can stand for any number of them.
func (c call) send(t *testing.T, api accounts.API, with []reflect.Value) (kernel.Receipt, error) {
	t.Helper()
	command, in := reflect.ValueOf(api).MethodByName(c.command), append([]reflect.Value{reflect.ValueOf(t.Context())}, with...)
	run := command.Call
	if command.Type().IsVariadic() {
		run = command.CallSlice
	}
	out := run(in)
	err, _ := out[1].Interface().(error)
	if receipt, plain := out[0].Interface().(kernel.Receipt); plain {
		return receipt, err
	}
	return out[0].FieldByName("Receipt").Interface().(kernel.Receipt), err
}

// values are the arguments as reflection wants them, each with a place of its own so that parts can be set.
func (c call) values() []reflect.Value {
	out := make([]reflect.Value, len(c.with))
	for i, v := range c.with {
		out[i] = own(reflect.ValueOf(v))
	}
	return out
}

// own copies a value with everything it points at.
func own(v reflect.Value) reflect.Value {
	out := reflect.New(v.Type()).Elem()
	out.Set(v)
	switch {
	case v.Type() == reflect.TypeFor[time.Time]():
	case v.Kind() == reflect.Pointer && !v.IsNil():
		out.Set(reflect.New(v.Type().Elem()))
		out.Elem().Set(own(v.Elem()))
	case v.Kind() == reflect.Slice && !v.IsNil():
		out.Set(reflect.MakeSlice(v.Type(), v.Len(), v.Len()))
		for i := range v.Len() {
			out.Index(i).Set(own(v.Index(i)))
		}
	case v.Kind() == reflect.Struct:
		for i := range v.NumField() {
			if v.Type().Field(i).IsExported() {
				out.Field(i).Set(own(v.Field(i)))
			}
		}
	}
	return out
}

// rubbish is what a field gets that no form would send.
func rubbish(field reflect.Type) []any {
	switch {
	case field == reflect.TypeFor[time.Time]():
		return []any{time.Time{}, day(1).AddDate(-1800, 0, 0), day(1).AddDate(18000, 0, 0), day(1).AddDate(30, 0, 0), time.Date(2026, 3, 8, 2, 30, 0, 1, time.FixedZone("far", 14*3600))}
	case field.Kind() == reflect.String:
		return []any{"", " \t", "nope", "old", "card", "euro", "a\x00|\n\u202e{", "\u200b", "a\xff", "javascript:alert(1)", strings.Repeat("é", 100_001)}
	case field.Kind() == reflect.Int, field.Kind() == reflect.Int64:
		return []any{0, -1, 101, money.MaxMinor + 1, math.MaxInt64, math.MinInt64}
	case field.Kind() == reflect.Float64:
		return []any{0.0, -1.0, math.NaN(), math.Inf(1), 1e300, 5.123456789}
	case field.Kind() == reflect.Bool:
		return []any{true, false}
	case field == reflect.TypeFor[map[string]int]():
		return []any{map[string]int{}, map[string]int{"ana": 101}, map[string]int{"ana": 150, "gone": -50}, map[string]int{"gone": 100}, map[string]int{"ana": math.MaxInt64, "": math.MaxInt64}}
	case field == reflect.TypeFor[map[string]any]():
		return []any{map[string]any{"nope": math.NaN()}, map[string]any{"": func() {}}, map[string]any{"a": map[string]any{"b": nil}}}
	}
	return nil
}

// eachField calls visit with every part of a value that can be set, and with what it is called.
func eachField(v reflect.Value, name string, visit func(name string, part reflect.Value)) {
	visit(name, v)
	switch {
	case v.Type() == reflect.TypeFor[time.Time]():
	case v.Kind() == reflect.Pointer && !v.IsNil():
		eachField(v.Elem(), name, visit)
	case v.Kind() == reflect.Slice && v.Len() > 0 && v.Type().Elem().Kind() != reflect.Uint8:
		eachField(v.Index(0), name+"[0]", visit)
	case v.Kind() == reflect.Struct:
		for i := range v.NumField() {
			if field := v.Type().Field(i); field.IsExported() {
				eachField(v.Field(i), name+"."+field.Name, visit)
			}
		}
	}
}

// mostlyRight calls try with the arguments of a call in which one part after the other is rubbish.
func (c call) mostlyRight(try func(name string, with []reflect.Value)) {
	try("as a form sends it", c.values())
	for i := range c.with {
		at := 0
		eachField(c.values()[i], fmt.Sprint(i), func(name string, part reflect.Value) {
			here := at
			at++
			change := func(to reflect.Value) {
				with, now := c.values(), 0
				eachField(with[i], "", func(_ string, part reflect.Value) {
					if now++; now == here+1 {
						part.Set(to)
					}
				})
				try(fmt.Sprintf("%s = %.30q", name, fmt.Sprint(to)), with)
			}
			for _, bad := range rubbish(part.Type()) {
				change(reflect.ValueOf(bad).Convert(part.Type()))
			}
			if part.Kind() == reflect.Pointer || part.Kind() == reflect.Slice {
				change(reflect.Zero(part.Type()))
			}
		})
	}
}

// opens reports what of the area cannot be shown any more.
func opens(t *testing.T, api accounts.API) error {
	t.Helper()
	shown, err := api.Page(t.Context(), accounts.View{})
	errs := []error{err}
	for _, side := range shown.Sides {
		for _, group := range side.Groups {
			for _, row := range group.Rows {
				_, details := api.Details(t.Context(), row.AccountID, 0)
				_, form := api.Form(t.Context(), row.AccountID)
				_, match := api.Reconciliation(t.Context(), row.AccountID, nil)
				errs = append(errs, details, form, match)
			}
		}
	}
	return errors.Join(errs...)
}

// TestEveryCommandWithRubbish gives each command something impossible in each field. Either it is refused with a
// reason and everything is as it was, or it is accepted, all pages still open, and Undo restores the household.
func TestEveryCommandWithRubbish(t *testing.T) {
	_, sample := busy(t)
	for n, c := range calls(t, sample) {
		t.Run(fmt.Sprint(n, " ", c.command), func(t *testing.T) {
			t.Parallel()
			f, api := busy(t)
			c := calls(t, api)[n]
			before := f.Store.Dump()
			c.mostlyRight(func(name string, with []reflect.Value) {
				receipt, err := c.send(t, api, with)
				if err != nil {
					if !reflect.DeepEqual(before, f.Store.Dump()) {
						t.Fatalf("%s: refused with %v, and something changed", name, err)
					}
					return
				}
				if err := opens(t, api); err != nil {
					t.Errorf("%s: afterwards %v", name, err)
				}
				if !receipt.Changed() && reflect.DeepEqual(before, f.Store.Dump()) {
					return
				}
				if _, err := f.Undo(t.Context(), receipt); err != nil || !reflect.DeepEqual(before, f.Store.Dump()) {
					t.Fatalf("%s: Undo does not restore everything: %v", name, err)
				}
			})
		})
	}
}

// TestEveryCommandAsksForTheRight checks that somebody who may only look changes nothing but what they look at.
func TestEveryCommandAsksForTheRight(t *testing.T) {
	f, api := busy(t)
	missing := map[string]bool{}
	for method := range reflect.TypeFor[accounts.API]().Methods() {
		result := method.Type.Out(0)
		_, more := reflect.Zero(result).Interface().(interface{ Changed() bool })
		missing[method.Name] = more
	}
	maps.DeleteFunc(missing, func(_ string, command bool) bool { return !command })
	all := calls(t, api)
	before := f.Store.Dump()
	f.Identity.Become(domain.RoleViewer)
	for _, c := range all {
		delete(missing, c.command)
		if slices.Contains([]string{"SetFolded", "SetGrouping", "SetMemberDefault"}, c.command) {
			continue
		}
		_, err := c.send(t, api, c.values())
		automatic := strings.HasPrefix(c.command, "RunMonthly") || c.command == "RemindOfRenewals"
		if !errors.Is(err, kernel.ErrForbidden) && !(automatic && err == nil) || !reflect.DeepEqual(before, f.Store.Dump()) {
			t.Errorf("%s: a viewer got %v", c.command, err)
		}
	}
	if len(missing) > 0 {
		t.Errorf("no test sends rubbish to %v: add them to calls", slices.Sorted(maps.Keys(missing)))
	}
}
