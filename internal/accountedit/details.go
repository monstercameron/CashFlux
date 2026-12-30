// SPDX-License-Identifier: MIT

package accountedit

import (
	"math"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountkind"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/engineenv"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Details is everything about an account that a person can change on a form. Which of the debt and
// asset figures count depends on the class of the account; the others are dropped.
type Details struct {
	Name     string
	Type     domain.AccountType
	OwnerID  string
	Currency string
	// Opening is the balance before the first transaction, as the account stores it.
	Opening money.Money
	// CountsAsDebt makes an account of the type "other" a debt.
	CountsAsDebt bool
	// Shares is who owns which percentage, or nil when the account is not split.
	Shares map[string]int

	Institution       string
	InstitutionID     string
	Notes             string
	BeneficiaryNote   string
	VarName           string
	ExcludeNetWorth   bool
	RevalueDays       int
	FreshnessExempt   bool
	FreshnessSnoozeTo time.Time

	CreditLimit money.Money
	MinPayment  money.Money
	// APR is the yearly rate of a debt in percent, or nil when it is not known.
	APR          *float64
	DueDay       int
	StatementDay int
	Lender       string

	ExpectedReturn float64
	APY            float64
	Liquidity      int
	Stability      int
	LockUntil      time.Time
}

// DetailsOfOn returns what the form for an account starts with on today, reading the effective
// interest rate on today rather than a future dated rate change.
func DetailsOfOn(a domain.Account, today time.Time) Details {
	d := Details{
		Name: a.Name, Type: a.Type, OwnerID: a.OwnerID, Currency: a.Currency, Opening: a.OpeningBalance,
		CountsAsDebt: CountsAsDebt(a.Type, a.Class), Institution: a.Institution, InstitutionID: a.InstitutionID,
		Notes: a.Notes, BeneficiaryNote: a.BeneficiaryNote, VarName: a.VarName, ExcludeNetWorth: a.ExcludeFromNetWorth,
		RevalueDays: a.RevalueDays, FreshnessExempt: a.FreshnessExempt, FreshnessSnoozeTo: a.FreshnessSnoozeUntil,
		CreditLimit: a.CreditLimit, MinPayment: a.MinPayment, DueDay: a.DueDayOfMonth, StatementDay: a.StatementDay,
		Lender: a.Lender, ExpectedReturn: a.ExpectedReturnAPR, APY: a.APY, Liquidity: a.LiquidityScore,
		Stability: a.StabilityScore, LockUntil: a.LockUntil,
	}
	if len(a.OwnershipShares) > 0 {
		d.Shares = sharesOf(a.OwnershipShares, nil)
	}
	if rate, known := a.RateAPROn(today); known {
		d.APR = &rate
	}
	return d
}

// Class is the class the account gets.
func (d Details) Class() domain.AccountClass { return ClassOf(d.Type, d.CountsAsDebt) }

// Apply writes the entered fields onto base and returns the result. base supplies the fields the form
// does not own (the ID, the custom values and the as-of date). When there are issues, the returned
// account is not meant to be saved.
func Apply(base domain.Account, f Fields) (domain.Account, []Issue) {
	details, unread := f.read()
	account, issues := details.Account(base, f.MemberIDs)
	// A field that could not be read is reported once, as such.
	issues = slices.DeleteFunc(issues, func(is Issue) bool {
		return slices.ContainsFunc(unread, func(u Issue) bool { return u.Field == is.Field })
	})
	issues = append(unread, issues...)
	slices.SortStableFunc(issues, func(a, b Issue) int {
		return slices.Index(fieldOrder, a.Field) - slices.Index(fieldOrder, b.Field)
	})
	return account, issues
}

// fieldOrder is the order in which issues are reported: the order of the form.
var fieldOrder = []Field{
	FieldName, FieldCurrency, FieldOpening, FieldVarName, FieldOwner, FieldType, FieldSnoozeUntil, FieldRevalueDays,
	FieldCreditLimit, FieldAPR, FieldMinPayment, FieldDueDay, FieldStatementDay,
	FieldExpectedRet, FieldAPY, FieldLiquidity, FieldStability, FieldLockUntil, FieldOwnerShares,
}

// read turns the text of the form into values, and names the fields that cannot be read. The
// figures that do not apply to the class of the account are not looked at.
func (f Fields) read() (Details, []Issue) {
	var issues []Issue
	bad := func(field Field, reason Reason) { issues = append(issues, Issue{Field: field, Reason: reason}) }
	cur := strings.ToUpper(strings.TrimSpace(f.Currency))
	amount := func(field Field, raw string) money.Money {
		value, ok := parseMoney(raw, cur, f.TwoDecimals)
		if !ok {
			bad(field, Invalid)
		}
		return value
	}
	number := func(field Field, raw string, reason Reason) int {
		value, ok := parseInt(raw)
		if !ok {
			bad(field, reason)
		}
		return value
	}
	percent := func(field Field, raw string) float64 {
		value, ok := parseFloat(raw)
		if !ok {
			bad(field, Invalid)
		}
		return value
	}
	day := func(field Field, raw string) time.Time {
		value, ok := parseDate(raw)
		if !ok {
			bad(field, Invalid)
		}
		return value
	}

	d := Details{
		Name: f.Name, Type: domain.AccountType(f.Type), OwnerID: f.Owner, Currency: f.Currency,
		Opening: amount(FieldOpening, f.Opening), CountsAsDebt: f.AsLiability, Shares: f.Shares,
		Institution: f.Institution, InstitutionID: f.InstitutionID, Notes: f.Notes, BeneficiaryNote: f.BeneficiaryNote,
		VarName: f.VarName, ExcludeNetWorth: f.ExcludeNetWorth, FreshnessExempt: f.FreshnessExempt,
		RevalueDays:       number(FieldRevalueDays, f.RevalueDays, Invalid),
		FreshnessSnoozeTo: day(FieldSnoozeUntil, f.SnoozeUntil),
		Lender:            f.Lender,
	}
	if d.Class() == domain.ClassLiability {
		d.CreditLimit = amount(FieldCreditLimit, f.CreditLimit)
		d.MinPayment = amount(FieldMinPayment, f.MinPayment)
		d.DueDay = number(FieldDueDay, f.DueDay, Range)
		d.StatementDay = number(FieldStatementDay, f.StatementDay, Range)
		switch rate, state := parseRate(f.APR); state {
		case rateInvalid:
			bad(FieldAPR, Invalid)
		case rateSet:
			d.APR = &rate
		}
		return d, issues
	}
	d.ExpectedReturn = percent(FieldExpectedRet, f.ExpectedReturn)
	d.APY = percent(FieldAPY, f.APY)
	d.Liquidity = number(FieldLiquidity, f.Liquidity, Range)
	d.Stability = number(FieldStability, f.Stability, Range)
	d.LockUntil = day(FieldLockUntil, f.LockUntil)
	return d, issues
}

// Account writes the details onto base and returns the result, with everything that is wrong. base
// supplies what the form does not own. A type, currency or owner that base already had is not
// checked again, so an account saved before a rule existed can still be edited.
//
// memberIDs lists the members that exist. When it is not nil, another owner is refused, shares for
// anyone else are dropped, and an account keeps its shares while there are too few members to split
// it. A nil list skips all three.
func (d Details) Account(base domain.Account, memberIDs []string) (domain.Account, []Issue) {
	var issues []Issue
	add := func(field Field, reason Reason) { issues = append(issues, Issue{Field: field, Reason: reason}) }

	a := base
	a.Name = strings.TrimSpace(d.Name)
	if a.Name == "" {
		add(FieldName, Required)
	}
	a.Currency = strings.ToUpper(strings.TrimSpace(d.Currency))
	switch {
	case a.Currency == "":
		add(FieldCurrency, Required)
	case a.Currency != strings.ToUpper(strings.TrimSpace(base.Currency)) && !isCurrencyCode(a.Currency):
		add(FieldCurrency, Invalid)
	}
	var ok bool
	if a.OpeningBalance, ok = inCurrency(d.Opening, a.Currency); !ok {
		add(FieldOpening, Invalid)
	}
	a.VarName = strings.TrimSpace(d.VarName)
	if a.VarName != "" && engineenv.AccountVarSlug(a.VarName) == "" {
		add(FieldVarName, Invalid)
	}
	if memberIDs != nil && d.OwnerID != base.OwnerID && d.OwnerID != domain.GroupOwnerID && !contains(memberIDs, d.OwnerID) {
		add(FieldOwner, Invalid)
	}
	a.OwnerID = d.OwnerID
	a.Scope = domain.ScopeIndividual
	if d.OwnerID == domain.GroupOwnerID {
		a.Scope = domain.ScopeShared
	}
	if !d.Type.Valid() && (d.Type == "" || d.Type != base.Type) {
		add(FieldType, Invalid)
	}
	a.Type, a.Class = d.Type, d.Class()
	a.ExcludeFromNetWorth = d.ExcludeNetWorth
	a.Notes = strings.TrimSpace(d.Notes)
	a.BeneficiaryNote = strings.TrimSpace(d.BeneficiaryNote)
	a.FreshnessExempt, a.FreshnessSnoozeUntil = d.FreshnessExempt, d.FreshnessSnoozeTo
	if a.RevalueDays = d.RevalueDays; d.RevalueDays < 0 || d.RevalueDays > maxRevalueDays {
		add(FieldRevalueDays, Range)
	}
	d.writeInstitution(&a, base)
	d.writeDebt(&a, base, add)
	d.writeAsset(&a, add)

	if is, ok := d.writeShares(&a, base, memberIDs); !ok {
		issues = append(issues, is)
	}
	return a, issues
}

// writeInstitution names where the account is held. A lender that is entered stands in for a missing institution.
// One that was there before does not: whoever changes a rate has said nothing about the bank.
func (d Details) writeInstitution(a *domain.Account, base domain.Account) {
	a.InstitutionID = strings.TrimSpace(d.InstitutionID)
	a.Institution = strings.TrimSpace(d.Institution)
	if a.InstitutionID != "" {
		return
	}
	if lender := strings.TrimSpace(d.Lender); a.Institution == "" && a.Class == domain.ClassLiability && lender != strings.TrimSpace(base.Lender) {
		a.Institution = lender
	}
	a.Institution = titleCase(a.Institution)
}

// writeDebt writes the figures of a debt, or clears them on an asset. Payments that base had before stay as
// long as it is the same kind of debt in the same currency.
func (d Details) writeDebt(a *domain.Account, base domain.Account, add func(Field, Reason)) {
	*a = a.WithCorrectedRate(nil)
	a.CreditLimit, a.MinPayment = money.Money{}, money.Money{}
	a.DueDayOfMonth, a.StatementDay, a.Lender = 0, 0, ""
	if a.Class != domain.ClassLiability {
		a.LiabilitySign = ""
		a.PaymentIncludes, a.PastPayments, a.PastConfirmed = nil, nil, nil
		a.TermMonths, a.OriginationDate = 0, time.Time{}
		a.IncludeInPayoff = nil
		return
	}
	if !a.IsInstallment() {
		a.PaymentIncludes = nil
		a.TermMonths, a.OriginationDate = 0, time.Time{}
	}
	if !a.SameDebt(base) {
		a.PastPayments, a.PastConfirmed = nil, nil
	}
	positive := func(field Field, value money.Money) money.Money {
		value, ok := inCurrency(value, a.Currency)
		switch {
		case !ok:
			add(field, Invalid)
		case value.Amount < 0:
			add(field, Range)
		case value.Amount > 0:
			return value
		}
		return money.Money{}
	}
	a.CreditLimit = positive(FieldCreditLimit, d.CreditLimit)
	if accountkind.OfType(a.Type) != accountkind.Cards {
		a.CreditLimit = money.Money{}
	}
	a.MinPayment = positive(FieldMinPayment, d.MinPayment)
	if a.PaymentIncludes != nil && a.PaymentIncludes.Currency != a.Currency {
		a.PaymentIncludes = nil
	}
	if a.PaymentIncludes != nil && a.PaymentIncludes.IsPositive() && a.MinPayment.Amount <= a.PaymentIncludes.Amount {
		add(FieldMinPayment, Invalid)
	}
	if d.APR != nil {
		if within(*d.APR, 0, maxRatePercent) {
			*a = a.WithCorrectedRate(d.APR)
		} else {
			add(FieldAPR, Range)
		}
	}
	if a.DueDayOfMonth = d.DueDay; d.DueDay < 0 || d.DueDay > maxDueDay {
		add(FieldDueDay, Range)
	}
	if a.StatementDay = d.StatementDay; d.StatementDay < 0 || d.StatementDay > maxStatementDay {
		add(FieldStatementDay, Range)
	}
	a.Lender = strings.TrimSpace(d.Lender)
}

// writeAsset writes the figures of an asset, or clears them on a debt.
func (d Details) writeAsset(a *domain.Account, add func(Field, Reason)) {
	a.ExpectedReturnAPR, a.APY = 0, 0
	a.LiquidityScore, a.StabilityScore = 0, 0
	a.LockUntil = time.Time{}
	if a.Class == domain.ClassLiability {
		a.MonthlySavings = money.Money{}
		return
	}
	if a.ExpectedReturnAPR = d.ExpectedReturn; !within(d.ExpectedReturn, minReturnPercent, maxRatePercent) {
		add(FieldExpectedRet, Range)
	}
	if a.APY = d.APY; !within(d.APY, 0, maxRatePercent) {
		add(FieldAPY, Range)
	}
	if a.LiquidityScore = d.Liquidity; d.Liquidity < 0 || d.Liquidity > maxScore {
		add(FieldLiquidity, Range)
	}
	if a.StabilityScore = d.Stability; d.Stability < 0 || d.Stability > maxScore {
		add(FieldStability, Range)
	}
	if IsLockable(a.Type) {
		a.LockUntil = d.LockUntil
	}
}

// writeShares writes who owns how much. ok is false when the split does not add up.
func (d Details) writeShares(a *domain.Account, base domain.Account, memberIDs []string) (issue Issue, ok bool) {
	if memberIDs != nil && !SplitAvailable(len(memberIDs)) {
		a.OwnershipShares = nil
		if len(base.OwnershipShares) > 0 {
			a.OwnershipShares = sharesOf(base.OwnershipShares, nil)
		}
		return Issue{}, true
	}
	a.OwnershipShares = nil
	if d.Shares == nil {
		return Issue{}, true
	}
	shares := sharesOf(d.Shares, memberIDs)
	a.OwnershipShares = shares
	if sharesOutOfRange(shares) {
		return Issue{Field: FieldOwnerShares, Reason: Range}, false
	}
	if sum := sumShares(shares); sum != ownershipTotalShares {
		return Issue{Field: FieldOwnerShares, Reason: Total, Sum: sum}, false
	}
	return Issue{}, true
}

// within reports whether a percentage lies between two bounds. What is not a number does not.
func within(v, lo, hi float64) bool { return !math.IsNaN(v) && v >= lo && v <= hi }

// inCurrency gives an amount without a currency the one of the account. An amount in another
// currency is not usable.
func inCurrency(value money.Money, cur string) (money.Money, bool) {
	if value.Currency == "" || value.Currency == cur {
		return money.New(value.Amount, cur), true
	}
	return money.New(0, cur), value.Amount == 0
}
