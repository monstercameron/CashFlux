// SPDX-License-Identifier: MIT

// Package txnfilter holds the transaction list's filter/sort criteria and the
// pure logic that applies them. Keeping it platform-free means the filtering and
// sorting — a core behavior — are unit-tested on native Go, while the wasm screen
// and the localStorage atom just hold and persist a Criteria value.
package txnfilter

import (
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Pagination defaults for the ledger. PageSizeAll is the sentinel page size that
// shows every row on one page; DefaultPageSize is the out-of-the-box window.
const (
	DefaultPageSize = 25
	PageSizeAll     = -1
)

// PageSizes are the offered page-size choices (plus "All" = PageSizeAll).
var PageSizes = []int{25, 50, 100}

// Criteria is the transaction list's filter and sort selection. It persists to
// localStorage (hence the JSON tags); Cleared is "", "yes", or "no". Sort is one
// of SortKeys; Dir is Asc or Desc.
type Criteria struct {
	Text string `json:"text,omitempty"`
	// Account filters to transactions on this account (AccountID) OR linked to it as a
	// bill payment (BillAccountID), so an account that only receives linked payments
	// still shows them. Empty = no account filter.
	Account  string `json:"account,omitempty"`
	Category string `json:"category,omitempty"`
	// Categories is a comma-joined set of category IDs for a MULTI-category filter
	// (OR: a transaction matches if its category is any of them). It's a string (not
	// a slice) so Criteria stays comparable for ScopeChanged. When set it takes
	// precedence over Category. Drives the drill from a multi-category budget.
	Categories string `json:"categories,omitempty"`
	Member     string `json:"member,omitempty"`
	// BillAccount filters to transactions marked as bill payments toward this
	// liability account (Transaction.BillAccountID). Empty = no bill filter. Drives
	// the Debt page's "N payments" drill-through.
	BillAccount string `json:"billAccount,omitempty"`
	// Subscription filters to transactions marked as payments toward this subscription
	// name (Transaction.SubscriptionName). Empty = no subscription filter. Drives the
	// Subscriptions page's "N payments" drill-through.
	Subscription string `json:"subscription,omitempty"`
	// Source filters to transactions with this provenance (domain.TxnSource value:
	// "manual"/"imported"/"scanned"/"recurring"/"assistant"). Empty = no source filter.
	Source string `json:"source,omitempty"`
	// Tag filters to transactions carrying this exact tag (C49). Empty = no tag
	// filter. Matched case-insensitively against each of a transaction's Tags.
	Tag string `json:"tag,omitempty"`
	// Accounts / Members / Sources / Tags are the MULTI-value counterparts of the
	// single Account/Member/Source/Tag fields — a comma-joined set of values matched
	// OR-within the dimension (a transaction passes if it matches ANY selected value),
	// AND across dimensions. They're comma-joined strings (not slices) so Criteria
	// stays comparable for ScopeChanged. When a multi field is non-empty it takes
	// precedence over its single counterpart. (Categories already does this for
	// category.) Accounts also matches BillAccountID, like the single Account.
	Accounts string `json:"accounts,omitempty"`
	Members  string `json:"members,omitempty"`
	Sources  string `json:"sources,omitempty"`
	Tags     string `json:"tags,omitempty"`
	From     string `json:"from,omitempty"`
	To       string `json:"to,omitempty"`
	// PeriodPreset records the user-facing period choice so rolling presets can
	// resolve against the current date after a reload. Empty is accepted for
	// legacy filters and migrated by ResolvePeriod; "custom" keeps From/To.
	PeriodPreset string `json:"periodPreset,omitempty"`
	Sort         string `json:"sort,omitempty"`
	Dir          string `json:"dir,omitempty"`
	Cleared      string `json:"cleared,omitempty"`
	// Flow filters by money direction: "out" keeps expenses (a negative amount),
	// "in" keeps income (a positive amount). Empty = both. Drives the natural-
	// language search's "spent" / "received" clause (TX2).
	Flow string `json:"flow,omitempty"`
	// CustomKey/CustomVal filter by a transaction custom field's value (L18): a
	// row matches when its Custom[CustomKey] stringifies to CustomVal. Both empty
	// = no custom-field filter.
	CustomKey string `json:"customKey,omitempty"`
	CustomVal string `json:"customVal,omitempty"`
	// AmountMin/AmountMax filter by the transaction's ABSOLUTE amount in major
	// units (C53), e.g. "10" and "100" keep charges/income of $10–$100 regardless
	// of sign. Either bound may be empty (open-ended). Unparseable bounds are
	// ignored (treated as unset) so a half-typed number never hides everything.
	AmountMin string `json:"amountMin,omitempty"`
	AmountMax string `json:"amountMax,omitempty"`
	// Uncategorized, when true, keeps only non-transfer transactions with no
	// category — the "needs categorizing" quick-filter preset (TXC-3).
	Uncategorized bool `json:"uncategorized,omitempty"`
	// ChargesOnly, when true, keeps only countable expense transactions that
	// lookback.ChargeOf classifies as a bank/card fee or interest charge.
	ChargesOnly bool `json:"chargesOnly,omitempty"`
	// HideAdjustments visually excludes balance adjustments and reconciliation
	// checkpoints from the ledger/calendar view without modifying underlying balances.
	HideAdjustments bool `json:"hideAdjustments,omitempty"`
	// HideTransfers visually excludes account-to-account balance transfers (and
	// transactions categorized under any Transfer category such as "Transfer Inbound").
	HideTransfers bool `json:"hideTransfers,omitempty"`
	// HideExcluded visually excludes transactions marked ExcludeFromReports
	// ("left out of budgets and reports", rendered with white strikethrough amounts).
	HideExcluded bool `json:"hideExcluded,omitempty"`
	// ScopeAny switches the category and tag dimensions from AND to OR: a
	// transaction matches when it is in any selected category OR carries any
	// selected tag, instead of having to satisfy both. Every other dimension
	// (dates, member, account…) keeps its AND.
	//
	// It exists for the budget drill-through, because that is how a budget counts
	// spend: a charge lands in a "#vacation" budget either by sitting in a tracked
	// category or by carrying the tag. Filtering AND-wise would open a ledger
	// missing exactly the charges the tag contributed, under a total that included
	// them (C585). No user-facing control sets it — it is a scope the app builds.
	ScopeAny bool `json:"scopeAny,omitempty"`
	// Pagination (persisted with the rest). Page is 1-based; PageSize 0 means the
	// default, PageSizeAll (negative) means "show all".
	Page     int `json:"page,omitempty"`
	PageSize int `json:"pageSize,omitempty"`
}

// Normalize fills defaults: sort defaults to date, the direction defaults to the
// key's natural direction (DefaultDir) when unset or invalid, the page is at
// least 1, and an unset page size becomes DefaultPageSize (a negative size is
// kept as the "all" sentinel).
func (c Criteria) Normalize() Criteria {
	if !ValidSortKey(c.Sort) {
		c.Sort = "date"
	}
	if c.Dir != Asc && c.Dir != Desc {
		c.Dir = DefaultDir(c.Sort)
	}
	if c.Page < 1 {
		c.Page = 1
	}
	if c.PageSize == 0 {
		c.PageSize = DefaultPageSize
	}
	// UI handlers normalize immediately after changing From/To. If a non-custom
	// preset key was carried over with those new bounds, re-key it before it can
	// be persisted or used by a later filter action.
	if c.PeriodPreset != "" && c.PeriodPreset != PeriodCustom {
		now := time.Now()
		resolved := c.ResolvePeriod(now)
		if resolved.From != c.From || resolved.To != c.To {
			c.PeriodPreset = InferPeriodPreset(c.From, c.To, now)
		}
	}
	return c
}

// ScopeChanged reports whether the filter/sort scope of two criteria differs —
// i.e. the result set or its order changed, ignoring pagination. The UI uses this
// to reset to page 1 when filters or sort change.
func ScopeChanged(prev, next Criteria) bool {
	a, b := prev.Normalize(), next.Normalize()
	a.Page, a.PageSize = 0, 0
	b.Page, b.PageSize = 0, 0
	return a != b
}

// ResetPageIfScopeChanged returns c with Page reset to 1 when its filter/sort
// scope differs from prev, so a new result set/order starts at the first page.
func (c Criteria) ResetPageIfScopeChanged(prev Criteria) Criteria {
	if ScopeChanged(prev, c) {
		c.Page = 1
	}
	return c
}

// FilterField identifies one removable filter dimension on Criteria. The values
// match the dimensions the compact filter toolbar exposes; Sort, Dir and
// pagination are deliberately not filter fields.
type FilterField string

// The filter dimensions, in toolbar display order.
const (
	FieldText      FilterField = "text"
	FieldAccount   FilterField = "account"
	FieldCategory  FilterField = "category"
	FieldMember    FilterField = "member"
	FieldSource    FilterField = "source"
	FieldTag       FilterField = "tag"
	FieldFrom      FilterField = "from"
	FieldTo        FilterField = "to"
	FieldCleared   FilterField = "cleared"
	FieldFlow      FilterField = "flow"
	FieldAmountMin FilterField = "amountMin"
	// FieldUncategorized is the "no category yet" quick filter (TXC-3).
	FieldUncategorized FilterField = "uncategorized"
	// FieldChargesOnly restricts to bank/card fee and interest expenses.
	FieldChargesOnly FilterField = "charges"
	FieldAmountMax   FilterField = "amountMax"
	FieldCustom      FilterField = "custom"
)

// ActiveFilter describes one engaged criterion. PageFilters returns these for
// the toolbar's count badge and removable chips; AllCriteria also includes date
// bounds. Value is the raw stored value and Field is what Without clears.
type ActiveFilter struct {
	Field FilterField
	Value string
}

// PageFilters returns user-selected filters currently narrowing the page, in
// toolbar order. Period bounds belong to the period control and are excluded.
// Whitespace-only values count as inactive; sort and pagination are never included.
func (c Criteria) PageFilters() []ActiveFilter {
	var out []ActiveFilter
	add := func(f FilterField, v string) {
		if strings.TrimSpace(v) != "" {
			out = append(out, ActiveFilter{Field: f, Value: v})
		}
	}
	add(FieldText, c.Text)
	// Each categorical dimension shows one removable chip per selected value (each
	// resolves to a display name in the view); the chip ✕ removes just that value via
	// RemoveValue.
	for _, f := range categoricalFields {
		for _, v := range c.SelectedValues(f) {
			out = append(out, ActiveFilter{Field: f, Value: v})
		}
	}
	add(FieldAmountMin, c.AmountMin)
	add(FieldAmountMax, c.AmountMax)
	if c.Cleared == "yes" || c.Cleared == "no" {
		out = append(out, ActiveFilter{Field: FieldCleared, Value: c.Cleared})
	}
	if c.Flow == "in" || c.Flow == "out" {
		out = append(out, ActiveFilter{Field: FieldFlow, Value: c.Flow})
	}
	if c.Uncategorized {
		out = append(out, ActiveFilter{Field: FieldUncategorized, Value: "1"})
	}
	if c.ChargesOnly {
		out = append(out, ActiveFilter{Field: FieldChargesOnly, Value: "1"})
	}
	if c.CustomKey != "" && c.CustomVal != "" {
		out = append(out, ActiveFilter{Field: FieldCustom, Value: c.CustomVal})
	}
	return out
}

// AllCriteria returns every active criterion, including the selected date bounds.
// Date bounds are useful when explaining a parsed query, even though the page's
// period control is intentionally excluded from its filter chips and badge.
func (c Criteria) AllCriteria() []ActiveFilter {
	out := make([]ActiveFilter, 0, len(c.PageFilters())+2)
	if strings.TrimSpace(c.From) != "" {
		out = append(out, ActiveFilter{Field: FieldFrom, Value: c.From})
	}
	if strings.TrimSpace(c.To) != "" {
		out = append(out, ActiveFilter{Field: FieldTo, Value: c.To})
	}
	return append(out, c.PageFilters()...)
}

// ActiveCount is the number of engaged filters — the number shown on the
// "Filters" trigger badge.
func (c Criteria) ActiveCount() int { return len(c.PageFilters()) }

// ClearPageFilters clears user filters while preserving the selected period and
// sort preference. Pagination returns to the first page.
func (c Criteria) ClearPageFilters() Criteria {
	return Criteria{
		From: c.From, To: c.To, PeriodPreset: c.PeriodPreset,
		HideAdjustments: c.HideAdjustments, HideTransfers: c.HideTransfers, HideExcluded: c.HideExcluded,
		Sort: c.Sort, Dir: c.Dir, PageSize: c.PageSize,
		Page: 1,
	}
}

// Without returns c with the given filter field cleared, as when a chip's ✕ is
// clicked. Sort, direction and page size are preserved; the caller resets the
// page (the scope changed). An unknown field returns c unchanged.
func (c Criteria) Without(f FilterField) Criteria {
	switch f {
	case FieldText:
		c.Text = ""
	case FieldAccount:
		c.Account = ""
		c.Accounts = ""
	case FieldCategory:
		c.Category = ""
		c.Categories = ""
		c.ScopeAny = false
	case FieldMember:
		c.Member = ""
		c.Members = ""
	case FieldSource:
		c.Source = ""
		c.Sources = ""
	case FieldTag:
		c.Tag = ""
		c.Tags = ""
		c.ScopeAny = false
	case FieldFrom:
		c.From = ""
	case FieldTo:
		c.To = ""
	case FieldAmountMin:
		c.AmountMin = ""
	case FieldAmountMax:
		c.AmountMax = ""
	case FieldCleared:
		c.Cleared = ""
	case FieldFlow:
		c.Flow = ""
	case FieldUncategorized:
		c.Uncategorized = false
	case FieldChargesOnly:
		c.ChargesOnly = false
	case FieldCustom:
		c.CustomKey, c.CustomVal = "", ""
	}
	return c
}

// SingleAccount reports the account the filter is scoped to when it targets
// EXACTLY ONE account, and ok=false otherwise. It is the gate for register mode
// (TX12): the running-balance column only makes sense against a single account's
// chronological history. A single-value multi set (Accounts with one id) counts,
// as does the single Account field; any other account facet (multiple accounts,
// or none) is not a single-account scope. Other filter dimensions (date, text,
// category, …) are irrelevant here — they narrow which of that account's rows are
// visible, which register mode handles by folding over the full history.
func (c Criteria) SingleAccount() (id string, ok bool) {
	multi := splitCSV(c.Accounts)
	switch {
	case len(multi) == 1:
		return multi[0], true
	case len(multi) > 1:
		return "", false
	case c.Account != "":
		return c.Account, true
	default:
		return "", false
	}
}

// categoricalFields are the filter dimensions that support multi-value selection.
var categoricalFields = []FilterField{FieldAccount, FieldCategory, FieldMember, FieldSource, FieldTag}

// multiPtr returns pointers to the multi (comma-joined) and single fields for a
// categorical dimension, or (nil, nil) for a non-categorical field.
func (c *Criteria) multiPtr(f FilterField) (multi, single *string) {
	switch f {
	case FieldAccount:
		return &c.Accounts, &c.Account
	case FieldCategory:
		return &c.Categories, &c.Category
	case FieldMember:
		return &c.Members, &c.Member
	case FieldSource:
		return &c.Sources, &c.Source
	case FieldTag:
		return &c.Tags, &c.Tag
	}
	return nil, nil
}

// ToggleValue adds or removes value in a categorical dimension's multi set — the action
// of clicking a filter option. Any set single counterpart is folded in first (then
// cleared) so the multi set becomes the single source of truth. Non-categorical fields
// are returned unchanged.
func (c Criteria) ToggleValue(f FilterField, value string) Criteria {
	multi, single := c.multiPtr(f)
	if multi == nil {
		return c
	}
	*multi = toggleCSV(mergeSingleIntoMulti(*multi, *single), value)
	*single = ""
	c = c.dropScopeAnyOn(f)
	return c
}

// DrillToTag narrows c to exactly one tag, replacing any existing tag selection
// and leaving every other criterion (search text, period, member, …) alone.
//
// It is the row-level "Filter to #coffee" action (C651). Written here rather than
// inline in the ledger so the promise the chip makes — one tag, additive to the
// rest, and removable on its own through RemoveValue — is a tested property of
// the filter model instead of two lines in a click handler.
//
// An empty tag is a no-op: a chip with no tag is a bug upstream, and clearing the
// user's tag filter is not a reasonable guess at what they meant.
func (c Criteria) DrillToTag(tag string) Criteria {
	tag = strings.TrimSpace(tag)
	if tag == "" {
		return c
	}
	c.Tag, c.Tags = tag, ""
	// ScopeAny widens a category/tag filter to "any of these"; a drill-down to one
	// tag has nothing to widen, and leaving it set would silently change what the
	// single tag means.
	return c.dropScopeAnyOn(FieldTag)
}

// dropScopeAnyOn returns c with ScopeAny cleared when f is one of the two
// dimensions it re-wires.
//
// ScopeAny describes a scope the APP built — a budget's "in a tracked category
// OR carrying a tracked tag". The moment a user edits either of those dimensions
// by hand they are composing an ordinary filter, where every dimension ANDs, and
// leaving the OR in place would silently WIDEN the result set: picking a
// "Restaurants" category on top of a "#vacation" tag would show restaurants OR
// vacation charges, with nothing on screen distinguishing that from the "and"
// every other filter means.
func (c Criteria) dropScopeAnyOn(f FilterField) Criteria {
	if f == FieldCategory || f == FieldTag {
		c.ScopeAny = false
	}
	return c
}

// SelectedValues returns the currently-selected values for a categorical dimension (the
// multi set, plus the single value if set and not already present), for highlighting the
// chosen options and rendering per-value chips.
func (c Criteria) SelectedValues(f FilterField) []string {
	multi, single := c.multiPtr(f)
	if multi == nil {
		return nil
	}
	out := splitCSV(*multi)
	if *single != "" && !csvHas(*multi, *single) {
		out = append(out, *single)
	}
	return out
}

// RemoveValue removes one value from a categorical dimension (a per-value chip ✕),
// clearing the single counterpart if it matches. Non-categorical fields clear entirely.
func (c Criteria) RemoveValue(f FilterField, value string) Criteria {
	multi, single := c.multiPtr(f)
	if multi == nil {
		return c.Without(f)
	}
	*multi = removeFromCSV(*multi, value)
	if *single == value {
		*single = ""
	}
	return c.dropScopeAnyOn(f)
}

// Labels resolves entity IDs to display names for name-aware sorting (category,
// account). Missing entries fall back to the raw ID so sorting stays deterministic.
type Labels struct {
	Account  map[string]string
	Category map[string]string
	// Payee, when set, resolves a raw payee to its cleaned display name (the TX1/SM-1
	// merchant-cleanup alias). Text search then also matches the cleaned name, so a
	// search for the clean merchant name finds every charge even though the raw payee
	// on the transaction is unchanged. Nil = match raw fields only (the pure default).
	Payee func(raw string) string
	// BaseCurrency is the currency used by amount bounds and numeric searches.
	// An empty value defaults to USD for legacy callers.
	BaseCurrency string
	// TwoDecimals are the decimals that the household counts each currency in.
	TwoDecimals currency.Units
	// ToBase converts transaction amounts to BaseCurrency. Cross-currency amount
	// filters without this hook report a conversion error and do not match the row.
	ToBase func(money.Money) (money.Money, error)
	// OnConversionError receives rows that could not be compared in BaseCurrency.
	OnConversionError func(domain.Transaction, error)
}

// ConversionIssue describes one transaction that could not be compared in the
// configured base currency.
type ConversionIssue struct {
	Transaction domain.Transaction
	Err         error
}

func (l Labels) account(t domain.Transaction) string {
	if n := l.Account[t.AccountID]; n != "" {
		return n
	}
	return t.AccountID
}

func (l Labels) category(t domain.Transaction) string {
	if n := l.Category[t.CategoryID]; n != "" {
		return n
	}
	return t.CategoryID
}

// Apply returns the transactions matching c, sorted per c.Sort/c.Dir. Category
// and account sort by their raw IDs (no label context); use ApplyWithLabels to
// sort those by display name. The input slice is not mutated.
func Apply(txns []domain.Transaction, c Criteria) []domain.Transaction {
	return ApplyWithLabels(txns, c, Labels{})
}

// CountWithLabels returns the number of transactions matching c without
// allocating or sorting a result slice. Ideal for live count badges and
// widened-scope ("Search all dates (N)") previews.
func CountWithLabels(txns []domain.Transaction, c Criteria, labels Labels) int {
	filter := compileCriteria(c, labels)
	count := 0
	for i := range txns {
		if filter.matches(txns[i]) {
			count++
		}
	}
	return count
}

// ApplyWithLabels filters and sorts txns using human-readable labels so
// text search and sort match the names the user sees rather than opaque IDs.
func ApplyWithLabels(txns []domain.Transaction, c Criteria, labels Labels) []domain.Transaction {
	filter := compileCriteria(c, labels)
	c = filter.criteria

	initCap := len(txns)
	if initCap > 64 && (c.Text != "" || c.From != "" || c.To != "" || c.Account != "" || c.Accounts != "" || c.Category != "" || c.Categories != "") {
		initCap = 64
	}
	out := make([]domain.Transaction, 0, initCap)
	for i := range txns {
		if !filter.matches(txns[i]) {
			continue
		}
		out = append(out, txns[i])
	}

	return sortSliceWithLabels(out, c, labels)
}

// ApplyWithLabelsChecked applies the filter and returns every amount-conversion
// failure encountered while evaluating it. If labels also has OnConversionError,
// that callback is called for each issue as well.
func ApplyWithLabelsChecked(txns []domain.Transaction, c Criteria, labels Labels) ([]domain.Transaction, []ConversionIssue) {
	var issues []ConversionIssue
	callback := labels.OnConversionError
	labels.OnConversionError = func(txn domain.Transaction, err error) {
		issues = append(issues, ConversionIssue{Transaction: txn, Err: err})
		if callback != nil {
			callback(txn, err)
		}
	}
	return ApplyWithLabels(txns, c, labels), issues
}
