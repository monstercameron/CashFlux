// SPDX-License-Identifier: MIT

package documents

import (
	"errors"
	"fmt"
	"maps"
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

// payment is something the bank booked, count times on the same day with the same amount and text.
type payment struct {
	text   string
	day    int
	amount int64
	count  int
}

var payments = map[string]payment{
	"RENT":       {"RENT", 15, -900_00, 1},
	"SQ *COFFEE": {"SQ *COFFEE", 18, -5_50, 3},
	"GYM":        {"GYM", 28, -30_00, 1},
}

// The files overlap, and each says how many of the payments it has: the bank had not booked all yet.
var overlapping = []map[string]int{
	{"RENT": 1, "SQ *COFFEE": 2},
	{"SQ *COFFEE": 3, "GYM": 1},
	{"RENT": 1, "SQ *COFFEE": 1, "GYM": 1},
}

type walkedFile struct {
	state string // "", "open", "done" or "back", as in the model
	id    string
	seen  kernel.Stamp
	again map[string]bool // the lines a person wants booked although the entry was deleted
}

// books are a household with files, and what a person who knows the payments would say about it.
type books struct {
	home
	random *rand.Rand
	files  []walkedFile
	is     map[string]string // entry -> the payment it stands for
	known  map[string]bool   // entries that an added file has
	edited map[string]bool
	// deleted counts the payments whose entry a person deleted, and asked those of them that a file had.
	// A payment of a file that was taken back is in loose: the app may then see it as new.
	deleted, asked map[string]int
	loose, left    map[string]bool
	ever           map[string]bool  // payments of which a person deleted an entry at some time
	stands         map[place]string // the entry that the last file had for a line
	steps          []string
	stopped        int // how often saving broke off
}

func (b *books) fail(format string, args ...any) {
	b.Helper()
	b.Fatalf(format+"\nafter\n  %s\nbooked\n  %s", append(args, strings.Join(b.steps, "\n  "), strings.Join(b.ledger(), "\n  "))...)
}

func (b *books) did(format string, args ...any) {
	b.steps = append(b.steps, fmt.Sprintf(format, args...))
}

func (b *books) must(err error) {
	b.Helper()
	if err != nil {
		b.fail("%v", err)
	}
}

func (b *books) entries() map[string]domain.Transaction {
	out := map[string]domain.Transaction{}
	for _, t := range kerneltest.All(b, b.Fixture, kernel.Transactions) {
		out[t.ID] = t
	}
	return out
}

func (b *books) booked(text string) int {
	n := 0
	for id := range b.entries() {
		if b.is[id] == text {
			n++
		}
	}
	return n
}

// some returns one of the entries for which ok holds, in an order that does not change.
func (b *books) some(ok func(id string) bool) string {
	var ids []string
	for id := range b.entries() {
		if ok(id) {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return ""
	}
	slices.Sort(ids)
	return ids[b.random.IntN(len(ids))]
}

func (b *books) open(at int) {
	f := &b.files[at]
	f.id, f.state, f.again = fmt.Sprintf("file%d-%d", at, len(b.steps)), "open", map[string]bool{}
	var text strings.Builder
	for _, name := range []string{"RENT", "SQ *COFFEE", "GYM"} {
		p := payments[name]
		for range overlapping[at][name] {
			fmt.Fprintf(&text, "06/%d/2026,%s,%s\n", p.day, p.text, money.FormatMinor(p.amount, 2))
		}
	}
	b.did("read %s", f.id)
	f.seen = b.read(f.id, "checking", text.String()).Stamp
}

// answer says what is true, and sometimes leaves a line out.
func (b *books) answer(f *walkedFile) {
	r := b.review(f.id)
	if len(r.Lines.New) > 0 && b.random.IntN(8) == 0 {
		l := r.Lines.New[b.random.IntN(len(r.Lines.New))]
		b.did("%s: leave out %s", f.id, l.Text)
		b.left[l.Text] = true
		delete(f.again, l.ID)
		r = b.decide(f.id, Decision{Kind: Leave}, l.ID)
	}
	for tries := 0; len(r.Lines.Need) > 0; tries++ {
		l := r.Lines.Need[0]
		if tries > 20 {
			b.fail("%s asks without an end: %+v", f.id, l)
		}
		d := Decision{Kind: Same}
		switch l.Doubt {
		case DoubtSame:
			if other := l.Others[0].TransactionID; b.is[other] != l.Text {
				b.fail("%s: is %s the same as %s, which is %s?", f.id, l.Text, other, b.is[other])
			}
		case DoubtDeleted:
			if !b.ever[l.Text] {
				b.fail("%s: nobody deleted %s", f.id, l.Text)
			}
			if d.Kind = Leave; b.random.IntN(2) == 0 {
				d.Kind = Separate
			}
			b.left[l.Text] = b.left[l.Text] || d.Kind == Leave
			f.again[l.ID] = d.Kind == Separate
		default:
			b.fail("%s: unexpected question %+v", f.id, l)
		}
		b.did("%s: %s is %s", f.id, l.Text, d.Kind)
		r = b.decide(f.id, d, l.ID)
	}
	f.seen = r.Stamp
}

// breaksOff gives a command while nothing can be saved, as when the browser stops in the middle of it.
// Everything stays as it was, also what is known about the file, so the same command can be given again.
func (b *books) breaksOff(command func() (kernel.Receipt, error)) {
	b.Helper()
	if b.random.IntN(3) > 0 {
		return
	}
	before, stop := b.Store.Dump(), errors.New("nothing can be saved")
	b.Store.FailCommits(stop)
	_, err := command()
	b.Store.FailCommits(nil)
	b.did("saving broke off")
	if !errors.Is(err, stop) {
		b.fail("saving broke off, and the command says %v", err)
	}
	if after := b.Store.Dump(); !reflect.DeepEqual(after, before) {
		b.fail("saving broke off, and there is\n%v\nwhere there was\n%v", after, before)
	}
	b.stopped++
}

// inOne gives a command and checks that all of it is one commit. With breaksOff that is everything or nothing.
func (b *books) inOne(command func() (kernel.Receipt, error)) (kernel.Receipt, error) {
	b.Helper()
	commits := 0
	var count func()
	count = func() { commits++; b.Store.BeforeCommit(count) }
	b.Store.BeforeCommit(count)
	receipt, err := command()
	b.Store.BeforeCommit(nil)
	if commits > 1 {
		b.fail("it took %d commits", commits)
	}
	return receipt, err
}

func (b *books) finish(f *walkedFile) {
	before, r := b.entries(), b.review(f.id)
	stamp := r.Stamp
	if b.random.IntN(2) == 0 {
		stamp = f.seen // what a person last looked at
	}
	add := func() (kernel.Receipt, error) { return b.s.Add(b.Context(), f.id, stamp) }
	if r.Counts.Need == 0 && stamp == r.Stamp {
		b.breaksOff(add)
	}
	receipt, err := b.inOne(add)
	var invalid *kernel.InvalidError
	switch {
	case stamp != r.Stamp && errors.Is(err, kernel.ErrConflict), r.Counts.Need > 0 && errors.As(err, &invalid):
		b.did("%s: not added, %v", f.id, err)
		b.same(before, nil)
		f.seen = r.Stamp
		return
	case r.Counts.Need > 0 || stamp != r.Stamp:
		b.fail("%s was added with %d open lines, stamp seen: %v, %v", f.id, r.Counts.Need, stamp == r.Stamp, err)
	}
	b.must(err)
	if b.random.IntN(6) == 0 {
		b.did("%s: added and undone", f.id)
		_, err := b.Kernel.Undo(b.Context(), receipt)
		b.must(err)
		b.same(before, nil)
		return
	}
	b.did("%s: added, %+v", f.id, r.Counts)
	f.state = "done"

	fresh, again, had := map[string]int{}, map[string]int{}, map[string]int{}
	for id := range before {
		had[b.is[id]]++
	}
	for _, l := range r.Lines.New {
		if f.again[l.ID] {
			again[l.Text]++
		} else {
			fresh[l.Text]++
		}
	}
	for text, p := range payments {
		if most := p.count - had[text] - b.asked[text]; !b.loose[text] && fresh[text] > most {
			b.fail("%s: %d of %s were booked without a question, at most %d can be new", f.id, fresh[text], text, most)
		}
		b.deleted[text] = max(0, b.deleted[text]-again[text])
		b.asked[text] = max(0, b.asked[text]-again[text])
	}
	for at, id := range standing(r.Lines) {
		// An entry that a file found in the place of a deleted one is that payment, typed in again, and
		// the next file need not ask. In this file it had to be another line, if one was new.
		was := b.stands[at]
		if _, there := before[was]; was != "" && was != id && !there {
			b.asked[at.text] = max(0, b.asked[at.text]-1)
		}
	}
	d := b.details(f.id)
	if d.Counts.New != r.Counts.New || d.Counts.Here != r.Counts.Here || d.Counts.Left != r.Counts.Left {
		b.fail("%s: the review said %+v and the import %+v", f.id, r.Counts, d.Counts)
	}
	now := b.entries()
	for _, l := range d.Lines.New {
		if _, there := before[l.TransactionID]; there {
			b.fail("%s: %s was there before", f.id, l.TransactionID)
		}
		b.is[l.TransactionID], b.known[l.TransactionID] = l.Text, true
		delete(now, l.TransactionID)
		delete(b.edited, l.TransactionID) // The same line gets the same id again, after its entry was deleted.
	}
	for _, l := range d.Lines.Here {
		b.known[l.TransactionID] = true
		if b.is[l.TransactionID] != l.Text {
			b.fail("%s: %s was taken for %s, which is %s", f.id, l.Text, l.TransactionID, b.is[l.TransactionID])
		}
	}
	maps.Copy(b.stands, standing(d.Lines))
	if len(now) != len(before) {
		b.fail("%s: booked more than its new lines", f.id)
	}
}

// place is the first, second … of the lines that look the same.
type place struct {
	text string
	nth  int
}

func standing(r Lines) map[place]string {
	lines := slices.Concat(r.New, r.Here, r.Left)
	slices.SortFunc(lines, func(x, y Line) int { return x.Number - y.Number })
	nth, out := map[string]int{}, map[place]string{}
	for _, l := range lines {
		nth[l.Text]++
		if l.State != StateLeft && l.TransactionID != "" {
			out[place{l.Text, nth[l.Text]}] = l.TransactionID
		}
	}
	return out
}

func (b *books) takeBack(f *walkedFile) {
	before, own := b.entries(), map[string]bool{}
	for _, l := range b.details(f.id).Lines.New {
		own[l.TransactionID] = true
		if f.again[l.ID] {
			b.deleted[l.Text]++ // deleted before this file brought it back
		}
	}
	how := ChangedAsk
	_, err := b.s.TakeBack(b.Context(), f.id, how)
	var asks *kernel.InvalidError
	if errors.As(err, &asks) {
		b.same(before, nil)
		how = []Changed{ChangedKeep, ChangedRemove}[b.random.IntN(2)]
		remove := func() (kernel.Receipt, error) { return b.s.TakeBack(b.Context(), f.id, how) }
		b.breaksOff(remove)
		_, err = b.inOne(remove)
	}
	b.did("%s: taken back (%s)", f.id, how)
	b.must(err)
	f.state = "back"
	b.same(before, own)
	now := b.entries()
	for id := range own {
		if _, there := now[id]; !there && b.edited[id] && how != ChangedRemove {
			if _, was := before[id]; was {
				b.fail("%s: the changed %s is gone", f.id, id)
			}
		}
	}
	for text := range payments {
		b.loose[text] = true
	}
}

// same checks that nothing but the given entries is gone, and nothing is new or different.
func (b *books) same(before map[string]domain.Transaction, but map[string]bool) {
	b.Helper()
	now := b.entries()
	for id, was := range before {
		is, there := now[id]
		if !there && but[id] {
			continue
		}
		if !there || is.AccountID != was.AccountID || !is.Date.Equal(was.Date) || is.Desc != was.Desc || is.Amount != was.Amount || is.CategoryID != was.CategoryID {
			b.fail("%s was %+v and is %+v", id, was, is)
		}
	}
	for id := range now {
		if _, was := before[id]; !was {
			b.fail("%s is new", id)
		}
	}
}

func (b *books) step() {
	at := b.random.IntN(len(b.files))
	f := &b.files[at]
	switch kind := b.random.IntN(10); {
	case kind < 5 && (f.state == "" || f.state == "back"):
		b.open(at)
	case kind < 3 && f.state == "open":
		b.answer(f)
	case kind < 5 && f.state == "open":
		b.finish(f)
	case kind == 3 && f.state == "done":
		b.takeBack(f)
	case kind == 5 || kind == 6: // somebody types in what they do not see
		names := []string{"RENT", "SQ *COFFEE", "GYM"}
		p := payments[names[b.random.IntN(3)]]
		if b.booked(p.text) == p.count {
			return
		}
		id, name, day := fmt.Sprintf("hand%d", len(b.steps)), p.text, p.day
		if b.random.IntN(2) == 0 {
			name, day = "By hand", day-b.random.IntN(3)
		}
		b.did("type in %s as %q on day %d", p.text, name, day)
		b.typed(id, on(time.June, day), name, p.amount)
		b.is[id] = p.text
		b.deleted[p.text] = max(0, b.deleted[p.text]-1)
		b.asked[p.text] = max(0, b.asked[p.text]-1)
	case kind == 7: // deletes one
		if id := b.some(func(string) bool { return true }); id != "" {
			b.did("delete %s, which is %s", id, b.is[id])
			b.change(id, nil)
			b.deleted[b.is[id]]++
			b.ever[b.is[id]] = true
			if b.known[id] {
				b.asked[b.is[id]]++
			}
		}
	case kind == 8: // gives one another name
		if id := b.some(func(string) bool { return true }); id != "" {
			b.did("rename %s, which is %s", id, b.is[id])
			b.edited[id] = true
			b.change(id, func(t *domain.Transaction) { t.Desc = fmt.Sprintf("Name %d", len(b.steps)) })
		}
	case kind == 9: // once a file has confirmed it, another day and amount
		if id := b.some(func(id string) bool { return b.known[id] }); id != "" {
			b.did("change %s, which is %s", id, b.is[id])
			b.edited[id] = true
			b.change(id, func(t *domain.Transaction) {
				t.Amount, t.Date = money.New(-1-int64(len(b.steps)), "USD"), on(time.May, 1+b.random.IntN(28))
			})
		}
	}
}

// check are the invariants NeverTwice and NeverSilent of the model, for payments that look the same too.
func (b *books) check() {
	b.Helper()
	for text, p := range payments {
		n := b.booked(text)
		if n > p.count {
			b.fail("%s is booked %d times, the bank has it %d times", text, n, p.count)
		}
		for at, f := range b.files {
			if f.state != "done" {
				continue
			}
			left := 0
			for _, l := range b.details(f.id).Lines.Left {
				if l.Text == text {
					left++
				}
			}
			if left > 0 && !b.left[text] {
				b.fail("%s: nobody left out %s", f.id, text)
			}
			if n+b.deleted[text]+left < overlapping[at][text] {
				b.fail("%s has %s %d times: %d are booked, %d were deleted and %d left out", f.id, text, overlapping[at][text], n, b.deleted[text], left)
			}
		}
	}
}

// TestAnyOrderOfImporting walks through formal/documents/Import.tla at random, with three files that
// overlap and three payments that look the same. Now and then saving breaks off, and is tried again.
func TestAnyOrderOfImporting(t *testing.T) {
	added, back, stopped := 0, 0, 0
	for seed := range uint64(80) {
		b := &books{
			home: newHome(t), random: rand.New(rand.NewPCG(seed, 1)), files: make([]walkedFile, len(overlapping)),
			is: map[string]string{}, known: map[string]bool{}, edited: map[string]bool{},
			deleted: map[string]int{}, asked: map[string]int{}, loose: map[string]bool{}, left: map[string]bool{}, ever: map[string]bool{},
			stands: map[place]string{},
		}
		b.did("seed %d", seed)
		for range 40 {
			b.step()
			b.check()
		}
		stopped += b.stopped
		for _, f := range b.files {
			switch f.state {
			case "done":
				added++
			case "back":
				back++
			}
		}
	}
	if added < 40 || back < 10 || stopped < 40 {
		t.Errorf("only %d files were added in the end and %d taken back, and saving broke off %d times", added, back, stopped)
	}
}
