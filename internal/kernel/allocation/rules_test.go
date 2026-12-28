// SPDX-License-Identifier: MIT

package allocation

import (
	"errors"
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/standing"
)

func (h home) form(t *testing.T) RulesForm {
	t.Helper()
	form, err := h.Rules(t.Context())
	ok(t, err)
	return form
}

func TestTheRulesAtFirst(t *testing.T) {
	h := household(t, []domain.Account{holds("b", domain.TypeSavings, usd(0)), holds("a", domain.TypeChecking, usd(0)), holds("fund", domain.TypeInvestment, usd(0))})
	form := h.form(t)
	r := form.Rules
	if r.MixID != MixPlan || r.Split != Each || r.Most != nil || r.NeverFromIDs != nil || r.Weights != (Weights{10, 10, 10, 10, 10}) || !form.CanEdit || form.Currency != "USD" || form.Keep != nil || form.Fits != nil {
		t.Errorf("got %+v", form)
	}
	same(t, "points", r.Points, []Points{{Cash, 100, 100}, {Investment, 40, 70}, {Debt, 100, 0}, {Goal, 80, 60}})
	same(t, "accounts", form.Accounts, []Choice{{"a", "The a"}, {"b", "The b"}})
	var ids []string
	for _, m := range form.Mixes {
		ids = append(ids, m.ID)
	}
	same(t, "mixes", ids, []string{MixPlan, MixBalanced, MixReturns, MixSafety, MixDebt, MixGoals})
	h.set(t, bills.KeepKey, usd(500))
	if form := h.form(t); form.Keep == nil || *form.Keep != usd(500) {
		t.Errorf("keeps %v", form.Keep)
	}
	h.Identity.Become(domain.RoleViewer)
	if h.form(t).CanEdit {
		t.Error("a viewer may edit")
	}
}

func TestRulesAreKeptAsTheyWereSaved(t *testing.T) {
	h := household(t, []domain.Account{holds("checking", domain.TypeChecking, usd(0)), holds("rainy", domain.TypeSavings, usd(0))})
	want := h.form(t).Rules
	want.MixID, want.Weights, want.Split, want.Most, want.NeverFromIDs = "", Weights{25, 0, 0, 5, 100}, Order, some(20000), []string{"rainy"}
	want.Points[1] = Points{Investment, 55, 20}
	_, err := h.SetRules(t.Context(), want)
	ok(t, err)
	got := h.form(t).Rules
	if got.Stamp == want.Stamp {
		t.Error("the stamp is the same")
	}
	got.Stamp = want.Stamp
	same(t, "rules", got, want)
	if _, err := h.SetRules(t.Context(), want); !errors.Is(err, kernel.ErrConflict) {
		t.Errorf("an old stamp: %v", err)
	}
	want = h.form(t).Rules
	receipt, err := h.SetRules(t.Context(), want)
	if err != nil || receipt.Changed() {
		t.Errorf("nothing changed: %+v, %v", receipt, err)
	}
	want.MixID, want.NeverFromIDs = MixDebt, nil
	_, err = h.SetRules(t.Context(), want)
	ok(t, err)
	if got := h.form(t).Rules; got.Weights != (Weights{10, 10, 10, 40, 0}) || got.NeverFromIDs != nil {
		t.Errorf("a mix has its own weights: %+v", got)
	}
}

