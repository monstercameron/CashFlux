// SPDX-License-Identifier: MIT

package reports

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/categorytree"
	"github.com/monstercameron/CashFlux/internal/counted"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/customfields"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/lookback"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/payeealias"
	"github.com/monstercameron/CashFlux/internal/transferpair"
)

// facts is what the queries of this area read, all of it at one moment.
type facts struct {
	r        kernel.Reader
	now      time.Time
	today    time.Time // as transactions store a day
	memberID string    // who is asking
	rates    currency.Rates

	all        []domain.Transaction
	links      []domain.TxnLink
	accounts   []domain.Account // by name
	account    map[string]domain.Account
	banks      []domain.Institution // by name
	categories []domain.Category
	category   map[string]domain.Category
	// roots has the main category of every category.
	roots   map[string]string
	members []domain.Member // by name
	member  map[string]domain.Member
	fields  []customfields.Def // those of transactions, by name

	aliases *payeealias.Resolver
	shown   map[string]string // names that were worked out, by what the transaction says
	sides   *transferpair.Sides

	// first is the day of the oldest transaction of the household, zero when there is none.
	first time.Time
}

func read(r kernel.Reader, now time.Time, memberID string) (*facts, error) {
	f := &facts{r: r, now: now, today: dateutil.CalendarDayUTC(now), memberID: memberID, shown: map[string]string{}}
	household, err := kernel.Settings(r)
	if err != nil {
		return nil, err
	}
	f.rates = kernelread.Rates(household)
	var aliases []domain.PayeeAlias
	for _, load := range []func() error{
		list(r, kernel.Transactions, &f.all),
		list(r, kernel.TxnLinks, &f.links),
		list(r, kernel.Accounts, &f.accounts),
		list(r, kernel.Institutions, &f.banks),
		list(r, kernel.Categories, &f.categories),
		list(r, kernel.Members, &f.members),
		list(r, kernel.CustomFields, &f.fields),
		list(r, kernel.PayeeAliases, &aliases),
	} {
		if err := load(); err != nil {
			return nil, err
		}
	}
	if err := kernel.Turn(r); err != nil {
		return nil, err
	}
	f.aliases = payeealias.NewResolver(aliases)
	f.accounts = byName(f.accounts, func(a domain.Account) (string, string) { return a.Name, a.ID })
	f.banks = byName(f.banks, func(b domain.Institution) (string, string) { return b.Name, b.ID })
	f.members = byName(f.members, func(m domain.Member) (string, string) { return m.Name, m.ID })
	f.fields = slices.DeleteFunc(f.fields, func(d customfields.Def) bool { return d.EntityType != transactionFields })
	f.fields = byName(f.fields, func(d customfields.Def) (string, string) { return d.Label, d.Key })
	f.account = index(f.accounts, func(a domain.Account) string { return a.ID })
	f.category = index(f.categories, func(c domain.Category) string { return c.ID })
	f.member = index(f.members, func(m domain.Member) string { return m.ID })
	f.roots = categorytree.Roots(f.categories)
	f.first = lookback.FirstDay(f.all, f.today)
	return f, nil
}

// transactionFields is the kind of record whose own fields a report can go by.
const transactionFields = "transaction"

func list[T any](r kernel.Reader, c kernel.Collection[T], to *[]T) func() error {
	return func() (err error) {
		*to, err = kernel.List(r, c)
		return err
	}
}

func index[T any](values []T, id func(T) string) map[string]T {
	out := make(map[string]T, len(values))
	for _, v := range values {
		out[id(v)] = v
	}
	return out
}

// byName sorts by name without regard to case, then by id.
func byName[T any](values []T, key func(T) (name, id string)) []T {
	slices.SortStableFunc(values, func(x, y T) int {
		nx, ix := key(x)
		ny, iy := key(y)
		return cmp.Or(cmp.Compare(strings.ToLower(nx), strings.ToLower(ny)), cmp.Compare(ix, iy))
	})
	return values
}

func day(t domain.Transaction) time.Time { return dateutil.CalendarDayUTC(t.Date) }

// shop returns who was paid or paid, as the household names it. Bank files have no payee of their
// own, only a text.
func (f *facts) shop(t domain.Transaction) string {
	raw := cmp.Or(strings.TrimSpace(t.Payee), strings.TrimSpace(t.Desc))
	name, ok := f.shown[raw]
	if !ok {
		name = f.aliases.Resolve(raw)
		f.shown[raw] = name
	}
	return name
}

