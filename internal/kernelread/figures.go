// SPDX-License-Identifier: MIT

package kernelread

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/billsched"
	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/engineenv"
	"github.com/monstercameron/CashFlux/internal/figures"
	"github.com/monstercameron/CashFlux/internal/goalplan"
	"github.com/monstercameron/CashFlux/internal/goals"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/smart"
	"github.com/monstercameron/CashFlux/internal/smartai"
	"github.com/monstercameron/CashFlux/internal/smartengine"
)

// Where the pages keep what figures refer to.
const (
	poolsKey      = "cashflux:invest:pools"
	allocationKey = "cashflux:allocate:config"
	planningKey   = "cashflux:planning:config"
	smartKey      = "cashflux:smart-settings"
)

// Figures works out every figure a formula can name, for the whole household or for one member and
// what everybody shares. Studio, the pages people make, notes and conditions all use it, so that a
// formula means the same wherever it stands.
func Figures(r kernel.Reader, window figures.Window, memberID string) (*figures.Household, error) {
	records, err := Records(r, window.Today)
	if err != nil {
		return nil, err
	}
	if memberID == "" {
		return figures.Of(records, window)
	}
	if _, err := kernel.Require(r, kernel.Members, memberID); err != nil {
		return nil, err
	}
	return figures.OfMember(records, window, memberID)
}

// Records loads everything figures are worked out from, on a day.
func Records(r kernel.Reader, now time.Time) (figures.Records, error) {
	out, _, _, err := RecordsWithOwn(r, now)
	return out, err
}

// RecordsWithOwn is Records plus the built-in figure descriptions and parsed custom figures, so
// callers like studio do not compute figures.Described and OwnFigures a second time.
func RecordsWithOwn(r kernel.Reader, now time.Time) (figures.Records, map[string]figures.About, []OwnFigure, error) {
	var out figures.Records
	household, err := kernel.Settings(r)
	if err != nil {
		return out, nil, nil, err
	}
	p, err := Preferences(r)
	if err != nil {
		return out, nil, nil, err
	}
	start, end := dateutil.MonthRange(now)
	data := engineenv.Data{Now: now, HouseholdMethod: budgeting.ParseMethodology(household.BudgetMethodology), Rates: Rates(household), PeriodStart: start, PeriodEnd: end, IdleBenchmarkAPRPercent: p.IdleCashBenchmarkAPR}.WithPreferences(p)
	if data.Everyday, err = FlexPlan(r, household); err != nil {
		return out, nil, nil, err
	}
	debts, err := ReadDebts(r, now)
	if err != nil {
		return out, nil, nil, err
	}
	if err := kernel.Turn(r); err != nil {
		return out, nil, nil, err
	}
	payable := debts.Payable()
	_, data.Accounts, data.Recurring, data.Transactions = debts.SharedLists()
	var groups []domain.AccountGroup
	var events []domain.Event
	for _, load := range []func() error{
		into(r, kernel.Members, &data.Members),
		into(r, kernel.Budgets, &data.Budgets),
		into(r, kernel.Goals, &data.Goals),
		into(r, kernel.Earmarks, &data.Earmarks),
		into(r, kernel.Tasks, &data.Tasks),
		into(r, kernel.Categories, &data.Categories),
		into(r, kernel.PayeeAliases, &data.PayeeAliases),
		into(r, kernel.CustomFields, &data.CustomDefs),
		into(r, kernel.Molecules, &data.Molecules),
		into(r, kernel.Plans, &data.Plans),
		into(r, kernel.AccountGroups, &groups),
		into(r, kernel.Events, &events),
		into(r, kernel.TxnLinks, &out.Links),
	} {
		if err := load(); err != nil {
			return out, nil, nil, err
		}
	}
	if data.Goals, err = goals.Effective(data.Goals, data.Transactions, data.Accounts, data.Rates, dateutil.CalendarDayUTC(now)); err != nil {
		return out, nil, nil, err
	}
	if data.Goals, err = goalplan.WithDebts(data.Goals, data.Accounts, nil, data.Transactions, data.Rates, now); err != nil {
		return out, nil, nil, err
	}
	data.Settled, data.Rest, data.Behind = payable.Settled, payable.Rest, payable.Behind
	data.Dealt, data.Refunds = payable.Dealt, payable.Refunds
	if data.Keep, err = AmountToKeep(r, data.Rates); err != nil {
		return out, nil, nil, err
	}
	if err := configured(r, &data, p.PayCycleAnchor); err != nil {
		return out, nil, nil, err
	}
	for _, group := range groups {
		data.Groups = append(data.Groups, engineenv.AccountGroupDef{Name: group.Name, VarName: group.VarName, AccountIDs: group.AccountIDs})
	}
	for _, event := range events {
		data.Events = append(data.Events, engineenv.EventDef{Name: event.Name, TxnIDs: tagged(out.Links, event.ID)})
	}
	data.Ledger = budgeting.WithAccountOwners(budgeting.NewNettedLedgerAsOf(data.Transactions, now, out.Links), data.Accounts)
	out.Data = data
	if err := kernel.Turn(r); err != nil {
		return out, nil, nil, err
	}
	builtIn := figures.Described(data)
	own, err := OwnFigures(r, builtIn)
	for _, figure := range own {
		out.Own = append(out.Own, figures.Definition{Name: figure.Name, Formula: figure.Formula})
	}
	return out, builtIn, own, err
}

