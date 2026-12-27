// SPDX-License-Identifier: MIT

// Package txnview derives the shared, explainable transaction summary used by
// the transaction toolbar, count line, and table.
package txnview

import (
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/monstercameron/CashFlux/internal/counted"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/transferpair"
	"github.com/monstercameron/CashFlux/internal/txnclassify"
	"github.com/monstercameron/CashFlux/internal/txnfilter"
)

// CategoryTotal is a net amount in the selected base currency. Positive values
// are spending; negative values are split credits or returns.
type CategoryTotal struct {
	ID    string
	Minor int64
}

// View contains figures and pairing facts derived from one visible row set.
type View struct {
	Spent, Income, Net, Transferred int64
	FullSpent, FullIncome           int64
	Count, Unconverted, Excluded    int
	MovedRows, UnpairedRows         int
	CountedTransfers                []bool
	Categories                      []CategoryTotal
	UnconvertedByCurrency           map[string]int
}

// SplitScope constrains which split lines contribute to headline totals and
// category totals when category or member filters are active. Nil matchers
// include all split lines.
type SplitScope struct {
	CategoryMatch func(categoryID string) bool
	MemberMatch   func(txn domain.Transaction, line domain.CategorySplit) bool
	// WholeTxnMatch, when returning true for a transaction, includes all of its
	// split lines even when CategoryMatch would match only a subset (matching
	// how tag-tracking budgets count tagged transactions).
	WholeTxnMatch func(txn domain.Transaction) bool
}

// Options supplies the full ledger context for SummarizeWithOptions.
type Options struct {
	Accounts []domain.Account
	Scope    SplitScope
	Links    []domain.TxnLink
	// AllRows is the full household ledger used to net refund pairs across
	// periods. When empty, rows (and categoryRows when distinct) are used.
	AllRows []domain.Transaction
	Rates   currency.Rates
	Base    string
}

// Summarize derives totals, category amounts, and transfer pairing facts once.
// Excluded rows remain in Count and pairing facts, but do not affect analytical
// money totals or category amounts.
func Summarize(rows []domain.Transaction, rates currency.Rates, base string) (View, error) {
	return SummarizeWithCategories(rows, rows, rates, base)
}

// SummarizeWithCategories derives cashflow from rows and category spend from
// categoryRows. The latter normally clears category/flow filters while keeping
// the same date, search, member, and account scope.
func SummarizeWithCategories(rows, categoryRows []domain.Transaction, rates currency.Rates, base string) (View, error) {
	return SummarizeWithAccounts(rows, categoryRows, nil, rates, base)
}

// SummarizeWithAccounts derives cashflow and category spend while honoring each
// account's fixed booking sign convention for transfer pairing.
func SummarizeWithAccounts(rows, categoryRows []domain.Transaction, accounts []domain.Account, rates currency.Rates, base string) (View, error) {
	return SummarizeWithScope(rows, categoryRows, accounts, SplitScope{}, rates, base)
}

// SummarizeWithScope derives cashflow and category spend while scoping split
// lines to active category/member filters and preserving full transaction totals.
func SummarizeWithScope(rows, categoryRows []domain.Transaction, accounts []domain.Account, scope SplitScope, rates currency.Rates, base string) (View, error) {
	return SummarizeWithOptions(rows, categoryRows, Options{
		Accounts: accounts,
		Scope:    scope,
		Rates:    rates,
		Base:     base,
	})
}

