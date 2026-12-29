// SPDX-License-Identifier: MIT

package transactions

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/customfields"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/moneyback"
	"github.com/monstercameron/CashFlux/internal/plainname"
	"github.com/monstercameron/CashFlux/internal/transfer"
	"github.com/monstercameron/CashFlux/internal/txnlinks"
	"github.com/monstercameron/CashFlux/internal/txnprov"
)

// change runs a command on the books as they are now.
func (s service) change(ctx context.Context, name string, plan func(*kernel.Tx, *books) error) (kernel.Receipt, error) {
	return s.k.Do(ctx, kernel.Command{Name: "transactions." + name, Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		b, err := readBooks(tx, tx.Now())
		if err != nil {
			return err
		}
		return plan(tx, b)
	}})
}

func problem(field, code string, args ...any) error {
	var problems kernel.Problems
	problems.Add(field, code, args...)
	return problems.Err()
}

func (s service) Add(ctx context.Context, draft Draft) (kernel.Receipt, error) {
	return s.change(ctx, "add", func(tx *kernel.Tx, b *books) error { return b.add(tx, draft) })
}

func (b *books) add(tx *kernel.Tx, draft Draft) error {
	if err := b.check(draft, nil); err != nil {
		return err
	}
	t, err := b.filled(draft)
	if err != nil {
		return err
	}
	if err := b.required(tx.Context(), t); err != nil {
		return err
	}
	t.Source = sourceOf(tx.Context())
	if draft.CategoryID != "" && !byPerson(tx.Context()) {
		t.Reviewed = false
	}
	t = t.MarkCleared(draft.Cleared, tx.Now())
	if err := kernel.Create(tx, kernel.Transactions, t, func(t *domain.Transaction) { t.ClearedAt = time.Time{} }); err != nil {
		return err
	}
	if _, dropped := cleanPersonTags(draft.Tags); dropped {
		tx.Notify(NoticeSystemTag)
	}
	return b.putInEvent(tx, draft)
}

// filled is a new transaction, with what the household's rules make of it. What the person chose
// stays. Where no rule says anything, a payee that always went to one category goes there again.
func (b *books) filled(d Draft) (domain.Transaction, error) {
	name := strings.TrimSpace(d.Payee)
	if !kernel.Seen(name) {
		name = ""
	}
	t := domain.Transaction{ID: d.ID, AccountID: d.AccountID, Date: dateutil.CalendarDayUTC(d.Day), Payee: name,
		Desc: cmp.Or(name, b.category[d.CategoryID].Name), CategoryID: d.CategoryID, Amount: d.signed(), Note: strings.TrimSpace(d.Note),
		Tags: cleanTags(d.Tags), Custom: maps.Clone(d.Custom), Reviewed: d.CategoryID != "",
		ExcludeFromReports: d.LeftOut, MoneyBack: d.ComesIn && d.MoneyBack}
	t.SetOwners(d.MemberIDs)
	filer, err := b.rulesOf()
	if err != nil {
		return t, err
	}
	t, _ = filer.File(t)
	if t.CategoryID == "" {
		suggested, err := b.suggest(t)
		if err != nil {
			return t, err
		}
		if suggested != nil && suggested.Sure {
			b.file(&t, suggested.CategoryID)
		}
	}
	return t, nil
}

// signed is the amount of a draft as it is booked: negative for money out.
func (d Draft) signed() money.Money {
	if d.Amount == nil {
		return money.Money{}
	}
	if d.ComesIn {
		return *d.Amount
	}
	return d.Amount.Neg() // above zero, so there is always a negative
}

func cleanTags(tags []string) []string {
	kept, _ := cleanPersonTags(tags)
	return kept
}

func cleanPersonTags(tags []string) ([]string, bool) {
	var out []string
	var dropped bool
	seen := map[string]bool{}
	for _, tag := range tags {
		tag = strings.TrimSpace(plainname.Clean(tag))
		if !kernel.Seen(tag) {
			continue
		}
		if domain.IsSystemTag(tag) {
			dropped = true
			continue
		}
		if key := strings.ToLower(tag); !seen[key] {
			seen[key] = true
			out = append(out, tag)
		}
	}
	return out, dropped
}

