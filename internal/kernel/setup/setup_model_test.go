// SPDX-License-Identifier: MIT

package setup_test

import (
	"errors"
	"math/rand/v2"
	"reflect"
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/setup"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/prefs"
	"github.com/monstercameron/CashFlux/internal/settings"
)

// These tests walk formal/setup/Setup.tla alongside internal/kernel/setup. They verify randomized
// sequences of SetCurrency, Skip, Enter, Remove, Look, LoadSample, and StartOwn, check all five
// invariants (AmountsKeepTheirCurrency, NothingLostUntold, SampleIsMarked, HomeHasSomethingToSay,
// NextIsOpen), and explicitly verify every guard tested by Setup.*.broken.cfg:
//   - CheckFixed  (Setup.no-fixed-check.broken.cfg)
//   - CheckEmpty  (Setup.no-empty-check.broken.cfg)
//   - CheckTold   (Setup.no-told-check.broken.cfg)
//   - NeedAccount (Setup.no-account-needed.broken.cfg)

var setupModelSteps = []setup.Step{setup.Currency, setup.Accounts, setup.Bills, setup.Pay}
var setupModelRecords = []string{"r1", "r2"}
var setupModelCurrencies = []string{"USD", "EUR"}

// modelSample mirrors the full sample household (examples in Setup.tla): it seeds an account, a
// bill, a pay item, a category, and two members in USD.
func modelSample(tx *kernel.Tx) (settings.Settings, error) {
	return settings.Settings{BaseCurrency: "USD"}, errors.Join(
		kernel.Put(tx, kernel.Members, domain.Member{ID: "sample-m1", Name: "Marcus", Role: domain.RoleOwner}),
		kernel.Put(tx, kernel.Members, domain.Member{ID: "sample-m2", Name: "Elena", Role: domain.RoleAdmin}),
		kernel.Put(tx, kernel.Accounts, account("sample-checking", "Sample checking", domain.TypeChecking)),
		kernel.Put(tx, kernel.Recurring, item("sample-bill", "Sample rent", -120000, 10)),
		kernel.Put(tx, kernel.Recurring, item("sample-pay", "Sample pay", 250000, 5)),
		kernel.Put(tx, kernel.Categories, domain.Category{ID: "sample-cat", Name: "Groceries", Kind: domain.KindExpense}),
	)
}

type setupEntry struct {
	currency string
	kind     setup.Step // Accounts, Bills, or Pay
}

func (e setupEntry) table() string {
	if e.kind == setup.Accounts {
		return kernel.Accounts.Table()
	}
	return kernel.Recurring.Table()
}

func sameOwnedRecords(a, b map[string]setupEntry) bool {
	if len(a) != len(b) {
		return false
	}
	for id, ea := range a {
		eb, ok := b[id]
		if !ok || ea.table() != eb.table() {
			return false
		}
	}
	return true
}

// setupModel mirrors the state variables of formal/setup/Setup.tla, plus weekStart to track
// SetCurrency's no-op check when currency and weekStart are already chosen.
type setupModel struct {
	currency  string
	week      setup.WeekStart
	confirmed bool
	entries   map[string]setupEntry
	examples  bool
	sample    bool
	skipped   map[setup.Step]bool
	told      map[string]setupEntry
	toldMark  string
	lost      bool
}

func newSetupModel() *setupModel {
	return &setupModel{
		currency: "USD",
		week:     prefs.WeekSunday,
		entries:  map[string]setupEntry{},
		skipped:  map[setup.Step]bool{},
		told:     map[string]setupEntry{},
	}
}

func (m *setupModel) fixed() bool {
	return len(m.entries) > 0 || m.examples
}

func (m *setupModel) done(s setup.Step) bool {
	if s == setup.Currency {
		return m.confirmed || m.fixed()
	}
	if m.examples {
		return true
	}
	for _, e := range m.entries {
		if e.kind == s {
			return true
		}
	}
	return false
}

