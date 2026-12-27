// SPDX-License-Identifier: MIT

package budgeting

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/smoothing"
	"github.com/monstercameron/CashFlux/internal/txnclassify"
)

// CommittedItem is one recurring's contribution to a budget's committed total,
// kept for explainability (the "no black boxes" rule) — the row can name each
// commitment, e.g. "Netflix $16" or "set-aside for Insurance $50".
type CommittedItem struct {
	// RecurringID is the recurring cash flow this commitment comes from.
	RecurringID string
	// Label is the recurring's plain-English label.
	Label string
	// Amount is the still-to-come amount this period (positive magnitude).
	Amount money.Money
	// Due is the first day the bill is still to be paid. For a set-aside it can be in a later period.
	Due time.Time
	// Smoothed is true when this is what the period sets aside for a yearly or quarterly bill,
	// rather than a directly-expected recurring charge (XC4).
	Smoothed bool
}

// CommittedWithRates is the FX-aware committed calculation. Recurring amounts
// and smoothing accruals are converted into the budget's remaining currency;
// missing rates and arithmetic overflow are returned as errors.
func CommittedWithRates(budget domain.Budget, recurrings []domain.Recurring, posted []domain.Transaction, remaining money.Money, start, end time.Time, rates currency.Rates) (CommittedResult, error) {
	return CommittedWithAccounts(budget, recurrings, posted, nil, remaining, start, end, rates)
}

// CommittedWithAccounts is CommittedWithRates with account metadata so outgoing
// transfers to non-liability accounts (such as savings transfers) cannot settle
// recurring bills unless explicitly linked.
func CommittedWithAccounts(budget domain.Budget, recurrings []domain.Recurring, posted []domain.Transaction, accounts []domain.Account, remaining money.Money, start, end time.Time, rates currency.Rates) (CommittedResult, error) {
	cur := remaining.Currency
	var committedRaw int64
	var paidByTransferRaw int64
	var items []CommittedItem
	var transferItems []CommittedItem
	claimed := make([]bool, len(posted))
	var acctByID map[string]domain.Account
	if len(accounts) > 0 {
		acctByID = make(map[string]domain.Account, len(accounts))
		for _, acct := range accounts {
			acctByID[acct.ID] = acct
		}
	}
	convert := func(amount int64, from, id string) (int64, error) {
		mag, err := money.Abs(amount)
		if err != nil {
			return 0, fmt.Errorf("recurring %q amount: %w", id, err)
		}
		converted, err := rates.Convert(money.New(mag, from), cur)
		if err != nil {
			return 0, fmt.Errorf("convert recurring %q to %s: %w", id, cur, err)
		}
		return converted.Amount, nil
	}
	for _, r := range recurrings {
		if !r.Active() || !r.Amount.IsNegative() || r.CategoryID == "" || !budget.TracksCategory(r.CategoryID) {
			continue
		}
		mag, err := money.Abs(r.Amount.Amount)
		if err != nil {
			return CommittedResult{}, fmt.Errorf("recurring %q magnitude: %w", r.ID, err)
		}
		if mag == 0 {
			continue
		}
		if r.Smooths() {
			// Also in the period the bill lands in: it is paid from what was set aside, and this
			// period puts its own part aside like every other.
			whole, err := convert(mag, r.Amount.Currency, r.ID)
			if err != nil {
				return CommittedResult{}, err
			}
			part, err := smoothing.SetAside(money.New(whole, cur), r.Cadence, start, end)
			if err != nil {
				return CommittedResult{}, fmt.Errorf("recurring %q set-aside: %w", r.ID, err)
			}
			committedRaw, err = money.Add(committedRaw, part.Amount)
			if err != nil {
				return CommittedResult{}, fmt.Errorf("sum committed recurring amounts: %w", err)
			}
			items = append(items, CommittedItem{RecurringID: r.ID, Label: r.Label, Amount: part, Due: smoothing.NextFrom(r, start), Smoothed: true})
			continue
		}
		days := smoothing.OccurrencesIn(r, start, end)
		expected := len(days)
		if expected == 0 {
			continue
		}
		postedCount, transferPaid, err := claimPostedMatchesWithRates(budget, posted, claimed, acctByID, payingDebt(r, recurrings, accounts), r, mag, expected, start, end, cur, rates)
		if err != nil {
			return CommittedResult{}, err
		}
		if transferPaid > 0 {
			paidByTransferRaw, err = money.Add(paidByTransferRaw, transferPaid)
			if err != nil {
				return CommittedResult{}, fmt.Errorf("sum transfer-paid recurring amounts: %w", err)
			}
			transferItems = append(transferItems, CommittedItem{
				RecurringID: r.ID, Label: r.Label, Amount: money.New(transferPaid, cur), Due: days[0],
			})
		}
		notPosted := expected - postedCount
		if notPosted <= 0 {
			continue
		}
		converted, err := convert(mag, r.Amount.Currency, r.ID)
		if err != nil {
			return CommittedResult{}, err
		}
		amount, err := money.Mul(converted, int64(notPosted))
		if err != nil {
			return CommittedResult{}, fmt.Errorf("scale recurring %q commitment: %w", r.ID, err)
		}
		committedRaw, err = money.Add(committedRaw, amount)
		if err != nil {
			return CommittedResult{}, fmt.Errorf("sum committed recurring amounts: %w", err)
		}
		items = append(items, CommittedItem{RecurringID: r.ID, Label: r.Label, Amount: money.New(amount, cur), Due: days[postedCount]})
	}
	afterTransfer, err := PeriodLeft(remaining, money.New(paidByTransferRaw, cur))
	if err != nil {
		return CommittedResult{}, fmt.Errorf("deduct transfer-paid recurring amounts: %w", err)
	}
	if afterTransfer.Amount <= 0 {
		return CommittedResult{
			Required:            money.New(committedRaw, cur),
			PaidByTransfer:      money.New(paidByTransferRaw, cur),
			PaidByTransferItems: transferItems,
			Committed:           money.Zero(cur),
			Free:                afterTransfer,
			Items:               items,
		}, nil
	}
	committed := committedRaw
	if committed > afterTransfer.Amount {
		committed = afterTransfer.Amount
	}
	return CommittedResult{
		Required:            money.New(committedRaw, cur),
		PaidByTransfer:      money.New(paidByTransferRaw, cur),
		PaidByTransferItems: transferItems,
		Committed:           money.New(committed, cur),
		Free:                money.New(afterTransfer.Amount-committed, cur),
		Items:               items,
	}, nil
}

