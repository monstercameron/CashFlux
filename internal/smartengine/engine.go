// SPDX-License-Identifier: MIT

// Package smartengine holds the deterministic ("[rule]") engines for the SMART
// series. Each Free feature is a pure function that reads an Input snapshot and
// returns []smart.Insight; nothing here touches syscall/js, the network, or a
// model, so the whole package unit-tests on native Go.
//
// The engines reuse the app's existing pure engines (ledger, runway, cashflow,
// bills, payoff, goals, subscriptions, forecast) rather than re-deriving their
// math — the SMART layer adds judgment and surfacing, not new arithmetic.
//
// Run is the single entry point: given an Input and the user's opt-in Settings,
// it executes only the enabled Free engines, drops dismissed insights, and
// returns the result sorted for display. AI features have no engine here — they
// run from the wasm layer (this package never makes a model call).
package smartengine

import (
	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/budgeting"
	"time"

	"github.com/monstercameron/CashFlux/internal/copytext"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/payeealias"
	"github.com/monstercameron/CashFlux/internal/smart"
	"github.com/monstercameron/CashFlux/internal/subscriptions"
)

// Input is the read-only snapshot the rule engines compute over. It is a plain
// data bundle (no behavior) so engines stay pure and tests construct exactly the
// state they need. All slices are treated as read-only; engines never mutate
// them. Base is the household base-currency code; Rates converts other currencies
// into it. Now is the reference clock (engines never call time.Now themselves, so
// they are deterministic and testable).
type Input struct {
	// Ledger is the immutable scope-local refund-netted budget read model.
	Ledger budgeting.NettedLedger
	Now    time.Time
	Base   string
	Rates  currency.Rates

	// WeekStart is the household's first day of the week, used to bound weekly
	// budget periods. The zero value (Sunday) is a sensible default.
	WeekStart time.Weekday

	Accounts      []domain.Account
	Transactions  []domain.Transaction
	Categories    []domain.Category
	Budgets       []domain.Budget
	Goals         []domain.Goal
	Recurring     []domain.Recurring
	Members       []domain.Member
	Tasks         []domain.Task
	Subscriptions []domain.SubscriptionCancellation // recorded cancellations

	// Aliases is the learned payee-alias table (TX1). Engines that key on
	// merchant identity resolve raw payees through it (via in.payeeResolver) so
	// processor noise ("AMZN Mktp US*2K4RT0") collapses to one clean merchant and
	// a user rename unifies matching. Empty is valid — resolution then falls back
	// to the built-in normalizer rule pack.
	Aliases []domain.PayeeAlias

	// Subs is the detected subscription set (from subscriptions.Detect, with
	// liability payments filtered out), so the subscription engines don't re-run
	// detection per feature. Run/RunPage prime it automatically for any run that
	// includes an engine which reads it; a caller that already has the set may
	// populate it directly instead.
	Subs []subscriptions.Subscription

	// subsReady distinguishes "Subs computed, and the answer is none" from "Subs
	// not computed yet" — without it a household with no detected subscriptions
	// would re-run detection for every engine, which is the case the priming
	// exists for.
	subsReady bool

	// PaidOccurrences is the set of recurring-occurrence keys (billmatch.Key:
	// "recurringID|YYYY-MM-DD") that carry a durable bill-match link (TX9) — the
	// occurrences already settled by a matched transaction. A missing-payment
	// detector should skip these so a matched bill is not re-flagged as missed.
	// Populated by the wasm adapter from appstate.BillMatchPaidOccurrences().
	PaidOccurrences map[string]bool

	// Refunds are the ids of entries somebody linked to a purchase as its refund.
	Refunds map[string]bool

	// Dealt reports whether a due date was marked as paid, matched, or booked in
	// Bills, without counting late debt payments.
	Dealt bills.Settled

	// unknown is set while an engine runs, and becomes true when it needed an amount that has no
	// exchange rate. See toBaseMinor.
	unknown *bool

	// cache memoizes per-account ledger reads for one Run/RunPage, so the
	// engines share them instead of each re-scanning the ledger. Nil (an Input
	// built directly by a caller) means "not memoized": the helpers then scan
	// as before.
	cache *runCache
}

// runCache holds the per-account results computed during one run. Every value
// is a pure function of its key and the run's immutable Transactions.
type runCache struct {
	accountTxns map[string][]domain.Transaction
	balances    map[balanceKey]balanceResult
}

