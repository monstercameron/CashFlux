// SPDX-License-Identifier: MIT

package accounts

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountkind"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/kernelread/dues"
	"github.com/monstercameron/CashFlux/internal/kernelread/goalbook"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/sweep"
	"github.com/monstercameron/CashFlux/internal/transfer"
	"github.com/monstercameron/CashFlux/internal/waiting"
)

// Sweeps are the rules that keep an amount in an account and move the rest, with the transfers they
// suggest today.
type Sweeps struct {
	Suggestions []SweepSuggestion
	// Overdrawn are the accounts to cover before anything of that is moved, the lowest first by currency. It is
	// filled in only while something is suggested.
	Overdrawn []Overdraft
	Rules     []SweepRule
	CanEdit   bool
}

// Overdraft is an account that is below zero, and by how much.
type Overdraft struct {
	AccountID, Account string
	Amount             money.Money
}

// SweepRule is one rule as a list shows it.
type SweepRule struct {
	ID string
	// From and To are the names of the accounts, or "" for one that is gone.
	From string
	To   string
	Keep money.Money
	// Cadence is monthly for a rule that says nothing or something nobody knows, because that is how it works.
	Cadence domain.SweepCadence
	Paused  bool
	// Problem says why the rule cannot suggest anything as it is. It is nil for a working rule.
	Problem *kernel.Problem
}

// SweepSuggestion is a transfer a rule suggests: Balance less Keep less Reserved less Coming.
type SweepSuggestion struct {
	// ID names this one occasion. Approving it twice moves the money once.
	ID            string
	RuleID        string
	FromAccountID string
	From          string
	ToAccountID   string
	To            string
	Amount        money.Money
	// Balance is what the account holds today, after the suggestions before this one.
	Balance money.Money
	Keep    money.Money
	// Reserved is what is set aside for goals, and Coming what stays for payments and transfers that are still
	// to come: see dues.Held.
	Reserved, Coming money.Money
}

// SweepDraft is a new rule as filled in on a form.
type SweepDraft struct {
	// ID comes from kernel.NewID when the form opens.
	ID            string
	FromAccountID string
	ToAccountID   string
	// Keep is what stays in the first account, in its currency.
	Keep money.Money
	// Cadence is monthly when it is left out.
	Cadence domain.SweepCadence
}

// SweepForm is what the form for a new rule offers: accounts that AddSweepRule accepts with at least one of
// the other side. Both lists are empty while no two accounts fit together.
type SweepForm struct {
	From, To []TransferChoice
	// Cadences are how often a rule can suggest something, the most frequent first.
	Cadences []domain.SweepCadence
	CanEdit  bool
}

func (s service) SweepForm(ctx context.Context) (SweepForm, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (SweepForm, error) {
		b, err := readPageBooks(r, s.k.Now(), s.k.Today())
		if err != nil {
			return SweepForm{}, err
		}
		return SweepForm{
			From: b.choices(func(from domain.Account) bool {
				return slices.ContainsFunc(b.inUse, func(to domain.Account) bool { return sweep.Fits(from, to) })
			}),
			To: b.choices(func(to domain.Account) bool {
				return slices.ContainsFunc(b.inUse, func(from domain.Account) bool { return sweep.Fits(from, to) })
			}),
			Cadences: domain.SweepCadences(), CanEdit: s.k.Allows(kernel.EditRecords),
		}, nil
	})
}

func (s service) Sweeps(ctx context.Context) (Sweeps, error) {
	out, err := kernel.Query(ctx, s.k, func(r kernel.Reader) (Sweeps, error) { return readSweeps(r, s.k.Now(), s.k.Today()) })
	out.CanEdit = s.k.Allows(kernel.EditRecords)
	return out, err
}

func (s service) AddSweepRule(ctx context.Context, draft SweepDraft) (kernel.Receipt, error) {
	return s.do(ctx, "accounts.add-sweep-rule", func(tx *kernel.Tx) error {
		if draft.Cadence == "" {
			draft.Cadence = domain.SweepMonthly
		}
		from, err := kernel.Require(tx, kernel.Accounts, draft.FromAccountID)
		if err != nil {
			return err
		}
		to, err := kernel.Require(tx, kernel.Accounts, draft.ToAccountID)
		if err != nil {
			return err
		}
		var problems kernel.Problems
		if draft.ID == "" {
			problems.Add("id", ProblemMissing)
		}
		if p := sweepProblem(from, to); p != nil {
			problems.Add(p.Field, p.Code, p.Args...)
		}
		switch {
		case draft.Keep.Currency != from.Currency:
			problems.Add("keep", ProblemUnusable)
		case draft.Keep.IsNegative():
			problems.Add("keep", ProblemNegative)
		case draft.Keep.ExceedsMax():
			problems.Add("keep", ProblemTooLarge)
		}
		if !draft.Cadence.Valid() {
			problems.Add("cadence", ProblemUnusable)
		}
		if err := problems.Err(); err != nil {
			return err
		}
		return kernel.Create(tx, kernel.SweepRules, domain.SweepRule{ID: draft.ID, SourceAccountID: from.ID,
			DestAccountID: to.ID, KeepMinor: draft.Keep.Amount, Cadence: draft.Cadence, Enabled: true})
	})
}