// PeriodLeft returns what a period truly left: its remaining amount less any
// recurring bills of that period that were paid by transfer. A zero
// paidByTransfer with an empty currency is treated as zero in remaining's
// currency. Negative transfer-paid amounts are rejected.
func PeriodLeft(remaining, paidByTransfer money.Money) (money.Money, error) {
	if paidByTransfer.Amount < 0 {
		return money.Money{}, fmt.Errorf("period leftover: transfer-paid bills must be non-negative")
	}
	if paidByTransfer.Amount == 0 && paidByTransfer.Currency == "" {
		return remaining, nil
	}
	return remaining.Sub(paidByTransfer)
}

// StatusLeft returns what an evaluated budget status truly left: its remaining
// amount less any recurring bills of that period that were paid by transfer,
// and less what a period that is over put aside for later bills.
func StatusLeft(s Status) (money.Money, error) {
	if s.Error != nil {
		return money.Money{}, s.Error
	}
	if s.CommitmentError != nil {
		return money.Money{}, s.CommitmentError
	}
	left, err := PeriodLeft(s.Remaining, s.Committed.PaidByTransfer)
	if err != nil || s.Committed.SetAside.IsZero() {
		return left, err
	}
	return left.Sub(s.Committed.SetAside)
}

// SetAsideForLater adds up what a budget put aside from start to before end for its bills that are spread
// over months, in one currency. A period that is over does not have it left: the period in which such a bill
// is paid does not count it as spent, because it is paid from this.
func SetAsideForLater(budget domain.Budget, recurrings []domain.Recurring, start, end time.Time, code string, rates currency.Rates) (money.Money, error) {
	total := money.Zero(code)
	for _, r := range recurrings {
		if !r.Active() || !r.Amount.IsNegative() || !r.Smooths() || r.CategoryID == "" || !budget.TracksCategory(r.CategoryID) {
			continue
		}
		whole, err := r.Amount.AbsChecked()
		if err == nil {
			whole, err = rates.Convert(whole, code)
		}
		if err != nil {
			return money.Money{}, fmt.Errorf("recurring %q set-aside: %w", r.ID, err)
		}
		part, err := smoothing.SetAside(whole, r.Cadence, start, end)
		if err == nil {
			total, err = total.Add(part)
		}
		if err != nil {
			return money.Money{}, fmt.Errorf("recurring %q set-aside: %w", r.ID, err)
		}
	}
	return total, nil
}

