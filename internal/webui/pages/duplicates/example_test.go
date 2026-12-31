// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package duplicates_test

import (
	"context"
	"slices"
	"sync"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/duplicates"
	"github.com/monstercameron/CashFlux/internal/money"
)

// madeUp keeps made-up groups in memory. It knows just enough to show every state of the page: what
// is a duplicate, and what merging does to real records, is the kernel's to say.
type madeUp struct {
	lock   sync.Mutex
	groups []*sample
}

// sample is one group with what the page would learn about it.
type sample struct {
	duplicates.Comparison
	// accounts are what the entries change: one, or two for transfers. Balances have their sign.
	accounts []sampleAccount
	// first are the ids that are ticked at first; nil is all.
	first []string
}

type sampleAccount struct {
	id, name           string
	balance            int64
	owed, back         bool
	setByHand, reopens time.Time
}

var today = day(7, 6)

func day(month time.Month, d int) time.Time { return time.Date(2026, month, d, 0, 0, 0, 0, time.UTC) }

func (e *madeUp) Page(_ context.Context, view duplicates.View) (duplicates.Page, error) {
	e.lock.Lock()
	defer e.lock.Unlock()
	page := duplicates.Page{Today: today, CanEdit: true}
	if view.DocumentID != "" {
		page.File = "June.csv"
	}
	for _, s := range e.groups {
		inFile := page.File == "" || s.File == page.File || s.OtherFile == page.File
		switch {
		case !inFile && !s.Kept:
			page.Others++
		case !inFile:
		case s.Kept:
			page.Kept = append(page.Kept, s.Group)
		case s.Likely:
			page.Likely = append(page.Likely, s.Group)
		default:
			page.Unclear = append(page.Unclear, s.Group)
		}
	}
	page.Answer = answerOf(page)
	return page, nil
}

func answerOf(page duplicates.Page) duplicates.Answer {
	switch {
	case len(page.Likely) > 0:
		return duplicates.Answer{Case: duplicates.Likely, Count: len(page.Likely), First: page.Likely[0], Extra: extraOf(page.Likely)}
	case len(page.Unclear) > 0:
		return duplicates.Answer{Case: duplicates.Unclear, Count: len(page.Unclear), First: page.Unclear[0]}
	case len(page.Kept) > 0:
		return duplicates.Answer{Case: duplicates.Settled}
	}
	return duplicates.Answer{Case: duplicates.None}
}

func extraOf(groups []duplicates.Group) duplicates.Extra {
	sum, known := int64(0), false
	extra := duplicates.Extra{Off: duplicates.Unknown}
	for _, g := range groups {
		if g.Amount.Currency != "USD" {
			extra.Total.Missing = []string{g.Amount.Currency}
		} else if known = true; !g.Day.After(today) {
			sum += g.Amount.Amount * int64(len(g.Entries)-1)
		}
	}
	extra.Total.Amount = money.New(max(sum, -sum), "USD")
	switch {
	case known && sum < 0:
		extra.Off = duplicates.TooLow
	case known && sum > 0:
		extra.Off = duplicates.TooHigh
	case known:
		extra.Off = duplicates.Even
	}
	return extra
}

func (e *madeUp) find(id string) (*sample, error) {
	for _, s := range e.groups {
		if slices.ContainsFunc(s.Entries, func(entry duplicates.Entry) bool { return entry.TransactionID == id }) {
			return s, nil
		}
	}
	return nil, kernel.ErrNotFound
}

