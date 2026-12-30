// SPDX-License-Identifier: MIT

package documents

import (
	"cmp"
	"fmt"
	"maps"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

// shown lists amounts as "code minor", for lines that have one.
func shown(lines []Line) []string {
	out := make([]string, len(lines))
	for i, l := range lines {
		if out[i] = "none"; l.Amount != nil {
			out[i] = minor(*l.Amount)
		}
	}
	return out
}

func minor(m money.Money) string { return m.Currency + " " + strconv.FormatInt(m.Amount, 10) }

func flowsOf(s Sums) []string {
	out := []string{}
	for _, f := range append([]Flow{s.Flow}, s.Others...) {
		out = append(out, minor(f.In)+", "+minor(f.Out))
	}
	return out
}

func alike(t *testing.T, what string, got []string, want ...string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("%s: got %q, want %q", what, got, want)
	}
}

const travels = "Date,Description,Amount,Currency\n06/13/2026,Bakery,-1250.00,RUB\n06/14/2026,Sushi,\"-3,200\",JPY\n06/15/2026,Falafel,-1.234,KWD\n06/16/2026,Diner,-20.00,USD\n06/17/2026,Refund,500,JPY\n"

// Before the account is chosen nothing says that a file is in dollars.
func TestALineIsShownInItsOwnCurrency(t *testing.T) {
	h := newHome(t)
	r := h.receipt("trip", travels, File{Name: "trip.csv"})
	alike(t, "without an account", shown(r.Lines.New), "RUB -125000", "JPY -3200", "KWD -1234", "USD -2000", "JPY 500")
	alike(t, "what it adds", flowsOf(r.Sums), "USD 0, USD 2000", "JPY 500, JPY 3200", "KWD 0, KWD 1234", "RUB 0, RUB 125000")

	h.ok(h.s.Answer(t.Context(), "trip", QuestionAccount, "checking"))
	r = h.review("trip")
	alike(t, "new", shown(r.Lines.New), "USD -2000")
	alike(t, "asked", shown(r.Lines.Need), "RUB -125000", "JPY -3200", "KWD -1234", "JPY 500")
	alike(t, "what it adds", flowsOf(r.Sums), "USD 0, USD 2000")
	for _, l := range r.Lines.Need {
		if l.Problem != UnreadableCurrency || l.Currency != l.Amount.Currency {
			t.Errorf("%s is asked about for %q %q", l.Text, l.Problem, l.Currency)
		}
	}

	// The card was charged 21.40 for the sushi, and the rest belongs to other accounts.
	charged := money.New(-21_40, "USD")
	h.ok(h.s.EditLine(t.Context(), "trip", LineEdit{ID: r.Lines.Need[1].ID, Day: r.Lines.Need[1].Day, Text: "Sushi", Amount: &charged}))
	r = h.decide("trip", Decision{Kind: Leave}, r.Lines.Need[0].ID, r.Lines.Need[2].ID, r.Lines.Need[3].ID)
	alike(t, "what it adds then", flowsOf(r.Sums), "USD 0, USD 4140")
	h.add("trip")
	h.want("checking 06-14 Sushi -21.40", "checking 06-16 Diner -20.00")
	d := h.details("trip")
	alike(t, "added", shown(d.Lines.New), "USD -2140", "USD -2000")
	alike(t, "left out", shown(d.Lines.Left), "RUB -125000", "KWD -1234", "JPY 500")
}

// A file that is all in one currency is in that one, also when the household has another.
func TestAFileInOneOtherCurrency(t *testing.T) {
	h := newHome(t)
	r := h.receipt("yen", "Date,Description,Amount,Currency,Balance\n06/13/2026,Ramen,-900,JPY,9100\n06/14/2026,Sushi,\"-3,200\",JPY,\"5,900\"\n", File{Name: "yen.csv"})
	alike(t, "lines", shown(r.Lines.New), "JPY -900", "JPY -3200")
	alike(t, "sums", flowsOf(r.Sums), "JPY 0, JPY 4100")
	if c := r.Check; c == nil || c.Start == nil || c.End == nil || c.Off == nil || minor(*c.Start)+minor(*c.End)+minor(*c.Off) != "JPY 10000JPY 5900JPY 0" || c.Line != 0 {
		t.Errorf("got the balances %+v", c)
	}
	if slices.ContainsFunc(r.Questions, func(q Question) bool { return q.Kind == QuestionDecimal }) {
		t.Error("3,200 yen can mean one thing only")
	}
}

