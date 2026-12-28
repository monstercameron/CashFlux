// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package websync_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/transfer"
)

// homeOrders are the orders in which two devices can sync, and in which the first two of three can.
var homeOrders = [][]int{{0, 1}, {1, 0}, {0, 1, 2}, {1, 0, 2}, {2, 1, 0}}

func homeDeletesGoal(id string) homeDo {
	return func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
		out, err := h.Goals.Remove(ctx, id)
		return out.Receipt, err
	}
}

// A purchase that a goal paid for is undone at once. The goal is what it was before, with no line about it.
func TestAnUndoThatMeetsLeavesNothing(t *testing.T) {
	first := time.Date(2026, 9, 11, 0, 0, 0, 0, time.UTC)
	for name, other := range map[string]homeDo{
		"other buys": homeBuy("o1", "chk", "USD", "c5", 5_00, first.AddDate(0, 0, -1)),
		"other plans": func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
			return h.Goals.SetPlan(ctx, "f0", homeAmount(5_00, "USD"))
		},
	} {
		for _, order := range homeOrders {
			homeStory(t, fmt.Sprintf("%s %v", name, order), max(2, len(order)), func(r *homeRun) {
				r.each = true
				before := r.goalsOf(1)["goals/f0"]
				r.undo(1, r.must(1, "buy", homeBuy("n1", "eur", "EUR", "c1", 36_55, first.AddDate(0, 0, -4))))
				r.must(0, name, other)
				r.meet(order...)
				for i := range r.devs {
					if got := r.goalsOf(i)["goals/f0"]; got != before {
						r.t.Errorf("device %c after the sync\n  %s\nwas\n  %s", 'a'+i, got, before)
					}
				}
			})
		}
	}
}

// A purchase from before a goal began, which no goal paid for, goes or changes and comes back by an Undo. It is no new
// one, and the goal does not pay for it, also when something else was done to it in between, or when both devices knew
// of the change that is taken back.
func TestAnOldPurchaseThatComesBackIsNotPaid(t *testing.T) {
	const old = "x00004" // of c4
	toCategory := func(id string) homeDo {
		return homeEdit(old, func(d *transactions.Draft) { d.CategoryID = id })
	}
	for name, do := range map[string]func(r *homeRun, meet func()){
		"removed": func(r *homeRun, _ func()) { r.undo(0, r.must(0, "remove", homeRemove(old))) },
		"removed once": func(r *homeRun, meet func()) {
			at := r.must(0, "remove", homeRemove(old))
			meet()
			r.undoOnActivity(0, at)
		},
		"moved": func(r *homeRun, _ func()) { r.undo(0, r.must(0, "of c5", toCategory("c5"))) },
		"moved once": func(r *homeRun, meet func()) {
			at := r.must(0, "of c5", toCategory("c5"))
			meet()
			r.undoOnActivity(0, at)
		},
		"twice": func(r *homeRun, _ func()) {
			at := r.must(0, "remove", homeRemove(old))
			r.undo(0, at)
			r.undo(0, r.must(0, "of c5", toCategory("c5")))
		},
		"with another one between": func(r *homeRun, _ func()) {
			at := r.must(0, "of c5", toCategory("c5"))
			r.must(0, "sets more aside", homeAside("s2", "trip", "sav", "USD", 30_00))
			r.undoOnActivity(0, at)
		},
	} {
		for _, order := range homeOrders {
			homeStory(t, fmt.Sprintf("%s %v", name, order), max(2, len(order)), func(r *homeRun) {
				_, err := r.devs[0].host.Goals.Add(r.ctx, goals.Draft{ID: "trip", Name: "Trip", Measure: goals.Money, Currency: "USD", Target: homeAmount(500_00, "USD"),
					Day: r.first.AddDate(0, 6, 0), AccountID: "sav", OwnerID: domain.GroupOwnerID, CategoryID: "c4"})
				r.devs[0].must("add a goal", err)
				r.must(0, "set aside", homeAside("s1", "trip", "sav", "USD", 200_00))
				r.meet()
				do(r, func() { r.meet() })
				want := r.goalsOf(0)["goals of c4 has USD"]
				r.must(1, "buys something else", homeBuy("o1", "chk", "USD", "c5", 5_00, r.first.AddDate(0, 0, -1)))
				r.meet(order...)
				for i := range r.devs {
					if got := r.goalsOf(i); got["goals of c4 has USD"] != want || got["goals of c4 paid USD"] != "" {
						r.t.Errorf("device %c: the goal has %s and paid %q, want %s and nothing", 'a'+i, got["goals of c4 has USD"], got["goals of c4 paid USD"], want)
					}
				}
			})
		}
	}
}

