// SPDX-License-Identifier: MIT

package appstate

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/ai"
)

func TestTheMonthlyLimitIsReachedByWhatIsBooked(t *testing.T) {
	var none *App
	if none.AISpendLimitReached() {
		t.Error("reached without a household")
	}
	app := newTestAppAt(t, time.Now())
	use := ai.Usage{PromptTokens: 1000, CompletionTokens: 1000, TotalTokens: 2000}
	cost, priced := ai.EstimateCostUSD("gpt-5.4-mini", use)
	if !priced || cost <= 0 {
		t.Fatalf("the model has no price: %v", cost)
	}
	app.RecordAISpend("smart", "gpt-5.4-mini", use)
	for limit, want := range map[float64]bool{0: false, 2 * cost: false, cost: true, cost / 2: true} {
		if err := app.SetAISpendCap(limit); err != nil {
			t.Fatal(err)
		}
		if got := app.AISpendLimitReached(); got != want {
			t.Errorf("a limit of %v is reached: %v", limit, got)
		}
	}
}

func TestRecordAISpendSplitUnknownAndMonthRollover(t *testing.T) {
	dec := time.Date(2026, time.December, 31, 23, 59, 0, 0, time.UTC)
	jan := time.Date(2027, time.January, 1, 0, 1, 0, 0, time.UTC)
	app := newTestAppAt(t, jan)

	// Prompt+Completion without TotalTokens still records tokens and cost.
	app.RecordAISpendAt("smart", "gpt-5.4-mini", ai.Usage{PromptTokens: 1000, CompletionTokens: 500}, dec)
	decSummary := app.AISpendMonth(dec)
	if decSummary.Calls != 1 || decSummary.Tokens != 1500 || decSummary.UnpricedCalls != 0 || decSummary.CostUSD <= 0 {
		t.Fatalf("December split summary = %+v", decSummary)
	}
	if app.AISpendMonth(jan).Recorded {
		t.Fatal("December booking leaked into January")
	}

	// TotalTokens without split is recorded with unknown cost, not $0.
	app.RecordAISpendAt("smart", "gpt-5.4-mini", ai.Usage{TotalTokens: 400}, jan)
	// Broken call with no token count is also recorded as unknown.
	app.RecordAISpendUnknownAt("other", jan)
	janSummary := app.AISpendMonth(jan)
	if janSummary.Calls != 2 || janSummary.Tokens != 400 || janSummary.UnpricedCalls != 2 {
		t.Fatalf("January unknown summary = %+v", janSummary)
	}
}

// What an answer used has to be booked, or the month looks cheaper than it was (#577).
func TestNoScreenDropsWhatAnAnswerUsed(t *testing.T) {
	dropped := regexp.MustCompile(`_\s+ai\.Usage`)
	for _, folder := range []string{"screens", "app", "uistate"} {
		files, err := filepath.Glob("../" + folder + "/*.go")
		if err != nil || len(files) == 0 {
			t.Fatalf("%s: %d files, %v", folder, len(files), err)
		}
		for _, file := range files {
			text, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.HasSuffix(file, "_test.go") && dropped.Match(text) {
				t.Errorf("%s drops the use of an answer", file)
			}
		}
	}
}
