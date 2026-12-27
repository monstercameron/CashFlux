// SPDX-License-Identifier: MIT

// Package savedtxnview is the pure model for named transaction "views" (saved
// filter sets / watchlists, TX3). A SavedTxnView pairs a human name with a
// faithful COPY of the ledger's txnfilter.Criteria, plus an optional amount
// threshold on the view's live total. Everything here is platform-independent
// (no syscall/js) so the model, its validation, its live count/total evaluation,
// and the threshold check are all unit-tested on native Go; the wasm UI and the
// settings-KV persistence layer just hold and serialize SavedTxnView values.
package savedtxnview

import (
	"encoding/json"
	"errors"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/counted"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/txnfilter"
)

// SavedTxnView is a user-named snapshot of the ledger's filter state. Criteria is
// stored by value (a faithful copy of txnfilter.Criteria), never a reference, so a
// view is a stable definition — re-applying it reconstructs the same scope, and it
// stores the criteria, not copies of the matched transactions.
type SavedTxnView struct {
	// ID is the stable, opaque storage key for this view (a UUID-like string).
	ID string `json:"id"`
	// Name is the human-readable label shown in the Views list.
	Name string `json:"name"`
	// Criteria is the captured filter/sort scope. It is a plain value copy of the
	// live ledger's criteria so the view is independent of the current filter.
	Criteria txnfilter.Criteria `json:"criteria"`
	// View is the view as the transactions area of the kernel keeps it. It is set once a view was
	// saved there, and Criteria is empty then.
	View json.RawMessage `json:"view,omitempty"`
	// Threshold is an optional amount (absolute minor units, base currency) on the
	// view's live total. Zero means no threshold. When the view's total crosses it,
	// the UI surfaces a dismissible notice (see CrossedThreshold / DismissalKey).
	Threshold int64 `json:"threshold,omitempty"`
	// CreatedAt records when the view was first saved (for stable secondary sort).
	CreatedAt time.Time `json:"createdAt,omitempty"`
}

// Validate reports why a view can't be saved, or nil when it's valid. A view must
// have a non-empty (trimmed) name; the threshold, when set, must be positive.
func (v SavedTxnView) Validate() error {
	if strings.TrimSpace(v.Name) == "" {
		return errNameRequired
	}
	if v.Threshold < 0 {
		return errThresholdNegative
	}
	return nil
}

// validationError is a small typed error so callers (and tests) can match on the
// specific reason without string comparisons.
type validationError string

func (e validationError) Error() string { return string(e) }

const (
	// ErrNameRequired is returned when a view has a blank name.
	ErrNameRequired = validationError("saved view: name is required")
	// ErrNameTaken is returned when another view already uses the name.
	ErrNameTaken = validationError("saved view: that name is already used")
	// ErrThresholdNegative is returned for a negative threshold.
	ErrThresholdNegative = validationError("saved view: threshold cannot be negative")
	// ErrNotFound is returned when updating a view whose id is not stored.
	ErrNotFound = validationError("saved view: not found")
)

// Package-private aliases keep the exported-name check on the constants above.
var (
	errNameRequired      = ErrNameRequired
	errThresholdNegative = ErrThresholdNegative
)

// AmountFunc yields the base-currency (or any caller-chosen) minor-unit value of a
// transaction for totalling. It lets the pure summary stay currency-agnostic: the
// UI injects an FX conversion, tests inject the identity.
type AmountFunc func(domain.Transaction) int64

// ConversionFunc converts a transaction to the summary currency. The boolean is
// false when no valid conversion is available; such a transaction is counted as
// unconverted and excluded from the total.
type ConversionFunc func(domain.Transaction) (int64, bool)

// Summary evaluates the view's criteria over txns and returns how many match and
// their signed total (via amount). It reuses the live ledger's filter engine
// (txnfilter.ApplyWithLabels) so a view matches EXACTLY the rows the ledger would
// show for the same criteria. amount may be nil, in which case each transaction's
// own stored minor amount is summed (naive, single-currency).
func (v SavedTxnView) Summary(txns []domain.Transaction, amount AmountFunc) (count int, total int64) {
	converted, total, _ := v.SummaryConverted(txns, func(t domain.Transaction) (int64, bool) {
		if amount == nil {
			return t.Amount.Amount, true
		}
		return amount(t), true
	})
	return converted, total
}

