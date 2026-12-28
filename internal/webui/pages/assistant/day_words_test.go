// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package assistant_test

import (
	"context"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel/assistant"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/assistant"
)

// A finding of today says "today" and not "on today".
func TestAFindingSaysItsDay(t *testing.T) {
	for days, want := range map[int]string{
		0:  "at Hotel Schweizerhof today is far more than usual",
		-1: "at Hotel Schweizerhof yesterday is far more than usual",
		-9: "at Hotel Schweizerhof on Dec ",
	} {
		s := open(t, largeOn{page.Example(), days}, "/assistant?view=insights")
		s.WaitFor(want, has(s, want))
	}
}

// largeOn has one finding: a large payment so many days from today.
type largeOn struct {
	assistant.API
	days int
}

func (l largeOn) Insights(ctx context.Context) (assistant.Insights, error) {
	out, err := l.API.Insights(ctx)
	for _, f := range out.Findings {
		if f.Says.Kind == assistant.FoundLarge {
			f.Says.Day = out.Today.AddDate(0, 0, l.days)
			out.Findings = []assistant.Finding{f}
			break
		}
	}
	return out, err
}