func (m *setupModel) asked(s setup.Step) bool {
	return !m.done(s) && (!m.skipped[s] || s == setup.Accounts)
}

func (m *setupModel) next1() setup.Step {
	for _, s := range setupModelSteps {
		if m.asked(s) {
			return s
		}
	}
	return ""
}

func enterSetupRecord(t *testing.T, f *kerneltest.Fixture, id, currency string, kind setup.Step) {
	t.Helper()
	add(t, f, kernel.EditRecords, func(tx *kernel.Tx) error {
		switch kind {
		case setup.Accounts:
			acc := account(id, "Account "+id, domain.TypeChecking)
			acc.Currency, acc.OpeningBalance = currency, money.Zero(currency)
			return kernel.Put(tx, kernel.Accounts, acc)
		case setup.Bills:
			r := item(id, "Bill "+id, -1000, 10)
			r.Amount = money.New(-1000, currency)
			return kernel.Put(tx, kernel.Recurring, r)
		case setup.Pay:
			r := item(id, "Pay "+id, 5000, 5)
			r.Amount = money.New(5000, currency)
			return kernel.Put(tx, kernel.Recurring, r)
		default:
			t.Fatalf("unexpected kind %q", kind)
			return nil
		}
	})
}

func removeSetupRecord(t *testing.T, f *kerneltest.Fixture, id string, kind setup.Step) {
	t.Helper()
	add(t, f, kernel.EditRecords, func(tx *kernel.Tx) error {
		switch kind {
		case setup.Accounts:
			_, err := kernel.Delete(tx, kernel.Accounts, id)
			return err
		case setup.Bills, setup.Pay:
			_, err := kernel.Delete(tx, kernel.Recurring, id)
			return err
		default:
			t.Fatalf("unexpected kind %q", kind)
			return nil
		}
	})
}

