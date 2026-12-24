// SPDX-License-Identifier: MIT

package i18n_test

import (
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/i18n"
	"github.com/monstercameron/CashFlux/internal/kernel/reports"
)

// Every problem the reports area can report has words, and not only its code.
func TestReportsProblemsHaveWords(t *testing.T) {
	bundle := i18n.DefaultBundle()
	for _, code := range []string{reports.ProblemName, reports.ProblemRate, reports.ProblemAmount, reports.ProblemCategory} {
		if text := bundle.T(i18n.English, code); text == code || strings.Contains(text, "%!") || strings.Contains(text, "%%") {
			t.Errorf("%s says %q", code, text)
		}
	}
}