// balanceKey is every account field ledger.Balance reads.
type balanceKey struct {
	id, currency, openingCurrency string
	openingMinor                  int64
}

// balanceResult is one memoized ledger.Balance answer, error included.
type balanceResult struct {
	balance money.Money
	err     error
}

func newRunCache() *runCache {
	return &runCache{accountTxns: map[string][]domain.Transaction{}, balances: map[balanceKey]balanceResult{}}
}

// transactionsFor returns the account's transactions in input order (as
// txnsForAccount does), memoized for the current run. The result is shared:
// engines treat it as read-only, like every other Input slice.
func (in Input) transactionsFor(accountID string) []domain.Transaction {
	if in.cache == nil {
		return txnsForAccount(in.Transactions, accountID)
	}
	if txns, ok := in.cache.accountTxns[accountID]; ok {
		return txns
	}
	txns := txnsForAccount(in.Transactions, accountID)
	in.cache.accountTxns[accountID] = txns
	return txns
}

// balance is ledger.Balance(a, in.Transactions), memoized for the current run.
// ledger.Balance reads only the account's own rows, in order, so summing the
// account's partition gives the same balance and the same error.
func (in Input) balance(a domain.Account) (money.Money, error) {
	if in.cache == nil {
		return ledger.Balance(a, in.Transactions)
	}
	key := balanceKey{id: a.ID, currency: a.Currency, openingCurrency: a.OpeningBalance.Currency, openingMinor: a.OpeningBalance.Amount}
	if r, ok := in.cache.balances[key]; ok {
		return r.balance, r.err
	}
	bal, err := ledger.Balance(a, in.transactionsFor(a.ID))
	in.cache.balances[key] = balanceResult{balance: bal, err: err}
	return bal, err
}

func (in Input) budgetLedger() budgeting.NettedLedger {
	if in.Ledger != nil {
		return in.Ledger
	}
	return budgeting.NewNettedLedger(in.Transactions)
}

// OccurrencePaid reports whether the recurring occurrence (recurringID + due
// date) has been settled by a matched transaction (TX9). Detectors call it to
// avoid re-flagging a bill that is already paid. It is safe on a nil map.
func (in Input) OccurrencePaid(recurringID string, due time.Time) bool {
	if in.PaidOccurrences == nil {
		return false
	}
	key := recurringID + "|" + time.Date(due.Year(), due.Month(), due.Day(), 0, 0, 0, 0, time.UTC).Format("2006-01-02")
	return in.PaidOccurrences[key]
}

// engineFn is one Free feature's rule engine.
type engineFn func(Input) []smart.Insight

// engines maps a feature code to its rule engine. Per-page files register their
// engines in init(), keeping each page's logic self-contained.
var engines = map[string]engineFn{}

// register wires a Free feature's engine. It panics on a duplicate or unknown
// code so a wiring mistake fails loudly at startup (in tests), never silently.
func register(code string, fn engineFn) {
	if _, ok := smart.ByCode(code); !ok {
		panic("smartengine: register unknown feature code " + code)
	}
	if f, _ := smart.ByCode(code); f.Tier != smart.TierFree {
		panic("smartengine: register non-Free feature " + code)
	}
	if _, dup := engines[code]; dup {
		panic("smartengine: duplicate engine for " + code)
	}
	engines[code] = fn
}

// subsBacked records the engines whose bodies read the detected subscription set
// (realSubs). A run that includes any of them detects that set ONCE up front
// instead of once per engine — see Input.withDetectedSubs.
var subsBacked = map[string]bool{}

// registerSubsBacked wires an engine that reads the detected subscription set.
func registerSubsBacked(code string, fn engineFn) {
	register(code, fn)
	subsBacked[code] = true
}

// withDetectedSubs primes Input.Subs when any of the codes about to run reads it.
// Detection is a full sweep of the transaction history plus a liability-payment
// check per detected merchant, and eight of the subscription engines each asked
// for it independently — the same answer, recomputed per feature. Engines take
// Input by value, so priming here hands every one of them the shared result.
//
// On a detection error the input is left unprimed: each engine then re-runs and
// fails exactly as it did before, rather than silently reading an empty set as
// "no subscriptions".
func (in Input) withDetectedSubs(codes []string) Input {
	if in.subsReady || len(in.Subs) > 0 {
		return in
	}
	needed := false
	for _, c := range codes {
		if subsBacked[c] {
			needed = true
			break
		}
	}
	if !needed {
		return in
	}
	subs, err := detectRealSubs(in)
	if err != nil {
		return in
	}
	in.Subs, in.subsReady = subs, true
	return in
}

