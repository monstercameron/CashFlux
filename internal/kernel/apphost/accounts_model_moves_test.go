// SPDX-License-Identifier: MIT

package apphost_test

import (
	"bytes"
	"errors"
	"fmt"
	"math/big"
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountedit"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
)

// amHome is a household that a seed makes, and that does something at random again and again.
type amHome struct {
	*mcEnv
	rnd    *rand.Rand
	seed   uint64
	base   string
	worth  map[string]*big.Rat
	people []string
	seen   map[string]int
	number int
	steps  []amStep
	// said is what somebody said that an account held at the end of a day. It stays so whatever is entered for other
	// days.
	said map[string]map[time.Time]amSaying
}

// amStep is a change with the whole store before and after it, to go back to and forth to.
type amStep struct {
	what          string
	receipt       kernel.Receipt
	before, after []byte
}

func amOne[T any](h *amHome, of ...T) T { return of[h.rnd.IntN(len(of))] }

func (h *amHome) today() time.Time { return mcDay(h.now.Year(), h.now.Month(), h.now.Day()) }

func (h *amHome) id(kind string) string {
	h.number++
	return fmt.Sprintf("%s%02d-%03d", kind, h.rnd.IntN(100), h.number) // the order of ids says nothing
}

// do makes a change. It may be refused, and then nothing is changed.
func (h *amHome) do(what string, change func() (kernel.Receipt, error)) bool {
	h.Helper()
	before := h.dump()
	receipt, err := change()
	after := h.dump()
	if err != nil {
		var invalid *kernel.InvalidError
		if !errors.As(err, &invalid) && !errors.Is(err, kernel.ErrConflict) {
			h.Fatalf("seed %d, %s: %v", h.seed, what, err)
		}
		if !bytes.Equal(before, after) {
			h.Errorf("seed %d, %s was refused and changed something%s", h.seed, what, mcDiff(before, after))
		}
		h.seen["refused"]++
		return false
	}
	h.seen[what]++
	h.steps = append(h.steps, amStep{what, receipt, before, after})
	if receipt.Changed() {
		h.again()
	}
	return true
}

// again undoes the last change and does it once more. The store has to be the same byte for byte each time.
func (h *amHome) again() {
	h.Helper()
	last := &h.steps[len(h.steps)-1]
	for i, want := range [][]byte{last.before, last.after} {
		var err error
		if last.receipt, err = h.host.Kernel.Undo(h.ctx, last.receipt); err != nil {
			h.Fatalf("seed %d, %s of %s: %v", h.seed, []string{"undo", "redo"}[i], last.what, err)
		}
		if got := h.dump(); !bytes.Equal(got, want) {
			h.Fatalf("seed %d, %s of %s is not exact%s", h.seed, []string{"undo", "redo"}[i], last.what, mcDiff(want, got))
		}
	}
}

// backAndForth undoes everything to the start, the last change first, and then does it all once more.
func (h *amHome) backAndForth() {
	h.Helper()
	step := func(name string, i int, want []byte) {
		h.Helper()
		var err error
		if h.steps[i].receipt, err = h.host.Kernel.Undo(h.ctx, h.steps[i].receipt); err != nil {
			h.Fatalf("seed %d, %s %d, %s: %v", h.seed, name, i, h.steps[i].what, err)
		}
		if got := h.dump(); !bytes.Equal(got, want) {
			h.Fatalf("seed %d, %s %d, %s is not exact%s", h.seed, name, i, h.steps[i].what, mcDiff(want, got))
		}
	}
	for i := range slices.Backward(h.steps) {
		step("undo", i, h.steps[i].before)
	}
	for i := range h.steps {
		step("redo", i, h.steps[i].after)
	}
}

