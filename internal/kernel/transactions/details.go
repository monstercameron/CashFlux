// SPDX-License-Identifier: MIT

package transactions

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/billmatch"
	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/customfields"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/reconcile"
	"github.com/monstercameron/CashFlux/internal/rules"
	"github.com/monstercameron/CashFlux/internal/transfer"
	"github.com/monstercameron/CashFlux/internal/txnclassify"
	"github.com/monstercameron/CashFlux/internal/txnlinks"
)

// one returns a transaction of the household.
func (b *books) one(id string) (domain.Transaction, error) {
	t, ok, err := b.txnByID(id)
	if err != nil {
		return t, err
	}
	if !ok {
		return t, fmt.Errorf("%w (transaction %q)", kernel.ErrNotFound, id)
	}
	return t, nil
}

// rowOf describes a transaction by itself, outside any view.
func (b *books) rowOf(t domain.Transaction) (Row, error) {
	entry, err := b.count(t)
	if err != nil {
		return Row{}, err
	}
	return b.row(hit{Transaction: t, entry: entry}, nil)
}

func (s service) Transaction(ctx context.Context, transactionID string) (Details, error) {
	return query(ctx, s, func(b *books) (Details, error) { return b.details(transactionID, s.canEdit()) })
}

func (b *books) details(id string, canEdit bool) (Details, error) {
	t, err := b.one(id)
	if err != nil {
		return Details{}, err
	}
	if _, err := b.twice(); err != nil {
		return Details{}, err
	}
	unpaired, err := b.unpaired(t)
	if err != nil {
		return Details{}, err
	}
	matchedOn, err := b.matchedOn(t)
	if err != nil {
		return Details{}, err
	}
	canPair, err := b.canPair(t)
	if err != nil {
		return Details{}, err
	}
	out := Details{Today: b.today, CanEdit: canEdit, Twice: b.double[id], Unpaired: unpaired, BankText: b.bankText(t),
		Note: t.Note, Tags: domain.PersonTags(t.Tags), AccountOwnerID: b.soleOwner(t.AccountID), Source: t.Source, Custom: maps.Clone(t.Custom), MatchedOn: matchedOn}
	if t.IsBalanceCheckpoint() || t.OnlyCorrects() {
		out.Source = ""
	}
	out.CanSplit = !t.IsTransfer() && !t.IsBalanceCheckpoint() && !t.OnlyCorrects()
	out.CanTransfer = canPair && b.hasOtherTransferAccount(t)
	out.CanToggleAdjustment = canToggleAdjustment(t)
	if out.Row, err = b.rowOf(t); err != nil {
		return Details{}, err
	}
	out.NextBillDay = nextBillDay(out.Row.Day, b.today)
	for _, id := range t.Owners() {
		if _, ok := b.member[id]; ok {
			out.MemberIDs = append(out.MemberIDs, id)
		}
	}
	other, ok, err := b.otherSide(id)
	if err != nil {
		return Details{}, err
	}
	if ok {
		row, err := b.rowOf(other)
		if err != nil {
			return Details{}, err
		}
		out.OtherSide = &row
	}
	out.Lines = b.lines(t)
	for _, a := range t.Attachments {
		out.Receipts = append(out.Receipts, Receipt{FileID: a.ArtifactID, Name: a.Name, MIME: a.MIME})
	}
	if out.Usual, err = b.usual(t); err != nil {
		return Details{}, err
	}
	if out.Similar, err = b.similar(t); err != nil {
		return Details{}, err
	}
	if out.Belongs, err = b.belongs(t); err != nil {
		return Details{}, err
	}
	hasBill := slices.ContainsFunc(out.Belongs, func(x Belongs) bool { return x.Kind == LinkBill })
	if !hasBill {
		if hasBill, err = b.hasMatchingBill(t); err != nil {
			return Details{}, err
		}
	}
	out.HasBill = hasBill
	if out.Source == domain.TxnSourceRecurring && !out.HasBill {
		out.Source = ""
	}
	if out.Fields, err = ownFields(b.r); err != nil {
		return Details{}, err
	}
	if err := b.origin(&out, t); err != nil {
		return Details{}, err
	}
	return out, nil
}

