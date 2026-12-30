// SPDX-License-Identifier: MIT

// Package unusable finds what is saved and cannot be right, such as after a damaged backup was restored. Pages
// open without it, so that one wrong thing does not hide everything else, and the app names it on every page: no
// figure may leave something out in silence.
package unusable

import (
	"cmp"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/goalplan"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/kernelread/goalbook"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/prefs"
	"github.com/monstercameron/CashFlux/internal/retirement"
	"github.com/monstercameron/CashFlux/internal/roundups"
	"github.com/monstercameron/CashFlux/internal/waiting"
)

// Kind says what is wrong.
type Kind string

const (
	// Saved is a saved choice or list that nobody can read. Its ID is the name of the value, and its Name is one
	// of the Words.
	Saved Kind = "saved"
	// Rate is an exchange rate that nobody can read, or that can't be right. Its ID and Name are the currency.
	// Every page leaves out what is in it, as if there were no rate.
	Rate Kind = "rate"
	// Entry is a transaction in another currency than its account, which earlier versions could save. Its Name is
	// empty when it has none. The balances leave it out, see ledger.Countable.
	Entry Kind = "entry"
	// Goal is a goal with an amount a month in another currency than its target, or with a return below zero. Neither
	// counts, see goalplan.Usable.
	Goal Kind = "goal"
	// Waiting is a transfer that waits to be made, with an amount in another currency than its account. Its Name is
	// that of the account that would get it. It does not count, see waiting.InItsCurrency.
	Waiting Kind = "waiting"
	// Budget is a saved budget with a period, history date or limit this version cannot read.
	Budget Kind = "budget"
)

// Word names a saved value. The copy of the app has a text for each.
type Word string

// The words. Other is for the values that people do not know by a name.
const (
	Preferences Word = "preferences"
	PaidBills   Word = "paid"
	Keep        Word = "keep"
	Everyday    Word = "everyday"
	Debts       Word = "debts"
	Leftover    Word = "leftover"
	RoundUps    Word = "roundUps"
	Taxes       Word = "taxes"
	Retirement  Word = "retirement"
	Reports     Word = "reports"
	Menu        Word = "menu"
	Views       Word = "views"
	Templates   Word = "templates"
	Other       Word = "other"
)

// Words are all of them, for the test of the copy.
var Words = []Word{Preferences, PaidBills, Keep, Everyday, Debts, Leftover, RoundUps, Taxes, Retirement, Reports, Menu, Views, Templates, Other}

// Thing is one of them.
type Thing struct {
	Kind Kind
	// ID is that of the record, or the name of the value.
	ID   string
	Name string
}

// value is a saved value that figures depend on, with the parser that says whether it can be read.
type value struct {
	space kernel.Keyspace
	name  string
	word  Word
	read  func(raw string) error
}

func as[T any](raw string) error { return json.Unmarshal([]byte(raw), new(T)) }

func by[T any](parse func(raw string) (T, error)) func(raw string) error {
	return func(raw string) error { _, err := parse(raw); return err }
}

// preferences also refuses a payday that is no day: weeks would be counted from another one than the saved.
func preferences(raw string) error {
	if !strings.HasPrefix(strings.TrimSpace(raw), "{") {
		return kernel.ErrNotFound
	}
	var p prefs.Prefs
	if err := json.Unmarshal([]byte(raw), &p); err != nil {
		return err
	}
	if p.PayCycleAnchor != "" && kernelread.Payday(p).IsZero() {
		return kernel.ErrNotFound
	}
	return nil
}

var values = []value{
	{kernel.SettingValues, kernelread.PreferencesKey, Preferences, preferences},
	{kernel.Values, bills.PaidKey, PaidBills, by(bills.Paid)},
	{kernel.Values, bills.KeepKey, Keep, func(raw string) error {
		_, err := bills.Keep(raw, "", "", "")
		return err
	}},
	{kernel.Values, bills.PlanKey, Keep, by(bills.ParsePlan)},
	{kernel.Values, bills.PlanningKey, Keep, as[struct {
		Runway int64 `json:"runwayBufferMinor"`
		Afford int64 `json:"affordReserveMinor"`
	}]},
	{kernel.Values, budgeting.FlexPlanKey, Everyday, func(raw string) error {
		_, err := budgeting.ReadFlexPlan(raw, money.Money{})
		return err
	}},
	{kernel.Values, kernelread.DebtPlanKey, Debts, as[struct {
		Strategy string `json:"defaultStrategy"`
		Extra    int64  `json:"defaultExtraMinor"`
		Currency string `json:"extraCurrency"`
	}]},
	{kernel.Values, "cashflux:budgets:sweepconfig", Leftover, as[budgeting.SweepConfig]},
	{kernel.Values, roundups.RuleKey, RoundUps, by(roundups.ParseRule)},
	{kernel.SettingValues, retirement.PlanKey, Retirement, by(retirement.ParsePlan)},
}

