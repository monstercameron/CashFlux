// SPDX-License-Identifier: MIT

package syncengine

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
)

// TestSyncReturnFollowsTheSpecification plays the histories of formal/workflows/SyncReturn.tla through
// the real merge. The commands, what they need and the choices at the start are those of the
// specification, and so are the rules that the result is held against. The specification works out what
// the merge makes of a history; here the merge itself does. Every run plays a part of the 31,000
// histories; SYNC_RETURN_ALL=1 plays all of them.
func TestSyncReturnFollowsTheSpecification(t *testing.T) {
	const phoneSteps, laptopSteps = 2, 2
	every := 41
	if os.Getenv("SYNC_RETURN_ALL") != "" {
		every = 1
	}
	for _, start := range returnStarts() {
		t.Run(fmt.Sprintf("%+v", start), func(t *testing.T) {
			t.Parallel()
			n := 0
			laptops := returnHistories(start.common(), start.common(), returnLaptop, laptopSteps)
			for _, phone := range returnHistories(start.old, start.old, returnPhone, phoneSteps) {
				if start.forgotten && slices.Contains(phone, returnStep{c: "old move", undo: true}) {
					continue // nobody can undo what is not in Activity
				}
				for _, laptop := range laptops {
					if start.listed && len(phone) == 0 || len(laptop) == 0 {
						continue
					}
					if n++; n%every != 0 {
						continue
					}
					if bad := playReturn(t, start, phone, laptop); bad != "" {
						t.Fatalf("phone %v, laptop %v: %s", phone, laptop, bad)
					}
				}
			}
			if n < 100 {
				t.Errorf("there are only %d histories, the specification has more", n)
			}
		})
	}
}

// An undone removal that is made again takes three steps, more than the histories above have.
func TestSyncReturnWithThreeSteps(t *testing.T) {
	remove := []returnStep{{c: "remove"}, {c: "remove", undo: true}, {c: "remove"}}
	for _, listed := range []bool{true, false} {
		start := returnStart{known: true, listed: listed}
		for _, laptop := range returnHistories(nil, nil, returnLaptop, 2) {
			if len(laptop) == 0 {
				continue
			}
			for i := range remove {
				if bad := playReturn(t, start, remove[:i+1], laptop); bad != "" {
					t.Errorf("list %v, phone %v, laptop %v: %s", listed, remove[:i+1], laptop, bad)
				}
			}
		}
	}
}

// returnStep is a step of the specification: a command or its undo.
type returnStep struct {
	c    string
	undo bool
}

func (s returnStep) String() string {
	if s.undo {
		return "undo " + s.c
	}
	return s.c
}

// returnValues has for every record the commands that made it what it is, the latest last.
type returnValues map[string][]string

type returnStart struct {
	old                                        []returnStep
	shared, known, listed, sentAgain, longAway bool
	cameBack, forgotten                        bool
}

func (s returnStart) common() []returnStep {
	if s.shared {
		return s.old
	}
	return nil
}

var (
	returnOld    = []string{"old rent", "old water", "old move"}
	returnPhone  = []string{"rent", "second", "remove", "rename", "repair"}
	returnLaptop = []string{"laptop rent", "laptop bills", "laptop remove", "laptop uses", "laptop coffee", "laptop move"}

	returnBills     = []string{"rent", "gas", "water"}
	returnOnAccount = []string{"water", "second", "used"}
	returnKeys      = map[string][]string{
		"rent": {"rent"}, "old rent": {"rent"}, "laptop rent": {"rent"}, "laptop bills": {"rent", "gas"}, "old water": {"water"},
		"old move": {"budget1", "budget2"}, "second": {"second"}, "laptop uses": {"used"}, "remove": {"account"}, "laptop remove": {"account"},
		"repair": {"coffee"}, "laptop coffee": {"coffee"}, "rename": nil,
		"laptop move": {"budget1", "budget3"},
	}
	returnNumber = func() map[string]int64 {
		out := map[string]int64{}
		for i, c := range slices.Concat(returnOld, returnPhone, returnLaptop) {
			out[c] = int64(i + 1)
		}
		return out
	}()
)

