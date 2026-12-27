// SPDX-License-Identifier: MIT

package transactions

import (
	"cmp"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/settings"
	"github.com/monstercameron/CashFlux/internal/transferpair"
)

// decade is a household with ten years of varied transactions.
func decade(t testing.TB, count int) *kerneltest.Fixture {
	t.Helper()
	f := kerneltest.New(t)
	f.Broken("a household has splits that miss a cent and transfers without their other side", integrity.CheckSplitSum, integrity.CheckTransferOrphan)
	f.Clock.Set(lastDay.Add(9 * time.Hour))
	f.Store.Write(t, "settings", "app", settings.Settings{BaseCurrency: "USD", FXRates: currency.Quotes(map[string]float64{"EUR": 1.1})})
	account := func(id string, kind domain.AccountType, code string) domain.Account {
		return domain.Account{ID: id, Name: id, Class: domain.ClassAsset, Type: kind, Currency: code}
	}
	old := account("old", domain.TypeSavings, "USD")
	old.Archived = true
	kerneltest.Seed(t, f, kernel.Accounts, old, account("checking", domain.TypeChecking, "USD"), account("savings", domain.TypeSavings, "USD"),
		account("card", domain.TypeCreditCard, "USD"), account("euro", domain.TypeChecking, "EUR"), account("swiss", domain.TypeChecking, "CHF"))
	kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "groceries", Name: "Groceries", Kind: domain.KindExpense},
		domain.Category{ID: "fun", Name: "Fun", Kind: domain.KindExpense}, domain.Category{ID: "pay", Name: "Salary", Kind: domain.KindIncome}) // "food" is gone
	kerneltest.Seed(t, f, kernel.Members, domain.Member{ID: "ana", Name: "Ana"}, domain.Member{ID: "ben", Name: "Ben"})
	kerneltest.Seed(t, f, kernel.PayeeAliases, domain.PayeeAlias{ID: "a1", RawPayee: "Corner Cafe B", Display: "The Corner"})
	all, links := TenYears(count)
	for i := range all { // some are flagged, some have odd payees
		switch i % 50 {
		case 0:
			all[i].Tags = []string{"needs-review"}
		case 1:
			all[i].Payee = ""
		case 2:
			all[i].Payee, all[i].Source = "  corner cafe b ", domain.TxnSourceManual
		case 3:
			all[i].Payee, all[i].Source = "Shell Oil 4471", domain.TxnSourceManual
		case 4:
			all[i].Payee, all[i].Desc, all[i].Source = "", "Shell Oil 4471", domain.TxnSourceManual
		}
	}
	kerneltest.Seed(t, f, kernel.Transactions, all...)
	kerneltest.Seed(t, f, kernel.TxnLinks, links...)
	return f
}

// reading runs a check on the books as a query has them.
func reading(t *testing.T, f *kerneltest.Fixture, check func(b *books)) {
	t.Helper()
	_, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (bool, error) {
		b, err := readBooks(r, f.Kernel.Now())
		if err == nil {
			_, err = b.txns()
		}
		if err == nil {
			check(b)
		}
		return true, err
	})
	if err != nil {
		t.Fatal(err)
	}
}

// sidesAsBefore checks the kept sides against the index they are made from, and returns how many there are.
func sidesAsBefore(t *testing.T, b *books) int {
	t.Helper()
	sides, linked := transferpair.NewSides(b.all, b.rates, b.accounts...), 0
	for _, tx := range b.all {
		want, wantOK := sides.Of(tx.ID)
		got, ok, err := b.otherSide(tx.ID)
		if err != nil {
			t.Fatalf("other side of %s: %v", tx.ID, err)
		}
		if ok != wantOK || got.ID != want.ID || got.Amount != want.Amount {
			t.Fatalf("other side of %s = %q %v, want %q %v", tx.ID, got.ID, ok, want.ID, wantOK)
		}
		if ok {
			linked++
		}
	}
	return linked
}