// flowOnlyNames are the built-in figures computed directly from lookback.Book flows (plus the
// built-in formulas that depend solely on them), without requiring ReadDebts, budgets, goals, bills,
// or NettedLedger.
var flowOnlyNames = map[string]bool{
	"income":                  true,
	"expense":                 true,
	"income_count":            true,
	"expense_count":           true,
	"report_prev_income":      true,
	"report_prev_spend":       true,
	"month":                   true,
	"cashflow_net":            true,
	"savings_rate":            true,
	"report_prev_net":         true,
	"report_income_delta_pct": true,
	"report_spend_delta_pct":  true,
}

// IsFlowFormula reports whether expr parses cleanly and references only built-in flow figures
// that none of the household's custom molecules override.
func IsFlowFormula(expr string, molecules []domain.Molecule) bool {
	if strings.TrimSpace(expr) == "" {
		return false
	}
	parsed, err := figures.Read(expr)
	if err != nil {
		return false
	}
	names := parsed.Names()
	for _, name := range names {
		if !flowOnlyNames[name] {
			return false
		}
	}
	for _, m := range molecules {
		if flowOnlyNames[m.Name] {
			return false
		}
	}
	return true
}

// FlowRecords loads the minimal records needed to evaluate pure-flow formulas via figures.Of /
// figures.OfMember, skipping ReadDebts, goal plans, bill schedules, and NettedLedger. It returns
// ok=false if any expression references a non-flow figure or a custom molecule overrides a flow name.
func FlowRecords(r kernel.Reader, now time.Time, exprs ...string) (records figures.Records, ok bool, err error) {
	if len(exprs) == 0 {
		return records, false, nil
	}
	molecules, err := kernel.List(r, kernel.Molecules)
	if err != nil {
		return records, false, err
	}
	for _, expr := range exprs {
		if !IsFlowFormula(expr, molecules) {
			return records, false, nil
		}
	}
	household, err := kernel.Settings(r)
	if err != nil {
		return records, false, err
	}
	start, end := dateutil.MonthRange(now)
	records.Data = engineenv.Data{
		Now:             now,
		HouseholdMethod: budgeting.ParseMethodology(household.BudgetMethodology),
		Rates:           Rates(household),
		PeriodStart:     start,
		PeriodEnd:       end,
	}
	if records.Data.Everyday, err = FlexPlan(r, household); err != nil {
		return records, false, err
	}
	if records.Data.Accounts, err = kernel.List(r, kernel.Accounts); err != nil {
		return records, false, err
	}
	if records.Data.Transactions, err = kernel.List(r, kernel.Transactions); err != nil {
		return records, false, err
	}
	if records.Links, err = kernel.List(r, kernel.TxnLinks); err != nil {
		return records, false, err
	}
	return records, true, nil
}

