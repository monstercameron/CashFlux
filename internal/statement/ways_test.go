// SPDX-License-Identifier: MIT

package statement

import (
	"slices"
	"testing"
)

func minor(v int64) *int64 { return &v }

// directed is what a file says about the direction of its lines, and what a person or the account adds.
type directed struct {
	file string
	// card and debt are the account, and first and last the balances that the file states.
	card, debt, turned bool
	first, last        *int64
	words              map[string]Meaning
	want               []int64
	flaws              int
	// open: nothing in the file says the direction. said: the file says all of it.
	open, said bool
	// asks are the words that a person has to explain.
	asks []string
}

func (c directed) check(t *testing.T) {
	t.Helper()
	s, err := OpenText(c.file)
	if err != nil {
		t.Fatal(err)
	}
	r, d := s.Settle(2)
	r.Card, r.Debt, r.Turned, r.Words, r.Opening, r.Closing = c.card, c.debt, c.turned, c.words, c.first, c.last
	r, d = s.Directions(r, d, 2)
	var got []int64
	flaws := 0
	for _, line := range s.Read(r, 2) {
		if line.Flaw == Undirected {
			flaws++
		} else if line.CalledOff == "" {
			got = append(got, line.Amount)
		}
	}
	if !slices.Equal(got, c.want) || flaws != c.flaws {
		t.Errorf("amounts %v and %d without a direction, want %v and %d", got, flaws, c.want, c.flaws)
	}
	if d.Sign.Open() != c.open || d.Said != c.said {
		t.Errorf("open %v and said %v, want %v and %v", d.Sign.Open(), d.Said, c.open, c.said)
	}
	var asks []string
	for _, word := range d.Words {
		if word.Means == "" {
			asks = append(asks, word.Text)
		}
	}
	if !slices.Equal(asks, c.asks) {
		t.Errorf("asks about %v, want %v", asks, c.asks)
	}
}

func checkAll(t *testing.T, cases map[string]directed) {
	t.Helper()
	for name, c := range cases {
		t.Run(name, c.check)
	}
}

func TestTwoColumnsWithAnyHabitOfSigns(t *testing.T) {
	const head = "Date,Description,Debit,Credit\n"
	checkAll(t, map[string]directed{
		"no signs":                                  {file: head + "2026-09-01,A,5.00,\n2026-09-02,B,,7.00\n", want: []int64{-500, 700}},
		"money in has a minus":                      {file: head + "2026-09-01,A,5.00,\n2026-09-02,B,,-7.00\n2026-09-03,C,,-1.00\n", want: []int64{-500, 700, 100}, said: true},
		"money out has a minus":                     {file: head + "2026-09-01,A,-5.00,\n2026-09-02,B,,7.00\n", want: []int64{-500, 700}, said: true},
		"both have a minus":                         {file: head + "2026-09-01,A,-5.00,\n2026-09-02,B,,-7.00\n", want: []int64{-500, 700}, said: true},
		"one minus is a correction":                 {file: head + "2026-09-01,A,-5.00,\n2026-09-02,A,6.00,\n2026-09-03,B,,-7.00\n2026-09-04,B,,8.00\n", want: []int64{500, -600, -700, 800}},
		"turned by a person":                        {file: head + "2026-09-01,A,5.00,\n2026-09-02,B,,7.00\n", turned: true, want: []int64{500, -700}},
		"a minus is not turned":                     {file: head + "2026-09-01,A,5.00,\n2026-09-02,B,,-7.00\n", turned: true, want: []int64{-500, 700}, said: true},
		"zero in the other column":                  {file: head + "2026-09-01,A,5.00,0.00\n2026-09-02,B,0.00,7.00\n", want: []int64{-500, 700}},
		"balances of a card that was paid too much": {file: "Date,Description,Debit,Credit,Balance\n2026-09-01,A,5.00,,105.00\n2026-09-02,B,,7.00,112.00\n2026-09-03,C,1.00,,111.00\n", debt: true, want: []int64{-500, 700, -100}},
		"balances prove corrections":                {file: "Date,Description,Debit,Credit,Balance\n2026-09-01,A,-5.00,,105.00\n2026-09-02,B,-7.00,,112.00\n2026-09-03,C,-1.00,,113.00\n", want: []int64{500, 700, 100}, said: true},
	})
}

