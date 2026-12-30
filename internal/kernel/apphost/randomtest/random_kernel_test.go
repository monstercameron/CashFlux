// SPDX-License-Identifier: MIT

package randomtest

import (
	"bytes"
	"context"
	"fmt"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"io"
	"math/rand/v2"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountedit"
	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/assistant"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/kernel/events"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/kernel/tasks"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/kernelread/aidesk"
	"github.com/monstercameron/CashFlux/internal/money"
)

type startMode string

const (
	startEmpty  startMode = "empty"
	startSample startMode = "sample"
	startRandom startMode = "random"
)

type randomConfig struct {
	modes          []startMode
	explicitSeeds  []uint64
	seedsPerMode   int
	steps          int
	baseSeed       uint64
	pagesEvery     int
	roundTripEvery int
	shrinkBudget   time.Duration
}

func loadRandomConfig() randomConfig {
	cfg := randomConfig{
		modes:          []startMode{startEmpty, startSample, startRandom},
		seedsPerMode:   1,
		steps:          80,
		baseSeed:       1,
		pagesEvery:     20,
		roundTripEvery: 40,
		shrinkBudget:   5 * time.Second,
	}
	if raw := strings.TrimSpace(os.Getenv("CASHFLUX_RANDOM_MODES")); raw != "" {
		var modes []startMode
		for _, part := range strings.Split(raw, ",") {
			switch m := startMode(strings.TrimSpace(part)); m {
			case startEmpty, startSample, startRandom:
				modes = append(modes, m)
			}
		}
		if len(modes) > 0 {
			cfg.modes = modes
		}
	}
	if raw := strings.TrimSpace(os.Getenv("CASHFLUX_RANDOM_EXPLICIT_SEEDS")); raw != "" {
		var seeds []uint64
		for _, part := range strings.Split(raw, ",") {
			if n, err := strconv.ParseUint(strings.TrimSpace(part), 10, 64); err == nil {
				seeds = append(seeds, n)
			}
		}
		if len(seeds) > 0 {
			cfg.explicitSeeds = seeds
		}
	}
	if v := envInt("CASHFLUX_RANDOM_SEEDS", 0); v > 0 {
		cfg.seedsPerMode = v
	}
	if v := envInt("CASHFLUX_RANDOM_STEPS", 0); v > 0 {
		cfg.steps = v
	}
	if v := envInt("CASHFLUX_RANDOM_BASE_SEED", 0); v > 0 {
		cfg.baseSeed = uint64(v)
	}
	if v := envInt("CASHFLUX_RANDOM_PAGES_EVERY", 0); v > 0 {
		cfg.pagesEvery = v
	}
	if v := envInt("CASHFLUX_RANDOM_ROUNDTRIP_EVERY", 0); v > 0 {
		cfg.roundTripEvery = v
	}
	if v := envInt("CASHFLUX_RANDOM_SHRINK_SECONDS", 0); v > 0 {
		cfg.shrinkBudget = time.Duration(v) * time.Second
	}
	return cfg
}

func envInt(key string, fallback int) int {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return fallback
	}
	return n
}

type failureReport struct {
	category string // "refused", "viewer", "undo", "balances", "conservation", "money-back", "pages", "save-load", "setup"
	step     int
	op       randomOp
	detail   string
}

func (f *failureReport) String() string {
	return fmt.Sprintf("[%s] at step %d (%s): %s", f.category, f.step, f.op, f.detail)
}

// viewerAllowedOps lists commands that viewers are explicitly permitted to run by contract.
var viewerAllowedOps = map[opKind]bool{
	opClockChange:     true,
	opReportsSaveView: true,
	opDashboardVisit:  true,
	opAssistantAsk:    true,
	opAssistantSend:   true,
}

// randomAIService is a deterministic in-memory aidesk.Service that proposes the tool calls configured
// on each opAssistantSend step so assistant writes are exercised and replayable.
type randomAIService struct {
	calls []aidesk.Call
}

