// SPDX-License-Identifier: MIT

package transactions

import (
	"cmp"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/categorytree"
	"github.com/monstercameron/CashFlux/internal/counted"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/payeealias"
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

	all       []domain.Transaction // by id, loaded lazily by txns
	allLoaded bool
	empty     bool

	accounts   []domain.Account // by name
	account    map[string]domain.Account
	categories []domain.Category // as they are stored
	category   map[string]domain.Category
	members    []domain.Member // by name
	member     map[string]domain.Member
	links      []domain.TxnLink

	counter    counted.Counter
	hasCounter bool
	other      map[string]string // see otherSide
	sides      *transferpair.Sides
	aliases    []domain.PayeeAlias
	names      *payeealias.Resolver
	pairs      *transferpair.Unlinked // see unlinked

	filer   *ruleapply.Filer
	habits  *kernelread.HabitBook
	paid    *paidBook
	shops   shopLookup
	asides  reviewqueue.Resolutions
	answers *smartAnswers
	// twiceCount is the number of likely duplicate groups, and double has the ids of everything in them.
	twiceCount int
	double     map[string]bool

	// shown keeps the names that were worked out, by what the transaction says, and lower the same without
	// regard to case.
	shown map[written]string
	lower map[string]string
	// entries keeps what was counted.
	entries map[string]counted.Entry
	// stamps keeps prefetched transaction stamps for the current query.
	stamps map[string]kernel.Stamp
	// owners caches the resolved owner member-id set per account for forOthers.
	owners map[string]map[string]bool
	// icons caches resolved category glyph names per category id for iconOf.
	icons map[string]string
	// hasCat caches the category-existence predicate so Waiting does not allocate a closure per row.
	hasCat func(string) bool
}