func (e *madeUp) Compare(_ context.Context, id string, ticked []string) (duplicates.Comparison, error) {
	e.lock.Lock()
	defer e.lock.Unlock()
	s, err := e.find(id)
	if err != nil {
		return duplicates.Comparison{}, err
	}
	if ticked == nil {
		ticked = s.first
	}
	out := s.Comparison
	out.Copies = slices.Clone(out.Copies)
	out.Today, out.CanEdit, out.Ticked, out.Lines = today, true, nil, s.lines()
	for _, entry := range out.Entries {
		if ticked == nil || slices.Contains(ticked, entry.TransactionID) {
			out.Ticked = append(out.Ticked, entry.TransactionID)
		}
	}
	extra := int64(len(out.Ticked) - 1)
	if extra < 1 {
		out.Funds, out.Questions, out.Carried = nil, nil, nil
		return out, nil
	}
	for _, account := range s.accounts {
		out.Effects = append(out.Effects, account.effect(s.Group, extra))
	}
	return out, nil
}

// lines lays out what the questions and the things that are kept say about each entry.
func (s *sample) lines() []duplicates.Line {
	values := func(on func(id string) duplicates.Value) []duplicates.Value {
		var out []duplicates.Value
		for _, c := range s.Copies {
			out = append(out, on(c.TransactionID))
		}
		return out
	}
	var out []duplicates.Line
	if s.LastDay.Equal(s.Day) {
		out = append(out, duplicates.Line{Field: duplicates.FieldDay, Match: duplicates.MatchSame, Values: values(func(string) duplicates.Value { return duplicates.Value{Day: s.Day} })})
	}
	for _, q := range s.Questions {
		out = append(out, duplicates.Line{Field: q.Field, Match: duplicates.MatchDiffers, Values: values(func(id string) duplicates.Value {
			for _, o := range q.Options {
				if slices.Contains(o.TransactionIDs, id) {
					return o.Value
				}
			}
			return duplicates.Value{}
		})})
	}
	fields := map[duplicates.CarriedKind]duplicates.Field{
		duplicates.CarriedNote: duplicates.FieldNote, duplicates.CarriedTag: duplicates.FieldTags,
		duplicates.CarriedReceipts: duplicates.FieldReceipts, duplicates.CarriedBill: duplicates.FieldBill,
	}
	for _, k := range s.Carried {
		if fields[k.Kind] == "" {
			continue
		}
		out = append(out, duplicates.Line{Field: fields[k.Kind], Match: duplicates.MatchSome, Values: values(func(id string) duplicates.Value {
			if slices.Contains(k.TransactionIDs, id) {
				return duplicates.Value{Text: k.Value.Text, Count: k.Count}
			}
			return duplicates.Value{}
		})})
	}
	return out
}

// effect is what taking a number of entries away does.
func (a sampleAccount) effect(g duplicates.Group, extra int64) duplicates.Effect {
	change := -g.Amount.Amount * extra
	if g.To != "" && !a.back {
		change = -change
	}
	in := func(amount int64) money.Money { return money.New(amount, g.Amount.Currency) }
	out := duplicates.Effect{
		AccountID: a.id, Account: a.name, Case: duplicates.Holds, Before: in(a.balance), After: in(a.balance + change),
		Change: in(max(change, -change)), Higher: change > 0, SetByHand: a.setByHand, Reopens: a.reopens,
	}
	if a.owed {
		out.Case, out.Before, out.After = duplicates.Owes, in(-a.balance), in(-a.balance-change)
	}
	if g.Day.After(today) {
		out.Case, out.From = duplicates.Planned, g.Day
	}
	return out
}

func (e *madeUp) Merge(_ context.Context, m duplicates.Merge) (kernel.Receipt, error) {
	if len(m.TickedIDs) < 2 {
		var problems kernel.Problems
		problems.Add("", duplicates.ProblemFew)
		return kernel.Receipt{}, problems.Err()
	}
	return e.change(m.TickedIDs[0], func(s *sample) {
		gone := func(id string) bool { return slices.Contains(m.TickedIDs[1:], id) }
		s.Entries = slices.DeleteFunc(slices.Clone(s.Entries), func(entry duplicates.Entry) bool { return gone(entry.TransactionID) })
		s.Copies = slices.DeleteFunc(slices.Clone(s.Copies), func(c duplicates.Copy) bool { return gone(c.TransactionID) })
		s.Kept, s.first = true, nil
	})
}

