// SPDX-License-Identifier: MIT

package figures

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/engineenv"
	"github.com/monstercameron/CashFlux/internal/formula"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/wfpreset"
)

func household() map[string]Value {
	return map[string]Value{
		"income": Money(400_000, 2), "expense": Money(123_456, 2), "assets": Money(1_000_010, 2, "EUR"),
		"liabilities": Money(30, 2, "JPY", "EUR"), "nothing": Money(0, 2), "goals": Count(3),
		"payee": Text("Café Ünal"), "due": InMonth(day(2027, 3)), "start": InMonth(day(2026, 12)), "late": Bool(true),
	}
}

func day(year int, month time.Month) time.Time {
	return time.Date(year, month, 9, 5, 0, 0, 0, time.UTC)
}

func calc(t *testing.T, book Book, source string) (Value, *Problem) {
	t.Helper()
	f, err := Read(source)
	if err == nil {
		var v Value
		if v, err = f.Work(book); err == nil {
			return v, nil
		}
	}
	p := ProblemOf(err)
	if p == nil {
		t.Fatalf("%s: %v is not a problem", source, err)
	}
	return Value{}, p
}

func TestWork(t *testing.T) {
	units := map[Unit]string{Typed: "typed", Amount: "amount", Number: "number", YesNo: "yesNo", Words: "words", Month: "month"}
	for source, want := range map[string]string{
		"income - expense":                     "amount 69136/25",
		"income - 500":                         "amount 3500",
		"0.1 + 0.2 == 0.3":                     "yesNo 1",
		"expense / 3 * 3 == expense":           "yesNo 1",
		"savings":                              "number 69136/1000",
		"clamp(safediv(5, nothing, 7), 10, 0)": "number 7",
		"clamp(-5, 0, 10) + clamp(50, 0, 10)":  "typed 10",
		"safediv(income, goals, 0)":            "amount 4000/3",
		"2 * income":                           "amount 8000",
		"income * goals":                       "amount 12000",
		"income / expense":                     "number 3.24",
		"400 / income":                         "number 1/10",
		"goals / 2":                            "number 3/2",
		"7 % 4 + 1":                            "typed 4",
		"-7 % 4":                               "typed -3",
		"income % 300":                         "amount 100",
		"-expense < 0":                         "yesNo 1",
		"+goals":                               "number 3",
		"late + late + goals":                  "number 5",
		"sum()":                                "typed 0",
		"sum(income, expense, 1)":              "amount 523556/100",
		"avg(1, 2)":                            "typed 3/2",
		"min(income, expense)":                 "amount 123456/100",
		"max(goals, 2, 9)":                     "number 9",
		"count(income, payee)":                 "number 2",
		"abs(expense - income)":                "amount 276544/100",
		"round(expense) + floor(expense) + ceil(expense)": "amount 3704",
		"round(-2.5) + floor(-2.5) + ceil(-2.5)":          "typed -8",
		"if(income > 0, income, 1/0)":                     "amount 4000",
		"if(goals, late, goals)":                          "number 1",
		"if(payee, due, start)":                           "month 24326",
		"if(0, due, start) < due":                         "yesNo 1",
		"and(late, income, payee) != or(0, nothing)":      "yesNo 1",
		"and(late, 0, 1/0)":                               "yesNo 0",
		"or(late, 1/0)":                                   "yesNo 1",
		"not(late)":                                       "yesNo 0",
		`contains(payee, "ÜNAL")`:                         "yesNo 1",
		`lower(payee) == "café ünal"`:                     "yesNo 1",
		`if(late, payee, "")`:                             "words Café Ünal",
		"income >= 4000":                                  "yesNo 1",
		"income <= 4000.001":                              "yesNo 1",
		"1.5e3 + .5 + 5.":                                 "typed 3011/2",
	} {
		book := NewSet(household(), Definition{"savings", "clamp(safediv(income - expense, income, 0) * 100, -100, 100)"})
		if source == "income / expense" {
			book = NewSet(map[string]Value{"income": Money(324, 2), "expense": Money(100, 2)})
			want = "number 81/25"
		}
		if source == "savings" {
			want = "number 8642/125"
		}
		v, p := calc(t, book, source)
		if p != nil {
			t.Errorf("%s: %v", source, p)
			continue
		}
		if got := units[v.Unit] + " " + v.String(); got != normal(want) {
			t.Errorf("%s = %s, want %s", source, got, normal(want))
		}
	}
}

