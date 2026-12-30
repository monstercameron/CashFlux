// SPDX-License-Identifier: MIT

package categories

import (
	"fmt"
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/catname"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/lookback"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

// oldNest reproduces the original nest/circles/holds implementation prior to 4e2a3228e.
func oldNest(all []domain.Category) *books {
	b := &books{
		all:    slices.Clone(all),
		byID:   map[string]domain.Category{},
		parent: map[string]string{},
		in:     map[string][]string{},
	}
	slices.SortFunc(b.all, func(x, y domain.Category) int { return inOrder(x.Name, y.Name, x.ID, y.ID) })
	for _, c := range b.all {
		b.byID[c.ID] = c
	}
	circles := func(c domain.Category) bool {
		at := c.ParentID
		for range b.all {
			if at == c.ID {
				return true
			}
			at = b.byID[at].ParentID
		}
		return false
	}
	for _, c := range b.all {
		if above, ok := b.byID[c.ParentID]; ok && kindOf(above) == kindOf(c) && !circles(c) {
			b.parent[c.ID] = above.ID
		}
		b.in[b.parent[c.ID]] = append(b.in[b.parent[c.ID]], c.ID)
	}
	return b
}

func oldHolds(b *books, id string) bool {
	return slices.ContainsFunc(b.all, func(c domain.Category) bool { return c.ParentID == id && c.ID != id })
}

func oldColor(b *books, id string) string {
	for _, at := range append([]string{id}, b.above(id)...) {
		if color := b.byID[at].Color; color != "" {
			return color
		}
	}
	return ""
}

// oldDuring reproduces the original figures.during/file/total implementation prior to 4e2a3228e.
func oldDuring(b *books, book *lookback.Book, base string, from, to time.Time) (*figures, error) {
	f := &figures{
		books: b, base: base, own: map[string]*sum{}, sides: map[Kind]*sum{Spending: {}, Income: {}},
		without: map[Kind]*sum{Spending: {}, Income: {}}, elsewhere: map[Kind]*sum{Spending: {}, Income: {}},
		counts: map[string]int{}, below: map[string]int{},
	}
	fileOld := func(kind Kind, entry lookback.Entry) error {
		if uneven(entry) {
			f.uneven = append(f.uneven, entry)
		}
		touched := map[*sum]bool{}
		within, under := map[string]bool{}, map[string]bool{}
		for _, line := range entry.Lines {
			amount, missing, err := valueOf(entry, line)
			if err != nil {
				return err
			}
			c, there := f.byID[line.CategoryID]
			into := f.without[kind]
			switch {
			case there && kindOf(c) != kind:
				into = f.elsewhere[kind]
			case there:
				if into = f.own[c.ID]; into == nil {
					into = &sum{}
					f.own[c.ID] = into
				}
				within[c.ID] = true
				for _, id := range f.above(c.ID) {
					within[id], under[id] = true, true
				}
			}
			for _, to := range []*sum{into, f.sides[kind]} {
				if err := to.add(amount, missing); err != nil {
					return err
				}
				touched[to] = true
			}
		}
		for to := range touched {
			to.count++
		}
		for id := range within {
			f.counts[id]++
		}
		for id := range under {
			f.below[id]++
		}
		return nil
	}
	for kind, side := range map[Kind]lookback.Side{Spending: lookback.Out, Income: lookback.In} {
		for _, entry := range book.Entries(lookback.Period{From: from, To: to}, side) {
			if err := fileOld(kind, entry); err != nil {
				return nil, err
			}
		}
	}
	return f, nil
}

func oldTotal(f *figures, id string) (*sum, error) {
	out := &sum{count: f.counts[id]}
	if own := f.own[id]; own != nil {
		if err := out.add(own.amount, own.missing); err != nil {
			return nil, err
		}
	}
	for _, child := range f.in[id] {
		in, err := oldTotal(f, child)
		if err != nil {
			return nil, err
		}
		if err := out.add(in.amount, in.missing); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func oldPage(b *books, ask View) (Page, error) {
	book, base, err := b.lookback(lookback.Asked{})
	if err != nil {
		return Page{}, err
	}
	f, err := oldDuring(b, book, base, b.since(), b.today)
	if err != nil {
		return Page{}, err
	}
	last := b.lastUsed()
	found := map[string]bool{}
	words := catname.Plain(ask.Search)
	for _, c := range b.all {
		if strings.Contains(catname.Plain(c.Name), words) {
			found[c.ID] = true
		}
	}
	v := &viewed{figures: f, last: last, found: found, searching: words != "", by: ask.By, same: b.same()}
	shows := func(id string) bool {
		fn := func(x string) bool { return v.found[x] }
		return slices.ContainsFunc(v.above(id), fn) || slices.ContainsFunc(v.within(id), fn)
	}
	var buildCat func(id string) (Category, error)
	buildCat = func(id string) (Category, error) {
		c := v.byID[id]
		icon, chosen := v.icon(id)
		out := Category{ID: id, Name: c.Name, Kind: kindOf(c), Deductible: deducts(c), Color: oldColor(b, id), Icon: icon, IconChosen: chosen, Twin: len(v.same[v.placed(id)]) > 0, InNames: v.names(v.in[id])}
		var err error
		if out.Stamp, err = kernel.StampOf(v.r, kernel.Categories, id); err != nil {
			return Category{}, err
		}
		if out.Used, err = v.used(id); err != nil {
			return Category{}, err
		}
		for _, in := range v.within(id) {
			if v.last[in].After(out.LastUsed) {
				out.LastUsed = v.last[in]
			}
		}
		total, err := oldTotal(f, id)
		if err != nil {
			return Category{}, err
		}
		if err := v.read(&out, total, v.own[id]); err != nil {
			return Category{}, err
		}
		if err := v.share(&out); err != nil {
			return Category{}, err
		}
		for _, child := range v.in[id] {
			if !shows(child) {
				continue
			}
			in, err := buildCat(child)
			if err != nil {
				return Category{}, err
			}
			out.In = append(out.In, in)
		}
		out.In = v.sorted(out.In)
		return out, nil
	}
	buildSide := func(kind Kind) (Side, error) {
		out := Side{Total: v.shown(v.sides[kind])}
		for _, id := range v.in[""] {
			if kindOf(v.byID[id]) != kind || !shows(id) {
				continue
			}
			c, err := buildCat(id)
			if err != nil {
				return Side{}, err
			}
			out.Categories = append(out.Categories, c)
		}
		out.Categories = v.sorted(out.Categories)
		rest := func(s *sum) *Rest {
			if v.searching || s.count == 0 {
				return nil
			}
			return &Rest{Count: s.count, Total: v.shown(s)}
		}
		out.Without, out.Elsewhere = rest(v.without[kind]), rest(v.elsewhere[kind])
		return out, nil
	}
	out := Page{
		Since: b.since(), Today: b.today,
		Standing: b.standing(), Count: len(b.all), Matching: len(v.found), Twins: b.twins(),
	}
	if out.Spending, err = buildSide(Spending); err != nil {
		return Page{}, err
	}
	if out.Income, err = buildSide(Income); err != nil {
		return Page{}, err
	}
	if out.Uneven, err = v.unevens(); err != nil {
		return Page{}, err
	}
	out.Missing = slices.Compact(slices.Sorted(slices.Values(slices.Concat(out.Spending.Total.Missing, out.Income.Total.Missing))))
	for _, c := range b.all {
		uses, err := b.uses()
		if err != nil {
			return Page{}, err
		}
		used := b.rows[c.ID] > 0 || len(uses[c.ID]) > 0
		if !used && !oldHolds(b, c.ID) {
			out.Unused++
		}
	}
	return out, nil
}

// TestCategoriesParityMatchesOriginal compares old and new nesting (including cycles and
// cross-kind parents), single-line & split filing, multi-currency totals (including negative
// refunds that trigger money.Abs in v.read), search visibility, colors, and LastUsed.
func TestCategoriesParityMatchesOriginal(t *testing.T) {
	colors := []string{"", "#111111", "#222222", "#333333"}
	currencies := []string{"USD", "EUR", "JPY", "XYZ"} // XYZ has no FX rate
	searches := []string{"", "cat", "01", "zzz", "food"}
	sorts := []By{ByName, ByAmount}

	for seed := range uint64(25) {
		rng := rand.New(rand.NewPCG(421+seed, 2026))
		f := kerneltest.New(t, func(c *kernel.Config) { c.VerifyReads = false })
		f.Store.Write(t, "settings", "app", settings.Settings{
			BaseCurrency: "USD",
			FXRates:      currency.Quotes(map[string]float64{"EUR": 1.1, "JPY": 0.007}),
		})
		acctUSD := domain.Account{ID: "a-usd", Name: "USD", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"}
		acctEUR := domain.Account{ID: "a-eur", Name: "EUR", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "EUR"}
		acctJPY := domain.Account{ID: "a-jpy", Name: "JPY", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "JPY"}
		acctXYZ := domain.Account{ID: "a-xyz", Name: "XYZ", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "XYZ"}
		accts := []domain.Account{acctUSD, acctEUR, acctJPY, acctXYZ}
		kerneltest.Seed(t, f, kernel.Accounts, accts...)

		nCats := 10 + rng.IntN(16)
		cats := make([]domain.Category, nCats)
		names := []string{"Food", "Cat 01", "Rent", "Shop", "Travel", "Bonus"}
		for i := range cats {
			id := fmt.Sprintf("c%02d", i)
			parent := ""
			switch rng.IntN(10) {
			case 0:
				parent = id // self-cycle
			case 1:
				parent = fmt.Sprintf("c%02d", rng.IntN(nCats)) // may form 2- or 3-node cycles or chains into cycles
			case 2:
				parent = "missing" // dangling parent
			case 3, 4, 5, 6:
				if i > 0 {
					parent = fmt.Sprintf("c%02d", rng.IntN(i))
				}
			}
			kind := domain.KindExpense
			if rng.IntN(4) == 0 {
				kind = domain.KindIncome
			}
			cats[i] = domain.Category{
				ID:       id,
				Name:     fmt.Sprintf("%s %02d", names[rng.IntN(len(names))], i%4), // force ties & twins
				Kind:     kind,
				ParentID: parent,
				Color:    colors[rng.IntN(len(colors))],
			}
		}
		kerneltest.Seed(t, f, kernel.Categories, cats...)

		today := f.Today()
		hasOrphan, hasUneven := false, false
		txns := make([]domain.Transaction, 40+rng.IntN(30))
		for i := range txns {
			cur := currencies[rng.IntN(len(currencies))]
			acct := accts[rng.IntN(len(accts))]
			if cur != acct.Currency {
				acct = accts[0]
				cur = "USD"
			}
			catID := ""
			switch rng.IntN(6) {
			case 0:
				catID = ""
			case 1:
				catID = "gone"
			default:
				catID = cats[rng.IntN(nCats)].ID
			}
			// Mix expenses, income/refunds (to trigger negative category totals & CameBack), future dates, equal dates.
			amt := int64(rng.IntN(20)-12) * 1000
			if amt == 0 {
				amt = -500
			}
			dayOffset := rng.IntN(450) - 20 // includes future dates up to +20 days
			tx := domain.Transaction{
				ID:         fmt.Sprintf("t%03d", i),
				AccountID:  acct.ID,
				CategoryID: catID,
				Date:       today.AddDate(0, 0, -dayOffset),
				Amount:     money.New(amt, cur),
			}
			if rng.IntN(8) == 0 {
				tx.TransferAccountID = acctUSD.ID
				tx.TransferGroupID = fmt.Sprintf("tg%03d", i)
				hasOrphan = true
			} else if rng.IntN(4) == 0 {
				p1 := amt / 2
				p2 := amt - p1
				if rng.IntN(6) == 0 {
					p2 += 1 // uneven split
					hasUneven = true
				}
				tx.Splits = []domain.CategorySplit{
					{CategoryID: cats[rng.IntN(nCats)].ID, Amount: money.New(p1, cur)},
					{CategoryID: cats[rng.IntN(nCats)].ID, Amount: money.New(p2, cur)},
				}
			}
			txns[i] = tx
		}
		if hasOrphan {
			f.Broken("parity test includes orphan transfer records", integrity.CheckTransferOrphan)
		}
		if hasUneven {
			f.Broken("parity test includes uneven split records", integrity.CheckSplitSum)
		}
		f.Broken("parity test includes arbitrary legacy category shapes", integrity.CheckTransferExtras, integrity.CheckSplitCategory, integrity.CheckCategoryDirection)
		kerneltest.Seed(t, f, kernel.Transactions, txns...)

		api := New(f.Kernel)
		for _, search := range searches {
			for _, by := range sorts {
				view := View{Search: search, By: by}
				var got, want Page
				var gotErr, wantErr error
				got, gotErr = api.Page(t.Context(), view)
				_, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (int, error) {
					oldB := oldNest(cats)
					oldB.r, oldB.today, oldB.transactions, oldB.rows = r, today, txns, map[string]int{}
					for _, tx := range txns {
						for _, id := range named(tx) {
							oldB.rows[id]++
						}
					}
					want, wantErr = oldPage(oldB, view)
					return 0, nil
				})
				if err != nil {
					t.Fatal(err)
				}
				if (gotErr == nil) != (wantErr == nil) || (gotErr != nil && gotErr.Error() != wantErr.Error()) {
					t.Fatalf("seed %d search %q by %q: err got=%v want=%v", seed, search, by, gotErr, wantErr)
				}
				if gotErr != nil {
					continue
				}
				got.CanEdit = false
				got.CanAsk = false
				if !reflect.DeepEqual(got, want) {
					t.Fatalf("seed %d search %q by %q: Page mismatch\ngot:  %+v\nwant: %+v", seed, search, by, got, want)
				}
				// Verify direct nesting parity including holds and colors.
				newB := &books{}
				newB.nest(cats)
				oldB := oldNest(cats)
				if !reflect.DeepEqual(newB.parent, oldB.parent) {
					t.Fatalf("seed %d: parent map mismatch\ngot:  %v\nwant: %v", seed, newB.parent, oldB.parent)
				}
				if !reflect.DeepEqual(newB.in, oldB.in) {
					t.Fatalf("seed %d: in map mismatch\ngot:  %v\nwant: %v", seed, newB.in, oldB.in)
				}
				for _, c := range cats {
					if newB.holds(c.ID) != oldHolds(oldB, c.ID) {
						t.Fatalf("seed %d cat %s: holds got=%v want=%v", seed, c.ID, newB.holds(c.ID), oldHolds(oldB, c.ID))
					}
					if newB.color(c.ID) != oldColor(oldB, c.ID) {
						t.Fatalf("seed %d cat %s: color got=%q want=%q", seed, c.ID, newB.color(c.ID), oldColor(oldB, c.ID))
					}
				}
			}
		}
	}
}
