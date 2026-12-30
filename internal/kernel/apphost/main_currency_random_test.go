// SPDX-License-Identifier: MIT

package apphost_test

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"math/rand/v2"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountedit"
	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/kernel/investments"
	"github.com/monstercameron/CashFlux/internal/kernel/networth"
	"github.com/monstercameron/CashFlux/internal/kernel/pages"
	"github.com/monstercameron/CashFlux/internal/kernel/reports"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/quantity"
	"github.com/monstercameron/CashFlux/internal/widgetcfg"
)

// Random households that count in another main currency again and again, with records of older versions that do not
// name their currency. Everything they show is compared with sums made here by hand, and every change is undone and
// put back. The households come from an independent check of the app.

func TestRandomHouseholdsChangeTheirMainCurrency(t *testing.T) {
	for seed := range uint64(12) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) { t.Parallel(); mcHousehold(t, seed) })
	}
}

func TestRandomInvestorsChangeTheirMainCurrency(t *testing.T) {
	for seed := range uint64(30) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) { t.Parallel(); mcInvestor(t, seed) })
	}
}

// old puts holdings and sales of an older version into the accounts: none of them names its currency. Those in
// accounts in dollars are in dollars, which is what the household counts in. Those in euros are a question.
func (e *mcEnv) old(rnd *rand.Rand, number int, accountID string) (domain.Holding, domain.RealizedSale) {
	e.Helper()
	day := e.now.AddDate(0, 0, -400-rnd.IntN(500))
	h := domain.Holding{ID: fmt.Sprintf("h%03d", number), AccountID: accountID, Ticker: fmt.Sprint("T", number), Name: fmt.Sprint("Fund ", number),
		Shares: float64(1 + rnd.IntN(40)), CostBasisMinor: 1 + rnd.Int64N(900_000), CurrentPriceMinorPerShare: 1 + rnd.Int64N(20_000)}
	h.Lots = []domain.Lot{{ID: h.ID, Date: mcDay(day.Year(), day.Month(), day.Day()), Shares: h.Shares, CostBasisMinor: h.CostBasisMinor}}
	e.must(e.app.Store().PutHolding(h))
	closed := h
	closed.ID, closed.Lots = "gone"+h.ID, nil
	gain := rnd.Int64N(50_000) - 20_000
	sale := domain.RealizedSale{ID: "sale" + h.ID, AccountID: accountID, HoldingID: closed.ID, Name: h.Name, Shares: h.Shares, Date: mcDay(2026, 3, 2), Method: "fifo",
		ProceedsMinor: 100_000 + gain, BasisMinor: 100_000, GainMinor: gain, LongTermGainMinor: gain, SaleDetails: domain.SaleDetails{Closed: &closed,
			Used: []domain.SoldLot{{Shares: quantity.Decimal(h.Shares) * quantity.One, BasisMinor: 100_000, ProceedsMinor: 100_000 + gain}}}}
	if accountID != "eu" && rnd.IntN(2) == 0 {
		sale.Currency = "USD" // sold today, when the sale named its currency and the holding did not
	}
	e.must(e.app.Store().PutRealizedSale(sale))
	return h, sale
}

// asks fails the test unless the page asks whether the old records of the account in euros are in euros or in
// dollars, which is what the household counted in when they were entered.
func (e *mcEnv) asks(where string, count int) {
	e.Helper()
	page, err := e.host.Investments.Page(e.ctx, investments.View{})
	e.must(err)
	if len(page.Unclear) != 1 || page.Unclear[0].Entered != "USD" || page.Unclear[0].Currency != "EUR" || len(page.Unclear[0].HoldingIDs) != count || len(page.Unclear[0].SaleIDs) != count {
		e.Fatalf("%s: it asks about %+v", where, page.Unclear)
	}
}

const mcOne = investments.Decimal(100_000_000)

type mcSettings struct{ settings.Host }

func (*mcSettings) Service(context.Context) (settings.Service, error) { return settings.Service{}, nil }

func (*mcSettings) SyncStatus(context.Context) (settings.SyncStatus, error) {
	return settings.SyncStatus{}, nil
}

func (*mcSettings) LockStatus(context.Context) (settings.LockStatus, error) {
	return settings.LockStatus{}, nil
}

func (*mcSettings) Books(context.Context) (settings.Books, error) { return settings.Books{}, nil }

func (*mcSettings) Outside(context.Context) (settings.Permission, error) {
	return settings.PermissionRefused, nil
}

func (*mcSettings) Ask(context.Context, string) (string, error) { return "", nil }

func (*mcSettings) Guard(settings.Guard) {}

type mcEnv struct {
	*testing.T
	ctx  context.Context
	app  *appstate.App
	host *apphost.Host
	now  time.Time
}

func newMC(t *testing.T, now time.Time, sample bool) *mcEnv {
	t.Helper()
	app, err := appstate.New(io.Discard, sample)
	if err != nil {
		t.Fatal(err)
	}
	e := &mcEnv{T: t, ctx: context.Background(), app: app, now: now}
	app.SetClock(func() time.Time { return e.now })
	app.SetActiveRoleFunc(func() domain.MemberRole { return domain.RoleOwner })
	if e.host, err = apphost.New(app, apphost.Options{Device: new(household.Memory), Settings: &mcSettings{}}); err != nil {
		t.Fatal(err)
	}
	return e
}

func (e *mcEnv) must(err error) {
	e.Helper()
	if err != nil {
		e.Fatal(err)
	}
}

func (e *mcEnv) dump() []byte {
	e.Helper()
	ds, err := e.app.Store().Snapshot()
	e.must(err)
	ds.AuditEntries = nil
	b, err := json.Marshal(ds)
	e.must(err)
	return b
}

