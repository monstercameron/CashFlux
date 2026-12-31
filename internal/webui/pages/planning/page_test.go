// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package planning_test

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/planning"
	"github.com/monstercameron/CashFlux/internal/money"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/planning"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// books answers with the examples, and keeps what the commands change in a kernel, so that Undo and
// the rights of a member are the real ones. The funcs change an answer before the page gets it.
type books struct {
	app        *webuitest.App
	cash       func(*planning.Cash)
	purchase   func(*planning.Purchase)
	year       func(*planning.Year)
	plan       func(*planning.Plan)
	retirement func(*planning.Retirement)
	refuse     atomic.Bool
}

func household(t *testing.T) *books {
	t.Helper()
	return &books{app: webuitest.New(t)}
}

func (b *books) canEdit() bool { return b.app.Kernel.Allows(kernel.EditRecords) }

// now is the example after what was saved.
func (b *books) now(ctx context.Context) (planning.API, error) {
	return kernel.Query(ctx, b.app.Kernel, func(r kernel.Reader) (planning.API, error) {
		area := page.MadeUp()
		for _, name := range []string{"plan", "removed", "retirement"} {
			text, _, err := kernel.Value(r, kernel.Values, name)
			if err != nil || text == "" {
				if err != nil {
					return nil, err
				}
				continue
			}
			switch name {
			case "removed":
				_, err = area.RemovePlan(ctx, text)
			case "retirement":
				var a planning.Assumptions
				if err = json.Unmarshal([]byte(text), &a); err == nil {
					_, err = area.SetRetirement(ctx, a)
				}
			case "plan":
				var draft planning.PlanDraft
				if err = json.Unmarshal([]byte(text), &draft); err == nil {
					// Asking for the plan first would tell the example whom to notify, and every read would
					// set off the next one.
					if slices.Contains([]string{"leave", "cafe", "car", "house"}, draft.ID) {
						_, err = area.EditPlan(ctx, planning.PlanEdit{PlanDraft: draft})
					} else {
						_, err = area.AddPlan(ctx, draft)
					}
				}
			}
			if err != nil {
				return nil, err
			}
		}
		return area, nil
	})
}

// ask reads an answer, sets what the member may do and applies change.
func ask[T any](ctx context.Context, b *books, read func(planning.API) (T, error), canEdit func(*T) *bool, change func(*T)) (T, error) {
	area, err := b.now(ctx)
	if err != nil {
		var none T
		return none, err
	}
	value, err := read(area)
	*canEdit(&value) = b.canEdit()
	if change != nil {
		change(&value)
	}
	return value, err
}

func (b *books) Cash(ctx context.Context, days int) (planning.Cash, error) {
	return ask(ctx, b, func(a planning.API) (planning.Cash, error) { return a.Cash(ctx, days) }, func(c *planning.Cash) *bool { return &c.CanEdit }, b.cash)
}

func (b *books) Purchase(ctx context.Context, try planning.PurchaseTry) (planning.Purchase, error) {
	return ask(ctx, b, func(a planning.API) (planning.Purchase, error) { return a.Purchase(ctx, try) }, func(p *planning.Purchase) *bool { return &p.CanEdit }, b.purchase)
}

func (b *books) Year(ctx context.Context, less string) (planning.Year, error) {
	return ask(ctx, b, func(a planning.API) (planning.Year, error) { return a.Year(ctx, less) }, func(y *planning.Year) *bool { return &y.CanEdit }, b.year)
}

func (b *books) Retirement(ctx context.Context, try *planning.Assumptions) (planning.Retirement, error) {
	if b.refuse.Load() {
		return planning.Retirement{}, &kernel.InvalidError{Problems: []kernel.Problem{{Field: "year", Code: "events.problem.firstDay"}}}
	}
	return ask(ctx, b, func(a planning.API) (planning.Retirement, error) { return a.Retirement(ctx, try) }, func(v *planning.Retirement) *bool { return &v.CanEdit }, b.retirement)
}