// PaidByTransferWithAccounts sums recurring bills of budget in [start, end)
// that were settled by outgoing transfer legs, converted to targetCurrency.
// Unlike CommittedWithAccounts, it ignores unpaid bills and set-asides so
// ended periods still know what was paid by transfer while reporting nothing
// still to come.
func PaidByTransferWithAccounts(budget domain.Budget, recurrings []domain.Recurring, posted []domain.Transaction, accounts []domain.Account, start, end time.Time, targetCurrency string, rates currency.Rates) (money.Money, error) {
	paid, _, err := paidByTransferWithAccounts(budget, recurrings, posted, accounts, start, end, targetCurrency, rates)
	return paid, err
}

func paidByTransferWithAccounts(budget domain.Budget, recurrings []domain.Recurring, posted []domain.Transaction, accounts []domain.Account, start, end time.Time, targetCurrency string, rates currency.Rates) (money.Money, []CommittedItem, error) {
	var paidRaw int64
	var items []CommittedItem
	claimed := make([]bool, len(posted))
	var acctByID map[string]domain.Account
	if len(accounts) > 0 {
		acctByID = make(map[string]domain.Account, len(accounts))
		for _, acct := range accounts {
			acctByID[acct.ID] = acct
		}
	}
	for _, r := range recurrings {
		if !r.Active() || !r.Amount.IsNegative() || r.CategoryID == "" || !budget.TracksCategory(r.CategoryID) || r.Smooths() {
			continue
		}
		mag, err := money.Abs(r.Amount.Amount)
		if err != nil {
			return money.Money{}, nil, fmt.Errorf("recurring %q magnitude: %w", r.ID, err)
		}
		if mag == 0 {
			continue
		}
		days := smoothing.OccurrencesIn(r, start, end)
		if len(days) == 0 {
			continue
		}
		_, transferPaid, err := claimPostedMatchesWithRates(budget, posted, claimed, acctByID, payingDebt(r, recurrings, accounts), r, mag, len(days), start, end, targetCurrency, rates)
		if err != nil {
			return money.Money{}, nil, err
		}
		if transferPaid > 0 {
			paidRaw, err = money.Add(paidRaw, transferPaid)
			if err != nil {
				return money.Money{}, nil, fmt.Errorf("sum transfer-paid recurring amounts: %w", err)
			}
			items = append(items, CommittedItem{
				RecurringID: r.ID, Label: r.Label, Amount: money.New(transferPaid, targetCurrency), Due: days[0],
			})
		}
	}
	return money.New(paidRaw, targetCurrency), items, nil
}

// PartitionCommitted splits remaining money into the meter's committed segment,
// the meter's free figure, and the signed free-after-obligations figure once
// unpaid recurring bills (required) and transfer-paid bills (paidByTransfer)
// are deducted. Mirrors CashFlux.Budgets (committedHeld, freeMeter, freeSigned):
// committed + paidByTransfer + free == remaining and
// required + paidByTransfer + freeSigned == remaining.
func PartitionCommitted(remaining, required, paidByTransfer int64) (committed, free, freeSigned int64, err error) {
	if required < 0 || paidByTransfer < 0 {
		return 0, 0, 0, fmt.Errorf("committed obligations must be non-negative")
	}
	afterTransfer, err := money.Sub(remaining, paidByTransfer)
	if err != nil {
		return 0, 0, 0, fmt.Errorf("deduct transfer-paid bills: %w", err)
	}
	freeSigned, err = money.Sub(afterTransfer, required)
	if err != nil {
		return 0, 0, 0, fmt.Errorf("deduct required bills: %w", err)
	}
	if afterTransfer <= 0 {
		return 0, afterTransfer, freeSigned, nil
	}
	committed = required
	if committed > afterTransfer {
		committed = afterTransfer
	}
	free, err = money.Sub(afterTransfer, committed)
	if err != nil {
		return 0, 0, 0, fmt.Errorf("compute free money after committed: %w", err)
	}
	return committed, free, freeSigned, nil
}