func newAMHome(t *testing.T, seed uint64, seen map[string]int) *amHome {
	rnd := rand.New(rand.NewPCG(seed, 77))
	day := []time.Time{mcDay(2026, 3, 29), mcDay(2026, 12, 28), mcDay(2028, 2, 26), mcDay(2027, 7, 14)}[rnd.IntN(4)]
	zone := time.FixedZone("somewhere", []int{0, 14 * 3600, -11 * 3600, 19800}[rnd.IntN(4)])
	now := time.Date(day.Year(), day.Month(), day.Day(), rnd.IntN(24), rnd.IntN(60), 0, 0, zone)
	h := &amHome{mcEnv: newMC(t, now, false), rnd: rnd, seed: seed, seen: seen, base: "USD", worth: map[string]*big.Rat{}, people: []string{"ann", "ben", "cy"},
		said: map[string]map[time.Time]amSaying{}}
	h.member("ann", "Ann", domain.RoleOwner)
	h.member("ben", "Ben", domain.RoleAdmin)
	h.member("cy", "Cy", domain.RoleAdmin)
	h.category("fun", "Fun", categories.Spending)
	h.category("pay", "Pay", categories.Income)
	if h.base = amOne(h, "USD", "USD", "EUR", "JPY", "KWD"); h.base != "USD" {
		draft := settings.BaseDraft{Code: h.base, Worth: "1.25"}
		preview, err := h.host.Settings.PreviewBase(h.ctx, draft)
		h.must(err)
		_, err = h.host.Settings.SetBase(h.ctx, draft, preview.Stamp)
		h.must(err)
		h.worth["USD"] = big.NewRat(100, 125)
	}
	h.worth[h.base] = big.NewRat(1, 1)
	for _, code := range []string{"USD", "EUR", "JPY", "KWD"} {
		if code != h.base {
			h.rates(code)
		}
	}
	for range 7 {
		h.open()
	}
	for i := range 2 {
		group := accounts.GroupDraft{ID: h.id("p"), Name: fmt.Sprint("Group ", i), AccountIDs: []string{h.someAccount().ID, h.someAccount().ID}}
		h.do("group", func() (kernel.Receipt, error) { return h.host.Accounts.AddGroup(h.ctx, group) })
		target := money.New(1+h.rnd.Int64N(500_000), h.base)
		id := h.id("g")
		h.do("goal", func() (kernel.Receipt, error) {
			return h.host.Goals.Add(h.ctx, goals.Draft{ID: id, Name: fmt.Sprint("Goal ", i), Measure: goals.Money, Currency: h.base, Target: &target, OwnerID: goals.Shared})
		})
	}
	return h
}

// rates gives a currency a rate, another one, or takes it away.
func (h *amHome) rates(code string) {
	if code == h.base {
		return
	}
	if h.worth[code] != nil && h.rnd.IntN(3) == 0 {
		page, err := h.host.Settings.Currencies(h.ctx)
		h.must(err)
		for _, r := range page.Rates {
			if r.Code == code && h.do("take a rate away", func() (kernel.Receipt, error) { return h.host.Settings.RemoveRate(h.ctx, code, r.Stamp) }) {
				delete(h.worth, code)
			}
		}
		return
	}
	says := amOne(h, "1.0837", "0.0067", "3.2541", "148.37", "0.7313", "0.333333", "2")
	page, err := h.host.Settings.Currencies(h.ctx)
	h.must(err)
	var stamp kernel.Stamp
	for _, r := range page.Rates {
		if r.Code == code {
			stamp = r.Stamp
		}
	}
	if h.do("rate", func() (kernel.Receipt, error) {
		return h.host.Settings.SetRate(h.ctx, settings.RateEdit{RateDraft: settings.RateDraft{Code: code, Worth: says, Day: h.today()}, Stamp: stamp})
	}) {
		h.worth[code], _ = new(big.Rat).SetString(says)
	}
}

// amount is small, round or large, so that accounts are equal now and then and percentages are left over.
func (h *amHome) amount() int64 {
	return amOne(h, 1+h.rnd.Int64N(9), 1000*(1+h.rnd.Int64N(5)), 1+h.rnd.Int64N(90_000), 1+h.rnd.Int64N(9_000_000))
}

