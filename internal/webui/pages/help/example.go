// SPDX-License-Identifier: MIT

package help

import (
	"context"
	"strings"

	"github.com/monstercameron/CashFlux/internal/kernel/help"
)

// Example answers with a made-up household, so that the page can be built and looked at before the
// kernel has the area. Only the preview shows it, and it goes away with the first real answer.
func Example() help.API { return example{} }

type example struct{}

func (example) Page(context.Context) (help.Page, error) {
	return help.Page{
		Steps: []help.Step{{ID: help.StepAccount, Done: true}, {ID: help.StepTransaction, Done: true}, {ID: help.StepBudget}, {ID: help.StepGoal}},
		Taken: 2, Next: help.StepBudget,
	}, nil
}

// Find looks for the line as it is typed. The kernel compares word by word and ranks what it finds.
func (example) Find(_ context.Context, line string, entries []help.Entry) ([]string, error) {
	var ids []string
	for _, e := range entries {
		if strings.Contains(strings.ToLower(e.Question+" "+e.Words+" "+e.Answer), strings.ToLower(strings.TrimSpace(line))) {
			ids = append(ids, e.ID)
		}
	}
	return ids, nil
}