// check finds what is wrong with a draft. What a transaction had before is accepted again, even when
// it could not be chosen any more.
func (b *books) check(d Draft, before *domain.Transaction) error {
	var problems kernel.Problems
	prior := domain.Transaction{}
	if before != nil {
		prior = *before
	}
	if d.Amount == nil || !d.Amount.IsPositive() {
		problems.Add("amount", ProblemAmount)
	} else if d.Amount.ExceedsMax() {
		problems.Add("amount", ProblemTooLarge)
	}
	if d.Day.IsZero() {
		problems.Add("day", ProblemDay)
	} else if !d.Day.Equal(prior.Date) {
		problems.CheckDay("day", d.Day)
	}
	account, ok := b.account[d.AccountID]
	switch {
	case !ok || account.Archived && account.ID != prior.AccountID:
		problems.Add("account", ProblemAccount)
	case d.Amount != nil && d.Amount.Currency != account.Currency:
		problems.Add("account", ProblemCurrency, account.Currency)
	case prior.ID != "" && d.AccountID != prior.AccountID && account.Currency != prior.Amount.Currency:
		if b.hasRefundLink(prior.ID) {
			problems.Add("account", ProblemLinkCurrency)
		} else {
			problems.Add("account", ProblemCurrency, prior.Amount.Currency)
		}
	}
	for _, id := range d.MemberIDs {
		if _, ok := b.member[id]; !ok && !prior.HasOwner(id) {
			problems.Add("members", ProblemMember)
			break
		}
	}
	if err := b.checkRest(&problems, d, prior); err != nil {
		return err
	}
	return problems.Err()
}

func (b *books) checkRest(problems *kernel.Problems, d Draft, prior domain.Transaction) error {
	if !prior.IsTransfer() && !prior.IsBalanceCheckpoint() {
		if !kernel.Seen(d.Payee) && d.CategoryID == "" && !prior.HasSplits() {
			problems.Add("payee", ProblemPayee)
		}
		if code := b.wrongCategory(d.CategoryID, d.ComesIn, d.ComesIn && d.MoneyBack, prior); code != "" {
			problems.Add("category", code)
		} else if prior.HasSplits() && !d.ComesIn && prior.Amount.IsPositive() {
			for _, part := range prior.Splits {
				if code := b.wrongCategory(part.CategoryID, false, false, domain.Transaction{ID: prior.ID}); code != "" {
					problems.Add("category", code)
					break
				}
			}
		} else if prior.ID != "" && !prior.HasSplits() && !prior.CorrectsBalance() && b.categoryInUse(d.CategoryID) == "" {
			problems.Add("category", ProblemCategory)
		}
	}
	if d.NewEvent != nil && !kernel.Seen(d.NewEvent.Name) {
		problems.Add("newEvent", ProblemEventName)
	}
	if d.NewEvent == nil && d.EventID != "" {
		if _, ok, err := kernel.Get(b.r, kernel.Events, d.EventID); err != nil {
			return err
		} else if !ok {
			problems.Add("event", ProblemEvent)
		}
	}
	fields, err := ownFields(b.r)
	for _, field := range fields {
		if len(customfields.ValidateChanged([]customfields.Def{field}, d.Custom, prior.Custom)) > 0 {
			problems.Add("custom."+field.Key, ProblemCustom, field.Label)
		}
	}
	return err
}

// wrongCategory says why a category does not go with a direction, or nothing. Money coming in may go
// to a spending category (refund or reimbursement), money back takes only a spending category, and
// a transaction may keep the category it has when its direction and money-back mark do not change.
func (b *books) wrongCategory(id string, comesIn, moneyBack bool, prior domain.Transaction) string {
	if id == "" || id == prior.CategoryID && comesIn == prior.Amount.IsPositive() && moneyBack == prior.IsMoneyBack() {
		return ""
	}
	category, ok := b.category[id]
	switch {
	case !ok:
		return ProblemCategory
	case !domain.CategoryFits(category.Kind, comesIn, moneyBack):
		return ProblemDirection
	}
	return ""
}

// notOffered says why a category is none of those that are offered for t, or nothing. A command that files
// many at once asks this, so that a category for spending passes over the income among them.
func (b *books) notOffered(id string, t domain.Transaction) string {
	code := b.wrongCategory(id, t.Amount.IsPositive(), t.IsMoneyBack(), t)
	if code == "" && id != t.CategoryID && !slices.Contains(b.kindsFor(t), b.category[id].Kind) {
		return ProblemDirection
	}
	return code
}

// kinds says of a category what it is for.
func (b *books) kinds(id string) (income, exists bool) {
	category, exists := b.category[id]
	return category.Kind == domain.KindIncome, exists
}

// isNettedRefund reports whether t is linked as a refund to a purchase in the same currency,
// so the link itself lowers the purchase without needing a separate money-back mark.
func (b *books) isNettedRefund(t domain.Transaction) bool {
	for _, link := range b.links {
		if link.Kind != domain.TxnLinkRefundPair || len(link.TxnIDs) != 2 || link.TxnIDs[1] != t.ID {
			continue
		}
		purchase, ok, err := b.txnByID(link.TxnIDs[0])
		if err != nil || !ok {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(purchase.Amount.Currency), strings.TrimSpace(t.Amount.Currency)) {
			return true
		}
	}
	return false
}

