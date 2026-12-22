// SPDX-License-Identifier: MIT

package settings

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/reconcile"
	household "github.com/monstercameron/CashFlux/internal/settings"
)

const (
	// oldAfter is how many days a rate is good for.
	oldAfter = 30
	// mostDigits is how many digits a typed rate has before and after the decimal point.
	mostDigits = 12
)

// book is the exchange rates as they are stored.
type book struct {
	settings household.Settings
	base     string
	rates    map[string]money.Rate // only those that say something
	now      time.Time
}

func openBook(r kernel.Reader, now time.Time) (book, error) {
	stored, err := kernel.Settings(r)
	if err != nil {
		return book{}, err
	}
	b := book{settings: stored, base: normalCode(stored.BaseCurrency), rates: make(map[string]money.Rate), now: now}
	for code, number := range stored.FXRates {
		if rate, err := money.RateOf(number); err == nil && rate.Sign() > 0 && normalCode(code) != b.base {
			b.rates[normalCode(code)] = rate
		}
	}
	return b, nil
}

// rate returns what a currency is worth, or nil.
func (b book) rate(code string) *money.Rate {
	if rate, ok := b.rates[code]; ok {
		return &rate
	}
	return nil
}

func (b book) day(code string) time.Time {
	return dateutil.RecordedDay(b.settings.FXUpdatedAt[code], b.now)
}

// stamp covers the main currency, the rate and its day.
func (b book) stamp(code string) kernel.Stamp {
	parts := []string{b.base, code, "", b.day(code).Format(time.DateOnly)}
	if rate := b.rate(code); rate != nil {
		parts[2] = rate.String()
	}
	return stampOf(parts...)
}

func stampOf(parts ...string) kernel.Stamp {
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return kernel.Stamp(hex.EncodeToString(sum[:16]))
}

// set changes one rate.
func (b *book) set(code string, rate money.Rate, day time.Time) error {
	number, err := storedRate(rate)
	if err != nil {
		return err
	}
	b.settings.FXRates, b.settings.FXUpdatedAt = maps.Clone(b.settings.FXRates), maps.Clone(b.settings.FXUpdatedAt)
	if b.settings.FXRates == nil {
		b.settings.FXRates = make(map[string]float64) // float: how Settings stores rates; read back as the decimal
	}
	if b.settings.FXUpdatedAt == nil {
		b.settings.FXUpdatedAt = make(map[string]time.Time)
	}
	b.rates[code] = rate
	b.settings.FXRates[code], b.settings.FXUpdatedAt[code] = number, day
	return nil
}

// storedRate returns a rate the way Settings keeps it. A decimal of up to 15 digits comes back as it
// was.
func storedRate(rate money.Rate) (float64, error) { // float: Settings.FXRates holds numbers
	return strconv.ParseFloat(rate.Decimal(2*mostDigits), 64)
}

func (s service) Currencies(ctx context.Context) (Currencies, error) {
	now := s.k.Now()
	out, err := kernel.Query(ctx, s.k, func(r kernel.Reader) (Currencies, error) {
		b, err := openBook(r, now)
		if err != nil {
			return Currencies{}, err
		}
		inUse, err := accountsInUse(r)
		if err != nil {
			return Currencies{}, err
		}
		return b.page(inUse), nil
	})
	if err != nil {
		return Currencies{}, err
	}
	out.CanEdit = s.canEdit()
	if !out.CanEdit || len(out.Rates) == 0 {
		return out, nil
	}
	ai, err := s.Host.Service(ctx)
	if err != nil {
		return Currencies{}, err
	}
	out.CanLookUp = ai.Mode != AIOff
	return out, nil
}

func (b book) page(inUse map[string][]domain.Account) Currencies {
	today := dateutil.DayStart(b.now)
	out := Currencies{Today: today, Base: b.base}
	listed := make(map[string]bool)
	for code := range inUse {
		listed[code] = true
	}
	for code := range b.rates {
		listed[code] = true
	}
	delete(listed, b.base)
	for _, code := range slices.Sorted(maps.Keys(listed)) {
		rate := Rate{Code: code, Worth: b.rate(code), Accounts: len(inUse[code]), Stamp: b.stamp(code)}
		if rate.Worth != nil {
			rate.Day = b.day(code)
			rate.Old = !rate.Day.IsZero() && rate.Day.AddDate(0, 0, oldAfter).Before(today)
		}
		out.Rates = append(out.Rates, rate)
	}
	slices.SortStableFunc(out.Rates, func(a, b Rate) int { return cmp.Compare(rank(a), rank(b)) })
	for _, rate := range out.Rates {
		out.Choices = append(out.Choices, rate.Code)
	}
	for _, code := range currency.Codes() {
		if code != b.base && !listed[code] {
			out.Choices = append(out.Choices, code)
		}
	}
	return out
}