func (b *books) Plan(ctx context.Context, id string) (planning.Plan, error) {
	return ask(ctx, b, func(a planning.API) (planning.Plan, error) { return a.Plan(ctx, id) }, func(p *planning.Plan) *bool { return &p.CanEdit }, b.plan)
}

func (b *books) PlanForm(ctx context.Context, id string) (planning.PlanForm, error) {
	area, err := b.now(ctx)
	if err != nil {
		return planning.PlanForm{}, err
	}
	return area.PlanForm(ctx, id)
}

func (b *books) set(ctx context.Context, name string, value any) (kernel.Receipt, error) {
	return b.app.Kernel.Do(ctx, kernel.Command{Name: "planning.set", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		text, is := value.(string)
		if !is {
			encoded, err := json.Marshal(value)
			if err != nil {
				return err
			}
			text = string(encoded)
		}
		return kernel.SetValue(tx, kernel.Values, name, text)
	}})
}

func (b *books) AddPlan(ctx context.Context, draft planning.PlanDraft) (kernel.Receipt, error) {
	if draft.Monthly == nil && len(draft.Once) == 0 {
		return kernel.Receipt{}, &kernel.InvalidError{Problems: []kernel.Problem{{Field: "monthly", Code: planning.ProblemEmpty}}}
	}
	return b.set(ctx, "plan", draft)
}

func (b *books) EditPlan(ctx context.Context, edit planning.PlanEdit) (kernel.Receipt, error) {
	return b.set(ctx, "plan", edit.PlanDraft)
}

func (b *books) RemovePlan(ctx context.Context, id string) (kernel.Receipt, error) {
	return b.set(ctx, "removed", id)
}

func (b *books) SetRetirement(ctx context.Context, a planning.Assumptions) (kernel.Receipt, error) {
	return b.set(ctx, "retirement", a)
}

func (b *books) open(t *testing.T, address string) *webuitest.Screen {
	t.Helper()
	return b.app.Open(t, "/planning", address, page.Page(b), page.Copy)
}

func says(t *testing.T, s *webuitest.Screen, texts ...string) {
	t.Helper()
	for _, text := range texts {
		s.WaitFor(text, func() bool { return strings.Contains(s.Text(), text) })
	}
}

func goesTo(t *testing.T, s *webuitest.Screen, links map[string]string) {
	t.Helper()
	for name, want := range links {
		if href, _ := s.Find("link", name).Attr("href"); href != want {
			t.Errorf("%s goes to %q, want %q", name, href, want)
		}
	}
}

// submit presses a button of the drawer that the page has too.
func submit(t *testing.T, s *webuitest.Screen, name string) {
	t.Helper()
	for _, button := range s.QueryAll(`[role="dialog"] button`) {
		if button.Text() == name {
			s.User.Click(button)
			return
		}
	}
	t.Fatalf("the drawer has no %q", name)
}

func usd(minor int64) money.Money { return money.New(minor, "USD") }

func day(year int, month time.Month, day int) time.Time {
	return time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
}

func TestCash(t *testing.T) {
	s := household(t).open(t, "/planning")
	says(t, s, "At your usual spending, cash may run short on Feb 3, 2027.",
		"You would be down to $754 on Feb 3, 2027, less than you want to keep.",
		"That counts bills and income you entered, not everyday spending.",
		"With your usual $1,380 a month, cash would dip to about $1,270 short on Feb 4, 2027, and about $394 would be left on Feb 20, 2027.",
		"Nothing extra is left to spend before your next income, Jan 5, 2027.",
		"About $3,154 is left on Feb 20, 2027, before everyday spending", "You want to keep at least $1,000.", "Property tax", "And 1 smaller payment",
		"In your accounts now", "$5,778.15 tonight, after what is due today", "Left on Feb 20, 2027, before everyday spending")
	if s.Title() != "Planning" {
		t.Errorf("title %q", s.Title())
	}
	goesTo(t, s, map[string]string{"See what is due": "/recurring", "Change what you keep": "/recurring?open=keep", "Property tax": "/recurring?open=tax"})
	s.Press("button", "90 days")
	says(t, s, "You would be $2,596 short on Mar 2, 2027.", "Your cash runs out on Mar 2, 2027", "That leaves out amounts in CHF, which have no exchange rate.", "And 2 smaller payments", "−$238.30")
	goesTo(t, s, map[string]string{"Add rate for CHF": "/settings?view=currencies", "Flights for the family trip": "/transactions?open=trip"})
	s.Press("button", "30 days")
	says(t, s, "Before everyday spending, your cash stays above about $3,832 until Jan 21, 2027.", "Was due Dec 15")
	if strings.Contains(s.Text(), "smaller") {
		t.Error("the list names all payments and counts others")
	}
	s.Press("link", "How this is worked out")
	says(t, s, "what is late counts today")
}