// normal shortens the fraction in an expected value.
func normal(want string) string {
	unit, value, _ := strings.Cut(want, " ")
	num, den, ok := strings.Cut(value, "/")
	n, errA := strconv.ParseInt(num, 10, 64)
	d, errB := strconv.ParseInt(den, 10, 64)
	if !ok || errA != nil || errB != nil {
		return want
	}
	v, _ := Ratio(n, d)
	return unit + " " + v.String()
}

func TestWork_Problems(t *testing.T) {
	book := NewSet(household(),
		Definition{"half", "income / nothing"}, Definition{"broken", "1 +"}, Definition{"old", "gone * 2"},
		Definition{"a", "b + 1"}, Definition{"b", "if(late, 1, a)"}, Definition{"self", "self"})
	book.Without("health", Number)
	for source, want := range map[string]Problem{
		"":                                    {Unreadable, "", 0, 0},
		"income +":                            {Unreadable, "", 0, 0},
		"income $ 2":                          {Unreadable, "", 7, 8},
		`payee == "é" $`:                      {Unreadable, "", 13, 14},
		"1 + incom":                           {Unknown, "incom", 4, 9},
		"income + goals":                      {Mixed, "", 0, 14},
		`if(payee == "é", income + goals, 1)`: {Mixed, "", 17, 31},
		"2 * (goals - expense)":               {Mixed, "", 4, 21},
		"income > goals":                      {Mixed, "", 0, 14},
		"income * expense":                    {Mixed, "", 0, 16},
		"goals / income":                      {Mixed, "", 0, 14},
		"if(late, income, goals)":             {Mixed, "", 0, 23},
		"max(income, goals)":                  {Mixed, "", 0, 18},
		"safediv(income, 2, goals)":           {Mixed, "", 0, 25},
		"safediv(goals, income, 0)":           {Mixed, "", 0, 25},
		"payee + 1":                           {Unreadable, "", 0, 9},
		`payee < "b"`:                         {Unreadable, "", 0, 11},
		"-due":                                {Unreadable, "", 0, 4},
		"due + 1":                             {Unreadable, "", 0, 7},
		"max(due, start)":                     {Unreadable, "", 0, 15},
		"contains(income, payee)":             {Unreadable, "", 0, 23},
		"lower(1)":                            {Unreadable, "", 0, 8},
		"wow(1)":                              {Unreadable, "", 0, 6},
		"abs()":                               {Unreadable, "", 0, 5},
		"abs(1, 2)":                           {Unreadable, "", 0, 9},
		"avg()":                               {Unreadable, "", 0, 5},
		"1 + income / nothing":                {Mixed, "", 0, 0},
		"(goals + gone) * 1":                  {Unknown, "gone", 9, 13},
		"goals % 0":                           {Zero, "", 0, 9},
		"1 + goals / (2 - 2)":                 {Zero, "", 4, 19},
		"-(1 / 0)":                            {Zero, "", 1, 8},
		"max(1, 1 / 0)":                       {Zero, "", 7, 12},
		"if(1 / 0, 1, 2)":                     {Zero, "", 3, 8},
		"and(1 / 0, 1)":                       {Zero, "", 4, 9},
		"1 + half":                            {Zero, "", 4, 8},
		"broken":                              {Unreadable, "", 0, 6},
		"old * 1":                             {Unknown, "gone", 0, 3},
		"a":                                   {Circle, "a", 0, 1},
		"1 + self":                            {Circle, "self", 4, 8},
		"health + 1":                          {NoValue, "health", 0, 6},
		"1e401":                               {Unreadable, "", 0, 1},
		"1e-401":                              {TooLarge, "", 0, 6},
		"1e200 * 1e200 * 1e200 * 1e200 * 1e200 * 1e200 * 1e200": {TooLarge, "", 0, 53},
	} {
		if source == "1 + income / nothing" {
			// A quotient of amounts is a number, and 1 is one too.
			want = Problem{Zero, "", 4, 20}
		}
		v, p := calc(t, book, source)
		if p == nil {
			t.Errorf("%s = %v, want %v", source, v, &want)
			continue
		}
		if *p != want {
			t.Errorf("%s: %+v, want %+v", source, *p, want)
		}
		if p.Error() == "" {
			t.Error("a problem without words")
		}
	}
}

