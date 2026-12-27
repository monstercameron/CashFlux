// SPDX-License-Identifier: MIT

package loans

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/debtsign"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/payoff"
	"github.com/monstercameron/CashFlux/internal/repay"
)

const (
	mostPercent = 100
	sharedOnly  = "none" // the member of a view that shows only what is shared
)

type service struct{ k *kernel.Kernel }

var _ API = service{}

// New returns the loans area on k.
func New(k *kernel.Kernel) API { return service{k} }

func (s service) Page(ctx context.Context, view View) (Page, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (Page, error) {
		b, err := s.read(r)
		if err != nil {
			return Page{}, err
		}
		return b.page(view)
	})
}

func (s service) Form(ctx context.Context, accountID string) (Form, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (Form, error) {
		account, err := requireLoan(r, accountID)
		if err != nil {
			return Form{}, err
		}
		all, err := kernel.List(r, kernel.Transactions)
		if err != nil {
			return Form{}, err
		}
		today := s.k.Today()
		out := Form{
			Name: account.Name, Currency: account.Currency, Today: today,
			HasBookedInterest: hasBookedInterest(account.ID, all),
			Mortgage:          account.Type == domain.TypeMortgage,
			CanEdit:           s.k.Allows(kernel.EditRecords),
		}
		out.AccountID = account.ID
		if out.Rate, err = rateOf(account, today); err != nil {
			return Form{}, err
		}
		if !account.MinPayment.IsZero() {
			payment := account.MinPayment
			out.Payment = &payment
		}
		if account.PaymentIncludes != nil {
			part := *account.PaymentIncludes
			out.Includes = &part
		}
		if day := account.DueDayOfMonth; day > 0 {
			out.DueDay = &day
		}
		if count := account.TermMonths; count > 0 {
			out.Count = &count
		}
		if !account.OriginationDate.IsZero() {
			out.First = dateutil.CalendarDayUTC(account.OriginationDate)
		}
		out.Stamp, err = kernel.StampOf(r, kernel.Accounts, accountID)
		return out, err
	})
}

func (s service) PreviewTerms(ctx context.Context, terms Terms) (TermsPreview, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (TermsPreview, error) {
		account, err := requireLoan(r, terms.AccountID)
		if err != nil {
			return TermsPreview{}, err
		}
		all, err := kernel.List(r, kernel.Transactions)
		if err != nil {
			return TermsPreview{}, err
		}
		today := s.k.Today()
		hasBooked := hasBookedInterest(account.ID, all)
		if hasBooked && terms.RateKind == RateUnchosen && terms.rateDiffers(account, today) {
			return TermsPreview{NeedsRateChoice: true, OwedChange: money.Zero(account.Currency)}, nil
		}
		updated := account
		changed, err := terms.apply(&updated, today, hasBooked)
		if err != nil || !changed {
			return TermsPreview{OwedChange: money.Zero(account.Currency)}, err
		}
		months, delta, err := previewTermsChange(account, updated, all, s.k.Now())
		return TermsPreview{Months: months, OwedChange: money.New(delta, account.Currency)}, err
	})
}

func (s service) SetTerms(ctx context.Context, edit Edit) (kernel.Receipt, error) {
	return s.k.Do(ctx, kernel.Command{Name: "loans.setTerms", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		account, err := requireLoan(tx, edit.AccountID)
		if err != nil {
			return err
		}
		all, err := kernel.List(tx, kernel.Transactions)
		if err != nil {
			return err
		}
		changed, err := edit.apply(&account, dateutil.CalendarDayUTC(tx.Now()), hasBookedInterest(account.ID, all))
		if err != nil || !changed {
			return err
		}
		if _, err := kernel.RequireStamp(tx, kernel.Accounts, edit.AccountID, edit.Stamp); err != nil {
			return err
		}
		return kernel.Put(tx, kernel.Accounts, account)
	}})
}