func (*randomAIService) Connection(context.Context) (aidesk.Connection, error) {
	return aidesk.Connection{
		State:   assistant.Ready,
		Name:    "TestAI",
		Address: "https://ai.example",
		Model:   "small",
		Price:   &aidesk.Price{In: 1, Out: 1},
	}, nil
}

func (s *randomAIService) Ask(context.Context, aidesk.Talk, func(string)) (aidesk.Answer, error) {
	return aidesk.Answer{Text: "Proposed.", Calls: s.calls, Counted: true, In: 10, Out: 10}, nil
}

func (*randomAIService) Terms(context.Context, aidesk.Job) (aidesk.Terms, error) {
	return aidesk.Terms{Blocked: aidesk.BlockedOff}, nil
}

func (*randomAIService) Send(context.Context, aidesk.Job) (aidesk.Reply, error) {
	return aidesk.Reply{}, aidesk.ErrNotSent
}

// testSettingsHost provides an in-memory settings.Host so apphost wires host.Settings for real.
type testSettingsHost struct {
	settings.Host
}

func (*testSettingsHost) Service(context.Context) (settings.Service, error) {
	return settings.Service{}, nil
}

func (*testSettingsHost) SyncStatus(context.Context) (settings.SyncStatus, error) {
	return settings.SyncStatus{}, nil
}

func (*testSettingsHost) LockStatus(context.Context) (settings.LockStatus, error) {
	return settings.LockStatus{}, nil
}

func (*testSettingsHost) Books(context.Context) (settings.Books, error) {
	return settings.Books{}, nil
}

func (*testSettingsHost) Outside(context.Context) (settings.Permission, error) {
	return settings.PermissionRefused, nil
}

func (*testSettingsHost) Ask(context.Context, string) (string, error) {
	return "", nil
}

func (*testSettingsHost) Guard(settings.Guard) {}

func buildStartState(ctx context.Context, mode startMode, seed uint64) (*execState, error) {
	app, err := appstate.New(io.Discard, false)
	if err != nil {
		return nil, fmt.Errorf("new appstate: %w", err)
	}
	dev := new(household.Memory)
	ai := &randomAIService{}
	st := &execState{
		app:    app,
		device: dev,
		ai:     ai,
		now:    time.Date(2026, time.March, 28, 12, 0, 0, 0, time.UTC),
	}
	app.SetClock(st.clockNow)
	app.SetActiveRoleFunc(func() domain.MemberRole {
		if st.forceView {
			return domain.RoleViewer
		}
		return domain.RoleOwner
	})
	host, err := apphost.New(app, apphost.Options{Device: dev, Settings: &testSettingsHost{}, AI: ai})
	if err != nil {
		return nil, fmt.Errorf("new apphost: %w", err)
	}
	st.host = host

	switch mode {
	case startEmpty:
		// Leave empty.
	case startSample:
		if _, err := host.Setup.LoadSample(ctx); err != nil {
			return nil, fmt.Errorf("load sample: %w", err)
		}
		hh, err := host.Household.Page(ctx, household.View{})
		if err == nil {
			for _, p := range hh.People {
				if p.Role == domain.RoleOwner && st.ownerID == "" {
					st.ownerID = p.ID
				}
				if p.Role == domain.RoleViewer && st.viewerID == "" {
					st.viewerID = p.ID
				}
			}
		}
	case startRandom:
		if err := seedRandomHousehold(ctx, st, seed); err != nil {
			return nil, fmt.Errorf("seed random household: %w", err)
		}
	default:
		return nil, fmt.Errorf("unknown start mode %q", mode)
	}
	return st, nil
}

