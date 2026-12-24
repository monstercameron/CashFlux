// SPDX-License-Identifier: MIT

package documents

import (
	"cmp"
	"fmt"
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/payeealias"
	"github.com/monstercameron/CashFlux/internal/ruleapply"
	"github.com/monstercameron/CashFlux/internal/settings"
)

// oldReadWorld reproduces readWorld prior to c4be850ee (calling kernel.ByID separately).
func oldReadWorld(r kernel.Reader, now time.Time) (*world, error) {
	w := &world{r: r, today: dateutilDay(now), files: map[string]string{}}
	household, err := kernelread.Rules(r)
	if err != nil {
		return nil, err
	}
	w.filer, w.base = ruleapply.New(household), household.Currency
	if w.units, err = kernelread.Units(r); err != nil {
		return nil, err
	}
	w.accounts = slices.Clone(household.Accounts)
	slices.SortStableFunc(w.accounts, func(a, b domain.Account) int {
		return cmp.Or(cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), cmp.Compare(a.ID, b.ID))
	})
	if w.account, err = kernel.ByID(r, kernel.Accounts); err != nil {
		return nil, err
	}
	if w.category, err = kernel.ByID(r, kernel.Categories); err != nil {
		return nil, err
	}
	if w.all, err = kernel.List(r, kernel.Transactions); err != nil {
		return nil, err
	}
	if w.byID, err = kernel.ByID(r, kernel.Transactions); err != nil {
		return nil, err
	}
	names := payeealias.NewResolver(household.Names)
	w.habits = kernelread.NewHabits(w.all, household.Categories, func(t domain.Transaction) string {
		return strings.ToLower(names.Resolve(cmp.Or(strings.TrimSpace(t.Payee), strings.TrimSpace(t.Desc))))
	})
	if w.heads, w.old, err = heads(r); err != nil {
		return nil, err
	}
	for _, h := range w.heads {
		w.files[h.ID] = h.File
	}
	for _, d := range w.old {
		w.files[d.ID] = d.Filename
	}
	w.memory, err = remember(r, w.heads, w.old)
	return w, err
}

func dateutilDay(now time.Time) time.Time {
	return time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
}

func oldPageFromWorld(r kernel.Reader, s service, view View) (Page, error) {
	w, err := oldReadWorld(r, s.k.Now())
	if err != nil {
		return Page{}, err
	}
	oldHeadOf := func(importID string) head {
		at := slices.IndexFunc(w.heads, func(h head) bool { return h.ID == importID })
		if at < 0 {
			return head{}
		}
		return w.heads[at]
	}
	oldAccountOf := func(importID string) string {
		if h := oldHeadOf(importID); h.ID != "" {
			return h.AccountID
		}
		if d, ok, err := kernel.Get(w.r, kernel.Documents, importID); err == nil && ok {
			return d.AccountID
		}
		return ""
	}
	oldMatches := func(row Row) bool {
		if view.AccountID != "" && oldAccountOf(row.ID) != view.AccountID {
			return false
		}
		if view.Kind != "" && row.Kind != view.Kind {
			return false
		}
		search := words(view.Search)
		return search == "" || strings.Contains(words(row.File), search) || strings.Contains(words(row.Account), search)
	}
	oldEnds := func() []Reach {
		rr := w.reaches()
		var out []Reach
		for i, x := range rr {
			out = append(out, Reach{AccountID: x.account.ID, Account: x.account.Name, Through: x.through, Behind: i == 0 && isBehind(rr)})
		}
		return out
	}
	oldAnswer := func(open []Row, old int) Answer {
		if len(open) > 0 {
			out := Answer{Case: Waiting, Count: len(open)}
			if len(open) == 1 {
				one := open[0]
				out.File, out.Account, out.Lines, out.Need, out.Asks = one.File, one.Account, one.Counts.Lines, one.Counts.Need, one.Asks
			}
			return out
		}
		if rr := w.reaches(); len(rr) > 0 {
			if isBehind(rr) {
				return Answer{Case: Behind, Account: rr[0].account.Name, AccountID: rr[0].account.ID, Through: rr[0].through, Others: rr[1].through, Count: len(rr)}
			}
			out := Answer{Case: Current, Through: rr[0].through, Count: len(rr)}
			if len(rr) == 1 {
				out.Account, out.AccountID = rr[0].account.Name, rr[0].account.ID
			}
			return out
		}
		receipts := 0
		for _, h := range w.heads {
			if h.live() && h.Kind != Statement {
				receipts++
			}
		}
		switch {
		case receipts > 0:
			return Answer{Case: Receipts, Count: receipts}
		case old > 0:
			return Answer{Case: Unknown, Count: old}
		}
		return Answer{Case: Empty}
	}
	out := Page{Today: w.today, CanEdit: s.k.Allows(kernel.EditRecords), Accounts: w.usable(), Limits: limits, Reaches: oldEnds()}
	var open, done []Row
	for _, h := range w.heads {
		if h.finished() {
			done = append(done, w.finishedRow(h))
			continue
		}
		in, err := openReview(r, h.ID)
		if err != nil {
			return Page{}, err
		}
		c, err := w.compare(in)
		if err != nil {
			return Page{}, err
		}
		open = append(open, c.row(in))
	}
	old := w.oldRows()
	out.Answer, out.Concerns = oldAnswer(open, len(old)), w.concerns()
	out.Answer.Last = w.last(s.k.Now())
	out.Kinds = kinds(open, done, old)
	latest := func(a, b Row) int { return cmp.Or(b.At.Compare(a.At), cmp.Compare(a.ID, b.ID)) }
	out.Open = slices.DeleteFunc(open, func(row Row) bool { return !oldMatches(row) })
	out.Done = slices.DeleteFunc(append(done, old...), func(row Row) bool { return !oldMatches(row) })
	slices.SortFunc(out.Open, latest)
	slices.SortFunc(out.Done, latest)
	if view.Done <= 0 {
		view.Done = doneShown
	}
	out.DoneCount = len(out.Done)
	out.Done = out.Done[:min(view.Done, len(out.Done))]
	return out, nil
}

