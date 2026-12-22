// SPDX-License-Identifier: MIT

package kernelread_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/payoff"
)

func TestDebtOrder(t *testing.T) {
	type answer struct {
		order  payoff.Strategy
		picked bool
	}
	for raw, want := range map[string]answer{
		"":                                 {payoff.Avalanche, false},
		`{"defaultExtraMinor":5000}`:       {payoff.Avalanche, false},
		`{"defaultStrategy":"alphabetic"}`: {payoff.Avalanche, false},
		`{"defaultStrategy":"avalanche"}`:  {payoff.Avalanche, true},
		`{"defaultStrategy":"snowball"}`:   {payoff.Snowball, true},
	} {
		f := kerneltest.New(t)
		if raw != "" {
			f.Store.Write(t, "appkv", kernelread.DebtPlanKey, raw)
		}
		got := read(t, f, func(r kernel.Reader) (answer, error) {
			order, picked, err := kernelread.DebtOrder(r)
			return answer{order, picked}, err
		})
		if got != want {
			t.Errorf("%q: got %+v, want %+v", raw, got, want)
		}
	}
	f := kerneltest.New(t)
	f.Store.Write(t, "appkv", kernelread.DebtPlanKey, "{")
	if _, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (bool, error) {
		_, picked, err := kernelread.DebtOrder(r)
		return picked, err
	}); err == nil {
		t.Error("a damaged choice was read as if nobody had picked one")
	}
}
