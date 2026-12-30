// SPDX-License-Identifier: MIT

package apphost

import (
	"cmp"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/kernel/workflows"
	"github.com/monstercameron/CashFlux/internal/kernelread/dues"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/prefs"
)

// lived is a household whose days to come really come: the app does what it was told to, and somebody pays every bill
// on its day. The balances that Accounts expected have to be there then.
type lived struct {
	*books
	rnd   *rand.Rand
	story []string
	seen  map[string]int
	// rounding is on with bills in whole dollars: what a bill that is still to come rounds up to is in no course.
	rounding bool
}

func (h *lived) tell(format string, args ...any) {
	h.story = append(h.story, h.now.Format(time.DateOnly)+" "+fmt.Sprintf(format, args...))
}

func (h *lived) today() time.Time {
	y, m, d := h.now.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// morning is what the app does by itself when it is opened.
func (h *lived) morning() {
	h.t.Helper()
	_, err := h.h.Recurring.Match(h.ctx)
	h.ok(err)
	h.runDue()
	_, err = h.h.Accounts.RunMonthlyRoundUp(h.ctx, "Change")
	h.ok(err)
	h.ok(h.app.AfterReversal())
}

// pays pays the bills of today and books the income of today, as Bills lists them.
func (h *lived) pays() {
	h.t.Helper()
	for n := 0; ; n++ {
		if n > 20 {
			h.t.Fatalf("what is paid stays open:\n%s", h.whole())
		}
		list := h.asked(h.today())
		at := slices.IndexFunc(list, func(d dues.Due) bool {
			return !d.Amount.IsZero() && (d.ItemID != "" && d.AccountID != "" || d.BillID == "visa" || d.BillID == "loan")
		})
		if at < 0 {
			return
		}
		d := list[at]
		if d.ItemID == "" { // the payment that a debt itself asks for names no account, so it is in no course
			h.transfer("other", d.BillID, d.Amount.Abs().Amount, h.today())
			continue
		}
		account, err := h.h.Accounts.Form(h.ctx, d.AccountID)
		h.ok(err)
		payment := recurring.Payment{ID: d.ItemID, Due: d.Named()}
		if d.Amount.Currency != account.Currency {
			in, err := h.kernelRates().Convert(d.Amount.Abs(), account.Currency)
			h.ok(err)
			payment.Amount = in
		}
		done, err := h.h.Recurring.Pay(h.ctx, payment)
		if err != nil || done.Already {
			h.t.Fatalf("%s cannot be paid (%v, already %v): %+v\n%s", d.Name, err, done.Already, d, strings.Join(h.story, "\n"))
		}
		h.tell("paid %s %v of %s", d.Name, d.Amount, d.Named().Format(time.DateOnly))
	}
}

func (h *lived) kernelRates() (rates currency.Rates) {
	_, err := kernel.Query(h.ctx, h.h.Kernel, func(r kernel.Reader) (struct{}, error) {
		book, err := dues.Read(r, h.h.Kernel.Now())
		rates = book.Rates
		return struct{}{}, err
	})
	h.ok(err)
	return rates
}

var livedCadences = []domain.RecurringCadence{domain.CadenceWeekly, domain.CadenceBiweekly, domain.CadenceMonthly, domain.CadenceMonthly, domain.CadenceSemimonthly,
	domain.CadenceFourWeeks, domain.CadenceQuarterly, domain.CadenceTwiceAYear, domain.CadenceYearly}

func (h *lived) item(name, account, to string, amount int64, code string) {
	category := "c-food"
	if amount > 0 {
		category = "c-pay"
	}
	cadence := livedCadences[h.rnd.IntN(len(livedCadences))]
	first, itself := h.today().AddDate(0, 0, h.rnd.IntN(45)), h.rnd.IntN(3) == 0 && account != "" && h.kind(account) == code
	draft := recurring.Draft{ID: name, Name: name, Amount: money.New(amount, code), Cadence: cadence, NextDue: first, AccountID: account,
		CategoryID: category, PostsItself: itself, PaysAccountID: to, PaysNoDebt: to == "" && amount < 0}
	_, err := h.h.Recurring.Add(h.ctx, draft)
	h.ok(err)
	h.tell("item %s %v %s from %s (%s to %s) itself %v", name, draft.Amount, cadence, first.Format(time.DateOnly), account, to, itself)
}

// kind is the currency of an account: one with cents, one without and one with three decimals beside dollars.
func (h *lived) kind(id string) string {
	return cmp.Or(map[string]string{"eur": "EUR", "yen": "JPY", "dinar": "KWD"}[id], "USD")
}

// payer picks the account that pays a debt, and size an amount in its currency that is worth so many cents or a little more.
func (h *lived) payer() string { return []string{"chk", "chk", "eur", "yen", "dinar"}[h.rnd.IntN(5)] }

func (h *lived) size(account string, cents int64) int64 {
	switch account {
	case "yen":
		return cents * 3 / 2
	case "dinar":
		return cents*3 + 1
	}
	return cents
}

func (h *lived) flow(name, from, to string, amount int64) {
	start := workflows.Start{Kind: workflows.StartBillDue}
	if h.rnd.IntN(3) > 0 {
		start = workflows.Start{Kind: workflows.StartScheduled, Every: []domain.RecurringCadence{workflows.Weekly, workflows.Monthly, domain.CadenceBiweekly}[h.rnd.IntN(3)], FirstDay: h.today().AddDate(0, 0, h.rnd.IntN(40))}
	}
	_, err := h.h.Workflows.Add(h.ctx, workflows.Draft{ID: name, Name: name, On: true, Start: start,
		Actions: []workflows.Action{{Kind: workflows.ActionTransfer, FromAccountID: from, ToAccountID: to, Amount: new(money.New(amount, h.kind(from)))}}})
	h.ok(err)
	h.tell("workflow %s %d %s to %s, %+v", name, amount, from, to, start)
}

func (h *lived) settle() {
	h.rate("EUR", "1.0837")
	h.rate("JPY", "0.0067")
	h.rate("KWD", "3.2511")
	h.now = h.now.AddDate(h.rnd.IntN(3), 0, h.rnd.IntN(330)) // February 2028 has a leap day
	h.account("chk", "chk", domain.TypeChecking, "USD", 9_000_000)
	h.account("sav", "sav", domain.TypeSavings, "USD", 500_000)
	h.account("eur", "eur", domain.TypeChecking, "EUR", 5_000_000)
	h.account("yen", "yen", domain.TypeChecking, "JPY", 9_000_000)
	h.account("dinar", "dinar", domain.TypeChecking, "KWD", 90_000_000)
	h.account("other", "other", domain.TypeChecking, "USD", 9_000_000)
	owed := int64(9_000_000)
	if h.rnd.IntN(3) == 0 {
		owed = 100_00 + h.rnd.Int64N(1_500_00) // it is paid off before the ninety days are over
	}
	h.account("visa", "visa", domain.TypeCreditCard, "USD", -owed)
	h.account("loan", "loan", domain.TypeLoan, "USD", -500_00-h.rnd.Int64N(9_000_00))
	h.tell("visa owes %d, the loan %v", owed, h.balance("loan"))
	h.asksFor("visa", h.rnd.IntN(2) == 0, nil)
	h.asksFor("loan", h.rnd.IntN(4) > 0, new([]float64{0, 5.5, 22}[h.rnd.IntN(3)]))
}

// asksFor saves the payment that a debt asks for itself.
func (h *lived) asksFor(id string, itself bool, apr *float64) {
	form, err := h.h.Accounts.Form(h.ctx, id)
	h.ok(err)
	form.Edit.APR = apr
	if itself {
		form.Edit.MinPayment, form.Edit.DueDay = dollars(10_00+h.rnd.Int64N(300_00)), 1+h.rnd.IntN(31)
		h.tell("%s asks for %v on %d", id, form.Edit.MinPayment, form.Edit.DueDay)
	}
	_, err = h.h.Accounts.Edit(h.ctx, form.Edit)
	h.ok(err)
}

// plans gives the household bills, income, workflows and entries for later days.
func (h *lived) plans() {
	some := func(most int64) int64 { return 1 + h.rnd.Int64N(most) }
	half := func() bool { return h.rnd.IntN(2) == 0 }
	if half() {
		h.item("pay", "chk", "", some(200_000), "USD")
	}
	h.rounding = half()
	if half() {
		h.item("rent", "chk", "", -100*some(1_500), "USD")
	}
	if !h.rounding && half() {
		h.item("abroad", "chk", "", -some(30_000), "EUR")
	}
	for i := range h.rnd.IntN(3) {
		from := h.payer()
		h.item(fmt.Sprint("card", i), from, "visa", -h.size(from, 10_00+some(300_00)), h.kind(from))
	}
	for i := range h.rnd.IntN(3) {
		from := h.payer()
		h.item(fmt.Sprint("loan", i), from, "loan", -h.size(from, 10_00+some(300_00)), h.kind(from))
	}
	if half() {
		h.flow("save", "chk", "sav", some(20_000))
	}
	for i := range h.rnd.IntN(3) {
		from := h.payer()
		h.flow(fmt.Sprint("todebt", i), from, []string{"visa", "visa", "loan"}[h.rnd.IntN(3)], h.size(from, some(400_00)))
	}
}

// before lets days go by before the forecast is read. Bills are paid on most of them, late on others.
func (h *lived) before() {
	for range h.rnd.IntN(50) {
		h.morning()
		if h.rnd.IntN(4) > 0 {
			h.pays()
		}
		if h.rnd.IntN(12) == 0 {
			h.moves(h.today())
		}
		h.now = h.now.AddDate(0, 0, 1)
	}
	h.morning()
	h.pays()
}

// moves transfers something to a debt by hand on a day.
func (h *lived) moves(day time.Time) {
	h.transfer("chk", []string{"visa", "loan"}[h.rnd.IntN(2)], 1+h.rnd.Int64N(400_00), day)
}

func (h *lived) transfer(from, to string, amount int64, day time.Time) {
	h.seen["by hand"]++
	_, err := h.h.Accounts.Transfer(h.ctx, accounts.Transfer{ID: fmt.Sprint("hand", h.seen["by hand"]), FromAccountID: from, ToAccountID: to, Amount: dollars(amount), Day: day})
	h.ok(err)
	h.tell("by hand %d of %s to %s on %s", amount, from, to, day.Format(time.DateOnly))
}

// shifts moves the payment of some bills to another day.
func (h *lived) shifts() {
	for _, d := range h.asked(h.today().AddDate(0, 0, 80)) {
		if d.ItemID == "" || d.State != dues.Open || !d.Day.After(h.today()) || h.rnd.IntN(12) > 0 {
			continue
		}
		to := h.today().AddDate(0, 0, 1+h.rnd.IntN(80))
		if d.PostsItself && to.Before(d.Day) {
			continue // a workflow that starts with a bill takes this one for paid by somebody before its day
		}
		if _, err := h.h.Recurring.Move(h.ctx, d.ItemID, d.Named(), to); err != nil {
			continue // it is too far, or behind the next one
		}
		h.seen["moved bills"]++
		h.tell("%s of %s moved to %s", d.Name, d.Named().Format(time.DateOnly), to.Format(time.DateOnly))
	}
}

func (h *lived) entered() {
	h.shifts()
	if h.rnd.IntN(3) == 0 {
		h.moves(h.today().AddDate(0, 0, 1+h.rnd.IntN(60)))
	}
	if h.rounding {
		h.ok(h.app.Store().SetSettingKV(prefs.StorageKey, fmt.Sprintf(`{"roundUpEnabled":true,"roundUpFromAccountId":"chk","roundUpToAccountId":"sav","roundUpLastPeriod":%q}`, h.today().Format("2006-01"))))
		h.ok(h.app.AfterReversal())
	}
}

// TestTheDaysAheadComeTrue also has the households in which something else came once.
func TestTheDaysAheadComeTrue(t *testing.T) {
	seen := map[string]int{}
	from, count := notebookSeeds()
	seeds := []uint64{7, 54, 144, 418, 432, 441, 461}
	for seed := from; seed < from+count; seed++ {
		if !slices.Contains(seeds, seed) {
			seeds = append(seeds, seed)
		}
	}
	for _, seed := range seeds {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			h := &lived{books: newBooks(t), rnd: rand.New(rand.NewPCG(seed, 0x7E1)), seen: seen}
			h.settle()
			h.plans()
			h.before()
			h.entered()
			h.comesTrue()
		})
	}
	t.Logf("seen: %v", seen)
}

