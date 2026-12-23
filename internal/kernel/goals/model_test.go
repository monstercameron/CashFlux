// SPDX-License-Identifier: MIT

package goals

import (
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
)

// These tests walk through the specifications of formal/goals at random and do the same with the real
// commands. TLC checks what holds in every order of a few steps; here the Go code has to give the same
// state after each of many steps (#328).

// chance is a row of numbers that is the same in every run.
type chance uint64

func (c *chance) under(most int64) int64 {
	*c = *c*6364136223846793005 + 1442695040888963407
	return int64(*c>>33) % most
}

// The actions of formal/goals/Moving.tla: Move, also twice with the same id, Spend and TakeBack.
func TestMovingFollowsTheSpecification(t *testing.T) {
	const start, held = int64(200000), int64(500000)
	random := chance(586)
	seen := map[string]int{}
	for range 40 {
		fund := repairs(0)
		fund.TargetAmount = usd(10000000)
		f := fixture(t, fund)
		area := service{f.Kernel}
		type entry struct {
			id     string
			amount int64
		}
		from, to, aside, spent := start, held, int64(0), int64(0)
		var log []entry
		wanted := map[string]int64{}
		for step := range 25 {
			switch random.under(4) {
			case 0, 1: // Move
				id := fmt.Sprint("r", random.under(4))
				amount := wanted[id]
				again := amount > 0
				if !again {
					amount = 1 + random.under(90000)
				}
				if from < amount {
					continue
				}
				done, err := area.SetAside(t.Context(), SetAside{ID: id, GoalID: "repairs", FromID: "checking", AccountID: "savings", Amount: some(amount)})
				if err != nil || done.Changed() == again {
					t.Fatalf("moving %d as %s, again: %v, changed %v, %v", amount, id, again, done.Changed(), err)
				}
				if again {
					seen["sent twice"]++
					break
				}
				seen["moved"]++
				wanted[id], log = amount, append(log, entry{id, amount})
				from, to, aside = from-amount, to+amount, aside+amount
			case 2: // Spend
				if aside == 0 {
					continue
				}
				amount := 1 + random.under(aside)
				buy := purchase(f, fmt.Sprint("buy", step), amount)
				buy.AccountID = "savings"
				put(t, f, buy)
				to, aside, spent = to-amount, aside-amount, spent+amount
				seen["spent"]++
			case 3: // TakeBack
				if len(log) == 0 {
					continue
				}
				last := log[len(log)-1]
				before := f.Store.Dump()
				_, err := area.TakeBack(t.Context(), "repairs", last.id)
				if aside < last.amount {
					refused(t, err, "amount "+ProblemUsed)
					if !reflect.DeepEqual(before, f.Store.Dump()) {
						t.Fatal("what was refused changed something")
					}
					seen["used already"]++
					break
				}
				ok(t, err)
				from, to, aside = from+last.amount, to-last.amount, aside-last.amount
				log = log[:len(log)-1]
				delete(wanted, last.id)
				seen["taken back"]++
			}
			each, all := balances(t, f)
			goal := stored(t, f, "repairs")
			there := goal.CurrentAmount.Amount
			for _, a := range goal.Allocations {
				there += a.Amount.Amount
			}
			if each["checking"] != from || each["savings"] != to || there != aside || len(goal.Contributions) != len(log) {
				t.Fatalf("there are %v, %d set aside in %d entries, want %d, %d and %d in %d", each, there, len(goal.Contributions), from, to, aside, len(log))
			}
			asked := int64(0)
			for _, amount := range wanted {
				asked += amount
			}
			if all+spent != start+held || aside > to || aside < 0 || aside+spent != asked || from != start-asked {
				t.Fatalf("an invariant is broken: from %d, to %d, aside %d, spent %d, asked %d", from, to, aside, spent, asked)
			}
		}
	}
	for _, kind := range []string{"moved", "sent twice", "spent", "taken back", "used already"} {
		if seen[kind] < 10 {
			t.Errorf("%q happened %d times, which says little", kind, seen[kind])
		}
	}
}

