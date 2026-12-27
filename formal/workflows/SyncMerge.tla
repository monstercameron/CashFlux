------------------------------ MODULE SyncMerge ------------------------------
(* Formal model of CashFlux's four sync-merge safety rules across two devices: *)
(*   1. List marks belonging to a losing command go with that command          *)
(*      (internal/syncengine/lists.go: adjustListsForLosingCommands).          *)
(*   2. Identical automatic commands on both devices do not couple unrelated   *)
(*      follow-up edits (internal/syncengine/whole.go: filterIdenticalCommands)*)
(*   3. Old history cleared on one device (TrimHistory) does not look like new *)
(*      work on the other (internal/syncengine/whole.go: pendingAuditPartition)*)
(*   4. Crossed auto-merged values (alerts/views) are re-sent when an older    *)
(*      subset batch landed last on the server log                             *)
(*      (internal/syncengine/engine.go: resendCrossedServerValues).            *)
(*                                                                             *)
(* Each guard has a matching *.broken.cfg with an EXPECT invariant violation.  *)
EXTENDS Naturals, Sequences, FiniteSets

CONSTANTS
    RollbackLosingMark,
    IgnoreIdenticalAuto,
    OnlyPendingAuditIsNew,
    ResendCrossedAutoMerge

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
    doneB              \* BOOLEAN: B finished final pull

vars == <<billPaid, billPayment, billOtherMark, billDone,
          autoPostedA, autoPostedB, autoEditedUnrel, autoSettled, autoKeptUnrel,
          trimClearedA, trimEditedBoth, trimSettled, trimKeptUnrel,
          viewsA, viewsB, srvLog, appliedA, appliedB, sentA, sentB, lookedA, resentA, doneA, doneB>>

AllViews == {"va", "vb"}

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

\* --- Scenario 1: Bill payment vs bill rename ---
PayAndCombineBill ==
    /\ ~billDone
    /\ billDone' = TRUE
    \* A paid r0 (payment + paid mark) and marked r1; B renamed r0; B combines (PreferLocal).
    \* B's rename wins on r0, so A's payment is dropped.
    /\ billPayment' = FALSE
    /\ billPaid' = IF RollbackLosingMark THEN FALSE ELSE TRUE
    /\ billOtherMark' = TRUE
    /\ UNCHANGED <<autoPostedA, autoPostedB, autoEditedUnrel, autoSettled, autoKeptUnrel,
                   trimClearedA, trimEditedBoth, trimSettled, trimKeptUnrel,
                   viewsA, viewsB, srvLog, appliedA, appliedB, sentA, sentB, lookedA, resentA, doneA, doneB>>

\* --- Scenario 2: Identical automatic commands + unrelated follow-up edit ---
RunIdenticalAuto ==
    /\ ~autoPostedA
    /\ autoPostedA' = TRUE
    /\ autoPostedB' = TRUE
    /\ UNCHANGED <<billPaid, billPayment, billOtherMark, billDone,
                   autoEditedUnrel, autoSettled, autoKeptUnrel,
                   trimClearedA, trimEditedBoth, trimSettled, trimKeptUnrel,
                   viewsA, viewsB, srvLog, appliedA, appliedB, sentA, sentB, lookedA, resentA, doneA, doneB>>

EditAfterAuto ==
    /\ autoPostedA /\ autoPostedB /\ ~autoEditedUnrel
    /\ autoEditedUnrel' = TRUE
    /\ UNCHANGED <<billPaid, billPayment, billOtherMark, billDone,
                   autoPostedA, autoPostedB, autoSettled, autoKeptUnrel,
                   trimClearedA, trimEditedBoth, trimSettled, trimKeptUnrel,
                   viewsA, viewsB, srvLog, appliedA, appliedB, sentA, sentB, lookedA, resentA, doneA, doneB>>

CombineAfterAuto ==
    /\ autoEditedUnrel /\ ~autoSettled
    /\ autoSettled' = TRUE
    /\ autoKeptUnrel' = IF IgnoreIdenticalAuto THEN TRUE ELSE FALSE
    /\ UNCHANGED <<billPaid, billPayment, billOtherMark, billDone,
                   autoPostedA, autoPostedB, autoEditedUnrel,
                   trimClearedA, trimEditedBoth, trimSettled, trimKeptUnrel,
                   viewsA, viewsB, srvLog, appliedA, appliedB, sentA, sentB, lookedA, resentA, doneA, doneB>>

\* --- Scenario 3: Cleared old history on A vs untrimmed old history on B ---
TrimAndDiverge ==
    /\ ~trimClearedA
    /\ trimClearedA' = TRUE
    /\ trimEditedBoth' = TRUE
    /\ UNCHANGED <<billPaid, billPayment, billOtherMark, billDone,
                   autoPostedA, autoPostedB, autoEditedUnrel, autoSettled, autoKeptUnrel,
                   trimSettled, trimKeptUnrel,
                   viewsA, viewsB, srvLog, appliedA, appliedB, sentA, sentB, lookedA, resentA, doneA, doneB>>

CombineAfterTrim ==
    /\ trimEditedBoth /\ ~trimSettled
    /\ trimSettled' = TRUE
    /\ trimKeptUnrel' = IF OnlyPendingAuditIsNew THEN TRUE ELSE FALSE
    /\ UNCHANGED <<billPaid, billPayment, billOtherMark, billDone,
                   autoPostedA, autoPostedB, autoEditedUnrel, autoSettled, autoKeptUnrel,
                   trimClearedA, trimEditedBoth,
                   viewsA, viewsB, srvLog, appliedA, appliedB, sentA, sentB, lookedA, resentA, doneA, doneB>>

\* --- Scenario 4: Crossed auto-merge race (B sends between A's look and A's send) ---
BSendsViews ==
    /\ ~sentB
    /\ srvLog' = Append(srvLog, viewsB)
    /\ sentB' = TRUE
    /\ appliedB' = Len(srvLog) + 1
    /\ UNCHANGED <<billPaid, billPayment, billOtherMark, billDone,
                   autoPostedA, autoPostedB, autoEditedUnrel, autoSettled, autoKeptUnrel,
                   trimClearedA, trimEditedBoth, trimSettled, trimKeptUnrel,
                   viewsA, viewsB, appliedA, sentA, lookedA, resentA, doneA, doneB>>

ASendsStaleViews ==
    /\ ~sentA
    /\ sentB \* B raced in between A's look (0) and A's send
    /\ lookedA = 0
    /\ srvLog' = Append(srvLog, viewsA)
    /\ sentA' = TRUE
    /\ UNCHANGED <<billPaid, billPayment, billOtherMark, billDone,
                   autoPostedA, autoPostedB, autoEditedUnrel, autoSettled, autoKeptUnrel,
                   trimClearedA, trimEditedBoth, trimSettled, trimKeptUnrel,
                   viewsA, viewsB, appliedA, appliedB, sentB, lookedA, resentA, doneA, doneB>>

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
                   viewsB, appliedB, sentA, sentB, lookedA, doneB>>

BPullsTail ==
    /\ doneA /\ ~doneB
    /\ appliedB < Len(srvLog)
    /\ viewsB' = srvLog[Len(srvLog)]
    /\ appliedB' = Len(srvLog)
    /\ doneB' = TRUE
    /\ UNCHANGED <<billPaid, billPayment, billOtherMark, billDone,
                   autoPostedA, autoPostedB, autoEditedUnrel, autoSettled, autoKeptUnrel,
                   trimClearedA, trimEditedBoth, trimSettled, trimKeptUnrel,
                   viewsA, srvLog, appliedA, sentA, sentB, lookedA, resentA, doneA>>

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
=============================================================================