func mcDiff(a, b []byte) string {
	i := 0
	for i < len(a) && i < len(b) && a[i] == b[i] {
		i++
	}
	cut := func(x []byte) string { return string(x[max(0, i-120):min(len(x), i+160)]) }
	return "\n  was " + cut(a) + "\n  got " + cut(b)
}

func (e *mcEnv) exact(label string, fn func() (kernel.Receipt, error)) kernel.Receipt {
	e.Helper()
	before := e.dump()
	r, err := fn()
	if err != nil {
		e.Fatalf("%s: %v", label, err)
	}
	after := e.dump()
	u, err := e.host.Kernel.Undo(e.ctx, r)
	if err != nil {
		e.Fatalf("%s: undo: %v", label, err)
	}
	if got := e.dump(); !bytes.Equal(before, got) {
		e.Errorf("%s: undo is not exact%s", label, mcDiff(before, got))
	}
	redo, err := e.host.Kernel.Undo(e.ctx, u)
	if err != nil {
		e.Fatalf("%s: redo: %v", label, err)
	}
	if got := e.dump(); !bytes.Equal(after, got) {
		e.Errorf("%s: redo is not exact%s", label, mcDiff(after, got))
	}
	return redo
}

func (e *mcEnv) integrity(where string) {
	e.Helper()
	s := e.app.Store()
	accts, _ := s.ListAccounts()
	txns, _ := s.ListTransactions()
	buds, _ := s.ListBudgets()
	gls, _ := s.ListGoals()
	recs, _ := s.ListRecurring()
	links, _ := s.ListTxnLinks()
	st, err := s.GetSettings()
	e.must(err)
	for _, f := range integrity.Run(integrity.Input{Accounts: accts, Transactions: txns, Budgets: buds, Goals: gls, Recurring: recs,
		Links: links, Rates: st.RatesIn(st.BaseCurrency), Today: dateutil.CalendarDayUTC(e.now)}) {
		if f.Severity == integrity.SevWarning {
			e.Errorf("%s: integrity %+v", where, f)
		}
	}
}

func (e *mcEnv) member(id, name string, role domain.MemberRole) {
	e.Helper()
	_, err := e.host.Household.AddPerson(e.ctx, household.PersonDraft{ID: id, Name: name, Role: role})
	e.must(err)
}

func (e *mcEnv) account(id string, typ domain.AccountType, cur string, opening int64, owner string) {
	e.Helper()
	if owner == "" {
		owner = domain.GroupOwnerID
	}
	_, err := e.host.Accounts.Add(e.ctx, accounts.Draft{ID: id, Details: accountedit.Details{Name: "Acct " + id, Type: typ, Currency: cur, OwnerID: owner},
		Start: &accounts.Start{Amount: money.New(opening, cur), Owed: typ == domain.TypeCreditCard || typ == domain.TypeLoan}})
	e.must(err)
}

func (e *mcEnv) category(id, name string, kind categories.Kind) {
	e.Helper()
	_, err := e.host.Categories.Add(e.ctx, categories.Draft{ID: id, Name: name, Kind: kind})
	e.must(err)
}

func (e *mcEnv) ref(id string) transactions.Ref {
	e.Helper()
	refs, err := e.host.Transactions.Refs(e.ctx, []string{id})
	if err != nil || len(refs) != 1 {
		e.Fatalf("refs(%s): %v %v", id, refs, err)
	}
	return refs[0]
}

func (e *mcEnv) balance(id string) money.Money {
	e.Helper()
	b, err := e.host.Accounts.Balance(e.ctx, id)
	e.must(err)
	return b.Now
}

func (e *mcEnv) rate(code, quote string) {
	e.Helper()
	page, err := e.host.Settings.Currencies(e.ctx)
	e.must(err)
	var stamp kernel.Stamp
	for _, r := range page.Rates {
		if r.Code == code {
			stamp = r.Stamp
		}
	}
	_, err = e.host.Settings.SetRate(e.ctx, settings.RateEdit{RateDraft: settings.RateDraft{Code: code, Worth: quote, Day: dateutil.CalendarDayUTC(e.now)}, Stamp: stamp})
	e.must(err)
}

// base changes the main currency, undoes it and puts it back.
func (e *mcEnv) base(code string) kernel.Receipt {
	e.Helper()
	p, err := e.host.Settings.PreviewBase(e.ctx, settings.BaseDraft{Code: code})
	e.must(err)
	return e.exact("main currency "+code, func() (kernel.Receipt, error) {
		return e.host.Settings.SetBase(e.ctx, settings.BaseDraft{Code: code}, p.Stamp)
	})
}

func (e *mcEnv) sales() []domain.RealizedSale {
	s, err := e.app.Store().ListRealizedSales()
	e.must(err)
	return s
}

func mcDay(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }

func mcAmt(minor int64, cur string) *money.Money { m := money.New(minor, cur); return &m }

var mcWorth = map[string]int64{"USD": 100000, "EUR": 125000, "KWD": 320000, "JPY": 800}

var mcDec = map[string]int64{"USD": 100, "EUR": 100, "KWD": 1000, "JPY": 1, "CHF": 100}

func mcConv(minor int64, from, to string) (int64, bool) {
	if from == to {
		return minor, true
	}
	if mcWorth[from] == 0 || mcWorth[to] == 0 {
		return 0, false
	}
	r := new(big.Rat).SetFrac64(minor, mcDec[from])
	r.Mul(r, new(big.Rat).SetFrac64(mcWorth[from], mcWorth[to]))
	r.Mul(r, new(big.Rat).SetInt64(mcDec[to]))
	neg := r.Sign() < 0
	r.Abs(r).Add(r, big.NewRat(1, 2))
	q := new(big.Int).Quo(r.Num(), r.Denom()).Int64()
	if neg {
		q = -q
	}
	return q, true
}