// The actions of formal/goals/Sharing.tla: Propose on two devices, Buy with a round-up, Approve, also twice
// and late, and Undo. What was rounded up counts for the part of its goal here, which the specification
// leaves out.
func TestApprovalsFollowTheSpecification(t *testing.T) {
	const need = int64(30000)
	random := chance(570)
	seen := map[string]int{}
	for range 60 {
		names := []string{"one", "two"}
		var all []domain.Goal
		for i, id := range names {
			g := inSavings(wish(id, time.Time{}), i+1)
			g.MonthlyContribution = usd(need)
			all = append(all, g)
		}
		f := fixture(t, all...)
		area := service{f.Kernel}
		room := 40000 + 100*random.under(400)
		put(t, f, domain.Transaction{ID: "roof", AccountID: "savings", Date: on(2026, 2, 1), Amount: usd(room - 500000)})
		_, err := area.SetRoundUps(t.Context(), RoundUpRule{On: true, GoalID: "one"})
		ok(t, err)

		type approval struct {
			id      string
			parts   map[string]int64
			roundUp int64
			receipt kernel.Receipt
		}
		type shown struct {
			approval
			plan  Plan
			marks map[string]string
		}
		var log []approval
		var devices [2]*shown
		jar, boughtSoFar, plans := int64(0), int64(0), 0
		got := func(id string) (parts, roundUps int64) {
			for _, a := range log {
				parts += a.parts[id]
				if id == "one" {
					roundUps += a.roundUp
				}
			}
			return parts, roundUps
		}
		aside := func() (sum int64) {
			for _, id := range names {
				parts, roundUps := got(id)
				sum += parts + roundUps
			}
			return sum
		}
		// mark says which approvals a goal has something from. That is what its stamp stands for.
		mark := func(id string) (out string) {
			for _, a := range log {
				if a.parts[id] > 0 || id == "one" && a.roundUp > 0 {
					out += a.id + " "
				}
			}
			return out
		}
		for step := range 30 {
			device := random.under(2)
			switch random.under(6) {
			case 0, 1: // Propose
				plans++
				next := &shown{approval: approval{id: fmt.Sprint("p", plans), parts: map[string]int64{}}, marks: map[string]string{}}
				free := room - aside()
				var parts []PlanPart
				for _, id := range names {
					had, roundUps := got(id)
					if part := min(max(need-had-roundUps, 0), free); part > 0 {
						next.parts[id], next.marks[id] = part, mark(id)
						parts = append(parts, PlanPart{GoalID: id, AccountID: "savings", Amount: usd(part)})
						free -= part
					}
				}
				var up *money.Money
				if jar > 0 && jar <= free {
					next.roundUp, next.marks["one"], up = jar, mark("one"), some(jar)
				}
				proposal, err := area.Proposal(t.Context(), ProposalAsk{ID: next.id})
				ok(t, err)
				if next.plan = proposal.Plan; !reflect.DeepEqual(next.plan.Parts, parts) || !reflect.DeepEqual(next.plan.RoundUp, up) {
					t.Fatalf("it proposes %+v and %v, want %+v and %v", next.plan.Parts, next.plan.RoundUp, parts, up)
				}
				if devices[device] = next; len(parts) == 0 && up == nil {
					devices[device] = nil
				}
			case 2: // Buy: 90 cents, and 10 of the next dollar wait
				if room-aside() < 90 {
					continue
				}
				put(t, f, domain.Transaction{ID: fmt.Sprint("buy", step), AccountID: "savings", Date: f.Today(), Amount: usd(-90)})
				room, jar, boughtSoFar = room-90, jar+10, boughtSoFar+10
			case 3, 4: // Approve
				at := devices[device]
				if at == nil {
					continue
				}
				known, stale, total := false, at.roundUp > 0 && at.roundUp != jar, at.roundUp
				for _, a := range log {
					known = known || a.id == at.id
				}
				for id, was := range at.marks {
					stale = stale || mark(id) != was
				}
				for _, part := range at.parts {
					total += part
				}
				before := f.Store.Dump()
				receipt, err := area.SetAsideAll(t.Context(), at.plan)
				kind := "approved"
				switch {
				case known:
					kind = "sent twice"
					ok(t, err)
				case stale:
					kind = "late"
					if !errors.Is(err, kernel.ErrConflict) {
						t.Fatalf("something changed since the proposal: %v", err)
					}
				case aside()+total > room:
					kind = "no room"
					if list := codes(err); len(list) == 0 {
						t.Fatalf("%d and %d do not fit into %d: %v", aside(), total, room, err)
					}
				default:
					ok(t, err)
					at.receipt = receipt
					log = append(log, at.approval)
					if at.roundUp > 0 {
						jar = 0
					}
				}
				if seen[kind]++; kind != "approved" && !reflect.DeepEqual(before, f.Store.Dump()) {
					t.Fatalf("%s changed something", kind)
				}
			case 5: // Undo
				if len(log) == 0 {
					continue
				}
				last := log[len(log)-1]
				_, err := f.Undo(t.Context(), last.receipt)
				ok(t, err)
				jar, log = jar+last.roundUp, log[:len(log)-1]
				seen["undone"]++
			}

			waits, err := area.RoundUps(t.Context())
			ok(t, err)
			_, roundUps := got("one")
			if waits.Amount.Amount != usd(jar) || jar+roundUps != boughtSoFar {
				t.Fatalf("%v wait and %d are set aside, want %d waiting of %d", waits.Amount.Amount, roundUps, jar, boughtSoFar)
			}
			for _, id := range names {
				parts, roundUps := got(id)
				there := int64(0)
				for _, a := range stored(t, f, id).Allocations {
					there += a.Amount.Amount
				}
				if there != parts+roundUps || parts > need {
					t.Fatalf("%s has %d, want %d and %d of round-ups, and at most %d", id, there, parts, roundUps, need)
				}
			}
			if aside() > room {
				t.Fatalf("%d are set aside and %d are there", aside(), room)
			}
		}
	}
	for _, kind := range []string{"approved", "sent twice", "late", "no room", "undone"} {
		if seen[kind] < 10 {
			t.Errorf("%q happened %d times, which says little", kind, seen[kind])
		}
	}
}