// seedRandomHousehold populates a rich multi-currency, multi-member household exclusively through
// real kernel commands so the starting state is valid and deterministically replayable from seed.
func seedRandomHousehold(ctx context.Context, st *execState, seed uint64) error {
	rng := rand.New(rand.NewPCG(seed^0x517cc1b727220a95, seed+0x9e3779b97f4a7c15))
	h := st.host
	today := st.today()

	// FX rates including 0-decimal JPY and multi-currency EUR/GBP/CAD; leave CHF without a rate.
	for _, pair := range [][2]string{{"EUR", "1.0837"}, {"GBP", "1.2715"}, {"JPY", "0.0067"}, {"CAD", "0.735"}} {
		if _, err := h.Settings.SetRate(ctx, settings.RateEdit{
			RateDraft: settings.RateDraft{Code: pair[0], Worth: pair[1], Day: today},
		}); err != nil {
			return fmt.Errorf("seed rate %s: %w", pair[0], err)
		}
	}

	// Members: owner, admin, and viewer!
	members := []struct {
		id, name string
		role     domain.MemberRole
	}{
		{"m-owner", "Alex", domain.RoleOwner},
		{"m-admin", "Blair", domain.RoleAdmin},
		{"m-viewer", "Casey", domain.RoleViewer},
	}
	for _, m := range members {
		if _, err := h.Household.AddPerson(ctx, household.PersonDraft{ID: m.id, Name: m.name, Role: m.role}); err != nil {
			return fmt.Errorf("seed member %s: %w", m.id, err)
		}
	}
	st.ownerID, st.viewerID = "m-owner", "m-viewer"
	_ = h.Household.Use(ctx, st.ownerID, "")

	// Categories: spending (root + subcategory) and income.
	if _, err := h.Categories.Add(ctx, categories.Draft{ID: "c-food", Name: "Food", Kind: categories.Spending}); err != nil {
		return err
	}
	if _, err := h.Categories.Add(ctx, categories.Draft{ID: "c-coffee", Name: "Coffee", Kind: categories.Spending, PartOfID: "c-food"}); err != nil {
		return err
	}
	if _, err := h.Categories.Add(ctx, categories.Draft{ID: "c-bills", Name: "Bills", Kind: categories.Spending}); err != nil {
		return err
	}
	if _, err := h.Categories.Add(ctx, categories.Draft{ID: "c-salary", Name: "Salary", Kind: categories.Income}); err != nil {
		return err
	}

	// Accounts across kinds and currencies (USD, EUR, JPY [0-dec], KWD [3-dec], CHF [no rate]).
	acctSpecs := []struct {
		id, name, cur, owner string
		kind                 domain.AccountType
		owed                 bool
	}{
		{"a-chk-usd", "Checking USD", "USD", domain.GroupOwnerID, domain.TypeChecking, false},
		{"a-sav-eur", "Savings EUR", "EUR", "m-owner", domain.TypeSavings, false},
		{"a-cash-jpy", "Tokyo Cash", "JPY", "m-admin", domain.TypeCash, false},
		{"a-card-usd", "Card USD", "USD", domain.GroupOwnerID, domain.TypeCreditCard, true},
		{"a-loan-usd", "Auto Loan", "USD", "m-owner", domain.TypeLoan, true},
		{"a-inv-usd", "Brokerage", "USD", domain.GroupOwnerID, domain.TypeInvestment, false},
		{"a-chk-chf", "Swiss Acct", "CHF", "m-admin", domain.TypeChecking, false},
	}
	for _, spec := range acctSpecs {
		isDebt := spec.kind == domain.TypeCreditCard || spec.kind == domain.TypeLoan
		bal := randomAmountFor(rng, spec.cur, 4000)
		if spec.kind == domain.TypeChecking && spec.cur == "USD" {
			bal = clampMinor(5000_00 + int64(rng.IntN(3000_00)))
		}
		draft := accounts.Draft{
			ID: spec.id,
			Details: accountedit.Details{
				Name:         spec.name,
				Type:         spec.kind,
				OwnerID:      spec.owner,
				Currency:     spec.cur,
				CountsAsDebt: isDebt,
			},
			Start: &accounts.Start{Amount: money.New(bal, spec.cur), Owed: spec.owed},
		}
		if isDebt {
			apr := 8.5
			draft.APR = &apr
			draft.DueDay = 15
			draft.MinPayment = money.New(max(bal/20, 2500), spec.cur)
			if spec.kind == domain.TypeCreditCard {
				draft.CreditLimit = money.New(max(bal*2, 10000_00), spec.cur)
			}
		}
		if _, err := h.Accounts.Add(ctx, draft); err != nil {
			return fmt.Errorf("seed account %s: %w", spec.id, err)
		}
	}

	// Seed a few initial transactions (including JPY and income).
	for i := range 6 {
		spec := acctSpecs[i%4]
		amt := money.New(randomAmountFor(rng, spec.cur, 200), spec.cur)
		comesIn := i == 0
		catID := "c-food"
		if comesIn {
			catID = "c-salary"
			amt = money.New(randomAmountFor(rng, spec.cur, 2500), spec.cur)
		}
		if _, err := h.Transactions.Add(ctx, transactions.Draft{
			ID:         fmt.Sprintf("seed-tx-%d", i),
			Amount:     &amt,
			ComesIn:    comesIn,
			Payee:      fmt.Sprintf("Merchant %d", i),
			CategoryID: catID,
			AccountID:  spec.id,
			Day:        today.AddDate(0, 0, -rng.IntN(20)),
		}); err != nil {
			return fmt.Errorf("seed txn %d: %w", i, err)
		}
	}

	// Seed one budget, one goal, one recurring bill, one task, one event.
	if _, err := h.Budgets.Add(ctx, budgets.Draft{
		ID: "seed-bud", Name: "Food Budget", OwnerID: budgets.Shared,
		CategoryIDs: []string{"c-food"}, Period: budgets.Monthly,
		Amount: money.New(800_00, "USD"), Day: today, CarryOver: true,
	}); err != nil {
		return err
	}
	target := money.New(3000_00, "USD")
	if _, err := h.Goals.Add(ctx, goals.Draft{
		ID: "seed-goal", Name: "Rainy Day", Measure: goals.Money, Currency: "USD",
		Target: &target, Day: today.AddDate(0, 6, 0), AccountID: "a-chk-usd", OwnerID: goals.Shared,
	}); err != nil {
		return err
	}
	if _, err := h.Recurring.Add(ctx, recurring.Draft{
		ID: "seed-bill", Name: "Internet", Amount: money.New(-75_00, "USD"),
		Cadence: domain.CadenceMonthly, NextDue: today.AddDate(0, 0, 2),
		AccountID: "a-chk-usd", CategoryID: "c-bills", PostsItself: true,
	}); err != nil {
		return err
	}
	if _, err := h.Tasks.Add(ctx, tasks.Draft{
		ID: "seed-task", Fields: tasks.Fields{Title: "Review bills", Due: today.AddDate(0, 0, 1), Priority: tasks.Medium},
	}); err != nil {
		return err
	}
	planned := money.New(500_00, "USD")
	if _, err := h.Events.Add(ctx, events.Draft{
		ID: "seed-event", Name: "Weekend Trip", FirstDay: today.AddDate(0, 0, -3), LastDay: today.AddDate(0, 0, 2), Planned: &planned,
	}); err != nil {
		return err
	}
	return nil
}

