// SPDX-License-Identifier: MIT

package kerneltext_test

import (
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel/reports"
	"github.com/monstercameron/CashFlux/internal/kerneltext"
)

// Every problem the reports area can report has words, and not only its code.
func TestReportsProblemsHaveWords(t *testing.T) {
	for _, code := range []string{reports.ProblemName, reports.ProblemRate, reports.ProblemAmount, reports.ProblemCategory} {
		if text := kerneltext.Say(code); text == code || strings.Contains(text, "%!") || strings.Contains(text, "%%") {
			t.Errorf("%s says %q", code, text)
		}
	}
}