// SummarizeWithOptions derives cashflow and category spend using the shared
// counted rules: linked refund netting, allocated converted split parts that
// sum to the whole, and split-line scoping.
func SummarizeWithOptions(rows, categoryRows []domain.Transaction, opts Options) (View, error) {
	accounts, scope, rates, base := opts.Accounts, opts.Scope, opts.Rates, opts.Base
	view := View{Count: len(rows), CountedTransfers: make([]bool, len(rows)), UnconvertedByCurrency: make(map[string]int)}
	pairRates := rates
	if strings.TrimSpace(base) != "" {
		pairRates.Base = base
	}
	counterRows := opts.AllRows
	if len(counterRows) == 0 {
		counterRows = rows
	}
	counter := counted.NewWithLater(counterRows, opts.Links, pairRates)
	// Pair only non-excluded rows so an excluded leg never suppresses a
	// non-excluded partner or inflates UnpairedRows.
	includedRows := make([]domain.Transaction, 0, len(rows))
	includedOrigIdx := make([]int, 0, len(rows))
	for i, row := range rows {
		if row.ExcludeFromReports {
			continue
		}
		includedRows = append(includedRows, row)
		includedOrigIdx = append(includedOrigIdx, i)
	}
	transfers := txnclassify.SummarizeVisibleTransfersWithAccounts(includedRows, accounts, pairRates)
	for j, origIdx := range includedOrigIdx {
		if j < len(transfers.CountedRows) && transfers.CountedRows[j] {
			view.CountedTransfers[origIdx] = true
		}
	}
	// A transfer lacks its other side only when no transaction in the whole
	// ledger is it, whatever the active filters show (#641). When no separate
	// whole-ledger snapshot is supplied, keep SummarizeVisibleTransfersWithAccounts
	// parity (including ambiguous same-day unlinked legs).
	if len(opts.AllRows) == 0 {
		view.UnpairedRows = transfers.UnpairedRows
	} else {
		hasVisibleTransfer := false
		for _, row := range includedRows {
			if row.IsTransfer() {
				hasVisibleTransfer = true
				break
			}
		}
		if hasVisibleTransfer {
			sides := transferpair.NewSides(opts.AllRows, pairRates, accounts...)
			orphans := transferpair.Orphans(opts.AllRows, sides, accounts)
			for _, row := range includedRows {
				if !row.IsTransfer() {
					continue
				}
				if _, linked := sides.Of(row.ID); !linked && orphans[row.ID] {
					view.UnpairedRows++
				}
			}
		}
	}
	scopedSplits := scope.CategoryMatch != nil || scope.MemberMatch != nil
	for i, row := range rows {
		if row.ExcludeFromReports {
			view.Excluded++
			continue
		}
		if row.IsTransfer() {
			converted, err := pairRates.Convert(row.Amount, pairRates.Base)
			if err != nil {
				if !errors.Is(err, currency.ErrUnknownRate) {
					return View{}, fmt.Errorf("convert transaction %q: %w", row.ID, err)
				}
				view.Unconverted++
				code := strings.ToUpper(strings.TrimSpace(row.Amount.Currency))
				if code == "" {
					code = "unknown"
				}
				view.UnconvertedByCurrency[code]++
				continue
			}
			if view.CountedTransfers[i] {
				amount, absErr := money.Abs(converted.Amount)
				if absErr != nil {
					return View{}, fmt.Errorf("transfer %q magnitude: %w", row.ID, absErr)
				}
				view.Transferred, err = money.Add(view.Transferred, amount)
				if err != nil {
					return View{}, fmt.Errorf("sum transfers: %w", err)
				}
				view.MovedRows++
			}
			continue
		}
		entry, err := counter.Count(row)
		if err != nil {
			return View{}, fmt.Errorf("count transaction %q: %w", row.ID, err)
		}
		if entry.NoRate {
			if _, convErr := pairRates.Convert(row.Amount, pairRates.Base); convErr != nil && !errors.Is(convErr, currency.ErrUnknownRate) {
				return View{}, fmt.Errorf("convert transaction %q: %w", row.ID, convErr)
			}
			view.Unconverted++
			code := strings.ToUpper(strings.TrimSpace(row.Amount.Currency))
			if code == "" {
				code = "unknown"
			}
			view.UnconvertedByCurrency[code]++
			continue
		}
		if entry.Kind == counted.Nothing {
			continue
		}
		fullVal := entry.Value.Amount
		if fullVal < 0 {
			fullAmt, negErr := money.Neg(fullVal)
			if negErr != nil {
				return View{}, fmt.Errorf("expense %q magnitude: %w", row.ID, negErr)
			}
			view.FullSpent, err = money.Add(view.FullSpent, fullAmt)
			if err != nil {
				return View{}, fmt.Errorf("sum full expense %q: %w", row.ID, err)
			}
		} else if fullVal > 0 {
			view.FullIncome, err = money.Add(view.FullIncome, fullVal)
			if err != nil {
				return View{}, fmt.Errorf("sum full income %q: %w", row.ID, err)
			}
		}
		if scopedSplits && len(row.Splits) > 0 {
			wholeByTag := scope.WholeTxnMatch != nil && scope.WholeTxnMatch(row)
			part, ok, partErr := entry.Of(func(l counted.Line) bool {
				if scope.MemberMatch != nil && !scope.MemberMatch(row, l.Split) {
					return false
				}
				if wholeByTag {
					return true
				}
				if scope.CategoryMatch != nil && !scope.CategoryMatch(l.CategoryID) {
					return false
				}
				return true
			})
			if partErr != nil {
				return View{}, fmt.Errorf("scope splits for %q: %w", row.ID, partErr)
			}
			if !ok {
				continue
			}
			scopedNet := part.Value.Amount
			if scopedNet < 0 {
				amount, negErr := money.Neg(scopedNet)
				if negErr != nil {
					return View{}, fmt.Errorf("scoped expense %q magnitude: %w", row.ID, negErr)
				}
				view.Spent, err = money.Add(view.Spent, amount)
			} else if scopedNet > 0 {
				view.Income, err = money.Add(view.Income, scopedNet)
			}
			if err != nil {
				return View{}, fmt.Errorf("sum scoped transaction %q: %w", row.ID, err)
			}
			continue
		}
		if fullVal < 0 {
			amount, negErr := money.Neg(fullVal)
			if negErr != nil {
				return View{}, fmt.Errorf("expense %q magnitude: %w", row.ID, negErr)
			}
			view.Spent, err = money.Add(view.Spent, amount)
		} else if fullVal > 0 {
			view.Income, err = money.Add(view.Income, fullVal)
		}
		if err != nil {
			return View{}, fmt.Errorf("sum transaction %q: %w", row.ID, err)
		}
	}
	net, err := money.Sub(view.Income, view.Spent)
	if err != nil {
		return View{}, fmt.Errorf("calculate net: %w", err)
	}
	view.Net = net
	catCounter := counter
	if len(opts.AllRows) == 0 && len(opts.Links) > 0 {
		catCounter = counted.NewWithLater(categoryRows, opts.Links, pairRates)
	}
	view.Categories, err = categoryTotals(categoryRows, catCounter, scope.MemberMatch)
	if err != nil {
		return View{}, err
	}
	return view, nil
}

