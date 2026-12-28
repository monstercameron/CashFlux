// SPDX-License-Identifier: MIT

package assistant

import (
	"cmp"
	"encoding/json"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/freshness"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/kernelread/dues"
	"github.com/monstercameron/CashFlux/internal/kernelread/neededrates"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/lookback"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/smart"
	"github.com/monstercameron/CashFlux/internal/smartengine"
	"github.com/monstercameron/CashFlux/internal/txnclassify"
	"github.com/monstercameron/CashFlux/internal/unusual"
)

const (
	keySmart     = "cashflux:smart-settings"
	keyFreshness = "cashflux:freshness-dismissals"

	// recentDays is how old a payment can be to be worth a second look.
	recentDays = 30
	// shortDays is how far ahead accounts are watched, as on Accounts and Bills.
	shortDays = 30
	// unsortedMonths is how far back payments without a category are looked for.
	unsortedMonths = 12
	// groupFrom is how many findings of a kind are said as one.
	groupFrom = 3
	// movedMonths is with how many months before the change of a balance is compared. It is unusual from
	// movedTimes of the largest of them on.
	movedMonths, movedTimes = 3, 3
	// movedLeast is the change below which nobody looks, in the smallest unit.
	movedLeast = 100_00
)

// checks are the kinds of findings, by the page they belong to. code is under which earlier versions
// of the app keep whether somebody switched the check off.
var checks = []struct {
	owner Owner
	kind  FactKind
	code  string
}{
	{OfTransactions, FoundDuplicate, "SMART-T2"},
	{OfTransactions, FoundLarge, "SMART-U1"},
	{OfTransactions, FoundNew, "SMART-T20"},
	{OfTransactions, FoundUnsorted, string(FoundUnsorted)},
	{OfBills, FoundUnpaid, "SMART-T7"},
	{OfBills, FoundDearer, "SMART-BL16"},
	{OfAccounts, FoundOverdrawn, string(FoundOverdrawn)},
	{OfAccounts, FoundShort, "SMART-A8"},
	{OfAccounts, FoundOverLimit, string(FoundOverLimit)},
	{OfAccounts, FoundFee, "SMART-A9"},
	{OfAccounts, FoundMoved, "SMART-A1"},
	{OfAccounts, FoundOldBalance, string(FoundOldBalance)},
}

func checkCode(kind FactKind) (string, bool) {
	for _, check := range checks {
		if check.kind == kind {
			return check.code, true
		}
	}
	return "", false
}

// found is what looks unusual and was not dismissed.
type found struct {
	list []Finding
	// unchecked are the currencies whose amounts could not be compared.
	unchecked []string
}

// count counts single findings.
func count(list []Finding) int {
	n := 0
	for _, f := range list {
		n += max(len(f.Each), 1)
	}
	return n
}

func hints(r kernel.Reader) (smart.Settings, error) {
	settings, err := storedIn[smart.Settings](r, kernel.SettingValues, keySmart)
	return smart.Migrate(settings), err
}

func on(settings smart.Settings, code string) bool { return !settings.ExplicitOff[code] }

// findings looks for everything unusual, worst first, using the kernel's derived cache.
func (b *books) findings() (found, error) {
	return cachedFindings(b.r, b.now)
}

// computeFindings evaluates every enabled unusual-finding check on b without reading the cache.
func (b *books) computeFindings() (found, error) {
	settings, err := hints(b.r)
	if err != nil {
		return found{}, err
	}
	var all []Finding
	var cachedEngine *smartengine.Input
	getEngine := func() (smartengine.Input, error) {
		if cachedEngine == nil {
			in, err := b.engine()
			if err != nil {
				return smartengine.Input{}, err
			}
			cachedEngine = &in
		}
		return *cachedEngine, nil
	}
	// Run FoundShort (30-day ahead window) before FoundUnpaid (today) so dues.Book.Ahead computes
	// bills.Outstanding once and serves FoundUnpaid from its ahead cache.
	checkFns := []struct {
		kind FactKind
		look func() ([]Finding, error)
	}{
		{FoundDuplicate, b.duplicates},
		{FoundLarge, func() ([]Finding, error) { return b.largeWith(getEngine) }},
		{FoundNew, func() ([]Finding, error) { return b.freshWith(getEngine) }},
		{FoundUnsorted, b.unsorted},
		{FoundOverdrawn, func() ([]Finding, error) { return b.lacking(dues.Overdrawn) }},
		{FoundShort, func() ([]Finding, error) { return b.lacking(dues.RunningShort) }},
		{FoundOverLimit, func() ([]Finding, error) { return b.lacking(dues.OverLimit) }},
		{FoundUnpaid, b.unpaid},
		{FoundDearer, func() ([]Finding, error) { return b.dearerWith(getEngine) }},
		{FoundFee, b.fees},
		{FoundMoved, b.moved},
		{FoundOldBalance, b.oldBalances},
	}
	for _, check := range checkFns {
		if code, _ := checkCode(check.kind); !on(settings, code) {
			continue
		}
		if err := kernel.Turn(b.r); err != nil {
			return found{}, err
		}
		list, err := check.look()
		if err != nil {
			return found{}, err
		}
		all = append(all, list...)
	}
	all = slices.DeleteFunc(all, func(f Finding) bool { return settings.IsDismissed(f.ID) })
	if err := b.rank(all); err != nil {
		return found{}, err
	}
	unchecked, err := b.unchecked()
	return found{list: grouped(all), unchecked: unchecked}, err
}