func TestWordsSayTheDirection(t *testing.T) {
	const head = "Date,Description,Direction,Amount\n"
	checkAll(t, map[string]directed{
		"Dutch":                      {file: "Datum;Omschrijving;Af Bij;Bedrag\n2026-09-01;A;Af;5,00\n2026-09-02;B;Bij;7,00\n", want: []int64{-500, 700}, said: true},
		"German, below a blank name": {file: "Buchungstag;Verwendungszweck;Umsatz; \n01.09.2026;A;5,00;S\n02.09.2026;B;7,00;H\n", want: []int64{-500, 700}, said: true},
		"with a minus as well":       {file: head + "2026-09-01,A,out,-5.00\n2026-09-02,B,in,7.00\n", want: []int64{-500, 700}, said: true},
		"a minus takes back":         {file: head + "2026-09-01,A,out,5.00\n2026-09-02,A,out,-5.00\n2026-09-03,B,in,7.00\n2026-09-04,C,out,1.00\n", want: []int64{-500, 500, 700, -100}, said: true},
		"against the signs":          {file: head + "2026-09-01,A,out,5.00\n2026-09-02,B,in,-7.00\n2026-09-03,C,out,2.00\n", want: []int64{-500, 700, -200}, said: true},
		"a payment on a card":        {file: "Date,Description,Type,Amount\n2026-09-01,A,Sale,5.00\n2026-09-02,B,Payment,7.00\n", card: true, want: []int64{-500, 700}, said: true},
		"a payment elsewhere":        {file: "Date,Description,Type,Amount\n2026-09-01,A,Deposit,5.00\n2026-09-02,B,Payment,7.00\n", want: []int64{500, -700}, said: true},
		"nobody knows one":           {file: head + "2026-09-01,A,out,5.00\n2026-09-02,B,Quux,7.00\n", want: []int64{-500}, flaws: 1, said: true, asks: []string{"Quux"}},
		"nobody knows any":           {file: head + "2026-09-01,A,Zig,5.00\n2026-09-02,B,Zag,7.00\n2026-09-03,C,zig,1.00\n", flaws: 3, said: true, asks: []string{"Zig", "Zag"}},
		"a person said it":           {file: head + "2026-09-01,A,Zig,5.00\n2026-09-02,B,Zag,7.00\n", words: map[string]Meaning{"zig": MeansOut, "zag": MeansIn}, want: []int64{-500, 700}, said: true},
		"a person said either":       {file: head + "2026-09-01,A,Zig,5.00\n2026-09-02,B,out,7.00\n", words: map[string]Meaning{"zig": MeansEither}, want: []int64{-700}, flaws: 1, said: true},
		"a person knows better":      {file: head + "2026-09-01,A,out,5.00\n2026-09-02,B,in,7.00\n", words: map[string]Meaning{"out": MeansIn, "in": MeansOut}, want: []int64{500, -700}, said: true},
		"many kinds, no direction":   {file: "Date,Description,Type,Amount\n2026-09-01,A,k1,1.00\n2026-09-01,A,k2,1.00\n2026-09-01,A,k3,1.00\n2026-09-01,A,k4,1.00\n2026-09-01,A,k5,1.00\n2026-09-01,A,k6,1.00\n2026-09-01,A,k7,1.00\n2026-09-01,A,k8,1.00\n2026-09-01,A,k9,1.00\n", want: []int64{100, 100, 100, 100, 100, 100, 100, 100, 100}, open: true},
	})
}

func TestMarksOnSomeAmounts(t *testing.T) {
	const head = "Date,Description,Amount\n"
	checkAll(t, map[string]directed{
		"CR on some":       {file: head + "2026-09-01,A,5.00\n2026-09-02,B,7.00 CR\n", card: true, want: []int64{-500, 700}, said: true},
		"plus on some":     {file: head + "2026-09-01,A,5.00\n2026-09-02,B,+7.00\n", want: []int64{-500, 700}, said: true},
		"DR on some":       {file: head + "2026-09-01,A,5.00 DR\n2026-09-02,B,7.00\n", want: []int64{-500, 700}, said: true},
		"DR and CR":        {file: head + "2026-09-01,A,5.00 DR\n2026-09-02,B,7.00 CR\n", turned: true, want: []int64{-500, 700}, said: true},
		"all of three":     {file: head + "2026-09-01,A,5.00 DR\n2026-09-02,B,7.00 CR\n2026-09-03,C,9.00\n", want: []int64{-500, 700}, flaws: 1, said: true},
		"a minus on some":  {file: head + "2026-09-01,A,-5.00\n2026-09-02,B,7.00\n", want: []int64{-500, 700}},
		"no mark anywhere": {file: head + "2026-09-01,A,5.00\n2026-09-02,B,7.00\n", want: []int64{500, 700}, open: true},
		"turned":           {file: head + "2026-09-01,A,-5.00\n2026-09-02,B,7.00\n", turned: true, want: []int64{500, -700}},
	})
}