func (s service) UseEstimate(ctx context.Context, accountID string, month time.Time) (kernel.Receipt, error) {
	return s.k.Do(ctx, kernel.Command{Name: "loans.useEstimate", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		account, err := requireLoan(tx, accountID)
		if err != nil || month.IsZero() {
			return err
		}
		id := repay.ShareID(repay.InterestPrefix, account.ID, month)
		entry, found, err := kernel.Get(tx, kernel.Transactions, id)
		if err != nil {
			return err
		}
		if found {
			if entry.Cleared || entry.IsTransfer() || entry.ShareSource != domain.ShareByPerson {
				return nil
			}
			all, err := kernel.List(tx, kernel.Transactions)
			if err != nil {
				return err
			}
			b := book{repay.NewBook(account, all, tx.Now())}
			if _, ok := b.representative(interestShare, repay.MonthOf(month)); !ok {
				_, err := kernel.Delete(tx, kernel.Transactions, entry.ID)
				return err
			}
			entry.ShareSource = domain.ShareByApp
			return kernel.Put(tx, kernel.Transactions, entry)
		}
		all, err := kernel.List(tx, kernel.Transactions)
		if err != nil {
			return err
		}
		b := book{repay.NewBook(account, all, tx.Now())}
		payment, ok := b.representative(interestShare, repay.MonthOf(month))
		if !ok || dateutil.CalendarDayUTC(payment.Date).Before(b.Confirmed) {
			return nil
		}
		amount, err := b.Interest(payment)
		if err != nil || amount <= 0 || b.Charged(payment.Date, -amount) {
			return err
		}
		created := domain.Transaction{
			ID: id, AccountID: account.ID, Date: payment.Date, Desc: interestShare.desc,
			CategoryID: b.category(interestShare), MemberIDs: slices.Clone(payment.MemberIDs),
			Amount: b.Stored(-amount),
		}
		created = debtsign.Mark(created, nil, account)
		if err := kernel.Create(tx, kernel.Transactions, created); err != nil {
			return err
		}
		tx.Notify(interestShare.notice, account.Name, money.New(amount, account.Currency))
		return nil
	}})
}

// requireLoan returns a loan in use.
func requireLoan(r kernel.Reader, id string) (domain.Account, error) {
	account, err := kernel.Require(r, kernel.Accounts, id)
	if err == nil && (account.Archived || !account.IsInstallment()) {
		return domain.Account{}, kernel.ErrNotFound
	}
	return account, err
}

// rateDiffers reports whether t.Rate specifies a valid rate different from the loan's current rate.
func (t Terms) rateDiffers(account domain.Account, today time.Time) bool {
	oldAPR, hasOld := account.RateAPROn(today)
	if t.Rate == nil {
		return hasOld
	}
	apr, ok := repay.Percent(*t.Rate, mostPercent)
	if !ok {
		return false
	}
	return !hasOld || apr != oldAPR
}

// apply writes the terms into an account and reports whether that changes anything.
func (t Terms) apply(account *domain.Account, today time.Time, hasBooked bool) (bool, error) {
	var problems kernel.Problems
	own := func(field string, amount *money.Money) bool {
		if amount.Currency != account.Currency {
			problems.Add(field, ProblemCurrency, account.Currency)
			return false
		}
		return true
	}
	var rate *float64 // float: the form in which an account stores a rate
	if t.Rate != nil {
		apr, ok := repay.Percent(*t.Rate, mostPercent)
		if !ok {
			problems.Add("rate", ProblemRate)
		}
		rate = &apr
	}
	oldAPR, hasOld := account.RateAPROn(today)
	rateChanged := (rate == nil) != !hasOld || (rate != nil && hasOld && *rate != oldAPR)
	if !rateChanged && len(account.RateHistory) > 0 {
		if t.RateKind == RateChanged && rate != nil && !t.RateFrom.IsZero() {
			_, _, rateChanged = domain.FirstRateDiffDay(*account, account.WithRateChange(*rate, day(t.RateFrom)))
		} else if t.RateKind == RateWasWrong {
			_, _, rateChanged = domain.FirstRateDiffDay(*account, account.WithCorrectedRate(rate))
		}
	}
	if rateChanged && hasBooked {
		switch t.RateKind {
		case RateWasWrong:
		case RateChanged:
			if rate == nil {
				problems.Add("rate", ProblemRate)
			}
		default:
			problems.Add("rateKind", ProblemRateKind)
		}
	}
	payment := money.Money{}
	if t.Payment != nil {
		if payment = *t.Payment; own("payment", t.Payment) {
			if payment.Amount <= 0 {
				problems.Add("payment", ProblemPayment)
			} else if payment.ExceedsMax() {
				problems.Add("payment", ProblemTooLarge)
			}
		}
	}
	if t.Includes != nil && own("includes", t.Includes) {
		switch {
		case t.Includes.Amount < 0:
			problems.Add("includes", ProblemIncludes)
		case t.Includes.ExceedsMax():
			problems.Add("includes", ProblemTooLarge)
		case t.Includes.Amount >= payment.Amount:
			problems.Add("includes", ProblemIncludes)
		}
	}
	due := inRange(t.DueDay, 31, "dueDay", ProblemDueDay, &problems)
	count := inRange(t.Count, payoff.MaxPaymentMonths, "count", ProblemCount, &problems)
	if err := problems.Err(); err != nil {
		return false, err
	}
	return t.writeTo(account, rate, rateChanged, today, payment, due, count), nil
}