func mcAbs(x int64) int64 { return max(x, -x) }

type mcSums struct {
	in, out int64
	missing map[string]bool
	n       int
}

func (e *mcEnv) hand(base string, from, to time.Time, keep func(domain.Transaction) bool) mcSums {
	all, err := e.app.Store().ListTransactions()
	e.must(err)
	links, err := e.app.Store().ListTxnLinks()
	e.must(err)
	today := mcDay(e.now.Year(), e.now.Month(), e.now.Day())
	byID := map[string]domain.Transaction{}
	for _, t := range all {
		byID[t.ID] = t
	}
	off := map[string]int64{}
	// Refunds share a purchase in the order in which they were linked. One that is still ahead keeps its part.
	slices.SortFunc(links, func(a, b domain.TxnLink) int {
		return cmp.Or(a.CreatedAt.Compare(b.CreatedAt), byID[a.TxnIDs[len(a.TxnIDs)-1]].Date.Compare(byID[b.TxnIDs[len(b.TxnIDs)-1]].Date), cmp.Compare(a.ID, b.ID))
	})
	used := map[string]int64{}
	left := func(id string) int64 { return mcAbs(byID[id].Amount.Amount) - used[id] }
	for _, l := range links {
		if l.Kind != domain.TxnLinkRefundPair {
			continue
		}
		b, r := byID[l.TxnIDs[0]], byID[l.TxnIDs[1]]
		if b.ID == "" || r.ID == "" || b.ExcludeFromReports || r.ExcludeFromReports || b.TransferAccountID != "" || r.TransferAccountID != "" {
			continue
		}
		n := l.Amount.Amount
		if n == 0 {
			n = r.Amount.Amount
		}
		n = min(n, left(b.ID), left(r.ID))
		used[b.ID] += n
		used[r.ID] += n
		if !r.Date.After(today) && !b.Date.After(today) {
			off[b.ID] += n
			off[r.ID] -= n
		}
	}
	s := mcSums{missing: map[string]bool{}}
	for _, t := range all {
		if t.TransferAccountID != "" || t.ExcludeFromReports || t.Date.Before(from) || t.Date.After(to) || t.Date.After(today) || keep != nil && !keep(t) {
			continue
		}
		own := t.Amount.Amount + off[t.ID]
		v, ok := mcConv(own, t.Amount.Currency, base)
		if !ok {
			if own != 0 {
				s.missing[t.Amount.Currency] = true
			}
			continue
		}
		s.n++
		if t.Amount.Amount < 0 || t.MoneyBack && off[t.ID] == 0 {
			s.out -= v
		} else {
			s.in += v
		}
	}
	return s
}

