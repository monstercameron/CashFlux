// SPDX-License-Identifier: MIT

package apphost

import (
	"errors"
	"fmt"
	"math/big"
	"os"
	"slices"
	"strconv"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
)

// notebookSeeds says which households are made: a few in every run, and others with NOTEBOOK=from:count.
func notebookSeeds() (from, count uint64) {
	from, count = 1, 12
	if ask := os.Getenv("NOTEBOOK"); ask != "" {
		_, _ = fmt.Sscanf(ask, "%d:%d", &from, &count)
	}
	return from, count
}

func pick[T any](h *notedHousehold, of ...T) T { return of[h.rnd.IntN(len(of))] }

// settle makes the people, the accounts and the first entries.
func (h *notedHousehold) settle() {
	for _, name := range []string{"ben", "cleo"} {
		_, err := h.h.Household.AddPerson(h.ctx, household.PersonDraft{ID: name, Name: name, Role: domain.RoleAdmin})
		h.ok(err)
	}
	h.rate("EUR", pick(h, "1.0837", "0.9", "1.333333"))
	h.rate("JPY", pick(h, "0.0067", "0.00712345"))
	if h.rnd.IntN(2) == 0 {
		h.rate("KWD", "3.2541")
	}
	for range 5 + h.rnd.IntN(4) {
		h.newAccount()
	}
	for range 8 {
		h.enter()
	}
	if h.forms = h.rnd.IntN(2) == 0; h.forms {
		h.receipts = nil
	}
}

func (h *notedHousehold) newAccount() {
	kinds := []domain.AccountType{domain.TypeChecking, domain.TypeChecking, domain.TypeSavings, domain.TypeCash, domain.TypeCreditCard, domain.TypeCreditCard,
		domain.TypeLineOfCredit, domain.TypePersonalLoan, domain.TypeInvestment, domain.TypeProperty}
	kind := pick(h, kinds...)
	a := paperAccount{ID: h.id("a"), Kind: paperTypes[kind], Currency: pick(h, "USD", "USD", "USD", "EUR", "JPY", "KWD"),
		Owner: pick(h, "", "m1", "ben"), Bank: pick(h, "", "First Bank", "Zeta")}
	a.Name = "Account " + a.ID
	draft := accounts.Draft{ID: a.ID}
	draft.Name, draft.Type, draft.Currency, draft.Institution = a.Name, kind, a.Currency, a.Bank
	draft.OwnerID = domain.GroupOwnerID
	if a.Owner != "" {
		draft.OwnerID = a.Owner
	}
	if h.rnd.IntN(4) == 0 {
		part := 1 + h.rnd.IntN(99)
		a.Shares = map[string]int{"m1": part, "ben": 100 - part}
		draft.Shares = map[string]int{"m1": part, "ben": 100 - part}
	}
	a.Opening = h.rnd.Int64N(900_000)
	switch {
	case a.Kind == "cards" || a.Kind == "loans":
		a.Opening = -a.Opening / 4
		if h.rnd.IntN(6) == 0 {
			a.Opening = -a.Opening // paid too much
		}
	case a.Kind == "cash" && h.rnd.IntN(5) == 0:
		a.Opening = -a.Opening / 40
	}
	if a.Kind == "cards" && h.rnd.IntN(4) > 0 {
		a.Limit = 1 + h.rnd.Int64N(400_000)
		draft.CreditLimit = money.New(a.Limit, a.Currency)
	}
	if a.LeftOut = h.rnd.IntN(8) == 0; a.LeftOut {
		draft.ExcludeNetWorth = true
	}
	draft.Start = &accounts.Start{Amount: money.New(a.Opening, a.Currency)}
	if h.does("add "+a.ID+" "+a.Kind+" "+a.Currency+" "+strconv.FormatInt(a.Opening, 10), func() (kernel.Receipt, error) { return h.h.Accounts.Add(h.ctx, draft) }) {
		h.paper.Accounts = append(h.paper.Accounts, a)
	}
}

// does runs a command. It is false when the app refused it with a reason, and then nothing may have changed.
func (h *notedHousehold) does(what string, run func() (kernel.Receipt, error)) bool {
	h.t.Helper()
	h.now = h.now.Add(time.Minute)
	before := h.records()
	receipt, err := run()
	var refused *kernel.InvalidError
	if errors.As(err, &refused) || errors.Is(err, kernel.ErrConflict) {
		h.seen["refused"]++
		h.steps = append(h.steps, "(refused) "+what+": "+err.Error())
		if h.records() != before {
			h.wrong("a refused command changed the records")
		}
		return false
	}
	h.steps = append(h.steps, what)
	if err != nil {
		h.wrong("%v", err)
	}
	h.receipts = append(h.receipts, noted{receipt: receipt, records: before, paper: h.paper.clone()})
	return true
}

