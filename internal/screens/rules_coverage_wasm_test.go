//go:build js && wasm

package screens

import (
	"testing"

	rulekernel "github.com/monstercameron/CashFlux/internal/kernel/rules"
	"github.com/monstercameron/GoWebComponents/v8/testkit/render"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

func TestRuleRowKeepsPreparedCountAndLazyPreview(t *testing.T) {
	previewCalls := 0
	f := render.New(t)
	defer f.Cleanup()
	f.Render(ui.CreateElement(RuleRow, ruleRowProps{
		Rule:           rulekernel.Row{ID: "coverage-row", Text: "cafe", Decided: 3},
		Precedence:     1,
		MaxMatchCount:  5,
		ShowMatchCount: true,
		Matches: func(_ string, limit int) ([]ruleMatchLine, int) {
			previewCalls++
			return []ruleMatchLine{{Date: "Jun 15, 2026", Desc: "Corner Cafe", Amount: "-$4.50"}}, 3
		},
	}))
	if previewCalls != 0 {
		t.Fatalf("preview ran during initial render: %d calls", previewCalls)
	}
	byTestID(f, "button", "rule-matches-btn-coverage-row").Click()
	f.Stabilize()
	if previewCalls != 1 {
		t.Fatalf("preview calls after opening count = %d, want 1", previewCalls)
	}
	if byTestID(f, "div", "rule-matches-list-coverage-row") == nil {
		t.Fatalf("opening the prepared count did not reveal its lazy preview: %s", f.Text())
	}
}
