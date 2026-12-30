// SPDX-License-Identifier: MIT

package documents

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/importtrail"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/payeealias"
	"github.com/monstercameron/CashFlux/internal/ruleapply"
)

// world is what the lines of an import are compared with, all as it is at one moment.
type world struct {
	r     kernel.Reader
	today time.Time

	accounts  []domain.Account // by name
	account   map[string]domain.Account
	category  map[string]domain.Category
	all       []domain.Transaction
	allLoaded bool
	byID      map[string]domain.Transaction
	filer     *ruleapply.Filer
	habits    *kernelread.Habits
	base      string // the currency of the household
	rates     currency.Rates
	units     currency.Units

	heads   []head
	headIdx map[string]int
	old     []domain.Document // imports from before their lines were kept
	files   map[string]string // import id -> name of its file
	memory  memory
	said    map[string][]saying // transaction -> what files say of it, for the account that was judged last
	// unsettled are the payments that were pending and that the file judged last does not have any more.
	unsettled []domain.Transaction
}

// memory is what earlier imports made of their lines.
type memory struct {
	became  map[string][]string  // key of a line -> the transactions it was found to be
	left    map[string]bool      // key of a line -> a person left it out
	banks   map[string][]string  // transaction -> the bank's own numbers for it
	lines   map[string]bool      // transactions that are known from a line of a bank's file
	known   map[string]bool      // transactions that any line stands for
	brought map[string]*purchase // import -> its one payment, or nil
	files   []importtrail.File   // finished imports, as another file is compared with them
	added   map[string]time.Time // import -> when it was added
	// calledOff is, by the key of a line that a bank called off, when the first file with it was added.
	calledOff map[string]time.Time
	denied    []denied // the lines behind it, of the imports that were not taken back
	// What still waits for its payment, and the keys of it.
	waiting []waiting
	waits   map[string]bool
}

func readWorld(r kernel.Reader, now time.Time) (*world, error) {
	return readWorldFor(r, now, true)
}

func readListWorld(r kernel.Reader, now time.Time) (*world, error) {
	return readWorldFor(r, now, false)
}

func readWorldFor(r kernel.Reader, now time.Time, withHabits bool) (*world, error) {
	w := &world{r: r, today: dateutil.CalendarDayUTC(now), files: map[string]string{}}
	household, err := kernelread.Rules(r)
	if err != nil {
		return nil, err
	}
	w.base = household.Currency
	settings, err := kernel.Settings(r)
	if err != nil {
		return nil, err
	}
	w.rates = kernelread.Rates(settings)
	if withHabits {
		w.filer = ruleapply.New(household)
	}
	if w.units, err = kernelread.Units(r); err != nil {
		return nil, err
	}
	w.accounts = slices.Clone(household.Accounts)
	slices.SortStableFunc(w.accounts, func(a, b domain.Account) int {
		return cmp.Or(cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), cmp.Compare(a.ID, b.ID))
	})
	w.account = make(map[string]domain.Account, len(household.Accounts))
	for _, a := range household.Accounts {
		w.account[a.ID] = a
	}
	w.category = make(map[string]domain.Category, len(household.Categories))
	for _, c := range household.Categories {
		w.category[c.ID] = c
	}
	if w.heads, w.old, err = heads(r); err != nil {
		return nil, err
	}
	if withHabits || len(w.old) > 0 {
		if w.all, err = kernel.List(r, kernel.Transactions); err != nil {
			return nil, err
		}
		w.allLoaded = true
	}
	if withHabits {
		w.ensureByID()
		names := payeealias.NewResolver(household.Names)
		w.habits = kernelread.NewHabits(w.all, household.Categories, func(t domain.Transaction) string {
			return strings.ToLower(names.Resolve(cmp.Or(strings.TrimSpace(t.Payee), strings.TrimSpace(t.Desc))))
		})
	}
	w.headIdx = make(map[string]int, len(w.heads))
	for i, h := range w.heads {
		w.files[h.ID] = h.File
		w.headIdx[h.ID] = i
	}
	for _, d := range w.old {
		w.files[d.ID] = d.Filename
	}
	w.memory, err = remember(r, w.heads, w.old)
	return w, err
}

