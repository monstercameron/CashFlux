// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package assistant

import (
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/assistant"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestMonthAnswerWithMissingRateDoesNotSayNoEarlierMonth(t *testing.T) {
	ctx := localeContext(t, "en")
	today := time.Date(2026, time.December, 27, 0, 0, 0, 0, time.UTC)
	before := time.Date(2026, time.November, 27, 0, 0, 0, 0, time.UTC)

	sentences := monthAnswer(ctx, assistant.Insights{
		Today: today,
		Month: assistant.Month{
			Spent:    kernel.Total{Amount: money.New(5584_53, "USD"), Missing: []string{"CHF"}},
			Before:   before,
			Compared: assistant.NotCompared,
		},
	})
	var parts []string
	for _, s := range sentences {
		if s.Key == "web.assistant.month.first" {
			t.Fatalf("monthAnswer used web.assistant.month.first when CHF is missing")
		}
		parts = append(parts, s.String(ctx))
	}
	got := strings.Join(parts, " ")
	if strings.Contains(got, "no earlier month") {
		t.Errorf("monthAnswer said %q, must not claim there is no earlier month", got)
	}
	if !strings.Contains(got, "CHF") || !strings.Contains(got, "exchange rate") {
		t.Errorf("monthAnswer = %q, want mention of CHF and exchange rate", got)
	}

	// Missing rate only in the earlier month must also not claim there is no earlier month.
	priorOnly := monthAnswer(ctx, assistant.Insights{
		Today: today,
		Month: assistant.Month{
			Spent:         kernel.Total{Amount: money.New(5584_53, "USD")},
			Before:        before,
			BeforeMissing: []string{"CHF"},
			Compared:      assistant.NotCompared,
		},
	})
	if len(priorOnly) != 1 || priorOnly[0].Key != "web.assistant.month.uncompared.before" {
		t.Fatalf("priorOnly = %+v, want web.assistant.month.uncompared.before", priorOnly)
	}
	if text := priorOnly[0].String(ctx); !strings.Contains(text, "CHF") || strings.Contains(text, "no earlier month") {
		t.Errorf("priorOnly text = %q", text)
	}
}
