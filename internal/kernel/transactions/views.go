// SPDX-License-Identifier: MIT

package transactions

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/plainname"
	"github.com/monstercameron/CashFlux/internal/savedtxnview"
	"github.com/monstercameron/CashFlux/internal/txnfilter"
)

// viewsKey is where saved views are stored: a map from the id to the view as text.
const viewsKey = "cashflux:saved-txn-views"

// storedView is a View as it is stored. It has the same fields, so that one converts to the other,
// and names that stay when those of View change.
type storedView struct {
	Time        Time               `json:"time"`
	Search      string             `json:"search,omitempty"`
	Shop        string             `json:"shop,omitempty"`
	AccountIDs  []string           `json:"accounts,omitempty"`
	BankID      string             `json:"bank,omitempty"`
	Kind        domain.AccountType `json:"kind,omitempty"`
	CategoryIDs []string           `json:"categories,omitempty"`
	Elsewhere   Elsewhere          `json:"elsewhere,omitempty"`
	Side        Side               `json:"side,omitempty"`
	MemberIDs   []string           `json:"members,omitempty"`
	Tags        []string           `json:"tags,omitempty"`
	BudgetID    string             `json:"budget,omitempty"`
	EventID     string             `json:"event,omitempty"`
	BillID      string             `json:"bill,omitempty"`
	ImportID    string             `json:"import,omitempty"`
	Flow        Flow               `json:"flow,omitempty"`
	State       State              `json:"state,omitempty"`
	Source      domain.TxnSource   `json:"source,omitempty"`
	Min         *money.Money       `json:"min,omitempty"`
	Max         *money.Money       `json:"max,omitempty"`
	Review      Waiting            `json:"review,omitempty"`
	By          By                 `json:"by,omitempty"`
	Table       bool               `json:"-"`
	Sort        Sort               `json:"sort,omitempty"`
	Down        bool               `json:"down,omitempty"`
	Days        []time.Time        `json:"-"`
	Limit       int                `json:"-"`
	Skip        int                `json:"-"`
}

func readViews(r kernel.Reader) ([]savedtxnview.SavedTxnView, map[string]string, error) {
	kept, ok, err := kernel.Saved[map[string]string](r, kernel.SettingValues, viewsKey)
	if err != nil || !ok || kept == nil {
		return nil, map[string]string{}, err
	}
	return savedtxnview.List(kept), kept, nil
}

func writeViews(tx *kernel.Tx, kept map[string]string) error {
	if len(kept) == 0 {
		return kernel.ClearValue(tx, kernel.SettingValues, viewsKey)
	}
	raw, err := json.Marshal(kept)
	if err != nil {
		return fmt.Errorf("transactions: write the saved views: %w", err)
	}
	return kernel.SetValue(tx, kernel.SettingValues, viewsKey, string(raw))
}

// savedViews returns the saved views by name, and the id of the one the filter is the same as.
func (f *filter) savedViews() (views []SavedView, activeID string, err error) {
	saved, _, err := readViews(f.b.r)
	if err != nil {
		return nil, "", err
	}
	now := f.b.normal(f.view)
	for _, s := range saved {
		out, err := f.b.savedView(s)
		if err != nil {
			continue // nobody can read it, and it must not close the page
		}
		if activeID == "" && reflect.DeepEqual(now, f.b.normal(out.View)) {
			activeID = s.ID
		}
		views = append(views, out)
	}
	return views, activeID, nil
}

func (b *books) savedView(s savedtxnview.SavedTxnView) (SavedView, error) {
	out := SavedView{ID: s.ID, Name: s.Name}
	var err error
	if out.View, err = b.viewOf(s); err != nil {
		return SavedView{}, err
	}
	if s.Threshold > 0 {
		limit := money.New(s.Threshold, b.rates.Base)
		out.Limit = &limit
	}
	return out, nil
}

func (s service) SavedAnswers(ctx context.Context, viewIDs []string, memberID string) (map[string]SavedAnswer, error) {
	if len(viewIDs) == 0 {
		return nil, nil
	}
	return query(ctx, s, func(b *books) (map[string]SavedAnswer, error) { return b.savedAnswers(viewIDs, memberID) })
}

