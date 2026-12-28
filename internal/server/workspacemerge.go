// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/datasetmerge"
)

// Merging two workspaces (TODOS.md C695).
//
// Replace is the right operation when one copy is simply the correct one.
// Merge is the right one when both copies contain real work — which is the
// situation people actually end up in, because the duplicate account is usually
// created partway through a week and both sides get used before anybody
// notices. Without it, the only offered repair asks the user to decide which
// half of their records to throw away.

// PreviewMerge computes what a merge would actually do, by performing it and
// discarding the result.
//
// It does not estimate. A preview that guessed at the counts would be
// describing a different operation than the one about to run, and the whole
// point of previewing a merge is that nobody can hold two households' records
// in their head well enough to predict the overlap.
func (s *Store) PreviewMerge(sourceUserID, sourceWorkspaceID, targetUserID, targetWorkspaceID string, policy datasetmerge.Policy) (MigrationPreview, error) {
	return s.previewMerge(sourceUserID, sourceWorkspaceID, targetUserID, targetWorkspaceID, policy, false)
}

func (s *Store) previewMerge(sourceUserID, sourceWorkspaceID, targetUserID, targetWorkspaceID string, policy datasetmerge.Policy, blind bool) (MigrationPreview, error) {
	out, target, source, err := s.migrationEnds(MigrateMerge, sourceUserID, sourceWorkspaceID, targetUserID, targetWorkspaceID)
	if err != nil || out.Blocked {
		return out, err
	}
	if blind {
		out.WorkspaceName = ""
	}
	if sealed, err := s.anySealedWorkspace(out.SourceUserID, out.WorkspaceID, out.TargetUserID, out.TargetWorkspac); err != nil {
		return MigrationPreview{}, err
	} else if sealed {
		return blockPreview(out, ErrMigrationSealedUnsupported.Error()), nil
	}
	if len(source) == 0 {
		return blockPreview(out, "the source workspace has no snapshot — there is nothing to merge in"), nil
	}
	if len(target) == 0 {
		// Merging into an empty target is a copy, and saying so is more useful
		// than reporting a merge that turns out to add everything.
		out.Warnings = append(out.Warnings, "the target workspace is empty — this merge copies the source's records in wholesale")
		target = []byte("{}")
	}
	_, report, err := datasetmerge.Merge(target, source, policy)
	if err != nil {
		return blockPreview(out, err.Error()), nil
	}
	out.Merge = &report
	out.Warnings = append(out.Warnings, mergeWarnings(report)...)
	return out, nil
}

// mergeWarnings says what somebody has to know about a merge, before it and in its receipt.
func mergeWarnings(report datasetmerge.Report) []string {
	var out []string
	if report.Conflicts > 0 {
		out = append(out, fmt.Sprintf(
			"%d record(s) of the source have an id that something else has in the target; both are kept, and those of the source get a new id",
			report.Conflicts))
	}
	out = append(out, notTakenWarnings(report.NotTaken)...)
	if report.MainCurrency != "" {
		out = append(out, fmt.Sprintf(
			"the source counts in %s and the target does not: every amount keeps its currency, plans and goals are converted, "+
				"and numbers in formulas and conditions of the source stay as they are, so somebody should look at them", report.MainCurrency))
	}
	if len(report.WithoutRate) > 0 {
		out = append(out, fmt.Sprintf(
			"the target has no exchange rate for %s, so its totals leave out what is in there until it has one", strings.Join(report.WithoutRate, ", ")))
	}
	for _, name := range report.UnmergeableCollections {
		out = append(out, fmt.Sprintf(
			"this version does not know %q, so what the source has there is not merged", name))
	}
	return out
}

// stopsWith says what stops because the target keeps its own settings, and where it can be set up again.
var stopsWith = map[datasetmerge.Setting]string{
	datasetmerge.MonthlyRoundUp:   "the monthly round-up of the source stops; to go on with it, set up “Round up and save” in the target under Studio, Workflows",
	datasetmerge.MonthlySpare:     "the monthly move of spare money of the source stops; to go on with it, set up “Move spare money” in the target under Studio, Workflows",
	datasetmerge.GoalRoundUps:     "purchases of the source are no longer rounded up for a goal; to go on with it, turn it on in the target under Goals, Round-ups",
	datasetmerge.BudgetLeftovers:  "what is left in budgets of the source is no longer offered to a goal; to go on with it, turn it on in the target under Budgets",
	datasetmerge.UntouchedAccount: "accounts of the source that no page may take money from are not protected in the target; choose them again under Allocate, “Never take money from”",
}

// otherSettings are the names of the settings with which nothing stops.
var otherSettings = map[datasetmerge.Setting]string{
	datasetmerge.WeekStart: "the first day of the week", datasetmerge.Payday: "the payday", datasetmerge.DateStyle: "how dates are written",
	datasetmerge.Reminders: "alerts and reminders", datasetmerge.BudgetMethod: "the way of budgeting", datasetmerge.BudgetIncome: "the income that budgets count on",
	datasetmerge.ExchangeRates: "exchange rates", datasetmerge.UsualAccount: "the usual account for new transactions",
	datasetmerge.Allocation: "how money is divided on Allocate", datasetmerge.DebtPlan: "the plan for paying off debt",
	datasetmerge.Planning: "the assumptions for planning, bills and investments", datasetmerge.Taxes: "the details for taxes",
	datasetmerge.Answers: "answers to suggestions of the app", datasetmerge.Saved: "saved views, reports and templates",
	datasetmerge.Look: "the look, the language and the menu", datasetmerge.Assistant: "instructions and limits for the assistant",
}

