// SPDX-License-Identifier: MIT

package randomtest

import (
	"fmt"
	"maps"
	"math/big"
	"math/rand/v2"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
)

// txPencil is an independent rational-arithmetic household model used to verify Transactions and
// sibling pages without sharing calculation code with the app.
var pencilToday = time.Date(2026, time.March, 18, 0, 0, 0, 0, time.UTC)

var pencilDecimals = map[string]int64{"USD": 100, "EUR": 100, "CHF": 100, "JPY": 1, "KWD": 1000}

type pencilLine struct {
	category, member string
	minor            int64
}

type pencilEntry struct {
	id, account, to, pair string
	day                   time.Time
	minor                 int64
	lines                 []pencilLine
	split                 bool
	members               []string
	payee                 string
	leftOut, corrects     bool
	moneyBack, cleared    bool
	refundOf              string
	createdAt             int
}

type pencilAccount struct {
	id, currency, owner string
	opening             int64
	debt, archived      bool
}

type txPencil struct {
	base     string
	rates    map[string]*big.Rat
	accounts map[string]pencilAccount
	entries  []pencilEntry
	parents  map[string]string
	income   map[string]bool
}

type pencilView struct {
	from, to   time.Time
	accounts   []string
	categories []string
	members    []string
	flow       transactions.Flow
	state      transactions.State
	min, max   *int64
	shop       string
}

type pencilCount struct {
	entry    pencilEntry
	part     bool
	listed   int64
	kind     string
	value    int64
	noRate   bool
	currency string
}

type pencilSum struct {
	spent, in, moved int64
	missing          map[string]bool
	count            int
}

func halfAway(r *big.Rat) int64 {
	neg := r.Sign() < 0
	x := new(big.Rat).Abs(r)
	x.Add(x, big.NewRat(1, 2))
	q := new(big.Int).Quo(x.Num(), x.Denom())
	if neg {
		return -q.Int64()
	}
	return q.Int64()
}

func (p *txPencil) inBase(minor int64, currency string) (int64, bool) {
	if currency == p.base {
		return minor, true
	}
	rate, ok := p.rates[currency]
	if !ok {
		return 0, minor == 0
	}
	r := new(big.Rat).Mul(big.NewRat(minor, pencilDecimals[currency]), rate)
	r.Mul(r, big.NewRat(pencilDecimals[p.base], 1))
	return halfAway(r), true
}

func (e pencilEntry) later() bool { return e.day.After(pencilToday) }

func (p *txPencil) byID(id string) *pencilEntry {
	for i := range p.entries {
		if p.entries[i].id == id {
			return &p.entries[i]
		}
	}
	return nil
}

func size64(n int64) int64 {
	if n < 0 {
		return -n
	}
	return n
}

func (p *txPencil) nets() map[string]int64 {
	net := map[string]int64{}
	for _, e := range p.entries {
		net[e.id] = e.minor
	}
	var refunds []pencilEntry
	for _, e := range p.entries {
		if e.refundOf != "" {
			refunds = append(refunds, e)
		}
	}
	sort.Slice(refunds, func(i, j int) bool { return refunds[i].createdAt < refunds[j].createdAt })
	room := map[string]int64{}
	for _, r := range refunds {
		buy := p.byID(r.refundOf)
		if buy.leftOut || r.leftOut {
			continue
		}
		if _, ok := room[buy.id]; !ok {
			room[buy.id] = size64(buy.minor)
		}
		take := min(room[buy.id], r.minor)
		room[buy.id] -= take
		if r.later() || buy.later() {
			continue
		}
		net[buy.id] += take
		net[r.id] -= take
	}
	return net
}

func (p *txPencil) count(e pencilEntry, net int64, fits func(pencilLine) bool) (pencilCount, bool) {
	code := p.accounts[e.account].currency
	out := pencilCount{entry: e, currency: code}
	switch {
	case e.leftOut || e.corrects:
		out.kind = "nothing"
	case e.to != "":
		out.kind = "moved"
	case e.minor < 0, e.moneyBack && net == e.minor:
		out.kind = "spent"
	default:
		out.kind = "in"
	}
	var before, whole int64
	var kept int
	for _, l := range e.lines {
		part := l.minor
		if net != e.minor {
			part = l.minor * net / e.minor
		}
		whole += part
		now, ok := p.inBase(whole, code)
		out.noRate = out.noRate || !ok
		if fits(l) {
			out.value += now - before
			out.listed += l.minor
			kept++
		}
		before = now
	}
	out.part = kept < len(e.lines)
	return out, kept > 0
}

func (p *txPencil) within(category string, wanted []string) bool {
	if _, known := p.parents[category]; !known {
		return slices.Contains(wanted, transactions.None)
	}
	for at := category; at != ""; at = p.parents[at] {
		if slices.Contains(wanted, at) {
			return true
		}
	}
	return false
}

