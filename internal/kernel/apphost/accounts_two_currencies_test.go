// SPDX-License-Identifier: MIT

package apphost

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/money"
)

// TestWhatIsInAnotherCurrencyIsNeitherCountedNorLost gives an account entries in euros, as a second device does that
// had it in euros before the two met. The notebook has them as an account of their own from the start: that is what
// is left when somebody separates them. Until then the account is worth what its own entries come to.
func TestWhatIsInAnotherCurrencyIsNeitherCountedNorLost(t *testing.T) {
	seen := map[string]int{}
	from, seeds := notebookSeeds()
	for seed := from; seed < from+seeds; seed++ {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			h := &notedHousehold{books: newBooks(t), rnd: rand.New(rand.NewPCG(seed, 0x2C)), seen: seen}
			h.inTwoCurrencies()
		})
	}
	if (seen["said in euros"] == 0 || seen["said in both"] == 0) && seeds > 5 {
		t.Error("nobody said a balance in euros")
	}
}

func (h *notedHousehold) inTwoCurrencies() {
	h.rate("EUR", "1.0837")
	home := paperAccount{ID: "chk", Name: "Checking", Currency: "USD", Kind: "cash", Opening: h.rnd.Int64N(300_000)}
	far := paperAccount{ID: "far", Name: "Far", Currency: "EUR", Kind: "cash"}
	h.account("chk", home.Name, domain.TypeChecking, "USD", home.Opening)
	h.account("far", far.Name, domain.TypeChecking, "EUR", 0)
	h.account("sav", "Savings", domain.TypeSavings, "USD", 100_00)
	h.paper.Accounts = []paperAccount{home, far}
	for range 12 {
		h.enter()
	}
	if h.rnd.IntN(2) == 0 {
		day, said := h.someDay(30, 0), h.rnd.Int64N(90_000)
		_, err := h.h.Accounts.SetBalance(h.ctx, "far", accounts.BalanceUpdate{EntryID: "said", Target: money.New(said, "EUR"), Day: day, Description: "Said"})
		h.ok(err)
		at := h.paper.account("far")
		at.Said = append(at.Said, paperSaid{Day: day, Amount: said})
		if day.Equal(h.today()) {
			at.Said[0].Known = []string{}
			for _, e := range h.paper.Entries {
				if e.Account == "far" && e.Day.Equal(day) {
					at.Said[0].Known = append(at.Said[0].Known, e.ID)
				}
			}
		}
		h.seen["said in euros"]++
	}
	h.meets()
	h.holds(map[string]int64{"chk": h.paper.on(*h.paper.account("chk"), h.today())})
	page, err := h.h.Accounts.Details(h.ctx, "chk", 0)
	h.ok(err)
	strays := 0
	for _, e := range h.paper.Entries {
		if e.Account == "far" {
			strays++
		}
	}
	strays += len(h.paper.account("far").Said)
	at := slices.IndexFunc(page.Concerns, func(c accounts.Concern) bool { return c.Kind == accounts.OtherCurrency })
	if strays == 0 {
		return
	}
	if at < 0 || page.Concerns[at].Count != strays || !slices.Equal(page.Concerns[at].Missing, []string{"EUR"}) {
		h.wrong("%d entries are in euros, and the page says %+v", strays, page.Concerns)
	}
	h.goesOn()
	before := h.records()
	receipt, err := h.h.Accounts.SeparateCurrencies(h.ctx, "chk")
	h.ok(err)
	h.apart()
	after := h.records()
	redo, err := h.h.Kernel.Undo(h.ctx, receipt)
	h.ok(err)
	if h.records() != before {
		h.wrong("Undo: %s", difference(before, h.records()))
	}
	_, err = h.h.Kernel.Undo(h.ctx, redo)
	h.ok(err)
	if h.records() != after {
		h.wrong("the redo: %s", difference(after, h.records()))
	}
	h.apart()
}

// goesOn is what somebody does with the account before they separate it. None of it is about the entries in euros.
func (h *notedHousehold) goesOn() {
	home := h.paper.account("chk")
	if h.rnd.IntN(2) == 0 {
		_, err := h.add("coffee", "chk", "c-food", dollars(4_00), false, h.today())
		h.ok(err)
		h.paper.Entries = append(h.paper.Entries, paperEntry{ID: "coffee", Account: "chk", Day: h.today(), Amount: -4_00})
	}
	if far := h.paper.account("far"); len(far.Said) > 0 && h.rnd.IntN(2) == 0 {
		day := far.Said[0].Day.AddDate(0, 0, -1)
		_, err := h.h.Accounts.SetBalance(h.ctx, "chk", accounts.BalanceUpdate{EntryID: "dollars", Target: dollars(777_00), Day: day, Description: "Said"})
		h.ok(err)
		home.Said = append(home.Said, paperSaid{Day: day, Amount: 777_00})
		h.seen["said in both"]++
	}
}

// meets puts the entries of the account in euros on the other one, and takes that account away.
func (h *notedHousehold) meets() {
	var file map[string]json.RawMessage
	h.ok(json.Unmarshal(h.file(), &file))
	var rows, all []map[string]any
	h.ok(json.Unmarshal(file["transactions"], &rows))
	h.ok(json.Unmarshal(file["accounts"], &all))
	for _, row := range rows {
		if row["accountId"] == "far" {
			row["accountId"] = "chk"
		}
	}
	all = slices.DeleteFunc(all, func(a map[string]any) bool { return a["id"] == "far" })
	var err error
	file["transactions"], err = json.Marshal(rows)
	h.ok(err)
	file["accounts"], err = json.Marshal(all)
	h.ok(err)
	delete(file, "auditEntries")
	delete(file, "balanceSnapshots")
	raw, err := json.Marshal(file)
	h.ok(err)
	h.open(raw)
}

// apart compares both accounts, today and on every one of the last days, with the notebook.
func (h *notedHousehold) apart() {
	h.t.Helper()
	for id, on := range map[string]paperAccount{"chk": *h.paper.account("chk"), "chk-in-eur": *h.paper.account("far")} {
		got, err := h.h.Accounts.Details(h.ctx, id, 6)
		h.ok(err)
		if got.Row.Amount == nil || *got.Row.Amount != money.New(h.paper.on(on, h.today()), on.Currency) || len(got.Concerns) > 0 && got.Concerns[0].Kind == accounts.OtherCurrency {
			h.wrong("%s holds %v (%+v), want %d %s", id, got.Row.Amount, got.Concerns, h.paper.on(on, h.today()), on.Currency)
		}
		for _, day := range got.Past {
			if want := h.paper.on(on, day.Day); day.Amount.Amount != want {
				h.wrong("%s held %v on %s, want %d", id, day.Amount, day.Day.Format(time.DateOnly), want)
			}
		}
		h.seen["days"] += len(got.Past)
	}
}