// notTakenWarnings names the settings of the source that the target does not take over.
func notTakenWarnings(settings []datasetmerge.Setting) []string {
	var out, others []string
	for _, setting := range settings {
		if text, stops := stopsWith[setting]; stops {
			out = append(out, text)
			continue
		}
		others = append(others, otherSettings[setting])
	}
	if len(others) > 0 {
		out = append(out, "the target keeps its own settings, so these of the source are not taken over: "+strings.Join(others, "; "))
	}
	return out
}

// MergeWorkspaceSnapshot merges the source's records into the target's snapshot.
//
// It carries the same three guarantees as a replace, for the same reasons: the
// previous contents are archived in the SAME transaction that overwrites them,
// the workspace version moves with the data so the next client pull actually
// sees it, and the attachment links come across so the merged dataset's
// references stay readable.
func (s *Store) MergeWorkspaceSnapshot(sourceUserID, sourceWorkspaceID, targetUserID, targetWorkspaceID string, policy datasetmerge.Policy, now time.Time, requireLocked bool) (MigrationResult, datasetmerge.Report, error) {
	return s.mergeWorkspaceSnapshot(sourceUserID, sourceWorkspaceID, targetUserID, targetWorkspaceID, policy, now, requireLocked, nil)
}

func (s *Store) mergeWorkspaceSnapshot(sourceUserID, sourceWorkspaceID, targetUserID, targetWorkspaceID string, policy datasetmerge.Policy, now time.Time, requireLocked bool, check func(*sql.Tx) error) (MigrationResult, datasetmerge.Report, error) {
	var report datasetmerge.Report
	if s == nil || s.db == nil {
		return MigrationResult{}, report, fmt.Errorf("server store: not configured")
	}
	sourceUserID = strings.TrimSpace(sourceUserID)
	sourceWorkspaceID = strings.TrimSpace(sourceWorkspaceID)
	targetUserID = strings.TrimSpace(targetUserID)
	targetWorkspaceID = strings.TrimSpace(targetWorkspaceID)

	defer s.observeDB("MergeWorkspaceSnapshot", time.Now())
	tx, err := s.db.Begin()
	if err != nil {
		return MigrationResult{}, report, fmt.Errorf("server migrate: begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if check != nil {
		if err := check(tx); err != nil {
			return MigrationResult{}, report, err
		}
	}
	if requireLocked {
		if err := requireBothSuspendedTx(tx, sourceUserID, targetUserID); err != nil {
			return MigrationResult{}, report, err
		}
	}
	if srcSealed, err := hasSealedWorkspaceTx(tx, sourceUserID, sourceWorkspaceID); err != nil {
		return MigrationResult{}, report, err
	} else if srcSealed {
		return MigrationResult{}, report, ErrMigrationSealedUnsupported
	}
	if tgtSealed, err := hasSealedWorkspaceTx(tx, targetUserID, targetWorkspaceID); err != nil {
		return MigrationResult{}, report, err
	} else if tgtSealed {
		return MigrationResult{}, report, ErrMigrationSealedUnsupported
	}
	var sourceDataset []byte
	err = tx.QueryRow(`SELECT dataset_json FROM snapshots WHERE user_id = ? AND workspace_id = ?`,
		sourceUserID, sourceWorkspaceID).Scan(&sourceDataset)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && len(sourceDataset) == 0) {
		return MigrationResult{}, report, fmt.Errorf("server migrate: the source workspace has no snapshot to merge in")
	}
	if err != nil {
		return MigrationResult{}, report, fmt.Errorf("server migrate: read source snapshot: %w", err)
	}
	var targetOwned int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM workspaces WHERE user_id = ? AND id = ?`,
		targetUserID, targetWorkspaceID).Scan(&targetOwned); err != nil {
		return MigrationResult{}, report, fmt.Errorf("server migrate: check target workspace: %w", err)
	}
	if targetOwned == 0 {
		return MigrationResult{}, report, fmt.Errorf("server migrate: target does not own that workspace")
	}

	var (
		priorDataset []byte
		priorVersion int64
		priorUpdated string
	)
	err = tx.QueryRow("SELECT dataset_json, version, updated_at FROM snapshots WHERE user_id = ? AND workspace_id = ?", targetUserID, targetWorkspaceID).
		Scan(&priorDataset, &priorVersion, &priorUpdated)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		priorDataset = []byte("{}")
	case err != nil:
		return MigrationResult{}, report, fmt.Errorf("server migrate: read target snapshot: %w", err)
	default:
		if _, err := tx.Exec("INSERT INTO snapshot_history(user_id, workspace_id, dataset_json, version, updated_at) VALUES(?, ?, ?, ?, ?)",
			targetUserID, targetWorkspaceID, priorDataset, priorVersion, priorUpdated); err != nil {
			return MigrationResult{}, report, fmt.Errorf("server migrate: archive target snapshot: %w", err)
		}
	}

	merged, report, err := datasetmerge.Merge(priorDataset, sourceDataset, policy)
	if err != nil {
		return MigrationResult{}, report, fmt.Errorf("server migrate: merge: %w", err)
	}
	if _, err := tx.Exec(`INSERT OR IGNORE INTO workspace_blobs(user_id, workspace_id, hash)
SELECT ?, ?, hash FROM workspace_blobs WHERE user_id = ? AND workspace_id = ?`,
		targetUserID, targetWorkspaceID, sourceUserID, sourceWorkspaceID); err != nil {
		return MigrationResult{}, report, fmt.Errorf("server migrate: carry attachment links: %w", err)
	}

	nextVersion := priorVersion + 1
	stamp := formatTime(now.UTC())
	if _, err := tx.Exec(`INSERT INTO snapshots(user_id, workspace_id, dataset_json, version, updated_at) VALUES(?, ?, ?, ?, ?)
ON CONFLICT(user_id, workspace_id) DO UPDATE SET dataset_json = excluded.dataset_json, version = excluded.version, updated_at = excluded.updated_at`,
		targetUserID, targetWorkspaceID, merged, nextVersion, stamp); err != nil {
		return MigrationResult{}, report, fmt.Errorf("server migrate: write merged snapshot: %w", err)
	}
	if _, err := tx.Exec("UPDATE workspaces SET version = ?, updated_at = ? WHERE user_id = ? AND id = ?",
		nextVersion, stamp, targetUserID, targetWorkspaceID); err != nil {
		return MigrationResult{}, report, fmt.Errorf("server migrate: bump target workspace: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return MigrationResult{}, report, fmt.Errorf("server migrate: commit: %w", err)
	}
	return MigrationResult{
		Mode: MigrateMerge, WorkspaceID: targetWorkspaceID,
		SourceUserID: sourceUserID, TargetUserID: targetUserID,
		ArchivedVersion: priorVersion, CommittedAt: stamp, Warnings: mergeWarnings(report),
	}, report, nil
}

// migrationEnds resolves and validates both ends of a two-workspace migration,
// returning the shared preview skeleton plus each side's snapshot bytes. Shared
// by the replace and merge previews so the two cannot disagree about what counts
// as a valid pair.
func (s *Store) migrationEnds(mode MigrationMode, sourceUserID, sourceWorkspaceID, targetUserID, targetWorkspaceID string) (MigrationPreview, []byte, []byte, error) {
	out := MigrationPreview{
		Mode:           mode,
		SourceUserID:   strings.TrimSpace(sourceUserID),
		TargetUserID:   strings.TrimSpace(targetUserID),
		WorkspaceID:    strings.TrimSpace(sourceWorkspaceID),
		TargetWorkspac: strings.TrimSpace(targetWorkspaceID),
	}
	if out.SourceUserID == "" || out.TargetUserID == "" || out.WorkspaceID == "" || out.TargetWorkspac == "" {
		return blockPreview(out, "source and target accounts and workspaces are all required"), nil, nil, nil
	}
	source, found, err := s.GetWorkspace(out.SourceUserID, out.WorkspaceID)
	if err != nil {
		return out, nil, nil, err
	}
	if !found {
		return blockPreview(out, ErrMigrationSourceMissing.Error()), nil, nil, nil
	}
	target, found, err := s.GetWorkspace(out.TargetUserID, out.TargetWorkspac)
	if err != nil {
		return out, nil, nil, err
	}
	if !found {
		return blockPreview(out, "target does not own that workspace"), nil, nil, nil
	}
	out.WorkspaceName = source.Name
	out.SourceVersion = source.Version
	out.SourceUpdated = formatTime(source.UpdatedAt)
	out.TargetExists = true
	out.TargetVersion = target.Version
	out.TargetUpdated = formatTime(target.UpdatedAt)

	var sourceBytes, targetBytes []byte
	if snap, ok, err := s.GetSnapshotForUser(out.SourceUserID, out.WorkspaceID); err != nil {
		return out, nil, nil, err
	} else if ok {
		sourceBytes = snap.Dataset
		out.SourceBytes = len(snap.Dataset)
	}
	if snap, ok, err := s.GetSnapshotForUser(out.TargetUserID, out.TargetWorkspac); err != nil {
		return out, nil, nil, err
	} else if ok {
		targetBytes = snap.Dataset
		out.TargetBytes = len(snap.Dataset)
	}
	if out.SourceBlobs, err = s.countWorkspaceBlobs(out.SourceUserID, out.WorkspaceID); err != nil {
		return out, nil, nil, err
	}
	if out.TargetBlobs, err = s.countWorkspaceBlobs(out.TargetUserID, out.TargetWorkspac); err != nil {
		return out, nil, nil, err
	}
	return out, targetBytes, sourceBytes, nil
}