// The periods stand in their order, whichever is the usual one.
// A payment that may still be booked is not called late, and its day is not said as if it lay ahead.
func TestADayThatHasPassed(t *testing.T) {
	b := household(t)
	b.cash = func(c *planning.Cash) {
		c.Moves, c.Grouped = slices.Clone(c.Moves), slices.Clone(c.Grouped)
		for i := range c.Moves {
			c.Moves[i].Overdue = false
		}
		for i := range c.Grouped {
			c.Grouped[i].Overdue = false
		}
	}
	s := b.open(t, "/planning?days=30")
	says(t, s, "Due since Dec 15")
	if text := s.Text(); strings.Contains(text, "Was due") || strings.Contains(text, ", late") {
		t.Errorf("says that it is late: %s", text)
	}
}

func TestPeriods(t *testing.T) {
	s := household(t).open(t, "/planning")
	says(t, s, "Property tax")
	var periods []string
	for _, button := range s.QueryAll("button") {
		if strings.HasSuffix(button.Text(), " days") {
			periods = append(periods, button.Text())
			if pressed, _ := button.Attr("aria-pressed"); (pressed == "true") != (button.Text() == "60 days") {
				t.Errorf("%s has aria-pressed %q", button.Text(), pressed)
			}
		}
	}
	if want := []string{"30 days", "60 days", "90 days"}; !slices.Equal(periods, want) {
		t.Errorf("periods %q, want %q", periods, want)
	}
}

// Every view has headings without a gap, and at most one picture.
func TestHeadings(t *testing.T) {
	for address, want := range map[string]string{
		"/planning": "All bills", "/planning?view=purchase&amount=2400": "How this adds up", "/planning?view=year": "Open a café", "/planning?view=retirement": "What it takes",
	} {
		t.Run(address, func(t *testing.T) {
			s := household(t).open(t, address)
			says(t, s, want)
			if n := len(s.QueryAll("[data-showpiece]")); n > 1 {
				t.Errorf("%d pictures", n)
			}
			if n := len(s.QueryAll("h2")); n == 0 {
				t.Error("no heading under the title")
			}
			if n := len(s.QueryAll("h3, h4")); n > 0 {
				t.Errorf("%d headings below the second level", n)
			}
		})
	}
}

func TestCashAnswers(t *testing.T) {
	for want, change := range map[string]func(*planning.Cash){
		"You would be $12 short tomorrow. That counts bills and income you entered, not everyday spending. Nothing extra": func(c *planning.Cash) {
			c.State, c.Everyday = planning.CashRunsOut, nil
			c.Trouble = planning.DayAmount{Day: c.Today.AddDate(0, 0, 1), Amount: usd(12_00)}
		},
		"Nothing extra is left to spend before your next income, Jan 5, 2027: $740 is for your goals.": func(c *planning.Cash) {
			c.Daily.State = planning.DailyGoals
		},
		"you can spend about $149 a day until your next income, Jan 5, 2027.": func(c *planning.Cash) {
			c.Daily.State, c.Daily.Amount, c.Daily.Tight = planning.DailyFree, usd(149_00), true
		},
		"With your usual $1,380 a month, you would be about $20 short on Feb 20, 2027.": func(c *planning.Cash) {
			short := usd(-20_00)
			c.WithEveryday = &short
		},
		"Set an amount to keep":             func(c *planning.Cash) { c.State, c.Keep = planning.CashLasts, nil },
		"See how long your cash lasts":      func(c *planning.Cash) { c.State = planning.CashNothingDue },
		"Try a decision before you make it": func(c *planning.Cash) { c.State, c.Missing = planning.CashNoAccount, nil },
		"Your accounts are in CHF, and there is no exchange rate": func(c *planning.Cash) {
			*c = planning.Cash{State: planning.CashNoAccount, CanEdit: true, Missing: []string{"CHF"}}
		},
	} {
		t.Run(want, func(t *testing.T) {
			b := household(t)
			b.cash = change
			says(t, b.open(t, "/planning"), want)
		})
	}
}