func (p *txPencil) whose(e pencilEntry, l pencilLine) []string {
	switch {
	case l.member != "":
		return []string{l.member}
	case len(e.members) > 0:
		return e.members
	case p.accounts[e.account].owner != "":
		return []string{p.accounts[e.account].owner}
	}
	return []string{transactions.None}
}

func (p *txPencil) find(v pencilView) []pencilCount {
	nets := p.nets()
	out := map[string]pencilCount{}
	for _, e := range p.entries {
		if !p.matchesView(e, v) {
			continue
		}
		c, ok := p.count(e, nets[e.id], func(l pencilLine) bool {
			return (len(v.categories) == 0 || p.within(l.category, v.categories)) &&
				(len(v.members) == 0 || slices.ContainsFunc(p.whose(e, l), func(m string) bool { return slices.Contains(v.members, m) }))
		})
		if !ok {
			continue
		}
		if v.min != nil || v.max != nil {
			amount, ok := p.inBase(size64(c.listed), c.currency)
			if !ok && c.listed != 0 || v.min != nil && amount < *v.min || v.max != nil && amount > *v.max {
				continue
			}
		}
		out[e.id] = c
	}
	var list []pencilCount
	for _, c := range out {
		if c.entry.to != "" && c.entry.pair != "" && c.entry.minor > 0 {
			if _, both := out[c.entry.pair]; both {
				continue
			}
		}
		list = append(list, c)
	}
	sort.Slice(list, func(i, j int) bool {
		if !list[i].entry.day.Equal(list[j].entry.day) {
			return list[i].entry.day.After(list[j].entry.day)
		}
		return list[i].entry.id < list[j].entry.id
	})
	return list
}

func (p *txPencil) matchesView(e pencilEntry, v pencilView) bool {
	if !v.from.IsZero() && e.day.Before(v.from) || !v.to.IsZero() && e.day.After(v.to) {
		return false
	}
	if len(v.accounts) > 0 && !slices.Contains(v.accounts, e.account) ||
		len(v.categories) > 0 && (e.to != "" || e.corrects) ||
		v.shop != "" && (e.to != "" || e.payee != v.shop) {
		return false
	}
	flow := transactions.In
	switch {
	case e.corrects:
		flow = transactions.Correction
	case e.to != "":
		flow = transactions.Moved
	case e.minor < 0:
		flow = transactions.Out
	}
	if v.flow != "" && v.flow != flow {
		return false
	}
	switch v.state {
	case transactions.Cleared:
		return e.cleared
	case transactions.Uncleared:
		return !e.cleared
	case transactions.LeftOut:
		return e.leftOut && !e.corrects
	}
	return true
}

func pencilTotal(list []pencilCount) pencilSum {
	out := pencilSum{missing: map[string]bool{}, count: len(list)}
	for _, c := range list {
		if c.entry.later() || c.kind == "nothing" {
			continue
		}
		if c.noRate {
			out.missing[c.currency] = true
			continue
		}
		switch c.kind {
		case "spent":
			out.spent -= c.value
		case "in":
			out.in += c.value
		case "moved":
			out.moved += size64(c.value)
		}
	}
	return out
}

func newTxPencil(r *rand.Rand, entries int) *txPencil {
	rat := func(text string) *big.Rat { x, _ := new(big.Rat).SetString(text); return x }
	p := &txPencil{
		base:     oneOf(r, "USD", "USD", "USD", "JPY", "KWD"),
		rates:    map[string]*big.Rat{},
		accounts: map[string]pencilAccount{},
		parents:  map[string]string{"food": "", "groceries": "food", "bakery": "groceries", "fun": "", "home": "", "pay": ""},
		income:   map[string]bool{"pay": true},
	}
	inUSD := map[string]string{"USD": "1", "EUR": oneOf(r, "1.0837", "1.1", "0.93517"), "JPY": oneOf(r, "0.006713", "0.01"), "KWD": oneOf(r, "3.2519", "3.25")}
	for code, text := range inUSD {
		if code == p.base {
			continue
		}
		if p.base == "USD" {
			p.rates[code] = rat(text)
			continue
		}
		q := new(big.Rat).Quo(rat(text), rat(inUSD[p.base]))
		q, _ = new(big.Rat).SetString(q.FloatString(6))
		p.rates[code] = q
	}
	if sometimes(r, 4) {
		delete(p.rates, "EUR")
	}
	for _, a := range []pencilAccount{
		{id: "usd", currency: "USD"}, {id: "anas", currency: "USD", owner: "ana"}, {id: "eur", currency: "EUR"},
		{id: "jpy", currency: "JPY"}, {id: "kwd", currency: "KWD", owner: "ben"}, {id: "chf", currency: "CHF"},
		{id: "card", currency: "USD", debt: true}, {id: "loan", currency: "EUR", debt: true}, {id: "old", currency: "USD", archived: true},
	} {
		a.opening = r.Int64N(5000_00) - 500_00
		if a.debt {
			a.opening = -size64(a.opening)
		}
		p.accounts[a.id] = a
	}
	ids := slices.Sorted(maps.Keys(p.accounts))
	for i := range entries {
		p.addRandomEntry(r, i, ids)
	}
	return p
}