// nextBillDay advances a payment day by whole months (clamping to month end via
// dateutil.AddMonthsClamped) until it is strictly after today, so turning a past charge
// into a bill never starts with an already-late due date.
func nextBillDay(day, today time.Time) time.Time {
	today = dateutil.CalendarDayUTC(today)
	if day.IsZero() {
		return today.AddDate(0, 0, 1)
	}
	day = dateutil.CalendarDayUTC(day)
	next := day
	for months := 1; !next.After(today); months++ {
		next = dateutil.AddMonthsClamped(day, months)
	}
	return next
}

// origin says which import a transaction came with and which rule gives it its category.
func (b *books) origin(out *Details, t domain.Transaction) error {
	var err error
	if out.AgreedBy, err = b.agreedBy(t); err != nil {
		return err
	}
	if t.SourceDocID != "" {
		document, ok, err := kernel.Get(b.r, kernel.Documents, t.SourceDocID)
		if err != nil {
			return err
		}
		if ok {
			out.ImportID, out.ImportName = document.ID, document.Filename
			out.ImportForm, out.ReadBy = formOf(document.Filename), document.ReadBy
		}
	}
	if t.CategoryID != "" {
		filer, err := b.rulesOf()
		if err != nil {
			return err
		}
		if rule := filer.Decide(t).By(rules.SetsCategory); rule != nil && rule.SetCategoryID == t.CategoryID {
			out.RuleID = rule.ID
		}
	}
	return nil
}

func (b *books) lines(t domain.Transaction) []Line {
	var out []Line
	for i, s := range t.Splits {
		out = append(out, Line{ID: lineID(i), CategoryID: s.CategoryID, Category: b.category[s.CategoryID].Name,
			MemberID: s.MemberID, Member: b.member[s.MemberID].Name, Amount: money.New(s.Amount.Amount, t.Amount.Currency)})
	}
	return out
}

func lineID(at int) string { return strconv.Itoa(at + 1) }

// matchedOn returns the day of the statement a transaction was matched with, or zero. For a transfer
// it is enough that one side was matched.
func (b *books) matchedOn(t domain.Transaction) (time.Time, error) {
	sides := []domain.Transaction{t}
	other, ok, err := b.otherSide(t.ID)
	if err != nil {
		return time.Time{}, err
	}
	if ok {
		sides = append(sides, other)
	}
	for _, side := range sides {
		for _, match := range b.account[side.AccountID].Reconciliations { // the oldest first
			if reconcile.Covers(match, side) && !side.ClearedAt.After(match.At) {
				return dateutil.CalendarDayUTC(match.Through()), nil
			}
		}
	}
	return time.Time{}, nil
}

// ownFields returns the household's own fields for transactions.
func ownFields(r kernel.Reader) ([]customfields.Def, error) {
	var out []customfields.Def
	err := kernel.Each(r, kernel.CustomFields, func(d customfields.Def) error {
		if d.EntityType == "transaction" {
			d.Options = slices.Clone(d.Options)
			out = append(out, d)
		}
		return nil
	})
	return out, err
}