// HasEngine reports whether a Free engine is implemented for the given code.
// Used by tests and the settings UI to distinguish "shipped" from "planned".
func HasEngine(code string) bool { _, ok := engines[code]; return ok }

// ImplementedCodes returns the feature codes that have a Free engine, in catalog
// order — the deterministic features the app can actually run today.
func ImplementedCodes() []string {
	var out []string
	for _, f := range smart.Catalog() {
		if _, ok := engines[f.Code]; ok {
			out = append(out, f.Code)
		}
	}
	return out
}

// Run executes the enabled Free engines for the given settings over the Input,
// then filters to active (enabled, non-dismissed) insights and sorts them for
// display. Engines for features the user has not enabled are never called, so an
// off feature costs nothing — the structural guarantee that the SMART layer
// never slows a core flow until asked for.
func Run(in Input, s smart.Settings) []smart.Insight {
	return NewSession(in).Run(s)
}

// RunAnomalies computes the free findings shown in anomaly-only surfaces.
// Keep this list aligned with the anomaly classifications used by those surfaces.
// Other free engines can be expensive and their findings would be discarded there.
func RunAnomalies(in Input) []smart.Insight {
	return NewSession(in).RunAnomalies()
}

// anomalySettings enables exactly the free anomaly engines.
func anomalySettings() smart.Settings {
	s := (smart.Settings{}).DisableAll()
	for _, f := range smart.Catalog() {
		if f.Tier != smart.TierFree {
			continue
		}
		switch f.Code {
		case "SMART-A1", "SMART-T2", "SMART-T6", "SMART-T7":
			s = s.SetEnabled(f.Code, true)
		}
	}
	return s
}

// RunPage is Run scoped to a single page — used by per-page Smart panels so a
// page only computes its own engines.
func RunPage(in Input, s smart.Settings, page smart.Page) []smart.Insight {
	return NewSession(in).RunPage(s, page)
}

// Session runs the Free engines over one immutable Input and remembers each
// engine's raw output, so asking again for another page, after a dismissal, or
// with a feature muted reuses the work instead of re-running the detectors.
//
// Its Run and RunPage are exactly the package functions of the same name (which
// are built on it): the same engines in the same order, then the same
// dismissal, mute, ordering and translation. Engines are pure functions of the
// Input, so a remembered output is the one a fresh call would produce.
//
// A Session is not safe for concurrent use. Its Input and everything it holds
// must stay unchanged for the Session's lifetime.
type Session struct {
	in      Input
	results map[string][]smart.Insight
}

// NewSession prepares a session without running any engine.
func NewSession(in Input) *Session {
	if in.Ledger == nil {
		in.Ledger = budgeting.NewNettedLedger(in.Transactions)
	}
	in.cache = newRunCache()
	return &Session{in: in, results: map[string][]smart.Insight{}}
}

// Run is the package Run over the session's Input.
func (ss *Session) Run(s smart.Settings) []smart.Insight {
	return ss.publish(s.ActiveCodes(), s)
}

// RunAnomalies is the package RunAnomalies over the session's Input.
func (ss *Session) RunAnomalies() []smart.Insight {
	return ss.Run(anomalySettings())
}

// RunPage is the package RunPage over the session's Input.
func (ss *Session) RunPage(s smart.Settings, page smart.Page) []smart.Insight {
	var codes []string
	for _, f := range s.EnabledFeaturesForPage(page) {
		if s.IsMuted(f.Code) { // a muted feature costs nothing and shows nothing
			continue
		}
		codes = append(codes, f.Code)
	}
	return ss.publish(codes, s)
}

// publish gathers the codes' engine outputs in order, computing only those not
// yet remembered, then applies the settings' publication policy.
func (ss *Session) publish(codes []string, s smart.Settings) []smart.Insight {
	ss.in = ss.in.withDetectedSubs(codes)
	var out []smart.Insight
	for _, code := range codes {
		fn := engines[code]
		if fn == nil {
			continue
		}
		res, ok := ss.results[code]
		if !ok {
			res = ss.in.run(fn)
			ss.results[code] = res
		}
		out = append(out, res...)
	}
	out = s.Active(out)
	smart.SortInsights(out)
	return localize(out)
}