// TestSetupFollowsTheSpecification walks the actions of formal/setup/Setup.tla (SetCurrency, Skip,
// Enter, Remove, Look, LoadSample, StartOwn) in randomized orders and checks all five invariants
// after every step.
func TestSetupFollowsTheSpecification(t *testing.T) {
	seen := map[string]int{}
	for run := range uint64(60) {
		rng := rand.New(rand.NewPCG(1303, run))
		f := kerneltest.New(t)
		area := setup.New(f.Kernel, modelSample)
		m := newSetupModel()

		for step := range 35 {
			before := f.Store.Dump()
			switch rng.IntN(9) {
			case 0, 1: // SetCurrency(c)
				c := setupModelCurrencies[rng.IntN(len(setupModelCurrencies))]
				week := []setup.WeekStart{prefs.WeekSunday, prefs.WeekMonday}[rng.IntN(2)]
				receipt, err := area.SetCurrency(t.Context(), c, week)
				if m.fixed() && c != m.currency {
					problem(t, err, "currency", setup.ProblemCurrencyFixed)
					if !reflect.DeepEqual(before, f.Store.Dump()) {
						t.Fatalf("run %d step %d: refused SetCurrency changed store", run, step)
					}
					seen["currency fixed"]++
				} else {
					if err != nil {
						t.Fatalf("run %d step %d: SetCurrency(%s) failed: %v", run, step, c, err)
					}
					// Saving what is chosen already (same currency and same weekStart while Done(Currency))
					// changes nothing and leaves keyConfirmed as it was.
					if c == m.currency && week == m.week && m.done(setup.Currency) {
						if receipt.Changed() {
							t.Fatalf("run %d step %d: SetCurrency(%s, %s) on chosen state changed store", run, step, c, week)
						}
						seen["currency noop"]++
					} else {
						m.currency = c
						m.week = week
						m.confirmed = true
						seen["set currency"]++
					}
				}

			case 2: // Skip(s)
				s := setupModelSteps[rng.IntN(len(setupModelSteps))]
				receipt, err := area.Skip(t.Context(), s)
				if err != nil {
					t.Fatalf("run %d step %d: Skip(%s) failed: %v", run, step, s, err)
				}
				if m.done(s) || m.skipped[s] {
					if receipt.Changed() {
						t.Fatalf("run %d step %d: Skip(%s) on done/skipped step changed store", run, step, s)
					}
					seen["skip noop"]++
				} else {
					m.skipped[s] = true
					seen["skip"]++
				}

			case 3, 4: // Enter(r, k)
				r := setupModelRecords[rng.IntN(len(setupModelRecords))]
				if _, exists := m.entries[r]; exists {
					continue
				}
				kind := setupModelSteps[1+rng.IntN(3)] // Accounts, Bills, or Pay
				enterSetupRecord(t, f, r, m.currency, kind)
				m.entries[r] = setupEntry{currency: m.currency, kind: kind}
				seen["enter"]++

			case 5: // Remove(r)
				r := setupModelRecords[rng.IntN(len(setupModelRecords))]
				e, exists := m.entries[r]
				if !exists {
					continue
				}
				removeSetupRecord(t, f, r, e.kind)
				delete(m.entries, r)
				seen["remove"]++

			case 6: // Look
				p := read(t, area)
				m.told = map[string]setupEntry{}
				if m.sample {
					for id, e := range m.entries {
						m.told[id] = e
					}
					m.toldMark = p.Own.Mark
				} else {
					m.toldMark = ""
				}
				seen["look"]++

			case 7: // LoadSample
				_, err := area.LoadSample(t.Context())
				if len(m.entries) > 0 || m.examples {
					problem(t, err, "", setup.ProblemNotEmpty)
					if !reflect.DeepEqual(before, f.Store.Dump()) {
						t.Fatalf("run %d step %d: refused LoadSample changed store", run, step)
					}
					seen["load refused"]++
				} else {
					if err != nil {
						t.Fatalf("run %d step %d: LoadSample failed: %v", run, step, err)
					}
					m.examples = true
					m.sample = true
					m.currency = "USD"
					m.confirmed = false
					m.entries = map[string]setupEntry{}
					m.skipped = map[setup.Step]bool{}
					m.told = map[string]setupEntry{}
					// Before Look, the caller has no mark (""), which StartOwn refuses until Look.
					m.toldMark = ""
					seen["load sample"]++
				}

			case 8: // StartOwn
				_, err := area.StartOwn(t.Context(), m.toldMark)
				toldMatches := m.sample && m.toldMark != "" && sameOwnedRecords(m.told, m.entries)
				switch {
				case !m.sample:
					problem(t, err, "", setup.ProblemNoSample)
					if !reflect.DeepEqual(before, f.Store.Dump()) {
						t.Fatalf("run %d step %d: refused StartOwn(!sample) changed store", run, step)
					}
					seen["start no sample"]++
				case !toldMatches:
					problem(t, err, "", setup.ProblemOwn)
					if !reflect.DeepEqual(before, f.Store.Dump()) {
						t.Fatalf("run %d step %d: refused StartOwn(stale mark) changed store", run, step)
					}
					seen["start stale"]++
				default:
					if err != nil {
						t.Fatalf("run %d step %d: StartOwn failed: %v", run, step, err)
					}
					for id := range m.entries {
						if _, ok := m.told[id]; !ok {
							m.lost = true
						}
					}
					m.examples = false
					m.sample = false
					m.currency = "USD"
					m.confirmed = false
					m.entries = map[string]setupEntry{}
					m.skipped = map[setup.Step]bool{}
					m.told = map[string]setupEntry{}
					m.toldMark = ""
					seen["start own"]++
				}
			}

			checkSetupInvariants(t, f, area, m, run, step)
		}
	}

	for _, kind := range []string{
		"set currency", "currency fixed", "skip", "skip noop",
		"enter", "remove", "look",
		"load sample", "load refused",
		"start no sample", "start stale", "start own",
	} {
		if seen[kind] < 5 {
			t.Errorf("%q happened %d times, want at least 5", kind, seen[kind])
		}
	}
}

