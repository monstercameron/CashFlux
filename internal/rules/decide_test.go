// SPDX-License-Identifier: MIT

package rules

import (
	"math/rand/v2"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/money"
)

func on(year int, month time.Month, day int) time.Time {
	return time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
}

func cond(field ConditionField, op ConditionOp, value string) RuleCondition {
	return RuleCondition{Field: field, Op: op, Value: value}
}

// randomRule draws from few words, amounts and days, so that rules and transactions meet often.
func randomRule(rng *rand.Rand, id string) Rule {
	pick := func(from ...string) string { return from[rng.IntN(len(from))] }
	text := func() string { return pick("uber", "ub", "uber eats", "eats", "47", "eats 47", "") }
	r := Rule{ID: id, Order: rng.IntN(3)}
	for range rng.IntN(4) {
		var c RuleCondition
		switch rng.IntN(7) {
		case 0:
			c = cond(ConditionFieldText, ConditionOpWord, text())
		case 1:
			c = cond(ConditionFieldPayee, ConditionOp(pick("contains", "equals", "is")), text())
		case 2:
			c = cond(ConditionFieldDescription, ConditionOp(pick("contains", "equals")), text())
		case 3:
			c = cond(ConditionField(pick("amount", "legacySignedAmount")), ConditionOp(pick("==", "!=", "<", ">", "<=", ">=", "?")), pick("0", "1", "2", "3", "-1", "-2", "2.50", ""))
			c.Currency = pick("", "", "USD", "eur")
		case 4:
			c = cond(ConditionFieldFlow, ConditionOp(pick("equals", "equals", ">")), pick("inflow", "Outflow", "sideways"))
		case 5:
			c = cond(ConditionFieldAccount, ConditionOp(pick("is", "is-not")), pick("a", "b", ""))
		case 6:
			c = cond(ConditionFieldDate, ConditionOp(pick("on", "before", "after")), pick("2026-02-01", "2026-02-02", "2026-02-30"))
			if rng.IntN(3) == 0 {
				c = cond(ConditionFieldDate, ConditionOpInMonth, pick("2026-01", "2026-02", "2026-13", "May"))
			}
		}
		r.Conditions = append(r.Conditions, c)
	}
	if len(r.Conditions) == 0 {
		r.Match = text()
	}
	for e := range effects {
		if rng.IntN(3) > 0 {
			continue
		}
		switch e {
		case SetsCategory:
			r.SetCategoryID = pick("food", "travel")
		case AddsTags:
			r.SetTags = []string{pick("x", "y")}
		case Renames:
			r.RenameDesc = pick("uber", "eats", "taxi", "uber eats")
		case SetsMember:
			r.SetMemberID = "m"
		case SetsBill:
			r.SetBillAccountID = "card"
		case MarksReviewed:
			r.SetReviewed = true
		case LeavesOut:
			r.SetExcludeFromReports = true
		}
	}
	return r
}

func randomFacts(rng *rand.Rand) Facts {
	pick := func(from ...string) string { return from[rng.IntN(len(from))] }
	return Facts{
		Payee: pick("", "Uber", "Huber", "UBER EATS", "sub eats 47", "SQ *UBER #47"), Shown: pick("", "", "Eats"),
		Desc: pick("", "uber", "eats", "taxi", "reuber eats"), AccountID: pick("a", "b"),
		Amount: money.New(rng.Int64N(7)-3, pick("USD", "EUR")), Day: on(2026, time.January, 30+rng.IntN(5)),
	}
}

func factsOf(rng *rand.Rand) func() Facts { return func() Facts { return randomFacts(rng) } }

// Reading a rule into fields and writing it back must never change what it fits.
func TestLimitsSayWhatTheRuleFits(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	fitted, readable := 0, 0
	for i := range 20000 {
		r := randomRule(rng, "r")
		limits := r.Limits("USD")
		again := r.WithLimits(limits)
		if limits.Readable() {
			readable++
		}
		for range 20 {
			f := randomFacts(rng)
			want := r.Fits(f, "USD")
			if want {
				fitted++
			}
			if got := again.Fits(f, "USD"); got != want {
				t.Fatalf("rule %d fits %v, rewritten %v\nrule %+v\nread %+v\nfacts %+v", i, want, got, r, limits, f)
			}
			if want && !limits.Readable() {
				t.Fatalf("a rule said to be unreadable fits\nrule %+v\nfacts %+v", r, f)
			}
		}
	}
	if fitted < 1000 || readable < 1000 {
		t.Fatalf("the test met too few cases: %d fitted, %d readable", fitted, readable)
	}
}

