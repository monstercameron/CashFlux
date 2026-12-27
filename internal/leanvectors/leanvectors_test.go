// SPDX-License-Identifier: MIT

package leanvectors_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/leanvectors"
)

func TestLinesReadsCommittedVectorFile(t *testing.T) {
	lines := leanvectors.Lines(t, "events.tsv")
	if len(lines) < 400 {
		t.Fatalf("events.tsv has %d lines, want >= 400", len(lines))
	}
}
