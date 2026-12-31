// SPDX-License-Identifier: MIT

package accounts

import (
	"cmp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
)

func buildBillMoveForm(r kernel.Reader, account domain.Account, stamp kernel.Stamp, today time.Time, canMove bool) (BillMoveForm, error) {
	settings, err := kernel.Settings(r)
	if err != nil {
		return BillMoveForm{}, err
	}
	allAccounts, err := kernel.List(r, kernel.Accounts)
	if err != nil {
		return BillMoveForm{}, err
	}
	allCategories, err := kernel.List(r, kernel.Categories)
	if err != nil {
		return BillMoveForm{}, err
	}
	links, err := kernel.List(r, kernel.TxnLinks)
	if err != nil {
		return BillMoveForm{}, err
	}
	eligibleAccounts, accountChoices := billAccountChoices(allAccounts, account.Currency)
	expenseCats, categoryChoices := billCategoryChoices(allCategories)

	legacy, err := scanLegacyAccountTxns(r, account, expenseCats, links)
	if err != nil {
		return BillMoveForm{}, err
	}
	fundingPay, err := findLatestCategoryPayment(r, account.ID, legacy.categoryID, expenseCats[legacy.categoryID].Name, account.Currency, eligibleAccounts, links, legacy)
	if err != nil {
		return BillMoveForm{}, err
	}
	paidFromID, amount, nextDue, dueDay := inferBillDefaults(
		account, settings.DefaultAccountID, eligibleAccounts, accountChoices, legacy.payment, fundingPay, today,
	)
	return BillMoveForm{
		CanMove:      canMove,
		AccountName:  account.Name,
		Currency:     account.Currency,
		HistoryCount: legacy.count,
		Accounts:     accountChoices,
		Categories:   categoryChoices,
		Draft: BillMove{
			AccountID:  account.ID,
			Stamp:      stamp,
			Label:      account.Name,
			Provider:   cmp.Or(account.Institution, account.Lender),
			Amount:     amount,
			Cadence:    domain.CadenceMonthly,
			NextDue:    nextDue,
			DueDay:     dueDay,
			PaidFromID: paidFromID,
			CategoryID: legacy.categoryID,
		},
	}, nil
}

type inferredPayment struct {
	accountID string
	amount    money.Money
	date      time.Time
	id        string
	found     bool
}

func (p inferredPayment) newerThan(other inferredPayment) bool {
	if !other.found {
		return p.found
	}
	if !p.found {
		return false
	}
	d1, d2 := dateutil.CalendarDayUTC(p.date), dateutil.CalendarDayUTC(other.date)
	if !d1.Equal(d2) {
		return d1.After(d2)
	}
	return p.id > other.id
}

type legacyHistory struct {
	count      int
	categoryID string
	payment    inferredPayment
	targets    []string
	merchants  []string
}

func eligibleBillPayment(t domain.Transaction, cur string, links []domain.TxnLink) bool {
	return !t.IsBalanceCheckpoint() && !t.OnlyCorrects() && !t.ExcludeFromReports &&
		!t.IsTransfer() && !t.IsMoneyBack() && !domain.IsRefund(links, t.ID) &&
		t.Amount.IsNegative() && strings.EqualFold(t.Amount.Currency, cur)
}

func billMerchantLabel(t domain.Transaction) string {
	return cmp.Or(strings.TrimSpace(t.Payee), strings.TrimSpace(t.Desc))
}

func normalizeBillLabel(s string) string {
	return strings.ToLower(strings.Join(strings.Fields(s), " "))
}

func billMerchantMatches(label, target string) bool {
	a, b := normalizeBillLabel(label), normalizeBillLabel(target)
	if a == "" || b == "" {
		return false
	}
	if a == b {
		return true
	}
	return utf8.RuneCountInString(a) >= 3 && utf8.RuneCountInString(b) >= 3 &&
		(strings.Contains(a, b) || strings.Contains(b, a))
}

func matchesAnyBillMerchant(label string, targets []string) bool {
	for _, target := range targets {
		if billMerchantMatches(label, target) {
			return true
		}
	}
	return false
}

func billAccountChoices(all []domain.Account, cur string) (map[string]domain.Account, []BillAccountChoice) {
	eligible := map[string]domain.Account{}
	var choices []BillAccountChoice
	for _, a := range all {
		if !isBillFundingAccount(a, cur) {
			continue
		}
		eligible[a.ID] = a
		choices = append(choices, BillAccountChoice{ID: a.ID, Name: a.Name, Currency: a.Currency})
	}
	slices.SortStableFunc(choices, func(a, b BillAccountChoice) int {
		return cmp.Or(compareNames(a.Name, b.Name), cmp.Compare(a.ID, b.ID))
	})
	return eligible, choices
}