func (h *notedHousehold) anyAccount(fits func(paperAccount) bool) (paperAccount, bool) {
	var found []paperAccount
	for _, a := range h.paper.Accounts {
		if fits(a) {
			found = append(found, a)
		}
	}
	if len(found) == 0 {
		return paperAccount{}, false
	}
	return pick(h, found...), true
}

func inUse(a paperAccount) bool { return !a.Away }

func (h *notedHousehold) someDay(past, ahead int) time.Time {
	return h.today().AddDate(0, 0, h.rnd.IntN(past+ahead+1)-past)
}

// enter adds a purchase or money that came in.
func (h *notedHousehold) enter() {
	a, ok := h.anyAccount(func(a paperAccount) bool { return inUse(a) && a.Kind != "loans" })
	if !ok {
		return
	}
	day, in, size := h.someDay(200, 20), h.rnd.IntN(3) == 0, 1+h.rnd.Int64N(60_000)
	if h.rnd.IntN(3) == 0 {
		day = h.sayingDay(a, day)
	}
	e := paperEntry{ID: h.id("t"), Account: a.ID, Day: day, Amount: -size, LeftOut: h.rnd.IntN(9) == 0}
	category := "c-food"
	if in {
		e.Amount, category = size, "c-pay"
	}
	amount := money.New(size, a.Currency)
	if h.does(fmt.Sprintf("enter %s %d on %s for %s", e.ID, e.Amount, a.ID, day.Format(time.DateOnly)), func() (kernel.Receipt, error) {
		return h.h.Transactions.Add(h.ctx, transactions.Draft{ID: e.ID, AccountID: a.ID, CategoryID: category, Payee: e.ID, Amount: &amount, ComesIn: in, Day: day, LeftOut: e.LeftOut})
	}) {
		h.paper.Entries = append(h.paper.Entries, e)
	}
}

// sayingDay is a day for which somebody said the balance, if there is one: that is where it gets difficult.
func (h *notedHousehold) sayingDay(a paperAccount, other time.Time) time.Time {
	if len(a.Said) == 0 {
		return other
	}
	return pick(h, a.Said...).Day
}

func (h *notedHousehold) move() {
	from, ok := h.anyAccount(func(a paperAccount) bool { return inUse(a) && a.Kind == "cash" })
	to, there := h.anyAccount(func(a paperAccount) bool {
		return inUse(a) && a.ID != from.ID && a.Kind != "property" && a.Kind != "invested"
	})
	if !ok || !there {
		return
	}
	id, day, size := h.id("m"), h.someDay(90, 20), 1+h.rnd.Int64N(50_000)
	ask := accounts.Transfer{ID: id, FromAccountID: from.ID, ToAccountID: to.ID, Amount: money.New(size, from.Currency), Day: day, Description: id}
	arrives, rates := size, h.table()
	if from.Currency != to.Currency {
		rate, known := rates.between(from.Currency, to.Currency)
		if arrives = halfAway(new(big.Rat).Mul(big.NewRat(size, 1), rate)); !known || h.rnd.IntN(2) == 0 {
			arrives = 1 + h.rnd.Int64N(50_000)
			ask.Received = new(money.New(arrives, to.Currency))
		}
	}
	entries := []paperEntry{{ID: id + "/out", Account: from.ID, Amount: -size}, {ID: id + "/in", Account: to.ID, Amount: arrives}}
	if h.rnd.IntN(3) == 0 {
		fee := 1 + h.rnd.Int64N(900)
		ask.Fee = new(money.New(fee, from.Currency))
		entries = append(entries, paperEntry{ID: id + "/fee", Account: from.ID, Amount: -fee})
	}
	if h.does(fmt.Sprintf("move %s %d from %s, %d to %s on %s, fee %v", id, size, from.ID, arrives, to.ID, day.Format(time.DateOnly), ask.Fee), func() (kernel.Receipt, error) {
		done, err := h.h.Accounts.Transfer(h.ctx, ask)
		return done.Receipt, err
	}) {
		for _, e := range entries {
			e.Group, e.Day = id, day
			h.paper.Entries = append(h.paper.Entries, e)
		}
	}
}

// between is how many of the smallest coins of one currency are worth one of another.
func (t table) between(from, to string) (*big.Rat, bool) {
	a, b := t.rates[from], t.rates[to]
	if a == nil || b == nil {
		return new(big.Rat), false
	}
	rate := new(big.Rat).Quo(a, b)
	return rate.Mul(rate, big.NewRat(coins(to), coins(from))), true
}

