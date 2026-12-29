// SPDX-License-Identifier: MIT

package routines_test

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/store"
)

// copies are those that the device keeps, with what can go wrong.
type copies struct {
	home   *device.Device
	whys   []settings.CopyWhy // of all that were ever kept
	fails  error
	during func()            // happens while a copy is kept
	named  map[string]string // the id of the device for the one that was given out, when blank is set
	blank  bool
}

func (c *copies) KeepCopy(ctx context.Context, why settings.CopyWhy) (settings.Copy, error) {
	if c.fails != nil {
		return settings.Copy{}, c.fails
	}
	kept, err := c.home.KeepCopy(ctx, why)
	if err != nil {
		return kept, err
	}
	if c.whys = append(c.whys, why); c.during != nil {
		c.during()
	}
	if c.blank {
		c.named = map[string]string{" ": kept.ID}
		kept.ID = " "
	}
	return kept, nil
}

func (c *copies) RemoveCopy(ctx context.Context, id string) error {
	return c.home.RemoveCopy(ctx, cmp.Or(c.named[id], id))
}

// kept returns the households in the copies that are there now, newest first.
func (c *copies) kept(t *testing.T) []store.Dataset {
	t.Helper()
	safety, err := c.home.Safety(t.Context())
	ok(t, err)
	var out []store.Dataset
	for _, each := range safety.Copies {
		file, err := c.home.CopyFile(t.Context(), each.ID)
		ok(t, err)
		ds, err := store.Import(file.Data)
		ok(t, err)
		out = append(out, ds)
	}
	return out
}

// card adds one that stores the 680.00 owed as positive, with a purchase of 30.00 that lowered it.
func (w *window) card(t *testing.T) {
	t.Helper()
	ok(t, w.app.PutAccount(domain.Account{ID: "card", Name: "Visa", Currency: "USD", Class: domain.ClassLiability, Type: domain.TypeCreditCard,
		OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, OpeningBalance: usd(68000), LiabilitySign: domain.LiabilityPositiveOwed}))
	w.buys(t, "shoes", -3000, domain.TxnSourceManual)
}

func (w *window) buys(t *testing.T, id string, amount int64, source domain.TxnSource) {
	t.Helper()
	ok(t, w.app.PutTransaction(domain.Transaction{ID: id, AccountID: "card", Date: date(5), Desc: id, Amount: usd(amount), Source: source}))
}

// owes is what a household shows that is owed on the card.
func owes(t *testing.T, accounts []domain.Account, rows []domain.Transaction) int64 {
	t.Helper()
	at := slices.IndexFunc(accounts, func(a domain.Account) bool { return a.ID == "card" })
	balance, err := ledger.Balance(accounts[at], rows)
	ok(t, err)
	return -balance.Amount * accounts[at].InflowSign()
}

func (w *window) owes(t *testing.T) int64 {
	t.Helper()
	return owes(t, w.app.Accounts(), w.app.Transactions())
}

// A purchase had lowered what is owed on a card. When the household is opened the card is corrected, after a
// copy, and what is booked by itself on the same day counts right.
func TestDebtsAreCorrected(t *testing.T) {
	c := newComputer()
	w := c.window(t)
	w.household(t)
	w.card(t)
	w.bill(t, "Gym", "card", date(10))
	ok(t, w.keeper.Save(t.Context()))
	c.close()
	c.now = c.now.Add(day)
	w = c.window(t)
	if got := w.owes(t); got != 65000 {
		t.Fatalf("before, %d is owed, want 65000", got)
	}
	c.pass(5 * time.Minute)
	if got := w.owes(t); got != 75000 || w.count("Gym") != 1 {
		t.Errorf("%d is owed after %v, want 68000 and purchases of 3000 and 4000", got, w.rows())
	}
	kept := w.copies.kept(t)
	if !slices.Equal(w.copies.whys, []settings.CopyWhy{settings.CopyDebts}) || len(kept) != 1 {
		t.Fatalf("copies: %v, %d there", w.copies.whys, len(kept))
	}
	if got := owes(t, kept[0].Accounts, kept[0].Transactions); got != 65000 {
		t.Errorf("%d is owed in the copy, want what it was", got)
	}
	want := []string{"“Visa” was corrected | It shows $710.00 owed now instead of $650.00 owed, because purchases had lowered it. Settings has a copy of your data from before."}
	if got := w.notes(t); !slices.Equal(got, want) {
		t.Errorf("it says %q", got)
	}
	c.close()
	writes := c.disk.writes
	w = c.window(t)
	c.pass(5 * time.Minute)
	if len(w.copies.whys) != 0 || c.disk.writes != writes || w.owes(t) != 75000 {
		t.Errorf("opened again: copies %v, %d writes, %d owed", w.copies.whys, c.disk.writes-writes, w.owes(t))
	}
	// It comes from a device that had not corrected the card yet, where a charge was positive.
	w.receives(t, domain.Transaction{ID: "late", Amount: usd(1000), Source: domain.TxnSourceScanned})
	if got := w.owes(t); got != 74000 {
		t.Fatalf("the late purchase makes it %d", got)
	}
	w.own.Look()
	c.pass(time.Minute)
	if got := w.owes(t); got != 76000 || !slices.Equal(w.copies.whys, []settings.CopyWhy{settings.CopyLateDebts}) {
		t.Errorf("after a late purchase %d is owed, want 76000, copies %v", got, w.copies.whys)
	}
}