// CommittedResult splits a budget's remaining money into what is already
// settled by outgoing bill transfers (PaidByTransfer), what is spoken for by
// recurring commitments still due this period (Committed), and what is
// genuinely free to spend (Free). Committed + PaidByTransfer + SetAside + Free always
// equals Remaining, so the meter segments and the "free" figure reconcile
// exactly.
type CommittedResult struct {
	// Required is the full outstanding unpaid amount, before clipping to
	// available funds for the meter. Remaining minus PaidByTransfer minus
	// Required can reveal a shortfall.
	Required money.Money
	// PaidByTransfer is the amount of recurring bills this period settled by
	// outgoing transfer legs (e.g., checking → auto loan). Because transfers
	// are excluded from spending totals, keeping this amount deducted prevents
	// paying a bill by transfer from freeing its budget room again.
	PaidByTransfer money.Money
	// SetAside is what a period that is over put aside for bills of later periods. It is in Remaining and
	// not in Free. A running period has it in Required and Committed, and no amount here.
	SetAside money.Money
	// Committed is remaining money (after PaidByTransfer) already claimed by
	// recurring items expected this period but not yet posted, plus what is
	// set aside for later bills.
	Committed money.Money
	// Free is Remaining minus PaidByTransfer minus Committed (never below zero
	// unless Remaining minus PaidByTransfer is itself negative).
	Free money.Money
	// Items enumerates each still-unpaid commitment for the explainer caption.
	Items []CommittedItem
	// PaidByTransferItems enumerates each recurring bill settled by outgoing
	// transfer this period so explainers can name the bills behind PaidByTransfer.
	PaidByTransferItems []CommittedItem
}

// amountTolerance is the minor-unit slack allowed when matching a posted
// transaction to an expected recurring charge (v1: exact category + amount within
// 1% of the recurring's magnitude, minimum 1 unit).
func amountTolerance(magnitude int64) int64 {
	tol := magnitude / 100
	if tol < 1 {
		tol = 1
	}
	return tol
}

// countPostedMatches counts posted expense transactions in [start, end) that plausibly
// settle recurring r: a tracked-category expense whose magnitude is within tolerance of
// the recurring's amount. Split lines are matched per-line against the tracked category.
func countPostedMatches(budget domain.Budget, posted []domain.Transaction, r domain.Recurring, mag int64, start, end time.Time) int {
	n, _ := countPostedMatchesWithRates(budget, posted, r, mag, start, end, currency.Rates{Base: r.Amount.Currency})
	return n
}

func countPostedMatchesWithRates(budget domain.Budget, posted []domain.Transaction, r domain.Recurring, mag int64, start, end time.Time, rates currency.Rates) (int, error) {
	contributions, err := postedContributions(budget, posted, r, mag, start, end, rates)
	return len(contributions), err
}

type postedMatch struct {
	index      int
	isTransfer bool
	amount     money.Money
}