// file puts a payment under a category, whole, and marks what comes in under one for spending as money back.
// A refund linked to a purchase in the same currency needs no mark.
func (b *books) file(t *domain.Transaction, categoryID string) {
	t.Splits = nil
	if b.isNettedRefund(*t) {
		t.CategoryID = categoryID
		return
	}
	moneyback.File(t, categoryID, b.account[t.AccountID], b.kinds)
}

func (b *books) kindsFor(t domain.Transaction) []domain.CategoryKind {
	return t.CategoryKinds(domain.IsRefund(b.links, t.ID))
}

// hasRefundLink reports whether a transaction is either end of a refund pair link.
func (b *books) hasRefundLink(id string) bool {
	return id != "" && slices.ContainsFunc(b.links, func(l domain.TxnLink) bool {
		return l.Kind == domain.TxnLinkRefundPair && len(l.TxnIDs) == 2 && (l.TxnIDs[0] == id || l.TxnIDs[1] == id)
	})
}

func (s service) Edit(ctx context.Context, edit Edit) (kernel.Receipt, error) {
	return s.change(ctx, "edit", func(tx *kernel.Tx, b *books) error {
		prior, err := kernel.RequireStamp(tx, kernel.Transactions, edit.ID, edit.Stamp)
		if err != nil {
			return err
		}
		if edit.FormStamp != "" {
			other, paired, err := b.otherSide(prior.ID)
			if err != nil {
				return err
			}
			now, err := b.formStamp(tx, prior.ID, other, paired)
			if err != nil {
				return err
			}
			if now != edit.FormStamp {
				return kernel.ErrConflict
			}
		}
		if err := b.check(edit.Draft, &prior); err != nil {
			return err
		}
		next, err := b.edited(tx, prior, edit.Draft)
		if err != nil {
			return err
		}
		if prior.IsTransfer() {
			err = b.editTransfer(tx, prior, next, edit.Draft)
		} else {
			err = kernel.Put(tx, kernel.Transactions, next)
		}
		if err != nil {
			return err
		}
		if _, dropped := cleanPersonTags(edit.Draft.Tags); dropped {
			tx.Notify(NoticeSystemTag)
		}
		return b.putInEvent(tx, edit.Draft)
	})
}

// edited is a transaction with the details of a draft.
func (b *books) edited(tx *kernel.Tx, prior domain.Transaction, d Draft) (domain.Transaction, error) {
	next := prior
	next.Date, next.Note, next.Tags = dateutil.CalendarDayUTC(d.Day), strings.TrimSpace(d.Note), domain.KeepSystemTags(prior.Tags, cleanTags(d.Tags))
	next.ExcludeFromReports = d.LeftOut
	next.SetOwners(d.MemberIDs)
	next.Custom = withCustom(prior.Custom, d.Custom)
	next = cleared(next, d.Cleared, tx.Now())
	if prior.IsTransfer() {
		next.ClearTransferExtras()
		return next, nil
	}
	next.AccountID, next.Amount = d.AccountID, d.signed()
	if prior.IsBalanceCheckpoint() {
		next.ExcludeFromReports = prior.ExcludeFromReports
		next.MoneyBack = false
		return next, nil
	}
	next.MoneyBack = d.ComesIn && d.MoneyBack
	if prior.HasSplits() {
		if next.CategoryID = ""; next.Amount != prior.Amount {
			var err error
			if next, err = txnlinks.WithAmount(next, next.Amount); err != nil {
				return next, err
			}
		}
	} else {
		next.CategoryID = d.CategoryID
		next.Reviewed = prior.Reviewed || byPerson(tx.Context()) && txnprov.ConfirmsCategory(prior, next)
	}
	return b.renamed(next, d.Payee), nil
}

// cleared ticks a transaction off, or takes the tick away. One that is ticked off already keeps when
// that was, also when nobody knows: a match with a statement goes by it.
func cleared(t domain.Transaction, on bool, now time.Time) domain.Transaction {
	if t.Cleared == on {
		return t
	}
	return t.MarkCleared(on, now)
}

// renamed gives a transaction another payee. What the bank wrote stays, so that rules still fit and
// the next import knows the payment again.
func (b *books) renamed(t domain.Transaction, payee string) domain.Transaction {
	payee = strings.TrimSpace(payee)
	if !kernel.Seen(payee) && payee != b.payee(t) {
		payee = ""
	}
	if payee == b.payee(t) {
		return t
	}
	written := t.Source == domain.TxnSourceImported || t.Source == domain.TxnSourceScanned
	if !written || strings.TrimSpace(t.Desc) == "" {
		t.Desc = cmp.Or(payee, b.category[t.CategoryID].Name, t.Desc)
	}
	t.Payee = payee
	return t
}

