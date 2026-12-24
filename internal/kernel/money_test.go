// SPDX-License-Identifier: MIT

package kernel_test

import (
	"errors"
	"math"
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

func TestSummer(t *testing.T) {
	f := kerneltest.New(t)
	f.Store.Write(t, "settings", "app", settings.Settings{BaseCurrency: "USD", FXRates: currency.Quotes(map[string]float64{"EUR": 1.25, "BAD": -1})})
	total := func(amounts ...money.Money) (kernel.Total, error) {
		return kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (kernel.Total, error) {
			sum, err := kernel.NewSummer(r)
			if err != nil {
				return kernel.Total{}, err
			}
			for _, amount := range amounts {
				if err := sum.Add(amount); err != nil {
					return kernel.Total{}, err
				}
			}
			return sum.Total(), nil
		})
	}
	got, err := total(money.New(100, "USD"), money.New(100, "EUR"), money.New(7, "XXX"), money.New(7, "BAD"), money.New(7, "XXX"), money.Zero("ZZZ"))
	if err != nil || got.Amount != money.New(225, "USD") || !reflect.DeepEqual(got.Missing, []string{"BAD", "XXX"}) || got.Complete() {
		t.Errorf("got %+v, %v", got, err)
	}
	if got, err := total(); err != nil || !got.Complete() || got.Amount != money.Zero("USD") {
		t.Errorf("nothing: got %+v, %v", got, err)
	}
	for _, amounts := range [][]money.Money{
		{money.New(math.MaxInt64, "USD"), money.New(1, "USD")},
		{money.New(math.MaxInt64, "EUR")},
	} {
		if _, err := total(amounts...); !errors.Is(err, money.ErrOverflow) {
			t.Errorf("%v: got %v, want ErrOverflow", amounts, err)
		}
	}
}

func TestTodayIsTheHouseholdsDay(t *testing.T) {
	f := kerneltest.New(t)
	want := time.Date(2026, time.March, 18, 0, 0, 0, 0, time.UTC)
	if got := f.Today(); !got.Equal(want) {
		t.Errorf("got %v, want %v", got, want)
	}
	if kernel.NewID() == kernel.NewID() {
		t.Error("two ids are equal")
	}
}