func mcHousehold(t *testing.T, seed uint64) {
	rnd := rand.New(rand.NewPCG(seed, 6))
	todays := []time.Time{mcDay(2026, 3, 31), mcDay(2026, 12, 31), mcDay(2027, 1, 1), mcDay(2028, 2, 29), mcDay(2026, 7, 14)}
	now := todays[rnd.IntN(len(todays))].Add(time.Duration(rnd.IntN(23)) * time.Hour)
	e := newMC(t, now, false)
	today := mcDay(now.Year(), now.Month(), now.Day())
	e.member("ann", "Ann", domain.RoleOwner)
	e.member("ben", "Ben", domain.RoleAdmin)
	base := "USD"
	e.rate("EUR", "1.25")
	e.rate("KWD", "3.2")
	e.rate("JPY", "0.008")
	curs := []string{"USD", "USD", "EUR", "KWD", "JPY", "CHF"}
	owners := []string{"", "ann", "ben"}
	opening := map[string]int64{}
	cur := map[string]string{}
	var accts []string
	for i, c := range curs {
		id := "a" + strconv.Itoa(i)
		opening[id], cur[id] = int64(rnd.IntN(900000)), c
		e.account(id, domain.TypeChecking, c, opening[id], owners[rnd.IntN(3)])
		accts = append(accts, id)
	}
	for i := range 4 {
		e.category("s"+strconv.Itoa(i), "Spend "+strconv.Itoa(i), categories.Spending)
	}
	_, err := e.host.Categories.Add(e.ctx, categories.Draft{ID: "s0a", Name: "Sub 0a", Kind: categories.Spending, PartOfID: "s0"})
	e.must(err)
	e.category("inc", "Pay", categories.Income)
	cats := []string{"s0", "s0a", "s1", "s2", "s3"}
	n := 0
	refused := 0
	try := func(label string, fn func() (kernel.Receipt, error)) {
		t.Helper()
		// refusals are fine; what is done has to be undone exactly
		var bad *kernel.InvalidError
		probe := e.dump()
		r, err := fn()
		if err != nil {
			if errors.As(err, &bad) || errors.Is(err, kernel.ErrConflict) || errors.Is(err, kernel.ErrInvalid) || errors.Is(err, kernel.ErrExists) || errors.Is(err, kernel.ErrNotFound) {
				refused++
				if string(probe) != string(e.dump()) {
					t.Errorf("%s was refused and changed something", label)
				}
				return
			}
			t.Fatalf("%s: %v", label, err)
		}
		after := e.dump()
		u, err := e.host.Kernel.Undo(e.ctx, r)
		if err != nil {
			t.Fatalf("%s: undo %v", label, err)
		}
		if got := e.dump(); string(got) != string(probe) {
			t.Errorf("%s: undo is not exact %s", label, mcDiff(probe, got))
		}
		if _, err = e.host.Kernel.Undo(e.ctx, u); err != nil {
			t.Fatalf("%s: redo %v", label, err)
		}
		if got := e.dump(); string(got) != string(after) {
			t.Errorf("%s: redo is not exact %s", label, mcDiff(after, got))
		}
	}
	someDay := func() time.Time { return today.AddDate(0, 0, 4-rnd.IntN(70)) }
	pick := func(want func(domain.Transaction) bool) (domain.Transaction, bool) {
		all, err := e.app.Store().ListTransactions()
		e.must(err)
		all = slices.DeleteFunc(all, func(x domain.Transaction) bool { return !want(x) })
		if len(all) == 0 {
			return domain.Transaction{}, false
		}
		return all[rnd.IntN(len(all))], true
	}
	any := func(domain.Transaction) bool { return true }
	for range 90 {
		n++
		id := fmt.Sprintf("t%03d", n)
		switch k := rnd.IntN(20); {
		case k < 9:
			a := accts[rnd.IntN(len(accts))]
			d := transactions.Draft{ID: id, AccountID: a, Day: someDay(), Payee: "Shop " + strconv.Itoa(rnd.IntN(4)), Amount: mcAmt(1+int64(rnd.IntN(30000)), cur[a]), LeftOut: rnd.IntN(12) == 0}
			switch rnd.IntN(4) {
			case 0:
				d.ComesIn, d.CategoryID = true, "inc"
			case 1:
				d.ComesIn, d.MoneyBack, d.CategoryID = true, true, cats[rnd.IntN(len(cats))]
			default:
				d.CategoryID = cats[rnd.IntN(len(cats))]
			}
			if rnd.IntN(3) == 0 {
				d.MemberIDs = [][]string{{"ann"}, {"ben"}, {"ann", "ben"}}[rnd.IntN(3)]
			}
			if rnd.IntN(3) == 0 {
				d.Tags = [][]string{{"x"}, {"y"}, {"x", "y"}}[rnd.IntN(3)]
			}
			try("add", func() (kernel.Receipt, error) { return e.host.Transactions.Add(e.ctx, d) })
		case k < 12: // refund
			b, ok := pick(func(x domain.Transaction) bool { return x.Amount.IsNegative() && x.TransferAccountID == "" })
			if !ok {
				continue
			}
			d := transactions.Draft{ID: id, AccountID: b.AccountID, Day: b.Date.AddDate(0, 0, rnd.IntN(25)), Payee: b.Payee, Amount: mcAmt(1+rnd.Int64N(mcAbs(b.Amount.Amount)*5/4+1), b.Amount.Currency), ComesIn: true, CategoryID: "inc"}
			if rnd.IntN(2) == 0 {
				d.MoneyBack, d.CategoryID = true, "s1"
			}
			try("add refund", func() (kernel.Receipt, error) { return e.host.Transactions.Add(e.ctx, d) })
			if x, ok := pick(func(x domain.Transaction) bool { return x.ID == id }); ok {
				try("link", func() (kernel.Receipt, error) {
					return e.host.Transactions.Link(e.ctx, transactions.Link{Transaction: e.ref(x.ID), Kind: transactions.LinkRefund, RecordID: b.ID})
				})
			}
		case k < 14: // split, one line may take off
			x, ok := pick(func(x domain.Transaction) bool { return x.TransferAccountID == "" && mcAbs(x.Amount.Amount) > 10 })
			if !ok {
				continue
			}
			size := mcAbs(x.Amount.Amount)
			one, two := 1+rnd.Int64N(size/2), 1+rnd.Int64N(size/3)
			s := transactions.Split{Ref: e.ref(x.ID), Lines: []transactions.SplitLine{{ID: "l1", CategoryID: cats[rnd.IntN(5)], Amount: mcAmt(one, x.Amount.Currency)},
				{ID: "l2", CategoryID: cats[rnd.IntN(5)], Amount: mcAmt(two, x.Amount.Currency), MemberID: "ann"}, {ID: "l3", CategoryID: cats[rnd.IntN(5)]}}}
			try("split", func() (kernel.Receipt, error) { return e.host.Transactions.Split(e.ctx, s) })
		case k < 16: // transfer
			x, ok := pick(func(x domain.Transaction) bool { return x.TransferAccountID == "" })
			if !ok {
				continue
			}
			to := accts[rnd.IntN(len(accts))]
			p := transactions.Pairing{Transaction: e.ref(x.ID), NewID: id, AccountID: to}
			if cur[to] != x.Amount.Currency {
				p.Received = mcAmt(1+int64(rnd.IntN(9000)), cur[to])
			}
			try("make transfer", func() (kernel.Receipt, error) { return e.host.Transactions.MakeTransfer(e.ctx, p) })
		case k < 17:
			if x, ok := pick(func(x domain.Transaction) bool { return x.TransferAccountID != "" }); ok {
				try("end transfer", func() (kernel.Receipt, error) { return e.host.Transactions.EndTransfer(e.ctx, e.ref(x.ID)) })
			}
		case k < 18:
			x, _ := pick(any)
			y, ok := pick(any)
			if ok && x.ID != y.ID {
				try("group", func() (kernel.Receipt, error) {
					return e.host.Transactions.Group(e.ctx, "g"+id, []transactions.Ref{e.ref(x.ID), e.ref(y.ID)})
				})
			}
		case k < 19:
			if x, ok := pick(any); ok {
				try("remove", func() (kernel.Receipt, error) {
					return e.host.Transactions.Remove(e.ctx, []transactions.Ref{e.ref(x.ID)})
				})
			}
		default:
			{
				next := []string{"USD", "EUR", "KWD", "JPY"}[rnd.IntN(4)]
				if next != base {
					e.base(next)
					base = next
				}
			}
		}
	}
	_, err = e.host.Pages.Add(e.ctx, pages.Draft{ID: "p", Name: "Flow", Opening: "{{income}} {{expense}} {{net_worth}}"})
	e.must(err)
	mcCompare(e, base, today, accts, cur, opening)
	t.Logf("seed %d: %s, today %s, %d refused", seed, base, today.Format(time.DateOnly), refused)
}