// SummaryOptions supplies the live ledger context (merchant aliases, FX
// conversion, current time for rolling periods, and excluded-row handling) so
// saved views match the live ledger identically (#130, #135, #150, #556).
type SummaryOptions struct {
	Labels          txnfilter.Labels
	Convert         ConversionFunc
	Now             time.Time
	IncludeExcluded bool
	// Links and AllRows let linked refund pairs net out across periods.
	Links   []domain.TxnLink
	AllRows []domain.Transaction
	// Rates and Base enable exact allocated split conversion via counted.
	Rates currency.Rates
	Base  string
}

// SummaryResult holds the full saved-view evaluation: row count, all-rows total,
// reportable total (excluding rows marked ExcludeFromReports), excluded count,
// and unconverted count (#150).
type SummaryResult struct {
	Count           int
	Total           int64
	ReportableTotal int64
	ReportableSpent int64
	ExcludedCount   int
	Unconverted     int
}

// AlertTotal returns the total that drives spending/amount alerts: reportable
// spending by default, or all matching rows when IncludeExcluded is set (#150).
func (r SummaryResult) AlertTotal(includeExcluded bool) int64 {
	if includeExcluded {
		return r.Total
	}
	return r.ReportableTotal
}

// SummaryWithOptions evaluates the view using the same label, alias, FX,
// rolling-period, transfer-exclusion, refund-netting, and split-scoping rules
// as the live ledger (#130, #135, #150, #556).
func (v SavedTxnView) SummaryWithOptions(txns []domain.Transaction, opts SummaryOptions) SummaryResult {
	criteria := v.Criteria
	if !opts.Now.IsZero() {
		criteria = criteria.ResolvePeriod(opts.Now)
	}
	base := strings.TrimSpace(opts.Base)
	if base == "" {
		base = strings.TrimSpace(opts.Rates.Base)
	}
	if base == "" {
		base = strings.TrimSpace(opts.Labels.BaseCurrency)
	}
	if base == "" {
		base = "USD"
	}
	labels := opts.Labels
	if labels.ToBase == nil && opts.Convert != nil {
		labels.BaseCurrency = base
		labels.ToBase = func(m money.Money) (money.Money, error) {
			amt, ok := opts.Convert(domain.Transaction{Amount: m})
			if !ok {
				return money.Money{}, errors.New("currency conversion unavailable")
			}
			return money.New(amt, base), nil
		}
	}
	rows, issues := txnfilter.ApplyWithLabelsChecked(txns, criteria, labels)
	res := SummaryResult{Count: len(rows), Unconverted: len(issues)}

	useRates := opts.Rates.Base != "" || len(opts.Rates.Rates) > 0
	rates := opts.Rates
	if rates.Base == "" {
		rates.Base = base
	}
	allRows := opts.AllRows
	if len(allRows) == 0 {
		allRows = txns
	}
	var counter counted.Counter
	useCounter := len(opts.Links) > 0 || useRates
	if useCounter {
		counter = counted.NewAsOf(allRows, opts.Links, rates, opts.Now)
	}
	catFilter, hasCat := criteriaCategorySet(criteria)
	memberIDs, hasMember := criteriaMemberList(criteria)
	tagFilter, hasTag := criteriaTagSet(criteria)
	scopedSplits := hasCat || hasMember

	for _, t := range rows {
		// Transfers and balance corrections are neither spending nor income (#556).
		if t.IsTransfer() || t.IsBalanceCheckpoint() {
			continue
		}
		var amount int64
		var isSpent bool
		if useCounter && (useRates || opts.Convert == nil) {
			entry, err := counter.Count(t)
			if err != nil || entry.NoRate {
				res.Unconverted++
				continue
			}
			isSpent = entry.Kind == counted.Spent
			if scopedSplits && len(t.Splits) > 0 {
				wholeByTag := criteria.ScopeAny && hasTag && txnHasAnyTag(t, tagFilter)
				part, ok, partErr := entry.Of(func(l counted.Line) bool {
					if hasMember && !txnLineMatchesMember(t, l.Split, memberIDs) {
						return false
					}
					if wholeByTag {
						return true
					}
					if hasCat {
						_, match := catFilter[l.CategoryID]
						return match
					}
					return true
				})
				if partErr != nil || !ok {
					continue
				}
				amount = part.Value.Amount
			} else {
				amount = entry.Value.Amount
			}
		} else {
			lineTxn := t
			if scopedSplits && len(t.Splits) > 0 {
				wholeByTag := criteria.ScopeAny && hasTag && txnHasAnyTag(t, tagFilter)
				var scopedMinor int64
				matched := false
				for _, split := range t.Splits {
					if hasMember && !txnLineMatchesMember(t, split, memberIDs) {
						continue
					}
					if !wholeByTag && hasCat {
						if _, ok := catFilter[split.CategoryID]; !ok {
							continue
						}
					}
					matched = true
					scopedMinor += split.Amount.Amount
				}
				if !matched {
					continue
				}
				lineTxn.Amount = money.New(scopedMinor, t.Amount.Currency)
			}
			if useCounter && len(opts.Links) > 0 {
				if back, ok := counter.Back(t.ID); ok {
					signed := back.Amount
					if lineTxn.Amount.Amount > 0 {
						signed = -signed
						lineTxn.MoneyBack = false
					}
					lineTxn.Amount = money.New(lineTxn.Amount.Amount+signed, lineTxn.Amount.Currency)
				}
			}
			if opts.Convert != nil {
				a, ok := opts.Convert(lineTxn)
				if !ok {
					res.Unconverted++
					continue
				}
				amount = a
			} else {
				amount = lineTxn.Amount.Amount
			}
			isSpent = lineTxn.Amount.Amount < 0 || lineTxn.IsMoneyBack()
		}
		res.Total += amount
		if t.CountsInReports() {
			res.ReportableTotal += amount
			if isSpent {
				res.ReportableSpent += amount
			}
		} else {
			res.ExcludedCount++
		}
	}
	return res
}