func billCategoryChoices(all []domain.Category) (map[string]domain.Category, []BillCategoryChoice) {
	byID := make(map[string]domain.Category, len(all))
	expense := make(map[string]domain.Category, len(all))
	counts := make(map[string]int, len(all))
	for _, c := range all {
		byID[c.ID] = c
		if c.Kind != domain.KindExpense {
			continue
		}
		expense[c.ID] = c
		counts[strings.ToLower(strings.TrimSpace(c.Name))]++
	}
	choices := make([]BillCategoryChoice, 0, len(expense))
	for _, c := range expense {
		name := c.Name
		if counts[strings.ToLower(strings.TrimSpace(c.Name))] > 1 && c.ParentID != "" {
			if parent, ok := byID[c.ParentID]; ok && strings.TrimSpace(parent.Name) != "" {
				name = parent.Name + " / " + c.Name
			}
		}
		choices = append(choices, BillCategoryChoice{ID: c.ID, Name: name})
	}
	slices.SortStableFunc(choices, func(a, b BillCategoryChoice) int {
		return cmp.Or(compareNames(a.Name, b.Name), cmp.Compare(a.ID, b.ID))
	})
	return expense, choices
}

func scanLegacyAccountTxns(r kernel.Reader, account domain.Account, expenseCats map[string]domain.Category, links []domain.TxnLink) (legacyHistory, error) {
	out := legacyHistory{targets: legacyMerchantSeeds(account)}
	seen := make(map[string]struct{}, len(out.targets))
	for _, target := range out.targets {
		seen[normalizeBillLabel(target)] = struct{}{}
	}
	var latestCat inferredPayment
	err := kernel.EachRef(r, kernel.Transactions, func(t *domain.Transaction) error {
		if t.AccountID != account.ID || t.IsBalanceCheckpoint() || t.OnlyCorrects() {
			return nil
		}
		out.count++
		if !eligibleBillPayment(*t, account.Currency, links) {
			return nil
		}
		if merchant := billMerchantLabel(*t); merchant != "" {
			if norm := normalizeBillLabel(merchant); norm != "" {
				if !slices.Contains(out.merchants, norm) {
					out.merchants = append(out.merchants, norm)
				}
				if _, ok := seen[norm]; !ok {
					seen[norm] = struct{}{}
					out.targets = append(out.targets, merchant)
				}
			}
		}
		if _, ok := expenseCats[t.CategoryID]; ok {
			cand := inferredPayment{id: t.ID, date: t.Date, accountID: t.CategoryID, found: true}
			if cand.newerThan(latestCat) {
				latestCat = cand
			}
		}
		if abs, err := t.Amount.AbsChecked(); err == nil && abs.IsPositive() {
			cand := inferredPayment{accountID: t.AccountID, amount: abs, date: t.Date, id: t.ID, found: true}
			if cand.newerThan(out.payment) {
				out.payment = cand
			}
		}
		return nil
	})
	out.categoryID = latestCat.accountID
	return out, err
}

func legacyMerchantSeeds(account domain.Account) []string {
	var out []string
	for _, raw := range []string{account.Name, account.Institution, account.Lender} {
		if s := strings.TrimSpace(raw); s != "" {
			out = append(out, s)
		}
	}
	return out
}

type fundingCandidate struct {
	payment  inferredPayment
	merchant string
}