func TestBalancesProveTheDirection(t *testing.T) {
	const head = "Date,Description,Amount,Balance\n"
	checkAll(t, map[string]directed{
		"purchases above zero":    {file: head + "2026-09-01,A,5.00,95.00\n2026-09-02,B,-7.00,102.00\n2026-09-03,C,2.00,100.00\n", want: []int64{-500, 700, -200}, said: true},
		"newest first":            {file: head + "2026-09-03,C,2.00,100.00\n2026-09-02,B,-7.00,102.00\n2026-09-01,A,5.00,95.00\n", want: []int64{-200, 700, -500}, said: true},
		"no signs at all":         {file: head + "2026-09-01,A,5.00,95.00\n2026-09-02,B,7.00,102.00\n2026-09-03,C,2.00,100.00\n", first: minor(100_00), want: []int64{-500, 700, -200}, said: true},
		"no signs, first unknown": {file: head + "2026-09-01,A,5.00,95.00\n2026-09-02,B,7.00,102.00\n2026-09-03,C,2.00,100.00\n", want: []int64{700, -200}, flaws: 1, said: true},
		"no signs, a debt":        {file: head + "2026-09-01,A,5.00,95.00\n2026-09-02,B,7.00,102.00\n2026-09-03,C,2.00,100.00\n", debt: true, first: minor(-90_00), want: []int64{-500, -700, 200}},
		"once a day":              {file: head + "2026-09-01,A,5.00,\n2026-09-01,B,-7.00,102.00\n2026-09-02,C,2.00,\n2026-09-02,D,1.00,99.00\n2026-09-03,E,9.00,90.00\n", want: []int64{-500, 700, -200, -100, -900}, said: true},
		"stated ends":             {file: "Date,Description,Amount\n2026-09-01,A,5.00\n2026-09-02,B,7.00\n", first: minor(20_00), last: minor(8_00), want: []int64{-500, -700}, said: true},
		"no signs, one goes the other way": {file: head + "2026-09-01,A,5.00,95.00\n2026-09-02,B,7.00,88.00\n2026-09-03,C,100.00,188.00\n2026-09-04,D,3.00,185.00\n2026-09-05,E,1.00,184.00\n", first: minor(100_00),
			want: []int64{-500, -700, 10000, -300, -100}, said: true},
		"no signs, all one way": {file: head + "2026-09-01,A,5.00,95.00\n2026-09-02,B,7.00,88.00\n", want: []int64{-500, -700}, said: true},
		"a debt below zero":     {file: head + "2026-09-01,A,5.00,-5.00\n2026-09-02,B,-7.00,2.00\n2026-09-02,B,3.00,-1.00\n", debt: true, want: []int64{500, -700, 300}},
		"a debt all the time":   {file: head + "2026-09-01,A,5.00,-15.00\n2026-09-02,B,-7.00,-8.00\n2026-09-02,B,3.00,-11.00\n", debt: true, want: []int64{-500, 700, -300}},
		"they explain a word": {file: "Date,Description,Direction,Amount,Balance\n2026-09-01,A,Zig,5.00,95.00\n2026-09-02,B,Zag,7.00,102.00\n2026-09-03,C,Zig,2.00,100.00\n", first: minor(100_00),
			want: []int64{-500, 700, -200}, said: true},
		"they prove nothing": {file: head + "2026-09-01,A,5.00,1.00\n2026-09-02,B,7.00,2.00\n2026-09-03,C,2.00,3.00\n", want: []int64{500, 700, 200}, open: true},
	})
}