func TestPurchase(t *testing.T) {
	s := household(t).open(t, "/planning?view=purchase")
	says(t, s, "You can spend $1,284 until Dec 31. You usually keep about $640 a month.")
	s.Fill("Price", "2400")
	says(t, s, "Not now. You are $1,116 short. At your usual pace it fits in April 2027.", "Missing")
	goesTo(t, s, map[string]string{"Save up for it": "/goals?amount=2400.00&by=2027-04&open=new"})
	s.Fill("Price", "250")
	says(t, s, "Yes. You would still have $1,034 to spend until Dec 31.")
	s.Press("link", "How this is worked out")
	says(t, s, "the average of the last 3 whole months", "Your goals ask for $300 a month")
}

func TestPurchaseLater(t *testing.T) {
	s := household(t).open(t, "/planning?view=purchase&amount=2400&month=2027-06")
	says(t, s, "Yes, at your usual pace. In June 2027 you would have about $924 left to spend.", "6 usual months", "Set aside for goals until then")
}

func TestPurchaseAnswers(t *testing.T) {
	never := func(why planning.Stuck, kept int64) func(*planning.Purchase) {
		return func(p *planning.Purchase) { p.State, p.Stuck, p.Pace.Kept = planning.PurchaseNever, why, usd(kept) }
	}
	early := func(change func(*planning.Purchase)) func(*planning.Purchase) {
		return func(p *planning.Purchase) {
			change(p)
			p.Month, p.Sooner = day(2027, time.June, 1), &planning.Sooner{Left: usd(100_00)}
		}
	}
	touches := func(state planning.PurchaseState, kind planning.TouchedKind, name string) func(*planning.Purchase) {
		return func(p *planning.Purchase) {
			p.State, p.By = state, day(2027, time.April, 1)
			p.Ahead.Touches = &planning.Touched{Kind: kind, Name: name, Short: usd(120_00), Day: day(2027, time.April, 3)}
		}
	}
	for want, change := range map[string]func(*planning.Purchase){
		"about $210 more goes out than comes in each month":             never(planning.StuckOverspent, -210_00),
		"about as much goes out as comes in each month":                 never(planning.StuckEven, 0),
		"your goals ask for a part of the $300 that is left":            never(planning.StuckGoals, 300_00),
		"With about $5 left each month, you would need more than fifty": never(planning.StuckLong, 5_00),
		"You have nothing left to spend until Dec 31.":                  func(p *planning.Purchase) { p.State, p.Free.Amount = planning.PurchaseNoPrice, usd(0) },
		"You have spent $40 more than you can until Dec 31.": func(p *planning.Purchase) {
			over := usd(40_00)
			p.State, p.Overspent = planning.PurchaseNoPrice, &over
		},
		"Yes, but on Apr 3, 2027 you would be $120 short for Car insurance.":    touches(planning.PurchaseFits, planning.TouchedBill, "Car insurance"),
		"Yes, but on Apr 3, 2027 the money for Car repair would be $120 short.": touches(planning.PurchaseFits, planning.TouchedGoal, "Car repair"),
		"Yes, but it costs $120 more than you have today.":                      touches(planning.PurchaseFits, planning.TouchedCash, ""),
		"Yes, but on Apr 3, 2027 you are short for Rent already, and would then be $120 short.": func(p *planning.Purchase) {
			touches(planning.PurchaseFits, planning.TouchedBill, "Rent")(p)
			p.Ahead.Touches.Already = true
		},
		"Yes, but on Apr 3, 2027 you would have $120 less than the amount you keep":       touches(planning.PurchaseFits, planning.TouchedKeep, ""),
		"If you buy it now, on Apr 3, 2027 the money for Car repair would be $120 short.": touches(planning.PurchaseLater, planning.TouchedGoal, "Car repair"),
		"If you buy it now, on Apr 3, 2027 the money for your goals would be $120 short.": touches(planning.PurchaseLater, planning.TouchedGoal, ""),
		"It fits now, with $100 left to spend until":                                      early(never(planning.StuckOverspent, -210_00)),
		"In June 2027 you would be about $":                                               early(never(planning.StuckEven, 0)),
		"short. About $210 more goes out than":                                            early(never(planning.StuckOverspent, -210_00)),
		"short. About as much goes out as":                                                early(never(planning.StuckEven, 0)),
		"short. Your goals ask for a part of the":                                         early(never(planning.StuckGoals, 300_00)),
		"short. Only about $5 is left each month":                                         early(never(planning.StuckLong, 5_00)),
		"short. You usually keep about $2,400 a month, and about $2,900 of debt payments go out of that.": early(func(p *planning.Purchase) {
			never(planning.StuckOverspent, -500_00)(p)
			p.Pace.Before, p.Pace.Debts = usd(2_400_00), new(usd(2_900_00))
		}),
		"It fits in January 2027, with about $100 left to spend. In June 2027 you would be about $": func(p *planning.Purchase) {
			early(never(planning.StuckEven, 0))(p)
			p.Sooner.Month = day(2027, time.January, 1)
		},
		"short. At your usual pace it fits again in April 2028.": early(func(p *planning.Purchase) { p.State, p.By = planning.PurchaseLater, day(2028, time.April, 1) }),
		"It never fits at your usual pace: you usually keep about $2,400 a month, and about $2,900 of debt payments go out of that.": func(p *planning.Purchase) {
			never(planning.StuckOverspent, -500_00)(p)
			p.Pace.Before, p.Pace.Debts = usd(2_400_00), new(usd(2_900_00))
		},
		"is needed to look ahead. You have one on Feb 1, 2027. Until then": func(p *planning.Purchase) {
			p.State, p.Pace, p.Lines, p.Ready = planning.PurchaseNoPace, nil, nil, day(2027, time.February, 1)
		},
		"short. A whole month of records": func(p *planning.Purchase) {
			p.State, p.Pace, p.Ready = planning.PurchaseNotNow, nil, day(2027, time.February, 1)
		},
	} {
		t.Run(want, func(t *testing.T) {
			b := household(t)
			b.purchase = change
			says(t, b.open(t, "/planning?view=purchase&amount=2400"), want)
		})
	}
}