// TestUnit_WithoutValues checks that a formula is judged by what its figures count, also in a part
// that no value of today reaches, and whether they have a value today or not.
func TestUnit_WithoutValues(t *testing.T) {
	book := NewSet(household())
	book.Without("spare", Amount)
	f, err := Read("if(late, spare, goals)")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Unit(book); ProblemOf(err) == nil || ProblemOf(err).Reason != Mixed {
		t.Errorf("got %v", err)
	}
	if f, _ = Read("spare * 2"); f.Names()[0] != "spare" {
		t.Error("the figure is not named")
	}
	if unit, err := f.Unit(book); unit != Amount || err != nil {
		t.Errorf("got %v, %v", unit, err)
	}
	if !Fit(Typed, Amount) || !Fit(YesNo, Number) || Fit(Number, Amount) || Fit(Words, Typed) || !Fit(Month, Month) {
		t.Error("what fits is wrong")
	}
}

// TestWork_Missing checks that currencies without a rate are named, and only those of figures that
// were needed.
func TestWork_Missing(t *testing.T) {
	book := NewSet(household(), Definition{"worth", "assets - liabilities"})
	for source, want := range map[string][]string{
		"worth": {"EUR", "JPY"}, "assets": {"EUR"}, "income": nil, "if(goals > 2, income, worth)": nil,
	} {
		v, p := calc(t, book, source)
		if p != nil || !slices.Equal(v.Missing, want) {
			t.Errorf("%s: %v, %v, want %v", source, v.Missing, p, want)
		}
	}
}

func TestSet(t *testing.T) {
	// The order of the definitions does not matter, and a value wins over a definition.
	s := NewSet(household(), Definition{"twice", "once * 2"}, Definition{"once", "5"}, Definition{"income", "1"}, Definition{"bad", "("})
	if v, err := s.Value("twice"); err != nil || v.String() != "10" || v.Unit != Typed {
		t.Errorf("twice = %v, %v", v, err)
	}
	if v, err := s.Value("twice"); err != nil || v.String() != "10" {
		t.Errorf("asked again it is %v, %v", v, err)
	}
	if v, err := s.Value("income"); err != nil || v.String() != "4000" {
		t.Errorf("income = %v, %v", v, err)
	}
	if f, ok := s.Definition("twice"); !ok || !slices.Equal(f.Names(), []string{"once"}) {
		t.Error("twice has no formula")
	}
	for _, name := range []string{"income", "nobody", "bad"} {
		if _, ok := s.Definition(name); ok {
			t.Errorf("%s has a formula", name)
		}
	}
	f, err := Read(`max(b, a, -b, "x", b + 1)`)
	if err != nil || !slices.Equal(f.Names(), []string{"b", "a"}) {
		t.Errorf("names are %v, %v", f.Names(), err)
	}
}

