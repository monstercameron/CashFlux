// SPDX-License-Identifier: MIT

package repay

import (
	"maps"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/txnlinks"
)

// Change is an entry before and after a command. Before is nil for a new one, After for a deleted one.
type Change struct{ Before, After *domain.Transaction }

// Booked is one thing that Follow did to the entries of a loan: booked one (Before is nil), changed
// one, or took one back (After is nil).
type Booked struct {
	Change
	// Payment is the payment that a newly booked entry belongs to.
	Payment *domain.Transaction
}

// Scope says which booked entries a changed loan brings up to date: every one, or those from a month
// on. The zero Scope is for a loan whose terms stay as they are.
type Scope struct {
	All  bool
	From string
	// Was is the loan as it was before the command, with the bills that asked for it then. Without it, it is what the changes make of the book, which is
	// not all when something else was brought up to date before.
	Was *Book
	// first is how the due dates stood before the command, for when they are read again, and again says that they are.
	first *standing
	again bool
	// wasPlan and outPlan pass a duePlan through a single previewAddedWithPlan call without storing
	// mutable cache state on Book.
	wasPlan *duePlan
	outPlan **duePlan
}

// standing is how the due dates of a loan stood.
type standing struct {
	before  *Book
	were    []paidDue
	deleted map[string]bool // the entries that a person took away
}

// Remembering is a scope that keeps what Follow finds in the book before the changes, for Again.
func (s Scope) Remembering() Scope {
	s.first = &standing{}
	return s
}

// AsItIs is the scope for Again when nothing was changed before the interest.
func (b *Book) AsItIs() (Scope, error) {
	before := b.Before(nil)
	were, err := before.paidDues()
	return Scope{first: &standing{before, were, map[string]bool{"": true}}}, err
}

// Follow brings one part of the payments of a loan up to date with changes to its entries, which the
// book holds already. It changes the book and returns what it did, in order. A payment that is new
// gets the part, one that moves to another month takes it along, and with the last payment of a month
// it goes. Booked interest from the earliest changed month on is worked out anew. Taxes and insurance
// have rules of their own (followIncluded).
//
// Saving and previewing both go by this: loans.bookShares writes down what it returns, and
// PreviewAdded reads the book afterwards. The rules are modeled in formal/loans/LoanInterest.tla, and
// that both ways end the same is proved in formal/lean/CashFlux/LoanPages.lean.
func (b *Book) Follow(part Part, changes []Change, scope Scope) ([]Booked, error) {
	if part == IncludedPart {
		return b.followIncluded(changes, scope)
	}
	if b.byDue() {
		return b.followInterestDue(changes, scope)
	}
	var done []Booked
	var fresh []domain.Transaction
	left, edited := map[string]bool{}, map[string]bool{}
	moved := map[string]domain.Transaction{} // the entry of a payment that is in another month now
	earliest := scope.From
	for _, c := range changes {
		before, after := b.IsPayment(c.Before), b.IsPayment(c.After)
		moves := before && after && MonthOf(c.Before.Date) != MonthOf(c.After.Date)
		if moves {
			if i := b.FindShare(part.Prefix, MonthOf(c.Before.Date)); i >= 0 {
				moved[c.After.ID] = b.Rows[i]
			}
		}
		if _, had := moved[idOf(c.After)]; after && !before || moves && had {
			fresh = append(fresh, *c.After)
		}
		if before && (!after || moves) {
			left[MonthOf(c.Before.Date)] = true
		}
		if c.After != nil && b.IsCharge(*c.After) {
			left[MonthOf(c.After.Date)] = true
		}
		if c.After != nil && c.After.AccountID == b.Account.ID {
			if keyMonth, ok := ShareMonthOf(part.Prefix, b.Account.ID, c.After.ID); ok {
				if earliest == "" || keyMonth < earliest {
					earliest = keyMonth
				}
				if !askedForEstimate(c) {
					if edited[c.After.ID] = true; !scope.again {
						done = append(done, b.markPersonShare(c)...)
					}
				}
			}
		}
		earliest = earliestOf(b.Account.ID, c, earliest)
	}
	for _, month := range slices.Sorted(maps.Keys(left)) {
		done = append(done, b.Release(part, month)...)
	}
	slices.SortFunc(fresh, ComparePayments)
	first := map[string]domain.Transaction{}
	for _, payment := range fresh {
		if _, seen := first[MonthOf(payment.Date)]; !seen {
			first[MonthOf(payment.Date)] = payment
		}
	}
	owed, err := b.owedNow(changes, earliest, scope)
	if err != nil {
		return nil, err
	}
	maps.Copy(first, owed)
	months := slices.AppendSeq(b.PartMonths(part, earliest, scope.All), maps.Keys(first))
	slices.Sort(months)
	for _, month := range slices.Compact(months) {
		if i := b.pickShare(part.Prefix, month, edited); i >= 0 {
			keepID := b.Rows[i].ID
			done = append(done, b.dropExtraShares(part, month, keepID)...)
			if edited[keepID] {
				continue
			}
			before, after, err := b.Restate(part, month)
			if err != nil {
				return nil, err
			}
			if before != nil {
				done = append(done, Booked{Change: Change{before, after}})
			}
			continue
		}
		payment, ok := first[month]
		if !ok {
			continue
		}
		others := fresh
		if _, now := owed[month]; now {
			others = b.Rows
		}
		entry, err := b.bookFor(part, payment, others, moved[payment.ID].Splits)
		if err != nil {
			return nil, err
		}
		if entry != nil {
			done = append(done, Booked{Change: Change{After: entry}, Payment: &payment})
		}
	}
	return done, nil
}