func TestYear(t *testing.T) {
	s := household(t).open(t, "/planning?view=year")
	says(t, s, "Your net worth would be about $55,890 in December 2027. That is $7,680 more than today, at your usual pace.", "You usually keep about $640 a month", "with prices rising 3% a year", "Open a café", "Runs out in May 2027")
	s.Fill("Spend less each month", "150")
	says(t, s, "Your net worth would be about $57,690 in December 2027. That is $1,800 more than at your usual pace, by spending $150 less a month.", "Spending $150 less each month")
	s.Fill("Spend less each month", "9000")
	says(t, s, "You usually spend $4,560 a month, so that is the most you can save.")
}

func TestYearAnswers(t *testing.T) {
	for want, change := range map[string]func(*planning.Year){
		"in December 2027. That is $80 less than today": func(y *planning.Year) { y.State, y.Change = planning.YearDown, usd(80_00) },
		"would stay at about $55,890":                   func(y *planning.Year) { y.State = planning.YearSame },
		"owe more than you own from March 2027":         func(y *planning.Year) { y.State, y.BelowFrom = planning.YearBelowZero, day(2027, time.March, 31) },
		"No plans yet.":                                 func(y *planning.Year) { y.Plans = nil },
		"You have one on Feb 1, 2027.": func(y *planning.Year) {
			*y = planning.Year{Today: y.Today, State: planning.YearNoPace, Now: y.Now, Past: y.Past, Ready: day(2027, time.February, 1)}
		},
		"and there is no exchange rate. Add one to see what lies ahead.": func(y *planning.Year) {
			*y = planning.Year{State: planning.YearNoAccount, Missing: []string{"CHF"}, Plans: y.Plans}
		},
	} {
		t.Run(want, func(t *testing.T) {
			b := household(t)
			b.year = change
			says(t, b.open(t, "/planning?view=year"), want)
		})
	}
}

