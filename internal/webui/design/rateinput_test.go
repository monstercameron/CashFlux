// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

type loan struct {
	Rate   *money.Rate
	Shares *int64
}

func TestRateAndDecimalInput(t *testing.T) {
	saved := make(chan loan, 1)
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		seventh, err := money.NewRate(1, 14) // 7.142857…%
		if err != nil {
			t.Error(err)
		}
		return design.Editor(ctx, design.EditorOpts[loan]{
			Initial: loan{Rate: &seventh}, SaveLabel: kit.Lit("Save"), Close: func() {},
			Fields: func(m *validate.TypedForm[loan]) []widgets.FormField[loan] {
				return []widgets.FormField[loan]{
					design.RateInput(m, field("rate", "Interest"), func(l loan) *money.Rate { return l.Rate }, func(l *loan, r *money.Rate) { l.Rate = r }),
					design.DecimalInput(m, field("shares", "Shares"), func(l loan) *int64 { return l.Shares }, func(l *loan, v *int64) { l.Shares = v }, 8),
				}
			},
			Save: func(_ context.Context, l loan) (kernel.Receipt, error) { saved <- l; return kernel.Receipt{}, nil },
		})
	})
	if got := s.Field("Interest").Value(); got != "7.1429" {
		t.Errorf("the field shows %q", got)
	}
	s.Fill("Interest", "6.87512")
	s.Press("button", "Save")
	s.WaitFor("the reason", func() bool { return strings.Contains(s.Text(), "at most 4 digits") })
	s.Fill("Interest", "6.875%")
	s.Fill("Shares", "0.00012")
	s.Press("button", "Save")
	got := <-saved
	if interest, err := got.Rate.Of(100_000, money.RoundHalfAwayFromZero); err != nil || interest != 6875 {
		t.Errorf("6.875%% of 100,000 is %d, %v", interest, err)
	}
	if *got.Shares != 12_000 {
		t.Errorf("0.00012 is %d hundred-millionths", *got.Shares)
	}
}

func TestEvaluateAmount(t *testing.T) {
	read := design.EvaluateAmount("USD")
	if got, ok := read("12+8.50"); got != 2050 || !ok {
		t.Errorf("got %d, %v", got, ok)
	}
	if _, ok := read("12.34,50"); ok {
		t.Error("an amount that could mean two things was read")
	}
}

func TestPlainAmount(t *testing.T) {
	for text, want := range map[string]int64{" 75 ": 7500, "1,234.50": 123450, "0.125": 0, "-3": -300} {
		got, ok := design.PlainAmount(text, "USD")
		if ok != (want != 0) || ok && got.Amount != want {
			t.Errorf("%q is %v, %v; want %d", text, got, ok, want)
		}
	}
	for text, want := range map[string]int64{"0,125": 125, "0,500": 500, "51,67": 51670, "1.234,50": 1234500} {
		if got, ok := design.PlainAmount(text, "KWD"); !ok || got.Amount != want {
			t.Errorf("%q is %v, %v; want %d", text, got, ok, want)
		}
	}
	for _, text := range []string{"0,12,5", "12.34,50", "12+8", ""} {
		if got, ok := design.PlainAmount(text, "KWD"); ok {
			t.Errorf("%q was read as %v", text, got)
		}
	}
}

func TestKindOptionsNameEveryKindInTheOrderGiven(t *testing.T) {
	var names, all []string
	draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		names, all = nil, nil // a page is drawn twice, first for a server
		for _, o := range design.KindOptions(ctx, []domain.AccountType{domain.TypeSavings, domain.TypeMortgage, domain.TypeChecking}) {
			names = append(names, o.Label.Resolve(ctx))
		}
		for _, o := range design.KindOptions(ctx, domain.AllAccountTypes) {
			all = append(all, o.Label.Resolve(ctx))
		}
		return h.P(h.T("done"))
	})
	if want := []string{"Savings", "Mortgage", "Checking"}; !slices.Equal(names, want) {
		t.Errorf("got %v, want %v", names, want)
	}
	for _, name := range all {
		if strings.Contains(name, "web.kind") {
			t.Errorf("%s has no name", name)
		}
	}
}
