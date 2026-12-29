// SPDX-License-Identifier: MIT

package apphost

import (
	"encoding/json"
	"fmt"
	"maps"
	"math/big"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
)

// A notebook is what somebody would write down who keeps a household on paper: what each account began with, what
// moved it on which day, and what was said about its balance. Everything the pages say is worked out from it anew, in
// whole numbers and fractions. No calculation of the app is used, only its commands and its answers.
type notebook struct {
	Accounts []paperAccount
	Entries  []paperEntry
	Groups   []paperGroup
}

// paperAccount is one account. Amounts are as a person reads them, so money owed is negative.
type paperAccount struct {
	ID, Name, Currency string
	Kind               string // cash, cards, loans, invested or property
	Opening, Limit     int64
	Owner              string // empty for everybody's
	Shares             map[string]int
	Bank               string
	Away, LeftOut      bool
	Said               []paperSaid
}

// paperSaid is a balance that somebody said for the end of a day.
type paperSaid struct {
	Day    time.Time
	Amount int64
	// Known are the entries of that day that were there when it was said on the day itself. Nil means that it was said
	// later: then every entry of the day is in it.
	Known []string
}

// paperEntry is what moved an account. Both sides of a transfer have the same Group.
type paperEntry struct {
	ID, Account, Group string
	Day                time.Time
	Amount             int64
	Cleared, LeftOut   bool
}

func (n notebook) clone() notebook {
	out := notebook{Accounts: slices.Clone(n.Accounts), Entries: slices.Clone(n.Entries), Groups: slices.Clone(n.Groups)}
	for i := range out.Accounts {
		out.Accounts[i].Said, out.Accounts[i].Shares = slices.Clone(out.Accounts[i].Said), maps.Clone(out.Accounts[i].Shares)
	}
	return out
}

func (n *notebook) account(id string) *paperAccount {
	return &n.Accounts[slices.IndexFunc(n.Accounts, func(a paperAccount) bool { return a.ID == id })]
}

// on is what an account holds at the end of a day: what was last said until then, with what came after.
func (n notebook) on(a paperAccount, day time.Time) int64 {
	sum, from, known := a.Opening, time.Time{}, []string(nil)
	for _, said := range a.Said {
		if !said.Day.After(day) && !said.Day.Before(from) {
			sum, from, known = said.Amount, said.Day, said.Known
		}
	}
	for _, e := range n.Entries {
		if e.Account != a.ID || e.Day.After(day) {
			continue
		}
		later := e.Day.After(from) || e.Day.Equal(from) && known != nil && !slices.Contains(known, e.ID)
		if from.IsZero() || later {
			sum += e.Amount
		}
	}
	return sum
}

// matched is what the ticked entries up to a day come to.
func (n notebook) matched(a paperAccount, day time.Time) int64 {
	sum := a.Opening
	for _, e := range n.Entries {
		if e.Account == a.ID && e.Cleared && !e.Day.After(day) {
			sum += e.Amount
		}
	}
	return sum
}

// sees reports whether an account is in the view of a member.
func (a paperAccount) sees(member string) bool {
	return member == "" || a.Owner == "" || a.Owner == member && len(a.Shares) == 0 || a.Shares[member] > 0
}

// table is what one unit of each currency is worth in the main one, as the exported file has it.
type table struct {
	base  string
	rates map[string]*big.Rat
}

func (e *books) table() table {
	e.t.Helper()
	var file struct {
		Settings struct {
			BaseCurrency string                     `json:"baseCurrency"`
			FXRates      map[string]json.RawMessage `json:"fxRates"`
		} `json:"settings"`
	}
	e.ok(json.Unmarshal(e.file(), &file))
	out := table{base: file.Settings.BaseCurrency, rates: map[string]*big.Rat{file.Settings.BaseCurrency: big.NewRat(1, 1)}}
	for code, text := range file.Settings.FXRates {
		if rate, ok := new(big.Rat).SetString(strings.Trim(string(text), `"`)); ok && code != out.base {
			out.rates[code] = rate
		}
	}
	return out
}

// coins are how many of the smallest coins make one unit.
func coins(code string) int64 {
	switch code {
	case "JPY":
		return 1
	case "KWD":
		return 1000
	}
	return 100
}

// halfAway rounds to a whole number, a half away from zero.
func halfAway(x *big.Rat) int64 {
	twice := new(big.Int).Mul(new(big.Int).Abs(x.Num()), big.NewInt(2))
	twice.Add(twice, x.Denom())
	twice.Quo(twice, new(big.Int).Mul(x.Denom(), big.NewInt(2)))
	return twice.Int64() * int64(x.Sign())
}

// worth is an amount in the main currency, and whether there is a rate.
func (t table) worth(minor int64, code string) (int64, bool) {
	if code == t.base {
		return minor, true
	}
	rate, ok := t.rates[code]
	if !ok {
		return 0, false
	}
	x := new(big.Rat).Mul(big.NewRat(minor, coins(code)), rate)
	return halfAway(x.Mul(x, big.NewRat(coins(t.base), 1))), true
}

// sum adds up amounts in the main currency and names the currencies that have no rate.
type sum struct {
	Amount  int64
	Missing []string
	Any     bool
}

func (t table) add(s *sum, minor int64, code string) {
	worth, ok := t.worth(minor, code)
	switch {
	case ok:
		s.Amount, s.Any = s.Amount+worth, true
	case minor != 0 && !slices.Contains(s.Missing, code):
		s.Missing = append(s.Missing, code)
		slices.Sort(s.Missing)
	}
}

// household is a notebook beside the app that keeps the same household.
type notedHousehold struct {
	*books
	rnd      *rand.Rand
	paper    notebook
	seen     map[string]int
	n        int
	steps    []string // what happened, to tell when something differs
	receipts []noted
	// forms says that half done statements are compared, too. They are no part of the history: a form is gone with its
	// account, and when a change is taken back in its message and brought back in Activity.
	forms bool
}

func (h *notedHousehold) today() time.Time {
	y, m, d := h.now.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

func (h *notedHousehold) id(prefix string) string {
	h.n++
	return fmt.Sprintf("%s%03d", prefix, h.n)
}

func (h *notedHousehold) wrong(format string, args ...any) {
	h.t.Helper()
	h.t.Errorf("%s\n  after %s", fmt.Sprintf(format, args...), strings.Join(h.steps, "\n  "))
	if h.t.Failed() {
		h.t.FailNow()
	}
}

var paperTypes = map[domain.AccountType]string{
	domain.TypeChecking: "cash", domain.TypeSavings: "cash", domain.TypeCash: "cash", domain.TypeCreditCard: "cards", domain.TypeLineOfCredit: "cards",
	domain.TypePersonalLoan: "loans", domain.TypeInvestment: "invested", domain.TypeProperty: "property",
}

func TestANotebookAgreesWithThePages(t *testing.T) {
	seen := map[string]int{}
	from, seeds := notebookSeeds()
	for seed := from; seed < from+seeds; seed++ {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			h := &notedHousehold{books: newBooks(t), rnd: rand.New(rand.NewPCG(seed, 0xACC2)), seen: seen}
			h.settle()
			h.live(24)
		})
	}
	t.Logf("seen: %v", seen)
}
