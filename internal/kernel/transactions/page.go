// SPDX-License-Identifier: MIT

package transactions

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/counted"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
)

const (
	usualLimit = 50 // how many transactions a page has at first
	groupLimit = 10 // how many each group other than a day has
)

// query runs a query on the books as they are now.
func query[T any](ctx context.Context, s service, read func(*books) (T, error)) (T, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (T, error) {
		b, err := readBooks(r, s.k.Now())
		if err != nil {
			var none T
			return none, err
		}
		return read(b)
	})
}

func (s service) canEdit() bool { return s.k.Allows(kernel.EditRecords) }

func (s service) Page(ctx context.Context, view View) (Page, error) {
	return query(ctx, s, func(b *books) (Page, error) { return b.page(view, s.canEdit()) })
}

func (b *books) page(view View, canEdit bool) (Page, error) {
	return b.pageOpts(view, canEdit, false)
}

func (b *books) pageOpts(view View, canEdit, skipChoices bool) (Page, error) {
	f, err := b.filterOf(view)
	if err != nil {
		return Page{}, err
	}
	var elsewhereFn func(time.Time) bool
	if f.text != "" && (!f.days.from.IsZero() || !f.days.to.IsZero()) {
		elsewhereFn = func(t time.Time) bool { return !f.days.has(t) }
	}
	hits, _, elsewhere, err := f.findBuckets(f.days.has, nil, elsewhereFn)
	if err != nil {
		return Page{}, err
	}
	return b.buildPage(f, hits, elsewhere, canEdit, skipChoices)
}

func (b *books) buildPage(f *filter, hits []hit, elsewhere int, canEdit, skipChoices bool) (Page, error) {
	var err error
	out := Page{Today: b.today, From: f.days.from, To: f.days.to, Currency: b.rates.Base, CanEdit: canEdit,
		Members: len(b.members) > 1, Empty: b.empty, Count: len(hits), Elsewhere: elsewhere}
	if out.Answer, err = f.answer(hits); err != nil {
		return Page{}, err
	}
	if err := f.list(&out, hits); err != nil {
		return Page{}, err
	}
	if out.About, err = f.about(); err != nil {
		return Page{}, err
	}
	if !skipChoices {
		if out.Choices, err = b.choices(); err != nil {
			return Page{}, err
		}
	}
	if err := kernel.Turn(b.r); err != nil {
		return Page{}, err
	}
	if out.Views, out.ActiveViewID, err = f.savedViews(); err != nil {
		return Page{}, err
	}
	if f.text == "" {
		if out.Concerns, err = f.concerns(hits, out.Views); err != nil {
			return Page{}, err
		}
		out.Sorted, err = f.countSorted()
	}
	if f.uncompared > 0 {
		out.Concerns = append(out.Concerns, Concern{Kind: ConcernUncompared, Count: f.uncompared, Missing: f.uncomparedMissing})
	}
	return out, err
}

// list fills in the groups of the page, with as many rows as it has room for.
func (f *filter) list(out *Page, hits []hit) error {
	groups, err := f.groups(hits)
	if err != nil {
		return err
	}
	limit := f.view.Limit
	if limit <= 0 {
		limit = usualLimit
	}
	var held map[string]money.Money
	if f.only() == AboutAccount && (f.view.Table || f.view.By == ByDay) {
		if account, ok := f.b.account[f.view.AccountIDs[0]]; ok {
			if held, err = f.b.balances(account); err != nil {
				return err
			}
			out.Balances = held != nil
			out.DebtBalances = out.Balances && account.IsLiability()
		}
	}
	paged := f.view.Table || f.view.By == ByDay || f.view.By == ByAmount
	if paged {
		out.Skipped = skipped(f.view.Skip, limit, len(hits))
	}
	at := 0
	out.IDs = make([]string, 0, len(hits))
	// Prefetch stamps for visible rows in one batched query instead of one SQLite read per row.
	if err := f.b.prefetchRefs(visibleRowIDs(groups, paged, out.Skipped, limit)); err != nil {
		return err
	}
	listed, known := map[string]bool{}, map[string]bool{}
	for _, g := range groups {
		total, err := f.b.summed(g.hits)
		if err != nil {
			return err
		}
		group := Group{ID: g.id, Name: g.name, Day: g.day, Count: len(g.hits), Total: total}
		room := groupLimit
		if paged {
			room = max(limit-len(listed), 0)
		}
		for _, h := range g.hits {
			if !known[h.ID] { // a split stands in several groups
				known[h.ID] = true
				out.IDs = append(out.IDs, h.ID)
			}
			if at++; at <= out.Skipped {
				continue
			}
			if len(group.Rows) >= room {
				group.Left++
				continue
			}
			row, err := f.b.row(h, f)
			if err != nil {
				return err
			}
			if balance, ok := held[h.ID]; ok && h.AccountID == f.view.AccountIDs[0] {
				row.Balance = &balance
			}
			listed[h.ID] = true
			group.Rows = append(group.Rows, row)
		}
		if len(group.Rows) > 0 {
			if group.Left > 0 && !paged {
				if sub, ok := groupView(f.view, f.view.By, g.id, g.name); ok {
					sf, err := f.b.filterOf(sub)
					if err != nil {
						return err
					}
					subHits, err := sf.find(sf.days.has)
					if err != nil {
						return err
					}
					group.OpenCount = len(subHits)
				}
			}
			out.Groups = append(out.Groups, group)
		}
	}
	out.Left = len(hits) - out.Skipped - len(listed)
	return nil
}