// TestDocumentsPageParityMatchesOriginal compares oldReadWorld/oldPageFromWorld against the new
// readWorld/Page across random households with multiple currencies, statements, receipts, gaps,
// equal dates, archived accounts, and legacy documents.
func TestDocumentsPageParityMatchesOriginal(t *testing.T) {
	currencies := []string{"USD", "EUR", "JPY"}
	for seed := range uint64(20) {
		rng := rand.New(rand.NewPCG(485+seed, 2026))
		f := kerneltest.New(t, func(c *kernel.Config) { c.VerifyReads = false })
		f.Store.Write(t, "settings", "app", settings.Settings{BaseCurrency: "USD", FXRates: currency.Quotes(map[string]float64{"EUR": 1.1, "JPY": 0.007})})
		today := f.Today()

		var accts []domain.Account
		for i := range 3 + rng.IntN(3) {
			accts = append(accts, domain.Account{
				ID:       fmt.Sprintf("a%d", i),
				Name:     fmt.Sprintf("Account %d", i%2), // force name ties
				Class:    domain.ClassAsset,
				Type:     domain.TypeChecking,
				Currency: currencies[i%len(currencies)],
				Archived: rng.IntN(5) == 0,
			})
		}
		kerneltest.Seed(t, f, kernel.Accounts, accts...)
		kerneltest.Seed(t, f, kernel.Categories,
			domain.Category{ID: "c1", Name: "Food", Kind: domain.KindExpense},
			domain.Category{ID: "c2", Name: "Rent", Kind: domain.KindExpense},
		)

		var txns []domain.Transaction
		for i := range 15 + rng.IntN(15) {
			acct := accts[rng.IntN(len(accts))]
			txns = append(txns, domain.Transaction{
				ID:         fmt.Sprintf("t%03d", i),
				AccountID:  acct.ID,
				CategoryID: []string{"", "c1", "c2"}[rng.IntN(3)],
				Payee:      fmt.Sprintf("Shop %d", rng.IntN(4)),
				Date:       today.AddDate(0, 0, rng.IntN(60)-45),
				Amount:     money.New(int64(rng.IntN(10)-7)*1000, acct.Currency),
			})
		}
		kerneltest.Seed(t, f, kernel.Transactions, txns...)

		// Seed legacy documents (some with equal UploadedAt dates).
		var docs []domain.Document
		for i := range rng.IntN(4) {
			docs = append(docs, domain.Document{
				ID:         fmt.Sprintf("doc%d", i),
				AccountID:  accts[rng.IntN(len(accts))].ID,
				Filename:   fmt.Sprintf("old-%d.csv", i),
				UploadedAt: today.AddDate(0, 0, -rng.IntN(5)*5),
			})
		}
		if len(docs) > 0 {
			kerneltest.Seed(t, f, kernel.Documents, docs...)
		}

		// Seed modern statement/receipt imports (both finished and open).
		if _, err := f.Kernel.Do(t.Context(), kernel.Command{Name: "test.seed-heads", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
			for i := range 2 + rng.IntN(4) {
				acct := accts[rng.IntN(len(accts))]
				id := fmt.Sprintf("imp%d", i)
				kind := []Kind{Statement, Receipt, Orders}[rng.IntN(3)]
				finished := rng.IntN(2) == 0
				startOff := int64((i + 1) * 1000)
				endOff := startOff + int64(rng.IntN(3)-1)*250
				off := int64(rng.IntN(3)-1) * 500
				h := head{
					ID:        id,
					File:      fmt.Sprintf("file-%d.csv", i),
					Kind:      kind,
					AccountID: acct.ID,
					Begun:     today.AddDate(0, 0, -rng.IntN(40)),
					From:      today.AddDate(0, 0, -30-rng.IntN(20)),
					To:        today.AddDate(0, 0, -rng.IntN(30)),
				}
				if finished {
					h.Added = today.AddDate(0, 0, -rng.IntN(40))
					h.Check = &balances{Start: &startOff, End: &endOff, Off: &off}
				}
				in := &imported{head: h}
				if err := in.save(tx); err != nil {
					return err
				}
			}
			return nil
		}}); err != nil {
			t.Fatal(err)
		}

		svc := service{k: f.Kernel}
		views := []View{{}, {AccountID: accts[0].ID}, {Kind: Statement}, {Search: "file"}, {Done: 2}}
		for _, view := range views {
			got, gotErr := svc.Page(t.Context(), view)
			var want Page
			var wantErr error
			_, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (int, error) {
				want, wantErr = oldPageFromWorld(r, svc, view)
				return 0, nil
			})
			if err != nil {
				t.Fatal(err)
			}
			if (gotErr == nil) != (wantErr == nil) || (gotErr != nil && gotErr.Error() != wantErr.Error()) {
				t.Fatalf("seed %d view %+v: err got=%v want=%v", seed, view, gotErr, wantErr)
			}
			if gotErr == nil && !reflect.DeepEqual(got, want) {
				t.Fatalf("seed %d view %+v: Page mismatch\ngot:  %+v\nwant: %+v", seed, view, got, want)
			}
		}
	}
}