type opStat struct {
	attempted int
	accepted  int
	refused   int
	skipped   int
	lastErr   string
}

type seedSummary struct {
	mode    startMode
	seed    uint64
	planned int
	reached int
	passed  bool
	reason  string
}

// execAndVerifyStep runs one op and enforces every invariant immediately after it.
func execAndVerifyStep(
	ctx context.Context,
	st *execState,
	op randomOp,
	stepIdx int,
	checkPages bool,
	checkRoundTrip bool,
	stats map[opKind]*opStat,
) *failureReport {
	cursorBefore, err := st.app.Store().ChangeCursor()
	if err != nil {
		return &failureReport{category: "setup", step: stepIdx, op: op, detail: fmt.Sprintf("cursor before: %v", err)}
	}
	dumpBeforeAll, err := dumpStorage(ctx, st.app, true)
	if err != nil {
		return &failureReport{category: "setup", step: stepIdx, op: op, detail: fmt.Sprintf("dump before (all): %v", err)}
	}
	dumpBeforeNoAudit, err := dumpStorage(ctx, st.app, false)
	if err != nil {
		return &failureReport{category: "setup", step: stepIdx, op: op, detail: fmt.Sprintf("dump before (no audit): %v", err)}
	}
	balBefore, _, err := snapshotAccountBalances(ctx, st.host.Kernel, st.today())
	if err != nil {
		return &failureReport{category: "setup", step: stepIdx, op: op, detail: fmt.Sprintf("balances before: %v", err)}
	}

	out := st.execOp(ctx, op)
	if stats != nil {
		rec := stats[op.kind]
		if rec == nil {
			rec = &opStat{}
			stats[op.kind] = rec
		}
		rec.attempted++
		switch {
		case out.skip:
			rec.skipped++
		case out.err != nil:
			rec.refused++
			rec.lastErr = out.err.Error()
		default:
			rec.accepted++
		}
	}
	if out.skip {
		return nil
	}

	// 1. Viewer permission check: a viewer must never mutate records on edit-protected commands.
	// Undoing an EditOwn command (reports.saveView, dashboard.visit, assistant.ask) inherits EditOwn per kernel/undo.go.
	viewerUndoAllowed := out.wasUndo && (out.undoneCommand == "reports.saveView" || out.undoneCommand == "dashboard.visit" || out.undoneCommand == "assistant.ask")
	if op.asViewer && out.err == nil && out.receipt.Changed() && !viewerAllowedOps[op.kind] && !viewerUndoAllowed {
		return &failureReport{
			category: "viewer",
			step:     stepIdx,
			op:       op,
			detail:   fmt.Sprintf("viewer command %q succeeded and changed %d records", out.receipt.Command, len(out.receipt.Changes)),
		}
	}

	// 2. Refused command check: ANY command that returns an error MUST leave storage and
	// ChangeCursor completely unchanged (byte-for-byte, including audit_log!).
	if out.err != nil {
		cursorAfter, err := st.app.Store().ChangeCursor()
		if err != nil {
			return &failureReport{category: "refused", step: stepIdx, op: op, detail: fmt.Sprintf("cursor after refused: %v", err)}
		}
		if cursorAfter != cursorBefore {
			return &failureReport{
				category: "refused",
				step:     stepIdx,
				op:       op,
				detail:   fmt.Sprintf("refused command (%v) advanced ChangeCursor from %d to %d", out.err, cursorBefore, cursorAfter),
			}
		}
		dumpAfterAll, err := dumpStorage(ctx, st.app, true)
		if err != nil {
			return &failureReport{category: "refused", step: stepIdx, op: op, detail: fmt.Sprintf("dump after refused: %v", err)}
		}
		if !bytes.Equal(dumpBeforeAll.raw, dumpAfterAll.raw) {
			return &failureReport{
				category: "refused",
				step:     stepIdx,
				op:       op,
				detail:   fmt.Sprintf("refused command (%v) modified storage:\n%s", out.err, diffStorage(dumpBeforeAll, dumpAfterAll)),
			}
		}
		return nil
	}

	if op.kind == opWorkflowRunDue {
		st.workflowMarksDirty = true
	}

	// 3. Undo byte-for-byte restoration check.
	if out.wasUndo {
		dumpAfterNoAudit, err := dumpStorage(ctx, st.app, false)
		if err != nil {
			return &failureReport{category: "undo", step: stepIdx, op: op, detail: fmt.Sprintf("dump after undo: %v", err)}
		}
		wantDump, gotDump := out.undoneBefore, dumpAfterNoAudit
		if out.undoneCommand == "workflows.run-due" || st.workflowMarksDirty {
			wantDump = withoutWorkflowRunMarks(wantDump)
			gotDump = withoutWorkflowRunMarks(gotDump)
		}
		if !bytes.Equal(wantDump.raw, gotDump.raw) {
			return &failureReport{
				category: "undo",
				step:     stepIdx,
				op:       op,
				detail:   fmt.Sprintf("Undo of %s did not restore storage byte-for-byte:\n%s", out.undoneLabel, diffStorage(wantDump, gotDump)),
			}
		}
	} else if out.receipt.Changed() && !out.receipt.OnlyNow && out.receipt.Final == "" {
		st.undoStack = append(st.undoStack, undoRecord{
			receipt:      out.receipt,
			beforeDump:   dumpBeforeNoAudit,
			commandLabel: op.String(),
		})
		if out.receipt.EntryID != "" {
			st.lastEntry = out.receipt.EntryID
		}
	}

	// 4. Account balances & transfer cancellation check (every step).
	if err := checkBalancesAndTransfers(ctx, st.host, st.today()); err != nil {
		return &failureReport{category: "balances", step: stepIdx, op: op, detail: err.Error()}
	}

	// 5. Money conservation check (every step).
	balAfter, _, err := snapshotAccountBalances(ctx, st.host.Kernel, st.today())
	if err != nil {
		return &failureReport{category: "conservation", step: stepIdx, op: op, detail: fmt.Sprintf("balances after: %v", err)}
	}
	if err := checkMoneyConservation(balBefore, balAfter, out.expect, out.receipt, out.fromAcct, out.toAcct, out.explicitFee); err != nil {
		return &failureReport{category: "conservation", step: stepIdx, op: op, detail: err.Error()}
	}

	// No payment is money back under a category for income (every step).
	if err := checkMoneyBack(ctx, st.host.Kernel); err != nil {
		return &failureReport{category: "money-back", step: stepIdx, op: op, detail: err.Error()}
	}

	// 6. Cross-page agreement check.
	if checkPages {
		if err := checkCrossPageAgreement(ctx, st.host, st.today()); err != nil {
			return &failureReport{category: "pages", step: stepIdx, op: op, detail: err.Error()}
		}
	}

	// 7. Save & load round-trip check.
	if checkRoundTrip {
		if err := checkSaveLoadRoundTrip(ctx, st.app, st.host, st.clockNow); err != nil {
			return &failureReport{category: "save-load", step: stepIdx, op: op, detail: err.Error()}
		}
	}

	return nil
}