// words are those of the other values, by the start of their name.
var words = []struct {
	start string
	word  Word
}{
	{"cashflux:tax", Taxes}, {"cashflux:report", Reports}, {"cashflux:saved-reports", Reports}, {"cashflux:saved-scopes", Reports},
	{"cashflux:nav-menu:", Menu}, {"cashflux:saved-txn-views", Views}, {"cashflux:todo-views", Views}, {"cashflux:txntemplates", Templates},
}

// Of returns all of them, what figures depend on first.
func Of(r kernel.Reader, now time.Time) ([]Thing, error) {
	household, err := kernel.Settings(r)
	if err != nil {
		return nil, err
	}
	var out []Thing
	for _, code := range household.Unreadable() {
		if code != household.BaseCurrency {
			out = append(out, Thing{Kind: Rate, ID: code, Name: code})
		}
	}
	values, err := saved(r)
	if err != nil {
		return nil, err
	}
	records, err := records(r, now)
	return append(append(out, values...), records...), err
}

func records(r kernel.Reader, now time.Time) ([]Thing, error) {
	accounts, err := kernel.ByID(r, kernel.Accounts)
	if err != nil {
		return nil, err
	}
	var out []Thing
	err = kernel.EachRef(r, kernel.Transactions, func(t *domain.Transaction) error {
		if account, ok := accounts[t.AccountID]; ok && !ledger.Countable(account, t.Amount) {
			out = append(out, Thing{Kind: Entry, ID: t.ID, Name: cmp.Or(strings.TrimSpace(t.Payee), strings.TrimSpace(t.Desc))})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	goals, err := goalbook.All(r, dateutil.CalendarDayUTC(now))
	if err != nil {
		return nil, err
	}
	for _, g := range goals {
		if _, fine := goalplan.Usable(g); !fine {
			out = append(out, Thing{Kind: Goal, ID: g.ID, Name: strings.TrimSpace(g.Name)})
		}
	}
	account := func(id string) (domain.Account, bool) { a, ok := accounts[id]; return a, ok }
	err = kernel.EachRef(r, kernel.Earmarks, func(e *domain.Earmark) error {
		if !waiting.InItsCurrency(*e, account) {
			out = append(out, Thing{Kind: Waiting, ID: e.ID, Name: strings.TrimSpace(accounts[e.DestinationID].Name)})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	liveBudgets, err := kernelread.LiveBudgets(r)
	if err != nil {
		return nil, err
	}
	for _, b := range liveBudgets {
		if budgeting.Unusable(b) != nil {
			out = append(out, Thing{Kind: Budget, ID: b.ID, Name: strings.TrimSpace(b.Name)})
		}
	}
	return out, nil
}

func saved(r kernel.Reader) ([]Thing, error) {
	var out []Thing
	seen := map[string]bool{}
	for _, v := range values {
		raw, _, err := kernel.Stored(r, v.space, v.name)
		if err != nil {
			return nil, err
		}
		if strings.TrimSpace(raw) != "" && v.read(raw) != nil {
			seen[v.name] = true
			out = append(out, Thing{Kind: Saved, ID: v.name, Name: string(v.word)})
		}
	}
	cut, err := kernel.Unreadable(r)
	if err != nil {
		return nil, err
	}
	for _, name := range cut {
		if !seen[name] { // a file can have the same name among both kinds of values
			seen[name] = true
			out = append(out, Thing{Kind: Saved, ID: name, Name: string(wordOf(name))})
		}
	}
	return out, nil
}

func wordOf(name string) Word {
	at := slices.IndexFunc(words, func(w struct {
		start string
		word  Word
	}) bool {
		return strings.HasPrefix(name, w.start)
	})
	if at < 0 {
		return Other
	}
	return words[at].word
}

// Renew removes a saved value that nobody can read, so that the usual one counts until somebody chooses again.
func Renew(tx *kernel.Tx, name string) error {
	all, err := saved(tx)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(all, func(thing Thing) bool { return thing.ID == name }) {
		return kernel.ErrNotFound
	}
	for _, space := range []kernel.Keyspace{kernel.Values, kernel.SettingValues} {
		if err := kernel.ClearValue(tx, space, name); err != nil {
			return err
		}
	}
	return nil
}
