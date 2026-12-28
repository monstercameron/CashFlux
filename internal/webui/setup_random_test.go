// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package webui

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/kernel/setup"
	"github.com/monstercameron/CashFlux/internal/money"
)

// guided is somebody going through the setup, answering at random.
type guided struct {
	*testing.T
	state *appstate.App
	area  setupArea
	steps []string
	// entered are the records of the person as they were stored first, and typed the amounts in them.
	entered map[string]string
	typed   map[string]money.Money
	people  []string
	// answers can all be sent again.
	answers []func() (kernel.Receipt, error)
	settled string // the currency of the first amount, which is that of the household from then on
}

func (g *guided) fail(format string, args ...any) {
	g.Helper()
	g.Fatalf(format+"\nafter\n  %s", append(args, strings.Join(g.steps, "\n  "))...)
}

// open is a new visit to the page: nothing is known but what is stored.
func (g *guided) open() setup.Page {
	g.Helper()
	host, err := apphost.New(g.state, apphost.Options{})
	if err != nil {
		g.fail("%v", err)
	}
	g.area = newSetupArea(host, false).(setupArea)
	page, err := g.area.Page(g.Context(), setup.View{})
	if err != nil {
		g.fail("%v", err)
	}
	return page
}

// stored is everything but the history.
func (g *guided) stored() string {
	g.Helper()
	ds, err := g.state.Store().Snapshot()
	if err != nil {
		g.fail("%v", err)
	}
	ds.AuditEntries = nil
	return g.text(ds)
}

func (g *guided) text(v any) string {
	g.Helper()
	out, err := json.Marshal(v)
	if err != nil {
		g.fail("%v", err)
	}
	return string(out)
}

// send gives an answer, takes it back and brings it again, exactly. Then it gives it twice, as a second press or a
// retry does. The second one changes nothing.
func (g *guided) send(what string, answer func() (kernel.Receipt, error)) {
	g.Helper()
	g.steps = append(g.steps, what)
	before := g.stored()
	receipt, err := answer()
	if err != nil {
		g.fail("%v", err)
	}
	once := g.stored()
	if receipt.Changed() {
		for _, want := range []string{before, once} {
			if receipt, err = g.area.kernel.Undo(g.Context(), receipt); err != nil {
				g.fail("%v", err)
			}
			if got := g.stored(); got != want {
				g.fail("taken back or brought again it is\n%s\nand not\n%s", got, want)
			}
		}
	}
	_, err = answer()
	if twice := g.stored(); twice != once {
		g.fail("sent twice (%v), it is\n%s\nand was\n%s", err, twice, once)
	}
	g.answers = append(g.answers, answer)
}

// records are the accounts and the pay and bills that are stored, by id.
func (g *guided) records() (map[string]string, map[string]money.Money) {
	records, amounts := map[string]string{}, map[string]money.Money{}
	for _, a := range g.state.Accounts() {
		records[a.ID], amounts[a.ID] = g.text(a), a.OpeningBalance
	}
	for _, r := range g.state.Recurring() {
		records[r.ID], amounts[r.ID] = g.text(r), r.Amount
	}
	return records, amounts
}

// check: what was entered is there as it was entered, in its currency, once, and the page shows it.
func (g *guided) check() {
	g.Helper()
	page := g.open()
	records, amounts := g.records()
	if len(records) != len(g.typed) {
		g.fail("%d records are stored, %d were entered", len(records), len(g.typed))
	}
	for id, typed := range g.typed {
		if got := amounts[id]; got != typed && got != typed.Neg() {
			g.fail("%s: %v was typed, %v is stored", id, typed, got)
		}
		if g.entered[id] == "" {
			g.entered[id] = records[id]
		} else if g.entered[id] != records[id] {
			g.fail("%s was %s and is %s", id, g.entered[id], records[id])
		}
	}
	if page.CurrencyFixed != (len(g.typed) > 0) {
		g.fail("the currency is fixed: %v, with %d amounts", page.CurrencyFixed, len(g.typed))
	}
	// A household that saved no currency counts in dollars.
	if saved := cmp.Or(g.state.Settings().BaseCurrency, "USD"); g.settled != "" && (page.Currency != g.settled || saved != g.settled) {
		g.fail("the first amount is in %s, the page says %q and the household is in %q", g.settled, page.Currency, saved)
	}
	shown := map[setup.Step]int{}
	for _, step := range page.Steps {
		shown[step.Step] = step.Count
	}
	if got := shown[setup.Accounts] + shown[setup.Bills] + shown[setup.Pay]; got != len(g.typed) {
		g.fail("the page counts %d, %d were entered", got, len(g.typed))
	}
	var names []string
	for _, person := range page.People {
		names = append(names, person.Name)
	}
	if !slices.Equal(names, g.people) {
		g.fail("people are %q, entered were %q", names, g.people)
	}
}

