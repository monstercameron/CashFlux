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

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
)

// TestWhateverDevicesDoToAnAccountItsBooksAddUp lets three devices do everything one can do to an account, apart from each
// other, and answers the question of the sync in every way. Afterwards all have the same, the books add up, no entry is left
// out of a balance, the page opens, and nothing went without a word. SYNC_HOME_FROM and SYNC_HOME_SEEDS choose the seeds.
func TestWhateverDevicesDoToAnAccountItsBooksAddUp(t *testing.T) {
	seeds, from := envIntOr("SYNC_HOME_SEEDS", 6), envIntOr("SYNC_HOME_FROM", 0)
	for seed := from; seed < from+seeds; seed++ {
		homeStory(t, fmt.Sprintf("accounts %d", seed), 3, func(r *homeRun) {
			rng := rand.New(rand.NewPCG(uint64(seed), 1228))
			r.choose = func() settings.Resolution {
				return pickOne(rng, []settings.Resolution{settings.ResolveCombine, settings.ResolveHere, settings.ResolveServer})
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
	switch rng.IntN(16) {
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