// replayOps executes a fixed op list from scratch on a fresh (mode, seed) starting household.
// When targetCategory is non-empty, the expensive checks ("pages" / "save-load") are run at the
// final step so shrinking is both fast and faithful.
func replayOps(ctx context.Context, mode startMode, seed uint64, ops []randomOp, targetCategory string) *failureReport {
	st, err := buildStartState(ctx, mode, seed)
	if err != nil {
		return &failureReport{category: "setup", detail: err.Error()}
	}
	for i, op := range ops {
		isLast := i == len(ops)-1
		checkPages := isLast && (targetCategory == "" || targetCategory == "pages")
		checkRT := isLast && (targetCategory == "" || targetCategory == "save-load")
		if fail := execAndVerifyStep(ctx, st, op, i+1, checkPages, checkRT, nil); fail != nil {
			return fail
		}
	}
	return nil
}

// shrinkFailure uses delta-debugging (ddmin) + single-step deletion to find the shortest
// subsequence of ops that still reproduces a failure on the same (mode, seed) start state.
func shrinkFailure(ctx context.Context, mode startMode, seed uint64, ops []randomOp, orig *failureReport, budget time.Duration) ([]randomOp, *failureReport) {
	deadline := time.Now().Add(budget)
	bestOps := append([]randomOp(nil), ops...)
	bestFail := orig

	stillFails := func(cand []randomOp) *failureReport {
		if len(cand) == 0 || time.Now().After(deadline) {
			return nil
		}
		f := replayOps(ctx, mode, seed, cand, orig.category)
		if f != nil && f.category == orig.category {
			return f
		}
		return nil
	}

	// 1. Classic ddmin chunk removal.
	n := 2
	for len(bestOps) >= 2 && time.Now().Before(deadline) {
		chunkSize := max(len(bestOps)/n, 1)
		reduced := false
		for start := 0; start < len(bestOps); start += chunkSize {
			if time.Now().After(deadline) {
				break
			}
			end := min(start+chunkSize, len(bestOps))
			cand := make([]randomOp, 0, len(bestOps)-(end-start))
			cand = append(cand, bestOps[:start]...)
			cand = append(cand, bestOps[end:]...)
			if f := stillFails(cand); f != nil {
				bestOps = cand
				bestFail = f
				n = max(n-1, 2)
				reduced = true
				break
			}
		}
		if !reduced {
			if n >= len(bestOps) {
				break
			}
			n = min(n*2, len(bestOps))
		}
	}

	// 2. Fixed-point single-step deletion pass from front to back.
	for time.Now().Before(deadline) {
		removed := false
		for i := 0; i < len(bestOps); i++ {
			if time.Now().After(deadline) {
				break
			}
			cand := make([]randomOp, 0, len(bestOps)-1)
			cand = append(cand, bestOps[:i]...)
			cand = append(cand, bestOps[i+1:]...)
			if f := stillFails(cand); f != nil {
				bestOps = cand
				bestFail = f
				removed = true
				break
			}
		}
		if !removed {
			break
		}
	}
	return bestOps, bestFail
}