func (h *notedHousehold) say() {
	a, ok := h.anyAccount(inUse)
	if !ok {
		return
	}
	day, target := h.someDay(60, 0), h.rnd.Int64N(500_000)-100_000
	if h.rnd.IntN(2) == 0 {
		day = h.today()
	}
	if h.rnd.IntN(4) == 0 {
		target = h.paper.on(a, day) + int64(h.rnd.IntN(3)-1)
	}
	said := paperSaid{Day: day, Amount: target}
	if day.Equal(h.today()) {
		said.Known = []string{}
		for _, e := range h.paper.Entries {
			if e.Account == a.ID && e.Day.Equal(day) {
				said.Known = append(said.Known, e.ID)
			}
		}
	}
	if h.does(fmt.Sprintf("say %d for %s on %s", target, a.ID, day.Format(time.DateOnly)), func() (kernel.Receipt, error) {
		return h.h.Accounts.SetBalance(h.ctx, a.ID, accounts.BalanceUpdate{EntryID: h.id("s"), Target: money.New(target, a.Currency), Day: day, Description: "Said"})
	}) {
		at := h.paper.account(a.ID)
		at.Said = append(slices.DeleteFunc(at.Said, func(s paperSaid) bool { return s.Day.Equal(day) }), said)
	}
}

// change gives an entry another amount or another day, or takes it away.
func (h *notedHousehold) change() {
	if len(h.paper.Entries) == 0 {
		return
	}
	e := pick(h, h.paper.Entries...)
	a := *h.paper.account(e.Account)
	form, err := h.h.Transactions.Form(h.ctx, e.realID(), transactions.Seed{})
	h.ok(err)
	if h.rnd.IntN(3) == 0 {
		page, err := h.h.Transactions.Transaction(h.ctx, e.realID())
		h.ok(err)
		if h.does("remove "+e.ID, func() (kernel.Receipt, error) {
			return h.h.Transactions.Remove(h.ctx, []transactions.Ref{page.Ref})
		}) {
			h.paper.Entries = slices.DeleteFunc(h.paper.Entries, func(o paperEntry) bool {
				return o.ID == e.ID || e.Group != "" && o.Group == e.Group && !isFee(o) && !isFee(e)
			})
		}
		return
	}
	if e.Group != "" {
		return
	}
	day, size := e.Day, max(e.Amount, -e.Amount)
	if h.rnd.IntN(2) == 0 {
		day = h.sayingDay(a, h.someDay(150, 20))
	} else {
		size = 1 + h.rnd.Int64N(60_000)
	}
	edit := form.Edit
	edit.Day, edit.Amount = day, new(money.New(size, a.Currency))
	if h.does(fmt.Sprintf("change %s to %d on %s", e.ID, size, day.Format(time.DateOnly)), func() (kernel.Receipt, error) { return h.h.Transactions.Edit(h.ctx, edit) }) {
		h.paper.move(e, day, size)
	}
}

func isFee(e paperEntry) bool { return e.Group != "" && e.ID == e.Group+"/fee" }

// move puts an entry on another day. The balance of a day that somebody said had it when it was on an earlier day.
func (n *notebook) move(e paperEntry, day time.Time, size int64) {
	at := slices.IndexFunc(n.Entries, func(o paperEntry) bool { return o.ID == e.ID })
	if e.Amount < 0 {
		size = -size
	}
	n.Entries[at].Day, n.Entries[at].Amount = day, size
	a := n.account(e.Account)
	for i, s := range a.Said {
		if s.Known != nil && s.Day.Equal(day) && e.Day.Before(day) {
			a.Said[i].Known = append(slices.Clone(s.Known), e.ID)
		}
	}
}

// tick ticks some entries, and sometimes finishes the statement.
func (h *notedHousehold) tick() {
	a, ok := h.anyAccount(func(a paperAccount) bool { return inUse(a) && (a.Kind == "cash" || a.Kind == "cards") })
	if !ok {
		return
	}
	day, ids := h.someDay(60, 0), []string(nil)
	if len(a.Said) > 0 && h.rnd.IntN(3) == 0 {
		day = a.Said[len(a.Said)-1].Day // the statement is of the day that somebody said a balance for
		h.seen["statement of a day with a said balance"]++
	}
	for _, e := range h.paper.Entries {
		if e.Account == a.ID && !e.Cleared && !e.Day.After(day) && h.rnd.IntN(4) > 0 {
			ids = append(ids, e.ID)
		}
	}
	real := make([]string, len(ids))
	for i, id := range ids {
		real[i] = paperEntry{ID: id}.realID()
	}
	if len(ids) > 0 && h.does(fmt.Sprintf("tick %v on %s", ids, a.ID), func() (kernel.Receipt, error) { return h.h.Accounts.SetCleared(h.ctx, a.ID, true, real...) }) {
		for i, e := range h.paper.Entries {
			if slices.Contains(ids, e.ID) {
				h.paper.Entries[i].Cleared = true
			}
		}
	}
	if h.rnd.IntN(2) == 0 {
		return
	}
	balance := money.New(h.paper.matched(a, day), a.Currency)
	if h.does(fmt.Sprintf("finish the statement of %s at %d on %s", a.ID, balance.Amount, day.Format(time.DateOnly)), func() (kernel.Receipt, error) {
		done, err := h.h.Accounts.FinishReconciliation(h.ctx, a.ID, accounts.Finish{Statement: accounts.Statement{Balance: &balance, Day: day}})
		return done.Receipt, err
	}) {
		at := h.paper.account(a.ID)
		at.Said = slices.DeleteFunc(at.Said, func(s paperSaid) bool { return !s.Day.After(day) })
	}
}