// root returns the main category of a category, and nothing for one that is gone.
func (f *facts) root(categoryID string) string { return f.roots[categoryID] }

// zero is nothing in the household's currency.
func (f *facts) zero() money.Money { return money.Zero(f.rates.Base) }

// transferSides builds the household transfer-pair index once per facts snapshot.
func (f *facts) transferSides() transferpair.Sides {
	if f.sides == nil {
		sides := transferpair.NewSides(f.all, f.rates, f.accounts...)
		f.sides = &sides
	}
	return *f.sides
}

// books returns the transactions that match the filters of a view within [from, to] (unbounded when either is zero).
func (f *facts) books(view View, from, to time.Time) (*lookback.Book, error) {
	asked := lookback.Asked{From: from, To: to}
	if len(view.AccountIDs) > 0 || view.BankID != "" || view.Kind != "" {
		asked.Account = func(id string) bool {
			account := f.account[id]
			return (len(view.AccountIDs) == 0 || slices.Contains(view.AccountIDs, id)) &&
				(view.BankID == "" || account.InstitutionID == view.BankID) &&
				(view.Kind == "" || account.Type == view.Kind)
		}
	}
	if len(view.MemberIDs) > 0 {
		asked.Line = func(t domain.Transaction, line counted.Line) bool {
			acct := f.account[t.AccountID]
			return slices.ContainsFunc(view.MemberIDs, func(id string) bool {
				if id == None {
					return t.LineBelongsToHousehold(line.Split, acct)
				}
				return t.LineBelongsTo(line.Split, acct, id)
			})
		}
	}
	return lookback.New(f.all, f.links, f.rates, f.today, asked)
}

// report is one view of the facts.
type report struct {
	*facts
	view View
	span Span
	// before is nil when there is nothing to compare with.
	before  *Span
	against Against
	book    *lookback.Book
	// dearest is the finished step in which most went out, once steps has looked.
	dearest *Step
	// moved are the transfers between places, once moves has read them.
	moved []move

	// Per-snapshot cached section results reused across Summary, SectionChart, and SectionReasons
	// so categories, steps, and rhythm are never computed twice for one view and dataset version.
	hasCats   bool
	cats      List
	hasSteps  bool
	stepsOut  []Step
	stepKind  StepKind
	keptIn    int
	finished  int
	hasRhythm bool
	rhythmOut Rhythm
}

// reportOf answers a view.
func (f *facts) reportOf(view View) (*report, error) {
	view, err := f.settle(view)
	if err != nil {
		return nil, err
	}
	if _, known := f.way(view.By); !known {
		view.By = ByCategory // a word from an old or mistyped address
	}
	out := &report{facts: f, view: view, span: spanOf(view.Time, f.today, f.first)}
	out.against = out.span.comparison(view.Against)
	if out.against != Nothing {
		if before := out.span.before(out.against, f.today); !f.first.IsZero() && !f.first.After(before.From) {
			out.before = &before
		}
	}
	var from, to time.Time
	if view.Time.Kind != AllDays {
		from, to = out.span.From, out.span.To
		if out.before != nil {
			if !out.before.From.IsZero() && (from.IsZero() || out.before.From.Before(from)) {
				from = out.before.From
			}
			if !out.before.To.IsZero() && (to.IsZero() || out.before.To.After(to)) {
				to = out.before.To
			}
		}
	}
	out.book, err = f.books(view, from, to)
	return out, err
}

// settle fills in the time and the comparison that a view leaves open, and drops a way to list that
// does not exist.
func (f *facts) settle(view View) (View, error) {
	switch view.Time.Kind {
	case Month, Year, Months, AllDays, Days:
	default:
		kept, err := f.kept()
		if err != nil {
			return View{}, err
		}
		if view.Time, err = kept.Time.time(); err != nil {
			view.Time = Time{} // days that nobody can read are not those that were chosen
		}
		if view.Time.Kind == LastUsed {
			view.Time = Time{Kind: Months, Months: usualMonths}
		}
		if view.Against == AsUsual {
			view.Against = kept.Against
		}
	}
	if _, known := f.way(view.By); !known {
		view.By = ByCategory
	}
	return view, nil
}