// open adds an account of any kind, currency and owner.
func (h *amHome) open() {
	kind := amOne(h, domain.TypeChecking, domain.TypeChecking, domain.TypeSavings, domain.TypeCreditCard, domain.TypeCreditCard, domain.TypeLoan, domain.TypeInvestment, domain.TypeProperty)
	d := accountedit.Details{Name: fmt.Sprint(amOne(h, "Zulu ", "alpha ", "Mike ", "bravo "), h.number), Type: kind, Currency: amOne(h, h.base, h.base, "USD", "EUR", "JPY", "KWD", "GBP"),
		OwnerID: amOne(h, domain.GroupOwnerID, "ann", "ben", "cy"), Institution: amOne(h, "", "", "North Bank", "south bank"), ExcludeNetWorth: h.rnd.IntN(8) == 0}
	if h.rnd.IntN(3) == 0 {
		d.OwnerID, d.Shares = "ann", amOne(h, map[string]int{"ann": 34, "ben": 33, "cy": 33}, map[string]int{"ann": 50, "cy": 50}, map[string]int{"ann": 1, "ben": 99})
	}
	owes := amOwing[kind] != ""
	if owes && h.rnd.IntN(4) > 0 {
		d.CreditLimit = money.New(1000*(1+h.rnd.Int64N(4000)), d.Currency)
	}
	if owes && h.rnd.IntN(3) == 0 { // a bill every month, and interest that is booked with each payment on a loan
		apr := amOne(h, 0, 4.99, 19.9)
		d.APR, d.DueDay, d.MinPayment = &apr, 1+h.rnd.IntN(28), money.New(1+h.rnd.Int64N(40_000), d.Currency)
	}
	if kind == domain.TypeSavings && h.rnd.IntN(3) == 0 {
		d.LockUntil = h.today().AddDate(0, 0, h.rnd.IntN(40)-10)
	}
	id, start := h.id("a"), money.New(amOne(h, h.amount(), 1000, 2000), d.Currency) // often equal
	if h.rnd.IntN(6) == 0 {
		start.Amount = 0
	}
	h.do("account", func() (kernel.Receipt, error) {
		return h.host.Accounts.Add(h.ctx, accounts.Draft{ID: id, Details: d, Start: &accounts.Start{Amount: start, Owed: owes != (h.rnd.IntN(8) == 0)}})
	})
}

// books reads what is stored for the second way to work it out.
func (h *amHome) books() *amBooks {
	h.Helper()
	b := &amBooks{base: h.base, today: h.today(), people: h.people, worth: h.worth, entries: map[string][]domain.Transaction{}}
	var err error
	b.accounts, err = h.app.Store().ListAccounts()
	h.must(err)
	b.goals, err = h.app.Store().ListGoals()
	h.must(err)
	all, err := h.app.Store().ListTransactions()
	h.must(err)
	for _, t := range all {
		b.entries[t.AccountID] = append(b.entries[t.AccountID], t)
	}
	return b
}

// someAccount is one in use.
func (h *amHome) someAccount() domain.Account {
	list, err := h.app.Store().ListAccounts()
	h.must(err)
	var inUse []domain.Account
	for _, a := range list {
		if !a.Archived {
			inUse = append(inUse, a)
		}
	}
	return amOne(h, inUse...)
}

func (h *amHome) someEntry() (domain.Transaction, bool) {
	list, err := h.app.Store().ListTransactions()
	h.must(err)
	if len(list) == 0 {
		return domain.Transaction{}, false
	}
	return amOne(h, list...), true
}

// day is one of the last two months or of the next days, and now and then one of the last year.
func (h *amHome) day() time.Time {
	return h.today().AddDate(0, 0, 5-h.rnd.IntN(amOne(h, 65, 65, 65, 400)))
}

// move does something at random.
func (h *amHome) move() {
	switch k := h.rnd.IntN(29); {
	case k < 8:
		h.pay()
	case k < 11:
		h.transfer()
	case k < 14:
		h.correct()
	case k < 17:
		h.change()
	case k < 19:
		h.statement()
	case k < 22:
		h.aside()
	case k < 23:
		h.rates(amOne(h, "USD", "EUR", "JPY", "KWD", h.base, h.base))
	case k < 25:
		h.now = h.now.Add(time.Duration(1+h.rnd.IntN(200)) * time.Hour)
	case k < 27:
		h.sweep()
	case k < 28:
		h.keep()
	default:
		h.open()
	}
}

func (h *amHome) pay() {
	a := h.someAccount()
	d := transactions.Draft{ID: h.id("t"), AccountID: a.ID, Day: h.day(), Payee: "Shop", Amount: mcAmt(h.amount(), a.Currency), CategoryID: "fun",
		LeftOut: h.rnd.IntN(8) == 0, Cleared: h.rnd.IntN(4) == 0}
	switch h.rnd.IntN(5) {
	case 0, 1:
		d.ComesIn, d.CategoryID = true, "pay"
	case 2:
		d.ComesIn, d.MoneyBack = true, true
	}
	h.do("payment", func() (kernel.Receipt, error) { return h.host.Transactions.Add(h.ctx, d) })
}