func (h *lived) comesTrue() {
	h.t.Helper()
	expected, now, names := map[string]map[string]int64{}, map[string]int64{}, []string{"chk", "sav", "eur", "yen", "dinar"}
	for _, id := range names {
		got, err := h.h.Accounts.Details(h.ctx, id, 6)
		h.ok(err)
		expected[id], now[id] = map[string]int64{}, h.balance(id).Amount
		for _, day := range got.Ahead {
			expected[id][day.Day.Format(time.DateOnly)] = day.Amount.Amount
		}
		if len(got.Ahead) > 0 {
			h.seen["courses"]++
		}
	}
	h.tell("the course is read")
	last := map[string]int64{}
	for range 90 {
		h.now = h.now.AddDate(0, 0, 1)
		h.morning()
		h.pays()
		day := h.today().Format(time.DateOnly)
		for _, id := range names {
			want, known := expected[id][day]
			if !known {
				want = now[id]
			}
			is := h.balance(id).Amount
			// Each payment in another currency is worked out in cents and back, which can take a yen or a thousandth of a dinar.
			if off := is - want; off != 0 && (id != "yen" && id != "dinar" || max(off, -off) > 3) {
				h.t.Fatalf("%s holds %d on %s, and %d were expected (%+d)\n%s", id, is, day, want, is-want, h.whole())
			}
			if is != last[id] {
				h.seen["moves"]++
			}
			last[id] = is
		}
	}
}

func (h *lived) whole() string {
	var out []string
	rows := h.app.Transactions()
	slices.SortStableFunc(rows, func(a, b domain.Transaction) int { return a.Date.Compare(b.Date) })
	for _, row := range rows {
		if row.AccountID == "visa" || row.AccountID == "loan" {
			out = append(out, fmt.Sprintf("  %s %s %v %s %s", row.AccountID, row.Date.Format(time.DateOnly), row.Amount, row.Desc, row.Source))
		}
	}
	return strings.Join(h.story, "\n") + "\n" + strings.Join(out, "\n")
}