// What Hides promises is checked by looking for a transaction that proves it wrong.
func TestAHiddenRuleNeverDecides(t *testing.T) {
	rng := rand.New(rand.NewPCG(3, 4))
	hidden := 0
	for range 120000 {
		a, b := randomRule(rng, "a"), randomRule(rng, "b")
		a.Order, b.Order = 1, 2
		list := NewList([]Rule{a, b}, "USD")
		if !Hides(list.Rules()[0], list.Rules()[1]) {
			continue
		}
		hidden++
		for range 60 {
			f := randomFacts(rng)
			if list.Decide(f).Decides("b") {
				t.Fatalf("a hidden rule decides\nabove %+v\nbelow %+v\nfacts %+v", a, b, f)
			}
		}
	}
	if hidden < 200 {
		t.Fatalf("only %d hidden rules met", hidden)
	}
}

// The description a decision leaves behind must lead to the same decision again.
func TestDecidingAgainChangesNothing(t *testing.T) {
	rng := rand.New(rand.NewPCG(5, 6))
	facts, renamed := factsOf(rng), 0
	for range 40000 {
		list := NewList([]Rule{randomRule(rng, "a"), randomRule(rng, "b"), randomRule(rng, "c")}, "USD")
		f := facts()
		first := list.Decide(f)
		if r := first.By(Renames); r != nil && r.RenameDesc != f.Desc {
			f.Desc = r.RenameDesc
			renamed++
		}
		second := list.Decide(f)
		for e := range effects {
			if first.By(e) != second.By(e) {
				t.Fatalf("effect %d: %+v, then %+v\nrules %+v\nfacts %+v", e, first.By(e), second.By(e), list.Rules(), f)
			}
		}
	}
	if renamed < 1000 {
		t.Fatalf("only %d renamed", renamed)
	}
}

func TestEachEffectIsDecidedByTheFirstRuleThatHasIt(t *testing.T) {
	list := NewList([]Rule{
		{ID: "late", Match: "uber", SetCategoryID: "travel", SetTags: []string{"b"}, Order: 9},
		{ID: "tag", Match: "uber", SetTags: []string{"a"}, Order: 1},
		{ID: "bill", Match: "uber", SetBillAccountID: "card", Order: 2},
		{ID: "other", Match: "lyft", SetCategoryID: "food", Order: 0},
	}, "USD")
	d := list.Decide(Facts{Payee: "Uber"})
	for effect, want := range map[Effect]string{SetsCategory: "late", AddsTags: "tag", SetsBill: "bill"} {
		if r := d.By(effect); r == nil || r.ID != want {
			t.Errorf("effect %d decided by %+v, want %s", effect, r, want)
		}
	}
	if d.By(SetsMember) != nil || d.Decides("other") || !d.Decides("late") {
		t.Errorf("wrong decisions: %+v", d)
	}
}

func TestEqualPlacesGoById(t *testing.T) {
	list := NewList([]Rule{{ID: "b", Match: "uber", SetCategoryID: "2"}, {ID: "a", Match: "uber", SetCategoryID: "1"}}, "USD").
		Then(Rule{Match: "uber", SetCategoryID: "3"}, Rule{ID: "named", Match: "groceries", SetCategoryID: "4"})
	if r := list.Decide(Facts{Desc: "uber"}).By(SetsCategory); r.ID != "a" {
		t.Errorf("decided by %q", r.ID)
	}
	if r := list.Decide(Facts{Desc: "groceries"}).By(SetsCategory); r == nil || r.ID != "named" {
		t.Errorf("a rule added after the others did not decide: %+v", r)
	}
}

func TestRulesThatRenameToEachOtherEnd(t *testing.T) {
	is := func(id string, order int, desc, name string) Rule {
		return Rule{ID: id, Order: order, RenameDesc: name, SetTags: []string{id}, Conditions: []RuleCondition{cond(ConditionFieldDescription, ConditionOpEquals, desc)}}
	}
	list := NewList([]Rule{is("top", 0, "b", "a"), is("next", 1, "a", "b")}, "USD")
	for _, desc := range []string{"a", "b"} {
		d := list.Decide(Facts{Desc: desc})
		if r := d.By(Renames); r == nil || r.ID != "top" || d.By(AddsTags) != r {
			t.Errorf("%q is renamed by %+v", desc, r)
		}
	}
}