func TestOtherSideAsTheIndexSays(t *testing.T) {
	f := decade(t, 1500)
	count := func() (linked int) {
		reading(t, f, func(b *books) { linked = sidesAsBefore(t, b) })
		return linked
	}
	before := count()
	if before == 0 {
		t.Fatal("the household has no linked transfers")
	}
	if again := count(); again != before {
		t.Fatalf("kept: %d sides, want %d", again, before)
	}
	out := domain.Transaction{ID: "new-out", AccountID: "checking", TransferAccountID: "savings", TransferGroupID: "g", Date: lastDay, Amount: inDollars(-777), Source: domain.TxnSourceManual}
	in := out
	in.ID, in.AccountID, in.TransferAccountID, in.Amount = "new-in", "savings", "checking", inDollars(777)
	kerneltest.Seed(t, f, kernel.Transactions, out, in)
	if got := count(); got != before+2 {
		t.Fatalf("after a new transfer: %d sides, want %d", got, before+2)
	}
	f.Identity.Become(domain.RoleViewer)
	if got := count(); got != before+2 {
		t.Fatalf("for another member: %d sides, want %d", got, before+2)
	}
	f.Identity.Become(domain.RoleOwner)
	if _, err := f.Kernel.Do(t.Context(), kernel.Command{Name: "test.undo", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		for _, id := range []string{"new-out", "new-in"} {
			if _, err := kernel.Delete(tx, kernel.Transactions, id); err != nil {
				return err
			}
		}
		b, err := readBooks(tx, tx.Now())
		if err != nil {
			return err
		}
		if _, ok, err := b.otherSide("new-out"); err != nil {
			return err
		} else if ok { // a command sees its own changes
			t.Error("the removed transfer still has a side")
		}
		return nil
	}}); err != nil {
		t.Fatal(err)
	}
	if got := count(); got != before {
		t.Fatalf("after it was undone: %d sides, want %d", got, before)
	}
}

func TestPayeesAreCalledAsBefore(t *testing.T) {
	f := decade(t, 1500)
	reading(t, f, func(b *books) {
		seen := map[string]bool{}
		for _, tx := range b.all {
			raw := cmp.Or(strings.TrimSpace(tx.Payee), strings.TrimSpace(tx.Desc))
			want := b.names.Resolve(raw)
			if tx.Source == domain.TxnSourceManual && strings.TrimSpace(tx.Payee) != "" && !b.names.HasLearned(raw) &&
				raw != strings.ToUpper(raw) && raw != strings.ToLower(raw) {
				want = raw
			}
			if got := b.payee(tx); got != want {
				t.Fatalf("payee of %s = %q, want %q", tx.ID, got, want)
			}
			if got := b.shop(tx); got != strings.ToLower(want) {
				t.Fatalf("shop of %s = %q, want %q", tx.ID, got, strings.ToLower(want))
			}
			seen[want] = true
		}
		for _, name := range []string{"The Corner", "Shell Oil", "Shell Oil 4471"} { // learned, from a file, by hand
			if !seen[name] {
				t.Errorf("nobody is called %q", name)
			}
		}
	})
}

func TestSettledNeverWaits(t *testing.T) {
	f := decade(t, 3000)
	reading(t, f, func(b *books) {
		review, err := b.filterOf(View{Time: Time{Kind: AllDays}})
		if err != nil {
			t.Fatal(err)
		}
		want, settled := map[TierKind]int{}, 0
		for i, tx := range b.all {
			tier, err := b.tier(tx)
			if err != nil {
				t.Fatal(err)
			}
			if b.settled(&b.all[i]) {
				settled++
				if tier != "" {
					t.Fatalf("%s is settled and waits as %q", tx.ID, tier)
				}
			}
			want[tier]++
		}
		got, err := b.whyWaiting(review)
		if err != nil {
			t.Fatal(err)
		}
		count := 0
		for _, one := range got.Tiers {
			count += one.Count
			if want[one.Kind] != one.Count {
				t.Errorf("%s: %d wait, want %d", one.Kind, one.Count, want[one.Kind])
			}
		}
		if all := len(b.all) - want[""]; count != all || got.Count != all || len(got.Tiers) < 3 || settled == 0 {
			t.Errorf("%d wait in %d tiers, want %d; %d are settled", got.Count, len(got.Tiers), all, settled)
		}
	})
}

func TestDaysAsTheCalendarSays(t *testing.T) {
	first, last := lastDay.AddDate(0, 0, -3), lastDay
	for _, d := range []days{{}, {from: first}, {to: last}, {first, last}} {
		for _, hours := range []int{-23, -12, -1, 0, 1, 14, 23} {
			clock := time.FixedZone("", hours*3600+59*60)
			for at := first.AddDate(0, 0, -6); at.Before(last.AddDate(0, 0, 7)); at = at.Add(29 * time.Minute) {
				moment := at.In(clock)
				day := dateutil.CalendarDayUTC(moment)
				want := (d.from.IsZero() || !day.Before(d.from)) && (d.to.IsZero() || !day.After(d.to))
				if got := d.has(moment); got != want {
					t.Fatalf("%v within %v = %v, want %v", moment, d, got, want)
				}
			}
		}
	}
	if (days{first, last}).has(time.Time{}) || !(days{}).has(time.Time{}) {
		t.Error("a transaction without a day is in no days but all of them")
	}
}

