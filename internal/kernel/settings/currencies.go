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
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/aibudget"
	"github.com/monstercameron/CashFlux/internal/kernelread/aidesk"
	"github.com/monstercameron/CashFlux/internal/kernelread/goalbook"
	"github.com/monstercameron/CashFlux/internal/kernelread/neededrates"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/reconcile"
	household "github.com/monstercameron/CashFlux/internal/settings"
)

const (
	// oldAfter is how many days a rate is good for.
	oldAfter = 30
	// longestRate is how many characters a rate is stored with exactly. money.ParseRate reads twice as many.
	longestRate = 200
	// storedDigits is how many decimals a longer one is stored with. A typed one has at most half of them.
	storedDigits = 24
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
	for code, rate := range stored.FXRates {
		if rate.Sign() > 0 && normalCode(code) != b.base {
			b.rates[normalCode(code)] = rate
		}
	}
	for code, raw := range maps.All(stored.UnreadRates) {
		if normalCode(code) != code {
			b.settings.UnreadRates = maps.Clone(b.settings.UnreadRates)
			delete(b.settings.UnreadRates, code)
			b.settings.UnreadRates[normalCode(code)] = raw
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
	} else if text := b.settings.UnreadRate(code); text != "" {
		parts = append(parts, text)
	}
	return stampOf(parts...)
}

func stampOf(parts ...string) kernel.Stamp {
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return kernel.Stamp(hex.EncodeToString(sum[:16]))
}

// set changes one rate.
func (b *book) set(code string, rate money.Rate, day time.Time) error {
	kept, err := storedRate(rate)
	if err != nil {
		return err
	}
	b.own()
	if b.settings.FXRates == nil {
		b.settings.FXRates = make(map[string]money.Rate)
	}
	if b.settings.FXUpdatedAt == nil {
		b.settings.FXUpdatedAt = make(map[string]time.Time)
	}
	b.rates[code] = rate
	b.settings.FXRates[code], b.settings.FXUpdatedAt[code] = kept, day
	delete(b.settings.UnreadRates, code)
	return nil
}

// own copies what the book is about to change.
func (b *book) own() {
	s := &b.settings
	s.FXRates, s.FXUpdatedAt, s.UnreadRates = maps.Clone(s.FXRates), maps.Clone(s.FXUpdatedAt), maps.Clone(s.UnreadRates)
}

// unread returns the currencies whose stored rate can't be read, by code.
func (b book) unread() []string {
	all := slices.Sorted(maps.Keys(b.settings.UnreadRates))
	return slices.DeleteFunc(all, func(code string) bool { return code == b.base || b.settings.UnreadRate(code) == "" })
}

// storedRate returns a rate as it is stored: exactly, also one without an end as a decimal, such as 25/27.
// A fraction gets longer each time the main currency changes and another rate is typed. Before it is so
// long that nobody could read it back, it is cut after storedDigits.
func storedRate(rate money.Rate) (money.Rate, error) {
	if len(rate.String()) <= longestRate {
		return rate, nil
	}
	return money.ParseRate(rate.Decimal(storedDigits))
}

var neededRatesDeps = []string{
	kernel.SettingsTable,
	kernel.Values.Table(),
	kernel.SettingValues.Table(),
	kernel.Accounts.Table(),
	kernel.BalanceSnapshots.Table(),
	kernel.Transactions.Table(),
	kernel.TxnLinks.Table(),
	kernel.Categories.Table(),
	kernel.Budgets.Table(),
	kernel.Goals.Table(),
	kernel.Recurring.Table(),
	kernel.Cancellations.Table(),
	kernel.Earmarks.Table(),
	kernel.Workflows.Table(),
	kernel.History.Table(),
}

func neededRates(r kernel.Reader, now time.Time) ([]string, error) {
	return kernel.Cached(r, "settings.neededRates", dateutil.DayZoneKey(now), neededRatesDeps, slices.Clone[[]string], func() ([]string, error) {
		return neededrates.Of(r, now)
	})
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
		needed, err := neededRates(r, now)
		if err != nil {
			return Currencies{}, err
		}
		return b.page(inUse, needed), nil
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

// page lists the currencies of accounts, those with a rate, and those that anything else needs a rate for.
func (b book) page(inUse map[string][]domain.Account, needed []string) Currencies {
	today := dateutil.DayStart(b.now)
	out := Currencies{Today: today, Base: b.base}
	listed := make(map[string]bool)
	for code := range inUse {
		listed[code] = true
	}
	for code := range b.rates {
		listed[code] = true
	}
	for _, code := range needed {
		listed[code] = true
	}
	for _, code := range b.unread() {
		listed[code] = true
	}
	delete(listed, b.base)
	for _, code := range slices.Sorted(maps.Keys(listed)) {
		rate := Rate{Code: code, Worth: b.rate(code), Accounts: len(inUse[code]), Unread: b.settings.UnreadRate(code), Stamp: b.stamp(code)}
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

// quote reads a rate as it was typed, also with a comma before its decimals. "1,234" is refused: it could be
// either.
func quote(text string) (money.Rate, error) {
	pointed, err := money.PointDecimals(text, storedDigits)
	if err != nil {
		return money.Rate{}, err
	}
	return currency.ParseQuote(pointed)
}

// check reads a typed rate.
func (b book) check(draft RateDraft, inUse map[string][]domain.Account) (string, money.Rate, error) {
	var problems kernel.Problems
	code := normalCode(draft.Code)
	if !b.known(code, inUse) || code == b.base {
		problems.Add("code", ProblemCurrency)
	}
	worth, err := quote(draft.Worth)
	if err != nil {
		problems.Add("worth", ProblemRate)
	}
	if draft.Day.IsZero() || dateutil.DayStart(draft.Day).After(dateutil.DayStart(b.now)) {
		problems.Add("day", ProblemDay)
	} else {
		problems.CheckDay("day", draft.Day)
	}
	return code, worth, problems.Err()
}

// known reports whether a currency has a name here, or is in the records.
func (b book) known(code string, inUse map[string][]domain.Account) bool {
	return currency.Valid(code) || len(inUse[code]) > 0 || b.rate(code) != nil || b.settings.UnreadRate(code) != ""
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
		out.Counts, err = convert(out.Held, b.base, worth, b.settings.TwoDecimals)
		return out, err
	})
}

// held adds up the balances of accounts in one currency, with debts below zero.
func held(r kernel.Reader, code string, accounts []domain.Account, today time.Time) (money.Money, error) {
	deps := []string{kernel.Accounts.Table(), kernel.Transactions.Table()}
	balances, err := kernel.Cached(r, "settings.balances", today.Format(time.DateOnly), deps, maps.Clone, func() (map[string]money.Money, error) {
		allAccounts, err := kernel.List(r, kernel.Accounts)
		if err != nil {
			return nil, err
		}
		transactions, err := kernel.List(r, kernel.Transactions)
		if err != nil {
			return nil, err
		}
		return ledger.BalancesThrough(allAccounts, transactions, today)
	})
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
func convert(amount money.Money, to string, rate money.Rate, in currency.Units) (money.Money, error) {
	units, err := money.NewRate(in.Whole(to), in.Whole(amount.Currency))
	if err != nil {
		return money.Money{}, err
	}
	converted, err := rate.Mul(units).Of(amount.Amount, money.RoundHalfAwayFromZero)
	return money.New(converted, to), err
}

// store saves the exchange rates. What has fallen due for goals happened at the rates of before, so that
// is settled first.
func (b *book) store(tx *kernel.Tx) error {
	if err := goalbook.Settle(tx); err != nil {
		return err
	}
	return kernel.PutSettings(tx, b.settings)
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
		before := b.settings.RatesIn(b.base)
		if err := b.save(code, worth, dateutil.DayStart(edit.Day), edit.Stamp); err != nil {
			return err
		}
		b.keepRates(before)
		return b.store(tx)
	})
}

// save changes a rate that the person saw with this stamp. The same one again changes nothing.
func (b *book) save(code string, worth money.Rate, day time.Time, stamp kernel.Stamp) error {
	now := b.rate(code)
	if now != nil && now.Cmp(worth) == 0 && b.day(code).Equal(day) {
		return nil
	}
	if stamp != b.stamp(code) && (stamp != "" || now != nil) {
		return conflict("rate", code)
	}
	return b.set(code, worth, day)
}

// keepRates remembers the exchange rates that held before a change.
func (b *book) keepRates(before currency.Rates) {
	b.settings.PastRates = currency.Changed(b.settings.PastRates, before, b.settings.RatesIn(b.settings.BaseCurrency), b.now)
}

func (s service) RemoveRate(ctx context.Context, code string, stamp kernel.Stamp) (kernel.Receipt, error) {
	return s.change(ctx, "removeRate", func(tx *kernel.Tx) error {
		b, err := openBook(tx, tx.Now())
		if err != nil {
			return err
		}
		code := normalCode(code)
		if b.rate(code) == nil && b.settings.UnreadRate(code) == "" {
			return nil
		}
		if stamp != b.stamp(code) {
			return conflict("rate", code)
		}
		before := b.settings.RatesIn(b.base)
		b.own()
		delete(b.settings.UnreadRates, code)
		delete(b.settings.FXRates, code)
		delete(b.settings.FXUpdatedAt, code)
		b.keepRates(before)
		return b.store(tx)
	})
}

func (s service) LookUp(ctx context.Context) ([]Proposal, error) {
	if !s.canEdit() {
		return nil, s.k.Actor().Refusal()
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
	answer, err := s.askRates(ctx, currency.BuildFXPrompt(page.Base, codes))
	if err != nil {
		return nil, err
	}
	rates, asOf, err := currency.ParseFXReply(answer, page.Base)
	if err != nil {
		return nil, invalid("", ProblemAnswer)
	}
	day, err := time.Parse(time.DateOnly, asOf)
	if err != nil || day.After(page.Today) {
		day = page.Today
	}
	var out []Proposal
	for _, code := range codes {
		worth, answered := rates[code]
		if !answered {
			continue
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

// askRates sends a currency lookup through aidesk when wired, and otherwise enforces aibudget
// around Host.Ask directly so no lookup can bypass the monthly limit or go uncounted.
func (s service) askRates(ctx context.Context, prompt string) (string, error) {
	if s.desk != nil {
		job := aidesk.Search(prompt)
		job.For = "other"
		terms, err := s.desk.Terms(ctx, job)
		if err != nil {
			return "", err
		}
		if terms.Blocked != "" {
			return "", blockedRates(terms.Blocked)
		}
		result, err := s.desk.Do(ctx, job, terms)
		if err != nil {
			return "", failedRates(err)
		}
		return result.Text, nil
	}
	id := kernel.NewID()
	_, err := s.k.Do(ctx, kernel.Command{Name: "ai.ask", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return aibudget.Begin(tx, aibudget.Request{ID: id, Feature: "other", Priced: false})
	}})
	var over *aibudget.Refusal
	if errors.As(err, &over) {
		return "", refusalRates(over.Verdict)
	}
	if err != nil {
		return "", err
	}
	answer, askErr := s.Ask(ctx, prompt)
	reached := askErr == nil || !errors.Is(askErr, kernel.ErrConflict)
	_, bookErr := s.k.Do(context.WithoutCancel(ctx), kernel.Command{Name: "ai.book", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return aibudget.End(tx, id, aibudget.Outcome{Reached: reached})
	}})
	if askErr != nil {
		return "", askErr
	}
	if bookErr != nil && !errors.Is(bookErr, aibudget.ErrBooked) {
		return "", bookErr
	}
	return answer, nil
}

func blockedRates(b aidesk.Blocked) error {
	switch b {
	case aidesk.BlockedOff:
		return invalid("", ProblemOff)
	case aidesk.BlockedKey:
		return invalid("", ProblemNoKey)
	case aidesk.BlockedRefused:
		return invalid("", ProblemKeyRefused)
	case aidesk.BlockedOffline:
		return invalid("", ProblemUnreachable)
	case aidesk.BlockedPrice:
		return invalid("", ProblemAIPrice)
	case aidesk.BlockedLimit, aidesk.BlockedCost:
		return invalid("", ProblemAILimit)
	}
	return invalid("", ProblemAnswer)
}

func refusalRates(v aibudget.Verdict) error {
	if v == aibudget.NoPrice {
		return invalid("", ProblemAIPrice)
	}
	return invalid("", ProblemAILimit)
}

func failedRates(err error) error {
	var refused *aidesk.Refused
	if errors.As(err, &refused) {
		return blockedRates(refused.Blocked)
	}
	switch {
	case errors.Is(err, aidesk.ErrOffline):
		return invalid("", ProblemUnreachable)
	case errors.Is(err, aidesk.ErrKey):
		return invalid("", ProblemKeyRefused)
	case errors.Is(err, aidesk.ErrNotSent), errors.Is(err, aidesk.ErrStopped):
		return invalid("", ProblemOff)
	case errors.Is(err, aidesk.ErrService):
		return invalid("", ProblemAnswer)
	}
	return err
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
		today, before := tx.Today(), b.settings.RatesIn(b.base)
		for _, p := range proposals {
			code := normalCode(p.Code)
			if normalCode(p.Base) != b.base {
				return conflict("main currency", p.Base)
			}
			var problems kernel.Problems
			if _, known := b.settings.FXRates[code]; code == b.base || !known && !currency.Valid(code) {
				problems.Add("code", ProblemCurrency)
			}
			if p.Worth.Sign() <= 0 || !currency.Likely(p.Worth) {
				problems.Add("worth", ProblemRate)
			}
			if p.Day.IsZero() || dateutil.DayStart(p.Day).After(today) {
				problems.Add("day", ProblemDay)
			} else {
				problems.CheckDay("day", p.Day)
			}
			if err := problems.Err(); err != nil {
				return err
			}
			if err := b.save(code, p.Worth, dateutil.DayStart(p.Day), p.Stamp); err != nil {
				return err
			}
		}
		b.keepRates(before)
		return b.store(tx)
	})
}