// belongs returns what a transaction is linked to.
func (b *books) belongs(t domain.Transaction) ([]Belongs, error) {
	var out []Belongs
	for _, link := range b.links {
		if !link.HasTxn(t.ID) {
			continue
		}
		one, ok, err := b.linked(t, link)
		if err != nil {
			return nil, err
		}
		if ok {
			out = append(out, one)
		}
	}
	if booked, ok, err := b.bookedBill(t); err != nil {
		return nil, err
	} else if ok && !slices.ContainsFunc(out, func(x Belongs) bool { return x.Kind == LinkBill && x.RecordID == booked.RecordID }) {
		out = append(out, booked)
	}
	if debtBills, err := b.debtBillsOf(t); err != nil {
		return nil, err
	} else {
		for _, bill := range debtBills {
			if !slices.ContainsFunc(out, func(x Belongs) bool { return x.Kind == LinkBill && x.RecordID == bill.RecordID }) {
				out = append(out, bill)
			}
		}
	}
	debtID := t.BillAccountID
	if debtID == "" {
		if err := kernel.Each(b.r, kernel.DebtPayments, func(p domain.DebtPaymentLink) error {
			if debtID == "" && slices.Contains(p.TransactionIDs, t.ID) {
				debtID = p.DebtAccountID
			}
			return nil
		}); err != nil {
			return nil, err
		}
	}
	if debt, ok := b.account[debtID]; ok {
		out = append(out, Belongs{Kind: LinkDebt, RecordID: debt.ID, Name: debt.Name, CanUnlink: true})
	}
	if holding, ok, err := kernel.Get(b.r, kernel.Holdings, t.HoldingID); err != nil {
		return nil, err
	} else if ok {
		out = append(out, Belongs{Kind: LinkHolding, RecordID: holding.ID, Name: holding.Name})
	}
	if err := kernel.Each(b.r, kernel.Goals, func(goal domain.Goal) error {
		spentFrom := slices.ContainsFunc(goal.Spent, func(sp domain.GoalSpending) bool {
			return sp.TransactionID == t.ID && !sp.Amount.IsZero()
		})
		if goal.ID == t.GoalID || slices.ContainsFunc(goal.Contributions, func(c domain.GoalContribution) bool { return c.TxnID == t.ID }) || spentFrom {
			out = append(out, Belongs{Kind: LinkGoal, RecordID: goal.ID, Name: goal.Name})
		}
		return nil
	}); err != nil {
		return nil, err
	}
	if err := kernel.Each(b.r, kernel.SharedExpenses, func(cost domain.SharedExpense) error {
		if cost.TransactionID != t.ID {
			return nil
		}
		var amount *money.Money
		if total := cost.Total(); total.Currency != "" && !total.IsZero() {
			amount = &total
		}
		out = append(out, Belongs{Kind: LinkShared, RecordID: cost.ID, Name: cost.Desc, Amount: amount})
		return nil
	}); err != nil {
		return nil, err
	}
	slices.SortStableFunc(out, func(x, y Belongs) int { return slices.Index(linkOrder, x.Kind) - slices.Index(linkOrder, y.Kind) })
	return out, nil
}

// soleOwner returns the single household member who owns an account, or empty for a shared/joint account.
func (b *books) soleOwner(accountID string) string {
	account, ok := b.account[accountID]
	if !ok || account.IsShared() {
		return ""
	}
	if _, known := b.member[account.OwnerID]; known {
		return account.OwnerID
	}
	return ""
}

var linkOrder = []LinkKind{LinkBill, LinkRefund, LinkShared, LinkDebt, LinkOrder, LinkGoal, LinkEvent, LinkHolding}

// ofBill says which bill a payment is for. One that was removed has only its name left: nothing leads there, and what it
// was for stays with the months that are over.
func ofBill(bill domain.Recurring, due time.Time, canUnlink bool) Belongs {
	if !bill.RemovedOn.IsZero() {
		return Belongs{Kind: LinkBill, Name: bill.Label, Due: due}
	}
	return Belongs{Kind: LinkBill, RecordID: bill.ID, Name: bill.Label, Due: due, CanUnlink: canUnlink}
}