func TestValue(t *testing.T) {
	third, err := Ratio(-1, 3)
	if err != nil {
		t.Fatal(err)
	}
	if n, err := third.Hundredths(); n != -33 || err != nil {
		t.Errorf("a third is %d hundredths, %v", n, err)
	}
	for _, c := range []struct {
		num, den int64
		want     int64
	}{{1, 200, 1}, {-1, 200, -1}, {1, 201, 0}, {1005, 1000, 101}, {-1005, 1000, -101}, {1004, 1000, 100}} {
		v, _ := Ratio(c.num, c.den)
		if n, err := v.Minor(2); n != c.want || err != nil {
			t.Errorf("%d/%d is %d, %v, want %d", c.num, c.den, n, err, c.want)
		}
	}
	huge, _ := Ratio(1<<62, 1)
	if _, err := huge.Minor(2); !errors.Is(err, money.ErrOverflow) {
		t.Errorf("got %v", err)
	}
	if n, err := Money(-12345, 3).Minor(3); n != -12345 || err != nil {
		t.Errorf("an amount came back as %d, %v", n, err)
	}
	if _, err := Ratio(1, 0); !errors.Is(err, money.ErrDivisionByZero) {
		t.Errorf("got %v", err)
	}
	if d := InMonth(day(2026, 12)).FirstDay(time.UTC); !d.Equal(time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("the month starts on %s", d)
	}
	if (Value{}).Yes() || (Value{}).String() != "0" || !Text("a").Yes() || Text("").Yes() || Text("a").Sign() != 0 || !Bool(true).Yes() {
		t.Error("yes and no are wrong")
	}
	if ProblemOf(money.ErrOverflow) != nil {
		t.Error("an overflow is no problem of a formula")
	}
}

func TestValue_Against(t *testing.T) {
	spent, limit := Money(9_999, 2, "EUR"), Money(10_000, 2, "JPY")
	for _, c := range []struct {
		v, target Value
		want      int
		ok        bool
	}{
		{spent, limit, 99, true}, {limit, spent, 100, true}, {Money(-5, 2), limit, 0, true}, {spent, Money(0, 2), 0, false},
		{spent, Money(-1, 2), 0, false}, {Money(1<<62, 2), Money(1, 2), mostPercent, true},
	} {
		if got, ok := c.v.UsedPercent(c.target); got != c.want || ok != c.ok {
			t.Errorf("%v of %v is %d%%, %v, want %d%%", c.v, c.target, got, ok, c.want)
		}
	}
	left, err := limit.Minus(spent)
	if err != nil || left.String() != "1/100" || left.Unit != Amount || !slices.Equal(left.Missing, []string{"EUR", "JPY"}) {
		t.Errorf("left is %v %v, %v", left, left.Missing, err)
	}
	if _, err := limit.Minus(Count(1)); ProblemOf(err) == nil {
		t.Error("a count was taken from an amount")
	}
}

// strangeBook reports an error that is no problem of a formula.
type strangeBook struct{}

func (strangeBook) Unit(string) (Unit, error)   { return Amount, nil }
func (strangeBook) Value(string) (Value, error) { return Value{}, money.ErrOverflow }

func TestWork_OtherErrors(t *testing.T) {
	f, err := Read("a + 1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Work(strangeBook{}); !errors.Is(err, money.ErrOverflow) {
		t.Errorf("got %v", err)
	}
	if _, err := (Formula{}).Unit(strangeBook{}); ProblemOf(err) == nil {
		t.Errorf("no formula at all: %v", err)
	}
	if _, err := (&work{}).value(nil); err == nil {
		t.Error("nothing has a value")
	}
	if _, err := literal(formula.NumberLit{Text: "x"}); err == nil {
		t.Error("x is a number")
	}
}

// TestFunctions checks that every function the language offers is known here, with the number of
// arguments its description shows.
func TestFunctions(t *testing.T) {
	for _, f := range formula.Functions() {
		if _, ok := functions[f.Name]; !ok {
			t.Errorf("%s is missing", f.Name)
		}
	}
	if len(functions) != len(formula.Functions()) {
		t.Errorf("%d functions, the language has %d", len(functions), len(formula.Functions()))
	}
}

// TestBuiltIn checks that every figure CashFlux defines with a formula passes the units.
func TestBuiltIn(t *testing.T) {
	values := map[string]Value{}
	var definitions []Definition
	for _, m := range engineenv.DefaultMolecules() {
		definitions = append(definitions, Definition{m.Name, m.Formula})
		f, err := Read(m.Formula)
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range f.Names() {
			values[name] = Money(1, 2)
			if name == "days_left" || strings.HasPrefix(name, "health_") || strings.HasPrefix(name, "credit_") && name != "credit_limit_total" {
				values[name] = Count(1)
			}
		}
	}
	s := NewSet(values, definitions...)
	percent := []string{"savings_rate", "credit_utilization", "debt_to_asset_pct", "health_score", "credit_proxy"}
	for _, d := range definitions {
		want := Amount
		if slices.Contains(percent, d.Name) {
			want = Number
		}
		if v, err := s.Value(d.Name); err != nil || v.Unit != want {
			t.Errorf("%s: unit %d, %v", d.Name, v.Unit, err)
		}
	}
	for _, p := range wfpreset.All() {
		if _, err := Read(p.Condition); p.Condition != "" && err != nil {
			t.Errorf("%s: %v", p.Condition, err)
		}
	}
}