func TestRulesThatCannotBe(t *testing.T) {
	h := household(t, []domain.Account{holds("checking", domain.TypeChecking, usd(0)), holds("fund", domain.TypeInvestment, usd(0))})
	for name, tt := range map[string]struct {
		change      func(*Rules)
		field, code string
	}{
		"unknown mix":     {func(r *Rules) { r.MixID = "gone" }, "mix", ProblemMix},
		"no weight":       {func(r *Rules) { r.MixID, r.Weights = "", Weights{} }, "weights", ProblemWeights},
		"too much weight": {func(r *Rules) { r.MixID, r.Weights = "", Weights{Safe: 101} }, "weights", ProblemWeights},
		"unknown split":   {func(r *Rules) { r.Split = "half" }, "split", ProblemMix},
		"no limit at all": {func(r *Rules) { r.Most = some(0) }, "most", ProblemMost},
		"limit in euros":  {func(r *Rules) { m := money.New(5, "EUR"); r.Most = &m }, "most", ProblemMost},
		"points missing":  {func(r *Rules) { r.Points = r.Points[1:] }, "points", ProblemPoints},
		"points twice":    {func(r *Rules) { r.Points[0] = r.Points[1] }, "points", ProblemPoints},
		"too many points": {func(r *Rules) { r.Points[0].Access = 101 }, "points", ProblemPoints},
		"no such account": {func(r *Rules) { r.NeverFromIDs = []string{"gone"} }, "never", ProblemFrom},
		"no cash":         {func(r *Rules) { r.NeverFromIDs = []string{"fund"} }, "never", ProblemFrom},
	} {
		rules := h.form(t).Rules
		tt.change(&rules)
		_, err := h.SetRules(t.Context(), rules)
		var invalid *kernel.InvalidError
		if !errors.As(err, &invalid) || len(invalid.Problems) != 1 || invalid.Problems[0].Field != tt.field || invalid.Problems[0].Code != tt.code {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// What the household told the app to keep in mind elsewhere stays.
func TestProtectedAccountsAreKeptWithOtherInstructions(t *testing.T) {
	h := household(t, []domain.Account{holds("checking", domain.TypeChecking, usd(0)), holds("rainy", domain.TypeSavings, usd(0)), holds("pension", domain.TypeRetirement, usd(0))})
	before := standing.Book{}.Set(standing.Instruction{ID: "floor", Kind: standing.KeepLiquid, AmountMinor: 700, Note: "for the car"}).
		Set(standing.Instruction{ID: "p", Kind: standing.NeverDrawFrom, Subject: "pension"}).Set(standing.Instruction{ID: "r", Kind: standing.NeverDrawFrom, Subject: "rainy", Note: "why"})
	do(t, h.Fixture, func(tx *kernel.Tx) error {
		return kernel.SetValue(tx, kernel.SettingValues, standingKey, before.Marshal())
	})
	rules := h.form(t).Rules
	same(t, "only those that could be a source", rules.NeverFromIDs, []string{"rainy"})
	rules.NeverFromIDs = []string{"checking", "rainy"}
	_, err := h.SetRules(t.Context(), rules)
	ok(t, err)
	read := func() standing.Book {
		raw, err := kernel.Query(t.Context(), h.Kernel, func(r kernel.Reader) (string, error) {
			raw, _, err := kernel.Value(r, kernel.SettingValues, standingKey)
			return raw, err
		})
		ok(t, err)
		return standing.Load(raw)
	}
	if book := read(); book.Len() != 4 || !slices.ContainsFunc(book.Instructions, func(i standing.Instruction) bool { return i.ID == "r" && i.Note == "why" }) {
		t.Errorf("got %+v", book)
	}
	rules = h.form(t).Rules
	rules.NeverFromIDs = nil
	_, err = h.SetRules(t.Context(), rules)
	ok(t, err)
	if book := read(); book.Len() != 2 || book.MayProposeDrawingFrom("pension") || !book.MayProposeDrawingFrom("rainy") {
		t.Errorf("got %+v", book)
	}
}

func TestMixesOfTheirOwn(t *testing.T) {
	h := household(t, []domain.Account{holds("checking", domain.TypeChecking, usd(100))})
	mix := Mix{ID: "own", Name: " Ours ", Weights: Weights{25, 5, 0, 0, 0}}
	_, err := h.AddMix(t.Context(), mix)
	ok(t, err)
	form := h.form(t)
	own := form.Mixes[len(form.Mixes)-1]
	if form.Rules.MixID != "own" || form.Rules.Weights != mix.Weights || own.Name != "Ours" || own.Weights != mix.Weights || own.Stamp == "" {
		t.Errorf("got %+v and %+v", form.Rules, own)
	}
	same(t, "its name is on the page", h.plan(t, Ask{}).MixName, "Ours")
	for name, tt := range map[string]struct {
		mix         Mix
		field, code string
	}{
		"no name":    {Mix{ID: "x", Weights: mix.Weights}, "name", ProblemMixName},
		"unseen":     {Mix{ID: "x", Name: "\u200b", Weights: mix.Weights}, "name", ProblemMixName},
		"taken":      {Mix{ID: "x", Name: "ours", Weights: mix.Weights}, "name", ProblemMixName},
		"no weights": {Mix{ID: "x", Name: "New"}, "weights", ProblemWeights},
		"built in":   {Mix{ID: MixDebt, Name: "New", Weights: mix.Weights}, "mix", ProblemMix},
		"no id":      {Mix{Name: "New", Weights: mix.Weights}, "mix", ProblemMix},
	} {
		_, err := h.AddMix(t.Context(), tt.mix)
		var invalid *kernel.InvalidError
		if !errors.As(err, &invalid) || invalid.Problems[0].Field != tt.field || invalid.Problems[0].Code != tt.code {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := h.RemoveMix(t.Context(), "own", "old"); !errors.Is(err, kernel.ErrConflict) {
		t.Errorf("an old stamp: %v", err)
	}
	_, err = h.RemoveMix(t.Context(), MixDebt, "")
	refused(t, err, "mix", ProblemMix)
	receipt, err := h.RemoveMix(t.Context(), "own", own.Stamp)
	ok(t, err)
	if r := h.form(t).Rules; r.MixID != "" || r.Weights != mix.Weights {
		t.Errorf("its weights stay in use: %+v", r)
	}
	_, err = h.Undo(t.Context(), receipt)
	ok(t, err)
	if h.form(t).Rules.MixID != "own" {
		t.Error("undo did not choose it again")
	}
	// Somebody else, or an older version, deletes it.
	do(t, h.Fixture, func(tx *kernel.Tx) error { _, err := kernel.Delete(tx, kernel.AllocProfiles, "own"); return err })
	if r := h.form(t).Rules; r.MixID != "" || r.Weights != mix.Weights {
		t.Errorf("its weights stay in use: %+v", r)
	}
	_, err = h.AddMix(t.Context(), Mix{ID: "second", Name: "Second", Weights: Weights{Debt: 10}})
	ok(t, err)
	_, err = h.AddMix(t.Context(), Mix{ID: "third", Name: "Third", Weights: Weights{Debt: 20}})
	ok(t, err)
	form = h.form(t)
	_, err = h.RemoveMix(t.Context(), "second", form.Mixes[len(form.Mixes)-2].Stamp)
	ok(t, err)
	if h.form(t).Rules.MixID != "third" {
		t.Error("another mix than the chosen one was removed")
	}
}

func TestWhatOlderVersionsKept(t *testing.T) {
	for name, tt := range map[string]struct {
		raw   string
		mix   string
		split Split
		most  *money.Money
	}{
		"nothing":            {"", MixPlan, Each, nil},
		"the first choice":   {`{"profile":"balanced","mode":"weighted"}`, MixPlan, Each, nil},
		"a profile":          {`{"profile":"safety","mode":"fill","maxPerMinor":5000}`, MixSafety, Order, some(5000)},
		"a mix of their own": {`{"profile":"saved:own"}`, "own", Each, nil},
		"one that is gone":   {`{"profile":"saved:gone"}`, MixPlan, Each, nil},
		"not readable":       {`[`, MixPlan, Each, nil},
	} {
		h := household(t, nil)
		kerneltest.Seed(t, h.Fixture, kernel.AllocProfiles, domain.AllocationProfile{ID: "own", Name: "Own", Returns: 2.5, Stability: 44, Liquidity: -1})
		do(t, h.Fixture, func(tx *kernel.Tx) error { return kernel.SetValue(tx, kernel.Values, beforeKey, tt.raw) })
		r := h.form(t).Rules
		if r.MixID != tt.mix || r.Split != tt.split {
			t.Errorf("%s: %+v", name, r)
		}
		same(t, name, r.Most, tt.most)
		if tt.mix == "own" && r.Weights != (Weights{25, 100, 0, 0, 0}) {
			t.Errorf("weights %+v", r.Weights)
		}
	}
	h := household(t, nil)
	do(t, h.Fixture, func(tx *kernel.Tx) error {
		return kernel.SetValue(tx, kernel.Values, rulesKey, `{"mix":"gone","split":"x","most":{"Amount":-1,"Currency":"USD"},"points":[{"Kind":"cash","Safe":500}]}`)
	})
	r := h.form(t).Rules
	if r.MixID != MixPlan || r.Split != Each || r.Most != nil || !slices.Equal(r.Points, atFirst) {
		t.Errorf("values that cannot be: %+v", r)
	}
}

func TestTheMixThatFits(t *testing.T) {
	dear := []domain.Account{holds("checking", domain.TypeChecking, usd(5000000)), owes("a", usd(-100), 10), owes("b", usd(-100), 9.99), owes("c", usd(0), 40)}
	h := household(t, dear)
	if fit := h.form(t).Fits; fit == nil || fit.MixID != MixDebt || fit.Rate.Cmp(*rate(t, 10)) != 0 {
		t.Errorf("a dear debt: %+v", fit)
	}
	near := wish("near", usd(1000))
	near.CurrentAmount = usd(800)
	h = household(t, []domain.Account{holds("checking", domain.TypeChecking, usd(5000000)), owes("b", usd(-100), 9.99)}, near, wish("far", usd(1000)))
	if fit := h.form(t).Fits; fit == nil || fit.MixID != MixGoals || fit.Count != 1 {
		t.Errorf("a goal that is nearly reached: %+v", fit)
	}
	spend := []domain.Transaction{{ID: "1", AccountID: "checking", Amount: usd(-2000000), Date: on(1, 1), Payee: "x"}, {ID: "2", AccountID: "checking", Amount: usd(-2000000), Date: on(2, 3), Payee: "x"}}
	kerneltest.Seed(t, h.Fixture, kernel.Transactions, spend...)
	if fit := h.form(t).Fits; fit == nil || fit.MixID != MixSafety || fit.Count != 3 {
		t.Errorf("little cash: %+v", fit)
	}
}

func TestLeavingOut(t *testing.T) {
	h := household(t, []domain.Account{holds("checking", domain.TypeChecking, usd(100)), holds("jar", domain.TypeChecking, usd(0))}, wish("trip", usd(5)))
	for _, id := range []string{"account:gone", "goal:gone", "checking", ""} {
		if _, err := h.LeaveOut(t.Context(), id, true); !errors.Is(err, kernel.ErrNotFound) {
			t.Errorf("%q: %v", id, err)
		}
	}
	for _, out := range []bool{false, true, true} {
		_, err := h.LeaveOut(t.Context(), "goal:trip", out)
		ok(t, err)
	}
	receipt, err := h.LeaveOut(t.Context(), "account:jar", true)
	ok(t, err)
	if p := h.plan(t, Ask{}); len(p.LeftOut) != 2 {
		t.Errorf("left out %+v", p.LeftOut)
	}
	_, err = h.Undo(t.Context(), receipt)
	ok(t, err)
	same(t, "undone", order(h.plan(t, Ask{})), []string{"account:jar"})
}
