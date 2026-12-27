// SPDX-License-Identifier: MIT

package dashboard

import (
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

func TestFactsSumMatchesKernelSummer(t *testing.T) {
	f := kerneltest.New(t)
	if _, err := f.Do(t.Context(), kernel.Command{Name: "test.settings", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.PutSettings(tx, settings.Settings{BaseCurrency: "USD", FXRates: currency.Quotes(map[string]float64{"EUR": 1.1})})
	}}); err != nil {
		t.Fatal(err)
	}
	inputs := [][]money.Money{
		nil,
		{money.Zero("USD"), money.Zero("JPY")},
		{money.New(1234, "USD"), money.New(-500, "USD"), money.New(1000, "EUR")},
		{money.New(1000, "USD"), money.New(500, "JPY"), money.New(200, "GBP"), money.New(100, "JPY")},
	}
	_, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (struct{}, error) {
		cfg, err := kernel.Settings(r)
		if err != nil {
			return struct{}{}, err
		}
		fac := &facts{r: r, rates: kernelread.Rates(cfg)}
		for _, list := range inputs {
			got, err := fac.sum(list)
			if err != nil {
				t.Fatalf("fac.sum(%v) error: %v", list, err)
			}
			summer, err := kernel.NewSummer(r)
			if err != nil {
				t.Fatalf("NewSummer: %v", err)
			}
			for _, m := range list {
				if err := summer.Add(m); err != nil {
					t.Fatalf("summer.Add(%v): %v", m, err)
				}
			}
			want := summer.Total()
			if !reflect.DeepEqual(got, want) {
				t.Errorf("fac.sum(%v) = %+v, want %+v", list, got, want)
			}
		}
		return struct{}{}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
