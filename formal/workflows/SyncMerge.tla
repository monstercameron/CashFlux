------------------------------ MODULE SyncMerge ------------------------------
(* Formal model of CashFlux's seven sync-merge safety rules across devices:    *)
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
(*                                                                             *)
(* Each guard has a matching *.broken.cfg with an EXPECT invariant violation.  *)
EXTENDS Naturals, Sequences, FiniteSets

CONSTANTS
    RollbackLosingMark,
    IgnoreIdenticalAuto,
    OnlyPendingAuditIsNew,
    ResendCrossedAutoMerge,
    SharedHistoryNeverMasksRepeat,
    CoupleStaleDroppedCommands,
    DeltaRollbackInJoinedList

VARIABLES
    \* Scenario 1: bill payment + paid mark vs bill rename.
    billPaid,          \* BOOLEAN: bill r0 paid mark on merged/live state
    billPayment,       \* BOOLEAN: bill r0 payment transaction present
    billOtherMark,     \* BOOLEAN: unrelated bill r1 paid mark present
    billDone,          \* BOOLEAN: bill conflict settled

    \* Scenario 2: identical auto-post on both devices + follow-up edit on A.
    autoPostedA,       \* BOOLEAN: A auto-posted due bill
    autoPostedB,       \* BOOLEAN: B auto-posted same due bill
    autoEditedUnrel,   \* BOOLEAN: A edited unrelated record u1 alongside auto record
    autoSettled,       \* BOOLEAN: combine finished
    autoKeptUnrel,     \* BOOLEAN: A's unrelated edit survived combine

    \* Scenario 3: old shared history entry trimmed on A, still on B.
    trimClearedA,      \* BOOLEAN: A ran TrimHistory removing oldBatch(c1, u2)
    trimEditedBoth,    \* BOOLEAN: A edited u2 + c1; B edited c1
    trimSettled,       \* BOOLEAN: combine finished
    trimKeptUnrel,     \* BOOLEAN: A's unrelated u2 edit survived combine

    \* Scenario 4: crossed auto-merge race on views (A has {va}, B has {va, vb}).
    viewsA,            \* subset of {"va", "vb"} on device A
    viewsB,            \* subset of {"va", "vb"} on device B
    srvLog,            \* sequence of view sets appended to server log
    appliedA,          \* Nat: prefix of srvLog applied on A
    appliedB,          \* Nat: prefix of srvLog applied on B
    sentA,             \* BOOLEAN: A already sent its initial batch
    sentB,             \* BOOLEAN: B already sent its initial batch
    lookedA,           \* Nat: server head A saw before sending
    resentA,           \* BOOLEAN: A already re-sent crossed joined value
    doneA,             \* BOOLEAN: A finished final pull
    doneB,             \* BOOLEAN: B finished final pull

    \* Scenario 5 (N1): move 10 (b0->b1), undo, sync, repeat on A vs move 7 (b0->b2) on B.
    repB0, repB1, repB2,
    repDone,

    \* Scenario 6 (N2): B moves 10 (b0->b3) synced to C; A drops B; C moves 3 (b1->b4) and combines.
    staleB0, staleB1, staleB3, staleB4,
    staleDone,

    \* Scenario 7 (N3): joined paid list {r0, r1, r2}; C renames r2 dropping B's r2 payment.
    joinedMarks,
    joinedPayments,
    joinedDone

vars == <<billPaid, billPayment, billOtherMark, billDone,
          autoPostedA, autoPostedB, autoEditedUnrel, autoSettled, autoKeptUnrel,
          trimClearedA, trimEditedBoth, trimSettled, trimKeptUnrel,
          viewsA, viewsB, srvLog, appliedA, appliedB, sentA, sentB, lookedA, resentA, doneA, doneB,
          repB0, repB1, repB2, repDone,
          staleB0, staleB1, staleB3, staleB4, staleDone,
          joinedMarks, joinedPayments, joinedDone>>

AllViews == {"va", "vb"}
AllBills == {"r0", "r1", "r2"}

Init ==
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

\* --- Scenario 1: Bill payment vs bill rename ---
PayAndCombineBill ==
    /\ ~billDone
    /\ billDone' = TRUE
    /\ billPayment' = FALSE
    /\ billPaid' = IF RollbackLosingMark THEN FALSE ELSE TRUE
    /\ billOtherMark' = TRUE
    /\ UNCHANGED <<autoPostedA, autoPostedB, autoEditedUnrel, autoSettled, autoKeptUnrel,
                   trimClearedA, trimEditedBoth, trimSettled, trimKeptUnrel,
                   viewsA, viewsB, srvLog, appliedA, appliedB, sentA, sentB, lookedA, resentA, doneA, doneB,
                   repB0, repB1, repB2, repDone,
                   staleB0, staleB1, staleB3, staleB4, staleDone,
                   joinedMarks, joinedPayments, joinedDone>>

\* --- Scenario 2: Identical automatic commands + unrelated follow-up edit ---
RunIdenticalAuto ==
    /\ ~autoPostedA
    /\ autoPostedA' = TRUE
    /\ autoPostedB' = TRUE
    /\ UNCHANGED <<billPaid, billPayment, billOtherMark, billDone,
                   autoEditedUnrel, autoSettled, autoKeptUnrel,
                   trimClearedA, trimEditedBoth, trimSettled, trimKeptUnrel,
                   viewsA, viewsB, srvLog, appliedA, appliedB, sentA, sentB, lookedA, resentA, doneA, doneB,
                   repB0, repB1, repB2, repDone,
                   staleB0, staleB1, staleB3, staleB4, staleDone,
                   joinedMarks, joinedPayments, joinedDone>>

EditAfterAuto ==
    /\ autoPostedA /\ autoPostedB /\ ~autoEditedUnrel
    /\ autoEditedUnrel' = TRUE
    /\ UNCHANGED <<billPaid, billPayment, billOtherMark, billDone,
                   autoPostedA, autoPostedB, autoSettled, autoKeptUnrel,
                   trimClearedA, trimEditedBoth, trimSettled, trimKeptUnrel,
                   viewsA, viewsB, srvLog, appliedA, appliedB, sentA, sentB, lookedA, resentA, doneA, doneB,
                   repB0, repB1, repB2, repDone,
                   staleB0, staleB1, staleB3, staleB4, staleDone,
                   joinedMarks, joinedPayments, joinedDone>>

CombineAfterAuto ==
    /\ autoEditedUnrel /\ ~autoSettled
    /\ autoSettled' = TRUE
    /\ autoKeptUnrel' = IF IgnoreIdenticalAuto THEN TRUE ELSE FALSE
    /\ UNCHANGED <<billPaid, billPayment, billOtherMark, billDone,
                   autoPostedA, autoPostedB, autoEditedUnrel,
                   trimClearedA, trimEditedBoth, trimSettled, trimKeptUnrel,
                   viewsA, viewsB, srvLog, appliedA, appliedB, sentA, sentB, lookedA, resentA, doneA, doneB,
                   repB0, repB1, repB2, repDone,
                   staleB0, staleB1, staleB3, staleB4, staleDone,
                   joinedMarks, joinedPayments, joinedDone>>

\* --- Scenario 3: Cleared old history on A vs untrimmed old history on B ---
TrimAndDiverge ==
    /\ ~trimClearedA
    /\ trimClearedA' = TRUE
    /\ trimEditedBoth' = TRUE
    /\ UNCHANGED <<billPaid, billPayment, billOtherMark, billDone,
                   autoPostedA, autoPostedB, autoEditedUnrel, autoSettled, autoKeptUnrel,
                   trimSettled, trimKeptUnrel,
                   viewsA, viewsB, srvLog, appliedA, appliedB, sentA, sentB, lookedA, resentA, doneA, doneB,
                   repB0, repB1, repB2, repDone,
                   staleB0, staleB1, staleB3, staleB4, staleDone,
                   joinedMarks, joinedPayments, joinedDone>>

CombineAfterTrim ==
    /\ trimEditedBoth /\ ~trimSettled
    /\ trimSettled' = TRUE
    /\ trimKeptUnrel' = IF OnlyPendingAuditIsNew THEN TRUE ELSE FALSE
    /\ UNCHANGED <<billPaid, billPayment, billOtherMark, billDone,
                   autoPostedA, autoPostedB, autoEditedUnrel, autoSettled, autoKeptUnrel,
                   trimClearedA, trimEditedBoth,
                   viewsA, viewsB, srvLog, appliedA, appliedB, sentA, sentB, lookedA, resentA, doneA, doneB,
                   repB0, repB1, repB2, repDone,
                   staleB0, staleB1, staleB3, staleB4, staleDone,
                   joinedMarks, joinedPayments, joinedDone>>

\* --- Scenario 4: Crossed auto-merge race (B sends between A's look and A's send) ---
BSendsViews ==
    /\ ~sentB
    /\ srvLog' = Append(srvLog, viewsB)
    /\ sentB' = TRUE
    /\ appliedB' = Len(srvLog) + 1
    /\ UNCHANGED <<billPaid, billPayment, billOtherMark, billDone,
                   autoPostedA, autoPostedB, autoEditedUnrel, autoSettled, autoKeptUnrel,
                   trimClearedA, trimEditedBoth, trimSettled, trimKeptUnrel,
                   viewsA, viewsB, appliedA, sentA, lookedA, resentA, doneA, doneB,
                   repB0, repB1, repB2, repDone,
                   staleB0, staleB1, staleB3, staleB4, staleDone,
                   joinedMarks, joinedPayments, joinedDone>>

ASendsStaleViews ==
    /\ ~sentA
    /\ sentB
    /\ lookedA = 0
    /\ srvLog' = Append(srvLog, viewsA)
    /\ sentA' = TRUE
    /\ UNCHANGED <<billPaid, billPayment, billOtherMark, billDone,
                   autoPostedA, autoPostedB, autoEditedUnrel, autoSettled, autoKeptUnrel,
                   trimClearedA, trimEditedBoth, trimSettled, trimKeptUnrel,
                   viewsA, viewsB, appliedA, appliedB, sentB, lookedA, resentA, doneA, doneB,
                   repB0, repB1, repB2, repDone,
                   staleB0, staleB1, staleB3, staleB4, staleDone,
                   joinedMarks, joinedPayments, joinedDone>>

APullsCrossed ==
    /\ sentA /\ sentB /\ ~doneA
    /\ LET joined == viewsA \cup viewsB
           tail == srvLog[Len(srvLog)]
           needsResend == ResendCrossedAutoMerge /\ (tail /= joined) /\ ~resentA
       IN /\ viewsA' = joined
          /\ srvLog' = IF needsResend THEN Append(srvLog, joined) ELSE srvLog
          /\ appliedA' = IF needsResend THEN Len(srvLog) + 1 ELSE Len(srvLog)
          /\ resentA' = (resentA \/ needsResend)
          /\ doneA' = TRUE
    /\ UNCHANGED <<billPaid, billPayment, billOtherMark, billDone,
                   autoPostedA, autoPostedB, autoEditedUnrel, autoSettled, autoKeptUnrel,
                   trimClearedA, trimEditedBoth, trimSettled, trimKeptUnrel,
                   viewsB, appliedB, sentA, sentB, lookedA, doneB,
                   repB0, repB1, repB2, repDone,
                   staleB0, staleB1, staleB3, staleB4, staleDone,
                   joinedMarks, joinedPayments, joinedDone>>

BPullsTail ==
    /\ doneA /\ ~doneB
    /\ appliedB < Len(srvLog)
    /\ viewsB' = srvLog[Len(srvLog)]
    /\ appliedB' = Len(srvLog)
    /\ doneB' = TRUE
    /\ UNCHANGED <<billPaid, billPayment, billOtherMark, billDone,
                   autoPostedA, autoPostedB, autoEditedUnrel, autoSettled, autoKeptUnrel,
                   trimClearedA, trimEditedBoth, trimSettled, trimKeptUnrel,
                   viewsA, srvLog, appliedA, sentA, sentB, lookedA, resentA, doneA,
                   repB0, repB1, repB2, repDone,
                   staleB0, staleB1, staleB3, staleB4, staleDone,
                   joinedMarks, joinedPayments, joinedDone>>

\* --- Scenario 5 (N1): Repeated move after undo vs overlapping move ---
CombineRepeatedMove ==
    /\ ~repDone
    /\ repDone' = TRUE
    \* B moved 7 (b0: 500->493, b2: 500->507) and wins; A repeated 10 (b0: 500->490, b1: 500->510).
    \* When shared history masks A's repeat, b1 keeps A's 510 while b0 takes B's 493 (sum 1510).
    /\ repB0' = 493
    /\ repB1' = IF SharedHistoryNeverMasksRepeat THEN 500 ELSE 510
    /\ repB2' = 507
    /\ UNCHANGED <<billPaid, billPayment, billOtherMark, billDone,
                   autoPostedA, autoPostedB, autoEditedUnrel, autoSettled, autoKeptUnrel,
                   trimClearedA, trimEditedBoth, trimSettled, trimKeptUnrel,
                   viewsA, viewsB, srvLog, appliedA, appliedB, sentA, sentB, lookedA, resentA, doneA, doneB,
                   staleB0, staleB1, staleB3, staleB4, staleDone,
                   joinedMarks, joinedPayments, joinedDone>>

\* --- Scenario 6 (N2): Third device C still holds B's dropped move ---
CombineStaleThirdDevice ==
    /\ ~staleDone
    /\ staleDone' = TRUE
    \* Server has A's move (b0=500, b1=498, b3=502, b4=500); C has B's stale move (b0=490, b3=510)
    \* plus C's own move of 3 (b1=497, b4=503). Coupling B's stale move keeps b0 and b3 together.
    /\ staleB0' = IF CoupleStaleDroppedCommands THEN 490 ELSE 500
    /\ staleB1' = 497
    /\ staleB3' = 510
    /\ staleB4' = 503
    /\ UNCHANGED <<billPaid, billPayment, billOtherMark, billDone,
                   autoPostedA, autoPostedB, autoEditedUnrel, autoSettled, autoKeptUnrel,
                   trimClearedA, trimEditedBoth, trimSettled, trimKeptUnrel,
                   viewsA, viewsB, srvLog, appliedA, appliedB, sentA, sentB, lookedA, resentA, doneA, doneB,
                   repB0, repB1, repB2, repDone,
                   joinedMarks, joinedPayments, joinedDone>>

\* --- Scenario 7 (N3): Joined paid list walked back when B's payment loses ---
CombineJoinedListPayment ==
    /\ ~joinedDone
    /\ joinedDone' = TRUE
    \* Walking back through A's r0 entry over {r0, r1, r2}:
    \* delta rollback leaves {r1, r2}, so B's r2 entry is found and rolled back.
    \* Overwriting with A's before={r1} hides r2, leaving r2 marked paid without its payment.
    /\ LET afterWalkA == IF DeltaRollbackInJoinedList THEN joinedMarks \ {"r0"} ELSE {"r1"}
           foundR2 == "r2" \in afterWalkA
       IN /\ joinedPayments' = {"r0", "r1"}
          /\ joinedMarks' = IF foundR2 THEN joinedMarks \ {"r2"} ELSE joinedMarks
    /\ UNCHANGED <<billPaid, billPayment, billOtherMark, billDone,
                   autoPostedA, autoPostedB, autoEditedUnrel, autoSettled, autoKeptUnrel,
                   trimClearedA, trimEditedBoth, trimSettled, trimKeptUnrel,
                   viewsA, viewsB, srvLog, appliedA, appliedB, sentA, sentB, lookedA, resentA, doneA, doneB,
                   repB0, repB1, repB2, repDone,
                   staleB0, staleB1, staleB3, staleB4, staleDone>>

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

Spec == Init /\ [][Next]_vars

-----------------------------------------------------------------------------
TypeOK ==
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

(* A due date is marked as paid if and only if its payment is in the books,   *)
(* and unrelated marks stay intact.                                            *)
PaidMarkMatchesPayment ==
    (billPaid <=> billPayment) /\ billOtherMark

(* Identical automatic commands never pull down unrelated follow-up edits.     *)
UnrelatedFollowupSurvivesIdenticalAuto ==
    autoSettled => autoKeptUnrel

(* Old history cleared on one device never pulls down unrelated edits.         *)
TrimmedHistoryDoesNotDropUnrelatedEdit ==
    trimSettled => trimKeptUnrel

(* After a crossed auto-merge race, both devices converge with all views.      *)
CrossedAutoMergeConverges ==
    (doneA /\ doneB) => (viewsA = viewsB /\ viewsA = AllViews)

(* N1: Repeating a command after undoing it never invents or loses budget money. *)
RepeatedMovePreservesBudgetSum ==
    repDone => (repB0 + repB1 + repB2 = 1500)

(* N2: A third device holding a dropped command never invents or loses budget money. *)
StaleThirdDevicePreservesBudgetSum ==
    staleDone => (staleB0 + staleB1 + staleB3 + staleB4 = 2000)

(* N3: Rolling back a losing payment from a joined list removes its paid mark. *)
JoinedListPaidMarksMatchPayments ==
    joinedDone => (joinedMarks = joinedPayments)
=============================================================================
