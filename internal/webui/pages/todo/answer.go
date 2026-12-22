// SPDX-License-Identifier: MIT

package todo

import (
	"context"
	"strconv"

	"github.com/monstercameron/CashFlux/internal/kernel/tasks"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// opening says whether anything is late and what is next. An empty list has no answer: the empty
// view speaks for it.
func opening(ctx context.Context, page tasks.Page) *design.Opening {
	var todo, day design.Part
	if next := page.Next; next != nil {
		todo = design.Word("todo", titleOf(ctx, next.Wording))
		day = design.Word("day", design.Day(ctx, next.Due, page.Today))
	}
	var answer []design.Sentence
	switch page.Standing {
	case tasks.Behind:
		answer = append(answer, count("web.todo.answer.late", page.Counts.Overdue, design.Bad, todo, day))
		if page.Counts.DueToday > 0 {
			answer = append(answer, count("web.todo.answer.alsoToday", page.Counts.DueToday, design.Plain))
		}
	case tasks.Busy:
		answer = append(answer, count("web.todo.answer.today", page.Counts.DueToday, design.Plain, todo))
	case tasks.OnTrack:
		if page.Next != nil {
			answer = append(answer, design.Say("web.todo.answer.next", todo, day))
		} else {
			answer = append(answer, count("web.todo.answer.noDays", page.Counts.Open, design.Plain))
		}
	case tasks.AllDone:
		answer = append(answer, design.Say("web.todo.answer.done"))
	default:
		return nil
	}
	return &design.Opening{Answer: answer}
}

// count is a sentence about a number of to-dos, set in bold.
func count(key string, n int, tone design.Tone, parts ...design.Part) design.Sentence {
	return design.SayCount(key, n, append(parts, design.Figure("count", strconv.Itoa(n), tone))...)
}