// level says what is worse: money that is missing or will be, as on Home and Bills, money that may be lost, what is late,
// and the rest.
var level = map[FactKind]int{
	FoundOverdrawn: 0, FoundShort: 1, FoundOverLimit: 2,
	FoundDuplicate: 3, FoundLarge: 3, FoundNew: 3, FoundDearer: 3, FoundFee: 3, FoundMoved: 3,
	FoundUnpaid: 4, FoundOldBalance: 5, FoundUnsorted: 5,
}

// rank sorts findings by their level, and in each the larger amount first. Of the accounts that will run short the soonest
// comes first, as on the other pages.
func (b *books) rank(list []Finding) error {
	size := map[string]int64{}
	for _, f := range list {
		if f.Says.Amount.Currency == "" {
			continue
		}
		value, err := b.Value(f.Says.Amount)
		if err != nil {
			return err
		}
		if value != nil {
			size[f.ID] = value.Amount
		}
	}
	slices.SortFunc(list, func(x, y Finding) int {
		sooner := 0
		if x.Says.Kind == FoundShort && y.Says.Kind == FoundShort {
			sooner = x.Says.Day.Compare(y.Says.Day)
		}
		return cmp.Or(level[x.Says.Kind]-level[y.Says.Kind], sooner, cmp.Compare(size[y.ID], size[x.ID]), y.Says.Day.Compare(x.Says.Day), cmp.Compare(x.ID, y.ID))
	})
	return nil
}

// grouped makes one entry of three or more findings of a kind, in the place of the worst of them.
func grouped(list []Finding) []Finding {
	each := map[FactKind][]Finding{}
	for _, f := range list {
		each[f.Says.Kind] = append(each[f.Says.Kind], f)
	}
	var out []Finding
	for _, f := range list {
		same := each[f.Says.Kind]
		switch {
		case len(same) < groupFrom:
			out = append(out, f)
		case same[0].ID == f.ID:
			out = append(out, Finding{ID: "all:" + string(f.Says.Kind), Says: Fact{Kind: f.Says.Kind, Count: len(same)}, Fix: f.Fix, Each: same})
		}
	}
	return out
}

func (b *books) duplicates() ([]Finding, error) {
	copies, err := kernelread.KeptCopies(b.r)
	if err != nil {
		return nil, err
	}
	var out []Finding
	for _, c := range kernelread.Open(copies) {
		if !c.Likely {
			continue
		}
		first := c.Entries[0]
		amount, err := first.From.Amount.AbsChecked()
		if err != nil {
			return nil, err
		}
		var ids []string
		for _, entry := range c.Entries {
			ids = append(ids, entry.ID())
		}
		slices.Sort(ids)
		out = append(out, Finding{ID: string(FoundDuplicate) + ":" + strings.Join(ids, "+"), Fix: FixCompare, RecordID: first.ID(),
			Says: Fact{Kind: FoundDuplicate, Name: shop(first.From), Amount: amount, Count: len(c.Entries), Day: dateutil.CalendarDayUTC(first.From.Date)}})
	}
	return out, nil
}

// shop is what a payment is called.
func shop(t domain.Transaction) string {
	return cmp.Or(strings.TrimSpace(t.Payee), strings.TrimSpace(t.Desc))
}

// engine is what the detectors of the app read.
func (b *books) engine() (smartengine.Input, error) {
	aliases, err := kernel.List(b.r, kernel.PayeeAliases)
	return smartengine.Input{Now: b.now, Base: b.Rates.Base, Rates: b.Rates, Accounts: b.Accounts, Transactions: b.Transactions,
		Categories: b.categories, Budgets: b.budgets, Goals: b.All, Recurring: b.Items, Aliases: aliases}, err
}

