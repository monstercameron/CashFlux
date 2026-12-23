// SPDX-License-Identifier: MIT

package transactions

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/categorytree"
	"github.com/monstercameron/CashFlux/internal/counted"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/dedupe"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/payeealias"
	"github.com/monstercameron/CashFlux/internal/reconcile"
	"github.com/monstercameron/CashFlux/internal/reviewqueue"
	"github.com/monstercameron/CashFlux/internal/ruleapply"
	"github.com/monstercameron/CashFlux/internal/transferpair"
)

// books is what the queries of this area read. Everything is as it is at one moment.
type books struct {
	r     kernel.Reader
	now   time.Time
	today time.Time // as transactions store a day
	rates currency.Rates

	all  []domain.Transaction
	byID map[string]domain.Transaction

	accounts   []domain.Account // by name
	account    map[string]domain.Account
	categories []domain.Category // as they are stored
	category   map[string]domain.Category
	members    []domain.Member // by name
	member     map[string]domain.Member
	links      []domain.TxnLink

	counter counted.Counter
	sides   transferpair.Sides
	names   *payeealias.Resolver
	pairs   *transferpair.Unlinked // see unlinked

	filer  *ruleapply.Filer
	habits *kernelread.Habits
	paid   map[habit][]domain.Transaction
	asides reviewqueue.Resolutions
	// copies are the groups of twice, and double has the ids of everything in them.
	copies []dedupe.Copies
	double map[string]bool

	// shown keeps the names that were worked out, by what the transaction says.
	shown map[string]string
	// entries keeps what was counted.
	entries map[string]counted.Entry
}

func readBooks(r kernel.Reader, now time.Time) (*books, error) {
	b := &books{r: r, now: now, today: dateutil.CalendarDayUTC(now), shown: map[string]string{}, entries: map[string]counted.Entry{}}
	household, err := kernel.Settings(r)
	if err != nil {
		return nil, err
	}
	b.rates = kernelread.Rates(household)
	if b.all, err = kernel.List(r, kernel.Transactions); err != nil {
		return nil, err
	}
	if b.accounts, err = kernel.List(r, kernel.Accounts); err != nil {
		return nil, err
	}
	if b.categories, err = kernel.List(r, kernel.Categories); err != nil {
		return nil, err
	}
	if b.members, err = kernel.List(r, kernel.Members); err != nil {
		return nil, err
	}
	if b.links, err = kernel.List(r, kernel.TxnLinks); err != nil {
		return nil, err
	}
	aliases, err := kernel.List(r, kernel.PayeeAliases)
	if err != nil {
		return nil, err
	}
	b.names = payeealias.NewResolver(aliases)
	b.accounts = byName(b.accounts, func(a domain.Account) (string, string) { return a.Name, a.ID })
	b.members = byName(b.members, func(m domain.Member) (string, string) { return m.Name, m.ID })
	b.byID = index(b.all, func(t domain.Transaction) string { return t.ID })
	b.account = index(b.accounts, func(a domain.Account) string { return a.ID })
	b.category = index(b.categories, func(c domain.Category) string { return c.ID })
	b.member = index(b.members, func(m domain.Member) string { return m.ID })
	b.counter = counted.New(b.all, b.links, b.rates)
	b.sides = transferpair.NewSides(b.all, b.rates, b.accounts...)
	return b, nil
}

func index[T any](values []T, id func(T) string) map[string]T {
	out := make(map[string]T, len(values))
	for _, v := range values {
		out[id(v)] = v
	}
	return out
}

// byName returns a copy sorted by name without regard to case, then by id.
func byName[T any](values []T, key func(T) (name, id string)) []T {
	out := slices.Clone(values)
	slices.SortStableFunc(out, func(x, y T) int {
		nx, ix := key(x)
		ny, iy := key(y)
		return cmp.Or(cmp.Compare(strings.ToLower(nx), strings.ToLower(ny)), cmp.Compare(ix, iy))
	})
	return out
}

// payee returns who was paid or paid, as the household names it. Bank files have no payee of their
// own, only a text.
func (b *books) payee(t domain.Transaction) string {
	raw := cmp.Or(strings.TrimSpace(t.Payee), strings.TrimSpace(t.Desc))
	name, ok := b.shown[raw]
	if !ok {
		name = b.names.Resolve(raw)
		b.shown[raw] = name
	}
	return name
}

// shop is what tells payees apart: their name without regard to case.
func (b *books) shop(t domain.Transaction) string { return strings.ToLower(b.payee(t)) }

// bankText returns what the bank wrote, when it says something else than the payee.
func (b *books) bankText(t domain.Transaction) string {
	text := cmp.Or(strings.TrimSpace(t.Desc), strings.TrimSpace(t.Payee))
	if t.IsTransfer() || strings.EqualFold(text, b.payee(t)) {
		return ""
	}
	return text
}

// count returns what a transaction counts for.
func (b *books) count(t domain.Transaction) (counted.Entry, error) {
	if entry, ok := b.entries[t.ID]; ok {
		return entry, nil
	}
	entry, err := b.counter.Count(t)
	if err != nil {
		return counted.Entry{}, err
	}
	b.entries[t.ID] = entry
	return entry, nil
}

// unfiled reports whether a transaction could have a category and has none, or one that is gone.
func (b *books) unfiled(t domain.Transaction) bool {
	return !t.HasSplits() && b.lacksCategory(t)
}

// corrects reports whether a transaction only makes a balance right: somebody said what it is, or an account
// was made to match its statement.
func corrects(t domain.Transaction) bool {
	return t.IsBalanceCheckpoint() || strings.HasPrefix(t.ID, reconcile.AdjustmentPrefix)
}

func (b *books) categoryInUse(id string) string {
	if _, ok := b.category[id]; !ok {
		return ""
	}
	return id
}

func (b *books) later(t domain.Transaction) bool {
	return dateutil.CalendarDayUTC(t.Date).After(b.today)
}

func flowOf(t domain.Transaction) Flow {
	switch {
	case t.IsBalanceCheckpoint():
		return Correction
	case t.IsTransfer():
		return Moved
	case t.Amount.IsNegative():
		return Out
	default:
		return In
	}
}

// tree returns the categories of one kind in the order of their tree, sub-categories after their
// parent. The zero kind is all of them.
func (b *books) tree(kinds ...domain.CategoryKind) []Choice {
	var out []Choice
	for _, flat := range categorytree.Flatten(b.categories) {
		if len(kinds) == 0 || slices.Contains(kinds, flat.Category.Kind) {
			out = append(out, Choice{ID: flat.Category.ID, Name: flat.Category.Name})
		}
	}
	return out
}

func (b *books) memberChoices() []Choice {
	out := make([]Choice, 0, len(b.members))
	for _, m := range b.members {
		out = append(out, Choice{ID: m.ID, Name: m.Name})
	}
	return out
}

func (b *books) ref(id string) (Ref, error) {
	stamp, err := kernel.StampOf(b.r, kernel.Transactions, id)
	return Ref{ID: id, Stamp: stamp}, err
}