// translator resolves the catalog keys the detectors' copy carries. The UI
// installs it once at boot (SetTranslator); a pure package cannot import the UI
// to ask, and the detectors must stay pure so they remain testable as plain
// functions over domain data.
//
// Unset, every insight renders the English its detector composed — which is
// exactly what happened before C362, so the package behaves identically without
// it and every existing test keeps passing untouched.
var translator copytext.Translator

// SetTranslator installs the catalog resolver for insight copy (C362). Call
// once, at boot.
func SetTranslator(tr copytext.Translator) { translator = tr }

// localize resolves each insight's title, detail and action label through the
// installed translator.
//
// It happens HERE, at the one door every insight leaves the package through,
// rather than at each of the dozen render sites: a rule the caller has to
// remember is a rule that gets forgotten (C340), and the notification digest and
// the AI context builder read these too.
func localize(out []smart.Insight) []smart.Insight {
	if translator == nil {
		return out
	}
	for i := range out {
		out[i].Title = out[i].TitleText().Resolve(translator)
		out[i].Detail = out[i].DetailText().Resolve(translator)
		if a := out[i].Action; a != nil {
			la := *a
			la.Label = la.LabelText().Resolve(translator)
			out[i].Action = &la
		}
	}
	return out
}

// --- shared helpers -------------------------------------------------------

// run executes an engine. Its insights are dropped when it needed an amount without an exchange
// rate: a total that leaves something out is a wrong total.
func (in Input) run(fn engineFn) []smart.Insight {
	unknown := false
	in.unknown = &unknown
	out := fn(in)
	if unknown {
		return nil
	}
	return out
}

// inBase converts an amount to minor units of the base currency. It is false without a usable
// exchange rate. An engine that looks at each account or bill by itself asks this, and leaves out
// the one that it knows nothing about.
func (in Input) inBase(amt int64, from string) (int64, bool) {
	if from == "" || from == in.Base {
		return amt, true
	}
	v, err := currency.ConvertBetween(amt, from, in.Base, in.Rates)
	return v, err == nil
}

// toBaseMinor converts an amount that is needed for the engine to say anything, such as a part of a
// total. Without an exchange rate it is 0, and run drops what the engine says.
func (in Input) toBaseMinor(amt int64, from string) int64 {
	v, ok := in.inBase(amt, from)
	if !ok && in.unknown != nil {
		*in.unknown = true
	}
	return v
}

// fromBase converts an amount of the base currency to another one. It is false without a rate.
func (in Input) fromBase(minor int64, to string) (money.Money, bool) {
	if to == "" || to == in.Base {
		return mny(minor, to), true
	}
	m, err := in.Rates.Convert(in.baseMoney(minor), to)
	return m, err == nil
}

// baseMoney wraps a base-currency minor amount as money.Money.
func (in Input) baseMoney(minor int64) money.Money { return money.New(minor, in.Base) }

// txnsForAccount returns the (date-agnostic) transactions belonging to an
// account, preserving input order.
func txnsForAccount(txns []domain.Transaction, accountID string) []domain.Transaction {
	n := 0
	for i := range txns {
		if txns[i].AccountID == accountID {
			n++
		}
	}
	if n == 0 {
		return nil
	}
	out := make([]domain.Transaction, 0, n)
	for _, t := range txns {
		if t.AccountID == accountID {
			out = append(out, t)
		}
	}
	return out
}

// lastActivity returns the most recent transaction date touching the account
// (as account or transfer counterpart), and whether any was found.
func lastActivity(txns []domain.Transaction, accountID string) (time.Time, bool) {
	var last time.Time
	found := false
	for _, t := range txns {
		if t.AccountID != accountID && t.TransferAccountID != accountID {
			continue
		}
		if !found || t.Date.After(last) {
			last, found = t.Date, true
		}
	}
	return last, found
}

// activeAssetAccounts returns non-archived asset accounts (the common subject of
// the account-side engines).
func activeAssetAccounts(accounts []domain.Account) []domain.Account {
	var out []domain.Account
	for _, a := range accounts {
		if a.Archived {
			continue
		}
		if a.Class == domain.ClassLiability {
			continue
		}
		out = append(out, a)
	}
	return out
}

// payeeResolver builds a payee-alias resolver over the Input's alias table. When
// Aliases is empty it still resolves through the built-in normalizer rule pack,
// so merchant keying is alias-aware even before the user has learned any names.
func (in Input) payeeResolver() *payeealias.Resolver {
	return payeealias.NewResolver(in.Aliases)
}

// abs64 returns the absolute value of an int64.
func abs64(n int64) int64 {
	if n < 0 {
		return -n
	}
	return n
}