func (s service) RemoveSweepRule(ctx context.Context, ruleID string) (kernel.Receipt, error) {
	return s.do(ctx, "accounts.remove-sweep-rule", func(tx *kernel.Tx) error {
		_, err := kernel.Delete(tx, kernel.SweepRules, ruleID)
		return err
	})
}

func (s service) ApproveSweep(ctx context.Context, suggestion SweepSuggestion, description string) (Transferred, error) {
	out := Transferred{OutID: transfer.RowID(suggestion.ID, "out"), InID: transfer.RowID(suggestion.ID, "in")}
	receipt, err := s.do(ctx, "accounts.approve-sweep", func(tx *kernel.Tx) error {
		if _, done, err := kernel.Get(tx, kernel.Transactions, out.OutID); err != nil || done {
			return err
		}
		today := tx.Today()
		now, err := readSweeps(tx, tx.Now(), today)
		if err != nil {
			return err
		}
		if !slices.Contains(now.Suggestions, suggestion) {
			return kernel.ErrConflict
		}
		move := Transfer{ID: suggestion.ID, FromAccountID: suggestion.FromAccountID, ToAccountID: suggestion.ToAccountID,
			Amount: suggestion.Amount, Description: description}
		if err := book(tx, move, today); err != nil {
			return err
		}
		return markSwept(tx, suggestion.RuleID, today)
	})
	if err != nil {
		return Transferred{}, err
	}
	out.Receipt = receipt
	return out, nil
}

func (s service) DismissSweep(ctx context.Context, suggestion SweepSuggestion) (kernel.Receipt, error) {
	return s.do(ctx, "accounts.dismiss-sweep", func(tx *kernel.Tx) error {
		rule, found, err := kernel.Get(tx, kernel.SweepRules, suggestion.RuleID)
		// Another occasion means this one was approved or dismissed elsewhere.
		if err != nil || !found || occasion(rule) != suggestion.ID {
			return err
		}
		return markSwept(tx, rule.ID, tx.Today())
	})
}

// occasion names the one transfer a rule may make until it is approved or dismissed. Two devices
// that approve the same suggestion make the same transactions.
func occasion(rule domain.SweepRule) string { return "sweep|" + rule.ID + "|" + rule.LastProposed }

func markSwept(tx *kernel.Tx, ruleID string, day time.Time) error {
	rule, err := kernel.Require(tx, kernel.SweepRules, ruleID)
	if err != nil {
		return err
	}
	rule.LastProposed = day.Format(time.RFC3339)
	return kernel.Put(tx, kernel.SweepRules, rule)
}

// readSweeps works out what every rule suggests today.
func readSweeps(r kernel.Reader, now, today time.Time) (Sweeps, error) {
	rules, err := kernel.List(r, kernel.SweepRules)
	if err != nil || len(rules) == 0 {
		return Sweeps{}, err
	}
	h, err := readHoldings(r, today)
	if err != nil {
		return Sweeps{}, err
	}
	if h.dues, err = h.readDues(r, now); err != nil {
		return Sweeps{}, err
	}
	return suggest(rules, h, today), nil
}

// suggest works out what rules suggest for the balances in h. Rules that share an account draw on one
// balance, so together they never move more than it holds.
func suggest(rules []domain.SweepRule, h holdings, today time.Time) Sweeps {
	known := map[string]dues.Held{} // less what a suggestion takes
	rules = slices.Clone(rules)
	slices.SortFunc(rules, func(a, b domain.SweepRule) int {
		return cmp.Or(cmp.Compare(a.SourceAccountID, b.SourceAccountID), cmp.Compare(a.ID, b.ID))
	})
	var out Sweeps
	for _, rule := range rules {
		from, to := h.accounts[rule.SourceAccountID], h.accounts[rule.DestAccountID]
		code := from.Currency
		if code == "" {
			code = h.rates.Base
		}
		row := SweepRule{ID: rule.ID, From: from.Name, To: to.Name, Keep: money.New(rule.KeepMinor, code), Cadence: rule.Cadence.Known(), Paused: !rule.Enabled}
		if row.Problem = sweepProblem(from, to); row.Problem == nil {
			held, ok := known[from.ID]
			if !ok {
				held, row.Problem = h.of(from)
			}
			if row.Problem == nil && sweep.Due(rule, today) {
				if amount, err := held.Spare(rule.KeepMinor); err == nil && amount >= max(1, rule.MinSweepMinor) {
					out.Suggestions = append(out.Suggestions, SweepSuggestion{ID: occasion(rule), RuleID: rule.ID,
						FromAccountID: from.ID, From: from.Name, ToAccountID: to.ID, To: to.Name, Amount: money.New(amount, code),
						Balance: money.New(held.Balance, code), Keep: row.Keep, Reserved: money.New(held.Reserved, code), Coming: money.New(held.Coming, code)})
					held.Balance -= amount
				}
			}
			if row.Problem == nil {
				known[from.ID] = held
			}
		}
		out.Rules = append(out.Rules, row)
	}
	if len(out.Suggestions) > 0 {
		out.Overdrawn = h.overdrawn()
	}
	return out
}