func mcCompare(e *mcEnv, base string, today time.Time, accts []string, cur map[string]string, opening map[string]int64) {
	e.Helper()
	t := e.T
	all, err := e.app.Store().ListTransactions()
	e.must(err)
	worth := int64(0)
	for _, a := range accts {
		sum := opening[a]
		for _, x := range all {
			if x.AccountID == a && !x.Date.After(today) {
				sum += x.Amount.Amount
			}
		}
		if got := e.balance(a); got.Amount != sum {
			t.Errorf("balance of %s: %v, by hand %d", a, got, sum)
		}
		if v, ok := mcConv(sum, cur[a], base); ok {
			worth += v
		}
	}
	nw, err := e.host.NetWorth.Page(e.ctx, networth.View{})
	e.must(err)
	if nw.Net.Amount.Amount != worth || nw.Net.Amount.Currency != base {
		t.Errorf("net worth %v, by hand %d %s", nw.Net, worth, base)
	}
	month := mcDay(today.Year(), today.Month(), 1)
	last := mcDay(today.Year(), today.Month()+1, 0)
	h := e.hand(base, month, last, nil)
	home, err := e.host.Dashboard.Page(e.ctx, dashboard.View{Tiles: map[string]widgetcfg.Config{dashboard.TileMonth: {}, dashboard.TileWorth: {}}})
	e.must(err)
	if m := home.Tiles.Month; m == nil {
		t.Error("Home has no month")
	} else if m.Income.Amount.Amount != h.in || m.Spending.Amount.Amount != h.out {
		t.Errorf("Home: in %v out %v, by hand %d %d", m.Income, m.Spending, h.in, h.out)
	}
	t.Logf("hand in %d out %d worth %d missing %v n %d", h.in, h.out, worth, h.missing, h.n)
	pg, err := e.host.Pages.Page(e.ctx, "flow")
	e.must(err)
	var vals []int64
	for _, w := range pg.Opening.Words {
		if w.Value != nil {
			vals = append(vals, w.Value.Money.Amount)
		}
	}
	if pg.Opening.State != pages.Ready {
		t.Errorf("own page %+v", pg.Opening)
	} else if !slices.Equal(vals, []int64{h.in, h.out, worth}) {
		t.Errorf("own page says %v, by hand %d %d %d", vals, h.in, h.out, worth)
	}
	for name, want := range map[string]int64{"income": h.in, "expense": h.out, "net_worth": worth} {
		c, err := e.host.Studio.Check(e.ctx, name)
		e.must(err)
		if c.Value == nil || c.Value.Money.Amount != want {
			t.Errorf("Studio %s: %+v, by hand %d (missing %v)", name, c.Value, want, h.missing)
		}
	}
	times := []reports.Time{{Kind: reports.Month, From: month}, {Kind: reports.Month, From: month.AddDate(0, -1, 0)}, {Kind: reports.Year, From: mcDay(today.Year(), 1, 1)}}
	filters := []reports.View{{}, {MemberIDs: []string{"ann"}}, {MemberIDs: []string{"none"}}, {AccountIDs: accts[:3]}}
	for _, tm := range times {
		from, to := tm.From, mcDay(tm.From.Year(), tm.From.Month()+1, 0)
		if tm.Kind == reports.Year {
			to = mcDay(tm.From.Year(), 12, 31)
		}
		for fi, view := range filters {
			view.Time = tm
			for _, by := range []reports.By{reports.ByCategory, reports.ByShop, reports.ByMember, reports.ByTag, reports.ByClass} {
				view.By = by
				p, err := e.host.Reports.Page(e.ctx, view)
				e.must(err)
				if p.Empty {
					continue
				}
				if fi == 0 && by == "" {
					h := e.hand(base, from, to, nil)
					if p.In.Amount.Amount != h.in || p.Out.Amount.Amount != h.out {
						t.Errorf("Reports %v: in %v out %v, by hand %d %d", from, p.In, p.Out, h.in, h.out)
					}
				}
				for _, l := range []struct {
					list  reports.List
					total kernel.Total
				}{{p.Went, p.Out}, {p.Came, p.In}} {
					sum, noRate := int64(0), map[string]bool{}
					for _, line := range l.list.Lines {
						if line.Kind == reports.NoRate {
							noRate[line.Amount.Currency] = true
							continue
						}
						sum += line.Amount.Amount
						if line.ID != "" {
							e.line(view, line, 0)
						}
					}
					if sum != l.total.Amount.Amount {
						t.Errorf("Reports %v by %q: lines %d, total %v", from, by, sum, l.total)
					}
					if len(noRate) != len(l.total.Missing) {
						t.Errorf("Reports %v by %q: lines without a rate %v, total misses %v", from, by, noRate, l.total.Missing)
					}
				}
			}
		}
	}
	e.integrity("random")
}

func (e *mcEnv) line(view reports.View, line reports.Line, deep int) {
	e.Helper()
	d, err := e.host.Reports.Line(e.ctx, view, line.ID, 10000)
	if err != nil {
		e.Errorf("open %q: %v", line.ID, err)
		return
	}
	what := fmt.Sprintf("%v by %q member %v line %q", view.Time.From.Format("2006-01"), view.By, view.MemberIDs, line.ID)
	if d.Line.Amount != line.Amount {
		e.Errorf("%s: opened %v, in the list %v", what, d.Line.Amount, line.Amount)
	}
	paid, points, parts := int64(0), int64(0), int64(0)
	missing := map[string]bool{}
	for _, p := range d.Payments {
		if p.NoRate {
			missing[p.Counted.Currency] = true
		} else {
			paid += p.Counted.Amount
		}
	}
	for _, p := range d.Points {
		points += p.Amount.Amount
	}
	for _, p := range d.Parts {
		if p.Kind != reports.NoRate {
			parts += p.Amount.Amount
			if deep < 1 {
				e.line(view, p, deep+1)
			}
		}
	}
	if paid != line.Amount.Amount || points != line.Amount.Amount || d.PartsBy != "" && parts != line.Amount.Amount {
		e.Errorf("%s: %v, payments %d, points %d, parts %d", what, line.Amount, paid, points, parts)
	}
	if len(missing) != len(d.Missing) || d.Count != len(d.Payments) {
		e.Errorf("%s: payments without a rate in %v, the line says %v; %d payments, count %d", what, missing, d.Missing, len(d.Payments), d.Count)
	}
}