// The balance beside a line is one of the account. What a line in another currency does to it is known only once
// somebody said it.
func TestABalanceIsNotComparedWithForeignMoney(t *testing.T) {
	h := newHome(t)
	const file = "Date,Description,Amount,Currency,Balance\n06/13/2026,Bakery,-10.00,USD,990.00\n06/14/2026,Sushi,-3200,JPY,1800\n06/15/2026,Diner,-20.00,USD,970.00\n"
	r := h.receipt("wise", file, File{Name: "wise.csv", AccountID: "checking"})
	if c := r.Check; c == nil || c.Off == nil || minor(*c.End) != "USD 97000" || !c.Off.IsZero() || c.Line != 0 {
		t.Errorf("got %+v", c)
	}
}

// Signs on the amounts say the currency as well as a column does, and a column can hold signs or words.
func TestTheWaysToNameACurrency(t *testing.T) {
	for cells, want := range map[string]string{
		"¥3200,": "JPY 3200", "\"€1.234,50\",": "EUR 123450", "$5.00,": "USD 500", "5.00,€": "EUR 500", "5.00,Euro": "EUR 500", "5.00,US$": "USD 500",
		"0.50,BTC": "none", "5.00,$": "USD 500", "\"3,200\",jpy": "JPY 3200", "12.50,JPY": "none", "€5.00,USD": "EUR 500",
	} {
		h := newHome(t)
		r := h.receipt("one", "Date,Description,Amount,Currency\n06/13/2026,SHOP,"+cells+"\n", File{Name: "one.csv", AccountID: "checking"})
		lines := slices.Concat(r.Lines.New, r.Lines.Need)
		alike(t, cells, shown(lines), want)
		if known := strings.HasPrefix(want, "USD"); known != (r.Counts.New == 1) || !known && lines[0].Problem != UnreadableCurrency {
			t.Errorf("%s: %+v, %+v", cells, r.Counts, lines)
		}
	}
}

// Text of a PDF has its currencies on the amounts, and on the balances.
func TestAPrintedStatementInAnotherCurrency(t *testing.T) {
	h := newHome(t)
	h.drop("page", "checking", pdfOf("Statement 06/01/2026 to 06/30/2026", "Opening balance €1,000.00", "06/15 HOTEL -€900.00", "06/16 COFFEE -€5.50", "06/17 TAXI -$7.00", "Closing balance €87.50"))
	r := h.review("page")
	alike(t, "asked", shown(r.Lines.Need), "EUR -90000", "EUR -550")
	alike(t, "new", shown(r.Lines.New), "USD -700")
	if r.Check != nil || r.NotCompared == nil || fmt.Sprint(r.NotCompared.Args...) != "EURUSD" {
		t.Errorf("euros are compared with dollars: %+v, %+v", r.Check, r.NotCompared)
	}
}

// An earlier version kept yen with the decimals of dollars, and did not say so.
func TestALeftOutLineOfAnEarlierVersion(t *testing.T) {
	h := newHome(t)
	r := h.receipt("trip", travels, File{Name: "trip.csv", AccountID: "checking"})
	for _, l := range r.Lines.Need {
		r = h.decide("trip", Decision{Kind: Leave}, l.ID)
	}
	h.add("trip")
	h.ok(h.Kernel.Do(t.Context(), kernel.Command{Name: "test.earlier", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		in, err := open(tx, "trip")
		if err != nil {
			return err
		}
		in.lines[1].Done.Foreign, in.lines[1].Done.Amount = "", new(int64(-3200_00))
		return in.save(tx)
	}}))
	alike(t, "left out", shown(h.details("trip").Lines.Left), "RUB -125000", "JPY -3200", "KWD -1234", "JPY 500")
}