func criteriaCategorySet(c txnfilter.Criteria) (map[string]struct{}, bool) {
	if c.Category == "" && c.Categories == "" && !c.Uncategorized {
		return nil, false
	}
	out := make(map[string]struct{})
	if c.Category != "" {
		out[c.Category] = struct{}{}
	}
	for _, part := range strings.Split(c.Categories, ",") {
		if id := strings.TrimSpace(part); id != "" {
			out[id] = struct{}{}
		}
	}
	if c.Uncategorized {
		out[""] = struct{}{}
	}
	return out, len(out) > 0
}

func criteriaMemberList(c txnfilter.Criteria) ([]string, bool) {
	if c.Member == "" && c.Members == "" {
		return nil, false
	}
	var out []string
	if c.Member != "" {
		out = append(out, c.Member)
	}
	for _, part := range strings.Split(c.Members, ",") {
		if id := strings.TrimSpace(part); id != "" {
			out = append(out, id)
		}
	}
	return out, len(out) > 0
}

func criteriaTagSet(c txnfilter.Criteria) (map[string]struct{}, bool) {
	if c.Tag == "" && c.Tags == "" {
		return nil, false
	}
	out := make(map[string]struct{})
	if tag := strings.ToLower(strings.TrimSpace(c.Tag)); tag != "" {
		out[tag] = struct{}{}
	}
	for _, part := range strings.Split(c.Tags, ",") {
		if tag := strings.ToLower(strings.TrimSpace(part)); tag != "" {
			out[tag] = struct{}{}
		}
	}
	return out, len(out) > 0
}

func txnHasAnyTag(t domain.Transaction, want map[string]struct{}) bool {
	for _, tag := range t.Tags {
		if _, ok := want[strings.ToLower(strings.TrimSpace(tag))]; ok {
			return true
		}
	}
	return false
}

func txnLineMatchesMember(t domain.Transaction, line domain.CategorySplit, memberIDs []string) bool {
	for _, id := range memberIDs {
		if id == txnfilter.UnassignedMemberID {
			if t.SplitLineIsUnassigned(line) {
				return true
			}
			continue
		}
		if t.SplitLineHasOwner(line, id) {
			return true
		}
	}
	return false
}

// SummaryConverted evaluates the view's criteria over txns and totals only
// transactions successfully converted by convert. It returns the number of
// matching transactions, the converted total, and the number excluded because
// conversion failed.
func (v SavedTxnView) SummaryConverted(txns []domain.Transaction, convert ConversionFunc) (count int, total int64, unconverted int) {
	res := v.SummaryWithOptions(txns, SummaryOptions{Convert: convert})
	return res.Count, res.Total, res.Unconverted
}

// CrossedThreshold reports whether a live total trips the view's threshold: the
// threshold is set (>0) and the total's magnitude is at least the threshold. The
// magnitude is used so a "spending over $500" view fires on a −$520 total.
func (v SavedTxnView) CrossedThreshold(total int64) bool {
	if v.Threshold <= 0 {
		return false
	}
	if total < 0 {
		total = -total
	}
	return total >= v.Threshold
}

