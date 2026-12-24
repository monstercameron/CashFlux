// SPDX-License-Identifier: MIT

package household_test

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

// home is a household of three: Ana owns it, Ben may edit, Cleo may look.
type home struct {
	household.API
	*kerneltest.Fixture
	device  *device
	changes []string
}

// device is a household.Device that can fail.
type device struct {
	household.Memory
	chosen, choose, pins, keep error
}

func (d *device) Chosen() (string, error) {
	id, err := d.Memory.Chosen()
	return id, errors.Join(err, d.chosen)
}
func (d *device) Choose(id string) error { return errors.Join(d.choose, d.Memory.Choose(id)) }
func (d *device) PINs() (map[string]household.PIN, error) {
	pins, err := d.Memory.PINs()
	return pins, errors.Join(err, d.pins)
}

func (d *device) KeepPINs(pins map[string]household.PIN) error {
	if d.keep != nil {
		return d.keep
	}
	return d.Memory.KeepPINs(pins)
}

func empty(t *testing.T) *home {
	t.Helper()
	h := &home{Fixture: kerneltest.New(t), device: &device{}}
	h.API = household.New(h.Kernel, h.device, func(_ context.Context, command string) { h.changes = append(h.changes, command) })
	h.Store.Write(t, "settings", "app", settings.Settings{BaseCurrency: "USD", FXRates: currency.Quotes(map[string]float64{"EUR": 2})}) // float: how rates are saved
	return h
}

func open(t *testing.T) *home {
	t.Helper()
	h := empty(t)
	kerneltest.Seed(t, h.Fixture, kernel.Members,
		domain.Member{ID: "ana", Name: "Ana", Order: 1, IsDefault: true, Role: domain.RoleOwner},
		domain.Member{ID: "ben", Name: "Ben", Order: 2, Role: domain.RoleAdmin},
		domain.Member{ID: "cleo", Name: "Cleo", Order: 3, Role: domain.RoleViewer})
	return h
}

func usd(minor int64) money.Money { return money.New(minor, "USD") }
func eur(minor int64) money.Money { return money.New(minor, "EUR") }

func day(month time.Month, d int) time.Time { return time.Date(2026, month, d, 0, 0, 0, 0, time.UTC) }

func cost(id string, amount money.Money, payer string, sharedBy ...string) household.CostDraft {
	return household.CostDraft{ID: id, Amount: &amount, Currency: amount.Currency, PayerID: payer, SharedBy: sharedBy, How: household.Equally}
}

func (h *home) split(t *testing.T, draft household.CostDraft) {
	t.Helper()
	if _, err := h.Split(t.Context(), draft); err != nil {
		t.Fatalf("split %s: %v", draft.ID, err)
	}
}

func (h *home) page(t *testing.T) household.Page {
	t.Helper()
	page, err := h.Page(t.Context(), household.View{})
	if err != nil {
		t.Fatal(err)
	}
	return page
}

// owes writes debts as "ben>ana 500 USD".
func owes(debts []household.Debt) string {
	var out []string
	for _, d := range debts {
		out = append(out, d.From.ID+">"+d.To.ID+" "+d.Amount.String())
	}
	return strings.Join(out, ", ")
}

func parts(all []household.Part) (ids []string, amounts []int64) {
	for _, p := range all {
		ids, amounts = append(ids, p.Who.ID), append(amounts, p.Amount.Amount)
	}
	return ids, amounts
}

// refused checks that err names exactly these problems, each as "field code".
func refused(t *testing.T, err error, want ...string) {
	t.Helper()
	var invalid *kernel.InvalidError
	if !errors.As(err, &invalid) {
		t.Fatalf("got %v, want %v", err, want)
	}
	var got []string
	for _, p := range invalid.Problems {
		got = append(got, p.Field+" "+strings.TrimPrefix(p.Code, "household.problem."))
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func ptr[T any](v T) *T { return &v }

func same[T any](t *testing.T, what string, got, want T) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s: got %+v, want %+v", what, got, want)
	}
}
