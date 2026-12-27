// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"fmt"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
)

var abreastPlace = [maxFacts]ds.Lazy{
	{Build: func() css.Sheet { return css.Style(css.Decls("--place: 3")) }},
	{Build: func() css.Sheet { return css.Style(css.Decls("--place: 4")) }},
	{Build: func() css.Sheet { return css.Style(css.Decls("--place: 5")) }},
	{Build: func() css.Sheet { return css.Style(css.Decls("--place: 6")) }},
	{Build: func() css.Sheet { return css.Style(css.Decls("--place: 7")) }},
}

// factsAbreast are the facts of a row in columns of their own where the list is wide.
func factsAbreast(ctx context.Context, item rx.Read[Row]) h.Node {
	peek := item.Peek().Facts
	n := min(len(peek), maxFacts)
	line := make([]h.Item, 1, 1+n)
	line[0] = abreastStyle.Sheet()
	for i := range n {
		fact := func(t *rx.Track) Fact { return at(item.Get(t).Facts, i) }
		var sign h.Item = h.Fragment()
		if peek[i].Sign != "" {
			sign = factSign(ctx, fact)
		}
		line = append(line, h.Span(abreastFact.Sheet(), abreastPlace[i].Sheet(), h.BindAttr("data-none", func(t *rx.Track) string { return boolText(fact(t).Text == "") }),
			toneAttr(func(t *rx.Track) Tone { return fact(t).Tone }), sign, h.Text(func(t *rx.Track) string { return fact(t).Text })))
	}
	return h.Div(line...)
}

// firstWords is the first fact from i on that says something, or maxFacts when none does.
func firstWords(facts []Fact, i int) int {
	for ; i < maxFacts; i++ {
		if at(facts, i).Text != "" {
			return i
		}
	}
	return maxFacts
}

// titleEnd is the grid line where the title of a row with its facts abreast ends. It runs across the
// columns of facts that say nothing, unless the buttons stand there.
func titleEnd(r Row) int {
	if len(r.Actions) > 0 || r.Switch != nil {
		return firstFact
	}
	if first := firstWords(r.Facts, 0); first < maxFacts {
		return firstFact + first
	}
	return afterFacts + 1
}

// buttonsPlace is where the buttons of a row with its facts abreast stand: from its first fact that
// says nothing to the next that does. A row with all its facts has them behind these.
func buttonsPlace(r Row) string {
	start := 0
	for start < maxFacts && at(r.Facts, start).Text != "" {
		start++
	}
	end := firstWords(r.Facts, start)
	if end == maxFacts {
		return fmt.Sprintf("%d / %d", firstFact+start, afterFacts+1)
	}
	return fmt.Sprintf("%d / %d", firstFact+start, firstFact+end)
}

// inFactPlace puts the buttons of a row at buttonsPlace, in a list that has its facts abreast.
func inFactPlace(o RowsOpts, item rx.Read[Row]) h.Item {
	if !o.Abreast {
		return h.Group()
	}
	return h.Group(h.Data("abreast", "true"), css.BindProp("--place", func(t *rx.Track) string { return buttonsPlace(item.Get(t)) }))
}