// linked describes one link. It reports false when the other end is gone.
func (b *books) linked(t domain.Transaction, link domain.TxnLink) (Belongs, bool, error) {
	switch link.Kind {
	case domain.TxnLinkBillMatch:
		bill, ok, err := kernel.Get(b.r, kernel.Recurring, link.RecurringID)
		return ofBill(bill, dateutil.CalendarDayUTC(link.OccurrenceDate), true), ok, err
	case domain.TxnLinkEventTxn:
		event, ok, err := kernel.Get(b.r, kernel.Events, link.EventID)
		return Belongs{Kind: LinkEvent, RecordID: event.ID, Name: event.Name, CanUnlink: true}, ok, err
	case domain.TxnLinkOrderGroup:
		total, err := b.groupTotal(link)
		if err != nil {
			return Belongs{}, false, err
		}
		return Belongs{Kind: LinkOrder, RecordID: link.ID, Name: link.Note, Amount: total, CanUnlink: true}, true, nil
	case domain.TxnLinkRefundPair:
		if len(link.TxnIDs) != 2 {
			return Belongs{}, false, nil
		}
		purchase, _, err := b.txnByID(link.TxnIDs[0])
		if err != nil {
			return Belongs{}, false, err
		}
		refund, _, err := b.txnByID(link.TxnIDs[1])
		if err != nil {
			return Belongs{}, false, err
		}
		other := purchase
		if t.ID == purchase.ID {
			other = refund
		}
		back, err := kernelread.RefundBack(b.r, link, b.links)
		if err != nil {
			return Belongs{}, false, err
		}
		out := Belongs{Kind: LinkRefund, RecordID: other.ID, Name: b.payee(other), Amount: &back, CanUnlink: true}
		if purchase.ID != "" && refund.ID != "" && !strings.EqualFold(strings.TrimSpace(purchase.Amount.Currency), strings.TrimSpace(refund.Amount.Currency)) {
			out.Amount = nil
			out.OtherCurrency = true
			out.RefundMarked = refund.MoneyBack
		}
		return out, other.ID != "", nil
	default:
		return Belongs{}, false, nil
	}
}

// groupTotal adds up the transactions of one purchase. It is nil when they are in several currencies.
func (b *books) groupTotal(link domain.TxnLink) (*money.Money, error) {
	subset := make(map[string]domain.Transaction, len(link.TxnIDs))
	for _, id := range link.TxnIDs {
		t, ok, err := b.txnByID(id)
		if err != nil {
			return nil, err
		}
		if ok {
			subset[id] = t
		}
	}
	members := txnlinks.GroupMembers(link, subset)
	if len(members) == 0 {
		return nil, nil
	}
	total := money.Zero(members[0].Amount.Currency)
	for _, m := range members {
		if m.Amount.Currency != total.Currency {
			return nil, nil
		}
		var err error
		if total, err = total.Add(m.Amount); err != nil {
			return nil, err
		}
	}
	return &total, nil
}

// bookedBill returns the existing bill that booked t via recurring.Pay / Autopost, if any.
func (b *books) bookedBill(t domain.Transaction) (Belongs, bool, error) {
	marked, err := kernel.SavedBy(b.r, kernel.Values, bills.PaidKey, bills.Paid)
	if err != nil {
		return Belongs{}, false, err
	}
	for key := range marked {
		billID, dayText, ok := strings.Cut(key, "|")
		if !ok {
			continue
		}
		itemID, ok := bills.RecurringIDFromAccount(billID)
		if !ok {
			continue
		}
		due, err := time.Parse(time.DateOnly, dayText)
		if err != nil {
			continue
		}
		bookingID := bills.BookingID(itemID, due)
		if t.ID != transfer.RowID(bookingID, "transaction") &&
			t.ID != transfer.RowID(bookingID, "out") &&
			t.ID != transfer.RowID(bookingID, "in") {
			continue
		}
		bill, exists, err := kernel.Get(b.r, kernel.Recurring, itemID)
		if err != nil || !exists {
			return Belongs{}, false, err
		}
		return ofBill(bill, due, false), true, nil
	}
	return Belongs{}, false, nil
}

