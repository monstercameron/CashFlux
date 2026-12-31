// SPDX-License-Identifier: MIT

package budgets

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/smoothing"
	"github.com/monstercameron/CashFlux/internal/txnclassify"
)

const overflowPoolFlexSpansKey = "cashflux:budgets:overflow-pool-flex-spans"

// flexSpan marks a half-open [From, To) interval during which Flex budgeting suspended
// new overflow-pool settlements. An empty To means the span is still open.
type flexSpan struct {
	From string `json:"from"`
	To   string `json:"to,omitempty"`
}

func readFlexSpans(r kernel.Reader) ([]flexSpan, error) {
	raw, _, err := kernel.Value(r, kernel.Values, overflowPoolFlexSpansKey)
	if err != nil || raw == "" {
		return nil, err
	}
	var spans []flexSpan
	if err := json.Unmarshal([]byte(raw), &spans); err != nil {
		return nil, err
	}
	return spans, nil
}

func writeFlexSpans(tx *kernel.Tx, spans []flexSpan) error {
	if len(spans) == 0 {
		return kernel.ClearValue(tx, kernel.Values, overflowPoolFlexSpansKey)
	}
	raw, err := json.Marshal(spans)
	if err != nil {
		return err
	}
	return kernel.SetValue(tx, kernel.Values, overflowPoolFlexSpansKey, string(raw))
}

func recordFlexSpan(tx *kernel.Tx, from, to budgeting.Methodology) error {
	if from == to || (from != budgeting.MethodFlex && to != budgeting.MethodFlex) {
		return nil
	}
	spans, err := readFlexSpans(tx)
	if err != nil {
		return err
	}
	today := dateutil.DayStart(tx.Today()).Format(time.DateOnly)
	if to == budgeting.MethodFlex {
		if len(spans) == 0 || spans[len(spans)-1].To != "" {
			spans = append(spans, flexSpan{From: today})
		}
		return writeFlexSpans(tx, spans)
	}
	if len(spans) > 0 && spans[len(spans)-1].To == "" {
		if spans[len(spans)-1].From == today {
			spans = spans[:len(spans)-1]
		} else {
			spans[len(spans)-1].To = today
		}
	}
	return writeFlexSpans(tx, spans)
}

func inFlexSpan(day time.Time, spans []flexSpan) bool {
	if len(spans) == 0 {
		return false
	}
	d := dateutil.DayStart(day)
	for _, s := range spans {
		from, err := time.Parse(time.DateOnly, s.From)
		if err != nil || d.Before(from) {
			continue
		}
		if s.To == "" {
			return true
		}
		to, err := time.Parse(time.DateOnly, s.To)
		if err == nil && d.Before(to) {
			return true
		}
	}
	return false
}

// poolStamp hashes the raw ledger payload together with the evaluated position, ordered
// contribution events, and missing currencies so any change to historical contributions
// invalidates earlier offers even when totals offset.
func poolStamp(ledgerRaw, cur string, pos budgeting.PoolPosition, contribs []budgeting.PoolEvent, missing []string) kernel.Stamp {
	h := sha256.New()
	parts := make([]string, 0, 8+len(contribs)*2)
	parts = append(parts,
		ledgerRaw,
		cur,
		strconv.FormatInt(pos.Contributed, 10),
		strconv.FormatInt(pos.Drawn, 10),
		strconv.FormatInt(pos.Balance, 10),
		strconv.FormatInt(pos.Available, 10),
		strconv.FormatInt(pos.Shortfall, 10),
		strings.Join(missing, ","),
	)
	ordered := slices.Clone(contribs)
	slices.SortStableFunc(ordered, func(a, b budgeting.PoolEvent) int {
		return cmp.Or(a.Day.Compare(b.Day), cmp.Compare(a.AmountMinor, b.AmountMinor))
	})
	for _, ev := range ordered {
		parts = append(parts, ev.Day.Format(time.DateOnly), strconv.FormatInt(ev.AmountMinor, 10))
	}
	for i, part := range parts {
		if i > 0 {
			h.Write([]byte{0})
		}
		h.Write([]byte(part))
	}
	return kernel.Stamp(hex.EncodeToString(h.Sum(nil)[:16]))
}