// Somebody deletes the interest or the taxes and insurance that the app booked with a payment. Both stay deleted by the
// same rule, whatever the other device did and whoever syncs first.
func TestADeletedEntryOfALoanStaysDeletedOnBoth(t *testing.T) {
	day := time.Date(2026, 9, 8, 0, 0, 0, 0, time.UTC)
	for _, entry := range []string{"loan-included-loan-2026-09", "loan-interest-loan-2026-09"} {
		for name, other := range map[string]homeDo{
			"other buys":           homeBuy("o1", "chk", "USD", "c5", 5_00, day),
			"other pays the loan":  homeMove("o1", "chk", "USD", "loan", 60_00, nil, day),
			"other pays euro loan": homeMove("o1", "eur", "EUR", "eloan", 60_00, nil, day),
		} {
			for _, met := range []bool{true, false} {
				for _, order := range homeOrders[:2] {
					homeStory(t, fmt.Sprintf("%s %s %v %v", entry[5:10], name, met, order), 2, func(r *homeRun) {
						r.must(0, "pays the loan", homeMove("p1", "chk", "USD", "loan", 400_00, nil, r.first.AddDate(0, 0, -5)))
						if met {
							r.meet()
							r.mark()
						}
						r.must(0, "deletes "+entry, homeRemove(entry))
						r.must(1, name, other)
						r.likeOne(r.meet(order...))
						if slices.ContainsFunc(r.devs[0].data().Transactions, func(x domain.Transaction) bool { return x.ID == entry }) {
							r.t.Errorf("%s is there again", entry)
						}
					})
				}
			}
		}
	}
}

// The interest and the taxes of a payment were deleted. Then one device undoes the payment on Activity, with the
// deletion, and the other one pays in the same month: that payment has them again, whoever syncs first.
func TestWhatALoanBooksComesBackWithTheUndoOfItsDeletion(t *testing.T) {
	for _, entry := range []string{"loan-included-loan-2026-09", "loan-interest-loan-2026-09"} {
		for _, onActivity := range []bool{true, false} {
			for _, order := range homeOrders {
				homeStory(t, fmt.Sprintf("%s %v %v", entry[5:10], onActivity, order), max(2, len(order)), func(r *homeRun) {
					at := r.must(1, "pays the loan", homeMove("p1", "chk", "USD", "loan", 400_00, nil, r.first.AddDate(0, 0, -6)))
					r.must(1, "deletes "+entry, homeRemove(entry))
					r.meet()
					paid := r.steps[at].entry
					r.mark()
					r.must(1, "pays again", homeMove("n11", "chk", "USD", "loan", 410_00, nil, r.first.AddDate(0, 0, -5)))
					if onActivity {
						r.must(0, "undoes p1 on Activity", homeActivity(paid))
					} else {
						r.must(0, "removes p1", homeRemove(transfer.RowID("p1", "in")))
					}
					r.likeOne(r.meet(order...))
					if n := strings.Count(strings.Join(r.loanRows(0), ";"), "estimated"); onActivity && n != 2 {
						r.t.Errorf("the loan has %v, want interest and taxes", r.loanRows(0))
					}
				})
			}
		}
	}
}

