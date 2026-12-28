// SPDX-License-Identifier: MIT

package setup

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/settings"
)

// The commands that put one household in the place of another.
const (
	startOwn   = "setup.startOwn"
	loadSample = "setup.loadSample"
)

func (s service) StartOwn(ctx context.Context, mark string) (kernel.Receipt, error) {
	return s.k.Do(ctx, kernel.Command{Name: "setup.startOwn", Needs: kernel.EditRecords, Whole: true, Plan: func(tx *kernel.Tx) error {
		f, err := read(tx)
		if err != nil {
			return err
		}
		if !f.sample {
			return refused(ProblemNoSample)
		}
		if theirs, err := own(tx); err != nil {
			return err
		} else if theirs.Mark != mark {
			return refused(ProblemOwn)
		}
		// Whoever may change records may do this, whatever their role in the sample: its people are made up.
		// Those of a household that somebody began themselves are never here, see ProblemNoSample.
		for _, kind := range household {
			if err := kind.clear(tx); err != nil {
				return err
			}
		}
		if err := clearSampleHistory(tx); err != nil {
			return err
		}
		if err := clearValues(tx, kernel.Values, func(name string) bool { return name == keyWeek }); err != nil {
			return err
		}
		if err := clearValues(tx, kernel.SettingValues, ofDevice); err != nil {
			return err
		}
		if err := changePreferences(tx, func(fields map[string]json.RawMessage) error {
			for name := range fields {
				if ofHousehold(name) {
					delete(fields, name)
				}
			}
			return nil
		}); err != nil {
			return err
		}
		return kernel.PutSettings(tx, without(f.settings))
	}})
}

func (s service) LoadSample(ctx context.Context) (kernel.Receipt, error) {
	return s.k.Do(ctx, kernel.Command{Name: "setup.loadSample", Needs: kernel.EditRecords, Whole: true, Plan: func(tx *kernel.Tx) error {
		f, err := read(tx)
		if err != nil {
			return err
		}
		if f.sample || !f.empty() {
			return refused(ProblemNotEmpty)
		}
		for _, m := range f.members {
			if _, err := kernel.Delete(tx, kernel.Members, m.ID); err != nil {
				return err
			}
		}
		theirs, err := s.sample(tx)
		if err != nil {
			return err
		}
		next := without(f.settings)
		next.BaseCurrency, next.FXRates, next.FXUpdatedAt = theirs.BaseCurrency, theirs.FXRates, theirs.FXUpdatedAt
		next.DefaultAccountID, next.FreshnessOverrides, next.PayoffBaseline = theirs.DefaultAccountID, theirs.FreshnessOverrides, theirs.PayoffBaseline
		next.BudgetMethodology, next.FlexBudget = theirs.BudgetMethodology, theirs.FlexBudget
		return errors.Join(kernel.PutSettings(tx, next), kernel.ClearValue(tx, kernel.Values, keyConfirmed),
			kernel.ClearValue(tx, kernel.Values, keySkipped), kernel.SetValue(tx, kernel.Values, keySample, set))
	}})
}

func refused(code string) error {
	var problems kernel.Problems
	problems.Add("", code)
	return problems.Err()
}

// without returns the settings of a household that has none of its own yet. What the app was told about
// the AI service and the music are the person's, whichever household is open.
func without(s settings.Settings) settings.Settings {
	return settings.Settings{BaseCurrency: preset, OpenAIModel: s.OpenAIModel, OpenAIReasoningEffort: s.OpenAIReasoningEffort,
		OpenAIBaseURL: s.OpenAIBaseURL, Music: s.Music, AISpend: s.AISpend, AISpendCapUSD: s.AISpendCapUSD}
}

// preset is the currency of a household before anybody has chosen one.
const preset = "USD"

// ofDevice reports whether a stored setting is about the person and this app, whichever household is
// open: how it looks and how the assistant is reached. Everything else is about the household, also a
// setting that is not known here, so that nothing of the sample is left behind.
func ofDevice(name string) bool {
	return slices.ContainsFunc([]string{
		"cashflux:prefs", "cashflux:look", "cashflux:theme", "cashflux:fonts", "cashflux:banner", "cashflux:active-lang", "cashflux:languages",
		"cashflux:nav-", "cashflux:rail-", "cashflux:hidden-modules", "cashflux:txn-cols", "cashflux:budgets:density",
		"cashflux:muzak", "cashflux:notify:browser", "cashflux:backupCadence", "cashflux:assistant-privacy-default",
		"cashflux:chat-system-prompt", "cashflux:websearch-key", "cashflux:learn-threshold",
	}, func(start string) bool { return strings.HasPrefix(name, start) })
}

// ofHousehold reports whether a preference is about the household's money and not about the device.
func ofHousehold(name string) bool {
	return slices.Contains([]string{"payCycleAnchor", "monthlyIncomeMinor", "idleCashBenchmarkApr"}, name) ||
		slices.ContainsFunc([]string{"budget", "sweep", "roundUp"}, func(start string) bool { return strings.HasPrefix(name, start) })
}

func clearValues(tx *kernel.Tx, space kernel.Keyspace, stays func(name string) bool) error {
	names, err := kernel.Names(tx, space)
	if err != nil {
		return err
	}
	for _, name := range names {
		if stays(name) {
			continue
		}
		if err := kernel.ClearValue(tx, space, name); err != nil {
			return err
		}
	}
	return nil
}

// clearSampleHistory removes activity entries belonging to the sample household while keeping
// whole-household boundary entries (loadSample/startOwn and their undos). Deleted entries remain in
// the StartOwn receipt so Undo restores them cleanly.
func clearSampleHistory(tx *kernel.Tx) error {
	entries, err := kernel.List(tx, kernel.History)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if isHouseholdBoundary(entry) {
			continue
		}
		if _, err := kernel.Delete(tx, kernel.History, entry.ID); err != nil {
			return err
		}
	}
	return nil
}