func TestReadAPlan(t *testing.T) {
	s := household(t).open(t, "/planning?view=year&open=cafe")
	says(t, s, "The money would run out in May 2028. The plan would end about $2,500 short.", "Family loan, September 2027", "Nothing happens to the money but what is listed here.")
	s = household(t).open(t, "/planning?view=year&open=leave")
	says(t, s, "in January 2028.", "less than at your usual pace.", "Everything else goes on as in your usual month.")
	s = household(t).open(t, "/planning?view=year&open=house")
	says(t, s, "This plan does not say when it starts", "The monthly amount changes by 3% once a year.", "The money earns 4% a year")
	b := household(t)
	b.plan = func(p *planning.Plan) {
		*p = planning.Plan{PlanRow: planning.PlanRow{ID: p.ID, Name: p.Name, State: planning.PlanUnknown}, Today: p.Today}
	}
	b.year = func(y *planning.Year) {
		y.Plans[0] = planning.PlanRow{ID: y.Plans[0].ID, Name: y.Plans[0].Name, State: planning.PlanUnknown}
	}
	says(t, b.open(t, "/planning?view=year&open=car"), "Cannot be worked out", "The amounts or percentages of this plan cannot be worked with.")
	s = household(t).open(t, "/planning?view=year&open=nobody")
	s.Find("button", "Close")
}

func TestAddAPlan(t *testing.T) {
	s := household(t).open(t, "/planning?view=year&amount=150")
	says(t, s, "by spending $150 less a month")
	s.Press("button", "Save as a plan")
	s.WaitFor("the amount tried", func() bool { return strings.HasPrefix(s.Field("By how much").Value(), "150") })
	s.Fill("Name", "Eat at home")
	submit(t, s, "Add plan")
	says(t, s, "Plan added", "Eat at home")
	s.Press("button", "Undo")
	s.WaitFor("the plan to go", func() bool { return !strings.Contains(s.Text(), "Eat at home") })
}

func TestEditAPlan(t *testing.T) {
	s := household(t).open(t, "/planning?view=year&open=car")
	says(t, s, "recover to about")
	s.Press("button", "Edit")
	s.Fill("Name", "Buy a used car")
	s.Press("button", "Save changes")
	says(t, s, "Changes saved", "Buy a used car", "recover to about")
}

func TestDeleteAPlan(t *testing.T) {
	s := household(t).open(t, "/planning?view=year&open=car")
	says(t, s, "recover to about")
	s.Press("button", "More")
	s.Press("menuitem", "Delete plan")
	says(t, s, "Plan deleted")
	s.WaitFor("the plan to go", func() bool { return !strings.Contains(s.Text(), "Replace the car") })
	s.Press("button", "Undo")
	says(t, s, "Replace the car")
}

func TestRetirement(t *testing.T) {
	s := household(t).open(t, "/planning?view=retirement")
	says(t, s, "after you stop working in 2051.", "in today's money, and spend $52,000 a year.", "About $1,300,000", "41 of 100", "In 2051", "not a promise")
	if bands := s.QueryAll(`path[data-range="likely"]`); len(bands) != 1 {
		t.Errorf("retirement chart has %d likely range bands, want 1", len(bands))
	}
	before := s.Text()
	if strings.Contains(before, "Added each year") {
		t.Error("Retirement asks for more than the year at first")
	}
	s.Press("button", "More choices")
	says(t, s, "Added each year", "An assumption, not a promise.")
	s.Press("button", "More choices")
	s.WaitFor("the fields to be folded again", func() bool { return s.Text() == before })
	s.Fill("Stop working in", "2056")
	says(t, s, "after you stop working in 2056")
	s.Press("button", "Back to saved")
	s.WaitFor("the saved answer", func() bool { return s.Text() == before || strings.Contains(s.Text(), "after you stop working in 2051") })
	s.Fill("Stop working in", "2056")
	says(t, s, "after you stop working in 2056")
	s.Press("button", "Save")
	says(t, s, "Retirement plan saved")
	s.WaitFor("the sheet to hold what is saved", func() bool { return !strings.Contains(s.Text(), "Back to saved") })
	s.Press("button", "Undo")
	says(t, s, "after you stop working in 2051")
}