// TestAnySetup goes through the setup with random answers in any order, leaves it after any of them,
// and at the end gives all answers a second time.
func TestAnySetup(t *testing.T) {
	refusals := 0
	for seed := range uint64(60) {
		random := rand.New(rand.NewPCG(seed, 1))
		state, err := appstate.New(io.Discard, false)
		if err != nil {
			t.Fatal(err)
		}
		g := &guided{T: t, state: state, entered: map[string]string{}, typed: map[string]money.Money{}, steps: []string{fmt.Sprintf("seed %d", seed)}}
		ctx, week := t.Context(), []setup.WeekStart{"sunday", "monday", "saturday"}[random.IntN(3)]
		for turn := range 14 {
			page, id := g.open(), fmt.Sprintf("r%d", turn)
			base := page.Currency
			if base == "" {
				base = state.Settings().BaseCurrency
			}
			amount := func(code string) money.Money { return money.New(1+random.Int64N(500_000), code) }
			step := page.Next
			if step == "" || random.IntN(2) == 0 {
				step = page.Steps[random.IntN(len(page.Steps))].Step
			}
			switch {
			case random.IntN(5) == 0:
				g.send("skip "+string(step), func() (kernel.Receipt, error) { return g.area.Skip(ctx, step) })
			case step == setup.Currency:
				code := page.Currencies[random.IntN(len(page.Currencies))]
				change := func() (kernel.Receipt, error) { return g.area.SetCurrency(ctx, code, week) }
				if !page.CurrencyFixed || code == base {
					g.send("currency "+code, change)
					break
				}
				before := g.stored()
				_, err := change()
				var invalid *kernel.InvalidError
				if !errors.As(err, &invalid) || invalid.Problems[0].Code != setup.ProblemCurrencyFixed || g.stored() != before {
					g.fail("%s to %s with amounts in it: %v", base, code, err)
				}
				refusals++
			case step == setup.Accounts:
				form, err := g.area.AccountForm(ctx)
				if err != nil {
					g.fail("%v", err)
				}
				kind, draft := page.Kinds[random.IntN(len(page.Kinds))], form.Edit.Draft
				code := base
				if !page.CurrencyFixed {
					code = page.Currencies[random.IntN(len(page.Currencies))]
					g.settled = code
				}
				draft.ID, draft.Name, draft.Type, draft.Currency = id, "Account "+id, kind.Type, code
				turned := kind.Turns && random.IntN(4) == 0
				draft.Start = &accounts.Start{Amount: amount(code), Owed: (kind.Asks == setup.AsksOwed) != turned}
				g.typed[id] = draft.Start.Amount
				if page.CurrencyFixed {
					g.send(fmt.Sprintf("%s %s of %v", kind.Type, id, draft.Start.Amount), func() (kernel.Receipt, error) { return g.area.AddAccount(ctx, draft) })
				} else {
					g.send(fmt.Sprintf("first %s %s of %v", kind.Type, id, draft.Start.Amount), func() (kernel.Receipt, error) { return g.area.AddFirstAccount(ctx, week, draft) })
				}
			case step == setup.Bills || step == setup.Pay:
				from, rhythms, add := page.PaidFrom, page.BillRhythms, g.area.AddBill
				if step == setup.Pay {
					from, rhythms, add = page.PaidInto, page.PayRhythms, g.area.AddPay
				}
				code := base
				if !page.CurrencyFixed {
					code = page.Currencies[random.IntN(len(page.Currencies))]
					g.settled = code
				}
				draft := recurring.Draft{ID: id, Name: "Item " + id, Amount: amount(code), Cadence: rhythms[random.IntN(len(rhythms))], NextDue: page.Today.AddDate(0, 0, 1+random.IntN(25))}
				if len(from) > 0 {
					draft.AccountID = from[random.IntN(len(from))].AccountID
				}
				g.typed[id] = draft.Amount
				g.send(fmt.Sprintf("%s %s of %v", step, id, draft.Amount), func() (kernel.Receipt, error) { return add(ctx, draft) })
			case step == setup.People:
				name := "Person " + id
				g.people = append(g.people, name)
				g.send("add "+name, func() (kernel.Receipt, error) { return g.area.AddPerson(ctx, id, name) })
			}
			g.check()
		}
		// The whole setup once more. An answer that no longer fits is refused, and none counts twice.
		done := g.stored()
		for _, answer := range g.answers {
			_, _ = answer()
		}
		if len(g.typed) > 0 && g.stored() != done {
			g.fail("going through it twice changed\n%s\nto\n%s", done, g.stored())
		}
		g.check()
	}
	if refusals < 10 {
		t.Errorf("only %d changes of the currency were refused", refusals)
	}
}