// FollowAll is Follow for both parts: taxes and insurance first, and then the interest, which counts them also when
// they left an earlier month or came to it. Then it goes on as Again does. save is told what is done with each part, and can be nil.
func (b *Book) FollowAll(changes []Change, scope Scope, save func(Part, []Booked) error) error {
	scope = scope.Remembering()
	included, err := b.followAndSave(IncludedPart, changes, scope, save)
	if err != nil {
		return err
	}
	interest, err := b.followAndSave(InterestPart, slices.Concat(changes, changesOf(included)), scope, save)
	if err != nil {
		return err
	}
	return b.Again(changes, scope, interest, save)
}

// maxAgain is how often Again goes on.
const maxAgain = 6

// Again follows up on interest that was worked out anew with some changes. Something else is owed with it, so another
// payment can be the one that pays the loan off, and taxes and insurance belong to another day. That changes the interest
// after it, and so on until nothing changes. scope is the one of the changes, which was Remembering.
func (b *Book) Again(changes []Change, scope Scope, interest []Booked, save func(Part, []Booked) error) error {
	scope.again = true
	for n := 0; hasIncluded(b.Account) && len(interest) > 0 && n < maxAgain; n++ {
		since := scope
		for _, c := range changesOf(interest) {
			since.From = earliestOf(b.Account.ID, c, since.From)
		}
		included, err := b.followAndSave(IncludedPart, changes, since, save)
		if err != nil || len(included) == 0 {
			return err
		}
		if interest, err = b.followAndSave(InterestPart, slices.Concat(changes, changesOf(included)), scope, save); err != nil {
			return err
		}
	}
	return nil
}

func (b *Book) followAndSave(part Part, changes []Change, scope Scope, save func(Part, []Booked) error) ([]Booked, error) {
	done, err := b.Follow(part, changes, scope)
	if err == nil && save != nil {
		err = save(part, done)
	}
	return done, err
}

func changesOf(done []Booked) []Change {
	var out []Change
	for _, one := range done {
		out = append(out, one.Change)
	}
	return out
}

// owedNow returns the first payments of the months that got no interest because it came to nothing, and maybe comes to
// something with the changes: somebody removed or moved a payment before them, or a charge of the lender, or the loan had
// a rate of zero then, or none, and has another one since a day before them. So it is for a payment that comes from a day
// on which it had none because of that. Another month without an entry is from before interest was booked, or somebody
// deleted it. So is every month of a loan that never had one, when its terms change for all of its time.
func (b *Book) owedNow(changes []Change, earliest string, scope Scope) (map[string]domain.Transaction, error) {
	first := map[string]domain.Transaction{}
	if scope.All {
		earliest = ""
		if len(b.PartMonths(InterestPart, "", true)) == 0 {
			return first, nil
		}
	} else if earliest == "" {
		return first, nil
	}
	before := scope.Was
	for _, row := range b.Rows {
		month := MonthOf(row.Date)
		if _, seen := first[month]; seen || month < earliest || !b.IsPayment(&row) || b.FindShare(InterestPrefix, month) >= 0 {
			continue
		}
		if before == nil {
			before = b.Before(changes)
		}
		if !before.Account.IsInstallment() {
			return first, nil
		}
		was, paid := before.Anchor(month)
		if !paid {
			if was, paid = b.cameFrom(before, month); !paid {
				continue
			}
		}
		amount, err := before.interestOn(was.Date)
		if err != nil {
			return nil, err
		}
		if payment, ok := b.Anchor(month); ok && amount <= 0 {
			first[month] = payment
		}
	}
	return first, nil
}