// receives adds an entry on the card that another device made before it had corrected the card.
func (w *window) receives(t *testing.T, row domain.Transaction) {
	t.Helper()
	row.AccountID, row.Date, row.Desc = "card", date(6), row.ID
	raw, err := w.app.ExportJSON()
	ok(t, err)
	ds, err := store.Import(raw)
	ok(t, err)
	ds.Transactions = append(ds.Transactions, row)
	raw, err = store.Export(ds)
	ok(t, err)
	ok(t, w.app.ImportJSON(raw))
}

// The person hears what is different on the card.
func TestWhatIsSaidAboutADebt(t *testing.T) {
	for name, tt := range map[string]struct {
		row  domain.Transaction
		want string
	}{
		"a charge": {domain.Transaction{ID: "late", Amount: usd(1000), Source: domain.TxnSourceScanned},
			"It shows $720.00 owed now instead of $700.00 owed, because purchases had lowered it. The spending or income of some months counts differently as well."},
		"a payment": {domain.Transaction{ID: "late", Amount: usd(-90000), TransferAccountID: "checking", TransferGroupID: "pay"},
			"It shows $190.00 in your favor now instead of $1,610.00 owed, because payments had raised it."},
		"nothing that anybody notices": {domain.Transaction{ID: "late", Amount: usd(0), Source: domain.TxnSourceScanned}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			c := newComputer()
			w := c.window(t)
			w.household(t)
			w.card(t)
			c.sleep(day)
			before := w.notes(t)
			w.receives(t, tt.row)
			w.own.Look()
			c.pass(time.Minute)
			said := slices.DeleteFunc(w.notes(t), func(note string) bool { return slices.Contains(before, note) })
			var want []string
			if tt.want != "" {
				want = []string{"“Visa” was corrected | " + tt.want + " Settings has a copy of your data from before."}
			}
			if !slices.Equal(said, want) || len(w.copies.whys) != 2 {
				t.Errorf("it says %q, want %q, copies %v", said, want, w.copies.whys)
			}
		})
	}
}

// A charge on such a card was above zero, so that it could be filed under a category for income. That does not
// stop the correction, and the person hears which entry needs a category now.
func TestADebtWithSpendingUnderIncome(t *testing.T) {
	c := newComputer()
	w := c.window(t)
	w.household(t)
	w.card(t)
	ok(t, w.app.PutCategory(domain.Category{ID: "pay", Name: "Other income", Kind: domain.KindIncome}))
	ok(t, w.app.PutTransaction(domain.Transaction{ID: "cinema", AccountID: "card", Date: date(5), Desc: "Cinema", CategoryID: "pay", Amount: usd(1200), Source: domain.TxnSourceScanned}))
	c.sleep(day)
	if got := w.owes(t); got != 72200 {
		t.Errorf("%d is owed, want 72200", got)
	}
	want := "“Visa” was corrected | “Cinema” was filed under “Other income”, which is for income, but it is spending. It has no category now, so choose one on Transactions."
	if got := w.notes(t); len(got) != 2 || !slices.Contains(got, want) {
		t.Errorf("it says %q", got)
	}
}

// What somebody took back is not done again by itself, not on the next day either, until they put it back.
func TestACorrectionIsTakenBack(t *testing.T) {
	c := newComputer()
	w := c.window(t)
	w.household(t)
	w.card(t)
	c.sleep(day)
	if got := w.owes(t); got != 71000 {
		t.Fatalf("%d is owed, want 71000", got)
	}
	entries, err := kernel.Query(t.Context(), w.host.Kernel, func(r kernel.Reader) ([]auditlog.Entry, error) { return kernel.List(r, kernel.History) })
	ok(t, err)
	at := slices.IndexFunc(entries, func(e auditlog.Entry) bool { return e.Command == "accounts.repair-debt" })
	undo := func() {
		t.Helper()
		_, err := w.host.Kernel.Reverse(t.Context(), entries[at].ID, func(*kernel.Tx, kernel.Reversal) error { return nil })
		ok(t, err)
	}
	undo()
	said := w.notes(t)
	c.sleep(day)
	c.sleep(day)
	if got := w.owes(t); got != 65000 || len(w.notes(t)) != len(said) {
		t.Errorf("%d is owed after it was taken back, want 65000; it says %q", got, w.notes(t))
	}
	undo() // puts it back
	if got := w.owes(t); got != 71000 {
		t.Errorf("%d is owed after it was put back, want 71000", got)
	}
}