func categoryTotals(rows []domain.Transaction, counter counted.Counter, memberMatch func(domain.Transaction, domain.CategorySplit) bool) ([]CategoryTotal, error) {
	categories := make(map[string]int64)
	for _, row := range rows {
		if row.ExcludeFromReports || row.IsTransfer() || row.Amount.Amount >= 0 {
			continue
		}
		entry, err := counter.Count(row)
		if err != nil {
			return nil, fmt.Errorf("count category expense %q: %w", row.ID, err)
		}
		if entry.NoRate || entry.Kind != counted.Spent || entry.Value.Amount == 0 {
			continue
		}
		if len(row.Splits) == 0 {
			amount, err := money.Neg(entry.Value.Amount)
			if err != nil {
				return nil, fmt.Errorf("category expense %q magnitude: %w", row.ID, err)
			}
			categories, err = addCategoryAmount(categories, row.CategoryID, amount)
			if err != nil {
				return nil, fmt.Errorf("category expense %q: %w", row.ID, err)
			}
			continue
		}
		splitTotals := make(map[string]int64, len(entry.Lines))
		for _, line := range entry.Lines {
			if memberMatch != nil && !memberMatch(row, line.Split) {
				continue
			}
			splitTotals[line.CategoryID], err = money.Add(splitTotals[line.CategoryID], line.Value.Amount)
			if err != nil {
				return nil, fmt.Errorf("net category splits for %q (%q): %w", row.ID, line.CategoryID, err)
			}
		}
		for categoryID, net := range splitTotals {
			if net == 0 {
				continue
			}
			amount, err := money.Neg(net)
			if err != nil {
				return nil, fmt.Errorf("category split for %q magnitude: %w", row.ID, err)
			}
			nextCategories, err := addCategoryAmount(categories, categoryID, amount)
			if err != nil {
				return nil, fmt.Errorf("category split for %q: %w", row.ID, err)
			}
			categories = nextCategories
		}
	}
	result := make([]CategoryTotal, 0, len(categories))
	for id, amount := range categories {
		result = append(result, CategoryTotal{ID: id, Minor: amount})
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].Minor == result[j].Minor {
			return result[i].ID < result[j].ID
		}
		return result[i].Minor > result[j].Minor
	})
	return result, nil
}