// Whoever goes back while the kernel still works on what was tried keeps what is saved: the late
// answer belongs to a sheet that is gone.
func TestALateAnswerDoesNotBringTheTriedYearBack(t *testing.T) {
	b := household(t)
	asked, answer := make(chan struct{}), make(chan struct{})
	var once sync.Once
	b.retirement = func(v *planning.Retirement) {
		if v.Used.Year != nil && *v.Used.Year == 2056 {
			once.Do(func() { close(asked) })
			<-answer
		}
	}
	s := b.open(t, "/planning?view=retirement")
	says(t, s, "after you stop working in 2051.")
	s.Fill("Stop working in", "2056")
	select {
	case <-asked:
	case <-time.After(10 * time.Second):
		t.Fatal("nobody asked about 2056")
	}
	s.Press("button", "Back to saved")
	s.WaitFor("the saved year in the field", func() bool { return s.Field("Stop working in").Value() == "2051" })
	close(answer)
	for end := time.Now().Add(300 * time.Millisecond); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		s.Flush()
		if strings.Contains(s.Text(), "after you stop working in 2056") {
			t.Fatal("the year that was given up is back")
		}
	}
	says(t, s, "after you stop working in 2051.")
}

// The answer about one year comes when the field already says another. The page never shows the first.
func TestALateAnswerIsNotShownForAnotherYear(t *testing.T) {
	b := household(t)
	asked, answer := make(chan struct{}), make(chan struct{})
	var times atomic.Int32
	b.retirement = func(v *planning.Retirement) {
		if v.Used.Year != nil && *v.Used.Year == 2056 && times.Add(1) == 1 {
			close(asked)
			<-answer
		}
	}
	s := b.open(t, "/planning?view=retirement")
	says(t, s, "after you stop working in 2051.")
	s.Fill("Stop working in", "2056")
	select {
	case <-asked:
	case <-time.After(10 * time.Second):
		t.Fatal("nobody asked about 2056")
	}
	s.Fill("Stop working in", "2057")
	close(answer)
	says(t, s, "after you stop working in 2057.")
	if n := times.Load(); n != 1 {
		t.Errorf("the page asked %d times about 2056, and only the sheet had to", n)
	}
}

func TestAddWhatWasKept(t *testing.T) {
	b := household(t)
	b.retirement = func(v *planning.Retirement) {
		if v.Used.Added.Amount != 6_200_00 {
			v.Used.Added = new(usd(0))
			v.Saved.Added = v.Used.Added
		}
	}
	s := b.open(t, "/planning?view=retirement")
	says(t, s, "In the last 12 months you kept about $6,200 after debt payments.", "This is between 4% and 7% a year.", "At 4%")
	s.Press("button", "Add $6,200 a year")
	s.WaitFor("the amount to be taken over", func() bool { return !strings.Contains(s.Text(), "Add $6,200 a year") })
	says(t, s, "Back to saved")
}

func TestTryWhatCannotBeWorkedWith(t *testing.T) {
	b := household(t)
	s := b.open(t, "/planning?view=retirement")
	says(t, s, "after you stop working in 2051")
	b.refuse.Store(true)
	s.Fill("Stop working in", "2990")
	says(t, s, "Choose the first day.", "after you stop working in 2051") // any wording of the kernel
}