// hasMatchingBill reports whether an existing recurring item matches t by payee, direction,
// currency, and amount on the nearest due date, using billmatch's rules and respecting pairs the
// user explicitly unlinked.
func (b *books) hasMatchingBill(t domain.Transaction) (bool, error) {
	if t.IsTransfer() || t.OnlyCorrects() || t.Amount.IsZero() {
		return false, nil
	}
	items, err := kernelread.Recurring(b.r)
	if err != nil || len(items) == 0 {
		return false, err
	}
	refused, err := b.refusedBills(t.ID)
	if err != nil {
		return false, err
	}
	candidates := []string{b.payee(t), t.Payee, t.Desc}
	paid := dateutil.CalendarDayUTC(t.Date)
	for _, item := range items {
		if refused[item.ID] || item.Amount.IsZero() || item.Amount.IsNegative() != t.Amount.IsNegative() {
			continue
		}
		if !strings.EqualFold(strings.TrimSpace(item.Amount.Currency), strings.TrimSpace(t.Amount.Currency)) {
			continue
		}
		if t.Source != domain.TxnSourceRecurring && item.AccountID != "" && item.AccountID != t.AccountID {
			continue
		}
		if !slices.ContainsFunc(candidates, func(name string) bool { return billmatch.PayeeMatch(item.Label, name) }) {
			continue
		}
		if t.Source == domain.TxnSourceRecurring {
			return true, nil
		}
		if billmatch.CloseAmount(nearestDueAmount(item, paid).Amount, t.Amount.Amount) {
			return true, nil
		}
	}
	return false, nil
}

// nearestDueAmount returns the item's amount on the due date closest to paid within billReach,
// falling back to AmountOn(paid) when the schedule has no due date nearby.
func nearestDueAmount(item domain.Recurring, paid time.Time) money.Money {
	if item.NextDue.IsZero() {
		return item.AmountOn(paid)
	}
	item.NextDue = day(item.NextDue, item.NextDue)
	bestDue, bestGap := time.Time{}, 0
	for _, p := range item.Payments(paid.AddDate(0, 0, -billReach), paid.AddDate(0, 0, billReach)) {
		gap := daysBetween(p.Day, paid)
		if bestDue.IsZero() || gap < bestGap {
			bestDue, bestGap = p.Scheduled, gap
		}
	}
	if bestDue.IsZero() {
		return item.AmountOn(paid)
	}
	return item.AmountOn(bestDue)
}

// debtBillsOf returns the debt bills that a transfer or linked expense pays, by the same rule as billPayments.
func (b *books) debtBillsOf(t domain.Transaction) ([]Belongs, error) {
	to := cmp.Or(t.TransferAccountID, t.BillAccountID)
	if !b.account[t.AccountID].IsLiability() && !b.account[to].IsLiability() || !t.IsTransfer() && t.BillAccountID == "" {
		return nil, nil
	}
	items, err := kernelread.Recurring(b.r)
	if err != nil || len(items) == 0 {
		return nil, err
	}
	var out []Belongs
	for _, item := range items {
		if !item.Amount.IsNegative() {
			continue
		}
		debt, ok := txnclassify.DebtPaidBy(item, b.accounts)
		if !ok || debt.ID != t.AccountID && debt.ID != to {
			continue
		}
		paid, err := b.billPayments(item.ID)
		if err != nil {
			return nil, err
		}
		if paid[t.ID] {
			out = append(out, Belongs{Kind: LinkBill, RecordID: item.ID, Name: item.Label})
		}
	}
	return out, nil
}

func (b *books) refusedBills(txnID string) (map[string]bool, error) {
	raw, _, err := kernel.Value(b.r, kernel.Values, billmatch.RefusedKey)
	if err != nil || raw == "" {
		return nil, err
	}
	var pairs []string
	if err := json.Unmarshal([]byte(raw), &pairs); err != nil {
		return nil, nil
	}
	suffix := "|" + txnID
	var out map[string]bool
	for _, pair := range pairs {
		if !strings.HasSuffix(pair, suffix) {
			continue
		}
		if itemID, _, ok := strings.Cut(pair, "|"); ok {
			if out == nil {
				out = map[string]bool{}
			}
			out[itemID] = true
		}
	}
	return out, nil
}