func (b *books) savedAnswers(viewIDs []string, memberID string) (map[string]SavedAnswer, error) {
	if memberID != "" {
		if _, err := kernel.Require(b.r, kernel.Members, memberID); err != nil {
			return nil, err
		}
	}
	saved, _, err := readViews(b.r)
	if err != nil {
		return nil, err
	}
	out := make(map[string]SavedAnswer, len(viewIDs))
	for _, s := range saved {
		if !slices.Contains(viewIDs, s.ID) {
			continue
		}
		view, err := b.savedView(s)
		if err != nil {
			continue // nobody can read it, and it must not close Home tiles either
		}
		if memberID != "" && len(view.View.MemberIDs) == 0 {
			view.View.MemberIDs, view.Limit = []string{memberID}, nil
		}
		f, err := b.filterOf(view.View)
		if err != nil {
			return nil, err
		}
		hits, err := f.find(f.days.has)
		if err != nil {
			return nil, err
		}
		answer, err := f.answer(hits)
		if err != nil {
			return nil, err
		}
		out[s.ID] = SavedAnswer{SavedView: view, Answer: answer}
	}
	return out, nil
}

// viewOf reads a saved view, also one that the former page of transactions saved.
func (b *books) viewOf(s savedtxnview.SavedTxnView) (View, error) {
	view := View{}
	if len(s.View) > 0 {
		var stored storedView
		if err := json.Unmarshal(s.View, &stored); err != nil {
			return View{}, fmt.Errorf("transactions: read the saved view %s: %w", s.ID, err)
		}
		view = View(stored)
	} else {
		view = b.fromCriteria(s.Criteria)
	}
	within := daysOf(view.Time, b.today)
	view.Time.From, view.Time.To = within.from, within.to
	return view, nil
}

// normal returns a view in a form in which equal views are equal: the days it covers instead of how
// they were chosen, lists sorted, and without what only one page load needs.
func (b *books) normal(v View) View {
	within := daysOf(v.Time, b.today)
	v.Time = Time{From: within.from, To: within.to}
	v.Days, v.Limit, v.Skip, v.Table = nil, 0, 0, false
	v.Search, v.Shop = strings.ToLower(strings.TrimSpace(v.Search)), strings.ToLower(strings.TrimSpace(v.Shop))
	v.Min, v.Max = b.inBase(v.Min), b.inBase(v.Max)
	for _, list := range []*[]string{&v.AccountIDs, &v.CategoryIDs, &v.MemberIDs, &v.Tags} {
		sorted := slices.Compact(slices.Sorted(slices.Values(*list)))
		*list = append([]string(nil), sorted...)
	}
	return v
}

// inBase returns a limit of a view with the household's currency, which it may leave out.
func (b *books) inBase(limit *money.Money) *money.Money {
	if limit == nil {
		return nil
	}
	out := money.New(limit.Amount, b.rates.Base)
	return &out
}

// fromCriteria turns the filters of the former page into a view. What it could hide of transfers and
// of what is left out did not change its totals, and has no counterpart.
func (b *books) fromCriteria(c txnfilter.Criteria) View {
	v := View{
		Time:        timeOf(c, b.now),
		Search:      cmp.Or(c.Text, c.CustomVal, c.Subscription),
		AccountIDs:  c.SelectedValues(txnfilter.FieldAccount),
		CategoryIDs: c.SelectedValues(txnfilter.FieldCategory),
		MemberIDs:   c.SelectedValues(txnfilter.FieldMember),
		Tags:        c.SelectedValues(txnfilter.FieldTag),
		Min:         b.bound(c.AmountMin),
		Max:         b.bound(c.AmountMax),
	}
	if c.BillAccount != "" && !slices.Contains(v.AccountIDs, c.BillAccount) {
		v.AccountIDs = append(v.AccountIDs, c.BillAccount)
	}
	if sources := c.SelectedValues(txnfilter.FieldSource); len(sources) == 1 {
		v.Source = domain.TxnSource(sources[0])
	}
	if c.Uncategorized {
		v.CategoryIDs = []string{None}
	}
	switch c.Cleared {
	case "yes":
		v.State = Cleared
	case "no":
		v.State = Uncleared
	}
	switch c.Flow {
	case "out":
		v.Flow = Out
	case "in":
		v.Flow = In
	}
	switch c.Sort {
	case "amount":
		v.By = ByAmount
	case "payee":
		v.By = ByShop
	case "category":
		v.By = ByCategory
	case "account":
		v.By = ByAccount
	}
	return v
}

// bound reads a limit as the former page kept it: a number as it was typed.
func (b *books) bound(text string) *money.Money {
	minor, err := money.ParseMinor(strings.TrimSpace(text), b.rates.TwoDecimals.Decimals(b.rates.Base))
	if err != nil || strings.TrimSpace(text) == "" {
		return nil
	}
	amount, err := money.New(minor, b.rates.Base).AbsChecked()
	if err != nil {
		return nil
	}
	return &amount
}