func isHouseholdBoundary(entry auditlog.Entry) bool {
	switch entry.Command {
	case loadSample, loadSample + ".undo", startOwn, startOwn + ".undo":
		return true
	}
	return false
}

// recordKind is one kind of record of a household.
type recordKind struct {
	table  string
	hasAny func(r kernel.Reader) (bool, error)
	ids    func(r kernel.Reader) ([]string, error)
	clear  func(tx *kernel.Tx) error
}

func records[T any](c kernel.Collection[T]) recordKind {
	ids := func(r kernel.Reader) ([]string, error) {
		values, err := kernel.List(r, c)
		out := make([]string, len(values))
		for i, value := range values {
			out[i] = c.ID(value)
		}
		return out, err
	}
	return recordKind{
		table:  c.Table(),
		hasAny: func(r kernel.Reader) (bool, error) { return kernel.HasAny(r, c) },
		ids:    ids,
		clear: func(tx *kernel.Tx) error {
			all, err := ids(tx)
			if err != nil {
				return err
			}
			for _, id := range all {
				if _, err := kernel.Delete(tx, c, id); err != nil {
					return err
				}
			}
			return nil
		},
	}
}

// household is every kind of record there is, apart from the history: an undo needs it. That none is
// missing is tested in apphost, against the storage.
var household = []recordKind{
	records(kernel.Members), records(kernel.Accounts), records(kernel.AccountGroups), records(kernel.Institutions),
	records(kernel.BalanceSnapshots), records(kernel.Categories), records(kernel.Transactions), records(kernel.TxnLinks),
	records(kernel.PayeeAliases), records(kernel.Rules), records(kernel.Documents), records(kernel.Recurring),
	records(kernel.Cancellations), records(kernel.Ignores), records(kernel.Budgets), records(kernel.Goals),
	records(kernel.Earmarks), records(kernel.AllocProfiles), records(kernel.Plans), records(kernel.Events),
	records(kernel.SweepRules), records(kernel.DebtPayments), records(kernel.DebtPayeeRules), records(kernel.Holdings),
	records(kernel.RealizedSales), records(kernel.SharedExpenses), records(kernel.Settlements), records(kernel.Tasks),
	records(kernel.CustomFields), records(kernel.SavedInsights), records(kernel.Conversations), records(kernel.Formulas),
	records(kernel.CustomPages), records(kernel.Placements), records(kernel.Molecules), records(kernel.Artifacts),
	records(kernel.Workflows), records(kernel.WorkflowRuns),
}

// companions are the kinds of records that the app writes beside what somebody enters: the link between a payment and its
// bill, the payment of a debt, the balance of a day and what a workflow did.
var companions = []string{kernel.TxnLinks.Table(), kernel.DebtPayments.Table(), kernel.BalanceSnapshots.Table(), kernel.WorkflowRuns.Table()}

// madeBy returns what the person who made an entry changed. A companion counts only when nothing else changed, as when
// somebody links two payments, because then it is what the person did.
func madeBy(entry auditlog.Entry) []auditlog.RecordChange {
	companion := func(c auditlog.RecordChange) bool { return slices.Contains(companions, c.Table) }
	if own := slices.DeleteFunc(slices.Clone([]auditlog.RecordChange(entry.Changes)), companion); len(own) > 0 {
		return own
	}
	return entry.Changes
}

// own finds what people have entered since the sample was loaded and that is still there.
func own(r kernel.Reader) (Own, error) {
	history, err := kernel.List(r, kernel.History)
	if err != nil {
		return Own{}, err
	}
	slices.SortFunc(history, func(a, b auditlog.Entry) int {
		if a.Later(b) {
			return 1
		}
		return -1
	})
	trail := auditlog.NewTrail(history)
	out := Own{Unknown: true}
	type record struct{ table, id string }
	added, changed := make(map[record]bool), make(map[record]bool)
	for _, entry := range history {
		switch {
		case !trail.InForce(entry) || len(entry.Undoes) > 0:
			// What was taken back, and what was brought back by that, is as if nothing had been done.
		case entry.Command == loadSample || entry.Command == startOwn:
			// What was there before belongs to another household.
			clear(added)
			clear(changed)
			out.Unknown = entry.Command != loadSample
		case entry.Cause == "" && kernel.AccessOf(entry, kernel.Actor{}) != kernel.Automatic:
			for _, change := range madeBy(entry) {
				if change.Added() {
					added[record{change.Table, change.ID}] = true
				} else {
					changed[record{change.Table, change.ID}] = true
				}
			}
		}
	}
	mark := sha256.New()
	if len(added) > 0 || len(changed) > 0 {
		touched := make(map[string]bool)
		for rec := range added {
			touched[rec.table] = true
		}
		for rec := range changed {
			touched[rec.table] = true
		}
		for _, kind := range household {
			if !touched[kind.table] {
				continue
			}
			ids, err := kind.ids(r)
			if err != nil {
				return Own{}, err
			}
			for _, id := range ids {
				key := record{kind.table, id}
				switch {
				case added[key]:
					out.Added++
				case changed[key]:
					out.Changed++
				default:
					continue
				}
				// Quoted, so that no two lists of names read the same.
				fmt.Fprintf(mark, "%q %q %t\n", kind.table, id, added[key])
			}
		}
	}
	fmt.Fprint(mark, out.Unknown)
	out.Mark = hex.EncodeToString(mark.Sum(nil)[:16])
	return out, nil
}