func (p *txPencil) addRandomEntry(r *rand.Rand, i int, ids []string) {
	pickDay := func() time.Time {
		if sometimes(r, 5) {
			return oneOf(r,
				time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC),
				time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC), time.Date(2026, 2, 28, 0, 0, 0, 0, time.UTC),
				time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 3, 31, 0, 0, 0, 0, time.UTC), pencilToday)
		}
		return time.Date(2025, 12, 15, 0, 0, 0, 0, time.UTC).AddDate(0, 0, r.IntN(115))
	}
	cat := func() string { return oneOf(r, "food", "groceries", "bakery", "fun", "home", "", "gone") }
	e := pencilEntry{
		id: fmt.Sprintf("e%03d", i), account: ids[r.IntN(len(ids))], day: pickDay(),
		payee: oneOf(r, "Market", "Cafe", "Garage"), cleared: sometimes(r, 2), leftOut: sometimes(r, 8), createdAt: i,
		minor: -(1 + r.Int64N(300_00)),
	}
	if sometimes(r, 4) {
		e.members = oneOf(r, []string{"ana"}, []string{"ben"}, []string{"ana", "ben"})
	}
	e.lines = []pencilLine{{category: cat(), minor: e.minor}}
	switch r.IntN(10) {
	case 0:
		e.minor = -e.minor
		e.lines = []pencilLine{{category: oneOf(r, "pay", "pay", ""), minor: e.minor}}
	case 1:
		e.minor, e.moneyBack = -e.minor, true
		e.lines = []pencilLine{{category: cat(), minor: e.minor}}
	case 2, 3:
		e.lines, e.minor, e.split = nil, 0, true
		for range 2 + r.IntN(3) {
			c := cat()
			if c == "gone" {
				c = ""
			}
			l := pencilLine{category: c, member: oneOf(r, "", "", "ana", "ben"), minor: -4 * (1 + r.Int64N(50_00))}
			e.lines, e.minor = append(e.lines, l), e.minor+l.minor
		}
		if sometimes(r, 4) {
			l := pencilLine{category: "home", minor: 4}
			e.lines, e.minor = append(e.lines, l), e.minor+l.minor
		}
	case 4, 5:
		// Always emit both balanced legs so generated households keep valid transfer pairs.
		e.to = ids[r.IntN(len(ids))]
		for e.to == e.account {
			e.to = ids[r.IntN(len(ids))]
		}
		e.lines = []pencilLine{{minor: e.minor}}
		o := e
		o.id, o.account, o.to, o.minor = e.id+"-in", e.to, e.account, -e.minor
		if p.accounts[o.account].currency != p.accounts[e.account].currency {
			o.minor = 1 + r.Int64N(300_00)
		}
		if sometimes(r, 4) {
			o.day = e.day.AddDate(0, 0, 1+r.IntN(2))
		}
		o.lines = []pencilLine{{minor: o.minor}}
		o.pair, e.pair = e.id, o.id
		p.entries = append(p.entries, o)
	case 6:
		if sometimes(r, 3) {
			e.corrects, e.leftOut, e.lines = true, false, []pencilLine{{minor: e.minor}}
		}
	case 7:
		p.attachRandomRefund(r, &e)
	}
	p.entries = append(p.entries, e)
}

func (p *txPencil) attachRandomRefund(r *rand.Rand, e *pencilEntry) {
	var buys []pencilEntry
	for _, b := range p.entries {
		if b.to == "" && !b.corrects && b.minor < 0 {
			buys = append(buys, b)
		}
	}
	if len(buys) == 0 {
		return
	}
	b := buys[r.IntN(len(buys))]
	taken := slices.ContainsFunc(p.entries, func(x pencilEntry) bool { return x.refundOf == b.id })
	if b.split && taken {
		return
	}
	e.refundOf, e.account = b.id, b.account
	e.minor = 1 + r.Int64N(size64(b.minor)+100)
	if b.split {
		e.minor = oneOf(r, size64(b.minor)/4, size64(b.minor)/2, size64(b.minor), size64(b.minor)+77)
	}
	e.moneyBack = sometimes(r, 2)
	e.lines = []pencilLine{{category: "", minor: e.minor}}
}

func pencilMissing(m map[string]bool) string { return strings.Join(slices.Sorted(maps.Keys(m)), ",") }

func oneOf[T any](r *rand.Rand, from ...T) T { return from[r.IntN(len(from))] }

func sometimes(r *rand.Rand, one int) bool { return r.IntN(one) == 0 }
