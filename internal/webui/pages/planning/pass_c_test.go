// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package planning_test

import (
	"context"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/planning"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/planning"
)

type refusingBooks struct{ *books }

func (r refusingBooks) Retirement(ctx context.Context, try *planning.Assumptions) (planning.Retirement, error) {
	if try != nil && try.Year != nil && *try.Year == 2990 {
		return planning.Retirement{}, &kernel.InvalidError{Problems: []kernel.Problem{{Field: "year", Code: planning.ProblemYear, Args: []any{2026, 2100}}}}
	}
	if try != nil && try.Added != nil && try.Added.Amount == 2_000_000_000_000_00 {
		return planning.Retirement{}, &kernel.InvalidError{Problems: []kernel.Problem{{Field: "added", Code: planning.ProblemTooLarge}}}
	}
	return r.books.Retirement(ctx, try)
}

func TestPurchaseRejectsNegativePrice(t *testing.T) {
	b := household(t)
	var rc *router.Context
	base := page.Page(b)
	wrapped := func(ctx context.Context, r *router.Context) h.Node {
		rc = r
		return base(ctx, r)
	}
	s := b.app.Open(t, "/planning", "/planning?view=purchase", wrapped, page.Copy)
	s.Fill("Price", "-5")
	s.WaitFor("price marked invalid", func() bool {
		invalid, _ := s.Field("Price").Attr("aria-invalid")
		return invalid == "true"
	})
	says(t, s, "Enter an amount above zero.")
	if q := rc.PeekQuery("amount"); strings.Contains(q, "-5") {
		t.Errorf("negative price leaked into URL query: %q", q)
	}
}

func TestRetirementInvalidYearMarksFieldAndClearsTriedResult(t *testing.T) {
	b := refusingBooks{household(t)}
	s := b.app.Open(t, "/planning", "/planning?view=retirement", page.Page(b), page.Copy)
	says(t, s, "after you stop working in 2051")
	s.Fill("Stop working in", "2055")
	says(t, s, "after you stop working in 2055")

	s.Fill("Stop working in", "2990")
	s.WaitFor("year marked invalid", func() bool {
		invalid, _ := s.Field("Stop working in").Attr("aria-invalid")
		return invalid == "true"
	})
	says(t, s, "Enter a year from 2026 to 2100.", "after you stop working in 2051")
	if strings.Contains(s.Text(), "after you stop working in 2055") {
		t.Errorf("stale tried result 2055 remained after invalid year: %s", s.Text())
	}
}

// The amount that is too large is the one that is marked.
func TestRetirementMarksTheAmountThatIsTooLarge(t *testing.T) {
	b := refusingBooks{household(t)}
	s := b.app.Open(t, "/planning", "/planning?view=retirement", page.Page(b), page.Copy)
	s.Press("button", "More choices")
	marked := func(label string) bool {
		invalid, _ := s.Field(label).Attr("aria-invalid")
		return invalid == "true"
	}
	s.Fill("Added each year", "2000000000000")
	s.WaitFor("the amount to be marked", func() bool { return marked("Added each year") })
	if marked("Spent each year after that") {
		t.Error("the other amount is marked")
	}
}

func TestRetirementIdenticalRangeShowsSingleAmount(t *testing.T) {
	b := household(t)
	b.retirement = func(v *planning.Retirement) {
		v.State = planning.RetirementNoSpending
		v.End = usd(22_400_00)
		v.Lower = &planning.LowerReturn{Return: 400, End: usd(22_400_00)}
	}
	s := b.open(t, "/planning?view=retirement")
	says(t, s, "about $22,400 in today's money.")
	if strings.Contains(s.Text(), "$22,400 to $22,400") {
		t.Errorf("identical range should render single amount: %s", s.Text())
	}

	b.retirement = func(v *planning.Retirement) {
		v.State = planning.RetirementShort
		v.End = usd(22_400_00)
		v.Lower = &planning.LowerReturn{Return: 400, End: usd(22_400_00), LastsYears: v.LastsYears}
	}
	s2 := b.open(t, "/planning?view=retirement")
	says(t, s2, "You would have about $22,400 then, in today's money")
	if strings.Contains(s2.Text(), "$22,400 to $22,400") {
		t.Errorf("identical then-range should render single amount: %s", s2.Text())
	}
}

func TestYearPlanOnceLinesNumberRemoveButtons(t *testing.T) {
	b := household(t)
	s := b.open(t, "/planning?view=year&open=new")
	s.WaitFor("plan form", func() bool { return s.Find("button", "Add an amount") != nil })
	s.Press("button", "Add an amount")
	s.Press("button", "Add an amount")
	s.WaitFor("numbered remove buttons", func() bool {
		return s.Find("button", "Remove line 1") != nil && s.Find("button", "Remove line 2") != nil
	})
}