// Scope returns a stable key for a filtered row set, ignoring ordering and page.
func Scope(criteria txnfilter.Criteria) string {
	criteria.Sort, criteria.Dir, criteria.Page, criteria.PageSize = "", "", 0, 0
	return fmt.Sprintf("%#v", criteria)
}

func addCategoryAmount(totals map[string]int64, id string, amount int64) (map[string]int64, error) {
	next, err := money.Add(totals[id], amount)
	if err != nil {
		return nil, fmt.Errorf("sum category %q: %w", id, err)
	}
	totals[id] = next
	return totals, nil
}

// Cache memoizes one derived view for a revision, normalized filter scope, exact
// ordered row identities, and conversion inputs. Row values are immutable within
// a revision; changed values must advance the revision.
type Cache struct {
	revision   uint64
	scope      string
	rows       string
	categories string
	conversion string
	view       View
	valid      bool
}

// Get returns the cached view for matching inputs, or derives it.
func (c *Cache) Get(revision uint64, scope string, rows []domain.Transaction, rates currency.Rates, base string) (View, error) {
	return c.GetWithCategories(revision, scope, rows, rows, rates, base)
}

// GetWithCategories returns or derives summary totals and category data for a
// single revision, filter scope, row identities, and conversion inputs.
func (c *Cache) GetWithCategories(revision uint64, scope string, rows, categoryRows []domain.Transaction, rates currency.Rates, base string) (View, error) {
	rowKey, categoryKey := rowIDsKey(rows), rowIDsKey(categoryRows)
	// fmt orders map keys and preserves float values, making this independent
	// of map identity and sensitive to in-place rate changes.
	conversionKey := fmt.Sprintf("%q|%#v", base, rates)
	if c.valid && c.revision == revision && c.scope == scope && c.rows == rowKey && c.categories == categoryKey && c.conversion == conversionKey {
		return cloneView(c.view), nil
	}
	view, err := SummarizeWithCategories(rows, categoryRows, rates, base)
	if err != nil {
		return View{}, err
	}
	c.revision, c.scope, c.view, c.valid = revision, scope, cloneView(view), true
	c.rows, c.categories, c.conversion = rowKey, categoryKey, conversionKey
	return view, nil
}

func cloneView(v View) View {
	if v.CountedTransfers != nil {
		v.CountedTransfers = append([]bool(nil), v.CountedTransfers...)
	}
	if v.Categories != nil {
		v.Categories = append([]CategoryTotal(nil), v.Categories...)
	}
	if v.UnconvertedByCurrency != nil {
		cp := make(map[string]int, len(v.UnconvertedByCurrency))
		for k, n := range v.UnconvertedByCurrency {
			cp[k] = n
		}
		v.UnconvertedByCurrency = cp
	}
	return v
}

// rowIDsKey is collision-free even when IDs contain separators. Order matters:
// CountedTransfers indexes the input slice, rather than an unordered set.
func rowIDsKey(rows []domain.Transaction) string {
	var key strings.Builder
	for _, row := range rows {
		key.WriteString(strconv.Itoa(len(row.ID)))
		key.WriteByte(':')
		key.WriteString(row.ID)
	}
	return key.String()
}

// Lookup returns a previously derived view when its revision and scope match.
func (c *Cache) Lookup(revision uint64, scope string) (View, bool) {
	if !c.valid || c.revision != revision || c.scope != scope {
		return View{}, false
	}
	return cloneView(c.view), true
}
