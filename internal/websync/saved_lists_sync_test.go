// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package websync_test

import (
	"context"
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/txntemplate"
)

// Saved views, transaction templates, and dismissed suggestions merge item by item across devices,
// while changing the exact same view or template on both devices raises a conflict naming that item (R7-specialist-10-3).
func TestSavedViewsTemplatesAndDismissalsMergeItemByItem(t *testing.T) {
	t.Run("disjoint views templates and dismissals merge on sync without conflict", func(t *testing.T) {
		r2WithTimeout(t, 40*time.Second, func(ctx context.Context) {
			srv := newR2ServerWay(t, false)
			a := bootR2Device(t, ctx, srv, "sl-a", r2BootOpts{setPasscode: true})
			if err := a.app.PutAccount(edgeAccount("acc", "Main", 10000)); err != nil {
				t.Fatal(err)
			}
			a.signInAndStart(ctx, srv, "savedlists1", true, "")
			b := bootR2Device(t, ctx, srv, "sl-b", r2BootOpts{setPasscode: true})
			b.signInAndStart(ctx, srv, "savedlists1", false, r2ServerWorkspaceID(t, ctx, a))

			hostA, err := apphost.New(a.app, apphost.Options{Observers: []kernel.Observer{a.keeper, a.syncer}})
			if err != nil {
				t.Fatal(err)
			}
			hostB, err := apphost.New(b.app, apphost.Options{Observers: []kernel.Observer{b.keeper, b.syncer}})
			if err != nil {
				t.Fatal(err)
			}
			for _, d := range []*r2Device{a, b} {
				if err := d.syncer.SyncNow(ctx); err != nil {
					t.Fatal(err)
				}
			}

			// Offline: A saves View of A, template Coffee, and dismisses rule suggestion A.
			if _, err := hostA.Transactions.SaveView(ctx, "va", "View of A", transactions.View{Search: "aa", Time: transactions.Time{Kind: transactions.ThisMonth}}); err != nil {
				t.Fatal(err)
			}
			rawTmplA, err := txntemplate.Marshal(txntemplate.Store{Items: []domain.TxnTemplate{
				{ID: "ta", Name: "Coffee", AccountID: "acc", CategoryID: "cat-1", AmountMinor: 500, Currency: "USD"},
			}})
			if err != nil {
				t.Fatal(err)
			}
			if err := a.app.SetKV(txntemplate.Key, rawTmplA); err != nil {
				t.Fatal(err)
			}
			if _, err := hostA.Rules.Dismiss(ctx, "coffee|cat-1"); err != nil {
				t.Fatal(err)
			}

			// Offline: B saves View of B, template Gas, and dismisses rule suggestion B.
			if _, err := hostB.Transactions.SaveView(ctx, "vb", "View of B", transactions.View{Search: "bb", Time: transactions.Time{Kind: transactions.ThisMonth}}); err != nil {
				t.Fatal(err)
			}
			rawTmplB, err := txntemplate.Marshal(txntemplate.Store{Items: []domain.TxnTemplate{
				{ID: "tb", Name: "Gas", AccountID: "acc", CategoryID: "cat-1", AmountMinor: 4000, Currency: "USD"},
			}})
			if err != nil {
				t.Fatal(err)
			}
			if err := b.app.SetKV(txntemplate.Key, rawTmplB); err != nil {
				t.Fatal(err)
			}
			if _, err := hostB.Rules.Dismiss(ctx, "gas|cat-1"); err != nil {
				t.Fatal(err)
			}

			for _, d := range []*r2Device{a, b, a, b} {
				if err := d.keeper.Save(ctx); err != nil {
					t.Fatal(err)
				}
				if err := d.syncer.SyncNow(ctx); err != nil {
					t.Fatalf("%s SyncNow: %v", d.devID, err)
				}
				st, err := d.syncer.SyncStatus(ctx)
				if err != nil {
					t.Fatal(err)
				}
				if st.State != settings.SyncDone {
					t.Fatalf("%s want SyncDone, got %q", d.devID, st.State)
				}
			}

			for name, pair := range map[string]struct {
				d *r2Device
				h *apphost.Host
			}{"A": {a, hostA}, "B": {b, hostB}} {
				pg, err := pair.h.Transactions.Page(ctx, transactions.View{Time: transactions.Time{Kind: transactions.ThisMonth}})
				if err != nil {
					t.Fatal(err)
				}
				var viewNames []string
				for _, v := range pg.Views {
					viewNames = append(viewNames, v.Name)
				}
				slices.Sort(viewNames)
				if !slices.Equal(viewNames, []string{"View of A", "View of B"}) {
					t.Errorf("%s views = %v, want [View of A View of B]", name, viewNames)
				}

				rawTmpls, _ := pair.d.app.GetKV(txntemplate.Key)
				ts, err := txntemplate.Unmarshal(rawTmpls)
				if err != nil {
					t.Fatal(err)
				}
				var tmplNames []string
				for _, it := range ts.Items {
					tmplNames = append(tmplNames, it.Name)
				}
				slices.Sort(tmplNames)
				if !slices.Equal(tmplNames, []string{"Coffee", "Gas"}) {
					t.Errorf("%s templates = %v, want [Coffee Gas]", name, tmplNames)
				}

				rawDismissed, _ := pair.d.app.GetKV("cashflux:rulesuggest:dismissed")
				var dismissed map[string]int64
				if err := json.Unmarshal([]byte(rawDismissed), &dismissed); err != nil {
					t.Fatalf("%s dismissed json: %v", name, err)
				}
				if dismissed["coffee|cat-1"] == 0 || dismissed["gas|cat-1"] == 0 {
					t.Errorf("%s dismissed = %v, want both coffee|cat-1 and gas|cat-1", name, dismissed)
				}
			}
		})
	})

	t.Run("disjoint views survive Combine both during an account conflict", func(t *testing.T) {
		r2WithTimeout(t, 40*time.Second, func(ctx context.Context) {
			srv := newR2ServerWay(t, false)
			a := bootR2Device(t, ctx, srv, "slc-a", r2BootOpts{setPasscode: true})
			if err := a.app.PutAccount(edgeAccount("acc", "Main", 10000)); err != nil {
				t.Fatal(err)
			}
			a.signInAndStart(ctx, srv, "savedlists2", true, "")
			b := bootR2Device(t, ctx, srv, "slc-b", r2BootOpts{setPasscode: true})
			b.signInAndStart(ctx, srv, "savedlists2", false, r2ServerWorkspaceID(t, ctx, a))

			hostA, err := apphost.New(a.app, apphost.Options{Observers: []kernel.Observer{a.keeper, a.syncer}})
			if err != nil {
				t.Fatal(err)
			}
			hostB, err := apphost.New(b.app, apphost.Options{Observers: []kernel.Observer{b.keeper, b.syncer}})
			if err != nil {
				t.Fatal(err)
			}
			for _, d := range []*r2Device{a, b} {
				if err := d.syncer.SyncNow(ctx); err != nil {
					t.Fatal(err)
				}
			}

			// Both devices edit the same account (causing a real conflict) AND each adds its own saved view.
			if err := a.app.PutAccount(edgeAccount("acc", "Main A", 10000)); err != nil {
				t.Fatal(err)
			}
			if _, err := hostA.Transactions.SaveView(ctx, "va", "View of A", transactions.View{Search: "aa", Time: transactions.Time{Kind: transactions.ThisMonth}}); err != nil {
				t.Fatal(err)
			}
			if err := b.app.PutAccount(edgeAccount("acc", "Main B", 10000)); err != nil {
				t.Fatal(err)
			}
			if _, err := hostB.Transactions.SaveView(ctx, "vb", "View of B", transactions.View{Search: "bb", Time: transactions.Time{Kind: transactions.ThisMonth}}); err != nil {
				t.Fatal(err)
			}
			for _, d := range []*r2Device{a, b} {
				if err := d.keeper.Save(ctx); err != nil {
					t.Fatal(err)
				}
				_ = d.syncer.SyncNow(ctx)
			}
			c, err := b.syncer.Conflict(ctx)
			if err != nil || c.ID == "" {
				t.Fatalf("expected conflict on B, got (%+v, %v)", c, err)
			}
			if err := b.syncer.Resolve(ctx, c.ID, settings.ResolveCombine); err != nil {
				t.Fatalf("ResolveCombine: %v", err)
			}
			for _, d := range []*r2Device{a, b} {
				if err := d.syncer.SyncNow(ctx); err != nil {
					t.Fatal(err)
				}
			}

			for name, h := range map[string]*apphost.Host{"A": hostA, "B": hostB} {
				pg, err := h.Transactions.Page(ctx, transactions.View{Time: transactions.Time{Kind: transactions.ThisMonth}})
				if err != nil {
					t.Fatal(err)
				}
				var viewNames []string
				for _, v := range pg.Views {
					viewNames = append(viewNames, v.Name)
				}
				slices.Sort(viewNames)
				if !slices.Equal(viewNames, []string{"View of A", "View of B"}) {
					t.Errorf("%s views after Combine both = %v, want [View of A View of B]", name, viewNames)
				}
			}
		})
	})

	t.Run("same view and same template changed on both devices show in What differs", func(t *testing.T) {
		r2WithTimeout(t, 40*time.Second, func(ctx context.Context) {
			srv := newR2ServerWay(t, false)
			a := bootR2Device(t, ctx, srv, "sld-a", r2BootOpts{setPasscode: true})
			if err := a.app.PutAccount(edgeAccount("acc", "Main", 10000)); err != nil {
				t.Fatal(err)
			}
			a.signInAndStart(ctx, srv, "savedlists3", true, "")
			b := bootR2Device(t, ctx, srv, "sld-b", r2BootOpts{setPasscode: true})
			b.signInAndStart(ctx, srv, "savedlists3", false, r2ServerWorkspaceID(t, ctx, a))

			hostA, err := apphost.New(a.app, apphost.Options{Observers: []kernel.Observer{a.keeper, a.syncer}})
			if err != nil {
				t.Fatal(err)
			}
			hostB, err := apphost.New(b.app, apphost.Options{Observers: []kernel.Observer{b.keeper, b.syncer}})
			if err != nil {
				t.Fatal(err)
			}

			// Seed one shared view and one shared template on both devices.
			if _, err := hostA.Transactions.SaveView(ctx, "v-groc", "Groceries", transactions.View{Search: "market", Time: transactions.Time{Kind: transactions.ThisMonth}}); err != nil {
				t.Fatal(err)
			}
			seedTmpl, err := txntemplate.Marshal(txntemplate.Store{Items: []domain.TxnTemplate{
				{ID: "t-coffee", Name: "Morning coffee", AccountID: "acc", CategoryID: "cat-1", AmountMinor: 450, Currency: "USD"},
			}})
			if err != nil {
				t.Fatal(err)
			}
			if err := a.app.SetKV(txntemplate.Key, seedTmpl); err != nil {
				t.Fatal(err)
			}
			for _, d := range []*r2Device{a, b} {
				if err := d.keeper.Save(ctx); err != nil {
					t.Fatal(err)
				}
				if err := d.syncer.SyncNow(ctx); err != nil {
					t.Fatal(err)
				}
			}

			// Both devices edit the SAME view and SAME template differently.
			if _, err := hostA.Transactions.SaveView(ctx, "v-groc", "Groceries", transactions.View{Search: "bakery", Time: transactions.Time{Kind: transactions.ThisMonth}}); err != nil {
				t.Fatal(err)
			}
			tmplA, _ := txntemplate.Marshal(txntemplate.Store{Items: []domain.TxnTemplate{
				{ID: "t-coffee", Name: "Morning coffee", AccountID: "acc", CategoryID: "cat-1", AmountMinor: 500, Currency: "USD"},
			}})
			if err := a.app.SetKV(txntemplate.Key, tmplA); err != nil {
				t.Fatal(err)
			}

			if _, err := hostB.Transactions.SaveView(ctx, "v-groc", "Groceries", transactions.View{Search: "produce", Time: transactions.Time{Kind: transactions.ThisMonth}}); err != nil {
				t.Fatal(err)
			}
			tmplB, _ := txntemplate.Marshal(txntemplate.Store{Items: []domain.TxnTemplate{
				{ID: "t-coffee", Name: "Morning coffee", AccountID: "acc", CategoryID: "cat-1", AmountMinor: 600, Currency: "USD"},
			}})
			if err := b.app.SetKV(txntemplate.Key, tmplB); err != nil {
				t.Fatal(err)
			}

			for _, d := range []*r2Device{a, b} {
				if err := d.keeper.Save(ctx); err != nil {
					t.Fatal(err)
				}
				_ = d.syncer.SyncNow(ctx)
			}

			st, err := b.syncer.SyncStatus(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if st.State != settings.SyncConflict {
				t.Fatalf("want conflict when same view and template edited on both devices, got %q", st.State)
			}
			c, err := b.syncer.Conflict(ctx)
			if err != nil {
				t.Fatal(err)
			}
			var foundView, foundTmpl bool
			for _, d := range c.Differences {
				if d.Record == "view" && d.Name == "Groceries" {
					foundView = true
				}
				if d.Record == "template" && d.Name == "Morning coffee" {
					foundTmpl = true
				}
			}
			if !foundView || !foundTmpl {
				t.Fatalf("Conflict().Differences want view Groceries and template Morning coffee, got %+v", c.Differences)
			}
		})
	})
}
