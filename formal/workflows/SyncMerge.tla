------------------------------ MODULE SyncMerge ------------------------------
(* Formal model of CashFlux's fifteen sync-merge safety rules across devices:  *)
(*   1. List marks belonging to a losing command go with that command          *)
(*      (internal/syncengine/lists.go: adjustListsForLosingCommands).          *)
(*   2. Identical automatic commands on both devices do not couple unrelated   *)
(*      follow-up edits (internal/syncengine/whole_history.go:                 *)
(*      filterIdenticalCommands).                                              *)
(*   3. Old history cleared on one device (TrimHistory) does not look like new *)
(*      work on the other (internal/syncengine/whole_history.go:               *)
(*      pendingAuditPartition).                                                *)
(*   4. Crossed auto-merged values (alerts/views) are re-sent when an older    *)
(*      subset batch landed last on the server log                             *)
(*      (internal/syncengine/engine.go: resendCrossedServerValues).            *)
(*   5. A repeated command after undo is never masked by an older shared       *)
(*      history entry still on both devices (N1: excludeAlreadyOnLocal).       *)
(*   6. A third device still holding a command dropped elsewhere couples that  *)
(*      stale command whole so budgets stay balanced (N2: droppedElsewhere).   *)
(*   7. Walking back through a joined saved list rolls back only each entry's  *)
(*      delta so another device's earlier addition stays visible and its paid  *)
(*      mark is removed when its payment loses (N3:                            *)
(*      reconstructSideListTransitions).                                       *)
(*   8. RenewConflict and overtaken KeepLocal never forget waiting pending     *)
(*      changes (M1, af898050b).                                               *)
(*   9. Whole-copy merges protect an account that any surviving transaction or *)
(*      bill still references (M1, af898050b: keepUsedAccounts).               *)
(*  10. In Combine both, a colliding command whose values were pruned (cannot  *)
(*      be taken back cleanly) is never dropped; the recoverable side gives    *)
(*      way instead (M2c, a889949bd: componentLocks).                          *)
(*  11. A destructive remote snapshot turns into an ordinary conflict with     *)
(*      copies instead of a repeating error (M3, 89864ef81).                   *)
(*  12. An open conflict is renewed when newer server batches arrive           *)
(*      (M4, 37839f7cb).                                                       *)
(*  13. Combine both renews and compares what it would drop against what was   *)
(*      shown before tapping; if the drop list changed, it refuses and         *)
(*      refreshes without changing data (M4, 37839f7cb).                       *)
(*  14. Undone and live commands are never paired as identical during combine, *)
(*      so an undo is never orphaned (7d42644ab, e4abdb35d, 64a284547).        *)
(*  15. Automatic bill posting waits for the opening sync to settle (bounded   *)
(*      offline), preventing duplicate postings on startup (S2, 070a70897).    *)
(*                                                                             *)
(* Each guard has a matching *.broken.cfg with an EXPECT invariant violation.  *)
(* SyncReturn.tla has the rules for commands that come back, are undone or     *)
(* were dropped by the choice of another device.                               *)
EXTENDS Naturals, Sequences, FiniteSets

CONSTANTS
    RollbackLosingMark,
    IgnoreIdenticalAuto,
    OnlyPendingAuditIsNew,
    ResendCrossedAutoMerge,
    SharedHistoryNeverMasksRepeat,
    CoupleStaleDroppedCommands,
    DeltaRollbackInJoinedList,
    CarryPendingAcrossRenewal,
    ProtectUsedAccountWholeCopy,
    NeverDropUnrecoverable,
    DestructiveSnapshotIsConflict,
    RenewConflictOnArrival,
    CheckDropListBeforeCombine,
    NeverPairUndoneWithLive,
    BillsWaitForOpeningSync

VARIABLES
    scenario,

    \* Scenario 1: bill payment + paid mark vs bill rename.
    billPaid, billPayment, billOtherMark, billDone,

    \* Scenario 2: identical auto-post on both devices + follow-up edit on A.
    autoPostedA, autoPostedB, autoEditedUnrel, autoSettled, autoKeptUnrel,

    \* Scenario 3: old shared history entry trimmed on A, still on B.
    trimClearedA, trimEditedBoth, trimSettled, trimKeptUnrel,

    \* Scenario 4: crossed auto-merge race on views (A has {va}, B has {va, vb}).
    viewsA, viewsB, srvLog, appliedA, appliedB, sentA, sentB, lookedA, resentA, doneA, doneB,

    \* Scenario 5 (N1): move 10 (b0->b1), undo, sync, repeat on A vs move 7 (b0->b2) on B.
    repB0, repB1, repB2, repDone,

    \* Scenario 6 (N2): B moves 10 (b0->b3) synced to C; A drops B; C moves 3 (b1->b4) and combines.
    staleB0, staleB1, staleB3, staleB4, staleDone,

    \* Scenario 7 (N3): joined paid list {r0, r1, r2}; C renames r2 dropping B's r2 payment.
    joinedMarks, joinedPayments, joinedDone,

    \* Scenario 8 (M1): conflict renewal / overtaken KeepLocal carries pending changes.
    m1PendingKept, m1Done,

    \* Scenario 9 (M1): whole-copy merge keeps an account referenced by a surviving transaction.
    m1WholeAccountKept, m1WholeDone,

    \* Scenario 10 (M2c): unrecoverable pruned command vs recoverable command in Combine both.
    m2cDroppedUnrec, m2cDone,

    \* Scenario 11 (M3): destructive remote snapshot becomes conflict instead of stuck error.
    m3Outcome, m3Done,

    \* Scenario 12 (M4): new server batch arrives while a conflict is open.
    m4ServerSeq, m4ConflictSeq, m4Arrived,

    \* Scenario 13 (M4): open conflict drop list grows before Combine both tap.
    m4Shown, m4Dropped, m4Done,

    \* Scenario 14 (S1 / 7d42644ab): undone command on one side vs live identical command on other.
    s1UndoOrphaned, s1Done,

    \* Scenario 15 (S2 / 070a70897): automatic bills wait until opening sync settles.
    s2SyncSettled, s2BillsPosted, s2PostedBeforeSync

vars == <<scenario,
          billPaid, billPayment, billOtherMark, billDone,
          autoPostedA, autoPostedB, autoEditedUnrel, autoSettled, autoKeptUnrel,
          trimClearedA, trimEditedBoth, trimSettled, trimKeptUnrel,
          viewsA, viewsB, srvLog, appliedA, appliedB, sentA, sentB, lookedA, resentA, doneA, doneB,
          repB0, repB1, repB2, repDone,
          staleB0, staleB1, staleB3, staleB4, staleDone,
          joinedMarks, joinedPayments, joinedDone,
          m1PendingKept, m1Done,
          m1WholeAccountKept, m1WholeDone,
          m2cDroppedUnrec, m2cDone,
          m3Outcome, m3Done,
          m4ServerSeq, m4ConflictSeq, m4Arrived,
          m4Shown, m4Dropped, m4Done,
          s1UndoOrphaned, s1Done,
          s2SyncSettled, s2BillsPosted, s2PostedBeforeSync>>

AllViews == {"va", "vb"}
AllBills == {"r0", "r1", "r2"}
AllDrops == {"shop1", "shop2"}
M3Outcomes == {"none", "conflict", "stuck_error"}

Init ==
    /\ scenario \in 1..15
    /\ billPaid = FALSE
    /\ billPayment = FALSE
    /\ billOtherMark = TRUE
    /\ billDone = FALSE
    /\ autoPostedA = FALSE
    /\ autoPostedB = FALSE
    /\ autoEditedUnrel = FALSE
    /\ autoSettled = FALSE
    /\ autoKeptUnrel = TRUE
    /\ trimClearedA = FALSE
    /\ trimEditedBoth = FALSE
    /\ trimSettled = FALSE
    /\ trimKeptUnrel = TRUE
    /\ viewsA = {"va"}
    /\ viewsB = {"va", "vb"}
    /\ srvLog = <<>>
    /\ appliedA = 0
    /\ appliedB = 0
    /\ sentA = FALSE
    /\ sentB = FALSE
    /\ lookedA = 0
    /\ resentA = FALSE
    /\ doneA = FALSE
    /\ doneB = FALSE
    /\ repB0 = 500
    /\ repB1 = 500
    /\ repB2 = 500
    /\ repDone = FALSE
    /\ staleB0 = 500
    /\ staleB1 = 500
    /\ staleB3 = 500
    /\ staleB4 = 500
    /\ staleDone = FALSE
    /\ joinedMarks = {"r0", "r1", "r2"}
    /\ joinedPayments = {"r0", "r1", "r2"}
    /\ joinedDone = FALSE
    /\ m1PendingKept = TRUE
    /\ m1Done = FALSE
    /\ m1WholeAccountKept = TRUE
    /\ m1WholeDone = FALSE
    /\ m2cDroppedUnrec = FALSE
    /\ m2cDone = FALSE
    /\ m3Outcome = "none"
    /\ m3Done = FALSE
    /\ m4ServerSeq = 1
    /\ m4ConflictSeq = 1
    /\ m4Arrived = FALSE
    /\ m4Shown = {"shop1"}
    /\ m4Dropped = {}
    /\ m4Done = FALSE
    /\ s1UndoOrphaned = FALSE
    /\ s1Done = FALSE
    /\ s2SyncSettled = FALSE
    /\ s2BillsPosted = FALSE
    /\ s2PostedBeforeSync = FALSE

\* --- Scenario 1: Bill payment vs bill rename ---
PayAndCombineBill ==
    /\ scenario = 1 /\ ~billDone
    /\ billDone' = TRUE
    /\ billPayment' = FALSE
    /\ billPaid' = IF RollbackLosingMark THEN FALSE ELSE TRUE
    /\ billOtherMark' = TRUE
    /\ UNCHANGED <<scenario,
                   autoPostedA, autoPostedB, autoEditedUnrel, autoSettled, autoKeptUnrel,
                   trimClearedA, trimEditedBoth, trimSettled, trimKeptUnrel,
                   viewsA, viewsB, srvLog, appliedA, appliedB, sentA, sentB, lookedA, resentA, doneA, doneB,
                   repB0, repB1, repB2, repDone,
                   staleB0, staleB1, staleB3, staleB4, staleDone,
                   joinedMarks, joinedPayments, joinedDone,
                   m1PendingKept, m1Done, m1WholeAccountKept, m1WholeDone,
                   m2cDroppedUnrec, m2cDone, m3Outcome, m3Done,
                   m4ServerSeq, m4ConflictSeq, m4Arrived, m4Shown, m4Dropped, m4Done,
                   s1UndoOrphaned, s1Done, s2SyncSettled, s2BillsPosted, s2PostedBeforeSync>>

\* --- Scenario 2: Identical automatic commands + unrelated follow-up edit ---
RunIdenticalAuto ==
    /\ scenario = 2 /\ ~autoPostedA
    /\ autoPostedA' = TRUE
    /\ autoPostedB' = TRUE
    /\ UNCHANGED <<scenario, billPaid, billPayment, billOtherMark, billDone,
                   autoEditedUnrel, autoSettled, autoKeptUnrel,
                   trimClearedA, trimEditedBoth, trimSettled, trimKeptUnrel,
                   viewsA, viewsB, srvLog, appliedA, appliedB, sentA, sentB, lookedA, resentA, doneA, doneB,
                   repB0, repB1, repB2, repDone,
                   staleB0, staleB1, staleB3, staleB4, staleDone,
                   joinedMarks, joinedPayments, joinedDone,
                   m1PendingKept, m1Done, m1WholeAccountKept, m1WholeDone,
                   m2cDroppedUnrec, m2cDone, m3Outcome, m3Done,
                   m4ServerSeq, m4ConflictSeq, m4Arrived, m4Shown, m4Dropped, m4Done,
                   s1UndoOrphaned, s1Done, s2SyncSettled, s2BillsPosted, s2PostedBeforeSync>>

EditAfterAuto ==
    /\ scenario = 2 /\ autoPostedA /\ autoPostedB /\ ~autoEditedUnrel
    /\ autoEditedUnrel' = TRUE
    /\ UNCHANGED <<scenario, billPaid, billPayment, billOtherMark, billDone,
                   autoPostedA, autoPostedB, autoSettled, autoKeptUnrel,
                   trimClearedA, trimEditedBoth, trimSettled, trimKeptUnrel,
                   viewsA, viewsB, srvLog, appliedA, appliedB, sentA, sentB, lookedA, resentA, doneA, doneB,
                   repB0, repB1, repB2, repDone,
                   staleB0, staleB1, staleB3, staleB4, staleDone,
                   joinedMarks, joinedPayments, joinedDone,
                   m1PendingKept, m1Done, m1WholeAccountKept, m1WholeDone,
                   m2cDroppedUnrec, m2cDone, m3Outcome, m3Done,
                   m4ServerSeq, m4ConflictSeq, m4Arrived, m4Shown, m4Dropped, m4Done,
                   s1UndoOrphaned, s1Done, s2SyncSettled, s2BillsPosted, s2PostedBeforeSync>>

CombineAfterAuto ==
    /\ scenario = 2 /\ autoEditedUnrel /\ ~autoSettled
    /\ autoSettled' = TRUE
    /\ autoKeptUnrel' = IF IgnoreIdenticalAuto THEN TRUE ELSE FALSE
    /\ UNCHANGED <<scenario, billPaid, billPayment, billOtherMark, billDone,
                   autoPostedA, autoPostedB, autoEditedUnrel,
                   trimClearedA, trimEditedBoth, trimSettled, trimKeptUnrel,
                   viewsA, viewsB, srvLog, appliedA, appliedB, sentA, sentB, lookedA, resentA, doneA, doneB,
                   repB0, repB1, repB2, repDone,
                   staleB0, staleB1, staleB3, staleB4, staleDone,
                   joinedMarks, joinedPayments, joinedDone,
                   m1PendingKept, m1Done, m1WholeAccountKept, m1WholeDone,
                   m2cDroppedUnrec, m2cDone, m3Outcome, m3Done,
                   m4ServerSeq, m4ConflictSeq, m4Arrived, m4Shown, m4Dropped, m4Done,
                   s1UndoOrphaned, s1Done, s2SyncSettled, s2BillsPosted, s2PostedBeforeSync>>

\* --- Scenario 3: Cleared old history on A vs untrimmed old history on B ---
TrimAndDiverge ==
    /\ scenario = 3 /\ ~trimClearedA
    /\ trimClearedA' = TRUE
    /\ trimEditedBoth' = TRUE
    /\ UNCHANGED <<scenario, billPaid, billPayment, billOtherMark, billDone,
                   autoPostedA, autoPostedB, autoEditedUnrel, autoSettled, autoKeptUnrel,
                   trimSettled, trimKeptUnrel,
                   viewsA, viewsB, srvLog, appliedA, appliedB, sentA, sentB, lookedA, resentA, doneA, doneB,
                   repB0, repB1, repB2, repDone,
                   staleB0, staleB1, staleB3, staleB4, staleDone,
                   joinedMarks, joinedPayments, joinedDone,
                   m1PendingKept, m1Done, m1WholeAccountKept, m1WholeDone,
                   m2cDroppedUnrec, m2cDone, m3Outcome, m3Done,
                   m4ServerSeq, m4ConflictSeq, m4Arrived, m4Shown, m4Dropped, m4Done,
                   s1UndoOrphaned, s1Done, s2SyncSettled, s2BillsPosted, s2PostedBeforeSync>>

CombineAfterTrim ==
    /\ scenario = 3 /\ trimEditedBoth /\ ~trimSettled
    /\ trimSettled' = TRUE
    /\ trimKeptUnrel' = IF OnlyPendingAuditIsNew THEN TRUE ELSE FALSE
    /\ UNCHANGED <<scenario, billPaid, billPayment, billOtherMark, billDone,
                   autoPostedA, autoPostedB, autoEditedUnrel, autoSettled, autoKeptUnrel,
                   trimClearedA, trimEditedBoth,
                   viewsA, viewsB, srvLog, appliedA, appliedB, sentA, sentB, lookedA, resentA, doneA, doneB,
                   repB0, repB1, repB2, repDone,
                   staleB0, staleB1, staleB3, staleB4, staleDone,
                   joinedMarks, joinedPayments, joinedDone,
                   m1PendingKept, m1Done, m1WholeAccountKept, m1WholeDone,
                   m2cDroppedUnrec, m2cDone, m3Outcome, m3Done,
                   m4ServerSeq, m4ConflictSeq, m4Arrived, m4Shown, m4Dropped, m4Done,
                   s1UndoOrphaned, s1Done, s2SyncSettled, s2BillsPosted, s2PostedBeforeSync>>

\* --- Scenario 4: Crossed auto-merge race (B sends between A's look and A's send) ---
BSendsViews ==
    /\ scenario = 4 /\ ~sentB
    /\ srvLog' = Append(srvLog, viewsB)
    /\ sentB' = TRUE
    /\ appliedB' = Len(srvLog) + 1
    /\ UNCHANGED <<scenario, billPaid, billPayment, billOtherMark, billDone,
                   autoPostedA, autoPostedB, autoEditedUnrel, autoSettled, autoKeptUnrel,
                   trimClearedA, trimEditedBoth, trimSettled, trimKeptUnrel,
                   viewsA, viewsB, appliedA, sentA, lookedA, resentA, doneA, doneB,
                   repB0, repB1, repB2, repDone,
                   staleB0, staleB1, staleB3, staleB4, staleDone,
                   joinedMarks, joinedPayments, joinedDone,
                   m1PendingKept, m1Done, m1WholeAccountKept, m1WholeDone,
                   m2cDroppedUnrec, m2cDone, m3Outcome, m3Done,
                   m4ServerSeq, m4ConflictSeq, m4Arrived, m4Shown, m4Dropped, m4Done,
                   s1UndoOrphaned, s1Done, s2SyncSettled, s2BillsPosted, s2PostedBeforeSync>>

ASendsStaleViews ==
    /\ scenario = 4 /\ ~sentA /\ sentB /\ lookedA = 0
    /\ srvLog' = Append(srvLog, viewsA)
    /\ sentA' = TRUE
    /\ UNCHANGED <<scenario, billPaid, billPayment, billOtherMark, billDone,
                   autoPostedA, autoPostedB, autoEditedUnrel, autoSettled, autoKeptUnrel,
                   trimClearedA, trimEditedBoth, trimSettled, trimKeptUnrel,
                   viewsA, viewsB, appliedA, appliedB, sentB, lookedA, resentA, doneA, doneB,
                   repB0, repB1, repB2, repDone,
                   staleB0, staleB1, staleB3, staleB4, staleDone,
                   joinedMarks, joinedPayments, joinedDone,
                   m1PendingKept, m1Done, m1WholeAccountKept, m1WholeDone,
                   m2cDroppedUnrec, m2cDone, m3Outcome, m3Done,
                   m4ServerSeq, m4ConflictSeq, m4Arrived, m4Shown, m4Dropped, m4Done,
                   s1UndoOrphaned, s1Done, s2SyncSettled, s2BillsPosted, s2PostedBeforeSync>>

APullsCrossed ==
    /\ scenario = 4 /\ sentA /\ sentB /\ ~doneA
    /\ LET joined == viewsA \cup viewsB
           tail == srvLog[Len(srvLog)]
           needsResend == ResendCrossedAutoMerge /\ (tail /= joined) /\ ~resentA
       IN /\ viewsA' = joined
          /\ srvLog' = IF needsResend THEN Append(srvLog, joined) ELSE srvLog
          /\ appliedA' = IF needsResend THEN Len(srvLog) + 1 ELSE Len(srvLog)
          /\ resentA' = (resentA \/ needsResend)
          /\ doneA' = TRUE
    /\ UNCHANGED <<scenario, billPaid, billPayment, billOtherMark, billDone,
                   autoPostedA, autoPostedB, autoEditedUnrel, autoSettled, autoKeptUnrel,
                   trimClearedA, trimEditedBoth, trimSettled, trimKeptUnrel,
                   viewsB, appliedB, sentA, sentB, lookedA, doneB,
                   repB0, repB1, repB2, repDone,
                   staleB0, staleB1, staleB3, staleB4, staleDone,
                   joinedMarks, joinedPayments, joinedDone,
                   m1PendingKept, m1Done, m1WholeAccountKept, m1WholeDone,
                   m2cDroppedUnrec, m2cDone, m3Outcome, m3Done,
                   m4ServerSeq, m4ConflictSeq, m4Arrived, m4Shown, m4Dropped, m4Done,
                   s1UndoOrphaned, s1Done, s2SyncSettled, s2BillsPosted, s2PostedBeforeSync>>

BPullsTail ==
    /\ scenario = 4 /\ doneA /\ ~doneB /\ appliedB < Len(srvLog)
    /\ viewsB' = srvLog[Len(srvLog)]
    /\ appliedB' = Len(srvLog)
    /\ doneB' = TRUE
    /\ UNCHANGED <<scenario, billPaid, billPayment, billOtherMark, billDone,
                   autoPostedA, autoPostedB, autoEditedUnrel, autoSettled, autoKeptUnrel,
                   trimClearedA, trimEditedBoth, trimSettled, trimKeptUnrel,
                   viewsA, srvLog, appliedA, sentA, sentB, lookedA, resentA, doneA,
                   repB0, repB1, repB2, repDone,
                   staleB0, staleB1, staleB3, staleB4, staleDone,
                   joinedMarks, joinedPayments, joinedDone,
                   m1PendingKept, m1Done, m1WholeAccountKept, m1WholeDone,
                   m2cDroppedUnrec, m2cDone, m3Outcome, m3Done,
                   m4ServerSeq, m4ConflictSeq, m4Arrived, m4Shown, m4Dropped, m4Done,
                   s1UndoOrphaned, s1Done, s2SyncSettled, s2BillsPosted, s2PostedBeforeSync>>

\* --- Scenario 5 (N1): Repeated move after undo vs overlapping move ---
CombineRepeatedMove ==
    /\ scenario = 5 /\ ~repDone
    /\ repDone' = TRUE
    /\ repB0' = 493
    /\ repB1' = IF SharedHistoryNeverMasksRepeat THEN 500 ELSE 510
    /\ repB2' = 507
    /\ UNCHANGED <<scenario, billPaid, billPayment, billOtherMark, billDone,
                   autoPostedA, autoPostedB, autoEditedUnrel, autoSettled, autoKeptUnrel,
                   trimClearedA, trimEditedBoth, trimSettled, trimKeptUnrel,
                   viewsA, viewsB, srvLog, appliedA, appliedB, sentA, sentB, lookedA, resentA, doneA, doneB,
                   staleB0, staleB1, staleB3, staleB4, staleDone,
                   joinedMarks, joinedPayments, joinedDone,
                   m1PendingKept, m1Done, m1WholeAccountKept, m1WholeDone,
                   m2cDroppedUnrec, m2cDone, m3Outcome, m3Done,
                   m4ServerSeq, m4ConflictSeq, m4Arrived, m4Shown, m4Dropped, m4Done,
                   s1UndoOrphaned, s1Done, s2SyncSettled, s2BillsPosted, s2PostedBeforeSync>>

\* --- Scenario 6 (N2): Third device C still holds B's dropped move ---
CombineStaleThirdDevice ==
    /\ scenario = 6 /\ ~staleDone
    /\ staleDone' = TRUE
    /\ staleB0' = IF CoupleStaleDroppedCommands THEN 490 ELSE 500
    /\ staleB1' = 497
    /\ staleB3' = 510
    /\ staleB4' = 503
    /\ UNCHANGED <<scenario, billPaid, billPayment, billOtherMark, billDone,
                   autoPostedA, autoPostedB, autoEditedUnrel, autoSettled, autoKeptUnrel,
                   trimClearedA, trimEditedBoth, trimSettled, trimKeptUnrel,
                   viewsA, viewsB, srvLog, appliedA, appliedB, sentA, sentB, lookedA, resentA, doneA, doneB,
                   repB0, repB1, repB2, repDone,
                   joinedMarks, joinedPayments, joinedDone,
                   m1PendingKept, m1Done, m1WholeAccountKept, m1WholeDone,
                   m2cDroppedUnrec, m2cDone, m3Outcome, m3Done,
                   m4ServerSeq, m4ConflictSeq, m4Arrived, m4Shown, m4Dropped, m4Done,
                   s1UndoOrphaned, s1Done, s2SyncSettled, s2BillsPosted, s2PostedBeforeSync>>

\* --- Scenario 7 (N3): Joined paid list walked back when B's payment loses ---
CombineJoinedListPayment ==
    /\ scenario = 7 /\ ~joinedDone
    /\ joinedDone' = TRUE
    /\ LET afterWalkA == IF DeltaRollbackInJoinedList THEN joinedMarks \ {"r0"} ELSE {"r1"}
           foundR2 == "r2" \in afterWalkA
       IN /\ joinedPayments' = {"r0", "r1"}
          /\ joinedMarks' = IF foundR2 THEN joinedMarks \ {"r2"} ELSE joinedMarks
    /\ UNCHANGED <<scenario, billPaid, billPayment, billOtherMark, billDone,
                   autoPostedA, autoPostedB, autoEditedUnrel, autoSettled, autoKeptUnrel,
                   trimClearedA, trimEditedBoth, trimSettled, trimKeptUnrel,
                   viewsA, viewsB, srvLog, appliedA, appliedB, sentA, sentB, lookedA, resentA, doneA, doneB,
                   repB0, repB1, repB2, repDone,
                   staleB0, staleB1, staleB3, staleB4, staleDone,
                   m1PendingKept, m1Done, m1WholeAccountKept, m1WholeDone,
                   m2cDroppedUnrec, m2cDone, m3Outcome, m3Done,
                   m4ServerSeq, m4ConflictSeq, m4Arrived, m4Shown, m4Dropped, m4Done,
                   s1UndoOrphaned, s1Done, s2SyncSettled, s2BillsPosted, s2PostedBeforeSync>>

\* --- Scenario 8 (M1): Conflict renewal / overtaken KeepLocal carries pending changes ---
RenewAndCarryPending ==
    /\ scenario = 8 /\ ~m1Done
    /\ m1Done' = TRUE
    /\ m1PendingKept' = IF CarryPendingAcrossRenewal THEN TRUE ELSE FALSE
    /\ UNCHANGED <<scenario, billPaid, billPayment, billOtherMark, billDone,
                   autoPostedA, autoPostedB, autoEditedUnrel, autoSettled, autoKeptUnrel,
                   trimClearedA, trimEditedBoth, trimSettled, trimKeptUnrel,
                   viewsA, viewsB, srvLog, appliedA, appliedB, sentA, sentB, lookedA, resentA, doneA, doneB,
                   repB0, repB1, repB2, repDone,
                   staleB0, staleB1, staleB3, staleB4, staleDone,
                   joinedMarks, joinedPayments, joinedDone,
                   m1WholeAccountKept, m1WholeDone,
                   m2cDroppedUnrec, m2cDone, m3Outcome, m3Done,
                   m4ServerSeq, m4ConflictSeq, m4Arrived, m4Shown, m4Dropped, m4Done,
                   s1UndoOrphaned, s1Done, s2SyncSettled, s2BillsPosted, s2PostedBeforeSync>>

\* --- Scenario 9 (M1): Whole-copy merge protects a used account ---
MergeWholeCopyUsedAccount ==
    /\ scenario = 9 /\ ~m1WholeDone
    /\ m1WholeDone' = TRUE
    /\ m1WholeAccountKept' = IF ProtectUsedAccountWholeCopy THEN TRUE ELSE FALSE
    /\ UNCHANGED <<scenario, billPaid, billPayment, billOtherMark, billDone,
                   autoPostedA, autoPostedB, autoEditedUnrel, autoSettled, autoKeptUnrel,
                   trimClearedA, trimEditedBoth, trimSettled, trimKeptUnrel,
                   viewsA, viewsB, srvLog, appliedA, appliedB, sentA, sentB, lookedA, resentA, doneA, doneB,
                   repB0, repB1, repB2, repDone,
                   staleB0, staleB1, staleB3, staleB4, staleDone,
                   joinedMarks, joinedPayments, joinedDone,
                   m1PendingKept, m1Done,
                   m2cDroppedUnrec, m2cDone, m3Outcome, m3Done,
                   m4ServerSeq, m4ConflictSeq, m4Arrived, m4Shown, m4Dropped, m4Done,
                   s1UndoOrphaned, s1Done, s2SyncSettled, s2BillsPosted, s2PostedBeforeSync>>

\* --- Scenario 10 (M2c): Unrecoverable pruned command never dropped against recoverable one ---
CombineUnrecoverableCommand ==
    /\ scenario = 10 /\ ~m2cDone
    /\ m2cDone' = TRUE
    /\ m2cDroppedUnrec' = IF NeverDropUnrecoverable THEN FALSE ELSE TRUE
    /\ UNCHANGED <<scenario, billPaid, billPayment, billOtherMark, billDone,
                   autoPostedA, autoPostedB, autoEditedUnrel, autoSettled, autoKeptUnrel,
                   trimClearedA, trimEditedBoth, trimSettled, trimKeptUnrel,
                   viewsA, viewsB, srvLog, appliedA, appliedB, sentA, sentB, lookedA, resentA, doneA, doneB,
                   repB0, repB1, repB2, repDone,
                   staleB0, staleB1, staleB3, staleB4, staleDone,
                   joinedMarks, joinedPayments, joinedDone,
                   m1PendingKept, m1Done, m1WholeAccountKept, m1WholeDone,
                   m3Outcome, m3Done,
                   m4ServerSeq, m4ConflictSeq, m4Arrived, m4Shown, m4Dropped, m4Done,
                   s1UndoOrphaned, s1Done, s2SyncSettled, s2BillsPosted, s2PostedBeforeSync>>

\* --- Scenario 11 (M3): Destructive remote snapshot becomes ordinary conflict ---
ReceiveDestructiveSnapshot ==
    /\ scenario = 11 /\ ~m3Done
    /\ m3Done' = TRUE
    /\ m3Outcome' = IF DestructiveSnapshotIsConflict THEN "conflict" ELSE "stuck_error"
    /\ UNCHANGED <<scenario, billPaid, billPayment, billOtherMark, billDone,
                   autoPostedA, autoPostedB, autoEditedUnrel, autoSettled, autoKeptUnrel,
                   trimClearedA, trimEditedBoth, trimSettled, trimKeptUnrel,
                   viewsA, viewsB, srvLog, appliedA, appliedB, sentA, sentB, lookedA, resentA, doneA, doneB,
                   repB0, repB1, repB2, repDone,
                   staleB0, staleB1, staleB3, staleB4, staleDone,
                   joinedMarks, joinedPayments, joinedDone,
                   m1PendingKept, m1Done, m1WholeAccountKept, m1WholeDone,
                   m2cDroppedUnrec, m2cDone,
                   m4ServerSeq, m4ConflictSeq, m4Arrived, m4Shown, m4Dropped, m4Done,
                   s1UndoOrphaned, s1Done, s2SyncSettled, s2BillsPosted, s2PostedBeforeSync>>

\* --- Scenario 12 (M4): Open conflict is renewed when newer server batches arrive ---
SyncWhileConflictOpen ==
    /\ scenario = 12 /\ ~m4Arrived
    /\ m4Arrived' = TRUE
    /\ m4ServerSeq' = 2
    /\ m4ConflictSeq' = IF RenewConflictOnArrival THEN 2 ELSE 1
    /\ UNCHANGED <<scenario, billPaid, billPayment, billOtherMark, billDone,
                   autoPostedA, autoPostedB, autoEditedUnrel, autoSettled, autoKeptUnrel,
                   trimClearedA, trimEditedBoth, trimSettled, trimKeptUnrel,
                   viewsA, viewsB, srvLog, appliedA, appliedB, sentA, sentB, lookedA, resentA, doneA, doneB,
                   repB0, repB1, repB2, repDone,
                   staleB0, staleB1, staleB3, staleB4, staleDone,
                   joinedMarks, joinedPayments, joinedDone,
                   m1PendingKept, m1Done, m1WholeAccountKept, m1WholeDone,
                   m2cDroppedUnrec, m2cDone, m3Outcome, m3Done,
                   m4Shown, m4Dropped, m4Done,
                   s1UndoOrphaned, s1Done, s2SyncSettled, s2BillsPosted, s2PostedBeforeSync>>

\* --- Scenario 13 (M4): Open conflict drop list checked before Combine both executes ---
CombineWithDropCheck ==
    /\ scenario = 13 /\ ~m4Done
    /\ m4Done' = TRUE
    /\ m4Shown' = IF CheckDropListBeforeCombine THEN AllDrops ELSE m4Shown
    /\ m4Dropped' = AllDrops
    /\ UNCHANGED <<scenario, billPaid, billPayment, billOtherMark, billDone,
                   autoPostedA, autoPostedB, autoEditedUnrel, autoSettled, autoKeptUnrel,
                   trimClearedA, trimEditedBoth, trimSettled, trimKeptUnrel,
                   viewsA, viewsB, srvLog, appliedA, appliedB, sentA, sentB, lookedA, resentA, doneA, doneB,
                   repB0, repB1, repB2, repDone,
                   staleB0, staleB1, staleB3, staleB4, staleDone,
                   joinedMarks, joinedPayments, joinedDone,
                   m1PendingKept, m1Done, m1WholeAccountKept, m1WholeDone,
                   m2cDroppedUnrec, m2cDone, m3Outcome, m3Done,
                   m4ServerSeq, m4ConflictSeq, m4Arrived,
                   s1UndoOrphaned, s1Done, s2SyncSettled, s2BillsPosted, s2PostedBeforeSync>>

\* --- Scenario 14 (S1 / 7d42644ab): Undone command never paired with live command ---
CombineUndoneAgainstLive ==
    /\ scenario = 14 /\ ~s1Done
    /\ s1Done' = TRUE
    /\ s1UndoOrphaned' = IF NeverPairUndoneWithLive THEN FALSE ELSE TRUE
    /\ UNCHANGED <<scenario, billPaid, billPayment, billOtherMark, billDone,
                   autoPostedA, autoPostedB, autoEditedUnrel, autoSettled, autoKeptUnrel,
                   trimClearedA, trimEditedBoth, trimSettled, trimKeptUnrel,
                   viewsA, viewsB, srvLog, appliedA, appliedB, sentA, sentB, lookedA, resentA, doneA, doneB,
                   repB0, repB1, repB2, repDone,
                   staleB0, staleB1, staleB3, staleB4, staleDone,
                   joinedMarks, joinedPayments, joinedDone,
                   m1PendingKept, m1Done, m1WholeAccountKept, m1WholeDone,
                   m2cDroppedUnrec, m2cDone, m3Outcome, m3Done,
                   m4ServerSeq, m4ConflictSeq, m4Arrived, m4Shown, m4Dropped, m4Done,
                   s2SyncSettled, s2BillsPosted, s2PostedBeforeSync>>

\* --- Scenario 15 (S2 / 070a70897): Bills wait for the opening sync to settle ---
SettleOpeningSync ==
    /\ scenario = 15 /\ ~s2SyncSettled
    /\ s2SyncSettled' = TRUE
    /\ UNCHANGED <<scenario, billPaid, billPayment, billOtherMark, billDone,
                   autoPostedA, autoPostedB, autoEditedUnrel, autoSettled, autoKeptUnrel,
                   trimClearedA, trimEditedBoth, trimSettled, trimKeptUnrel,
                   viewsA, viewsB, srvLog, appliedA, appliedB, sentA, sentB, lookedA, resentA, doneA, doneB,
                   repB0, repB1, repB2, repDone,
                   staleB0, staleB1, staleB3, staleB4, staleDone,
                   joinedMarks, joinedPayments, joinedDone,
                   m1PendingKept, m1Done, m1WholeAccountKept, m1WholeDone,
                   m2cDroppedUnrec, m2cDone, m3Outcome, m3Done,
                   m4ServerSeq, m4ConflictSeq, m4Arrived, m4Shown, m4Dropped, m4Done,
                   s1UndoOrphaned, s1Done, s2BillsPosted, s2PostedBeforeSync>>

PostDueBills ==
    /\ scenario = 15 /\ ~s2BillsPosted
    /\ (s2SyncSettled \/ ~BillsWaitForOpeningSync)
    /\ s2BillsPosted' = TRUE
    /\ s2PostedBeforeSync' = ~s2SyncSettled
    /\ UNCHANGED <<scenario, billPaid, billPayment, billOtherMark, billDone,
                   autoPostedA, autoPostedB, autoEditedUnrel, autoSettled, autoKeptUnrel,
                   trimClearedA, trimEditedBoth, trimSettled, trimKeptUnrel,
                   viewsA, viewsB, srvLog, appliedA, appliedB, sentA, sentB, lookedA, resentA, doneA, doneB,
                   repB0, repB1, repB2, repDone,
                   staleB0, staleB1, staleB3, staleB4, staleDone,
                   joinedMarks, joinedPayments, joinedDone,
                   m1PendingKept, m1Done, m1WholeAccountKept, m1WholeDone,
                   m2cDroppedUnrec, m2cDone, m3Outcome, m3Done,
                   m4ServerSeq, m4ConflictSeq, m4Arrived, m4Shown, m4Dropped, m4Done,
                   s1UndoOrphaned, s1Done, s2SyncSettled>>

Next ==
    \/ PayAndCombineBill
    \/ RunIdenticalAuto
    \/ EditAfterAuto
    \/ CombineAfterAuto
    \/ TrimAndDiverge
    \/ CombineAfterTrim
    \/ BSendsViews
    \/ ASendsStaleViews
    \/ APullsCrossed
    \/ BPullsTail
    \/ CombineRepeatedMove
    \/ CombineStaleThirdDevice
    \/ CombineJoinedListPayment
    \/ RenewAndCarryPending
    \/ MergeWholeCopyUsedAccount
    \/ CombineUnrecoverableCommand
    \/ ReceiveDestructiveSnapshot
    \/ SyncWhileConflictOpen
    \/ CombineWithDropCheck
    \/ CombineUndoneAgainstLive
    \/ SettleOpeningSync
    \/ PostDueBills

Spec == Init /\ [][Next]_vars

-----------------------------------------------------------------------------
TypeOK ==
    /\ scenario \in 1..15
    /\ billPaid \in BOOLEAN
    /\ billPayment \in BOOLEAN
    /\ billOtherMark \in BOOLEAN
    /\ billDone \in BOOLEAN
    /\ autoPostedA \in BOOLEAN
    /\ autoPostedB \in BOOLEAN
    /\ autoEditedUnrel \in BOOLEAN
    /\ autoSettled \in BOOLEAN
    /\ autoKeptUnrel \in BOOLEAN
    /\ trimClearedA \in BOOLEAN
    /\ trimEditedBoth \in BOOLEAN
    /\ trimSettled \in BOOLEAN
    /\ trimKeptUnrel \in BOOLEAN
    /\ viewsA \subseteq AllViews
    /\ viewsB \subseteq AllViews
    /\ appliedA \in 0..3
    /\ appliedB \in 0..3
    /\ sentA \in BOOLEAN
    /\ sentB \in BOOLEAN
    /\ lookedA \in 0..3
    /\ resentA \in BOOLEAN
    /\ doneA \in BOOLEAN
    /\ doneB \in BOOLEAN
    /\ repB0 \in {493, 500}
    /\ repB1 \in {500, 510}
    /\ repB2 \in {500, 507}
    /\ repDone \in BOOLEAN
    /\ staleB0 \in {490, 500}
    /\ staleB1 \in {497, 500}
    /\ staleB3 \in {500, 510}
    /\ staleB4 \in {500, 503}
    /\ staleDone \in BOOLEAN
    /\ joinedMarks \subseteq AllBills
    /\ joinedPayments \subseteq AllBills
    /\ joinedDone \in BOOLEAN
    /\ m1PendingKept \in BOOLEAN
    /\ m1Done \in BOOLEAN
    /\ m1WholeAccountKept \in BOOLEAN
    /\ m1WholeDone \in BOOLEAN
    /\ m2cDroppedUnrec \in BOOLEAN
    /\ m2cDone \in BOOLEAN
    /\ m3Outcome \in M3Outcomes
    /\ m3Done \in BOOLEAN
    /\ m4ServerSeq \in 1..2
    /\ m4ConflictSeq \in 1..2
    /\ m4Arrived \in BOOLEAN
    /\ m4Shown \subseteq AllDrops
    /\ m4Dropped \subseteq AllDrops
    /\ m4Done \in BOOLEAN
    /\ s1UndoOrphaned \in BOOLEAN
    /\ s1Done \in BOOLEAN
    /\ s2SyncSettled \in BOOLEAN
    /\ s2BillsPosted \in BOOLEAN
    /\ s2PostedBeforeSync \in BOOLEAN

PaidMarkMatchesPayment ==
    (billPaid <=> billPayment) /\ billOtherMark

UnrelatedFollowupSurvivesIdenticalAuto ==
    autoSettled => autoKeptUnrel

TrimmedHistoryDoesNotDropUnrelatedEdit ==
    trimSettled => trimKeptUnrel

CrossedAutoMergeConverges ==
    (doneA /\ doneB) => (viewsA = viewsB /\ viewsA = AllViews)

RepeatedMovePreservesBudgetSum ==
    repDone => (repB0 + repB1 + repB2 = 1500)

StaleThirdDevicePreservesBudgetSum ==
    staleDone => (staleB0 + staleB1 + staleB3 + staleB4 = 2000)

JoinedListPaidMarksMatchPayments ==
    joinedDone => (joinedMarks = joinedPayments)

PendingNotForgotten ==
    m1Done => m1PendingKept

UsedAccountProtectedWholeCopy ==
    m1WholeDone => m1WholeAccountKept

UnrecoverableNotDropped ==
    m2cDone => ~m2cDroppedUnrec

DestructiveSnapshotBecomesConflict ==
    m3Done => (m3Outcome = "conflict")

OpenConflictRenewedOnArrival ==
    m4Arrived => (m4ConflictSeq = m4ServerSeq)

DroppedMatchesShown ==
    m4Done => (m4Dropped = m4Shown)

UndoneNeverPairedWithLive ==
    s1Done => ~s1UndoOrphaned

BillsWaitUntilSyncSettles ==
    s2BillsPosted => ~s2PostedBeforeSync
=============================================================================