// checkSetupInvariants asserts all five invariants of formal/setup/Setup.tla against the live
// kernel state and the shadow model.
func checkSetupInvariants(t *testing.T, f *kerneltest.Fixture, area setup.API, m *setupModel, run uint64, step int) {
	t.Helper()
	p := read(t, area)

	// NothingLostUntold: ~lost
	if m.lost {
		t.Fatalf("run %d step %d: NothingLostUntold violated", run, step)
	}

	// SampleIsMarked: sample = examples, and sample records exist iff page.Sample is set.
	if p.Sample != m.sample || m.sample != m.examples {
		t.Fatalf("run %d step %d: SampleIsMarked violated: page.Sample=%v, model sample=%v examples=%v",
			run, step, p.Sample, m.sample, m.examples)
	}
	if alone, err := area.IsSample(t.Context()); err != nil || alone != p.Sample {
		t.Fatalf("run %d step %d: IsSample says %v, %v, and the page %v", run, step, alone, err, p.Sample)
	}
	hasSampleRecord := slices.ContainsFunc(kerneltest.All(t, f, kernel.Accounts), func(a domain.Account) bool {
		return a.ID == "sample-checking"
	})
	if hasSampleRecord != p.Sample {
		t.Fatalf("run %d step %d: SampleIsMarked violated: sample-checking present=%v, page.Sample=%v",
			run, step, hasSampleRecord, p.Sample)
	}

	// AmountsKeepTheirCurrency: every stored entered record has the household's current BaseCurrency.
	storedSettings, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (settings.Settings, error) {
		return kernel.Settings(r)
	})
	if err != nil {
		t.Fatal(err)
	}
	if storedSettings.BaseCurrency != m.currency {
		t.Fatalf("run %d step %d: BaseCurrency=%q, want %q", run, step, storedSettings.BaseCurrency, m.currency)
	}
	for _, acc := range kerneltest.All(t, f, kernel.Accounts) {
		if e, ok := m.entries[acc.ID]; ok {
			if acc.Currency != storedSettings.BaseCurrency || e.currency != m.currency {
				t.Fatalf("run %d step %d: AmountsKeepTheirCurrency violated: account %s has %s, household %s",
					run, step, acc.ID, acc.Currency, storedSettings.BaseCurrency)
			}
		}
	}
	for _, rec := range kerneltest.All(t, f, kernel.Recurring) {
		if e, ok := m.entries[rec.ID]; ok {
			if rec.Amount.Currency != storedSettings.BaseCurrency || e.currency != m.currency {
				t.Fatalf("run %d step %d: AmountsKeepTheirCurrency violated: recurring %s has %s, household %s",
					run, step, rec.ID, rec.Amount.Currency, storedSettings.BaseCurrency)
			}
		}
	}

	// CurrencyFixed matches Fixed.
	if p.CurrencyFixed != m.fixed() {
		t.Fatalf("run %d step %d: CurrencyFixed=%v, want %v", run, step, p.CurrencyFixed, m.fixed())
	}

	// Step states agree with model Done(s).
	byStep := map[setup.Step]setup.StepState{}
	for _, st := range p.Steps {
		byStep[st.Step] = st
	}
	for _, s := range setupModelSteps {
		if byStep[s].Done != m.done(s) {
			t.Fatalf("run %d step %d: step %s Done=%v, want %v", run, step, s, byStep[s].Done, m.done(s))
		}
	}

	// HomeHasSomethingToSay: ~Done("accounts") => Next \in {"currency", "accounts"}
	if !byStep[setup.Accounts].Done && p.Next != setup.Currency && p.Next != setup.Accounts {
		t.Fatalf("run %d step %d: HomeHasSomethingToSay violated: Accounts not done, Next=%q", run, step, p.Next)
	}

	// NextIsOpen: Next != "" => ~Done(Next)
	if p.Next != "" && byStep[p.Next].Done {
		t.Fatalf("run %d step %d: NextIsOpen violated: Next=%q is already done", run, step, p.Next)
	}

	// Next matches Setup.tla's Next1 whenever any of the 4 modelled steps is still asked.
	if wantNext := m.next1(); wantNext != "" && p.Next != wantNext {
		t.Fatalf("run %d step %d: Page.Next=%q, Setup.tla Next1=%q (steps=%+v)", run, step, p.Next, wantNext, p.Steps)
	}
}