// tagged returns the transactions of an event, each once.
func tagged(links []domain.TxnLink, eventID string) []string {
	var ids []string
	for _, link := range links {
		if link.Kind == domain.TxnLinkEventTxn && link.EventID == eventID && link.Primary() != "" {
			ids = append(ids, link.Primary())
		}
	}
	slices.Sort(ids)
	return slices.Compact(ids)
}

// configured adds what people have set on the pages for investments, allocation, planning, bills and
// the smart features. What cannot be read is an error, because a condition that compares with a
// setting would otherwise compare with 0.
func configured(r kernel.Reader, data *engineenv.Data, payCycle string) error {
	var pools []struct {
		Name       string   `json:"name"`
		AccountIDs []string `json:"accountIds"`
	}
	allocation := struct{ AmountMinor, ReserveMinor, MaxPerMinor int64 }{}
	planning := struct{ RunwayDays, ForecastMonths int }{}
	counted := smart.Settings{}
	for _, one := range []struct {
		space kernel.Keyspace
		key   string
		to    any
	}{
		{kernel.Values, poolsKey, &pools}, {kernel.Values, allocationKey, &allocation},
		{kernel.Values, planningKey, &planning}, {kernel.SettingValues, smartKey, &counted},
	} {
		if err := decodeValue(r, one.space, one.key, one.to); err != nil {
			return err
		}
	}
	for _, pool := range pools {
		data.Pools = append(data.Pools, engineenv.PoolDef{Name: pool.Name, AccountIDs: pool.AccountIDs})
	}
	data.Alloc = engineenv.AllocData{AmountMinor: max(allocation.AmountMinor, 0), ReserveMinor: max(allocation.ReserveMinor, 0), MaxPerMinor: max(allocation.MaxPerMinor, 0)}
	data.Planning = engineenv.PlanningData{
		RunwayDays: orStandard(planning.RunwayDays, 60), ForecastMonths: orStandard(planning.ForecastMonths, 12),
	}
	for _, code := range smart.Migrate(counted).EnabledCodes() {
		switch {
		case smartengine.HasEngine(code):
			data.Smart.FreeOn++
		case smartai.Implemented(code):
			data.Smart.AIOn++
		}
	}
	return billPlan(r, data, payCycle)
}

// orStandard returns the number that was set, or the standard one.
func orStandard(set, standard int) int {
	if set <= 0 {
		return standard
	}
	return set
}

// billPlan adds the paydays and what comes in on each.
func billPlan(r kernel.Reader, data *engineenv.Data, payCycle string) error {
	raw, _, err := kernel.Value(r, kernel.Values, bills.PlanKey)
	if err != nil {
		return err
	}
	plan, err := bills.ParsePlan(raw)
	if err != nil {
		return err
	}
	data.BillsSmart = engineenv.BillsSmartData{MinKeepMinor: plan.MinKeepMinor}
	anchor, err := time.Parse(time.DateOnly, payCycle)
	if err != nil {
		return nil // Nobody has said when payday is.
	}
	data.BillsSmart.Paydays = billsched.Paydays(anchor, plan.PayFrequency, data.Now, engineenv.BillsSmartHorizonDays)
	data.BillsSmart.IncomePerPayday, err = billsched.IncomePerPayday(data.Recurring, data.Rates, plan.PayFrequency)
	data.BillsSmart.Unavailable = err != nil
	return nil
}

// decodeValue reads a stored setting. One that was never set leaves to as it is.
func decodeValue(r kernel.Reader, space kernel.Keyspace, key string, to any) error {
	raw, _, err := kernel.Value(r, space, key)
	if err != nil || strings.TrimSpace(raw) == "" {
		return err
	}
	if err := json.Unmarshal([]byte(raw), to); err != nil {
		return fmt.Errorf("read %s: %w", key, err)
	}
	return nil
}