// returnStarts are the states that Init allows.
func returnStarts() (out []returnStart) {
	olds := [][]returnStep{nil}
	for _, c := range returnOld {
		olds = append(olds, []returnStep{{c: c}})
	}
	for _, old := range olds {
		for bits := range 32 {
			s := returnStart{old: old, shared: bits&1 != 0, known: bits&2 != 0, listed: bits&4 != 0, sentAgain: bits&8 != 0, longAway: bits&16 != 0}
			if len(old) == 0 && (!s.known || s.shared) || s.shared && !s.known ||
				s.sentAgain && (len(old) > 0 || !s.listed) || s.longAway && (!s.listed || len(old) > 0 || s.sentAgain) {
				continue
			}
			out = append(out, s)
			if len(old) > 0 && s.shared && s.listed {
				s.cameBack = true
				out = append(out, s)
			}
			if len(old) > 0 && old[0].c == "old move" && s.known && !s.shared && !s.listed {
				s.forgotten = true
				out = append(out, s)
			}
		}
	}
	return out
}

func (v returnValues) step(s returnStep) returnValues {
	v = maps.Clone(v)
	for _, k := range returnKeys[s.c] {
		switch is := v[k]; {
		case !s.undo:
			v[k] = append(slices.Clone(is), s.c)
		case len(is) > 0 && is[len(is)-1] == s.c:
			v[k] = is[:len(is)-1]
		}
	}
	return v
}

func replayReturn(steps []returnStep) returnValues {
	v := returnValues{}
	for _, s := range steps {
		v = v.step(s)
	}
	return v
}

func (v returnValues) can(c string) bool {
	for _, k := range returnKeys[c] {
		if (slices.Contains(returnBills, k) || slices.Contains(returnOnAccount, k)) && len(v[k]) > 0 {
			return false
		}
		if slices.Contains(returnOnAccount, k) && len(v["account"]) > 0 {
			return false
		}
		if k == "account" && (len(v[k]) > 0 || slices.ContainsFunc(returnOnAccount, func(p string) bool { return len(v[p]) > 0 })) {
			return false
		}
	}
	return true
}

// returnHistories are all series of steps that NextSteps allows after these, up to a length.
func returnHistories(before, all []returnStep, own []string, more int) [][]returnStep {
	out := [][]returnStep{slices.Clone(all[len(before):])}
	if more == 0 {
		return out
	}
	v := replayReturn(all)
	try := func(s returnStep) {
		out = append(out, returnHistories(before, append(slices.Clone(all), s), own, more-1)...)
	}
	for _, c := range own {
		if !slices.ContainsFunc(all, func(s returnStep) bool { return s.c == c }) && v.can(c) {
			try(returnStep{c: c})
		}
	}
	for _, c := range slices.Concat(returnOld, own) {
		live := false
		for _, s := range all {
			if s.c == c {
				live = !s.undo
			}
		}
		onTop := !slices.ContainsFunc(returnKeys[c], func(k string) bool { return len(v[k]) == 0 || v[k][len(v[k])-1] != c })
		if live && onTop && len(returnKeys[c]) > 0 && c != "repair" {
			try(returnStep{c: c, undo: true})
		}
		if len(all) > 0 && all[len(all)-1] == (returnStep{c: c, undo: true}) && v.can(c) {
			try(returnStep{c: c})
		}
	}
	return out
}

// write makes a household of the values. Every record shows by its amount which command it is from.
func (v returnValues) write(ds *store.Dataset, renamed bool) {
	ds.Accounts = []domain.Account{accountOf("checking")}
	if len(v["account"]) == 0 {
		ds.Accounts = append(ds.Accounts, accountOf("spare"))
	}
	top := func(k string) int64 {
		if len(v[k]) == 0 {
			return 0
		}
		return returnNumber[v[k][len(v[k])-1]]
	}
	ds.Transactions = nil
	marks := map[string]int64{"recurring:old|2026-01-01": 1}
	for _, k := range []string{"rent", "gas", "water", "second", "used"} {
		if len(v[k]) == 0 {
			continue
		}
		account := "checking"
		if slices.Contains(returnOnAccount, k) {
			account = "spare"
		}
		ds.Transactions = append(ds.Transactions, paperPayment(k, account, top(k)))
		if slices.Contains(returnBills, k) {
			marks["recurring:"+k+"|2026-06-01"] = top(k)
		}
	}
	coffee := paperPayment("coffee", "checking", 100+top("coffee"))
	coffee.Note = fmt.Sprint(len(v["coffee"]))
	ds.Transactions = append(ds.Transactions, coffee)
	ds.Budgets = nil
	for i, k := range []string{"budget1", "budget2", "budget3"} {
		ds.Budgets = append(ds.Budgets, domain.Budget{ID: k, Name: k, Limit: money.New(1000+int64(1-2*i)*top(k), "USD"), Period: domain.PeriodMonthly})
	}
	if renamed {
		ds.Budgets[0].Name = "New name"
	}
	raw, err := json.Marshal(marks)
	if err != nil {
		panic(err) // numbers by name can always be written
	}
	ds.KV = map[string]string{bills.PaidKey: string(raw)}
}