func TestFeesAndPaymentsThatDidNotHappen(t *testing.T) {
	const head = "Completed Date,Description,Amount,Fee,State,Balance\n"
	checkAll(t, map[string]directed{
		"a fee beside the amount":  {file: head + "2026-09-01,A,-5.00,0.50,COMPLETED,94.50\n2026-09-02,B,7.00,0.00,COMPLETED,101.50\n", want: []int64{-550, 700}, said: true},
		"a fee in the amount":      {file: head + "2026-09-01,A,-5.00,0.50,COMPLETED,95.00\n2026-09-02,B,7.00,0.10,COMPLETED,102.00\n2026-09-03,C,-1.00,0.10,COMPLETED,101.00\n", want: []int64{-500, 700, -100}, said: true},
		"fees with a minus":        {file: "Date,Description,Amount,Fee\n2026-09-01,A,100.00,-3.20\n2026-09-02,B,-20.00,0.00\n", want: []int64{9680, -2000}},
		"a fee that came back":     {file: "Date,Description,Amount,Fee\n2026-09-01,A,-10.00,0.20\n2026-09-02,B,10.00,-0.20\n", want: []int64{-1020, 1020}},
		"called off":               {file: head + "2026-09-01,A,-5.00,0.00,COMPLETED,95.00\n2026-09-02,B,-9.00,0.00,REVERTED,\n2026-09-02,C,-9.00,0.00,Declined,\n2026-09-03,D,-1.00,0.00,Failed,\n2026-09-04,E,-2.00,0.00,Reversed,93.00\n", want: []int64{-500, -200}, said: true},
		"an amount without a word": {file: "Date,Description,Amount,Status\n2026-09-01,A,-5.00,\n2026-09-02,B,-9.00,Cleared\n2026-09-02,C,-9.00,Geweigerd\n", want: []int64{-500, -900}},
	})
}

func TestSectionsOfAPrintedStatement(t *testing.T) {
	checkAll(t, map[string]directed{
		"deposits and withdrawals": {file: "First Bank\nSeptember 30, 2026\nDeposits and other credits\n09/05 PAYROLL 2,500.00\nTotal deposits 2,500.00\nWithdrawals and other debits\n09/02 RENT 1,300.00\n09/09 COFFEE 20.55\n",
			want: []int64{2500_00, -1300_00, -20_55}, said: true},
		"a card": {file: "Card\nSeptember 30, 2026\nPayments and other credits\n09/05 THANK YOU 250.00\nPurchases\n09/02 SHOP 13.00\nFees charged\n09/09 LATE 35.00\n", card: true, debt: true,
			want: []int64{250_00, -13_00, -35_00}, said: true},
		"payments of an account": {file: "Bank\nSeptember 30, 2026\nDeposits\n09/05 PAY 250.00\nElectronic payments\n09/02 POWER 13.00\n", want: []int64{250_00, -13_00}, said: true},
		"a German one":           {file: "Bank\n30 September 2026\nGutschriften\n05.09.2026 GEHALT 250,00\nLastschriften\n02.09.2026 MIETE 13,00\n", want: []int64{250_00, -13_00}, said: true},
		"both under one": {file: "Bank\nSeptember 30, 2026\nDeposits and withdrawals\n09/05 PAY 250.00\n09/02 POWER 13.00\n",
			want: []int64{250_00, 13_00}, open: true},
		"no direction after a total": {file: "Bank\nSeptember 30, 2026\nDeposits\n09/05 PAY 250.00\nTotal 250.00\n09/02 POWER 13.00\n", want: []int64{250_00}, flaws: 1, said: true},
	})
}

// "Page 1 of 1", the period and a day alone are no payments.
func TestLinesOfAPrintedStatementThatAreNoPayments(t *testing.T) {
	s, err := OpenText("Bank\nStatement period 09/01/2026 - 09/30/2026\n09/01/2026 - 09/30/2026\nSep 1, 2026 through Sep 30, 2026\nBeginning balance on September 1, 2026 $1,000.00\n" +
		"09/02/2026 RENT -300.00 700.00\n09/09/2026 COFFEE 12 -20.55 679.45\nPage 1 of 1\nEnding balance on September 30, 2026 $679.45\n")
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Lines) != 2 || s.Start != "$1,000.00" || s.End != "$679.45" {
		t.Errorf("%d lines from %q to %q: %+v", len(s.Lines), s.Start, s.End, s.Lines)
	}
	// Two statements in one file have several first balances. None of them counts then.
	s, err = OpenText("Opening balance 5.00\n09/02/2026 RENT -300.00 700.00\nOpening balance 6.00\n09/09/2026 COFFEE 12 -20.55 679.45\n")
	if err != nil || s.Start != "" {
		t.Errorf("starts with %q, %v", s.Start, err)
	}
}

func TestColumnsWithoutAKnownName(t *testing.T) {
	s, err := OpenText("Datum von;Datum bis;Buchungsdatum;Komunikat;Nr;Belastung CHF;Gutschrift CHF\n01.09.2026;30.09.2026;05.09.2026;Lohn;AB;;10.00\n")
	if err != nil {
		t.Fatal(err)
	}
	r, _ := s.Settle(2)
	if l := s.Read(r, 2)[0]; l.Day.Day() != 5 || l.Text != "Lohn" || l.Amount != 1000 {
		t.Errorf("%+v", l)
	}
}
