// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package websync_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/store"
)

// likeOneDevice lets a remove something while b, which has not heard of it, does something else. b syncs
// first. It compares the books with those of one device that did what b did and then what a did.
func likeOneDevice(t *testing.T, ctx context.Context, raw []byte, remove, other func(*reviewDevice), compare ...bool) store.Dataset {
	t.Helper()
	devs := reviewCluster(t, ctx, "one-by-one", raw)
	a, b := devs[0], devs[1]
	base, err := a.app.ExportJSON()
	a.must("export", err)
	remove(a)
	other(b)
	b.sync(ctx)
	a.sync(ctx)
	first := booksText(t, a.data())
	reviewSettleAll(ctx, b, a)
	if last := booksText(t, a.data()); first != last {
		t.Errorf("the books were not in order after the first sync: %s", firstDifference(first, last))
	}
	assertReviewSame(t, a, b)
	if slices.Contains(compare, false) {
		return a.data()
	}

	one := wrapReviewDevice(t, bootR2Device(t, ctx, newR2ServerWay(t, false), "one", r2BootOpts{setPasscode: true}))
	one.must("import", one.app.ImportJSON(base))
	other(one)
	remove(one)
	if want, have := booksText(t, one.data()), booksText(t, a.data()); want != have {
		t.Errorf("not the books of one device: %s", firstDifference(want, have))
	}
	return a.data()
}

// The laptop deletes a payment. The phone meanwhile adds the bill that it paid. The bill is open
// again, or nobody would pay it.
func TestABillPaidWithARemovedPaymentIsOpenAgain(t *testing.T) {
	r2WithTimeout(t, 120*time.Second, func(ctx context.Context) {
		ds, err := store.Import(seedReviewHousehold(t, 20, 0))
		if err != nil {
			t.Fatal(err)
		}
		due := reviewDay(2)
		pay := namedPayment("rent-paid")
		pay.Date, pay.Payee, pay.Amount = due, "Rent", usd(-1234_00)
		ds.Transactions = append(ds.Transactions, pay)
		raw, err := store.Export(ds)
		if err != nil {
			t.Fatal(err)
		}
		got := likeOneDevice(t, ctx, raw, func(d *reviewDevice) {
			refs, err := d.host.Transactions.Refs(ctx, []string{"rent-paid"})
			d.must("refs", err)
			_, err = d.host.Transactions.Remove(ctx, refs)
			d.must("remove", err)
		}, func(d *reviewDevice) {
			d.plan(ctx, "test.bill", func(tx *kernel.Tx) error {
				bill := domain.Recurring{ID: "rent", Label: "Rent", AccountID: "chk", CategoryID: "c1", Amount: usd(-1234_00), Cadence: domain.CadenceMonthly, NextDue: due}
				if err := kernel.Put(tx, kernel.Recurring, bill.Advance()); err != nil {
					return err
				}
				return kernel.Put(tx, kernel.TxnLinks, domain.TxnLink{ID: "rent-match", Kind: domain.TxnLinkBillMatch, TxnIDs: []string{"rent-paid"},
					RecurringID: "rent", OccurrenceDate: due, CreatedAt: due})
			})
		})
		i := slices.IndexFunc(got.Recurring, func(r domain.Recurring) bool { return r.ID == "rent" })
		if len(got.TxnLinks) != 0 || !got.Recurring[i].NextDue.Equal(due) {
			t.Errorf("the bill is due on %s with %d matches, want %s with none", got.Recurring[i].NextDue, len(got.TxnLinks), due)
		}
	})
}

// An heir can leave as well before the other device hears of either. What it added goes to who has the things now.
func TestAnHeirWhoLeftPassesOn(t *testing.T) {
	r2WithTimeout(t, 120*time.Second, func(ctx context.Context) {
		likeOneDevice(t, ctx, seedNames(t, "members"), func(d *reviewDevice) {
			for _, step := range [][2]string{{leavingID, heirID}, {heirID, stayingID}} {
				_, err := d.host.Household.RemovePerson(ctx, step[0], step[1])
				d.must("remove", err)
			}
		}, func(d *reviewDevice) {
			d.plan(ctx, "test.goal", func(tx *kernel.Tx) error {
				g := namedGoal("trip")
				g.OwnerID, g.Scope = leavingID, domain.ScopeIndividual
				return kernel.Put(tx, kernel.Goals, g)
			})
		})
	})
}

// Values name records too: saved views, favourites, what counts as essential, how somebody arranged the menu.
func TestSavedValuesNameNobodyWhoIsGone(t *testing.T) {
	view := func(field, id string) string {
		return `{"v1":"{\"id\":\"v1\",\"name\":\"Mine\",\"view\":{\"time\":{},\"` + field + `\":[\"` + id + `\"]}}"}`
	}
	favourite := func(field string) string {
		return `{"items":[{"id":"f1","name":"Lunch","amountMinor":100,"` + field + `":"` + leavingID + `"}]}`
	}
	for _, v := range []struct {
		removal, key string
		space        kernel.Keyspace
		value        string
	}{
		{"a person with an heir", "cashflux:saved-txn-views", kernel.SettingValues, view("members", leavingID)},
		{"a person without an heir", "cashflux:saved-txn-views", kernel.SettingValues, view("members", leavingID)},
		{"a person with an heir", "cashflux:nav-menu:" + leavingID, kernel.Values, `{"order":[]}`},
		{"a category into another", "cashflux:saved-txn-views", kernel.SettingValues, view("categories", leavingID)},
		{"a category into another", "cashflux:txntemplates", kernel.Values, favourite("categoryId")},
		{"a category into another", "regularSpendOverrides.v1", kernel.Values, `{"essentialCategoryIds":["` + leavingID + `"]}`},
		{"a category", "cashflux:txntemplates", kernel.Values, favourite("categoryId")},
		{"an account", "cashflux:txntemplates", kernel.Values, favourite("accountId")},
		{"a payment", "regularSpendOverrides.v1", kernel.Values, `{"oneOffTransactionIds":["` + leavingID + `"]}`},
		{"a goal", "cashflux:goals:roundupconfig", kernel.Values, `{"targetGoalId":"` + leavingID + `","enabled":true}`},
	} {
		i := slices.IndexFunc(removals(), func(r removal) bool { return r.name == v.removal })
		r := removals()[i]
		t.Run(v.removal+", "+strings.ReplaceAll(v.key, leavingID, "their own"), func(t *testing.T) {
			t.Parallel()
			r2WithTimeout(t, 120*time.Second, func(ctx context.Context) {
				got := likeOneDevice(t, ctx, seedNames(t, r.table), func(d *reviewDevice) {
					d.must("remove", r.remove(ctx, d.host))
				}, func(d *reviewDevice) {
					d.plan(ctx, "test.value", func(tx *kernel.Tx) error { return kernel.SetValue(tx, v.space, v.key, v.value) })
				}, !r.alone) // one device refuses to remove a category that is used
				if left := places(t, got, leavingID, r.keeps); len(left) > 0 {
					t.Errorf("names that lead nowhere: %s", strings.Join(left, ", "))
				}
			})
		})
	}
}