// rank puts the rates that somebody has to say first.
func rank(r Rate) int {
	if r.Worth == nil {
		return 0
	}
	return 1
}

// check reads a typed rate.
func (b book) check(draft RateDraft, inUse map[string][]domain.Account) (string, money.Rate, error) {
	var problems kernel.Problems
	code := normalCode(draft.Code)
	if !b.known(code, inUse) || code == b.base {
		problems.Add("code", ProblemCurrency)
	}
	worth, ok := parseWorth(draft.Worth)
	if !ok {
		problems.Add("worth", ProblemRate)
	}
	if draft.Day.IsZero() || dateutil.DayStart(draft.Day).After(dateutil.DayStart(b.now)) {
		problems.Add("day", ProblemDay)
	}
	return code, worth, problems.Err()
}

// known reports whether a currency has a name here, or is in the records.
func (b book) known(code string, inUse map[string][]domain.Account) bool {
	return currency.Valid(code) || len(inUse[code]) > 0 || b.rate(code) != nil
}

// parseWorth reads a number above zero with one decimal comma or point. A second one is not taken for
// a thousands separator, because "1.234,5" and "1,234.5" would then differ by where somebody lives.
func parseWorth(text string) (money.Rate, bool) {
	text = strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, text)
	whole, decimals, _ := strings.Cut(strings.ReplaceAll(text, ",", "."), ".")
	digits := whole + decimals
	if digits == "" || len(whole) > mostDigits || len(decimals) > mostDigits || strings.Trim(digits, "0123456789") != "" {
		return money.Rate{}, false
	}
	rate, err := money.ParseRate("0" + whole + "." + decimals + "0")
	return rate, err == nil && rate.Sign() > 0
}

func (s service) PreviewRate(ctx context.Context, draft RateDraft) (RateEffect, error) {
	now := s.k.Now()
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (RateEffect, error) {
		b, err := openBook(r, now)
		if err != nil {
			return RateEffect{}, err
		}
		inUse, err := accountsInUse(r)
		if err != nil {
			return RateEffect{}, err
		}
		code, worth, err := b.check(draft, inUse)
		if err != nil {
			return RateEffect{}, err
		}
		one, err := money.NewRate(1, 1)
		if err != nil {
			return RateEffect{}, err
		}
		out := RateEffect{Accounts: len(inUse[code])}
		if out.Inverse, err = one.Div(worth); err != nil {
			return RateEffect{}, err
		}
		if out.Held, err = held(r, code, inUse[code], dateutil.DayStart(now)); err != nil {
			return RateEffect{}, err
		}
		out.Counts, err = convert(out.Held, b.base, worth)
		return out, err
	})
}

// held adds up the balances of accounts in one currency, with debts below zero.
func held(r kernel.Reader, code string, accounts []domain.Account, today time.Time) (money.Money, error) {
	transactions, err := kernel.List(r, kernel.Transactions)
	if err != nil {
		return money.Money{}, err
	}
	balances, err := ledger.BalancesThrough(accounts, transactions, today)
	if err != nil {
		return money.Money{}, err
	}
	sum := money.Zero(code)
	for _, account := range accounts {
		stated := reconcile.Stated(balances[account.ID].Amount, reconcile.ConventionFor(account))
		if sum, err = sum.Add(money.New(stated, code)); err != nil {
			return money.Money{}, err
		}
	}
	return sum, nil
}

// convert rounds once, half away from zero, to the smallest unit of the other currency.
func convert(amount money.Money, to string, rate money.Rate) (money.Money, error) {
	units, err := money.NewRate(unit(to), unit(amount.Currency))
	if err != nil {
		return money.Money{}, err
	}
	converted, err := rate.Mul(units).Of(amount.Amount, money.RoundHalfAwayFromZero)
	return money.New(converted, to), err
}

// unit is one of a currency in its smallest units.
func unit(code string) int64 {
	n := int64(1)
	for range currency.Decimals(code) {
		n *= 10
	}
	return n
}

func (s service) SetRate(ctx context.Context, edit RateEdit) (kernel.Receipt, error) {
	return s.change(ctx, "setRate", func(tx *kernel.Tx) error {
		b, err := openBook(tx, tx.Now())
		if err != nil {
			return err
		}
		inUse, err := accountsInUse(tx)
		if err != nil {
			return err
		}
		code, worth, err := b.check(edit.RateDraft, inUse)
		if err != nil {
			return err
		}
		return b.save(tx, code, worth, dateutil.DayStart(edit.Day), edit.Stamp)
	})
}