func unratedBillMissing(views []budgeting.ViewBudget, unratedBills []domain.Recurring, accounts []domain.Account, rates currency.Rates, base string, after, until time.Time) []string {
	if len(unratedBills) == 0 || len(views) == 0 {
		return nil
	}
	var out []string
	for _, bill := range unratedBills {
		if (!bill.Active() && !bill.EverSpread()) || txnclassify.PaysArchived(bill, accounts) {
			continue
		}
		vers := bill.Versions()
		for i, ver := range vers {
			if _, err := rates.Convert(money.New(1, ver.Amount.Currency), base); !currency.NoRate(err) {
				continue
			}
			if !billVersionInWindow(bill, vers, i, after, until) {
				continue
			}
			verBill := bill.As(ver)
			if verBill.CategoryID == "" {
				verBill.CategoryID = bill.CategoryID
			}
			if verBill.AccountID == "" {
				verBill.AccountID = bill.AccountID
			}
			verBill.Amount = ver.Amount
			if billVersionMatchesViews(views, verBill, accounts) {
				out = append(out, ver.Amount.Currency)
			}
		}
	}
	return out
}

func billVersionInWindow(bill domain.Recurring, vers domain.BillVersions, idx int, after, until time.Time) bool {
	ver := vers[idx]
	if ver.Stopped {
		return false
	}
	winStart := after
	if idx > 0 && !vers[idx-1].Until.IsZero() {
		if begin := dateutil.DayStart(vers[idx-1].Until).AddDate(0, 0, 1); begin.After(winStart) {
			winStart = begin
		}
	}
	winEnd := until
	if !ver.Until.IsZero() {
		endExcl := dateutil.DayStart(ver.Until).AddDate(0, 0, 1)
		if ver.Spread && !ver.Through.IsZero() {
			if throughExcl := dateutil.DayStart(ver.Through).AddDate(0, 0, 1); throughExcl.After(endExcl) {
				endExcl = throughExcl
			}
		}
		if endExcl.Before(winEnd) {
			winEnd = endExcl
		}
	}
	if !winStart.Before(winEnd) {
		return false
	}
	if ver.Spread {
		return true
	}
	due := smoothing.NextFrom(bill.As(ver), winStart)
	return !due.IsZero() && due.Before(winEnd)
}

func billVersionMatchesViews(views []budgeting.ViewBudget, verBill domain.Recurring, accounts []domain.Account) bool {
	for _, v := range views {
		if v.Budget.IsSaving() || v.Budget.TrackingOnly {
			continue
		}
		if budgeting.CountsBill(v.Budget, verBill, accounts, v.Covers) {
			return true
		}
	}
	return false
}

func rekeyPoolLedgerDraws(tx *kernel.Tx, before, after domain.Budget, in calendar) error {
	if len(before.PeriodPoolCovers) == 0 || (before.Period == after.Period && maps.Equal(before.PeriodPoolCovers, after.PeriodPoolCovers)) {
		return nil
	}
	keys := slices.Sorted(maps.Keys(before.PeriodPoolCovers))
	mapping, err := budgeting.MapPeriodKeys(before, after, keys, in.day, in.weekStart, in.payday)
	if err != nil {
		return err
	}
	cur := before.WithBaseCurrency(in.base).Limit.Currency
	ledger, _, _, err := readPoolLedgerRaw(tx, cur)
	if err != nil {
		return err
	}
	changed := false
	for i := range ledger.Draws {
		d := &ledger.Draws[i]
		if d.BudgetID != before.ID {
			continue
		}
		if mapped, ok := mapping[d.PeriodStart]; ok && mapped != d.PeriodStart {
			d.PeriodStart = mapped
			changed = true
		}
	}
	if !changed {
		return nil
	}
	return writePoolLedger(tx, ledger)
}