func (b *books) largeWith(get func() (smartengine.Input, error)) ([]Finding, error) {
	in, err := get()
	if err != nil {
		return nil, err
	}
	var out []Finding
	since := b.Today.AddDate(0, 0, -recentDays)
	findings, unmeasured := smartengine.DetectRecentUnusualFindings(in, since)
	if unmeasured {
		b.unmeasured = []string{unusual.LimitCurrency}
	}
	for _, f := range findings {
		t, ok := b.Payment(f.TxnID)
		if !ok || f.Suppressed || f.Signal != unusual.Spike && f.Signal != unusual.FirstTimeMerchantLarge || dateutil.CalendarDayUTC(t.Date).Before(since) {
			continue
		}
		amount, err := t.Amount.AbsChecked()
		if err != nil {
			return nil, err
		}
		out = append(out, Finding{ID: "SMART-U1:" + string(f.Signal) + ":" + t.ID, Fix: FixPayment, RecordID: t.ID,
			Says: Fact{Kind: FoundLarge, Name: shop(t), Amount: amount, Day: dateutil.CalendarDayUTC(t.Date)}})
	}
	return out, nil
}

func (b *books) freshWith(get func() (smartengine.Input, error)) ([]Finding, error) {
	in, err := get()
	if err != nil {
		return nil, err
	}
	var out []Finding
	for _, s := range smartengine.NewSubscriptions(in) {
		out = append(out, Finding{ID: "SMART-T20:" + s.Key, Fix: FixPayment, RecordID: s.LastTxnID,
			Says: Fact{Kind: FoundNew, Name: s.Name, Amount: s.Paid, Day: dateutil.CalendarDayUTC(s.First)}})
	}
	return out, nil
}

func (b *books) dearerWith(get func() (smartengine.Input, error)) ([]Finding, error) {
	in, err := get()
	if err != nil {
		return nil, err
	}
	in.Recurring = slices.DeleteFunc(slices.Clone(b.Items), func(item domain.Recurring) bool { return !item.Active() || txnclassify.PaysArchived(item, b.Accounts) })
	var out []Finding
	for _, c := range smartengine.CreepInOwnCurrency(in) {
		out = append(out, Finding{ID: "SMART-BL16:" + c.RecurringID + ":" + strconv.FormatInt(c.NewMinor, 10), Fix: FixBill, RecordID: c.RecurringID,
			Says: Fact{Kind: FoundDearer, Name: c.Label, Amount: money.New(c.NewMinor, c.Currency), Than: money.New(c.ExpectedMinor, c.Currency)}})
	}
	return out, nil
}

func (b *books) unpaid() ([]Finding, error) {
	all, err := b.Listed(b.Today)
	if err != nil {
		return nil, err
	}
	var out []Finding
	for _, d := range all {
		if d.State != dues.Overdue || d.BillID == "" {
			continue
		}
		amount, err := d.Amount.AbsChecked()
		if err != nil {
			return nil, err
		}
		out = append(out, Finding{ID: string(FoundUnpaid) + ":" + d.BillID + ":" + d.Day.Format(time.DateOnly), Fix: FixPay, RecordID: cmp.Or(d.ItemID, d.BillID),
			Says: Fact{Kind: FoundUnpaid, Name: d.Name, Amount: amount, Day: d.Day}})
	}
	return out, nil
}

// lackKinds are the findings about an account that lacks money.
var lackKinds = map[dues.TroubleKind]FactKind{dues.Overdrawn: FoundOverdrawn, dues.RunningShort: FoundShort, dues.OverLimit: FoundOverLimit}

// lacking finds the accounts that lack money in one way. A shortage that was dismissed comes back when its day changes.
// One of today does not, because a late bill has to be paid today on every day: like an account that is overdrawn or over its
// limit it comes back in the next month.
func (b *books) lacking(kind dues.TroubleKind) ([]Finding, error) {
	troubles, err := b.troubled()
	if err != nil {
		return nil, err
	}
	var out []Finding
	for _, t := range troubles {
		if t.Kind != kind {
			continue
		}
		until := t.Day.Format("2006-01")
		if t.Day.After(b.Today) {
			until = t.Day.Format(time.DateOnly)
		}
		fact := lackKinds[kind]
		out = append(out, Finding{ID: string(fact) + ":" + t.Account.ID + ":" + until, RecordID: t.Account.ID,
			Says: Fact{Kind: fact, Name: t.Account.Name, Amount: t.Amount, Day: t.Day}})
	}
	return out, nil
}