func timeOf(c txnfilter.Criteria, now time.Time) Time {
	c = c.ResolvePeriod(now)
	date := func(text string) time.Time {
		at, err := dateutil.ParseDate(text)
		if err != nil {
			return time.Time{}
		}
		return dateutil.CalendarDayUTC(at)
	}
	switch c.PeriodPreset {
	case txnfilter.PeriodThisMonth:
		return Time{}
	case txnfilter.PeriodLastMonth:
		return Time{Kind: Month, Months: 1}
	case txnfilter.PeriodLastThreeMonths:
		return Time{Kind: Months, Months: 3}
	case txnfilter.PeriodThisYear:
		return Time{Kind: Year}
	case txnfilter.PeriodAllDates:
		return Time{Kind: AllDays}
	case txnfilter.PeriodCustom:
		return Time{Kind: Days, From: date(c.From), To: date(c.To)}
	default:
		return Time{Kind: Month, From: date(c.From)}
	}
}

// overLimits returns the saved views on which more was spent than their owner wanted.
func (b *books) overLimits(views []SavedView) ([]Concern, error) {
	var out []Concern
	for _, v := range views {
		if v.Limit == nil {
			continue
		}
		f, err := b.filterOf(v.View)
		if err != nil {
			return nil, err
		}
		hits, err := f.find(f.days.has)
		if err != nil {
			return nil, err
		}
		var came Answer
		if err := f.sum(&came, hits); err != nil {
			return nil, err
		}
		if came.Spent.Amount.Amount > v.Limit.Amount {
			out = append(out, Concern{Kind: ConcernLimit, Count: 1, View: v, Spent: came.Spent, Missing: came.Spent.Missing})
		}
	}
	return out, nil
}

func (s service) SaveView(ctx context.Context, viewID, name string, view View) (kernel.Receipt, error) {
	return s.k.Do(ctx, kernel.Command{Name: "transactions.saveView", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		var problems kernel.Problems
		name := strings.TrimSpace(plainname.Clean(name))
		if !kernel.Seen(name) {
			problems.Add("name", ProblemViewName)
		}
		if err := problems.Err(); err != nil {
			return err
		}
		saved, kept, err := readViews(tx)
		if err != nil {
			return err
		}
		next := savedtxnview.SavedTxnView{ID: viewID, Name: name, CreatedAt: tx.Now()}
		for _, other := range saved {
			if strings.EqualFold(strings.TrimSpace(other.Name), name) {
				next.ID, next.CreatedAt, next.Threshold = other.ID, other.CreatedAt, other.Threshold
				break
			}
		}
		if next.ID == "" {
			return kernel.ErrNotFound
		}
		if next.View, err = json.Marshal(storedView(lasting(view))); err != nil {
			return fmt.Errorf("transactions: write the saved view: %w", err)
		}
		return writeViews(tx, savedtxnview.Put(kept, next))
	}})
}

// lasting takes the days out of a time that moves with today.
func lasting(v View) View {
	if v.Time.Kind == ThisMonth || v.Time.Kind == Months || v.Time.Kind == AllDays || v.Time.Kind == Month && v.Time.Months > 0 {
		v.Time.From, v.Time.To = time.Time{}, time.Time{}
	}
	return v
}

func (s service) ForgetView(ctx context.Context, viewID string) (kernel.Receipt, error) {
	return s.changeViews(ctx, "transactions.forgetView", viewID, func(kept map[string]string, v savedtxnview.SavedTxnView) map[string]string {
		return savedtxnview.Delete(kept, v.ID)
	})
}

func (s service) RemoveLimit(ctx context.Context, viewID string) (kernel.Receipt, error) {
	return s.changeViews(ctx, "transactions.removeLimit", viewID, func(kept map[string]string, v savedtxnview.SavedTxnView) map[string]string {
		v.Threshold = 0
		return savedtxnview.Put(kept, v)
	})
}

func (s service) changeViews(ctx context.Context, name, viewID string, change func(map[string]string, savedtxnview.SavedTxnView) map[string]string) (kernel.Receipt, error) {
	return s.k.Do(ctx, kernel.Command{Name: name, Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		saved, kept, err := readViews(tx)
		if err != nil {
			return err
		}
		at := slices.IndexFunc(saved, func(v savedtxnview.SavedTxnView) bool { return v.ID == viewID })
		if at < 0 {
			return kernel.ErrNotFound
		}
		return writeViews(tx, change(kept, saved[at]))
	}})
}