func (t Terms) writeTo(account *domain.Account, rate *float64, rateChanged bool, today time.Time, payment money.Money, due, count int) bool { // float: account rate storage
	changed := false
	if rateChanged {
		if t.RateKind == RateChanged && rate != nil {
			from := day(t.RateFrom)
			if from.IsZero() {
				from = today
			}
			*account = account.WithRateChange(*rate, from)
		} else {
			*account = account.WithCorrectedRate(rate)
		}
		changed = true
	}
	if payment != account.MinPayment && !(payment.IsZero() && account.MinPayment.IsZero()) {
		account.MinPayment, changed = payment, true
	}
	if !equal(t.Includes, account.PaymentIncludes) {
		account.PaymentIncludes, changed = t.Includes, true
	}
	if due != account.DueDayOfMonth || count != account.TermMonths {
		account.DueDayOfMonth, account.TermMonths, changed = due, count, true
	}
	if first := day(t.First); !first.Equal(day(account.OriginationDate)) {
		account.OriginationDate, changed = first, true
	}
	return changed
}

func inRange(value *int, most int, field, code string, problems *kernel.Problems) int {
	if value == nil {
		return 0
	}
	if *value < 1 || *value > most {
		problems.Add(field, code)
	}
	return *value
}

func equal[T comparable](x, y *T) bool { return x == y || x != nil && y != nil && *x == *y }

// books is what every answer of this area is worked out from.
type books struct {
	*kernelread.Debts
	members []domain.Member
	lenders map[string]string
	canEdit bool
}

func (s service) read(r kernel.Reader) (*books, error) {
	debts, err := kernelread.ReadDebts(r, s.k.Now())
	if err != nil {
		return nil, err
	}
	b := &books{Debts: debts, lenders: map[string]string{}, canEdit: s.k.Allows(kernel.EditRecords)}
	if b.members, err = kernel.List(r, kernel.Members); err != nil {
		return nil, err
	}
	institutions, err := kernel.List(r, kernel.Institutions)
	for _, i := range institutions {
		b.lenders[i.ID] = i.CleanName()
	}
	return b, err
}

// lender is the name of the institution of a loan.
func (b *books) lender(account domain.Account) string {
	return cmp.Or(b.lenders[account.InstitutionID], strings.TrimSpace(account.Institution), strings.TrimSpace(account.Lender))
}

// shows reports whether a view that is limited to a member has a loan in its list.
func shows(memberID string, account domain.Account) bool {
	return memberID == "" || account.IsShared() || memberID != sharedOnly && account.OwnerID == memberID
}

func (b *books) find(accountID string) (domain.Account, bool) {
	i := slices.IndexFunc(b.InUse, func(a domain.Account) bool { return a.ID == accountID && a.IsInstallment() })
	if i < 0 {
		return domain.Account{}, false
	}
	return b.InUse[i], true
}
