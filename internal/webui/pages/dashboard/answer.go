// SPDX-License-Identifier: MIT

package dashboard

import (
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// opening says how the month goes, and which currencies that leaves out.
func opening(s dashboard.Page) *design.Opening {
	if s.Today.IsZero() || s.Empty {
		return nil
	}
	answer := []design.Sentence{
		design.Say("web.dashboard.answer.month",
			design.Figure("in", design.AmountText(s.Period.Income.Amount), design.Plain),
			design.Figure("out", design.AmountText(s.Period.Spending.Amount), design.Plain),
			design.Word("month", s.Today.Format("January"))),
		design.Say("web.dashboard.answer.worth", design.Figure("amount", design.AmountText(s.Worth.Net.Amount), design.Plain)),
	}
	missing := slices.Concat(s.Period.Income.Missing, s.Period.Spending.Missing, s.Worth.Net.Missing)
	if len(missing) > 0 {
		slices.Sort(missing)
		answer = append(answer, design.Say("web.dashboard.missing", design.Word("currencies", strings.Join(slices.Compact(missing), ", "))))
	}
	return &design.Opening{Answer: answer}
}