// groupView returns the view that opening a group shows, or false when the group has no filter.
func groupView(v View, by By, id, name string) (View, bool) {
	v.By = ""
	v.Table = false
	switch {
	case id == GroupTransfers:
		v.Flow = Moved
	case id == GroupCorrections:
		v.Flow = Correction
	case by == ByCategory:
		v.CategoryIDs = []string{id}
	case by == ByAccount:
		v.AccountIDs = []string{id}
	case by == ByShop && name != "":
		v.Shop = id
	default:
		return View{}, false
	}
	return v, true
}

// visibleRowIDs collects the unique transaction IDs that will be rendered in list so their stamps
// can be prefetched in one batched storage read.
func visibleRowIDs(groups []bunch, paged bool, skip, limit int) []string {
	var ids []string
	var at, listed int
	seen := map[string]bool{}
	for _, g := range groups {
		room := groupLimit
		if paged {
			room = max(limit-listed, 0)
		}
		inGroup := 0
		for _, h := range g.hits {
			if at++; at <= skip {
				continue
			}
			if inGroup >= room {
				continue
			}
			inGroup++
			if !seen[h.ID] {
				seen[h.ID] = true
				ids = append(ids, h.ID)
			}
			listed++
		}
	}
	return ids
}

// skipped is where a page of a list begins. Past the end that is the last page.
func skipped(asked, limit, count int) int {
	if asked >= count {
		asked = (count - 1) / limit * limit
	}
	return max(asked, 0)
}

// bunch is a group before its rows are worked out.
type bunch struct {
	id, name string
	day      time.Time
	hits     []hit
}

func (f *filter) groups(hits []hit) ([]bunch, error) {
	if f.view.Table {
		hits, err := f.sorted(hits)
		return []bunch{{id: GroupAll, hits: hits}}, err
	}
	return f.grouped(hits), nil
}

func (f *filter) grouped(hits []hit) []bunch {
	switch f.view.By {
	case ByCategory:
		return f.largest(hits, func(h hit) []hit { return f.b.perCategory(h) }, func(h hit) (string, string) {
			if c, ok := f.b.category[h.entry.Lines[0].CategoryID]; ok && !h.IsTransfer() {
				return c.ID, c.Name
			}
			return nameless(h), ""
		})
	case ByShop:
		return f.largest(hits, alone, func(h hit) (string, string) {
			if name := f.b.payee(h.Transaction); name != "" && !h.IsTransfer() {
				return strings.ToLower(name), name
			}
			return nameless(h), ""
		})
	case ByAccount:
		return f.largest(hits, alone, func(h hit) (string, string) { return h.AccountID, f.b.account[h.AccountID].Name })
	case ByAmount:
		return []bunch{{id: GroupAll, hits: f.bySize(hits)}}
	default:
		return f.byDay(hits)
	}
}

func alone(h hit) []hit { return []hit{h} }

// nameless is the group of what has no category or shop. Transfers and corrections stand apart, so that
// nobody looks for something that is missing there.
func nameless(h hit) string {
	switch flowOf(h.Transaction) {
	case Moved:
		return GroupTransfers
	case Correction:
		return GroupCorrections
	default:
		return None
	}
}