// TestLazyTxnsParity checks that reading without preloading b.all gives the exact same Page,
// Calendar and Details as with b.all preloaded, on varied records (transfers, splits, refunds,
// several currencies, missing rates, archived accounts).
func TestLazyTxnsParity(t *testing.T) {
	f := decade(t, 1500)
	month := Time{Kind: Month, From: time.Date(2026, time.March, 1, 0, 0, 0, 0, time.UTC)}
	views := []View{
		{Time: month, Limit: 25},
		{Time: month, By: ByCategory},
		{Time: Time{Kind: AllDays}, AccountIDs: []string{"old"}, Limit: 25},
		{Time: Time{Kind: AllDays}, CategoryIDs: []string{"groceries"}, Limit: 25},
	}
	_, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (struct{}, error) {
		for _, v := range views {
			lazy, err := readBooks(r, f.Kernel.Now())
			if err != nil {
				return struct{}{}, err
			}
			gotPage, err := lazy.page(v, true)
			if err != nil {
				return struct{}{}, err
			}
			eager, err := readBooks(r, f.Kernel.Now())
			if err != nil {
				return struct{}{}, err
			}
			if _, err := eager.txns(); err != nil {
				return struct{}{}, err
			}
			wantPage, err := eager.page(v, true)
			if err != nil {
				return struct{}{}, err
			}
			if !pageEqual(gotPage, wantPage) {
				t.Fatalf("view %+v page mismatch", v)
			}
		}
		lazy, err := readBooks(r, f.Kernel.Now())
		if err != nil {
			return struct{}{}, err
		}
		gotCal, err := lazy.calendar(View{Time: month})
		if err != nil {
			return struct{}{}, err
		}
		if lazy.allLoaded {
			t.Errorf("calendar loaded full transaction slice")
		}
		eager, err := readBooks(r, f.Kernel.Now())
		if err != nil {
			return struct{}{}, err
		}
		all, err := eager.txns()
		if err != nil {
			return struct{}{}, err
		}
		wantCal, err := eager.calendar(View{Time: month})
		if err != nil {
			return struct{}{}, err
		}
		if !calendarEqual(gotCal, wantCal) {
			t.Fatalf("calendar mismatch")
		}
		for _, idx := range []int{0, 1, 2, len(all) / 2, len(all) - 1} {
			id := all[idx].ID
			lazyD, err := readBooks(r, f.Kernel.Now())
			if err != nil {
				return struct{}{}, err
			}
			gotD, err := lazyD.details(id, true)
			if err != nil {
				return struct{}{}, err
			}
			wantD, err := eager.details(id, true)
			if err != nil {
				return struct{}{}, err
			}
			if !detailsEqual(gotD, wantD) {
				t.Fatalf("details(%s) mismatch", id)
			}
		}
		return struct{}{}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func pageEqual(a, b Page) bool         { return reflect.DeepEqual(a, b) }
func calendarEqual(a, b Calendar) bool { return reflect.DeepEqual(a, b) }
func detailsEqual(a, b Details) bool   { return reflect.DeepEqual(a, b) }

// TestCachedHabitsAndShopsParity checks that cached category habits and the cached shop index
// match the uncached reference on varied records and invalidate on change, undo and member change.
func TestCachedHabitsAndShopsParity(t *testing.T) {
	f := decade(t, 1500)
	// Also seed a FilingRefused payment to exercise doubts.
	kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{
		ID: "refused", AccountID: "checking", Date: lastDay, Payee: "Corner Cafe A", Desc: "Corner Cafe A",
		Amount: inDollars(-500), Filing: domain.FilingRefused, Source: domain.TxnSourceManual,
	})
	reading(t, f, func(b *books) {
		want := kernelread.NewHabits(b.all, b.categories, b.shop)
		got, err := b.habitsOf()
		if err != nil {
			t.Fatal(err)
		}
		for _, tx := range b.all {
			w, wok := want.Of(tx)
			g, gok := got.Named(b.shop(tx), !tx.Amount.IsNegative())
			if gok != wok || g != w {
				t.Fatalf("habit(%s) = (%+v, %v), want (%+v, %v)", tx.ID, g, gok, w, wok)
			}
		}
	})

	// Check invalidation after edit, undo and member change.
	api := New(f.Kernel)
	target := domain.Transaction{
		ID: "habit-probe", AccountID: "checking", Date: lastDay, Payee: "Unique Roaster", Desc: "Unique Roaster",
		Amount: inDollars(-900), Source: domain.TxnSourceManual,
	}
	kerneltest.Seed(t, f, kernel.Transactions, target)
	d0, err := api.Transaction(t.Context(), "habit-probe")
	if err != nil {
		t.Fatal(err)
	}
	if d0.Suggested != nil && d0.Suggested.Why == WhyBefore {
		t.Fatalf("unexpected habit before history: %+v", d0.Suggested)
	}
	if d0.Similar != nil && d0.Similar.ByShop {
		t.Fatalf("unexpected same-shop similar before history: %+v", d0.Similar)
	}

	// Add an earlier categorized payment at the same shop via Kernel.Do so we can undo it.
	rec, err := f.Kernel.Do(t.Context(), kernel.Command{
		Name: "test.add-history", Needs: kernel.EditRecords,
		Plan: func(tx *kernel.Tx) error {
			return kernel.Put(tx, kernel.Transactions, domain.Transaction{
				ID: "habit-prev", AccountID: "checking", Date: lastDay.AddDate(0, 0, -2),
				Payee: "Unique Roaster", Desc: "Unique Roaster", CategoryID: "groceries",
				Amount: inDollars(-850), Reviewed: true, Source: domain.TxnSourceManual,
			})
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	d1, err := api.Transaction(t.Context(), "habit-probe")
	if err != nil {
		t.Fatal(err)
	}
	if d1.Suggested == nil || d1.Suggested.CategoryID != "groceries" || d1.Suggested.Why != WhyBefore {
		t.Fatalf("after history: suggested = %+v, want groceries/WhyBefore", d1.Suggested)
	}
	if d1.Similar == nil || !d1.Similar.ByShop || len(d1.Similar.Rows) != 1 || d1.Similar.Rows[0].ID != "habit-prev" {
		t.Fatalf("after history: similar = %+v", d1.Similar)
	}

	// Change member (viewer) -> same facts, CanEdit=false.
	f.Identity.Become(domain.RoleViewer)
	dViewer, err := api.Transaction(t.Context(), "habit-probe")
	if err != nil {
		t.Fatal(err)
	}
	if dViewer.CanEdit || dViewer.Similar == nil || !dViewer.Similar.ByShop {
		t.Fatalf("viewer details unexpected: canEdit=%v similar=%+v", dViewer.CanEdit, dViewer.Similar)
	}
	f.Identity.Become(domain.RoleOwner)

	// Undo -> habit and same-shop similar disappear immediately.
	if _, err := f.Undo(t.Context(), rec); err != nil {
		t.Fatal(err)
	}
	dUndo, err := api.Transaction(t.Context(), "habit-probe")
	if err != nil {
		t.Fatal(err)
	}
	if dUndo.Suggested != nil && dUndo.Suggested.Why == WhyBefore {
		t.Fatalf("after undo: stale habit %+v", dUndo.Suggested)
	}
	if dUndo.Similar != nil && dUndo.Similar.ByShop {
		t.Fatalf("after undo: stale similar %+v", dUndo.Similar)
	}
}

// A command that files one payment after another must not judge the next one by those it has filed.
func TestACommandDecidesByWhatWasThere(t *testing.T) {
	f := decade(t, 100)
	if _, err := f.Kernel.Do(t.Context(), kernel.Command{Name: "test.change", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		b, err := readBooks(tx, tx.Now())
		if err != nil {
			return err
		}
		all, err := kernel.List(tx, kernel.Transactions)
		if err != nil {
			return err
		}
		changed := all[0]
		changed.Payee = "Somebody else"
		if err := kernel.Put(tx, kernel.Transactions, changed); err != nil {
			return err
		}
		if got, ok, err := b.txnByID(changed.ID); err != nil || !ok || got.Payee != all[0].Payee {
			t.Errorf("the books say %q, want %q", got.Payee, all[0].Payee)
		}
		return b.eachTxn(func(tx *domain.Transaction) error {
			if tx.Payee == changed.Payee {
				t.Error("the books went along with a change of the command")
			}
			return nil
		})
	}}); err != nil {
		t.Fatal(err)
	}
}
