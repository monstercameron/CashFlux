// SPDX-License-Identifier: MIT

package events

import (
	"cmp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/monstercameron/CashFlux/internal/counted"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/payeealias"
)

const (
	// shortDays is how long an event can be for what is paid on its days to be most likely for it: two
	// weeks away. A longer one, such as a new kitchen, goes on beside the household's usual spending.
	shortDays = 14
	// longWord is how many letters a word of an event's name needs to say something. In a name of shorter
	// words the longest ones do.
	longWord = 4
)

// books is what the area reads. taken and left are by event, then by transaction.
type books struct {
	r            kernel.Reader
	today        time.Time
	rates        currency.Rates
	counter      counted.Counter
	transactions []domain.Transaction
	byID         map[string]domain.Transaction
	events       map[string]domain.Event
	accounts     map[string]domain.Account
	categories   map[string]domain.Category
	links        []domain.TxnLink
	taken, left  map[string]map[string]bool
	names        *payeealias.Resolver
}

func readBooks(r kernel.Reader, today time.Time) (*books, error) {
	b := &books{r: r, today: dateutil.CalendarDayUTC(today)}
	household, err := kernel.Settings(r)
	if err != nil {
		return nil, err
	}
	b.rates = household.RatesIn(household.BaseCurrency)
	if b.transactions, err = kernel.List(r, kernel.Transactions); err != nil {
		return nil, err
	}
	b.byID = make(map[string]domain.Transaction, len(b.transactions))
	for _, t := range b.transactions {
		b.byID[t.ID] = t
	}
	if b.events, err = kernel.ByID(r, kernel.Events); err != nil {
		return nil, err
	}
	if b.accounts, err = kernel.ByID(r, kernel.Accounts); err != nil {
		return nil, err
	}
	if b.categories, err = kernel.ByID(r, kernel.Categories); err != nil {
		return nil, err
	}
	if b.links, err = kernel.List(r, kernel.TxnLinks); err != nil {
		return nil, err
	}
	b.taken, b.left = members(b.links, domain.TxnLinkEventTxn), members(b.links, domain.TxnLinkNotInEvent)
	b.counter = newCounter(b.transactions, b.links, b.rates, b.today)
	aliases, err := kernel.List(r, kernel.PayeeAliases)
	if err != nil {
		return nil, err
	}
	b.names = payeealias.NewResolver(aliases)
	return b, nil
}

// newCounter builds a counted.Counter as of today using only transactions named by refund pairs,
// matching how Transactions counts an event.
func newCounter(all []domain.Transaction, links []domain.TxnLink, rates currency.Rates, today time.Time) counted.Counter {
	var need map[string]bool
	for _, link := range links {
		if link.Kind != domain.TxnLinkRefundPair {
			continue
		}
		for _, id := range link.TxnIDs {
			if need == nil {
				need = make(map[string]bool, 16)
			}
			need[id] = true
		}
	}
	var linked []domain.Transaction
	if len(need) > 0 {
		linked = make([]domain.Transaction, 0, len(need))
		for i := range all {
			if need[all[i].ID] {
				linked = append(linked, all[i])
			}
		}
	}
	return counted.NewAsOf(linked, links, rates, today)
}

func isLater(t domain.Transaction, today time.Time) bool {
	return dateutil.CalendarDayUTC(t.Date).After(today)
}

func isLeftOut(t domain.Transaction, today time.Time) bool {
	return !isLater(t, today) && t.ExcludeFromReports && !t.IsBalanceCheckpoint()
}

// countedAmount returns what t counts for in an event on today, or counts=false when it is a
// transfer, dated after today, left out of reports, or a balance correction.
func countedAmount(counter counted.Counter, t domain.Transaction, today time.Time) (amount money.Money, counts bool, err error) {
	if t.IsTransfer() || isLater(t, today) {
		return money.Money{}, false, nil
	}
	entry, err := counter.Count(t)
	if err != nil {
		return money.Money{}, false, err
	}
	if entry.Kind != counted.Spent && entry.Kind != counted.Income {
		return money.Money{}, false, nil
	}
	if entry.NoRate {
		return entry.Own, true, nil
	}
	return entry.Value, true, nil
}

// members returns the transactions that links of a kind tie to every event.
func members(links []domain.TxnLink, kind domain.TxnLinkKind) map[string]map[string]bool {
	out := make(map[string]map[string]bool)
	for _, link := range links {
		if id := link.Primary(); link.Kind == kind && link.EventID != "" && id != "" {
			put(out, link.EventID, id)
		}
	}
	return out
}

func put(sets map[string]map[string]bool, eventID, transactionID string) {
	if sets[eventID] == nil {
		sets[eventID] = make(map[string]bool)
	}
	sets[eventID][transactionID] = true
}

// newest returns the transactions, latest day first.
func (b *books) newest() []domain.Transaction {
	return slices.SortedStableFunc(slices.Values(b.transactions), func(x, y domain.Transaction) int {
		return cmp.Or(dateutil.DayStart(y.Date).Compare(dateutil.DayStart(x.Date)), strings.Compare(x.ID, y.ID))
	})
}

func (b *books) payee(t domain.Transaction) string {
	return b.names.Resolve(cmp.Or(strings.TrimSpace(t.Payee), strings.TrimSpace(t.Desc)))
}

// placeOf returns where a transaction stands with an event, and false when it has nothing to do with
// it. Transfers move money between the household's own accounts, a correction of a balance moves none,
// and income arrives whether or not there is an event, so none of these is proposed. A refund is: its
// category is one for spending.
func (b *books) placeOf(event domain.Event, t domain.Transaction) (Place, bool) {
	switch {
	case t.IsTransfer():
		return "", false
	case b.taken[event.ID][t.ID]:
		return Taken, true
	case b.left[event.ID][t.ID]:
		return Left, event.Covers(t.Date)
	}
	return Proposed, !t.OnlyCorrects() && b.categories[t.CategoryID].Kind != domain.KindIncome && event.Covers(t.Date)
}

// proposed counts the payments that wait for an answer.
func (b *books) proposed(event domain.Event) int {
	count := 0
	for _, t := range b.transactions {
		if place, on := b.placeOf(event, t); on && place == Proposed {
			count++
		}
	}
	return count
}

// why says what speaks for a payment, the strongest reason first.
func (b *books) why(words []string, t domain.Transaction) Why {
	switch {
	case shares(words, b.payee(t)+" "+t.Payee+" "+t.Desc+" "+strings.Join(domain.PersonTags(t.Tags), " ")):
		return WhyName
	case shares(words, b.categories[t.CategoryID].Name):
		return WhyCategory
	}
	return WhyDays
}

// suggested reports whether a payment is most likely part of an event.
func suggested(event domain.Event, why Why) bool { return why != WhyDays || isShort(event) }

func isShort(event domain.Event) bool {
	return !event.End.IsZero() && event.End.Before(event.Start.AddDate(0, 0, shortDays))
}

// wordsOf returns the words of an event's name that a payment for it may have too.
func wordsOf(name string) []string {
	words, need := split(name), 0
	for _, word := range words {
		need = min(longWord, max(need, utf8.RuneCountInString(word)))
	}
	return slices.DeleteFunc(words, func(word string) bool { return utf8.RuneCountInString(word) < need })
}

func shares(words []string, text string) bool {
	of := split(text)
	return slices.ContainsFunc(words, func(word string) bool { return slices.Contains(of, word) })
}

func split(text string) []string {
	return strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsMark(r) && !unicode.IsDigit(r) })
}