// cameFrom returns the payment that the interest of a month belongs to as it was before, when it was in another month.
func (b *Book) cameFrom(before *Book, month string) (domain.Transaction, bool) {
	payment, _ := b.Anchor(month)
	i := before.Find(payment.ID)
	if i < 0 || !before.IsPayment(&before.Rows[i]) {
		return domain.Transaction{}, false
	}
	return before.Rows[i], true
}

func idOf(row *domain.Transaction) string {
	if row == nil {
		return ""
	}
	return row.ID
}

// earliestOf returns the first month of a change that matters for what is booked, or the one that it was given when
// that is earlier. It is empty without one.
func earliestOf(accountID string, c Change, earliest string) string {
	if !AffectsShares(c) {
		return earliest
	}
	for _, row := range []*domain.Transaction{c.Before, c.After} {
		if row != nil && row.AccountID == accountID && (earliest == "" || MonthOf(row.Date) < earliest) {
			earliest = MonthOf(row.Date)
		}
	}
	return earliest
}

func (b *Book) lower(payment string) {
	if b.lowered == nil {
		b.lowered = map[string]bool{}
	}
	b.lowered[payment] = true
}

// pickShare picks the share to keep for a month when more than one exists (for instance when a
// moved canonical share returns to the loan beside a -next share): a protected share always wins
// over an unprotected one (edited protected first) so dropExtraShares can remove the unprotected
// duplicate; otherwise an edited share wins, then FindShare (which prefers canonical over suffixed).
func (b *Book) pickShare(prefix, month string, edited map[string]bool) int {
	editedProt, prot, editedOpen := -1, -1, -1
	for i, row := range b.Rows {
		if !IsShareFor(prefix, b.Account.ID, month, row.ID) {
			continue
		}
		if Protected(row) {
			if edited[row.ID] && editedProt < 0 {
				editedProt = i
			} else if prot < 0 {
				prot = i
			}
		} else if edited[row.ID] && editedOpen < 0 {
			editedOpen = i
		}
	}
	for _, idx := range []int{editedProt, prot, editedOpen} {
		if idx >= 0 {
			return idx
		}
	}
	return b.FindShare(prefix, month)
}

// Release takes back the entry of a month in which nothing is paid any more, or when the lender charged every month that
// it is for. One that was matched with a statement, corrected by a person, or turned into a transfer stays.
func (b *Book) Release(part Part, month string) []Booked {
	if part == InterestPart && b.byDue() {
		return b.releaseDue(month)
	}
	if payment, paid := b.Anchor(month); paid {
		// Restate tells of an error.
		if now, err := b.charge(dateutil.CalendarDayUTC(payment.Date)); err != nil || len(now.rates) > 0 {
			return nil
		}
	}
	return b.dropExtraShares(part, month, "")
}

// RepairInterest books the interest of a month with a payment when it is missing after a merge, and takes it back
// from a month without one.
func (b *Book) RepairInterest(month string) ([]Booked, error) {
	if b.byDue() {
		return b.repairInterestDue(month)
	}
	payment, paid := b.Anchor(month)
	if !paid {
		return b.Release(InterestPart, month), nil
	}
	if b.FindShare(InterestPrefix, MonthOf(payment.Date)) >= 0 {
		return nil, nil
	}
	entry, err := b.bookFor(InterestPart, payment, b.Rows, nil)
	if err != nil || entry == nil {
		return nil, err
	}
	return []Booked{{Change: Change{After: entry}, Payment: &payment}}, nil
}

// Protected reports whether an entry stays as it is: it was matched with a statement, corrected by a person, or
// turned into a transfer.
func Protected(entry domain.Transaction) bool {
	return entry.Cleared || entry.IsTransfer() || entry.ShareSource == domain.ShareByPerson
}

// bookFor books the interest of a payment. It books nothing when the month has an earlier saved payment, when the lender
// charged every month that it is for, when the debt was confirmed later than the payment, or when it was left out. A split
// that the entry had in another month stays.
func (b *Book) bookFor(part Part, payment domain.Transaction, fresh []domain.Transaction, split []domain.CategorySplit) (*domain.Transaction, error) {
	if b.left.interest[MonthOf(payment.Date)] || b.confirmedAfter(payment) || b.paysIn(MonthOf(payment.Date), fresh) {
		return nil, nil
	}
	amount, err := b.Interest(payment)
	if err != nil || amount <= 0 {
		return nil, err
	}
	id := b.FreeShareID(part.Prefix, MonthOf(payment.Date))
	entry, err := txnlinks.WithAmount(domain.Transaction{ID: id, AccountID: b.Account.ID,
		Date: payment.Date, Splits: split}, b.Stored(-amount))
	if err != nil {
		return nil, err
	}
	b.Rows = append(b.Rows, entry)
	return &entry, nil
}

