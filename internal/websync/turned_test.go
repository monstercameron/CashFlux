// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package websync_test

import (
	"context"
	"fmt"
	"maps"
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

// When both devices recorded something on the account, nobody can say which of the two is right. Each currency gets an
// account that begins as it did on that device: nothing is dropped, nothing converted, every balance counts all of its
// entries, all devices have the same, and each says which account is new.
func TestAnAccountThatBothDevicesUsedBecomesTwo(t *testing.T) {
	euros := homeAccount(func(e *accounts.Edit) {
		e.Details.Currency, e.Details.Opening, e.Start = "EUR", money.New(400_00, "EUR"), nil
	})
	for _, asks := range []bool{false, true} {
		for _, order := range [][]int{{0, 1, 2}, {1, 0, 2}, {2, 1, 0}, {1, 2, 0}} {
			homeStory(t, fmt.Sprintf("asks %v, %v", asks, order), 3, func(r *homeRun) {
				began, err := r.devs[1].host.Accounts.Balance(r.ctx, "spare")
				r.devs[1].must("balance", err)
				r.must(0, "turns", euros)
				r.must(0, "buys in euros", homeBuy("eur", "spare", "EUR", "c0", 5_00, r.first))
				bought := r.must(1, "buys in dollars", homeBuy("usd", "spare", "USD", "c0", 7_00, r.first))
				r.must(1, "moves dollars", homeMove("m", "chk", "USD", "spare", 20_00, nil, r.first))
				r.must(1, "a rule for spare money", func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
					return h.Accounts.AddSweepRule(ctx, accounts.SweepDraft{ID: "sw", FromAccountID: "spare", ToAccountID: "sav", Keep: money.New(100_00, "USD"), Cadence: domain.SweepWeekly})
				})
				r.must(2, "buys in dollars too", homeBuy("usd2", "spare", "USD", "c0", 1_00, r.first))
				if asks {
					r.must(0, "renames", homeCategory("Food"))
					r.must(1, "renames", homeCategory("Eating"))
				}
				r.meet(order...)
				r.meet()
				is := func(when string, dollars int64) {
					r.t.Helper()
					for i, d := range r.devs {
						ds := d.data()
						for _, x := range ds.Transactions {
							if a, ok := domain.AccountByID(ds.Accounts, x.AccountID); !ok || a.Currency != x.Amount.Currency {
								r.t.Errorf("%s: device %c has %s in %s on %q", when, 'a'+i, x.ID, x.Amount.Currency, x.AccountID)
							}
						}
						for id, want := range map[string]money.Money{"spare": money.New(395_00, "EUR"), "spare-in-usd": money.New(dollars, "USD")} {
							b, err := d.host.Accounts.Balance(r.ctx, id)
							if err != nil || b.Now != want {
								r.t.Errorf("%s: device %c has %v on %s, want %v (%v)", when, 'a'+i, b.Now, id, want, err)
							}
						}
						if at := slices.IndexFunc(ds.SweepRules, func(s domain.SweepRule) bool { return s.ID == "sw" }); at < 0 || ds.SweepRules[at].SourceAccountID != "spare-in-usd" {
							r.t.Errorf("%s: device %c has the rules %+v", when, 'a'+i, ds.SweepRules)
						}
					}
				}
				is("after they met", began.Now.Amount-7_00+20_00-1_00)
				for i, d := range r.devs {
					st, err := d.syncer.SyncStatus(r.ctx)
					d.must("status", err)
					if !slices.ContainsFunc(st.PaidTwice, func(told settings.PaidTwice) bool {
						return told.What == settings.TwiceParted && told.Name == "Spare (USD)" && told.Due.IsZero()
					}) {
						r.t.Errorf("device %c does not say it: %+v", 'a'+i, st.PaidTwice)
					}
				}
				r.undoOnActivity(1, bought)
				r.meet()
				is("after an Undo", began.Now.Amount+20_00-1_00)
			})
		}
	}
}

// Three devices with three currencies leave three accounts, and what was in each currency adds up as before.
func TestAnAccountWithThreeCurrenciesBecomesThree(t *testing.T) {
	for _, order := range [][]int{{0, 1, 2}, {2, 0, 1}, {1, 2, 0}} {
		homeStory(t, fmt.Sprint(order), 3, func(r *homeRun) {
			for i, code := range []string{"EUR", "JPY"} {
				r.must(i, "turns", homeAccount(func(e *accounts.Edit) {
					e.Details.Currency, e.Details.Opening, e.Start = code, money.New(400_00, code), nil
				}))
				r.must(i, "buys", homeBuy(code, "spare", code, "c0", 5_00, r.first))
			}
			r.must(2, "buys", homeBuy("usd", "spare", "USD", "c0", 5_00, r.first))
			r.meet(order...)
			r.meet()
			for i, d := range r.devs {
				ds, got := d.data(), map[string]int64{}
				for _, a := range ds.Accounts {
					if from, parted := accounts.PartedFrom(a.ID); a.ID == "spare" || parted && from == "spare" {
						b, err := d.host.Accounts.Balance(r.ctx, a.ID)
						d.must("balance", err)
						got[a.Currency] += b.Now.Amount
					}
				}
				if want := map[string]int64{"EUR": 395_00, "JPY": 395_00, "USD": 495_00}; !maps.Equal(got, want) {
					r.t.Errorf("device %c has %v, want %v", 'a'+i, got, want)
				}
			}
		})
	}
}

// One device turns an account and removes it, for nothing is recorded there. Another one, which has not heard of it,
// records something. The account stays for that, as it was on the device that recorded it and not as it was turned before
// it went: whatever is recorded counts in its balance.
func TestAnAccountThatWasTurnedAndRemovedComesBackAsItWasUsed(t *testing.T) {
	turn := func(code string) homeDo {
		return homeAccount(func(e *accounts.Edit) {
			e.Details.Currency, e.Details.Opening, e.Start = code, money.New(400_00, code), nil
		})
	}
	remove := func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
		return h.Accounts.Remove(ctx, "spare")
	}
	for _, used := range []string{"USD", "JPY"} {
		for _, how := range []settings.Resolution{settings.ResolveCombine, settings.ResolveHere, settings.ResolveServer} {
			for _, order := range [][]int{{0, 1, 2}, {1, 0, 2}, {2, 1, 0}} {
				homeStory(t, fmt.Sprintf("used in %s, %s, %v", used, how, order), 3, func(r *homeRun) {
					r.choose = func() settings.Resolution { return how }
					r.must(0, "turns", turn("EUR"))
					r.must(0, "removes", remove)
					want := int64(500_00)
					if used != "USD" {
						r.must(1, "turns", turn(used))
						want = 400_00
					}
					r.must(1, "buys", homeBuy("late", "spare", used, "c0", 7_00, r.first))
					r.meet(order...)
					r.meet()
					for i, d := range r.devs {
						ds := d.data()
						if amountOf(ds, "late") == 0 {
							if how == settings.ResolveCombine {
								r.t.Errorf("device %c has no purchase", 'a'+i)
							}
							continue // somebody chose the copy without it
						}
						if b, err := d.host.Accounts.Balance(r.ctx, "spare"); err != nil || b.Now != money.New(want-7_00, used) {
							r.t.Errorf("device %c has %v, want %v (%v)", 'a'+i, b.Now, money.New(want-7_00, used), err)
						}
					}
				})
			}
		}
	}
}