// perCategory takes a split apart, so that each part stands in its own category.
func (b *books) perCategory(h hit) []hit {
	if len(h.entry.Lines) < 2 {
		return alone(h)
	}
	at := map[string]int{}
	var out []hit
	for _, line := range h.entry.Lines {
		key := b.categoryInUse(line.CategoryID)
		i, ok := at[key]
		if !ok {
			i = len(out)
			at[key] = i
			part := h
			part.entry.Lines = nil
			part.entry.Own, part.entry.Value = money.Zero(h.entry.Own.Currency), money.Zero(h.entry.Value.Currency)
			part.part = true
			out = append(out, part)
		}
		e := &out[i].entry
		e.Lines = append(e.Lines, line)
		// The lines were added up once before, so this cannot overflow.
		e.Own, _ = e.Own.Add(line.Own)
		if !e.NoRate {
			e.Value, _ = e.Value.Add(line.Value)
		}
	}
	if len(out) == 1 {
		out[0].part = h.part
	}
	return out
}

// byDay makes a group of what is still to come and one of every other day. The hits have the newest first,
// so each group is a stretch of them and nothing is copied.
func (f *filter) byDay(hits []hit) []bunch {
	var out []bunch
	for start := 0; start < len(hits); {
		group := bunch{id: GroupLater}
		here, later := dateutil.CalendarDayUTC(hits[start].Date), f.b.later(hits[start].Transaction)
		if !later {
			group.id, group.day = dateutil.FormatDate(here), here
		}
		end := start + 1
		for end < len(hits) && f.b.later(hits[end].Transaction) == later && (later || dateutil.CalendarDayUTC(hits[end].Date).Equal(here)) {
			end++
		}
		group.hits = hits[start:end:end]
		out = append(out, group)
		start = end
	}
	return out
}

// largest groups hits by a key and puts the group with the largest total first, whatever its sign.
func (f *filter) largest(hits []hit, parts func(hit) []hit, key func(hit) (id, name string)) []bunch {
	at := map[string]int{}
	var out []bunch
	for _, whole := range hits {
		for _, h := range parts(whole) {
			id, name := key(h)
			i, ok := at[id]
			if !ok {
				i = len(out)
				at[id] = i
				out = append(out, bunch{id: id, name: name})
			}
			out[i].hits = append(out[i].hits, h)
		}
	}
	size := func(g bunch) int64 {
		total, err := f.b.summed(g.hits)
		if err != nil {
			return 0
		}
		return total.Amount.Abs().Amount
	}
	sizes := make(map[string]int64, len(out))
	for _, g := range out {
		sizes[g.id] = size(g)
	}
	slices.SortStableFunc(out, func(x, y bunch) int {
		return cmp.Or(cmp.Compare(sizes[y.id], sizes[x.id]), strings.Compare(strings.ToLower(x.name), strings.ToLower(y.name)), strings.Compare(x.id, y.id))
	})
	return out
}

// bySize puts the largest amount first. What has no exchange rate cannot be compared and comes last.
func (f *filter) bySize(hits []hit) []hit {
	type sized struct {
		hit   *hit // as in sorted
		size  int64
		known bool
	}
	all := make([]sized, len(hits))
	for i, h := range hits {
		size, known, err := f.b.size(h)
		all[i] = sized{&hits[i], size, known && err == nil}
	}
	slices.SortStableFunc(all, func(x, y sized) int {
		if x.known != y.known {
			if x.known {
				return -1
			}
			return 1
		}
		return cmp.Compare(y.size, x.size)
	})
	out := make([]hit, len(all))
	for i, s := range all {
		out[i] = *s.hit
	}
	return out
}

// whyWaiting counts what Review has for a filter, by its tiers.
func (b *books) whyWaiting(review *filter) (Concern, error) {
	if err := b.readPutOff(); err != nil {
		return Concern{}, err
	}
	count := map[TierKind]int{}
	seen := 0
	if err := b.eachTxn(func(t *domain.Transaction) error {
		seen++
		if seen&511 == 0 {
			if err := kernel.Turn(b.r); err != nil {
				return err
			}
		}
		if b.settled(t) || !review.anyLine(*t) {
			return nil
		}
		fits, err := review.fits(*t)
		if err != nil {
			return err
		}
		if !fits {
			return nil
		}
		tier, err := b.tier(*t)
		if err != nil {
			return err
		}
		count[tier]++
		return nil
	}); err != nil {
		return Concern{}, err
	}
	out := Concern{Kind: ConcernWaiting}
	for _, tier := range tiers {
		if n := count[tier]; n > 0 {
			out.Tiers = append(out.Tiers, TierCount{Kind: tier, Count: n})
			out.Count += n
		}
	}
	return out, nil
}