type mcLot struct {
	day    time.Time
	sh     int64 // hundred-millionths
	cost   int64
	id     string
	number int
}

func mcInvestor(t *testing.T, seed uint64) {
	rnd := rand.New(rand.NewPCG(seed, 66))
	e := newMC(t, mcDay(2026, 12, 20), false)
	today := mcDay(2026, 12, 20)
	e.rate("EUR", "1.25")
	e.rate("KWD", "3.2")
	e.rate("JPY", "0.008")
	base := "USD"
	e.category("div", "Dividends", categories.Income)
	accts := map[string]string{"us": "USD", "ira": "USD", "eu": "EUR", "jp": "JPY"}
	for id, c := range accts {
		typ := domain.TypeInvestment
		if id == "ira" {
			typ = domain.TypeRetirement
		}
		e.account(id, typ, c, 50000*mcDec[c], "")
	}
	type hold struct {
		acct string
		lots []mcLot
		paid int64
	}
	holds := map[string]*hold{}
	type tally struct{ long, short int64 }
	type sold struct {
		acct string
		day  time.Time
		t    tally
	}
	var sales []sold
	cash := map[string]int64{}
	n := 0
	ids := []string{}
	unit := int64(100_000_000)
	stampOf := func(id string) kernel.Stamp {
		h, err := e.host.Investments.Holding(e.ctx, id)
		e.must(err)
		return h.Stamp
	}
	names := []string{"us", "ira", "eu", "jp"}
	take := func(h domain.Holding, sale domain.RealizedSale) {
		lot := h.Lots[0]
		holds[h.ID] = &hold{acct: h.AccountID, lots: []mcLot{{lot.Date, int64(lot.Shares) * unit, lot.CostBasisMinor, lot.ID, n}}}
		ids = append(ids, h.ID)
		sales = append(sales, sold{h.AccountID, sale.Date, tally{long: sale.GainMinor}})
	}
	type question struct {
		holding domain.Holding
		sale    domain.RealizedSale
	}
	var asked []question
	for _, id := range []string{"us", "us", "ira", "eu", "eu"} {
		n++
		if h, sale := e.old(rnd, n, id); id != "eu" {
			take(h, sale)
		} else {
			asked = append(asked, question{h, sale})
		}
	}
	for range 45 {
		n++
		id := fmt.Sprintf("h%03d", n)
		switch k := rnd.IntN(15); {
		case k < 3 || len(ids) == 0:
			a := names[rnd.IntN(4)]
			sh := 1 + rnd.Int64N(50*unit)
			if rnd.IntN(2) == 0 {
				sh = (1 + rnd.Int64N(40)) * unit
			}
			cost := 1 + rnd.Int64N(9000*mcDec[accts[a]])
			b := today.AddDate(0, 0, -300-rnd.IntN(700))
			e.exact("add", func() (kernel.Receipt, error) {
				return e.host.Investments.Add(e.ctx, investments.Draft{ID: id, AccountID: a, Details: investments.Details{Ticker: "T" + strconv.Itoa(n), Name: "Fund " + strconv.Itoa(n)},
					Shares: investments.Decimal(sh), Paid: mcAmt(cost, accts[a]), Bought: b})
			})
			holds[id] = &hold{acct: a, lots: []mcLot{{b, sh, cost, id, n}}}
			ids = append(ids, id)
		case k < 5:
			h := ids[rnd.IntN(len(ids))]
			if len(holds[h].lots) == 0 {
				continue
			}
			c := accts[holds[h].acct]
			sh, cost, b := 1+rnd.Int64N(20*unit), rnd.Int64N(3000*mcDec[c]), today.AddDate(0, 0, -rnd.IntN(900))
			e.exact("buy", func() (kernel.Receipt, error) {
				return e.host.Investments.Buy(e.ctx, investments.Purchase{ID: "p" + id, HoldingID: h, Day: b, Shares: investments.Decimal(sh), Paid: money.New(cost, c)})
			})
			holds[h].lots = append(holds[h].lots, mcLot{b, sh, cost, "p" + id, n})
		case k < 8:
			hid := ids[rnd.IntN(len(ids))]
			h := holds[hid]
			d := today.AddDate(0, 0, -rnd.IntN(30))
			avail := int64(0)
			for _, l := range h.lots {
				if !l.day.After(d) {
					avail += l.sh
				}
			}
			if avail == 0 {
				continue
			}
			sell := 1 + rnd.Int64N(avail)
			if rnd.IntN(4) == 0 {
				sell = avail
			}
			c := accts[h.acct]
			got := rnd.Int64N(9000 * mcDec[c])
			order := func() (kernel.Receipt, error) {
				return e.host.Investments.Sell(e.ctx, investments.Order{ID: "s" + id, HoldingID: hid, Day: d, Shares: investments.Decimal(sell), Received: money.New(got, c), Stamp: stampOf(hid)})
			}
			if h.paid > 0 {
				_, err := order()
				e.must(err)
			} else {
				e.exact("sell", order)
			}
			// total gain is what matters: long and short add up to received less the cost of the lots used
			var s domain.RealizedSale
			for _, x := range e.sales() {
				if x.ID == "s"+id {
					s = x
				}
			}
			left, basis, longSh := sell, int64(0), int64(0)
			for left > 0 {
				at := -1
				for i, l := range h.lots {
					if l.sh > 0 && !l.day.After(d) && (at < 0 || l.day.Before(h.lots[at].day) || l.day.Equal(h.lots[at].day) && l.id < h.lots[at].id) {
						at = i
					}
				}
				l := &h.lots[at]
				take := min(left, l.sh)
				part, _ := money.MulDiv(l.cost, take, l.sh, money.RoundHalfAwayFromZero)
				basis += part
				l.sh, l.cost, left = l.sh-take, l.cost-part, left-take
				if d.After(l.day.AddDate(1, 0, 0)) {
					longSh += take
				}
			}
			if s.GainMinor != got-basis || s.LongTermGainMinor+s.ShortTermGainMinor != s.GainMinor || s.BasisMinor != basis {
				t.Errorf("sale %s: %+v, by hand cost %d gain %d", s.ID, s, basis, got-basis)
			}
			if longSh == 0 && s.LongTermGainMinor != 0 || longSh == sell && s.ShortTermGainMinor != 0 {
				t.Errorf("sale %s: long %d short %d, of %d shares %d were long", s.ID, s.LongTermGainMinor, s.ShortTermGainMinor, sell, longSh)
			}
			sales = append(sales, sold{h.acct, d, tally{s.LongTermGainMinor, s.ShortTermGainMinor}})
			var keep []mcLot
			for _, l := range h.lots {
				if l.sh > 0 {
					keep = append(keep, l)
				}
			}
			h.lots = keep
			if len(keep) == 0 {
				for i := range ids {
					if ids[i] == hid {
						ids = append(ids[:i], ids[i+1:]...)
						break
					}
				}
			}
		case k < 10:
			hid := ids[rnd.IntN(len(ids))]
			h := holds[hid]
			a := 1 + rnd.Int64N(200*mcDec[accts[h.acct]])
			e.exact("income", func() (kernel.Receipt, error) {
				return e.host.Investments.RecordIncome(e.ctx, investments.Income{ID: "d" + id, HoldingID: hid, Day: today.AddDate(0, 0, -rnd.IntN(300)), Amount: money.New(a, accts[h.acct]), CategoryID: "div", Description: "Dividend"})
			})
			h.paid += a
			cash[h.acct] += a
		case k < 11:
			hid := ids[rnd.IntN(len(ids))]
			h := holds[hid]
			to := map[string]string{"us": "ira", "ira": "us"}[h.acct]
			if to == "" {
				continue
			}
			f, err := e.host.Investments.Form(e.ctx, hid)
			e.must(err)
			f.Edit.AccountID = to
			e.exact("move", func() (kernel.Receipt, error) { return e.host.Investments.Edit(e.ctx, *f.Edit) })
			h.acct = to
		default:
			next := []string{"USD", "EUR", "KWD", "JPY"}[rnd.IntN(4)]
			if next != base {
				e.base(next)
				base = next
			}
		}
	}
	e.asks("at the end", len(asked))
	e.exact("answer", func() (kernel.Receipt, error) {
		return e.host.Investments.SetCurrency(e.ctx, "eu", investments.Answer{Currency: "EUR"})
	})
	for _, q := range asked {
		take(q.holding, q.sale)
	}
	for _, id := range []string{"us", "eu"} { // what an old sale used up comes back in the currency it was in
		sale := fmt.Sprintf("saleh%03d", map[string]int{"us": 1, "eu": 4}[id])
		receipt := e.exact("take back", func() (kernel.Receipt, error) { return e.host.Investments.TakeBack(e.ctx, sale) })
		h, err := e.host.Investments.Holding(e.ctx, "gone"+sale[4:])
		e.must(err)
		if h.Unclear || h.Cost.Currency != accts[id] {
			t.Errorf("%s came back as %+v", sale, h.Row)
		}
		_, err = e.host.Kernel.Undo(e.ctx, receipt)
		e.must(err)
	}
	// A broker's list of what is held changes nothing but the prices, and then nothing at all.
	price := map[string]int64{}
	for a, c := range accts {
		table := "Symbol,Name,Shares,Price,Total Cost\n"
		rows := 0
		for _, hid := range ids {
			h := holds[hid]
			if h.acct != a {
				continue
			}
			cost, sh := int64(0), int64(0)
			for _, l := range h.lots {
				cost, sh = cost+l.cost, sh+l.sh
			}
			price[hid] = 1 + rnd.Int64N(300*unit)
			num, _ := strconv.Atoi(hid[1:])
			table += fmt.Sprintf("T%d,Fund %d,%s,%s,%s\n", num, num, investments.Decimal(sh), investments.Decimal(price[hid]), money.FormatMinor(cost, map[int64]int{100: 2, 1000: 3, 1: 0}[mcDec[c]]))
			rows++
		}
		if rows == 0 {
			continue
		}
		for _, id := range []string{"f1", "f2"} {
			f := investments.Import{ID: id + a, AccountID: a, Day: today, Table: table}
			p, err := e.host.Investments.PreviewImport(e.ctx, f)
			e.must(err)
			if p.Unsure || len(p.New) != 0 || len(p.LeftOut) != 0 || len(p.Missing) != 0 || id == "f2" && p.Count != 0 || id == "f1" && len(p.Changed) != rows {
				t.Errorf("list of %s: %s\n%s", a, fmt.Sprintf("%+v", p), table)
			}
			f.Stamp = p.Stamp
			e.exact("list", func() (kernel.Receipt, error) { return e.host.Investments.Import(e.ctx, f) })
		}
	}
	page, err := e.host.Investments.Page(e.ctx, investments.View{})
	e.must(err)
	gain, worth := int64(0), int64(0)
	for _, a := range page.Accounts {
		want := 50000*mcDec[accts[a.ID]] + cash[a.ID]
		if a.Balance.Amount != want {
			t.Errorf("%s: balance %v, by hand %d", a.ID, a.Balance, want)
		}
		v, _ := mcConv(want, accts[a.ID], base)
		worth += v
		for _, r := range a.Rows {
			h := holds[r.ID]
			cost, sh := int64(0), int64(0)
			for _, l := range h.lots {
				cost, sh = cost+l.cost, sh+l.sh
			}
			value := mcMulShares(sh, price[r.ID], mcDec[accts[a.ID]])
			if int64(r.Shares) != sh || r.Cost.Amount != cost || r.Value.Amount != value || r.Gain.Amount != value-cost {
				t.Errorf("%s: %v shares cost %v value %v gain %v, by hand %d %d %d", r.ID, r.Shares, r.Cost, r.Value, r.Gain, sh, cost, value)
			}
			g, _ := mcConv(value-cost, accts[a.ID], base)
			gain += g
		}
	}
	if page.Opening.Worth.Amount.Amount != worth {
		t.Errorf("worth %v, by hand %d", page.Opening.Worth, worth)
	}
	if d := page.Opening.Gain.Amount.Amount - mcAbs(gain); mcAbs(d) > int64(len(ids)) || mcAbs(d) > 0 {
		t.Logf("gain %v, by hand %d (rounded for each holding)", page.Opening.Gain, gain)
		if mcAbs(d) > int64(len(ids)) {
			t.Errorf("gain is off")
		}
	}
	for _, y := range []int{2025, 2026} {
		var long, short int64
		some := false
		for _, s := range sales {
			if s.day.Year() != y || s.acct == "ira" {
				continue
			}
			some = true
			c := accts[s.acct]
			g, _ := mcConv(s.t.long+s.t.short, c, base)
			l, _ := mcConv(s.t.long, c, base)
			long += l
			short += g - l
		}
		tax, err := e.host.Reports.Tax(e.ctx, y)
		e.must(err)
		if some && (tax.Sales == nil || tax.Sales.LongGain.Amount != long || tax.Sales.ShortGain.Amount != short) {
			t.Errorf("tax %d: %+v, by hand long %d short %d %s", y, tax.Sales, long, short, base)
		}
	}
	yearSum := int64(0)
	for _, s := range page.Sales {
		if s.Year == 2026 {
			yearSum = s.Gain.Amount.Amount
		}
	}
	all := int64(0)
	for _, s := range sales {
		if s.day.Year() == 2026 {
			g, _ := mcConv(s.t.long+s.t.short, accts[s.acct], base)
			all += g
		}
	}
	if yearSum != all {
		t.Errorf("sales of 2026 on Investments %d, by hand %d", yearSum, all)
	}
	// Result adds up, for every window.
	for _, m := range investments.Windows() {
		p, err := e.host.Investments.Page(e.ctx, investments.View{Months: m})
		e.must(err)
		if r := p.Result; r != nil {
			if r.Start.Amount+r.In.Amount-r.Out.Amount+r.Income.Amount+r.Prices.Amount-r.Fees.Amount != r.Now.Amount || r.Now.Amount != worth {
				t.Errorf("result of %d months: %+v", m, r)
			}
		}
	}
	rp, err := e.host.Reports.Page(e.ctx, reports.View{Time: reports.Time{Kind: reports.Year, From: mcDay(2026, 1, 1)}})
	e.must(err)
	h := e.hand(base, mcDay(2026, 1, 1), today, nil)
	if !rp.Empty && rp.In.Amount.Amount != h.in {
		t.Errorf("reports in %v by hand %d", rp.In, h.in)
	}
	e.integrity("investor")
}