// withCustom keeps values of fields that the form did not show.
func withCustom(before, values map[string]any) map[string]any {
	out := maps.Clone(before)
	if out == nil {
		out = map[string]any{}
	}
	for key, value := range values {
		if value == nil {
			delete(out, key)
			continue
		}
		out[key] = value
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// editTransfer changes both sides of a transfer.
func (b *books) editTransfer(tx *kernel.Tx, prior, next domain.Transaction, d Draft) error {
	next.Amount = b.alike(prior, *d.Amount)
	other, paired, err := b.otherSide(prior.ID)
	if err != nil {
		return err
	}
	if d.AccountID != prior.AccountID {
		otherID := prior.TransferAccountID
		if paired {
			otherID = other.AccountID
		}
		if d.AccountID == otherID {
			return problem("account", ProblemPairSame)
		}
		if b.arrives(prior) {
			next.Amount.Amount = transfer.Arriving(b.account[d.AccountID], d.Amount.Amount)
		} else {
			next.Amount.Amount = transfer.Leaving(b.account[d.AccountID], d.Amount.Amount)
		}
		next.AccountID = d.AccountID
		if paired {
			other.TransferAccountID = d.AccountID
		}
	}
	if !paired {
		return kernel.Put(tx, kernel.Transactions, next)
	}
	switch {
	case other.Amount.Currency != prior.Amount.Currency:
		if d.Received == nil || !d.Received.IsPositive() || d.Received.Currency != other.Amount.Currency {
			return problem("received", ProblemReceived)
		}
		if d.Received.ExceedsMax() {
			return problem("received", ProblemTooLarge)
		}
		other.Amount = b.alike(other, *d.Received)
	case b.alike(prior, *d.Amount) != prior.Amount:
		other.Amount = b.alike(other, *d.Amount)
	}
	other = follow(other, prior, next, tx.Now())
	if err := kernel.Put(tx, kernel.Transactions, next); err != nil {
		return err
	}
	return kernel.Put(tx, kernel.Transactions, other)
}

// follow gives the other side of a transfer what a command changed on this one. Each side can come from a
// bank of its own, with its own day, note, people and marks, so what nobody changed here stays there. Every
// command that saves one side of a transfer goes through it.
func follow(other, prior, next domain.Transaction, now time.Time) domain.Transaction {
	if !dateutil.CalendarDayUTC(prior.Date).Equal(dateutil.CalendarDayUTC(next.Date)) {
		other.Date = next.Date
	}
	if strings.TrimSpace(prior.Note) != strings.TrimSpace(next.Note) {
		other.Note = next.Note
	}
	if prior.ExcludeFromReports != next.ExcludeFromReports {
		other.ExcludeFromReports = next.ExcludeFromReports
	}
	if !slices.Equal(slices.Sorted(slices.Values(prior.Owners())), slices.Sorted(slices.Values(next.Owners()))) {
		other.SetOwners(next.Owners())
	}
	if prior.Cleared != next.Cleared {
		other = cleared(other, next.Cleared, now)
	}
	return other
}

// alike returns an amount with the direction that a side of a transfer has.
func (b *books) alike(side domain.Transaction, size money.Money) money.Money {
	negative := side.Amount.IsNegative()
	if side.Amount.IsZero() {
		negative = b.account[side.AccountID].InflowSign() > 0
	}
	if negative {
		return size.Neg()
	}
	return size
}

// eventOf returns the first event a transaction is part of, or an empty link. The form shows one.
func (b *books) eventOf(id string) domain.TxnLink {
	at := slices.IndexFunc(b.links, func(l domain.TxnLink) bool { return l.Kind == domain.TxnLinkEventTxn && l.HasTxn(id) })
	if at < 0 {
		return domain.TxnLink{}
	}
	return b.links[at]
}

// setEvent makes a transaction part of another event, or of none.
func (b *books) setEvent(tx *kernel.Tx, id, eventID string) error {
	before := b.eventOf(id)
	if before.EventID == eventID {
		return nil
	}
	if before.ID != "" {
		if _, err := kernel.Delete(tx, kernel.TxnLinks, before.ID); err != nil {
			return err
		}
		if err := leaveOut(tx, before.EventID, id); err != nil {
			return err
		}
	}
	if eventID == "" {
		return nil
	}
	return kernel.Put(tx, kernel.TxnLinks, domain.EventLink(eventID, id, tx.Now()))
}

// leaveOut remembers that somebody took a transaction out of an event, so that the event does not
// propose it again. Being part of the event counts more, so putting it back needs nothing else.
func leaveOut(tx *kernel.Tx, eventID, id string) error {
	return kernel.Put(tx, kernel.TxnLinks, domain.NotInEventLink(eventID, id, tx.Now()))
}