// returnShape is what a household has, without its Activity.
func returnShape(ds store.Dataset) map[string]string {
	out := map[string]string{}
	for _, a := range ds.Accounts {
		out["account "+a.ID] = "there"
	}
	for _, x := range ds.Transactions {
		out["payment "+x.ID] = fmt.Sprint(x.Amount.Amount, x.Note)
	}
	for _, b := range ds.Budgets {
		out[b.ID] = fmt.Sprint(b.Limit.Amount, b.Name)
	}
	return out
}

func playReturn(t *testing.T, start returnStart, phoneDoes, laptopDoes []returnStep) (problem string) {
	t.Helper()
	base := store.Dataset{Settings: store.Settings{BaseCurrency: "USD"}}
	returnValues{}.write(&base, false)
	phone, laptop := &paperDevice{t, base}, &paperDevice{t, base}
	steps := map[string]returnStep{}
	order := []string{}
	play := func(p *paperDevice, side string, before, does []returnStep, at time.Time) (changes []store.RecordChange) {
		all, last := slices.Clone(before), map[string]string{}
		for i, s := range all {
			last[s.c] = fmt.Sprint("o", i)
		}
		for i, s := range does {
			id := fmt.Sprint(side, i)
			undoes := ""
			if s.undo || i > 0 && does[i-1] == (returnStep{c: s.c, undo: true}) {
				undoes = last[s.c]
			}
			all, last[s.c] = append(all, s), id
			command := map[bool]string{true: repairCommand, false: strings.ReplaceAll(s.c, " ", ".")}[s.c == "repair"]
			if undoes != "" {
				command += ".undo"
			}
			changes = append(changes, p.do(id, command, at.Add(time.Duration(i)*time.Minute), undoes, func(ds *store.Dataset) {
				replayReturn(all).write(ds, slices.Contains(all, returnStep{c: "rename"}))
			})...)
			steps[id] = s
			order = append(order, id)
		}
		return changes
	}
	play(phone, "o", nil, start.old, paperDay)
	if start.shared {
		laptop.ds = phone.ds
	}
	laptopChanges := play(laptop, "l", start.common(), laptopDoes, paperDay.Add(2*time.Hour))
	if !start.known {
		phone.ds.AuditEntries = slices.Clone(phone.ds.AuditEntries)
		for i, e := range phone.ds.AuditEntries {
			phone.ds.AuditEntries[i] = e.WithoutValues()
		}
	}
	if start.forgotten {
		phone.ds.AuditEntries = nil
	}
	waiting := play(phone, "p", start.old, phoneDoes, paperDay.Add(time.Hour))
	if start.cameBack { // it was sent again when the server had nothing of the old command
		waiting = changesBetween(t, base, phone.ds)
		if phone.ds.KV[bills.PaidKey] != base.KV[bills.PaidKey] {
			waiting = append(waiting, store.RecordChange{Table: valueTable, ID: bills.PaidKey, Before: phone.raw(base.KV[bills.PaidKey]), After: phone.raw(phone.ds.KV[bills.PaidKey])})
		}
		for _, e := range phone.ds.AuditEntries {
			waiting = append(waiting, store.RecordChange{Table: auditLogTable, ID: e.ID, After: phone.raw(e)})
		}
	}
	now := paperDay.AddDate(0, 0, 1)
	if start.longAway {
		now = paperDay.AddDate(1, 2, 0)
	}
	var colliding []RecordKey
	touched := map[RecordKey]bool{}
	for _, c := range flatten(laptopChanges) {
		touched[RecordKey{c.Table, c.ID}] = c.Table != auditLogTable && c.Table != valueTable
	}
	for _, c := range flatten(waiting) {
		if k := (RecordKey{c.Table, c.ID}); touched[k] {
			colliding = append(colliding, k)
		}
	}
	if start.sentAgain && phone.ds.KV[bills.PaidKey] != base.KV[bills.PaidKey] {
		waiting = slices.DeleteFunc(waiting, func(c store.RecordChange) bool { return c.Table == valueTable })
		waiting = append(waiting, store.RecordChange{Table: valueTable, ID: bills.PaidKey, Before: phone.raw(laptop.ds.KV[bills.PaidKey]), After: phone.raw(phone.ds.KV[bills.PaidKey])})
	}
	if !start.listed {
		waiting = nil
	}
	got, dropped := phone.combine(laptop, waiting, now, colliding...)

	// Activity, in the order of the specification: the old commands, the laptop's and the phone's.
	stays := map[string]bool{}
	for _, e := range got.AuditEntries {
		if _, ours := steps[e.ID]; ours {
			stays[e.ID] = true
		} else if e.Command != joinCommand {
			problem += fmt.Sprintf("Activity has %s %s from nowhere; ", e.Command, e.ID)
		}
	}
	slices.Sort(order) // "l" < "o" < "p"
	slices.SortStableFunc(order, func(a, b string) int { return strings.Index("olp", a[:1]) - strings.Index("olp", b[:1]) })
	var activity []returnStep
	lost := map[string]int{}
	putBack := map[string]bool{} // an undo and the step that put everything back are lost together, and nothing with them
	for i, id := range order[:max(0, len(order)-1)] {
		next := order[i+1]
		if !stays[id] && !stays[next] && !putBack[id] && next[:1] == id[:1] && steps[id].undo && steps[next] == (returnStep{c: steps[id].c}) {
			putBack[id], putBack[next] = true, true
		}
	}
	for _, id := range order {
		if stays[id] {
			if steps[id].undo && !slices.Contains(activity, returnStep{c: steps[id].c}) {
				problem += fmt.Sprintf("NoUndoOfNothing: %s; ", steps[id])
			}
			activity = append(activity, steps[id])
			continue
		}
		both := slices.ContainsFunc(order, func(o string) bool { return o[:1] != id[:1] && steps[o] == steps[id] && stays[o] })
		if putBack[id] {
			continue
		}
		if steps[id].c != "repair" && !both { // what both devices did in the same way is there once
			lost[steps[id].c]++
		}
	}
	want := store.Dataset{}
	replayReturn(activity).write(&want, slices.Contains(activity, returnStep{c: "rename"}))
	is, should := returnShape(got), returnShape(want)
	if start.forgotten && !maps.Equal(is, should) { // it is there as a whole or not at all
		replayReturn(slices.Concat(start.old, activity)).write(&want, slices.Contains(activity, returnStep{c: "rename"}))
		should = returnShape(want)
	}
	if !maps.Equal(is, should) {
		problem += fmt.Sprintf("ActivityExplainsRecords: %v makes %v, but there is %v; ", activity, should, is)
	}
	spare := slices.ContainsFunc(got.Accounts, func(a domain.Account) bool { return a.ID == "spare" })
	for _, x := range got.Transactions {
		if x.AccountID == "spare" && !spare {
			problem += fmt.Sprintf("PaymentsHaveAccounts: %s; ", x.ID)
		}
	}
	for _, b := range returnBills {
		_, there := amountsOf(got)[b]
		if marked := strings.Contains(got.KV[bills.PaidKey], "recurring:"+b+"|"); marked != there {
			problem += fmt.Sprintf("MarksMatchPayments: %s is there %v and marked %v; ", b, there, marked)
		}
	}
	// What is not there any more is named, and nothing else is. Work that was undone and is lost with
	// its undo may be named or not.
	for _, id := range dropped {
		if stays[id] {
			problem += fmt.Sprintf("%s is named as lost and is there; ", steps[id])
		}
		delete(lost, steps[id].c)
	}
	if start.forgotten {
		delete(lost, "old move") // no device knows any more what it was
	}
	for c, n := range lost {
		if n%2 == 1 {
			problem += fmt.Sprintf("%s is gone and nobody is told; ", c)
		}
	}
	if len(dropped) > 0 && slices.ContainsFunc(phoneDoes, func(s returnStep) bool { return s.c == "repair" }) && len(phoneDoes) == 1 && len(start.old) == 0 {
		problem += fmt.Sprintf("NobodyLosesToARepair: %v; ", dropped)
	}
	return problem
}