// claimPostedMatchesWithRates matches at most limit unclaimed posted
// transactions to recurring schedule r, preferring description/label matches
// before falling back to same-category-and-amount matches (#138). Outgoing
// transfer legs (e.g. checking → auto loan payments) also settle matching bills
// when their amount is within tolerance, they satisfy account/destination rules,
// and they explicitly or strictly identify the bill; their converted total is
// returned in transferPaid so the budget keeps that money deducted from Free.
// A transfer to the debt that the bill pays settles it with any amount, once nothing else does.
// Each matched transaction index is marked claimed so one posting never clears
// two bills.
func claimPostedMatchesWithRates(budget domain.Budget, posted []domain.Transaction, claimed []bool, accounts map[string]domain.Account, debt debtBill, r domain.Recurring, mag int64, limit int, start, end time.Time, targetCurrency string, rates currency.Rates) (int, int64, error) {
	if limit <= 0 {
		return 0, 0, nil
	}
	tol := amountTolerance(mag)
	labelNorm := normalizeBillText(r.Label)
	var expenseLabelMatches []postedMatch
	var transferLabelMatches []postedMatch
	var expenseAmountMatches []postedMatch
	var transferAmountMatches []postedMatch
	var transferDebtMatches []postedMatch
	for i, t := range posted {
		if i < len(claimed) && claimed[i] {
			continue
		}
		if !dateutil.InRange(t.Date, start, end) {
			continue
		}
		if t.IsTransfer() {
			if r.PaysAccountID != "" && t.TransferAccountID != debt.id {
				continue // it went to something else, whatever it is called
			}
			full, err := t.Amount.AbsChecked()
			if err != nil {
				return 0, 0, err
			}
			matched, byLabel := transferMatchesRecurring(budget, r, t, accounts, labelNorm)
			if !matched || !withinBillTolerance(r, full, mag, tol, rates) {
				if debt.settledBy(budget, t, full, rates) {
					transferDebtMatches = append(transferDebtMatches, postedMatch{index: i, isTransfer: true, amount: full})
				}
				continue
			}
			m := postedMatch{index: i, isTransfer: true, amount: full}
			if byLabel {
				transferLabelMatches = append(transferLabelMatches, m)
			} else {
				transferAmountMatches = append(transferAmountMatches, m)
			}
			continue
		}
		if t.IsMoneyBack() {
			continue
		}
		_, ok, err := ContributionChecked(budget, t, nil)
		if err != nil {
			return 0, 0, err
		}
		if !ok {
			continue
		}
		candidate := domain.Budget{CategoryID: r.CategoryID, Direction: budget.Direction}
		full, ok, err := ContributionChecked(candidate, t, nil)
		if err != nil {
			return 0, 0, err
		}
		if !ok {
			continue
		}
		if !withinBillTolerance(r, full, mag, tol, rates) {
			continue
		}
		m := postedMatch{index: i}
		if matchesBillLabel(labelNorm, t) {
			expenseLabelMatches = append(expenseLabelMatches, m)
		} else {
			expenseAmountMatches = append(expenseAmountMatches, m)
		}
	}
	candidates := make([]postedMatch, 0, len(expenseLabelMatches)+len(transferLabelMatches)+len(expenseAmountMatches)+len(transferAmountMatches)+len(transferDebtMatches))
	candidates = append(candidates, expenseLabelMatches...)
	candidates = append(candidates, transferLabelMatches...)
	candidates = append(candidates, expenseAmountMatches...)
	candidates = append(candidates, transferAmountMatches...)
	candidates = append(candidates, transferDebtMatches...)
	count := 0
	var transferPaid int64
	for _, m := range candidates {
		if count >= limit {
			break
		}
		if m.isTransfer {
			converted, err := rates.Convert(m.amount, targetCurrency)
			if err != nil {
				return 0, 0, fmt.Errorf("convert transfer-paid recurring %q to %s: %w", r.ID, targetCurrency, err)
			}
			transferPaid, err = money.Add(transferPaid, converted.Amount)
			if err != nil {
				return 0, 0, fmt.Errorf("sum transfer-paid recurring %q: %w", r.ID, err)
			}
		}
		if m.index < len(claimed) {
			claimed[m.index] = true
		}
		count++
	}
	return count, transferPaid, nil
}

// debtBill is a bill as the payment of a debt.
type debtBill struct {
	// id is the debt, or empty for a bill that pays none.
	id string
	// others are the other bills that pay it. What fits one of them is not taken for this one.
	others []domain.Recurring
}

func payingDebt(r domain.Recurring, all []domain.Recurring, accounts []domain.Account) debtBill {
	debt, ok := txnclassify.DebtPaidBy(r, accounts)
	if !ok {
		return debtBill{}
	}
	out := debtBill{id: debt.ID}
	for _, other := range all {
		if other.ID == r.ID {
			continue
		}
		if to, ok := txnclassify.DebtPaidBy(other, accounts); ok && to.ID == debt.ID {
			out.others = append(out.others, other)
		}
	}
	return out
}

// settledBy reports whether a transfer is a payment to the debt of this bill, whatever its amount.
func (d debtBill) settledBy(budget domain.Budget, t domain.Transaction, full money.Money, rates currency.Rates) bool {
	if d.id == "" || t.TransferAccountID != d.id || !t.Amount.IsNegative() || !t.CountsInReports() || !ownsTransactionScope(budget, t) {
		return false
	}
	return !slices.ContainsFunc(d.others, func(other domain.Recurring) bool {
		size, err := money.Abs(other.Amount.Amount)
		return err == nil && withinBillTolerance(other, full, size, amountTolerance(size), rates)
	})
}

func withinBillTolerance(r domain.Recurring, full money.Money, mag, tol int64, rates currency.Rates) bool {
	converted, known, err := inCurrencyOf(r, full, rates)
	if err != nil || !known {
		return false
	}
	delta, err := money.Sub(converted.Amount, mag)
	if err != nil {
		return false
	}
	difference, err := money.Abs(delta)
	if err != nil {
		return false
	}
	return difference <= tol
}

func normalizeBillText(s string) string {
	return strings.Join(strings.Fields(strings.ToLower(s)), " ")
}

