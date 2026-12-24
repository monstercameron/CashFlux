// SPDX-License-Identifier: MIT

package toolperm

import (
	"strings"
	"testing"
)

func TestOnlyADeclaredLocalReadRunsWithoutAsking(t *testing.T) {
	var zero Effect
	for _, e := range []Effect{zero, EffectUndeclared, EffectSends, EffectWrite, Effect(99), Effect(-1)} {
		if !e.NeedsApproval() {
			t.Errorf("effect %d runs without asking", e)
		}
	}
	if EffectLocalRead.NeedsApproval() {
		t.Error("a local read asks for approval")
	}
}

func TestEffectOf(t *testing.T) {
	for tool, want := range map[string]Effect{
		"web_search":         EffectSends,
		"fetch_webpage":      EffectSends,
		" fetch_webpage ":    EffectSends,
		"financial_summary":  EffectLocalRead,
		"delete_transaction": EffectWrite,
		"a_tool_added_later": EffectUndeclared,
		"":                   EffectUndeclared,
	} {
		if got := EffectOf(tool); got != want {
			t.Errorf("EffectOf(%q) = %d, want %d", tool, got, want)
		}
	}
	for tool := range rules {
		if localReads[tool] || sends[tool] {
			t.Errorf("%s is declared both as a change and as something else", tool)
		}
	}
	for tool := range sends {
		if localReads[tool] {
			t.Errorf("%s is declared both as sending and as a local read", tool)
		}
	}
}

func TestDecliningASearchIsNotReportedAsADeclinedChange(t *testing.T) {
	if got := EffectSends.Declined(); strings.Contains(got, "change") || !strings.Contains(got, "nothing was sent") {
		t.Errorf("declined search reads %q", got)
	}
	if got := EffectWrite.Declined(); !strings.Contains(got, "declined this change") {
		t.Errorf("declined write reads %q", got)
	}
}