func TestRetirementAnswers(t *testing.T) {
	for want, change := range map[string]func(*planning.Retirement){
		"would last about 1 year after":       func(v *planning.Retirement) { v.Lower = nil; v.State, v.LastsYears = planning.RetirementShort, 1 },
		"would not last a year after":         func(v *planning.Retirement) { v.Lower = nil; v.State, v.LastsYears = planning.RetirementShort, 0 },
		"would last more than 30 years after": func(v *planning.Retirement) { v.Lower = nil; v.State = planning.RetirementLasts },
		"Say under More what you would spend": func(v *planning.Retirement) { v.State = planning.RetirementNoSpending },
		"Say when you want to stop working, and the years appear here.": func(v *planning.Retirement) {
			v.State, v.Used.Year, v.Years = planning.RetirementNoYear, nil, nil
		},
		"See if your savings last":                                func(v *planning.Retirement) { *v = planning.Retirement{State: planning.RetirementNoAccount} },
		"Your accounts are in CHF, and there is no exchange rate": func(v *planning.Retirement) { v.State, v.Now.Missing = planning.RetirementNoRate, []string{"CHF"} },
		"would last about 9 to 14 years after": func(v *planning.Retirement) {
			v.State, v.LastsYears, v.Lower.LastsYears = planning.RetirementShort, 14, 9
		},
		"would last from about 22 to more than 30 years after": func(v *planning.Retirement) {
			v.State, v.LastsYears, v.Lower.LastsYears = planning.RetirementLasts, 30, 22
		},
		"so its year keeps moving.Save 2051":                 func(v *planning.Retirement) { v.CountsFromToday = true },
		"These amounts do not reach the $1,300,000 it takes": func(v *planning.Retirement) { v.Reach = planning.ReachNever },
		"You already have the $1,300,000 it takes":           func(v *planning.Retirement) { v.Reach = planning.ReachNow },
		"It takes about $1,300,000. At 7% you would have $":  func(v *planning.Retirement) { v.Reach, v.ReachYear = planning.ReachLater, 2060 },
	} {
		t.Run(want, func(t *testing.T) {
			b := household(t)
			b.retirement = change
			says(t, b.open(t, "/planning?view=retirement"), want)
		})
	}
	t.Run("basis explains horizon rule when NeededByHorizon", func(t *testing.T) {
		b := household(t)
		b.retirement = func(v *planning.Retirement) {
			r, inf := 200, 500
			v.Horizon, v.NeededBy, v.Used.Return, v.Used.Inflation = 40, planning.NeededByHorizon, &r, &inf
		}
		says(t, b.open(t, "/planning?view=retirement&open=basis"),
			"What you need is what lasts 40 years of spending when savings grow 2% and prices rise 5% a year. That is more than the usual rule of a year's spending divided by 4%.")
	})
	t.Run("basis explains share rule when NeededByShare", func(t *testing.T) {
		b := household(t)
		b.retirement = func(v *planning.Retirement) { v.NeededBy = planning.NeededByShare }
		says(t, b.open(t, "/planning?view=retirement&open=basis"),
			"What you need is a year's spending divided by 4%.")
	})
}

func TestViewersOnlyLook(t *testing.T) {
	for address, want := range map[string]string{
		"/planning":                               "You want to keep at least $1,000.",
		"/planning?view=purchase&amount=2400":     "Not now. You are $1,116 short.",
		"/planning?view=year&amount=150&open=car": "recover to about",
		"/planning?view=retirement":               "after you stop working in 2051",
	} {
		t.Run(address, func(t *testing.T) {
			b := household(t)
			b.app.Identity.Become(domain.RoleViewer)
			s := b.open(t, address)
			says(t, s, "You can look at this page, but not change it.", want)
			for _, control := range s.QueryAll("button, a") {
				switch control.Text() {
				case "Change what you keep", "Add rate for CHF", "Save up for it", "Save as a plan", "Add plan", "Edit", "Save":
					t.Errorf("a viewer is offered %q", control.Text())
				case "More choices": // in Retirement it unfolds fields, and anybody can try
					if !strings.Contains(address, "retirement") {
						t.Error("a viewer is offered the menu of a plan")
					}
				}
			}
		})
	}
}