func hasEndedPeriod(tx *kernel.Tx, b domain.Budget, today time.Time) (bool, error) {
	if hasEndedMonth(b, today) || len(b.PeriodPoolCovers) > 0 {
		return true, nil
	}
	prefs, err := kernelread.Preferences(tx)
	if err != nil {
		return false, err
	}
	day := dateutil.DayStart(today)
	month := dateutil.MonthStart(day)
	return len(budgeting.EndedIn(b, month, day, prefs.WeekStartWeekday(), prefs.PayAnchor())) > 0, nil
}

func removalEndDay(tx *kernel.Tx, b domain.Budget, in calendar) time.Time {
	today := dateutil.DayStart(tx.Today())
	month := dateutil.MonthStart(today)
	latest := month
	for _, span := range budgeting.EndedIn(b, month, today, in.weekStart, in.payday) {
		if _, active := budgeting.ActiveRange(b, span.Start, span.End); !active {
			continue
		}
		if budgeting.RolloverModeOn(b, span.Start, in.method) != domain.RolloverPool {
			continue
		}
		if end := dateutil.DayStart(span.End); end.After(latest) {
			latest = end
		}
	}
	return latest
}

func hasEndedMonth(b domain.Budget, today time.Time) bool {
	month := dateutil.MonthStart(dateutil.DayStart(today))
	return b.EffectiveFrom.IsZero() || dateutil.DayStart(b.EffectiveFrom).Before(month)
}

// reverseOwnCoversAt undoes every non-permanent Cover leg on b with a live partner whose period
// ends after cutoff, so recordRemovedCarry matches reverseCoversAt.
func reverseOwnCoversAt(tx *kernel.Tx, b domain.Budget, cutoff time.Time) (domain.Budget, error) {
	if len(b.PeriodCovers) == 0 {
		return b, nil
	}
	prefs, err := kernelread.Preferences(tx)
	if err != nil {
		return b, err
	}
	weekStart, payday := prefs.WeekStartWeekday(), prefs.PayAnchor()
	all, err := kernel.List(tx, kernel.Budgets)
	if err != nil {
		return b, err
	}
	live := make(map[string]bool, len(all))
	for _, other := range all {
		if other.ID != b.ID && other.EndedOn.IsZero() {
			live[other.ID] = true
		}
	}
	for _, key := range slices.Sorted(maps.Keys(b.PeriodCovers)) {
		start, err := time.Parse(time.DateOnly, key)
		if err != nil {
			continue
		}
		_, end := budgeting.RangeOn(b, start, weekStart, payday)
		if !end.After(cutoff) {
			continue
		}
		for _, partner := range slices.Sorted(maps.Keys(b.PeriodCovers[key])) {
			if !live[partner] {
				continue
			}
			b, _, err = reverseCoverLeg(b, key, start, partner)
			if err != nil {
				return b, err
			}
		}
	}
	return b, nil
}

func reverseOwnCoversAndPool(tx *kernel.Tx, b domain.Budget, in calendar, endedOn time.Time) (domain.Budget, error) {
	var err error
	if b, err = reverseOwnCoversAt(tx, b, endedOn); err != nil {
		return b, err
	}
	return reverseOwnPoolDraws(tx, b, in, endedOn)
}

func reverseOwnPoolDraws(tx *kernel.Tx, b domain.Budget, in calendar, endedOn time.Time) (domain.Budget, error) {
	if len(b.PeriodPoolCovers) == 0 {
		return b, nil
	}
	cur := b.WithBaseCurrency(in.base).Limit.Currency
	var dropKeys map[string]bool
	for _, key := range slices.Sorted(maps.Keys(b.PeriodPoolCovers)) {
		amt := b.PeriodPoolCovers[key]
		if amt == 0 {
			continue
		}
		start, err := time.Parse(time.DateOnly, key)
		if err != nil {
			continue
		}
		_, end := budgeting.RangeOn(b, start, in.weekStart, in.payday)
		if !end.After(endedOn) {
			continue
		}
		if b, err = b.WithPeriodPoolCover(start, -amt); err != nil {
			return b, err
		}
		if b.PeriodBoosts[key] != 0 {
			if b, err = b.WithPeriodMoveChecked(start, -amt); err != nil {
				return b, err
			}
		}
		if dropKeys == nil {
			dropKeys = make(map[string]bool)
		}
		dropKeys[key] = true
	}
	if len(dropKeys) == 0 {
		return b, nil
	}
	ledger, _, _, err := readPoolLedgerRaw(tx, cur)
	if err != nil {
		return b, err
	}
	ledger.Draws = slices.DeleteFunc(ledger.Draws, func(d domain.OverflowDraw) bool {
		return d.BudgetID == b.ID && dropKeys[d.PeriodStart]
	})
	return b, writePoolLedger(tx, ledger)
}