// foreignLine is a line as the test writes it into a file, with the amount in the smallest units of its currency.
type foreignLine struct {
	code   string
	amount int64
	day    int
}

// numberOf is the place of a line among those of the test, which is in its text.
func numberOf(l Line) int {
	n, err := strconv.Atoi(strings.TrimPrefix(l.Text, "Shop number "))
	if err != nil {
		panic(err)
	}
	return n
}

// digits are the decimals of the currencies in the files, written down here and not asked from the code under test.
var digits = map[string]int{"USD": 2, "EUR": 2, "RUB": 2, "JPY": 0, "KWD": 3}

func (l foreignLine) written() string {
	sign, abs := "", l.amount
	if abs < 0 {
		sign, abs = "-", -abs
	}
	whole := int64(1)
	for range digits[l.code] {
		whole *= 10
	}
	if whole == 1 {
		return sign + strconv.FormatInt(abs, 10)
	}
	return fmt.Sprintf("%s%d.%0*d", sign, abs/whole, digits[l.code], abs%whole)
}

func foreignFile(t *testing.T, format int, lines []foreignLine) File {
	switch format {
	case 0, 1:
		rows, text := [][]string{{"Date", "Description", "Amount", "Currency"}}, "Date,Description,Amount,Currency\n"
		for i, l := range lines {
			row := []string{fmt.Sprintf("2026-06-%02d", l.day), fmt.Sprintf("Shop number %d", i), l.written(), l.code}
			text += strings.Join(row, ",") + "\n"
			row[2] = "=" + row[2]
			rows = append(rows, row)
		}
		if format == 0 {
			return File{Name: "trip.csv", Data: []byte(text)}
		}
		return File{Name: "trip.xlsx", Data: workbookOf(t, rows...)}
	}
	var entries []string
	for i, l := range lines {
		entry := ofxLine(strconv.Itoa(i), fmt.Sprintf("202606%02d", l.day), l.written(), fmt.Sprintf("Shop number %d", i))
		if l.code != "USD" {
			entry = strings.Replace(entry, "</STMTTRN>", "<CURRENCY><CURRATE>1.0<CURSYM>"+l.code+"</CURRENCY></STMTTRN>", 1)
		}
		entries = append(entries, entry)
	}
	file := bankFile(strings.Replace(ofxAccount("999", "0.00", entries...), "<LEDGERBAL><BALAMT>0.00<DTASOF>20260630</LEDGERBAL>", "", 1))
	return File{Name: "trip.ofx", Data: []byte(file)}
}

