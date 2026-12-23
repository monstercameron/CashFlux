// SPDX-License-Identifier: MIT

package todo

import (
	"context"
	"strconv"

	"github.com/monstercameron/CashFlux/internal/kernel/tasks"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// opening says whether anything is late and what is next. The titles people gave stand in the note:
// one of them can be longer than an answer may be. An empty list has no answer: the empty view
// speaks for it.
func opening(ctx context.Context, page tasks.Page) *design.Opening {
	var todo, day design.Part
	if next := page.Next; next != nil {
		todo = design.Word("todo", titleOf(ctx, next.Wording))
		day = design.Word("day", design.Day(ctx, next.Due, page.Today))
	}
	var answer []design.Sentence
	switch counts := page.Counts; page.Standing {
	case tasks.Behind:
		answer = append(answer, count("web.todo.answer.late", counts.Overdue, design.Bad), design.SayCount("web.todo.answer.oldest", counts.Overdue, todo, day))
		if counts.DueToday > 0 {
			answer = append(answer, design.SayCount("web.todo.answer.alsoToday", counts.DueToday))
		}
	case tasks.Busy:
		answer = append(answer, count("web.todo.answer.today", counts.DueToday, design.Plain), design.Say("web.todo.answer.noneLate"))
	case tasks.OnTrack:
		if page.Next != nil {
			answer = append(answer, design.Say("web.todo.answer.noneToday"), design.Say("web.todo.answer.next", todo, day))
		} else {
			answer = append(answer, count("web.todo.answer.open", counts.Open, design.Plain), design.SayCount("web.todo.answer.noDays", counts.Open))
		}
	case tasks.AllDone:
		answer = append(answer, design.Say("web.todo.answer.done"))
	default:
		return nil
	}
	return &design.Opening{Answer: answer}
}

// count is a sentence about a number of to-dos, set in bold.
func count(key string, n int, tone design.Tone) design.Sentence {
	return design.SayCount(key, n, design.Figure("count", strconv.Itoa(n), tone))
}