// TestSetupGuardsMatchSpecification explicitly verifies every guard toggled off in
// formal/setup/Setup.*.broken.cfg.
func TestSetupGuardsMatchSpecification(t *testing.T) {
	t.Run("CheckFixed (Setup.no-fixed-check.broken.cfg)", func(t *testing.T) {
		f := kerneltest.New(t)
		area := setup.New(f.Kernel, modelSample)
		enterSetupRecord(t, f, "r1", "USD", setup.Accounts)
		before := f.Store.Dump()
		_, err := area.SetCurrency(t.Context(), "EUR", prefs.WeekMonday)
		problem(t, err, "currency", setup.ProblemCurrencyFixed)
		if !reflect.DeepEqual(before, f.Store.Dump()) {
			t.Fatal("refused SetCurrency changed store")
		}
		// Confirming the same currency is still allowed.
		if _, err := area.SetCurrency(t.Context(), "USD", prefs.WeekMonday); err != nil {
			t.Fatalf("confirming fixed currency failed: %v", err)
		}
	})

	t.Run("CheckEmpty (Setup.no-empty-check.broken.cfg)", func(t *testing.T) {
		f := kerneltest.New(t)
		area := setup.New(f.Kernel, modelSample)
		enterSetupRecord(t, f, "r1", "USD", setup.Bills)
		before := f.Store.Dump()
		_, err := area.LoadSample(t.Context())
		problem(t, err, "", setup.ProblemNotEmpty)
		if !reflect.DeepEqual(before, f.Store.Dump()) {
			t.Fatal("refused LoadSample changed store")
		}
	})

	t.Run("CheckTold (Setup.no-told-check.broken.cfg)", func(t *testing.T) {
		f := kerneltest.New(t)
		area := setup.New(f.Kernel, modelSample)
		if _, err := area.LoadSample(t.Context()); err != nil {
			t.Fatal(err)
		}
		// Look while sample has no user entries.
		markBefore := read(t, area).Own.Mark
		// Another device enters a record after Look.
		enterSetupRecord(t, f, "r1", "USD", setup.Accounts)
		before := f.Store.Dump()
		_, err := area.StartOwn(t.Context(), markBefore)
		problem(t, err, "", setup.ProblemOwn)
		if !reflect.DeepEqual(before, f.Store.Dump()) {
			t.Fatal("refused StartOwn changed store")
		}
		// After looking again, StartOwn succeeds with the current mark.
		markAfter := read(t, area).Own.Mark
		if _, err := area.StartOwn(t.Context(), markAfter); err != nil {
			t.Fatalf("StartOwn with fresh mark failed: %v", err)
		}
		if p := read(t, area); p.Sample {
			t.Fatal("sample flag stayed set after StartOwn")
		}
	})

	t.Run("NeedAccount (Setup.no-account-needed.broken.cfg)", func(t *testing.T) {
		f := kerneltest.New(t)
		area := setup.New(f.Kernel, modelSample)
		if _, err := area.SetCurrency(t.Context(), "USD", prefs.WeekSunday); err != nil {
			t.Fatal(err)
		}
		if _, err := area.Skip(t.Context(), setup.Accounts); err != nil {
			t.Fatal(err)
		}
		// Even after skipping Accounts, HomeHasSomethingToSay keeps Next on Accounts.
		if p := read(t, area); p.Next != setup.Accounts {
			t.Fatalf("NeedAccount violated: Next=%q after skipping Accounts, want %q", p.Next, setup.Accounts)
		}
	})
}