// Without a copy nothing is corrected, and the rest of the work goes on. It is made up for the next day,
// together with what was booked meanwhile.
func TestNoCopyOfTheDebts(t *testing.T) {
	c := newComputer()
	w := c.window(t)
	w.household(t)
	w.copies.fails = errors.New("full")
	w.card(t)
	w.bill(t, "Gym", "card", date(10))
	c.sleep(day)
	if w.owes(t) != 61000 || w.count("Gym") != 1 {
		t.Fatalf("%d is owed after %v", w.owes(t), w.rows())
	}
	if got := w.notes(t); len(got) != 1 || !strings.HasPrefix(got[0], "Some debts were not corrected | ") {
		t.Errorf("it says %q", got)
	}
	w.copies.fails = kernel.ErrConflict // the household changes all the time
	c.sleep(day)
	if w.owes(t) != 61000 || len(w.notes(t)) != 1 {
		t.Errorf("%d is owed, it says %q", w.owes(t), w.notes(t))
	}
	w.copies.fails = nil
	c.pass(2 * time.Minute)
	if got := w.owes(t); got != 75000 {
		t.Errorf("%d is owed, want 75000", got)
	}
}

// A debt with an entry that can be a charge or a payment waits for a person, and nothing else does.
func TestADebtAsks(t *testing.T) {
	c := newComputer()
	w := c.window(t)
	w.household(t)
	w.card(t)
	w.buys(t, "a file", 2500, domain.TxnSourceImported)
	w.bill(t, "Rent", "checking", date(10))
	c.sleep(day)
	if w.owes(t) != 67500 || len(w.copies.whys) != 0 || len(w.notes(t)) != 0 || w.count("Rent") != 1 {
		t.Errorf("%d owed, copies %v, says %v, rows %v", w.owes(t), w.copies.whys, w.notes(t), w.rows())
	}
}

// What other devices have sent is waited for, but not without an end.
func TestDebtsWaitForSync(t *testing.T) {
	c := newComputer()
	w := c.window(t)
	w.household(t)
	w.unsynced, w.wait = true, 30*time.Second
	w.card(t)
	w.bill(t, "Rent", "checking", date(10))
	c.now = c.now.Add(day)
	c.pass(70 * time.Second)
	if w.owes(t) != 65000 || len(w.copies.whys) != 0 || w.count("Rent") != 1 {
		t.Fatalf("it does not wait: %d owed, copies %v, rows %v", w.owes(t), w.copies.whys, w.rows())
	}
	// The server does not answer. What was typed as a purchase can still be a payment.
	w.wait = 0
	c.pass(35 * time.Second)
	if w.owes(t) != 65000 || len(w.copies.whys) != 0 {
		t.Fatalf("it guesses: %d owed, copies %v", w.owes(t), w.copies.whys)
	}
	w.unsynced = false
	w.own.Look()
	c.pass(2 * time.Second)
	if w.owes(t) != 71000 {
		t.Errorf("it waits on: %d owed", w.owes(t))
	}
}

// Two copies are in conflict, and sync holds the debts back until a person decides. What happens meanwhile
// does not make the app look more and more often.
func TestDebtsWaitForAPerson(t *testing.T) {
	c := newComputer()
	w := c.window(t)
	w.household(t)
	w.unsynced, w.wait = true, 30*time.Second
	w.card(t)
	for range 10 {
		w.own.Look()
		c.pass(2 * time.Second)
	}
	w.asked = 0
	c.pass(10 * time.Minute)
	if w.asked < 15 || w.asked > 25 {
		t.Errorf("it looks %d times in ten minutes, want one look every half minute", w.asked)
	}
	if w.owes(t) != 65000 || len(w.copies.whys) != 0 {
		t.Errorf("%d owed, copies %v", w.owes(t), w.copies.whys)
	}
}

// The card changes while the copy is made. The copy is not that of what is corrected, so there is a new one.
func TestADebtChangesMeanwhile(t *testing.T) {
	c := newComputer()
	w := c.window(t)
	w.household(t)
	w.card(t)
	w.copies.during = func() {
		w.copies.during = nil
		w.buys(t, "socks", -1000, domain.TxnSourceManual)
	}
	c.sleep(day)
	if w.owes(t) != 72000 || len(w.copies.whys) != 2 || len(w.copies.kept(t)) != 1 || len(w.copies.kept(t)[0].Transactions) != 2 {
		t.Errorf("%d owed, copies %v, %d there", w.owes(t), w.copies.whys, len(w.copies.kept(t)))
	}
}

// A debt that cannot be corrected is said once, and does not make a new copy after every change.
func TestADebtIsStuck(t *testing.T) {
	c := newComputer()
	w := c.window(t)
	w.household(t)
	w.card(t)
	w.copies.blank = true // which the kernel refuses
	c.sleep(day)
	c.sleep(day)
	if w.owes(t) != 65000 || len(w.copies.whys) != 1 || len(w.copies.kept(t)) != 0 {
		t.Errorf("%d owed, copies %v, %d there", w.owes(t), w.copies.whys, len(w.copies.kept(t)))
	}
	want := []string{"“Visa” was not corrected | Its balance can still be wrong. CashFlux tries again when you open it the next time."}
	if got := w.notes(t); !slices.Equal(got, want) {
		t.Errorf("it says %q", got)
	}
}