func (e *madeUp) KeepApart(_ context.Context, group []duplicates.Entry) (kernel.Receipt, error) {
	return e.change(group[0].TransactionID, func(kept *sample) {
		for _, s := range e.groups {
			if s == kept || kept.Remembers && s.Remembers && s.Name == kept.Name && s.OtherName == kept.OtherName {
				s.Kept = true
			}
		}
	})
}

func (e *madeUp) AskAgain(_ context.Context, id string) (kernel.Receipt, error) {
	return e.change(id, func(s *sample) { s.Kept = false })
}

// change returns an empty receipt: there is nothing a kernel could undo.
func (e *madeUp) change(id string, do func(*sample)) (kernel.Receipt, error) {
	e.lock.Lock()
	defer e.lock.Unlock()
	s, err := e.find(id)
	if err != nil {
		return kernel.Receipt{}, err
	}
	do(s)
	if len(s.Entries) < 2 {
		e.groups = slices.DeleteFunc(e.groups, func(other *sample) bool { return other == s })
	}
	return kernel.Receipt{}, nil
}

// group makes a sample. Its entries are named after its id, and are on its day unless they say another.
func group(id, name string, on time.Time, amount money.Money, why duplicates.Why, account sampleAccount, copies ...duplicates.Copy) *sample {
	s := &sample{accounts: []sampleAccount{account}}
	s.Group = duplicates.Group{ID: id + "-1", Name: name, AccountID: account.id, Account: account.name, Day: on, LastDay: on, Amount: amount, Why: why, File: "June.csv"}
	for i, c := range copies {
		c.TransactionID = id + "-" + string(rune('1'+i))
		if c.Day.IsZero() {
			c.Day = on
		}
		s.Copies, s.Entries = append(s.Copies, c), append(s.Entries, c.Entry)
	}
	return s
}