// troubled asks once for the accounts that lack money.
func (b *books) troubled() ([]dues.Trouble, error) {
	if b.troubles == nil {
		troubles, err := b.Troubles(b.Today.AddDate(0, 0, shortDays))
		if err != nil {
			return nil, err
		}
		b.troubles = &troubles
	}
	return *b.troubles, nil
}

func (b *books) fees() ([]Finding, error) {
	month := lookback.Month(b.Today).Until(b.Today)
	sums := map[string]money.Money{}
	if err := b.spent.ForEach(month, lookback.Out, func(entry lookback.Entry) error {
		t := entry.Transaction
		if lookback.ChargeOf(t.Payee, t.Desc, b.names[t.CategoryID]) == lookback.NoCharge {
			return nil
		}
		amount, err := entry.OwnAmount()
		if err != nil {
			return err
		}
		if sum, ok := sums[t.AccountID]; ok {
			if amount, err = sum.Add(amount); err != nil {
				return err
			}
		}
		sums[t.AccountID] = amount
		return nil
	}); err != nil {
		return nil, err
	}
	var out []Finding
	for _, id := range slices.Sorted(maps.Keys(sums)) {
		account, ok := b.Account(id)
		if !ok || !sums[id].IsPositive() {
			continue
		}
		out = append(out, Finding{ID: string(FoundFee) + ":" + id + ":" + month.From.Format("2006-01") + ":" + strconv.FormatInt(sums[id].Amount, 10), RecordID: id,
			Says: Fact{Kind: FoundFee, Name: account.Name, Amount: sums[id], Day: month.From}})
	}
	return out, nil
}

// moved finds accounts whose balance changed since the first of the month by far more than in any of
// the months before.
func (b *books) moved() ([]Finding, error) {
	first := dateutil.MonthStart(b.Today)
	var days []time.Time
	for i := movedMonths; i >= 0; i-- {
		days = append(days, dateutil.AddMonths(first, -i).AddDate(0, 0, -1))
	}
	days = append(days, b.Today)
	balances, hasBefore, err := balancesThroughDays(b.Accounts, b.Transactions, days)
	if err != nil {
		return nil, err
	}
	var out []Finding
	for _, account := range b.Accounts {
		if account.Archived || !hasBefore[account.ID] {
			continue
		}
		change := func(i int) (int64, error) {
			by, err := money.Sub(balances[i][account.ID].Amount, balances[i-1][account.ID].Amount)
			if err != nil {
				return 0, err
			}
			return money.Abs(by)
		}
		var usual int64
		for i := 1; i <= movedMonths; i++ {
			by, err := change(i)
			if err != nil {
				return nil, err
			}
			usual = max(usual, by)
		}
		now, err := change(len(days) - 1)
		if err != nil {
			return nil, err
		}
		if now < movedLeast || usual == 0 || now/movedTimes < usual {
			continue
		}
		out = append(out, Finding{ID: string(FoundMoved) + ":" + account.ID + ":" + first.Format("2006-01"), RecordID: account.ID,
			Says: Fact{Kind: FoundMoved, Name: account.Name, Amount: money.New(now, account.Currency), Day: first}})
	}
	return out, nil
}

