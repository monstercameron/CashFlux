// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package websync_test

import (
	"context"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/datasetmerge"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
)

// TestWhateverDevicesDoToAnAccountItsBooksAddUp lets three devices do everything one can do to an account, apart from each
// other, and answers the question of the sync in every way. Afterwards all have the same, the books add up, no entry is left
// out of a balance, a balance that somebody typed is still there, the page opens, and nothing went without a word. Every
// other time the line breaks and the app is closed there. SYNC_HOME_FROM and SYNC_HOME_SEEDS choose the seeds.
func TestWhateverDevicesDoToAnAccountItsBooksAddUp(t *testing.T) {
	seeds, from := envIntOr("SYNC_HOME_SEEDS", 6), envIntOr("SYNC_HOME_FROM", 0)
	for seed := from; seed < from+seeds; seed++ {
		homeStory(t, fmt.Sprintf("accounts %d", seed), 3, func(r *homeRun) {
			rng := rand.New(rand.NewPCG(uint64(seed), 1228))
			r.choose = func() settings.Resolution {
				return pickOne(rng, []settings.Resolution{settings.ResolveCombine, settings.ResolveHere, settings.ResolveServer})
			}
			if seed%2 == 1 {
				r.breaks = rand.New(rand.NewPCG(uint64(seed), 1229))
			}
			for range 3 {
				for range 8 {
					r.useAccount(rng, rng.IntN(3))
				}
				r.day += rng.IntN(3)
				asked := r.meet(rng.Perm(3)...)
				if wrong := r.accountsWrong(); len(wrong) > 0 {
					r.t.Fatalf("asked %v %v\n%s    %s", asked, r.drops, r.story(), strings.Join(wrong, "\n    "))
				}
				r.mark()
				r.drops = nil
			}
		})
	}
}

// useAccount does one random thing to the account spare, or to one that was made from it.
func (r *homeRun) useAccount(rng *rand.Rand, dev int) {
	r.n++
	id := fmt.Sprintf("n%d", r.n)
	ds := r.devs[dev].data()
	var ours []domain.Account
	for _, a := range ds.Accounts {
		if from, _ := accounts.PartedFrom(a.ID); a.ID == "spare" || strings.HasPrefix(from, "spare") {
			ours = append(ours, a)
		}
	}
	if len(ours) == 0 {
		return
	}
	of := pickOne(rng, ours)
	amount, day := int64(1+rng.IntN(60))*7_00, r.first.AddDate(0, 0, r.day-rng.IntN(5))
	edit := func(what string, change func(*accounts.Edit)) {
		r.on(dev, "edit "+of.ID+" to "+what, func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
			f, err := h.Accounts.Form(ctx, of.ID)
			if err != nil {
				return kernel.Receipt{}, err
			}
			change(&f.Edit)
			return h.Accounts.Edit(ctx, f.Edit)
		})
	}
	plain := func(what string, do func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error)) {
		r.on(dev, id+": "+what+" "+of.ID, do)
	}
	switch rng.IntN(18) {
	case 0, 1, 2:
		code := pickOne(rng, []string{"EUR", "USD", "JPY"})
		edit(code, func(e *accounts.Edit) {
			e.Details.Currency, e.Details.Opening, e.Start = code, money.New(amount, code), nil
		})
	case 3:
		kind := pickOne(rng, []domain.AccountType{domain.TypeCreditCard, domain.TypeSavings, domain.TypeRetirement, domain.TypeLoan})
		edit(string(kind), func(e *accounts.Edit) { e.Type = kind })
	case 4, 5, 6:
		plain("buy from", homeBuy(id, of.ID, of.Currency, "c0", amount, day))
	case 7:
		received := homeAmount(amount, of.Currency)
		if of.Currency == "USD" {
			received = nil
		}
		plain("move to", homeMove(id, "chk", "USD", of.ID, amount, received, day))
	case 8, 9:
		plain(fmt.Sprintf("balance %d on %s of", amount, day.Format("01-02")), func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
			return h.Accounts.SetBalance(ctx, of.ID, accounts.BalanceUpdate{EntryID: id, Target: money.New(amount, of.Currency), Day: day})
		})
	case 10:
		plain("separate", func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
			return h.Accounts.SeparateCurrencies(ctx, of.ID)
		})
	case 11:
		plain(map[bool]string{true: "restore", false: "archive"}[of.Archived], func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
			return h.Accounts.SetArchived(ctx, of.ID, !of.Archived)
		})
	case 12:
		plain("remove", func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
			return h.Accounts.Remove(ctx, of.ID)
		})
	case 13:
		plain("starts with", func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
			if rng.IntN(2) == 0 {
				return h.Accounts.SetMemberDefault(ctx, of.ID)
			}
			return h.Accounts.SetHouseholdDefault(ctx, of.ID)
		})
	case 14:
		edit(fmt.Sprintf("begin with %d", amount), func(e *accounts.Edit) {
			e.Start = &accounts.Start{Amount: money.New(amount, of.Currency)}
		})
	case 15:
		edit(fmt.Sprintf("a limit of %d", amount), func(e *accounts.Edit) { e.Details.CreditLimit = money.New(amount, of.Currency) })
	case 16:
		plain("match", func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) { return homeFinishOf(ctx, h, of.ID) })
	default:
		for _, s := range slices.Backward(r.steps) {
			if s.dev == dev && s.undoes < 0 {
				r.undo(dev, s.at)
				return
			}
		}
	}
}