// What the review shows for a line is what the file says, and what is booked or asked. The sums of each currency are
// those of its lines, and a file that is taken back leaves nothing.
func TestRandomFilesInSeveralCurrencies(t *testing.T) {
	for seed := range uint64(150) {
		t.Run(strconv.FormatUint(seed, 10), func(t *testing.T) {
			random := rand.New(rand.NewPCG(seed, 8))
			codes := slices.Sorted(maps.Keys(digits))
			random.Shuffle(len(codes), func(i, j int) { codes[i], codes[j] = codes[j], codes[i] })
			codes = codes[:2+random.IntN(2)]
			lines := make([]foreignLine, 3+random.IntN(8))
			for i := range lines {
				lines[i] = foreignLine{codes[random.IntN(len(codes))], random.Int64N(5_000_000) + 1, 1 + random.IntN(28)}
				if random.IntN(3) > 0 {
					lines[i].amount *= -1
				}
			}
			lines[0].code, lines[1].code = codes[0], codes[1]
			lines[1].amount = -max(lines[1].amount, -lines[1].amount) // Without any minus it is a question what purchases look like.
			own := codes[random.IntN(len(codes))]                     // the currency of the account

			h := newHome(t)
			wallet := account("wallet", "Wallet", domain.TypeChecking, 0)
			wallet.Currency, wallet.OpeningBalance.Currency = own, own
			kerneltest.Seed(t, h.Fixture, kernel.Accounts, wallet)
			if _, err := h.s.Read(t.Context(), "trip", foreignFile(t, random.IntN(3), lines)); err != nil {
				t.Fatal(err)
			}
			text := func(l foreignLine) string { return minor(money.New(l.amount, l.code)) }
			check := func(r Review, isNew func(foreignLine) bool) {
				t.Helper()
				sums := map[string]*Flow{}
				for _, l := range slices.Concat(r.Lines.New, r.Lines.Need) {
					want := lines[numberOf(l)]
					if l.Amount == nil || minor(*l.Amount) != text(want) || (l.State == StateNew) != isNew(want) {
						t.Errorf("line %d is %v and %s, want %s", l.Number, l.Amount, l.State, text(want))
					}
				}
				for _, l := range lines {
					if !isNew(l) {
						continue
					}
					f := cmp.Or(sums[l.code], &Flow{In: money.Zero(l.code), Out: money.Zero(l.code)})
					sums[l.code] = f
					f.In.Amount += max(l.amount, 0)
					f.Out.Amount += max(-l.amount, 0)
				}
				got := map[string]*Flow{}
				for _, f := range append([]Flow{r.Sums.Flow}, r.Sums.Others...) {
					if got[f.In.Currency] != nil {
						t.Errorf("%s is there twice", f.In.Currency)
					}
					if !f.In.IsZero() || !f.Out.IsZero() {
						got[f.In.Currency] = &f
					}
				}
				for code, f := range sums {
					if got[code] == nil || *got[code] != *f {
						t.Errorf("%s comes to %v, want %v", code, got[code], f)
					}
				}
				if len(got) != len(sums) {
					t.Errorf("sums of %d currencies, want %d", len(got), len(sums))
				}
			}
			check(h.review("trip"), func(foreignLine) bool { return true })
			h.ok(h.s.Answer(t.Context(), "trip", QuestionAccount, "wallet"))
			r := h.review("trip")
			check(r, func(l foreignLine) bool { return l.code == own })
			// 1.234 dinars can be a thousand and more, as long as no other line shows what the point is.
			if q := h.question("trip", QuestionDecimal); q != nil && q.Open {
				h.ok(h.s.Answer(t.Context(), "trip", QuestionDecimal, q.Options[0].ID))
				r = h.review("trip")
				check(r, func(l foreignLine) bool { return l.code == own })
			}

			want, left := []string{}, []string{}
			for i, l := range lines {
				name := fmt.Sprintf("Shop number %d", i)
				switch at := slices.IndexFunc(r.Lines.Need, func(n Line) bool { return numberOf(n) == i }); {
				case at < 0:
					want = append(want, name+" "+text(l))
				case random.IntN(2) == 0:
					h.ok(h.s.Decide(t.Context(), "trip", Decision{Kind: Leave}, r.Lines.Need[at].ID))
					left = append(left, text(l))
				default:
					charged := money.New(l.amount/7-1, own)
					if charged.IsZero() {
						charged.Amount = 1
					}
					h.ok(h.s.EditLine(t.Context(), "trip", LineEdit{ID: r.Lines.Need[at].ID, Day: time.Date(2026, 6, l.day, 0, 0, 0, 0, time.UTC), Text: name, Amount: &charged}))
					want = append(want, name+" "+minor(charged))
				}
			}
			after := h.review("trip").Sums
			h.add("trip")
			booked, sum := []string{}, int64(0)
			for _, x := range kerneltest.All(t, h.Fixture, kernel.Transactions) {
				booked = append(booked, x.Desc+" "+minor(x.Amount))
				sum += x.Amount.Amount
			}
			slices.Sort(booked)
			slices.Sort(want)
			alike(t, "booked", booked, want...)
			if after.After == nil || after.After.Amount != sum || after.In.Amount-after.Out.Amount != sum {
				t.Errorf("the review said %+v, and %d were booked", after, sum)
			}
			alike(t, "left out", shown(h.details("trip").Lines.Left), left...)
			h.ok(h.s.TakeBack(t.Context(), "trip", ChangedAsk))
			h.want()
		})
	}
}