// TestModel compares the calculation with the one that is proved in
// formal/lean/CashFlux/StudioFigures.lean.
func TestModel(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "formal", "lean", "vectors", "studio-figures.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	third, _ := Ratio(1, 3)
	book := NewSet(map[string]Value{
		"f0": Money(123456, 2), "f1": Money(-8765, 2), "f2": Money(0, 2), "f3": Count(7), "f4": third, "f5": Bool(true), "f6": Money(1, 2),
	})
	units := map[string]Unit{"typed": Typed, "amount": Amount, "number": Number, "yesNo": YesNo}
	lines := strings.Split(strings.TrimSpace(strings.ReplaceAll(string(raw), "\r\n", "\n")), "\n")
	if len(lines) < 3000 {
		t.Fatalf("only %d formulas", len(lines))
	}
	for _, line := range lines {
		fields := strings.Split(line, "\t")
		source, unit := fields[0], fields[1]
		want, err := strconv.ParseInt(fields[2], 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		v, p := calc(t, book, source)
		if p != nil {
			if string(p.Reason) != unit {
				t.Errorf("%s: %v, want %s", source, p, unit)
			}
			continue
		}
		got, err := v.Minor(2)
		if err != nil || got != want || v.Unit != units[unit] {
			t.Errorf("%s = %d (%d), %v, want %d %s", source, got, v.Unit, err, want, unit)
		}
	}
}

// TestValue_Together checks what tiles do with values outside a formula: the units have to fit there
// too, and nothing is rounded.
func TestValue_Together(t *testing.T) {
	usd := Money(1001, 2, "CHF")
	sum, err := usd.Plus(Money(-3002, 2, "EUR"))
	if err != nil || sum.String() != "-2001/100" || sum.Unit != Amount || !slices.Equal(sum.Missing, []string{"CHF", "EUR"}) {
		t.Errorf("the sum is %v %v, %v", sum, sum.Missing, err)
	}
	if size := sum.Size(); size.String() != "2001/100" || size.Unit != Amount || len(size.Missing) != 2 {
		t.Errorf("its size is %+v", size)
	}
	if _, err := usd.Plus(Count(1)); ProblemOf(err) == nil || ProblemOf(err).Reason != Mixed {
		t.Errorf("an amount and a count make %v", err)
	}
	if part, err := usd.Over(3); err != nil || part.String() != "1001/300" || part.Unit != Amount {
		t.Errorf("a third is %v, %v", part, err)
	}
	if _, err := usd.Over(0); ProblemOf(err) == nil || ProblemOf(err).Reason != Zero {
		t.Errorf("a part of none is %v", err)
	}
	if usd.Compare(sum) != 1 || sum.Compare(usd) != -1 || usd.Compare(usd) != 0 {
		t.Error("the order is wrong")
	}
	typed := Value{Unit: Typed}
	if typed.As(Amount).Unit != Amount || typed.As(Number).Unit != Number || typed.As(Words).Unit != Typed || Count(1).As(Amount).Unit != Number {
		t.Error("only a typed number takes another unit, and only one that numbers can have")
	}
	for source, want := range map[string]bool{" income ": true, "(income)": true, "income + 1": false, "5": false, "income +": false} {
		if IsName(source) != want {
			t.Errorf("%q is a name: %v", source, !want)
		}
	}
	if f, err := Read("income  / 2"); err != nil || f.String() != "income  / 2" {
		t.Errorf("a formula reads %q, %v", f, err)
	}
}