// homeFinishOf matches an account with a statement that says what is recorded, whatever is ticked.
func homeFinishOf(ctx context.Context, h *apphost.Host, account string) (kernel.Receipt, error) {
	b, err := h.Accounts.Balance(ctx, account)
	if err != nil {
		return kernel.Receipt{}, err
	}
	st := accounts.Statement{Day: h.Kernel.Today(), Balance: &b.Now}
	rec, err := h.Accounts.Reconciliation(ctx, account, &st)
	if err != nil {
		return kernel.Receipt{}, err
	}
	f := accounts.Finish{Statement: st}
	if !rec.Difference.IsZero() {
		f.Accepted = &rec.Difference
	}
	out, err := h.Accounts.FinishReconciliation(ctx, account, f)
	return out.Receipt, err
}

// accountsWrong returns what is not right with the accounts of the devices after they met.
func (r *homeRun) accountsWrong() (out []string) {
	for i, d := range r.devs {
		say := func(format string, args ...any) {
			out = append(out, fmt.Sprintf("device %c: ", 'a'+i)+fmt.Sprintf(format, args...))
		}
		books, err := kernel.Query(r.ctx, d.host.Kernel, func(q kernel.Reader) (integrity.Input, error) {
			return kernelread.Books(q, r.first.AddDate(0, 0, r.day))
		})
		d.must("books", err)
		for _, found := range integrity.Run(books) {
			if found.Severity == integrity.SevWarning {
				say("%v", found)
			}
		}
		page, err := d.host.Accounts.Page(r.ctx, accounts.View{})
		if err != nil {
			say("the page does not open: %v", err)
		}
		for _, c := range page.Concerns {
			if c.Kind == accounts.OtherCurrency {
				say("the balance of %s leaves out %d entries", c.AccountID, c.Count)
			}
		}
		ds := d.data()
		for _, a := range ds.Accounts {
			sum := a.OpeningBalance.Amount
			for _, x := range ds.Transactions {
				if x.AccountID == a.ID && !x.Date.After(r.first.AddDate(0, 0, r.day)) {
					sum += x.Amount.Amount
				}
			}
			if b, err := d.host.Accounts.Balance(r.ctx, a.ID); err != nil || b.Now.Amount != sum {
				say("%s has %v and its entries come to %d (%v)", a.ID, b.Now, sum, err)
			}
			for _, said := range a.SaidBalances {
				if held, entered := heldOn(a, ds.Transactions, said.Day); said.Entered == nil && held != said.Minor || said.Entered != nil && !entered && held != said.Minor {
					say("%s held %d on %s, and somebody said %d", a.ID, held, said.Day.Format("01-02"), said.Minor)
				}
			}
			for _, amount := range []money.Money{a.OpeningBalance, a.CreditLimit, a.MinPayment} {
				if amount.Currency != a.Currency && !amount.IsZero() {
					say("%s is in %s and has %v", a.ID, a.Currency, amount)
				}
			}
			if _, err := d.host.Accounts.Details(r.ctx, a.ID, 3); err != nil {
				say("%s does not open: %v", a.ID, err)
			}
		}
		_, there := domain.AccountByID(ds.Accounts, ds.Settings.DefaultAccountID)
		if ds.Settings.DefaultAccountID != "" && !there {
			say("the household starts with %q, which is gone", ds.Settings.DefaultAccountID)
		}
		for _, m := range ds.Members {
			if _, there := domain.AccountByID(ds.Accounts, m.Prefs.DefaultAccountID); m.Prefs.DefaultAccountID != "" && !there {
				say("%s starts with %q, which is gone", m.ID, m.Prefs.DefaultAccountID)
			}
		}
	}
	did := func(s homeStep) string { return s.what[strings.Index(s.what, ": ")+1:] }
	r.missing = nil
	here := map[string]bool{}
	for _, e := range r.devs[0].data().AuditEntries {
		here[e.ID] = true
	}
	for _, s := range r.steps {
		// what two devices did alike is there once
		if !here[s.entry] && !slices.ContainsFunc(r.steps, func(x homeStep) bool { return x.dev != s.dev && here[x.entry] && did(x) == did(s) }) {
			r.missing = append(r.missing, s.what)
		}
	}
	return append(out, r.withoutAWord()...)
}

// heldOn returns what an account held at the end of a day, and whether something was entered for that day.
func heldOn(a domain.Account, rows []domain.Transaction, day time.Time) (held int64, entered bool) {
	held = a.OpeningBalance.Amount
	for _, x := range rows {
		if x.AccountID != a.ID || x.Date.After(day) {
			continue
		}
		held += x.Amount.Amount
		entered = entered || x.Date.Equal(day) && !x.IsBalanceCheckpoint()
	}
	return held, entered
}