// Issue 562: in a household that keeps dollars, a limit of $50.00 has nothing to say about yen.
func TestAnAmountLimitIsInTheHouseholdsCurrency(t *testing.T) {
	over50 := Rule{ID: "r", SetCategoryID: "travel", Conditions: []RuleCondition{cond(ConditionFieldAmount, ConditionOpGt, "5000")}}
	for _, test := range []struct {
		amount money.Money
		want   bool
	}{
		{money.New(-6000, "JPY"), false},
		{money.New(-6000, "USD"), true},
		{money.New(6000, "usd"), true},
		{money.New(-5000, "USD"), false},
	} {
		if got := over50.Fits(Facts{Amount: test.amount}, "USD"); got != test.want {
			t.Errorf("%v fits %v, want %v", test.amount, got, test.want)
		}
	}
	limits := over50.Limits("USD")
	if limits.From == nil || *limits.From != money.New(5001, "USD") || limits.To != nil {
		t.Errorf("over $50.00 reads as %+v", limits)
	}
	if over50.Conditions[0].Currency != "" {
		t.Error("reading a rule changed it")
	}
}

func TestLimitsReadsEveryKind(t *testing.T) {
	usd := func(v int64) *money.Money { m := money.New(v, "USD"); return &m }
	tests := map[string]struct {
		conditions []RuleCondition
		want       Limits
	}{
		"text and limits": {
			[]RuleCondition{cond("text", "word", " uber "), cond("amount", "<", "5000"), cond("amount", ">=", "-100"), cond("flow", "equals", "OUTFLOW"), cond("account", "is", "a")},
			Limits{Text: "uber", From: usd(100), To: usd(4999), Flow: GoingOut, AccountID: "a"},
		},
		"exact name":   {[]RuleCondition{cond("payee", "equals", "Uber")}, Limits{Text: "Uber", Fit: Exactly}},
		"older rule":   {[]RuleCondition{cond("payee", "contains", "ub")}, Limits{Text: "ub", Fit: Inside}},
		"a month":      {[]RuleCondition{cond("date", "in-month", "2024-02")}, Limits{FirstDay: on(2024, 2, 1), LastDay: on(2024, 2, 29)}},
		"between days": {[]RuleCondition{cond("date", "after", "2026-01-31"), cond("date", "before", "2026-03-01")}, Limits{FirstDay: on(2026, 2, 1), LastDay: on(2026, 2, 28)}},
		"signed":       {[]RuleCondition{cond("legacySignedAmount", "==", "-500")}, Limits{Flow: GoingOut, From: usd(500), To: usd(500)}},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			got := Rule{Conditions: test.conditions}.Limits("USD")
			if !Same(Rule{}.WithLimits(got), Rule{}.WithLimits(test.want)) {
				t.Errorf("got %+v (%v to %v)", got, got.From, got.To)
			}
		})
	}
	for want, c := range map[KeptKind]RuleCondition{
		KeptText:    cond("payee", "contains", "x"),
		KeptName:    cond("payee", "equals", "x"),
		KeptDetail:  cond("description", "contains", "x"),
		KeptOther:   cond("account", "is-not", "x"),
		KeptUnlike:  {Field: "amount", Op: "!=", Value: "5", Currency: "USD"},
		KeptAbove:   {Field: "legacySignedAmount", Op: ">=", Value: "-5", Currency: "USD"},
		KeptBelow:   {Field: "legacySignedAmount", Op: "<", Value: "5", Currency: "USD"},
		KeptUnknown: cond("amount", ">", "50.00"),
	} {
		if got := c.kept(); got.Kind != want || got.ID == "" {
			t.Errorf("%+v is kept as %+v, want %s", c, got, want)
		}
	}
	if above := (RuleCondition{Field: "legacySignedAmount", Op: ">=", Value: "-5", Currency: "USD"}).kept(); above.Amount.Amount != -6 {
		t.Errorf("at least -5 reads as above %v", above.Amount)
	}
}

func TestSameLooksAtLimitsAndEffects(t *testing.T) {
	a := Rule{ID: "a", Match: "Uber", SetCategoryID: "travel", SetTags: []string{"x", "Y"}}
	b := Rule{ID: "b", Match: "uber ", SetCategoryID: "travel", SetTags: []string{"y", "x"}, Order: 4}
	if !Same(a, b) {
		t.Error("two equal rules differ")
	}
	b.SetMemberID = "m"
	if Same(a, b) {
		t.Error("rules with different effects are the same")
	}
	if (Rule{}).Idle() != true || a.Idle() || a.Does(effects) {
		t.Error("Idle or Does is wrong")
	}
}

func TestKnownPassesOverTheRuleItself(t *testing.T) {
	a := Rule{ID: "a", Match: "Uber", SetCategoryID: "travel"}
	again := Rule{ID: "b", SetCategoryID: "travel"}.WithLimits(Limits{Text: "uber"})
	if !Known([]Rule{a}, again) || Known([]Rule{a}, a) || Known(nil, again) {
		t.Error("Known is wrong")
	}
}