// overdrawn are the accounts in use that are below zero. One whose balance is not known is left out.
func (h holdings) overdrawn() []Overdraft {
	var out []Overdraft
	for _, account := range h.accountList {
		if account.Archived || account.IsLiability() {
			continue
		}
		balance, ok := h.stored[account.ID]
		if !ok {
			var err error
			if balance, err = ledger.BalanceThrough(account, h.transactions, h.through); err != nil {
				continue
			}
		}
		if by, below := accountkind.Overdrawn(account, balance); below {
			out = append(out, Overdraft{AccountID: account.ID, Account: account.Name, Amount: by})
		}
	}
	slices.SortFunc(out, func(x, y Overdraft) int {
		return cmp.Or(cmp.Compare(x.Amount.Currency, y.Amount.Currency), cmp.Compare(y.Amount.Amount, x.Amount.Amount), cmp.Compare(x.AccountID, y.AccountID))
	})
	return out
}

// sweepProblem says why money cannot be swept from one account to another. An account that is gone
// has no id.
func sweepProblem(from, to domain.Account) *kernel.Problem {
	switch {
	case from.ID == "" || to.ID == "":
		return &kernel.Problem{Field: "from", Code: ProblemAccountGone}
	case sweep.Fits(from, to):
		return nil
	case from.ID == to.ID:
		return &kernel.Problem{Field: "to", Code: ProblemSameAccount}
	case from.Archived:
		return &kernel.Problem{Field: "from", Code: ProblemArchived, Args: []any{from.Name}}
	case to.Archived:
		return &kernel.Problem{Field: "to", Code: ProblemArchived, Args: []any{to.Name}}
	case !transfer.CanSend(from):
		return &kernel.Problem{Field: "from", Code: ProblemNotSpendable, Args: []any{from.Name}}
	case !transfer.CanReceive(to):
		return &kernel.Problem{Field: "to", Code: ProblemNoCash, Args: []any{to.Name}}
	default:
		return &kernel.Problem{Field: "to", Code: ProblemOtherCurrency}
	}
}

// holdings are the balances of accounts and what has to stay in them, worked out when asked for.
type holdings struct {
	accounts     map[string]domain.Account
	accountList  []domain.Account
	rates        currency.Rates
	transactions []domain.Transaction
	goals        []domain.Goal
	earmarks     []domain.Earmark
	through      time.Time
	// stored are the balances through that day as they are booked, of the accounts for which they were
	// worked out. One whose balance cannot be worked out is missing.
	stored map[string]money.Money
	// dues is everything that is to come. Not everybody who asks for balances needs it, see readDues.
	dues dues.Book
}

func readHoldings(r kernel.Reader, today time.Time) (holdings, error) {
	h := holdings{accounts: map[string]domain.Account{}, through: dateutil.CalendarDayUTC(today)}
	settings, err := kernel.Settings(r)
	if err != nil {
		return h, err
	}
	h.rates = settings.RatesIn(settings.BaseCurrency)
	if h.accountList, err = kernel.List(r, kernel.Accounts); err != nil {
		return h, err
	}
	for _, account := range h.accountList {
		h.accounts[account.ID] = account
	}
	if h.transactions, err = kernel.List(r, kernel.Transactions); err != nil {
		return h, err
	}
	if h.goals, err = goalbook.All(r, h.through); err != nil {
		return h, err
	}
	earmarks, err := kernel.List(r, kernel.Earmarks)
	if err != nil {
		return h, err
	}
	h.earmarks, err = waiting.Open(earmarks, h.accountList, h.transactions, h.rates, h.through)
	return h, err
}

// readDues is dues.Read for somebody who has the accounts and the transactions already.
func (h holdings) readDues(r kernel.Reader, now time.Time) (dues.Book, error) {
	items, err := kernelread.Recurring(r)
	if err != nil {
		return dues.Book{}, err
	}
	debts, err := kernelread.ReadDebtsShared(r, now, h.accountList, h.transactions, items)
	if err != nil {
		return dues.Book{}, err
	}
	return dues.ReadFromDebts(r, now, debts)
}

// of says what an account holds and what of it has to stay, or why nobody can tell.
func (h holdings) of(account domain.Account) (dues.Held, *kernel.Problem) {
	held, err := h.dues.HeldIn(account, h.goals, h.earmarks)
	var rate *dues.NoRateError
	switch {
	case err == nil:
		return held, nil
	case errors.As(err, &rate):
		return held, &kernel.Problem{Field: "from", Code: ProblemComingRate, Args: []any{account.Name, strings.Join(rate.Missing, ", ")}}
	case errors.Is(err, dues.ErrReserved):
		return held, &kernel.Problem{Field: "from", Code: ProblemReservedUnknown, Args: []any{account.Name}}
	default:
		return held, &kernel.Problem{Field: "from", Code: ProblemBalanceUnknown, Args: []any{account.Name}}
	}
}