// TestHouseholdsOfOneBackupAreJoined puts one backup on two devices, and each is used on its own before the second one
// joins the household of the first. The two have accounts with the same ids and no word about each other.
func TestHouseholdsOfOneBackupAreJoined(t *testing.T) {
	seeds, from := envIntOr("SYNC_HOME_SEEDS", 6), envIntOr("SYNC_HOME_FROM", 0)
	for seed := from; seed < from+seeds; seed++ {
		how := []settings.Resolution{settings.ResolveCombine, settings.ResolveHere, settings.ResolveServer}[seed%3]
		t.Run(fmt.Sprintf("%s %d", how, seed), func(t *testing.T) {
			t.Parallel()
			r2WithTimeout(t, 90*time.Second, func(ctx context.Context) {
				rng, first := rand.New(rand.NewPCG(uint64(seed), 1230)), time.Date(2026, 9, 11, 0, 0, 0, 0, time.UTC)
				r := &homeRun{t: t, ctx: ctx, first: first, did: map[int]kernel.Receipt{}, skew: make([]time.Duration, 2), hour: 12 * time.Hour, srv: newR2ServerWay(t, false)}
				r.choose = func() settings.Resolution { return how }
				raw, err := store.Export(homeHouse(t, first))
				if err != nil {
					t.Fatal(err)
				}
				user := fmt.Sprintf("backup-%d", seed)
				for i := range 2 {
					d := wrapReviewDevice(t, bootR2Device(t, ctx, r.srv, fmt.Sprintf("%s-%c", user, 'a'+i), r2BootOpts{setPasscode: true, now: r.clock(i)}))
					d.must("restore", d.app.ImportJSON(raw))
					r.devs = append(r.devs, d)
				}
				for range 9 {
					r.useAccount(rng, rng.IntN(2))
				}
				r.devs[0].signInAndStart(ctx, r.srv, user, true, "")
				r.devs[1].signInAndStart(ctx, r.srv, user, false, r2ServerWorkspaceID(t, ctx, r.devs[0].r2Device))
				asked := r.meet()
				if wrong := r.accountsWrong(); len(wrong) > 0 {
					t.Fatalf("asked %v %v\n%s    %s", asked, r.drops, r.story(), strings.Join(wrong, "\n    "))
				}
			})
		})
	}
}

// TestUsedHouseholdsAreJoinedOnTheServer joins two households of one backup that were used apart, the way the server does
// it for an admin: without a question, and with every record of both. The books of what comes out add up, also when somebody goes
// on using it.
func TestUsedHouseholdsAreJoinedOnTheServer(t *testing.T) {
	seeds, from := envIntOr("SYNC_HOME_SEEDS", 6), envIntOr("SYNC_HOME_FROM", 0)
	for seed := from; seed < from+seeds; seed++ {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			t.Parallel()
			r2WithTimeout(t, 90*time.Second, func(ctx context.Context) {
				rng, first := rand.New(rand.NewPCG(uint64(seed), 1231)), time.Date(2026, 9, 11, 0, 0, 0, 0, time.UTC)
				r := &homeRun{t: t, ctx: ctx, first: first, did: map[int]kernel.Receipt{}, skew: make([]time.Duration, 3), hour: 12 * time.Hour, srv: newR2ServerWay(t, false)}
				raw, err := store.Export(homeHouse(t, first))
				if err != nil {
					t.Fatal(err)
				}
				for i := range 3 {
					d := wrapReviewDevice(t, bootR2Device(t, ctx, r.srv, fmt.Sprintf("joined-%d-%c", seed, 'a'+i), r2BootOpts{setPasscode: true, now: r.clock(i)}))
					d.must("restore", d.app.ImportJSON(raw))
					r.devs = append(r.devs, d)
				}
				for range 14 {
					r.useAccount(rng, rng.IntN(2))
				}
				story := r.story()
				a, err := r.devs[0].app.ExportJSON()
				r.devs[0].must("export", err)
				b, err := r.devs[1].app.ExportJSON()
				r.devs[1].must("export", err)
				both, _, err := datasetmerge.Merge(a, b, datasetmerge.PreferTarget)
				if err != nil {
					t.Fatalf("merge: %v\n%s", err, story)
				}
				r.devs[2].must("open", r.devs[2].app.ImportJSON(both))
				r.devs, r.steps = r.devs[2:], nil
				if wrong := r.accountsWrong(); len(wrong) > 0 {
					t.Fatalf("%s    %s", story, strings.Join(wrong, "\n    "))
				}
				// and it can be used
				r.day++
				for range 6 {
					r.useAccount(rng, 0)
				}
				if wrong := r.accountsWrong(); len(wrong) > 0 {
					t.Fatalf("later: %s    %s", story, strings.Join(wrong, "\n    "))
				}
			})
		})
	}
}