func removeBudgetPoolDraws(tx *kernel.Tx, budgetID string) error {
	names, err := kernel.Names(tx, kernel.Values)
	if err != nil {
		return err
	}
	for _, name := range names {
		cur, ok := strings.CutPrefix(name, overflowPoolKeyPrefix)
		if !ok || cur == "" {
			continue
		}
		ledger, _, _, err := readPoolLedgerRaw(tx, cur)
		if err != nil {
			return err
		}
		before := len(ledger.Draws)
		ledger.Draws = slices.DeleteFunc(ledger.Draws, func(d domain.OverflowDraw) bool {
			return d.BudgetID == budgetID
		})
		if len(ledger.Draws) != before {
			if err := writePoolLedger(tx, ledger); err != nil {
				return err
			}
		}
	}
	return nil
}

func fillLineCushion(line *Line) error {
	cushion := max(line.CarriedIn.Amount, 0)
	if line.PoolCovered.IsPositive() && line.PoolCovered.Currency == line.Limit.Currency {
		var err error
		if cushion, err = money.Add(cushion, line.PoolCovered.Amount); err != nil {
			return err
		}
	}
	if cushion > 0 && line.Limit.Amount > cushion {
		line.CushionBase = money.New(line.Limit.Amount-cushion, line.Limit.Currency)
	}
	if line.PoolCovered.IsPositive() && line.PoolCovered.Currency == line.Raised.Currency {
		other, err := line.Raised.Sub(line.PoolCovered)
		if err != nil {
			return err
		}
		line.OtherRaised = other
		return nil
	}
	line.OtherRaised = line.Raised
	return nil
}

func (c calendar) fillYearPoolCovered(out *Year, budgets []domain.Budget) error {
	byID := make(map[string]domain.Budget, len(budgets))
	for _, b := range budgets {
		byID[b.ID] = b
	}
	var missing []string
	for i := range out.Budgets {
		for m := range 12 {
			out.Budgets[i].Months[m].PoolCovered = money.Zero(c.base)
		}
		b, ok := byID[out.Budgets[i].ID]
		if !ok {
			continue
		}
		cur := b.WithBaseCurrency(c.base).Limit.Currency
		for _, key := range slices.Sorted(maps.Keys(b.PeriodPoolCovers)) {
			raw := b.PeriodPoolCovers[key]
			if raw <= 0 {
				continue
			}
			start, err := time.Parse(time.DateOnly, key)
			if err != nil || start.Year() != out.Year {
				continue
			}
			if budgeting.DirectionOn(b, start).IsSaving() {
				continue
			}
			converted, err := c.rates.Convert(money.New(raw, cur), c.base)
			if currency.NoRate(err) {
				missing = append(missing, cur)
				continue
			}
			if err != nil {
				return err
			}
			m := int(start.Month()) - 1
			if out.Budgets[i].Months[m].PoolCovered, err = out.Budgets[i].Months[m].PoolCovered.Add(converted); err != nil {
				return err
			}
		}
	}
	for m := range 12 {
		total := money.Zero(c.base)
		for _, line := range out.Budgets {
			if line.Months[m].PoolCovered.IsZero() {
				continue
			}
			var err error
			if total, err = total.Add(line.Months[m].PoolCovered); err != nil {
				return err
			}
		}
		out.Months[m].PoolCovered = total
	}
	if len(missing) > 0 {
		out.Missing = c.missing(append(out.Missing, missing...))
	}
	return nil
}
