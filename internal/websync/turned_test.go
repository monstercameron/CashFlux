// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package websync_test

import (
	"context"
	"fmt"
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
)

// homeAccount changes the account spare in its form.
func homeAccount(change func(*accounts.Edit)) homeDo {
	return func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
		f, err := h.Accounts.Form(ctx, "spare")
		if err != nil {
			return kernel.Receipt{}, err
		}
		change(&f.Edit)
		return h.Accounts.Edit(ctx, f.Edit)
	}
}

func homePoints(ds store.Dataset) (out []domain.BalanceSnapshot) {
	for _, point := range ds.BalanceSnapshots {
		if point.AccountID == "spare" {
			out = append(out, point)
		}
	}
	return out
}

// One device changes the currency or the kind of an account on which nothing is recorded, and gives it a name. Another
// one, which has not heard of it, records something on the account. On one device the form refuses this. After they met
// the account is again what it was when that was recorded, so that its balance counts everything, on every device. Its new
// name stays, and every device says which account it is.
func TestAnAccountKeepsItsCurrencyWhenAnotherDeviceRecordedSomethingOnIt(t *testing.T) {
	euros := func(e *accounts.Edit) {
		e.Name, e.Details.Currency, e.Details.Opening, e.Start = "Holidays", "EUR", money.New(400_00, "EUR"), nil
	}
	card := func(e *accounts.Edit) { e.Name, e.Type = "Holidays", domain.TypeCreditCard }
	turns := map[string]func(*accounts.Edit){"currency": euros, "kind": card}
	records := []struct {
		name string
		do   func(r *homeRun) homeDo
		now  int64
		kind bool // it does not let the kind change either
	}{
		{"a purchase", func(r *homeRun) homeDo { return homeBuy("b", "spare", "USD", "c0", 15_98, r.first) }, -15_98, true},
		{"a transfer into it", func(r *homeRun) homeDo { return homeMove("m", "chk", "USD", "spare", 20_00, nil, r.first) }, 20_00, true},
		{"a rule for spare money", func(*homeRun) homeDo {
			return func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
				return h.Accounts.AddSweepRule(ctx, accounts.SweepDraft{ID: "sw", FromAccountID: "spare", ToAccountID: "sav", Keep: money.New(100_00, "USD"), Cadence: domain.SweepWeekly})
			}
		}, 0, false},
	}
	for what, turn := range turns {
		for _, record := range records {
			if what == "kind" && !record.kind {
				continue
			}
			for _, asks := range []bool{false, true} {
				for _, order := range [][]int{{0, 1, 2}, {1, 0, 2}} {
					homeStory(t, fmt.Sprintf("%s, %s, asks %v, %c first", what, record.name, asks, 'a'+order[0]), 3, func(r *homeRun) {
						start := r.devs[0].data()
						was, _ := domain.AccountByID(start.Accounts, "spare")
						before, err := r.devs[0].host.Accounts.Balance(r.ctx, "spare")
						r.devs[0].must("balance", err)
						r.must(0, "turns", homeAccount(turn))
						recorded := r.must(1, record.name, record.do(r))
						if asks {
							r.must(0, "renames", homeCategory("Food"))
							r.must(1, "renames", homeCategory("Eating"))
						}
						if asked := r.meet(order...); asked != asks {
							t.Fatalf("somebody was asked: %v", asked)
						}
						for i, d := range r.devs {
							ds := d.data()
							now, _ := domain.AccountByID(ds.Accounts, "spare")
							if now.Name != "Holidays" || now.Currency != was.Currency || now.Type != was.Type || now.Class != was.Class || now.OpeningBalance != was.OpeningBalance {
								r.t.Errorf("device %c has %q %s %s %v", 'a'+i, now.Name, now.Type, now.Currency, now.OpeningBalance)
							}
							if got, want := homePoints(ds), homePoints(start); !slices.Equal(got, want) {
								r.t.Errorf("device %c has the history %+v, want %+v", 'a'+i, got, want)
							}
							b, err := d.host.Accounts.Balance(r.ctx, "spare")
							d.must("balance", err)
							if want := money.New(before.Now.Amount+record.now, "USD"); b.Now != want {
								r.t.Errorf("device %c has %v, want %v", 'a'+i, b.Now, want)
							}
							st, err := d.syncer.SyncStatus(r.ctx)
							d.must("status", err)
							if !slices.ContainsFunc(st.PaidTwice, func(told settings.PaidTwice) bool {
								return told.What == settings.TwiceAccount && told.Name == "Holidays" && told.Due.IsZero()
							}) {
								r.t.Errorf("device %c does not say it: %+v", 'a'+i, st.PaidTwice)
							}
						}
						// nothing is in the way of the change once what was recorded is gone
						r.undoOnActivity(1, recorded)
						r.must(1, "turns again", homeAccount(turn))
						r.meet()
					})
				}
			}
		}
	}
}

// When both devices recorded something on the account, nobody can say which of the two is right. It stays as it is, and
// nothing that was recorded is lost.
func TestAnAccountThatBothDevicesUsedStaysAsItIs(t *testing.T) {
	homeStory(t, "both used it", 2, func(r *homeRun) {
		r.must(0, "turns", homeAccount(func(e *accounts.Edit) {
			e.Details.Currency, e.Details.Opening, e.Start = "EUR", money.New(400_00, "EUR"), nil
		}))
		r.must(0, "buys in euros", homeBuy("eur", "spare", "EUR", "c0", 5_00, r.first))
		r.must(1, "buys in dollars", homeBuy("usd", "spare", "USD", "c0", 7_00, r.first))
		r.meet()
		for i, d := range r.devs {
			ds := d.data()
			now, _ := domain.AccountByID(ds.Accounts, "spare")
			rows := 0
			for _, x := range ds.Transactions {
				if x.ID == "eur" || x.ID == "usd" {
					rows++
				}
			}
			if now.Currency != "EUR" || rows != 2 {
				r.t.Errorf("device %c has %s and %d of the two purchases", 'a'+i, now.Currency, rows)
			}
		}
	})
}