func readBooks(r kernel.Reader, now time.Time) (*books, error) {
	b := &books{r: r, now: now, today: dateutil.CalendarDayUTC(now), entries: map[string]counted.Entry{}}
	household, err := kernel.Settings(r)
	if err != nil {
		return nil, err
	}
	b.rates = kernelread.Rates(household)
	hasAny, err := kernel.HasAny(r, kernel.Transactions)
	if err != nil {
		return nil, err
	}
	b.empty = !hasAny
	if _, command := r.(*kernel.Tx); command {
		// A command decides by what was there when it began, not by what it has changed since.
		if _, err := b.txns(); err != nil {
			return nil, err
		}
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
	b.aliases = aliases
	b.names = payeealias.NewResolver(aliases)
	b.accounts = byName(b.accounts, func(a domain.Account) (string, string) { return a.Name, a.ID })
	b.members = byName(b.members, func(m domain.Member) (string, string) { return m.Name, m.ID })
	b.account = index(b.accounts, func(a domain.Account) string { return a.ID })
	b.category = index(b.categories, func(c domain.Category) string { return c.ID })
	b.hasCat = func(id string) bool { _, ok := b.category[id]; return ok }
	b.member = index(b.members, func(m domain.Member) string { return m.ID })
	return b, nil
}

// txns loads all transactions on demand for callers that need the full slice.
func (b *books) txns() ([]domain.Transaction, error) {
	if !b.allLoaded {
		all, err := kernel.List(b.r, kernel.Transactions)
		if err != nil {
			return nil, err
		}
		b.all, b.allLoaded = all, true
	}
	return b.all, nil
}

// touchPayeeAliases records a read of PayeeAliases on b.r inside watched kernel.Cached builds
// while reusing the already-warm payee resolver and memoization maps on b.
func (b *books) touchPayeeAliases() error {
	if b.names != nil {
		_, err := kernel.HasAny(b.r, kernel.PayeeAliases)
		return err
	}
	aliases, err := kernel.List(b.r, kernel.PayeeAliases)
	if err != nil {
		return err
	}
	b.aliases = aliases
	b.names = payeealias.NewResolver(aliases)
	return nil
}

// eachTxn visits every transaction in id order without copying them. They are shared: do not change them.
func (b *books) eachTxn(fn func(*domain.Transaction) error) error {
	if b.allLoaded {
		for i := range b.all {
			if err := fn(&b.all[i]); err != nil {
				return err
			}
		}
		return nil
	}
	return kernel.EachRef(b.r, kernel.Transactions, fn)
}

func (b *books) counterOf() (counted.Counter, error) {
	if !b.hasCounter {
		c, err := kernel.Cached(b.r, "transactions.counter", b.today.Format(time.DateOnly), counterDeps, cloneCounter, func() (counted.Counter, error) {
			return kernelread.ReadCounter(b.r, b.today)
		})
		if err != nil {
			return counted.Counter{}, err
		}
		b.counter, b.hasCounter = c, true
	}
	return b.counter, nil
}

// otherSideID returns the id of the linked other side of a transfer, or false.
func (b *books) otherSideID(id string) (string, bool, error) {
	if b.other == nil {
		found, err := kernel.Cached(b.r, "transactions.sides", "", sidesDeps, maps.Clone[map[string]string], func() (map[string]string, error) {
			return linkedSidesFrom(b.r)
		})
		if err != nil {
			return "", false, err
		}
		if found == nil {
			found = map[string]string{}
		}
		b.other = found
	}
	other, ok := b.other[id]
	return other, ok, nil
}

// otherSide returns the linked other side of a transfer, or false. Which sides belong together is kept as
// ids, so that nothing but those is copied for each query.
func (b *books) otherSide(id string) (domain.Transaction, bool, error) {
	other, ok, err := b.otherSideID(id)
	if err != nil || !ok {
		return domain.Transaction{}, false, err
	}
	return b.txnByID(other)
}

func (b *books) transferSides() (transferpair.Sides, error) {
	if b.sides != nil {
		return *b.sides, nil
	}
	all, err := b.txns()
	if err != nil {
		return transferpair.Sides{}, err
	}
	sides := transferpair.NewSides(all, b.rates, b.accounts...)
	b.sides = &sides
	return sides, nil
}

// linkedSidesFrom says for each side of a transfer which one is the other, reading every
// dependency directly from r so watched cache builds observe all tables they rely on.
func linkedSidesFrom(r kernel.Reader) (map[string]string, error) {
	var moves []*domain.Transaction
	if err := kernel.EachRef(r, kernel.Transactions, func(t *domain.Transaction) error {
		if t.IsTransfer() {
			moves = append(moves, t)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	accounts, err := kernel.List(r, kernel.Accounts)
	if err != nil {
		return nil, err
	}
	settings, err := kernel.Settings(r)
	if err != nil {
		return nil, err
	}
	transfers := copied(moves)
	sides := transferpair.NewSides(transfers, kernelread.Rates(settings), accounts...)
	out := make(map[string]string, len(transfers))
	for i := range transfers {
		if other, ok := sides.Of(transfers[i].ID); ok {
			out[transfers[i].ID] = other.ID
		}
	}
	return out, nil
}

// copied returns the records that a walk picked out, in one list of their size: a payment is about a
// kilobyte, and a list of them that grows copies all of them again and again.
func copied(picked []*domain.Transaction) []domain.Transaction {
	out := make([]domain.Transaction, len(picked))
	for i, t := range picked {
		out[i] = *t
	}
	return out
}

// summer mirrors kernel.Summer using the rates already loaded on books, avoiding repeated
// kernel.Settings SQLite lookups inside hot loops.
type summer struct {
	rates   currency.Rates
	sum     money.Money
	missing map[string]bool
}

func (b *books) summer() *summer {
	return &summer{rates: b.rates, sum: money.Zero(b.rates.Base)}
}

func (s *summer) add(amount money.Money) error {
	if amount.IsZero() {
		return nil
	}
	converted, err := s.rates.Convert(amount, s.rates.Base)
	if currency.NoRate(err) {
		if s.missing == nil {
			s.missing = map[string]bool{}
		}
		s.missing[amount.Currency] = true
		return nil
	}
	if err != nil {
		return err
	}
	s.sum, err = s.sum.Add(converted)
	return err
}

func (s *summer) total() kernel.Total {
	if len(s.missing) == 0 {
		return kernel.Total{Amount: s.sum}
	}
	return kernel.Total{Amount: s.sum, Missing: slices.Sorted(maps.Keys(s.missing))}
}

// txnByID returns a transaction, or false when there is none. An error means that it could not be read,
// which is not the same as gone.
func (b *books) txnByID(id string) (domain.Transaction, bool, error) {
	if b.allLoaded {
		i, ok := slices.BinarySearchFunc(b.all, id, func(t domain.Transaction, id string) int { return strings.Compare(t.ID, id) })
		if !ok {
			return domain.Transaction{}, false, nil
		}
		return b.all[i], true, nil
	}
	return kernel.Get(b.r, kernel.Transactions, id)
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

// written is what a transaction says about its payee, and whether a person wrote it.
type written struct {
	text   string
	byHand bool
}

// payee returns who was paid or paid, as the household names it. Bank files have no payee of their
// own, only a text.
func (b *books) payee(t domain.Transaction) string { return b.payeeOf(&t) }

// payeeOf is payee without a copy of the transaction.
func (b *books) payeeOf(t *domain.Transaction) string {
	payee := strings.TrimSpace(t.Payee)
	raw := written{cmp.Or(payee, strings.TrimSpace(t.Desc)), t.Source == domain.TxnSourceManual && payee != ""}
	name, ok := b.shown[raw]
	if !ok {
		name = b.nameOf(raw)
		if b.shown == nil {
			b.shown = make(map[written]string)
		}
		b.shown[raw] = name
	}
	return name
}

// nameOf works out what a payee is called. What a person wrote in capitals and small letters stays as it
// is, unless the household has a name for it.
func (b *books) nameOf(raw written) string {
	if raw.byHand && !b.names.HasLearned(raw.text) && raw.text != strings.ToUpper(raw.text) && raw.text != strings.ToLower(raw.text) {
		return raw.text
	}
	return b.names.Resolve(raw.text)
}

// shop is what tells payees apart: their name without regard to case.
func (b *books) shop(t domain.Transaction) string { return b.shopOf(&t) }

// shopOf is shop without a copy of the transaction.
func (b *books) shopOf(t *domain.Transaction) string {
	name := b.payeeOf(t)
	shop, ok := b.lower[name]
	if !ok {
		shop = strings.ToLower(name)
		if b.lower == nil {
			b.lower = make(map[string]string)
		}
		b.lower[name] = shop
	}
	return shop
}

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
	counter, err := b.counterOf()
	if err != nil {
		return counted.Entry{}, err
	}
	entry, err := counter.Count(t)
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
	case t.OnlyCorrects():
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
// parent. The zero kind is all of them. Categories sharing a leaf name (case-insensitive) within
// the same kind are disambiguated with their parent chain ("Home › Repairs").
func (b *books) tree(kinds ...domain.CategoryKind) []Choice {
	type nameKey struct {
		kind domain.CategoryKind
		name string
	}
	var kept []domain.Category
	counts := map[nameKey]int{}
	for _, flat := range categorytree.Flatten(b.categories) {
		if len(kinds) == 0 || slices.Contains(kinds, flat.Category.Kind) {
			kept = append(kept, flat.Category)
			counts[nameKey{flat.Category.Kind, strings.ToLower(strings.TrimSpace(flat.Category.Name))}]++
		}
	}
	out := make([]Choice, 0, len(kept))
	for _, c := range kept {
		name := c.Name
		if counts[nameKey{c.Kind, strings.ToLower(strings.TrimSpace(c.Name))}] > 1 {
			name = b.categoryPath(c)
		}
		out = append(out, Choice{ID: c.ID, Name: name})
	}
	return out
}

// categoryPath joins a category and its ancestors with " › ", guarding against cycles.
func (b *books) categoryPath(c domain.Category) string {
	parts := []string{c.Name}
	seen := map[string]bool{c.ID: true}
	for id := c.ParentID; id != "" && !seen[id]; {
		seen[id] = true
		parent, ok := b.category[id]
		if !ok {
			break
		}
		parts = append(parts, parent.Name)
		id = parent.ParentID
	}
	slices.Reverse(parts)
	return strings.Join(parts, " › ")
}

func (b *books) memberChoices() []Choice {
	out := make([]Choice, 0, len(b.members))
	for _, m := range b.members {
		out = append(out, Choice{ID: m.ID, Name: m.Name})
	}
	return out
}

func (b *books) prefetchRefs(ids []string) error {
	stamps, err := kernel.StampsOf(b.r, kernel.Transactions, ids)
	if err != nil || len(stamps) == 0 {
		return err
	}
	if b.stamps == nil {
		b.stamps = stamps
		return nil
	}
	maps.Copy(b.stamps, stamps)
	return nil
}

func (b *books) ref(id string) (Ref, error) {
	if stamp, ok := b.stamps[id]; ok {
		return Ref{ID: id, Stamp: stamp}, nil
	}
	stamp, err := kernel.StampOf(b.r, kernel.Transactions, id)
	return Ref{ID: id, Stamp: stamp}, err
}