// Both open the app on the day of a bill, so that each has booked it, and one booking always gives way. One of them
// deletes a goal that has just paid for a purchase, and the other one sets money aside for it. When the goal stays,
// it has paid for the purchase.
func TestAGoalThatStaysHasPaidWhenBothOpenedTheApp(t *testing.T) {
	for _, how := range []settings.Resolution{settings.ResolveCombine, settings.ResolveHere, settings.ResolveServer} {
		for _, open := range []bool{true, false} {
			for _, order := range homeOrders {
				skew := make([]time.Duration, max(2, len(order)))
				skew[1] = -5 * time.Hour
				homeStoryAt(t, fmt.Sprintf("%s %v %v", how, open, order), skew, func(r *homeRun) {
					r.choose = func() settings.Resolution { return how }
					r.must(1, "uses up f0 and 21.16 of f1", homeBuy("n1", "chk", "USD", "c1", 121_16, r.first))
					r.meet()
					r.mark()
					before := r.goalsOf(0)
					r.day = 2
					r.must(1, "buys for 20.00", homeBuy("n7", "chk", "USD", "c1", 20_00, r.first.AddDate(0, 0, 2)))
					r.must(0, "sets 233.92 aside for f1", homeAside("n10", "f1", "sav", "USD", 233_92))
					r.must(1, "deletes f1", homeDeletesGoal("f1"))
					if open {
						for i := range r.devs {
							r.open(i)
						}
					}
					asked := r.meet(order...)
					has, paid := cents(r.t, r.goalsOf(0)["goals of c1 has USD"]), cents(r.t, r.goalsOf(0)["goals of c1 paid USD"])
					had, was := cents(r.t, before["goals of c1 has USD"]), cents(r.t, before["goals of c1 paid USD"])
					buys, saves := int64(0), int64(0) // unless the choice took them away
					if hasPayment(r.devs[0].data(), "n7") {
						buys = 20_00
					}
					for _, g := range r.devs[0].data().Goals {
						if slices.ContainsFunc(g.Contributions, func(c domain.GoalContribution) bool { return c.ID == "n10" }) {
							saves = 233_92
						}
					}
					if _, stays := r.goalsOf(0)["goals/f1"]; stays && (has != had+saves-buys || paid != was+buys) {
						r.t.Errorf("asked %v, told %v: the goals have %d and paid %d, want %d and %d", asked, r.drops, has, paid, had+saves-buys, was+buys)
					}
				})
			}
		}
	}
}

// "Combine both" gives up the deletion of a goal. What its device bought after the deletion is paid like any purchase,
// for the goal was never gone.
func TestAPurchaseAfterAGivenUpDeletionIsPaid(t *testing.T) {
	for _, order := range [][]int{{0, 1}, {1, 0}} {
		homeStory(t, fmt.Sprintf("%v", order), 2, func(r *homeRun) {
			r.must(1, "deletes f0", homeDeletesGoal("f0"))
			r.meet()
			r.mark()
			r.must(0, "deletes f1", homeDeletesGoal("f1"))
			r.must(0, "buys for 3.33", homeBuy("n1", "chk", "USD", "c1", 3_33, r.first))
			r.must(1, "sets 270.47 aside for f1", homeAside("n2", "f1", "sav", "USD", 270_47))
			r.must(1, "buys something else", homeBuy("n3", "eur", "EUR", "c2", 5_00, r.first))
			r.meet(order...)
			got := r.goalsOf(0)
			if _, stays := got["goals/f1"]; stays && (got["goals of c1 has USD"] != fmt.Sprint(60_00+270_47-3_33) || got["goals of c1 paid USD"] != "333") {
				r.t.Errorf("told %v: the goal has %s and paid %s, want 32714 and 333", r.drops, got["goals of c1 has USD"], got["goals of c1 paid USD"])
			}
		})
	}
}