// containsWholePhrase reports whether haystack contains needle as a complete
// phrase on word boundaries, never matching a short transaction text against a
// longer bill label in reverse.
func containsWholePhrase(haystack, needle string) bool {
	if needle == "" || len(haystack) < len(needle) {
		return false
	}
	isWord := func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }
	startRune, _ := utf8.DecodeRuneInString(needle)
	endRune, _ := utf8.DecodeLastRuneInString(needle)
	needLeft := isWord(startRune)
	needRight := isWord(endRune)
	for off := 0; off <= len(haystack)-len(needle); {
		idx := strings.Index(haystack[off:], needle)
		if idx < 0 {
			return false
		}
		pos := off + idx
		leftOK := !needLeft || pos == 0
		if !leftOK {
			prev, _ := utf8.DecodeLastRuneInString(haystack[:pos])
			leftOK = !isWord(prev)
		}
		end := pos + len(needle)
		rightOK := !needRight || end == len(haystack)
		if !rightOK {
			next, _ := utf8.DecodeRuneInString(haystack[end:])
			rightOK = !isWord(next)
		}
		if leftOK && rightOK {
			return true
		}
		_, size := utf8.DecodeRuneInString(haystack[pos:])
		off = pos + size
	}
	return false
}

func matchesBillLabel(labelNorm string, t domain.Transaction) bool {
	if labelNorm == "" {
		return false
	}
	for _, field := range []string{t.Note, t.Desc, t.Payee} {
		if containsWholePhrase(normalizeBillText(field), labelNorm) {
			return true
		}
	}
	return false
}

func transferMatchesRecurring(budget domain.Budget, r domain.Recurring, t domain.Transaction, accounts map[string]domain.Account, labelNorm string) (matched, byLabel bool) {
	if !t.IsTransfer() || !t.Amount.IsNegative() || !t.CountsInReports() {
		return false, false
	}
	if !ownsTransactionScope(budget, t) {
		return false, false
	}
	if r.AccountID != "" && t.AccountID != r.AccountID && t.TransferAccountID != r.AccountID && t.BillAccountID != r.AccountID {
		return false, false
	}
	if t.BillAccountID != "" && t.BillAccountID != t.TransferAccountID && t.BillAccountID != r.AccountID {
		return false, false
	}
	labelMatch := matchesBillLabel(labelNorm, t)
	explicitCategory := r.CategoryID != "" && t.CategoryID == r.CategoryID
	explicitBillLink := t.BillAccountID != "" && ((r.AccountID != "" && t.BillAccountID == r.AccountID) || (t.BillAccountID == t.TransferAccountID && labelMatch))
	if dest, ok := accounts[t.TransferAccountID]; ok && !dest.IsLiability() && !explicitCategory && !explicitBillLink {
		return false, false
	}
	if labelMatch {
		return true, true
	}
	if explicitCategory || explicitBillLink {
		return true, false
	}
	return false, false
}

// inCurrencyOf converts a posted payment into the currency of a bill. known is false without an exchange
// rate: then nobody can say whether it paid the bill, so the bill still counts as open.
func inCurrencyOf(bill domain.Recurring, paid money.Money, rates currency.Rates) (converted money.Money, known bool, err error) {
	converted, err = rates.Convert(paid, bill.Amount.Currency)
	if errors.Is(err, currency.ErrUnknownRate) || errors.Is(err, currency.ErrInvalidRate) {
		return money.Money{}, false, nil
	}
	return converted, err == nil, err
}

func postedContributions(budget domain.Budget, posted []domain.Transaction, r domain.Recurring, mag int64, start, end time.Time, rates currency.Rates) ([]money.Money, error) {
	tol := amountTolerance(mag)
	var out []money.Money
	for _, t := range posted {
		if !dateutil.InRange(t.Date, start, end) {
			continue
		}
		if t.IsTransfer() || t.IsMoneyBack() {
			continue
		}
		// Membership and validity are decided by the shared contribution rule before
		// matching the full recurring charge. The offset uses only the owned portion.
		amount, ok, err := ContributionChecked(budget, t, nil)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		candidate := domain.Budget{CategoryID: r.CategoryID, Direction: budget.Direction}
		full, ok, err := ContributionChecked(candidate, t, nil)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		converted, known, err := inCurrencyOf(r, full, rates)
		if err != nil {
			return nil, fmt.Errorf("match recurring %q contribution: %w", r.ID, err)
		}
		if !known {
			continue
		}
		delta, err := money.Sub(converted.Amount, mag)
		if err != nil {
			return nil, err
		}
		difference, err := money.Abs(delta)
		if err != nil {
			return nil, err
		}
		if difference <= tol {
			out = append(out, amount)
		}
	}
	return out, nil
}
