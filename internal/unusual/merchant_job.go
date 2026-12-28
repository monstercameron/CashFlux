// SPDX-License-Identifier: MIT

package unusual

import (
	"math"
	"sort"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/payeebase"
)

// MerchantFinding is the legacy notification rule's leave-one-out median result.
// Unlike the chronological robust detector, its baseline includes all other
// expenses at the merchant. Keeping this separate preserves notification rules.
type MerchantFinding struct {
	Transaction               domain.Transaction
	AmountMinor, TypicalMinor int64
}

type merchantValue struct {
	minor int64
	index int
}
type merchantHistory struct{ values []merchantValue }

// merchantItem is an expense that is compared, as its place in the transactions: a copy of every one
// would take as much memory as the ledger.
type merchantItem struct {
	at    int
	minor int64
	key   string
}

// merchantPhase is what a MerchantJob is doing.
type merchantPhase int

const (
	readingExpenses merchantPhase = iota
	rankingMerchants
	comparingExpenses
	merchantsDone
)

// MerchantJob bounds the notification detector's indexing, sorting and evaluation
// work. Each merchant is sorted once; excluding a candidate's rank is O(1).
type MerchantJob struct {
	transactions           []domain.Transaction
	counts                 func(*domain.Transaction) bool
	floor                  int64
	since                  time.Time
	rates                  currency.Rates
	phase                  merchantPhase
	position, rankPosition int
	items                  []merchantItem
	keys                   []string
	named                  map[string]string // the key of a name, worked out once
	ranks                  []int
	groups                 map[string]*merchantHistory
	sorter                 *mergeJob[merchantValue]
	findings               []MerchantFinding
	err                    error
}

// NewMerchantJob creates the legacy notification job without scanning input. Only transactions that
// counts reports true for are looked at; nil is all of them.
func NewMerchantJob(transactions []domain.Transaction, counts func(*domain.Transaction) bool, floor int64, since time.Time, rates currency.Rates) *MerchantJob {
	n := 0
	if floor > 0 {
		n = len(transactions)
	}
	return &MerchantJob{
		transactions: transactions, counts: counts, floor: floor, since: since, rates: rates,
		groups: map[string]*merchantHistory{},
		items:  make([]merchantItem, 0, n),
		named:  map[string]string{},
		ranks:  make([]int, 0, n),
	}
}

// keyOf is payeebase.Key. A household pays the same payees over and over.
func (j *MerchantJob) keyOf(t *domain.Transaction) string {
	name := t.Payee
	if strings.TrimSpace(name) == "" {
		name = t.Desc
	}
	key, known := j.named[name]
	if !known {
		key = payeebase.Key(domain.Transaction{Payee: name})
		j.named[name] = key
	}
	return key
}

// Step performs at most work input, merge, rank or candidate operations.
func (j *MerchantJob) Step(work int) bool {
	if j.floor <= 0 {
		j.phase = merchantsDone
	}
	for ; work > 0 && j.phase < merchantsDone; work-- {
		switch j.phase {
		case readingExpenses:
			j.readExpense()
		case rankingMerchants:
			j.rankMerchant()
		case comparingExpenses:
			j.compareExpense()
		}
	}
	return j.phase == merchantsDone
}

func (j *MerchantJob) readExpense() {
	if j.position == len(j.transactions) {
		sort.Strings(j.keys)
		j.phase, j.position = rankingMerchants, 0
		return
	}
	at := j.position
	t := &j.transactions[at]
	j.position++
	if j.counts != nil && !j.counts(t) || !t.IsExpense() {
		return
	}
	key := j.keyOf(t)
	if key == "" {
		return
	}
	amount, err := j.rates.Convert(t.Amount.Abs(), j.rates.Base)
	if err != nil {
		j.err, j.phase = err, merchantsDone
		return
	}
	group := j.groups[key]
	if group == nil {
		group = &merchantHistory{}
		j.groups[key] = group
		j.keys = append(j.keys, key)
	}
	group.values = append(group.values, merchantValue{minor: amount.Amount, index: len(j.items)})
	j.items = append(j.items, merchantItem{at: at, minor: amount.Amount, key: key})
	j.ranks = append(j.ranks, 0)
}

// rankMerchant sorts the expenses at a merchant and then writes down the rank of each.
func (j *MerchantJob) rankMerchant() {
	if j.position == len(j.keys) {
		j.phase, j.position = comparingExpenses, 0
		return
	}
	group := j.groups[j.keys[j.position]]
	if j.sorter == nil {
		j.sorter = newMergeJob(group.values, func(a, b merchantValue) bool { return a.minor < b.minor })
	}
	if !j.sorter.step() {
		return
	}
	group.values = j.sorter.values
	if j.rankPosition < len(group.values) {
		j.ranks[group.values[j.rankPosition].index] = j.rankPosition
		j.rankPosition++
		return
	}
	j.sorter, j.rankPosition = nil, 0
	j.position++
}

func (j *MerchantJob) compareExpense() {
	if j.position == len(j.items) {
		j.phase = merchantsDone
		return
	}
	i := j.position
	j.position++
	item := j.items[i]
	group := j.groups[item.key].values
	others := len(group) - 1
	if j.transactions[item.at].Date.Before(j.since) || item.minor < j.floor || others < payeebase.MinHistory {
		return
	}
	at := func(rank int) int64 {
		if rank >= j.ranks[i] {
			rank++
		}
		return group[rank].minor
	}
	typical := at(others / 2)
	if others%2 == 0 {
		low := at(others/2 - 1)
		typical = low + (typical-low)/2
	}
	if typical <= 0 || typical > math.MaxInt64/3 || item.minor < 3*typical {
		return
	}
	j.findings = append(j.findings, MerchantFinding{Transaction: j.transactions[item.at], AmountMinor: item.minor, TypicalMinor: typical})
}

// Findings returns complete results only after Step completes successfully.
func (j *MerchantJob) Findings() []MerchantFinding {
	if j.phase != merchantsDone || j.err != nil {
		return nil
	}
	return j.findings
}

// Err reports a currency-conversion failure; failed jobs publish no findings.
func (j *MerchantJob) Err() error { return j.err }