// Money comes back today for a purchase that a goal paid, and is there for what another device buys. That device meets
// the others after a third one did, so that the commands of the first were done again before.
func TestMoneyBackOfTodayIsThereForTheNextPurchase(t *testing.T) {
	for _, hour := range []time.Duration{-7, 0, 9} { // the first one is at 5:00, 12:00 and 21:00
		for _, order := range homeOrders {
			homeStoryAt(t, fmt.Sprintf("at %d %v", 12+hour, order), []time.Duration{hour * time.Hour, (hour - 7) * time.Hour, (hour - 14) * time.Hour}[:max(2, len(order))], func(r *homeRun) {
				r.each = true
				r.must(0, "19.00 comes back", homeBack("n1", "x00003", 19_00, r.first))
				r.must(1, "buys something else", homeBuy("o1", "chk", "USD", "c5", 5_00, r.first.AddDate(0, 0, -1)))
				r.must(0, "x00000 is of c2", homeEdit("x00000", func(d *transactions.Draft) { d.CategoryID = "c2" }))
				r.must(0, "the money is for x00000", homeLink("x00000", "n1"))
				r.must(len(r.devs)-1, "buys for 95.03", homeBuy("n9", "chk", "USD", "c2", 95_03, r.first.AddDate(0, 0, -4)))
				r.likeOne(r.meet(order...))
			})
		}
	}
}

func cents(t *testing.T, text string) (n int64) {
	t.Helper()
	if text == "" {
		return 0
	}
	if _, err := fmt.Sscan(text, &n); err != nil {
		t.Fatal(err)
	}
	return n
}

// One device takes back that two categories were merged, and with it a later change of three payments. The other one did
// something else in the meantime and syncs first, so that the Undo is done again after it. What it brings back was not
// just bought: a goal that had not paid for it does not pay now.
func TestAnUndoOfAMergeDoneAgainPaysNothingNew(t *testing.T) {
	for _, order := range [][]int{{0, 1}, {1, 0}} {
		homeStory(t, fmt.Sprintf("%v", order), 2, func(r *homeRun) {
			r.must(1, "buys for the whole goal", homeBuy("n1", "jpy", "JPY", "c1", 19_737, r.first))
			r.must(1, "sets aside", homeAside("n2", "f2", "eur", "EUR", 36_55))
			aside := r.steps[len(r.steps)-1].entry
			r.must(1, "merges", homeMerge("c3", "c1"))
			merge := r.steps[len(r.steps)-1].entry
			r.must(1, "changes three", func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
				refs, err := h.Transactions.Refs(ctx, []string{"n1", "x00001", "x00005"})
				if err != nil {
					return kernel.Receipt{}, err
				}
				category := "c4"
				return h.Transactions.Change(ctx, transactions.Change{Transactions: refs, CategoryID: &category})
			})
			r.meet()
			r.mark()
			r.must(1, "takes the money back", r.activity(aside))
			r.must(0, "takes the merge back", r.activity(merge))
			want := r.goalsOf(0)["goals of c1 paid USD"]
			asked := r.meet(order...)
			for i := range r.devs {
				if got := r.goalsOf(i)["goals of c1 paid USD"]; got != want {
					r.t.Errorf("device %c: the goals paid %s, want %s", 'a'+i, got, want)
				}
			}
			r.likeOne(asked)
		})
	}
}

// The random households tell of a command that is gone when it mattered on its own device: not when the same person
// deleted the goal that it was for, and again when that is undone.
func TestALostCommandIsToldWhenItMattered(t *testing.T) {
	homeStory(t, "lost", 2, func(r *homeRun) {
		told := func(want bool, when string) {
			r.t.Helper()
			r.missing = []string{"sets money aside"}
			if got := r.withoutAWord(); (len(got) > 0) != want {
				r.t.Errorf("%s: told %v, want told %v", when, got, want)
			}
		}
		r.must(0, "sets money aside", homeAside("n1", "f0", "chk", "USD", 307_02))
		told(true, "the goal is there")
		gone := r.must(0, "deletes the goal", homeDeletesGoal("f0"))
		told(false, "the goal is deleted")
		if !r.undo(0, gone) {
			r.t.Fatal("the undo was refused")
		}
		told(true, "the goal is back")
	})
}