// arrange changes what counts and whose an account is.
func (h *notedHousehold) arrange() {
	a := pick(h, h.paper.Accounts...)
	if h.rnd.IntN(3) == 0 {
		if h.does(fmt.Sprint("put away ", a.ID, !a.Away), func() (kernel.Receipt, error) { return h.h.Accounts.SetArchived(h.ctx, a.ID, !a.Away) }) {
			h.paper.account(a.ID).Away = !a.Away
		}
		return
	}
	form, err := h.h.Accounts.Form(h.ctx, a.ID)
	h.ok(err)
	edit := form.Edit
	a.LeftOut, a.Owner = h.rnd.IntN(4) == 0, pick(h, "", "m1", "ben", "cleo")
	edit.ExcludeNetWorth, edit.OwnerID, a.Shares, edit.Shares = a.LeftOut, a.Owner, nil, nil
	if a.Owner == "" {
		edit.OwnerID = domain.GroupOwnerID
	}
	if h.rnd.IntN(4) == 0 {
		part := 1 + h.rnd.IntN(98)
		a.Shares = map[string]int{"m1": part, "ben": 1, "cleo": 99 - part}
		if part == 99 {
			delete(a.Shares, "cleo")
		}
		edit.Shares = map[string]int{"m1": part, "ben": 1, "cleo": 99 - part}
	}
	if h.does(fmt.Sprintf("arrange %s: left out %v, owner %q, shares %v", a.ID, a.LeftOut, a.Owner, a.Shares), func() (kernel.Receipt, error) { return h.h.Accounts.Edit(h.ctx, edit) }) {
		*h.paper.account(a.ID) = a
	}
}

// rates changes a rate or the main currency, or takes a rate away.
func (h *notedHousehold) rates() {
	now, err := h.h.Settings.Currencies(h.ctx)
	h.ok(err)
	if len(now.Rates) == 0 {
		return
	}
	r := pick(h, now.Rates...)
	switch h.rnd.IntN(4) {
	case 0:
		ask := settings.BaseDraft{Code: r.Code, Worth: "1.5"}
		move, err := h.h.Settings.PreviewBase(h.ctx, ask)
		if err != nil {
			return
		}
		h.does("main currency "+r.Code, func() (kernel.Receipt, error) { return h.h.Settings.SetBase(h.ctx, ask, move.Stamp) })
	case 1:
		h.does("no rate for "+r.Code, func() (kernel.Receipt, error) { return h.h.Settings.RemoveRate(h.ctx, r.Code, r.Stamp) })
	default:
		worth := pick(h, "0.013", "1.07", "2", "0.333333333333", "151.2")
		h.does("rate "+r.Code+" "+worth, func() (kernel.Receipt, error) {
			return h.h.Settings.SetRate(h.ctx, settings.RateEdit{RateDraft: settings.RateDraft{Code: r.Code, Worth: worth, Day: h.today()}, Stamp: r.Stamp})
		})
	}
}

// live lets things happen, compares after each, and then takes all of them back and brings them back again.
func (h *notedHousehold) live(steps int) {
	h.compare()
	for range steps {
		switch h.rnd.IntN(13) {
		case 0, 1, 2:
			h.enter()
		case 3, 4:
			h.move()
		case 5, 6:
			h.say()
		case 7:
			h.change()
		case 8:
			h.change()
		case 9:
			h.tick()
		case 10:
			h.arrange()
		case 12:
			h.group()
		case 11:
			if h.rnd.IntN(2) == 0 {
				h.rates()
			} else {
				h.now = h.now.AddDate(0, 0, 1+h.rnd.IntN(4))
				h.steps = append(h.steps, "it is "+h.today().Format(time.DateOnly))
				h.receipts = nil // what a day brings by itself is not taken back
			}
		}
		h.compare()
	}
	h.backAndForth()
}