// balancesThroughDays computes cumulative account balances for each non-decreasing
// calendar day in days and reports which accounts have a transaction on or before days[0],
// in one pass over txns (matching ledger.BalancesThrough per day).
func balancesThroughDays(accounts []domain.Account, txns []domain.Transaction, days []time.Time) ([]map[string]money.Money, map[string]bool, error) {
	cutoffs := make([]time.Time, len(days))
	for i, d := range days {
		cutoffs[i] = dateutil.CalendarDayUTC(d)
	}
	deltas := make([]map[string]money.Money, len(days))
	for i := range deltas {
		deltas[i] = make(map[string]money.Money, len(accounts))
	}
	hasBefore := make(map[string]bool, len(accounts))
	invalid := make(map[string]bool)
	running, firstErr := ledger.BalancesThrough(accounts, nil, time.Time{})
	for _, a := range accounts {
		if _, ok := running[a.ID]; !ok {
			invalid[a.ID] = true
		}
	}
	for _, t := range txns {
		day := dateutil.CalendarDayUTC(t.Date)
		if !day.After(cutoffs[0]) {
			hasBefore[t.AccountID] = true
		}
		if invalid[t.AccountID] {
			continue
		}
		if _, ok := running[t.AccountID]; !ok {
			continue
		}
		idx := -1
		for i, c := range cutoffs {
			if !day.After(c) {
				idx = i
				break
			}
		}
		if idx < 0 {
			continue
		}
		if cur, ok := deltas[idx][t.AccountID]; ok {
			next, err := cur.Add(t.Amount)
			if err != nil {
				invalid[t.AccountID] = true
				if firstErr == nil {
					firstErr = err
				}
				continue
			}
			deltas[idx][t.AccountID] = next
		} else {
			deltas[idx][t.AccountID] = t.Amount
		}
	}
	out := make([]map[string]money.Money, len(days))
	for i := range days {
		out[i] = make(map[string]money.Money, len(running))
		for id, bal := range running {
			if invalid[id] {
				continue
			}
			if d, ok := deltas[i][id]; ok {
				next, err := bal.Add(d)
				if err != nil {
					invalid[id] = true
					if firstErr == nil {
						firstErr = err
					}
					continue
				}
				bal = next
				running[id] = bal
			}
			out[i][id] = bal
		}
	}
	return out, hasBefore, firstErr
}

func (b *books) oldBalances() ([]Finding, error) {
	settings, err := kernel.Settings(b.r)
	if err != nil {
		return nil, err
	}
	dismissed, err := storedIn[freshness.Dismissals](b.r, kernel.Values, keyFreshness)
	if err != nil {
		return nil, err
	}
	var out []Finding
	for _, account := range freshness.VisibleStaleAccounts(b.Accounts, kernelread.FreshnessWindows(settings), dismissed, b.now) {
		day := time.Time{}
		if !account.BalanceAsOf.IsZero() {
			day = dateutil.RecordedDay(account.BalanceAsOf, b.now)
		}
		out = append(out, Finding{ID: string(FoundOldBalance) + ":" + account.ID + ":" + day.Format(time.DateOnly), Fix: FixConfirm, RecordID: account.ID,
			Says: Fact{Kind: FoundOldBalance, Name: account.Name, Day: day}})
	}
	return out, nil
}

func (b *books) unsorted() ([]Finding, error) {
	exists := func(id string) bool { _, ok := b.names[id]; return ok }
	sum, err := kernel.NewSummer(b.r)
	if err != nil {
		return nil, err
	}
	since, n, latest := dateutil.AddMonthsClamped(b.Today, -unsortedMonths), 0, ""
	if err := b.spent.ForEach(lookback.Period{From: since, To: b.Today}, lookback.Out, func(entry lookback.Entry) error {
		if !entry.Transaction.NeedsCategory(exists) {
			return nil
		}
		amount, err := entry.OwnAmount()
		if err != nil {
			return err
		}
		if err := sum.Add(amount); err != nil {
			return err
		}
		n, latest = n+1, entry.Transaction.ID
		return nil
	}); err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, nil
	}
	return []Finding{{ID: string(FoundUnsorted) + ":" + latest, Fix: FixSort,
		Says: Fact{Kind: FoundUnsorted, Count: n, Amount: sum.Total().Amount, Currencies: sum.Total().Missing, Day: since, Until: b.Today}}}, nil
}

// unchecked lists the currencies without an exchange rate that findings need: those of recent payments,
// those that the household is asked for anyway, and the one of the limits when a payment may be large.
func (b *books) unchecked() ([]string, error) {
	flow, err := b.spent.Flow(lookback.LastMonths(b.Today, movedMonths+1).Until(b.Today))
	if err != nil {
		return nil, err
	}
	needed, err := neededrates.Of(b.r, b.now)
	if err != nil {
		return nil, err
	}
	return slices.Compact(slices.Sorted(slices.Values(slices.Concat(flow.Out.NoRate, flow.In.NoRate, needed, b.unmeasured)))), nil
}

// storedIn reads a named value. One that cannot be read counts as never set, so that a damaged
// preference cannot take the page away.
func storedIn[T any](r kernel.Reader, values kernel.Keyspace, key string) (T, error) {
	var value, none T
	raw, ok, err := kernel.Value(r, values, key)
	if err != nil || !ok || json.Unmarshal([]byte(raw), &value) != nil {
		return none, err
	}
	return value, nil
}

// keep saves a named value.
func keep(tx *kernel.Tx, values kernel.Keyspace, key string, value any) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return kernel.SetValue(tx, values, key, string(raw))
}