func formatFailure(mode startMode, seed uint64, origLen int, minOps []randomOp, fail *failureReport) string {
	var b strings.Builder
	fmt.Fprintf(&b, "WHOLE-KERNEL RANDOM TEST FAILURE\n")
	fmt.Fprintf(&b, "  start mode: %s\n", mode)
	fmt.Fprintf(&b, "  seed:       %d\n", seed)
	fmt.Fprintf(&b, "  steps:      %d -> minimized to %d\n", origLen, len(minOps))
	fmt.Fprintf(&b, "  failure:    %s\n", fail)
	fmt.Fprintf(&b, "  shortest failing command list:\n")
	for i, op := range minOps {
		fmt.Fprintf(&b, "    %d. %s\n", i+1, op)
	}
	return b.String()
}

// TestWholeKernelRandom drives the entire CashFlux kernel through apphost starting from an empty,
// the sample, and a random household, executing mixed commands across all areas with Undo, viewer
// refusals, multi-currency (including 0-decimal JPY/KRW and 3-decimal KWD), month/year ends, and
// clock changes.
//
// In default CI mode it completes well under 30 seconds. For nightly heavy runs on port/heavy, set
// CASHFLUX_RANDOM_SEEDS and CASHFLUX_RANDOM_STEPS (e.g., 20 seeds x 2000 steps).
func TestWholeKernelRandom(t *testing.T) {
	cfg := loadRandomConfig()
	ctx := t.Context()

	opStats := make(map[opKind]*opStat, len(allOpKinds))
	for _, k := range allOpKinds {
		opStats[k] = &opStat{}
	}
	var summaries []seedSummary

	seeds := cfg.explicitSeeds
	if len(seeds) == 0 {
		seeds = make([]uint64, cfg.seedsPerMode)
		for i := range cfg.seedsPerMode {
			seeds[i] = cfg.baseSeed + uint64(i)
		}
	}
	for _, mode := range cfg.modes {
		mode := mode
		t.Run(string(mode), func(t *testing.T) {
			for _, seed := range seeds {
				seed := seed
				t.Run(fmt.Sprintf("seed_%d", seed), func(t *testing.T) {
					sum := seedSummary{mode: mode, seed: seed, planned: cfg.steps}
					defer func() {
						summaries = append(summaries, sum)
					}()

					st, err := buildStartState(ctx, mode, seed)
					if err != nil {
						sum.reason = fmt.Sprintf("build start state: %v", err)
						t.Fatalf("mode=%s seed=%d: build start state: %v", mode, seed, err)
					}
					// Sanity-check initial state before running random commands.
					if err := checkBalancesAndTransfers(ctx, st.host, st.today()); err != nil {
						sum.reason = fmt.Sprintf("initial balances/transfers: %v", err)
						t.Fatalf("mode=%s seed=%d: initial balances/transfers invalid: %v", mode, seed, err)
					}

					rng := rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15))
					history := make([]randomOp, 0, cfg.steps)
					kindCounts := map[opKind]int{}
					var undoChecks, refusedChecks, viewerChecks, pageChecks, rtChecks int

					for step := 1; step <= cfg.steps; step++ {
						op := st.nextRandomOp(ctx, rng)
						history = append(history, op)
						kindCounts[op.kind]++

						isLast := step == cfg.steps
						doPages := isLast || step%cfg.pagesEvery == 0 || op.kind == opClockChange || op.kind == opSetBaseCurrency
						doRT := isLast || step%cfg.roundTripEvery == 0

						if op.kind == opUndo {
							undoChecks++
						}
						if op.asViewer {
							viewerChecks++
						}
						if op.invalid || op.stale {
							refusedChecks++
						}
						if doPages {
							pageChecks++
						}
						if doRT {
							rtChecks++
						}

						if fail := execAndVerifyStep(ctx, st, op, step, doPages, doRT, opStats); fail != nil {
							sum.reached = step
							minOps, minFail := shrinkFailure(ctx, mode, seed, history, fail, cfg.shrinkBudget)
							sum.reason = minFail.String()
							t.Fatal(formatFailure(mode, seed, len(history), minOps, minFail))
						}
						sum.reached = step
					}

					sum.passed = true
					t.Logf("mode=%s seed=%d: %d steps passed (%d distinct ops, %d undo, %d viewer, %d invalid/stale, %d cross-page, %d save/load)",
						mode, seed, cfg.steps, len(kindCounts), undoChecks, viewerChecks, refusedChecks, pageChecks, rtChecks)
				})
			}
		})
	}

	var sb strings.Builder
	fmt.Fprintf(&sb, "\nSWEEP_SUMMARY (households=%d):\n", len(summaries))
	totalPlanned, totalReached, passedCount := 0, 0, 0
	for _, s := range summaries {
		totalPlanned += s.planned
		totalReached += s.reached
		status := "STOPPED"
		if s.passed {
			status = "PASSED"
			passedCount++
		}
		fmt.Fprintf(&sb, "  SWEEP_ROW mode=%-6s seed=%d planned=%d reached=%d status=%-7s reason=%s\n",
			s.mode, s.seed, s.planned, s.reached, status, s.reason)
	}
	fmt.Fprintf(&sb, "  SWEEP_TOTAL passed=%d/%d steps_reached=%d/%d\n", passedCount, len(summaries), totalReached, totalPlanned)

	acceptedOps := 0
	var neverAccepted []string
	var acceptedSummary []string
	for _, k := range allOpKinds {
		st := opStats[k]
		if st.accepted > 0 {
			acceptedOps++
			acceptedSummary = append(acceptedSummary, fmt.Sprintf("%s=%d/%d", k, st.accepted, st.attempted))
		} else {
			neverAccepted = append(neverAccepted, fmt.Sprintf("  NEVER_ACCEPTED %-30s attempted=%d refused=%d skipped=%d lastErr=%q",
				k, st.attempted, st.refused, st.skipped, st.lastErr))
		}
	}
	fmt.Fprintf(&sb, "OP_COVERAGE accepted=%d/%d\n", acceptedOps, len(allOpKinds))
	for _, line := range neverAccepted {
		fmt.Fprintf(&sb, "%s\n", line)
	}
	fmt.Fprintf(&sb, "ACCEPTED_COUNTS %s\n", strings.Join(acceptedSummary, " "))
	t.Log(sb.String())
}
