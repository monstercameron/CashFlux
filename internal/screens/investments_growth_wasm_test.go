// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel/investments"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/GoWebComponents/v8/testkit/render"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

type growthTestID struct{ tag, id string }

// The change under the chart is what was earned: money that was paid in is no gain (#627).
func TestInvestGrowthHeadlineSaysWhatWasEarned(t *testing.T) {
	usd := func(amount int64) money.Money { return money.New(amount, "USD") }
	known := []growthTestID{{"span", "invest-growth-now"}, {"span", "invest-growth-delta"}, {"p", "invest-growth-paid"}}
	tests := []struct {
		name      string
		result    *investments.Result
		want      []string
		wantNodes []growthTestID
	}{
		{
			name:      "a gain beside what was paid in",
			result:    &investments.Result{Start: usd(10000), In: usd(2000), Out: usd(0), Earned: usd(500), Now: usd(12500)},
			want:      []string{"$125.00", "▲ $5.00", "$20.00 was paid in"},
			wantNodes: known,
		},
		{
			name:      "a loss although the balance rose",
			result:    &investments.Result{Start: usd(10000), In: usd(5000), Out: usd(0), Earned: usd(-2500), Now: usd(12500)},
			want:      []string{"$125.00", "▼ −$25.00"},
			wantNodes: known,
		},
		{
			name:      "no figure is not zero",
			want:      []string{"Growth history unavailable", "Change unavailable"},
			wantNodes: []growthTestID{{"p", "invest-growth-current-unavailable"}, {"p", "invest-growth-change-unavailable"}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := render.New(t)
			defer f.Cleanup()
			f.Render(ui.CreateElement(investGrowthHeadline, investGrowthHeadlineProps{Result: tt.result}))
			f.Stabilize()
			for _, text := range tt.want {
				if !strings.Contains(f.Text(), text) {
					t.Errorf("render is missing %q: %s", text, f.Text())
				}
			}
			for _, want := range tt.wantNodes {
				if node := byTestID(f, want.tag, want.id); node == nil {
					t.Errorf("missing %s data-testid %q", want.tag, want.id)
				}
			}
		})
	}
}