// remember reads what became of the lines of every finished import. One that was taken back has
// forgotten what it added. It still knows what was there without it, and what a person kept.
func remember(r kernel.Reader, heads []head, old []domain.Document) (memory, error) {
	m := memory{
		became: map[string][]string{}, left: map[string]bool{}, banks: map[string][]string{}, lines: map[string]bool{},
		known: map[string]bool{}, waits: map[string]bool{}, brought: map[string]*purchase{},
		added: map[string]time.Time{}, calledOff: map[string]time.Time{},
	}
	for _, d := range old {
		m.added[d.ID] = d.UploadedAt
	}
	for _, h := range heads {
		if !h.finished() {
			continue
		}
		in, err := open(r, h.ID)
		if err != nil {
			return m, err
		}
		if h.Kind == Statement && !h.Old {
			m.files = append(m.files, in.trace())
		}
		m.brought[h.ID], m.added[h.ID] = in.brought(), h.Added
		for _, l := range in.lines {
			done := l.Done
			switch {
			case done == nil || h.Kind != Statement && !h.live():
			case done.Waits:
				m.waits[done.Key] = true
				m.waiting = append(m.waiting, waiting{importID: h.ID, file: h.File, lineID: l.ID, bought: in.bought(l)})
			case done.State == StateLeft && done.CalledOff != "":
				if first, known := m.calledOff[done.Key]; !known || h.Added.Before(first) {
					m.calledOff[done.Key] = h.Added
				}
				if h.live() && done.Amount != nil && done.Foreign == "" {
					said := importtrail.Said{Day: done.Day, Text: done.Text, Amount: *done.Amount}
					m.denied = append(m.denied, denied{Said: said, account: h.AccountID, key: done.Key, format: in.format(), word: done.CalledOff, file: h.File})
				}
			case done.State == StateLeft:
				if h.live() {
					m.left[done.Key] = true
				}
			case !done.Stands(h.live(), done.State == StateNew):
			default:
				m.became[done.Key] = append(m.became[done.Key], done.TransactionID)
				m.known[done.TransactionID] = true
				if h.Kind == Statement {
					m.lines[done.TransactionID] = true
				}
				if done.BankID != "" {
					m.banks[done.TransactionID] = append(m.banks[done.TransactionID], done.BankID)
				}
			}
		}
	}
	return m, m.follow(r, heads, old)
}

// bookedID is the id of the transaction a line is booked as. It follows from the line, so that two
// devices that add the same import book the same transactions.
func bookedID(key string) string { return "import-" + hash(key) }

// became returns the transaction a line with this key is, if that is known and it is there. When it
// was there once, deleted is true, and at is when it was deleted, or zero when that is not known. One
// that is taken by another line is not it, unless a person merged the two.
func (w *world) ensureByID() {
	if w.byID != nil {
		return
	}
	w.byID = make(map[string]domain.Transaction, len(w.all))
	for i := range w.all {
		w.byID[w.all[i].ID] = w.all[i]
	}
}

func (w *world) ensureCompare() error {
	if !w.allLoaded {
		var err error
		if w.all, err = kernel.List(w.r, kernel.Transactions); err != nil {
			return err
		}
		w.allLoaded = true
	}
	w.ensureByID()
	if w.filer != nil && w.habits != nil {
		return nil
	}
	household, err := kernelread.Rules(w.r)
	if err != nil {
		return err
	}
	w.filer = ruleapply.New(household)
	names := payeealias.NewResolver(household.Names)
	w.habits = kernelread.NewHabits(w.all, household.Categories, func(t domain.Transaction) string {
		return strings.ToLower(names.Resolve(cmp.Or(strings.TrimSpace(t.Payee), strings.TrimSpace(t.Desc))))
	})
	return nil
}

func (w *world) became(key string, taken map[string]bool) (id string, deleted bool, at time.Time, err error) {
	w.ensureByID()
	exists := func(id string) bool { _, ok := w.byID[id]; return ok }
	if own := bookedID(key); exists(own) {
		return own, false, time.Time{}, nil
	}
	for _, was := range w.memory.became[key] {
		now, when, ok, err := importtrail.Follow(was, exists, kernelread.Gone(w.r))
		switch {
		case ok && now == was && taken[now]:
			continue
		case err != nil || ok:
			return now, false, time.Time{}, err
		}
		if deleted = true; when.After(at) {
			at = when
		}
	}
	return "", deleted, at, nil
}

// fromFile reports whether a transaction is known from a line of a file of its own account. The other
// side that an import books for a transfer is not: the file of that account still has to come.
func (w *world) fromFile(t domain.Transaction) bool {
	if strings.HasSuffix(t.ID, otherSide) {
		return w.memory.lines[t.ID]
	}
	return w.memory.lines[t.ID] || t.Source == domain.TxnSourceImported || t.Source == domain.TxnSourceScanned && !t.HasSplits()
}

// otherSide ends the id of the transaction that an import books on the other account of a transfer.
const otherSide = "-other"

// usable are the accounts an import can fill.
func (w *world) usable() []Choice {
	return w.accountsThat(func(a domain.Account) bool { return !a.Archived })
}

func (w *world) accountsThat(fit func(domain.Account) bool) []Choice {
	var out []Choice
	for _, a := range w.accounts {
		if fit(a) {
			out = append(out, Choice{ID: a.ID, Name: a.Name})
		}
	}
	return out
}