// paysIn reports whether a month has a payment besides the given ones.
func (b *Book) paysIn(month string, besides []domain.Transaction) bool {
	return slices.ContainsFunc(b.Rows, func(row domain.Transaction) bool {
		return MonthOf(row.Date) == month && b.IsPayment(&row) &&
			!slices.ContainsFunc(besides, func(other domain.Transaction) bool { return other.ID == row.ID })
	})
}

// markPersonShare notes on a booked entry whose amount somebody edited that a person decided it.
func (b *Book) markPersonShare(c Change) []Booked {
	if c.Before == nil || c.Before.Amount == c.After.Amount || c.After.ShareSource == domain.ShareByPerson {
		return nil
	}
	updated := *c.After
	updated.ShareSource = domain.ShareByPerson
	if i := b.Find(updated.ID); i >= 0 {
		b.Rows[i] = updated
	}
	return []Booked{{Change: Change{c.After, &updated}}}
}

// askedForEstimate reports whether a change gives an entry that a person corrected back to the app.
func askedForEstimate(c Change) bool {
	return c.Before != nil && c.Before.ShareSource == domain.ShareByPerson && c.After.ShareSource == domain.ShareByApp
}

// AffectsShares reports whether a change can alter interest or escrow amounts. One that touches
// neither amount, calendar day, account, transfer or checkpoint status nor share source does not.
func AffectsShares(c Change) bool {
	if c.Before == nil || c.After == nil {
		return true
	}
	return c.Before.Amount != c.After.Amount ||
		!dateutil.CalendarDayUTC(c.Before.Date).Equal(dateutil.CalendarDayUTC(c.After.Date)) ||
		c.Before.AccountID != c.After.AccountID ||
		c.Before.IsTransfer() != c.After.IsTransfer() ||
		c.Before.IsBalanceCheckpoint() != c.After.IsBalanceCheckpoint() ||
		c.Before.ShareSource != c.After.ShareSource
}

// PreviewAdded returns the entries of an account as they are once added is saved next to existing:
// with the interest and escrow that saving books, and the later entries that it works out anew. For
// an account that is no loan with installments those are just existing and added. home is the household whose bills pay
// the loan (Book.AskedBy), or nil.
func PreviewAdded(account domain.Account, existing, added []domain.Transaction, now time.Time, home *Household) ([]domain.Transaction, error) {
	return previewAdded(account, existing, added, now, home, home)
}

// previewAdded is PreviewAdded for a payment that changes the bills as well: was is the household before it.
func previewAdded(account domain.Account, existing, added []domain.Transaction, now time.Time, was, home *Household) ([]domain.Transaction, error) {
	rows, _, err := previewAddedWithPlan(account, existing, added, now, was, home, nil)
	return rows, err
}

// previewAddedWithPlan runs previewAdded reusing an already-computed beforePlan when provided, and
// returns the resulting book's final duePlan (when due-date interest ran) so callers avoid
// recomputing Payments.allocate.
func previewAddedWithPlan(account domain.Account, existing, added []domain.Transaction, now time.Time, was, home *Household, beforePlan *duePlan) ([]domain.Transaction, *duePlan, error) {
	if !account.IsInstallment() || len(added) == 0 {
		return slices.Concat(existing, added), nil, nil
	}
	wasBook := newReadBook(account, existing, now).AskedBy(was)
	// Copy only the loan's own entries once into b.Rows, appending added's matching rows.
	ownRows := make([]domain.Transaction, 0, len(wasBook.Rows)+len(added))
	ownRows = append(ownRows, wasBook.Rows...)
	var changes []Change
	otherIDs := wasBook.otherIDs
	clonedOther := false
	for i := range added {
		if added[i].AccountID == account.ID {
			ownRows = append(ownRows, added[i])
			row := added[i]
			changes = append(changes, Change{After: &row})
		} else if IsShare(account.ID, added[i].ID) {
			if !clonedOther {
				otherIDs = maps.Clone(otherIDs)
				if otherIDs == nil {
					otherIDs = map[string]bool{}
				}
				clonedOther = true
			}
			otherIDs[added[i].ID] = true
		}
	}
	b := &Book{
		Account: account, Rows: ownRows, Confirmed: wasBook.Confirmed,
		confirmations: wasBook.confirmations, convention: wasBook.convention, home: home,
		otherIDs: otherIDs,
	}
	var afterPlan *duePlan
	scope := Scope{Was: wasBook, wasPlan: beforePlan, outPlan: &afterPlan}
	if err := b.FollowAll(changes, scope, nil); err != nil {
		return nil, nil, err
	}
	return b.Rows, afterPlan, nil
}