// save stores a rate that the person saw with this stamp. The same one again changes nothing.
func (b *book) save(tx *kernel.Tx, code string, worth money.Rate, day time.Time, stamp kernel.Stamp) error {
	now := b.rate(code)
	if now != nil && now.Cmp(worth) == 0 && b.day(code).Equal(day) {
		return nil
	}
	if stamp != b.stamp(code) && (stamp != "" || now != nil) {
		return conflict("rate", code)
	}
	if err := b.set(code, worth, day); err != nil {
		return err
	}
	return kernel.PutSettings(tx, b.settings)
}

func (s service) RemoveRate(ctx context.Context, code string, stamp kernel.Stamp) (kernel.Receipt, error) {
	return s.change(ctx, "removeRate", func(tx *kernel.Tx) error {
		b, err := openBook(tx, tx.Now())
		if err != nil {
			return err
		}
		code := normalCode(code)
		if b.rate(code) == nil {
			return nil
		}
		if stamp != b.stamp(code) {
			return conflict("rate", code)
		}
		b.settings.FXRates, b.settings.FXUpdatedAt = maps.Clone(b.settings.FXRates), maps.Clone(b.settings.FXUpdatedAt)
		delete(b.settings.FXRates, code)
		delete(b.settings.FXUpdatedAt, code)
		return kernel.PutSettings(tx, b.settings)
	})
}

func (s service) LookUp(ctx context.Context) ([]Proposal, error) {
	if !s.canEdit() {
		return nil, kernel.ErrForbidden
	}
	ai, err := s.Host.Service(ctx)
	if err != nil {
		return nil, err
	}
	if ai.Mode == AIOff {
		return nil, invalid("", ProblemOff)
	}
	page, err := s.Currencies(ctx)
	if err != nil || len(page.Rates) == 0 {
		return nil, err
	}
	asked := make(map[string]Rate, len(page.Rates))
	for _, rate := range page.Rates {
		asked[rate.Code] = rate
	}
	codes := slices.Sorted(maps.Keys(asked))
	answer, err := s.Ask(ctx, currency.BuildFXPrompt(page.Base, codes))
	if err != nil {
		return nil, err
	}
	numbers, asOf, err := currency.ParseFXReply(answer, page.Base)
	if err != nil {
		return nil, invalid("", ProblemAnswer)
	}
	day, err := time.Parse(time.DateOnly, asOf)
	if err != nil || day.After(page.Today) {
		day = page.Today
	}
	var out []Proposal
	for _, code := range codes {
		number, answered := numbers[code]
		if !answered {
			continue
		}
		worth, err := money.RateOf(number)
		if err != nil {
			return nil, invalid("", ProblemAnswer)
		}
		far, err := isFar(asked[code].Worth, worth)
		if err != nil {
			return nil, err
		}
		out = append(out, Proposal{Code: code, Worth: worth, Base: page.Base, Now: asked[code].Worth, Day: day, Far: far, Stamp: asked[code].Stamp})
	}
	if len(out) == 0 {
		return nil, invalid("", ProblemAnswer)
	}
	return out, nil
}

// isFar reports whether a rate is more than a tenth above or below the present one.
func isFar(now *money.Rate, worth money.Rate) (bool, error) {
	if now == nil {
		return false, nil
	}
	low, errLow := money.NewRate(9, 10)
	high, errHigh := money.NewRate(11, 10)
	return worth.Cmp(now.Mul(low)) < 0 || worth.Cmp(now.Mul(high)) > 0, errors.Join(errLow, errHigh)
}

func (s service) SaveProposals(ctx context.Context, proposals []Proposal) (kernel.Receipt, error) {
	return s.change(ctx, "saveProposals", func(tx *kernel.Tx) error {
		b, err := openBook(tx, tx.Now())
		if err != nil {
			return err
		}
		today := tx.Today()
		for _, p := range proposals {
			code := normalCode(p.Code)
			if normalCode(p.Base) != b.base {
				return conflict("main currency", p.Base)
			}
			var problems kernel.Problems
			if code == b.base || code == "" {
				problems.Add("code", ProblemCurrency)
			}
			if p.Worth.Sign() <= 0 {
				problems.Add("worth", ProblemRate)
			}
			if p.Day.IsZero() || dateutil.DayStart(p.Day).After(today) {
				problems.Add("day", ProblemDay)
			}
			if err := problems.Err(); err != nil {
				return err
			}
			if err := b.save(tx, code, p.Worth, dateutil.DayStart(p.Day), p.Stamp); err != nil {
				return err
			}
		}
		return nil
	})
}