func made() []*sample {
	usd := func(cents int64) money.Money { return money.New(cents, "USD") }
	typed := duplicates.Copy{Source: "manual"}
	june := duplicates.Copy{Source: "imported", File: "June.csv", Cleared: true}
	matched := june
	matched.Statement = day(6, 30)
	checking := sampleAccount{id: "checking", name: "Everyday Checking", balance: 1843118}
	card := sampleAccount{id: "card", name: "Rewards Card", balance: -184820, owed: true}
	savings := sampleAccount{id: "savings", name: "Rainy Day Savings", balance: 912000, back: true}
	named := func(id string, names ...string) duplicates.Option {
		return duplicates.Option{TransactionIDs: []string{id}, Value: duplicates.Value{Names: names}}
	}
	yes, no := true, false

	pay := group("pay", "Halden Design payroll", day(7, 10), usd(294000), duplicates.WhyAssistant, checking, duplicates.Copy{Source: "assistant"}, typed)

	rent := group("rent", "Northwestern Regional Property Management and Facilities Services", day(7, 1), usd(-1248000), duplicates.WhyTwoFiles, checking, june,
		duplicates.Copy{Source: "imported", File: "everyday-checking-export-2026-07-01-final.csv"})
	rent.OtherFile, rent.accounts[0].setByHand = "everyday-checking-export-2026-07-01-final.csv", day(7, 2)
	rent.Funds = []duplicates.Fund{{GoalID: "roof", Name: "New roof", Back: usd(1248000)}}
	rent.Questions = []duplicates.Question{
		{Field: duplicates.FieldDescription, Chosen: "rent-1", Options: []duplicates.Option{
			{TransactionIDs: []string{"rent-1"}, Value: duplicates.Value{Text: "Roof repair, second and last part"}},
			{TransactionIDs: []string{"rent-2"}, Value: duplicates.Value{Text: "ACH DEBIT NW REGIONAL PROP MGMT 000482 PPD ID 91-1144442"}}}},
		{Field: duplicates.FieldCategory, Chosen: "rent-1", Options: []duplicates.Option{
			{TransactionIDs: []string{"rent-1"}, Value: duplicates.Value{Names: []string{"Home repair", "Insurance"}, Split: true}}, named("rent-2", "Rent")}},
		{Field: duplicates.FieldMembers, Chosen: "rent-1", Options: []duplicates.Option{named("rent-1", "Alex", "Sam"), named("rent-2", "Alex")}},
		{Field: duplicates.FieldReports, Chosen: "rent-1", Options: []duplicates.Option{
			{TransactionIDs: []string{"rent-1"}, Value: duplicates.Value{On: &no}}, {TransactionIDs: []string{"rent-2"}, Value: duplicates.Value{On: &yes}}}},
	}
	rent.Carried = []duplicates.Carried{
		{Kind: duplicates.CarriedNote, Value: duplicates.Value{Text: "The insurance pays back half of this. Ask for the paper invoice."}, TransactionIDs: []string{"rent-1"}},
		{Kind: duplicates.CarriedBill, Value: duplicates.Value{Text: "Roof repair"}, TransactionIDs: []string{"rent-2"}},
	}

	hotel := group("hotel", "Hotel Kawabata Kyoto", day(6, 24), money.New(-84500, "JPY"), duplicates.WhyTypedAndFile,
		sampleAccount{id: "yen", name: "Japan travel account", balance: 310000}, typed, june)

	wings := group("wings", "DoorDash Wingstop", day(6, 21), usd(-3849), duplicates.WhyTypedAndFile, card, typed, june)
	wings.Questions = []duplicates.Question{{Field: duplicates.FieldCategory, Chosen: "wings-1", Options: []duplicates.Option{named("wings-1", "Dining"), named("wings-2", "Groceries")}}}
	wings.Carried = []duplicates.Carried{
		{Kind: duplicates.CarriedTag, Value: duplicates.Value{Text: "work"}, TransactionIDs: []string{"wings-1"}},
		{Kind: duplicates.CarriedReceipts, Count: 1, TransactionIDs: []string{"wings-1"}},
		{Kind: duplicates.CarriedCleared, TransactionIDs: []string{"wings-2"}},
	}
	for _, s := range []*sample{pay, rent, hotel, wings} {
		s.Likely = true
	}

	lateFile := june
	lateFile.Day = day(7, 3)
	pasta := group("pasta", "Osteria Lucia", day(6, 30), usd(-6420), duplicates.WhyDays, card, typed, lateFile)
	pasta.LastDay = day(7, 3)
	pasta.Questions = []duplicates.Question{{Field: duplicates.FieldDay, Chosen: "pasta-2", Options: []duplicates.Option{
		{TransactionIDs: []string{"pasta-2"}, Value: duplicates.Value{Day: day(7, 3)}}, {TransactionIDs: []string{"pasta-1"}, Value: duplicates.Value{Day: day(6, 30)}}}}}

	coffee := group("coffee", "Blue Bottle Coffee", day(7, 2), usd(-500), duplicates.WhySameFile, checking, june, june)

	moved := group("moved", "", day(7, 1), usd(25000), duplicates.WhyTransfers, checking,
		duplicates.Copy{Source: "manual", Transfer: true}, duplicates.Copy{Source: "assistant", Transfer: true})
	moved.ToID, moved.To, moved.File, moved.accounts = savings.id, savings.name, "", append(moved.accounts, savings)

	market := group("market", "Corner Market", day(6, 28), usd(-3175), duplicates.WhyMixed, checking, typed, june, june)
	market.first = []string{"market-1", "market-2"}

	closed := card
	closed.reopens = day(6, 30)
	parking := group("parking", "City Parking", day(6, 12), usd(-450), duplicates.WhyMatched, closed, matched, matched)
	parking.Statement = day(6, 30)

	metro := group("metro", "Metro fare", day(6, 9), usd(-275), duplicates.WhySameFile, card, june, june, june, june)
	metro.Kept = true
	return []*sample{pay, rent, hotel, wings, pasta, coffee, moved, market, parking, metro}
}