// DismissalKey identifies one threshold-crossed notice: the view id plus its
// current threshold. Encoding the threshold means raising or lowering it produces
// a fresh, undismissed notice, while a repeated crossing at the same threshold
// stays dismissed.
func (v SavedTxnView) DismissalKey() string {
	return v.ID + "@" + strconv.FormatInt(v.Threshold, 10)
}

// List decodes every valid entry in the id→JSON KV map into a SavedTxnView and
// returns them ordered by name (case-insensitively), then by creation time, then
// id, so the list is stable. Corrupt entries are skipped so one bad record never
// hides the rest.
func List(kv map[string]string) []SavedTxnView {
	out := make([]SavedTxnView, 0, len(kv))
	for _, raw := range kv {
		var v SavedTxnView
		if err := json.Unmarshal([]byte(raw), &v); err != nil {
			continue
		}
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool {
		ni, nj := strings.ToLower(out[i].Name), strings.ToLower(out[j].Name)
		if ni != nj {
			return ni < nj
		}
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.Before(out[j].CreatedAt)
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// IsMonthlyAnchor reports whether a resolved criteria covers exactly one
// calendar month, and returns the first day of that month when it does (#556).
func IsMonthlyAnchor(resolved txnfilter.Criteria, now time.Time) (bool, time.Time) {
	_ = now
	if resolved.From == "" || resolved.To == "" {
		return false, time.Time{}
	}
	from, err := dateutil.ParseDate(resolved.From)
	if err != nil {
		return false, time.Time{}
	}
	to, err := dateutil.ParseDate(resolved.To)
	if err != nil {
		return false, time.Time{}
	}
	start := dateutil.MonthStart(from)
	if !from.Equal(start) || !to.Equal(start.AddDate(0, 1, -1)) {
		return false, time.Time{}
	}
	return true, start
}

// PriorTotals returns the view's total in each of up to six COMPLETED prior
// months before anchor, oldest first. Non-monthly views return nil (#556).
func PriorTotals(v SavedTxnView, txns []domain.Transaction, opts SummaryOptions, anchor time.Time, isOneAccount bool) []int64 {
	if anchor.IsZero() {
		return nil
	}
	const months = 6
	thisMonth := time.Date(anchor.Year(), anchor.Month(), 1, 0, 0, 0, 0, anchor.Location())
	opts.Now = time.Time{}
	if len(opts.AllRows) == 0 {
		opts.AllRows = txns
	}
	out := make([]int64, 0, months)
	for i := months; i >= 1; i-- {
		from := dateutil.AddMonths(thisMonth, -i)
		to := dateutil.AddMonths(thisMonth, -i+1)
		window := make([]domain.Transaction, 0, len(txns)/8)
		for _, t := range txns {
			if !t.Date.Before(from) && t.Date.Before(to) {
				window = append(window, t)
			}
		}
		if len(window) == 0 {
			continue
		}
		mv := v
		mv.Criteria.PeriodPreset = txnfilter.PeriodCustom
		mv.Criteria.From = from.Format("2006-01-02")
		mv.Criteria.To = to.AddDate(0, 0, -1).Format("2006-01-02")
		res := mv.SummaryWithOptions(window, opts)
		if res.Unconverted > 0 {
			continue
		}
		if isOneAccount {
			out = append(out, res.ReportableSpent)
		} else {
			out = append(out, res.ReportableTotal)
		}
	}
	return out
}

// Put serializes v into the id→JSON KV map under v.ID (allocating the map if nil)
// and returns it. The caller persists the returned map.
func Put(kv map[string]string, v SavedTxnView) map[string]string {
	if kv == nil {
		kv = make(map[string]string)
	}
	b, err := json.Marshal(v)
	if err != nil {
		return kv
	}
	kv[v.ID] = string(b)
	return kv
}

// Delete removes the entry for id (no-op if absent) and returns the map.
func Delete(kv map[string]string, id string) map[string]string {
	if kv != nil {
		delete(kv, id)
	}
	return kv
}

// NameTaken reports whether any view other than exceptID already uses name
// (compared case-insensitively, trimmed). exceptID lets a rename/update keep its
// own name.
func NameTaken(views []SavedTxnView, name, exceptID string) bool {
	want := strings.ToLower(strings.TrimSpace(name))
	for _, v := range views {
		if v.ID == exceptID {
			continue
		}
		if strings.ToLower(strings.TrimSpace(v.Name)) == want {
			return true
		}
	}
	return false
}