func mcMulShares(sh, price, dec int64) int64 {
	v, _ := money.MulDiv(sh, price, 100_000_000, money.RoundHalfAwayFromZero)
	_ = v
	// exact: sh*price*dec / 1e16
	return mcBigDiv(sh, price, dec)
}

func mcBigDiv(a, b, c int64) int64 {
	n := new(big.Int).Mul(big.NewInt(a), big.NewInt(b))
	n.Mul(n, big.NewInt(c))
	d := big.NewInt(1e16)
	n.Add(n, big.NewInt(5e15))
	return n.Quo(n, d).Int64()
}

// The sample household names the currency of everything it has, so it keeps its gains in every main currency.
func TestTheSampleHouseholdInAnotherCurrency(t *testing.T) {
	for _, code := range []string{"EUR", "JPY"} {
		e := newMC(t, mcDay(2026, 12, 15), true)
		page := func() investments.Page {
			p, err := e.host.Investments.Page(e.ctx, investments.View{Months: 12})
			e.must(err)
			return p
		}
		before := page()
		e.base(code)
		after := page()
		if before.Opening.Gain.Amount.IsZero() || after.Opening.Gain.Amount.IsZero() || after.Opening.Unknown != before.Opening.Unknown || len(after.Unclear) != 0 {
			t.Errorf("%s: gain %v with %d unknown, and %v with %d before; it asks about %+v", code,
				after.Opening.Gain, after.Opening.Unknown, before.Opening.Gain, before.Opening.Unknown, after.Unclear)
		}
		for i, a := range after.Accounts {
			for j, row := range a.Rows {
				if *row.Cost != *before.Accounts[i].Rows[j].Cost {
					t.Errorf("%s: %s cost %v, and %v before", code, row.Name, row.Cost, before.Accounts[i].Rows[j].Cost)
				}
			}
		}
	}
}