// concerns returns what needs a decision, except while somebody searches.
func (f *filter) concerns(hits []hit, views []SavedView) ([]Concern, error) {
	b := f.b
	out, err := b.overLimits(views)
	if err != nil {
		return nil, err
	}
	var waiting Concern
	if len(f.view.AccountIDs) == 0 && len(f.view.MemberIDs) == 0 {
		if err := b.readPutOff(); err != nil {
			return nil, err
		}
		if len(b.asides) == 0 {
			waiting, err = kernel.Cached(b.r, "transactions.waiting", b.today.Format(time.DateOnly), waitingDeps, cloneConcern, func() (Concern, error) {
				own, err := readBooks(b.r, b.now)
				if err != nil {
					return Concern{}, err
				}
				// Share the already-warm payee resolution maps for this snapshot so habitsOf and
				// whyWaiting do not re-run payeeclean regexes for payees resolved earlier in Page.
				own.shown, own.lower = b.shown, b.lower
				review, err := own.filterOf(View{Time: Time{Kind: AllDays}})
				if err != nil {
					return Concern{}, err
				}
				return own.whyWaiting(review)
			})
			if err != nil {
				return nil, err
			}
		} else {
			review, err := b.filterOf(View{Time: Time{Kind: AllDays}})
			if err != nil {
				return nil, err
			}
			if waiting, err = b.whyWaiting(review); err != nil {
				return nil, err
			}
		}
	} else {
		review, err := b.filterOf(View{Time: Time{Kind: AllDays}, AccountIDs: f.view.AccountIDs, MemberIDs: f.view.MemberIDs})
		if err != nil {
			return nil, err
		}
		if waiting, err = b.whyWaiting(review); err != nil {
			return nil, err
		}
	}
	if waiting.Count > 0 {
		out = append(out, waiting)
	}
	if err := kernel.Turn(b.r); err != nil {
		return nil, err
	}
	copies, err := b.twice()
	if err != nil {
		return nil, err
	}
	if copies > 0 {
		out = append(out, Concern{Kind: ConcernTwice, Count: copies})
	}
	if f.only() != AboutAccount {
		missing, n := map[string]bool{}, 0
		for _, h := range hits {
			if h.entry.NoRate && !b.later(h.Transaction) && h.entry.Kind != counted.Nothing {
				missing[h.Amount.Currency] = true
				n++
			}
		}
		if n > 0 {
			out = append(out, Concern{Kind: ConcernNoRate, Count: n, Missing: slices.Sorted(maps.Keys(missing))})
		}
	}
	return out, nil
}

// countSorted counts what Page.Sorted says.
func (f *filter) countSorted() (int, error) {
	if f.view.State == Sorted {
		return 0, nil
	}
	same, err := f.b.filterOf(View{Time: Time{Kind: AllDays}, AccountIDs: f.view.AccountIDs, MemberIDs: f.view.MemberIDs, State: Sorted})
	if err != nil {
		return 0, err
	}
	count := 0
	err = f.b.eachTxn(func(t *domain.Transaction) error {
		if t.Filing != domain.FiledByApp || !same.anyLine(*t) { // nearly all of them have no such mark
			return nil
		}
		fits, err := same.fits(*t)
		if fits {
			count++
		}
		return err
	})
	return count, err
}

// anyLine reports whether a transaction is for one of the people asked for.
func (f *filter) anyLine(t domain.Transaction) bool {
	if f.members == nil {
		return true
	}
	if !t.HasSplits() {
		return f.forMember(t, domain.CategorySplit{})
	}
	return slices.ContainsFunc(t.Splits, func(s domain.CategorySplit) bool { return f.forMember(t, s) })
}

func (f *filter) about() (*About, error) {
	kind := f.only()
	out := About{Kind: kind}
	switch kind {
	case AboutAccount:
		out.ID = f.view.AccountIDs[0]
		out.Name = f.b.account[out.ID].Name
	case AboutBudget:
		out.ID, out.Name = f.budget.ID, f.budget.Name
	case AboutBill:
		billID := f.view.BillID
		if id, ok := bills.RecurringIDFromAccount(billID); ok {
			billID = id
		}
		bill, _, err := kernel.Get(f.b.r, kernel.Recurring, billID)
		if err != nil {
			return nil, err
		}
		out.ID, out.Name = bill.ID, bill.Label
	case AboutEvent:
		event, _, err := kernel.Get(f.b.r, kernel.Events, f.view.EventID)
		if err != nil {
			return nil, err
		}
		out.ID, out.Name = event.ID, event.Name
	}
	if out.Name == "" {
		return nil, nil
	}
	return &out, nil
}