func findLatestCategoryPayment(r kernel.Reader, legacyID, categoryID, catName, cur string, eligible map[string]domain.Account, links []domain.TxnLink, legacy legacyHistory) (inferredPayment, error) {
	if categoryID == "" || len(eligible) == 0 {
		return inferredPayment{}, nil
	}
	var candidates []fundingCandidate
	commonMerchant := ""
	singleMerchant, otherNonEligible := false, false
	err := kernel.EachRef(r, kernel.Transactions, func(t *domain.Transaction) error {
		if t.CategoryID != categoryID || !eligibleBillPayment(*t, cur, links) {
			return nil
		}
		if _, ok := eligible[t.AccountID]; !ok {
			if t.AccountID != legacyID {
				otherNonEligible = true
			}
			return nil
		}
		abs, err := t.Amount.AbsChecked()
		if err != nil || !abs.IsPositive() {
			return nil
		}
		merchant := billMerchantLabel(*t)
		norm := normalizeBillLabel(merchant)
		if len(candidates) == 0 {
			if norm != "" {
				commonMerchant, singleMerchant = norm, true
			}
		} else if norm == "" || norm != commonMerchant {
			singleMerchant = false
		}
		candidates = append(candidates, fundingCandidate{
			payment:  inferredPayment{accountID: t.AccountID, amount: abs, date: t.Date, id: t.ID, found: true},
			merchant: merchant,
		})
		return nil
	})
	if err != nil {
		return inferredPayment{}, err
	}
	dedicated := singleMerchant && !otherNonEligible && !legacyMerchantConflicts(commonMerchant, catName, legacy.merchants)
	targets := nonCategoryTargets(legacy.targets, catName)
	var latest inferredPayment
	for _, cand := range candidates {
		if !dedicated && !matchesAnyBillMerchant(cand.merchant, targets) {
			continue
		}
		if cand.payment.newerThan(latest) {
			latest = cand.payment
		}
	}
	return latest, nil
}

func nonCategoryTargets(targets []string, catName string) []string {
	normCat := normalizeBillLabel(catName)
	if normCat == "" {
		return targets
	}
	out := make([]string, 0, len(targets))
	for _, t := range targets {
		if normalizeBillLabel(t) == normCat {
			continue
		}
		out = append(out, t)
	}
	return out
}

func legacyMerchantConflicts(fundingMerchant, catName string, legacyMerchants []string) bool {
	normCat := normalizeBillLabel(catName)
	for _, m := range legacyMerchants {
		if m == "" || m == normCat {
			continue
		}
		if !billMerchantMatches(fundingMerchant, m) {
			return true
		}
	}
	return false
}

func inferBillDefaults(account domain.Account, defaultAccountID string, eligible map[string]domain.Account, choices []BillAccountChoice, legacyPay, fundingPay inferredPayment, today time.Time) (string, money.Money, time.Time, int) {
	paidFromID := ""
	switch {
	case fundingPay.found:
		paidFromID = fundingPay.accountID
	case defaultAccountID != "" && eligible[defaultAccountID].ID != "":
		paidFromID = defaultAccountID
	case len(choices) > 0:
		paidFromID = choices[0].ID
	}

	chosen := legacyPay
	if fundingPay.found && (!legacyPay.found || !dateutil.CalendarDayUTC(fundingPay.date).Before(dateutil.CalendarDayUTC(legacyPay.date))) {
		chosen = fundingPay
	}

	amount := money.Zero(account.Currency)
	switch {
	case chosen.found:
		amount = chosen.amount
	case account.MinPayment.IsPositive() && strings.EqualFold(account.MinPayment.Currency, account.Currency):
		amount = account.MinPayment
	}

	start, anchorDay := today, 0
	switch {
	case chosen.found && !chosen.date.IsZero():
		start = dateutil.CalendarDayUTC(chosen.date)
		anchorDay = start.Day()
	case account.DueDayOfMonth >= 1 && account.DueDayOfMonth <= 31:
		anchorDay = account.DueDayOfMonth
		last := monthDaysUTC(today.Year(), today.Month())
		start = time.Date(today.Year(), today.Month(), min(anchorDay, last), 0, 0, 0, 0, time.UTC)
	}
	nextDue, dueDay := advanceAnchoredMonthly(start, anchorDay, today)
	return paidFromID, amount, nextDue, dueDay
}

func advanceAnchoredMonthly(start time.Time, anchorDay int, today time.Time) (time.Time, int) {
	if dateutil.Mistyped(start) {
		return today, 0
	}
	if anchorDay == 0 {
		return start, 0
	}
	sched := domain.Recurring{Cadence: domain.CadenceMonthly, NextDue: start, DueDay: anchorDay}
	for sched.NextDue.Before(today) {
		sched = sched.Advance()
	}
	return sched.NextDue, clampedDueDay(domain.CadenceMonthly, sched.NextDue, sched.DueDay)
}

func monthDaysUTC(year int, month time.Month) int {
	return time.Date(year, month+1, 0, 0, 0, 0, 0, time.UTC).Day()
}

func clampedDueDay(cadence BillCadence, nextDue time.Time, anchorDay int) int {
	if cadence.Months() == 0 || anchorDay <= nextDue.Day() || anchorDay > 31 {
		return 0
	}
	if nextDue.Day() != monthDaysUTC(nextDue.Year(), nextDue.Month()) {
		return 0
	}
	return anchorDay
}
