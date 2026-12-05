package reconcile

// StatementMatchSummary separates the cleared balance (compared against the
// bank statement) from the working balance (which includes uncleared/outstanding
// items). A matched statement has Reconciled=true and ClearedGapMinor=0 even
// when uncleared items remain on the account, so UI never reports missing
// transactions when the cleared balance already matches.
type StatementMatchSummary struct {
	ClearedMinor    int64
	WorkingMinor    int64
	UnclearedMinor  int64
	UnclearedCount  int
	ClearedGapMinor int64
	Reconciled      bool
}

// SummarizeStatementMatch compares statedMinor against clearedMinor while
// keeping outstanding/uncleared items separate from any unexplained gap.
func SummarizeStatementMatch(statementMinor, clearedMinor, workingMinor int64, unclearedCount int) StatementMatchSummary {
	res := Diff(clearedMinor, statementMinor)
	return StatementMatchSummary{
		ClearedMinor:    clearedMinor,
		WorkingMinor:    workingMinor,
		UnclearedMinor:  saturatingSub(workingMinor, clearedMinor),
		UnclearedCount:  unclearedCount,
		ClearedGapMinor: res.DifferenceMinor,
		Reconciled:      res.Reconciled,
	}
}
