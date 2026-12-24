---- MODULE KernelCommit ----
(***************************************************************************)
(* The commit protocol of internal/kernel (docs/adr/0001-kernel.md).       *)
(*                                                                         *)
(* Commands read a versioned dataset, plan their changes and commit them   *)
(* in one step that is accepted only at the version they read. Code that   *)
(* does not go through the kernel (Outside) writes at any moment.          *)
(*                                                                         *)
(* A command here is a transfer: one unit leaves A and arrives at B, which *)
(* takes a separate read of each record. Worker w creates its transfer     *)
(* record under an id chosen beforehand, so submitting it again must not   *)
(* move money twice. A finished transfer can be undone from its receipt.   *)
(*                                                                         *)
(* The cache holds one entry per record with the version it is valid at.   *)
(* C is a record that commands read but never write, such as an exchange   *)
(* rate. A commit moves its entry to the new version when the entry was    *)
(* valid at the version the commit was planned on.                         *)
(*                                                                         *)
(* The transfer is a series of two commands that share one commit, as with *)
(* Kernel.Together: the first takes the unit out of A, the second puts it  *)
(* into B. Both stage on what the plan has read. The second can fail, and  *)
(* whoever runs the series may ignore that and go on to commit.            *)
(*                                                                         *)
(* CheckVersion, CheckId, CheckUndo, CheckAdvance and CheckFailed switch   *)
(* the guards off. The broken configurations use them to show that each is *)
(* needed.                                                                 *)
(***************************************************************************)
EXTENDS Integers, FiniteSets

CONSTANTS Workers, MaxVersion, MaxSubmits, CheckVersion, CheckId, CheckUndo, CheckAdvance, CheckFailed

A == "a"
B == "b"
C == "c"
Recs == {A, B, C}
None == -99

VARIABLES
    db,        \* balances
    made,      \* transfer records that exist
    version,   \* dataset version
    cache,     \* record -> [at, val]
    pc,        \* what each worker is doing
    base,      \* version each worker's plan started from
    seen,      \* what each worker's plan has read
    saw,       \* whether the plan found its transfer already made
    staged,    \* the records each worker's commands have staged
    failed,    \* whether one of each worker's commands has failed
    submits,   \* how often each worker submitted
    receipt,   \* before and after images of each worker's commit
    applied,   \* ghost: net transfers that took effect, per worker
    outside    \* ghost: what Outside added to each record

vars == <<db, made, version, cache, pc, base, seen, saw, staged, failed, submits, receipt, applied, outside>>

plans == <<staged, failed>>

NoReceipt == [before |-> [r \in Recs |-> None], after |-> [r \in Recs |-> None]]

Init ==
    /\ db = [r \in Recs |-> 0]
    /\ made = {}
    /\ version = 0
    /\ cache = [r \in Recs |-> [at |-> None, val |-> None]]
    /\ pc = [w \in Workers |-> "idle"]
    /\ base = [w \in Workers |-> 0]
    /\ seen = [w \in Workers |-> [r \in Recs |-> None]]
    /\ saw = [w \in Workers |-> FALSE]
    /\ staged = [w \in Workers |-> {}]
    /\ failed = [w \in Workers |-> FALSE]
    /\ submits = [w \in Workers |-> 0]
    /\ receipt = [w \in Workers |-> NoReceipt]
    /\ applied = [w \in Workers |-> 0]
    /\ outside = [r \in Recs |-> 0]

\* A write by code outside the kernel.
OutsideWrite(r) ==
    /\ version < MaxVersion
    /\ db' = [db EXCEPT ![r] = @ + 1]
    /\ outside' = [outside EXCEPT ![r] = @ + 1]
    /\ version' = version + 1
    /\ UNCHANGED <<made, cache, pc, base, seen, saw, plans, submits, receipt, applied>>

Begin(w) ==
    /\ pc[w] = "idle"
    /\ submits[w] < MaxSubmits
    /\ submits' = [submits EXCEPT ![w] = @ + 1]
    /\ base' = [base EXCEPT ![w] = version]
    /\ seen' = [seen EXCEPT ![w] = [r \in Recs |-> None]]
    /\ saw' = [saw EXCEPT ![w] = w \in made]
    /\ staged' = [staged EXCEPT ![w] = {}]
    /\ failed' = [failed EXCEPT ![w] = FALSE]
    /\ pc' = [pc EXCEPT ![w] = "plan"]
    /\ UNCHANGED <<db, made, version, cache, receipt, applied, outside>>

\* Start the same submission over, on the current version.
Restart(w) ==
    /\ base' = [base EXCEPT ![w] = version]
    /\ seen' = [seen EXCEPT ![w] = [r \in Recs |-> None]]
    /\ saw' = [saw EXCEPT ![w] = w \in made]
    /\ staged' = [staged EXCEPT ![w] = {}]
    /\ failed' = [failed EXCEPT ![w] = FALSE]
    /\ UNCHANGED <<db, made, version, pc, submits, receipt, applied, outside>>

Read(w, r) ==
    /\ pc[w] = "plan"
    /\ seen[w][r] = None
    /\ IF cache[r].at = base[w]
       THEN /\ seen' = [seen EXCEPT ![w][r] = cache[r].val]
            /\ UNCHANGED <<db, made, version, cache, pc, base, saw, plans, submits, receipt, applied, outside>>
       ELSE IF CheckVersion /\ version # base[w]
       THEN /\ Restart(w)
            /\ UNCHANGED cache
       ELSE /\ seen' = [seen EXCEPT ![w][r] = db[r]]
            /\ cache' = [cache EXCEPT ![r] = [at |-> base[w], val |-> db[r]]]
            /\ UNCHANGED <<db, made, version, pc, base, saw, plans, submits, receipt, applied, outside>>

\* One command of the series: the first stages A, the second B.
Stage(w, r) ==
    /\ pc[w] = "plan"
    /\ seen[w][r] # None
    /\ ~failed[w]
    /\ \/ r = A /\ staged[w] = {}
       \/ r = B /\ staged[w] = {A}
    /\ staged' = [staged EXCEPT ![w] = @ \cup {r}]
    /\ UNCHANGED <<db, made, version, cache, pc, base, seen, saw, failed, submits, receipt, applied, outside>>

\* The second command fails, and nobody looks at its error.
Fail(w) ==
    /\ pc[w] = "plan"
    /\ staged[w] = {A}
    /\ ~failed[w]
    /\ failed' = [failed EXCEPT ![w] = TRUE]
    /\ UNCHANGED <<db, made, version, cache, pc, base, seen, saw, staged, submits, receipt, applied, outside>>

\* The cache after a commit planned at version v wrote A and B.
Advanced(v) ==
    [r \in Recs |->
        IF r \in {A, B} THEN [at |-> None, val |-> None]
        ELSE IF cache[r].at = v \/ (~CheckAdvance /\ cache[r].at # None)
        THEN [cache[r] EXCEPT !.at = version + 1]
        ELSE cache[r]]

Commit(w) ==
    /\ pc[w] = "plan"
    /\ \A r \in Recs : seen[w][r] # None
    /\ (saw[w] /\ CheckId) \/ staged[w] = {A, B} \/ failed[w]
    /\ IF (saw[w] /\ CheckId) \/ (failed[w] /\ CheckFailed)
       THEN \* the transfer exists already, or a part of it failed: nothing is changed
            /\ pc' = [pc EXCEPT ![w] = "idle"]
            /\ UNCHANGED <<db, made, version, cache, base, seen, saw, plans, submits, receipt, applied, outside>>
       ELSE IF CheckVersion /\ version # base[w]
       THEN /\ Restart(w)
            /\ UNCHANGED cache
       ELSE /\ version < MaxVersion
            /\ LET after == [seen[w] EXCEPT ![A] = IF A \in staged[w] THEN @ - 1 ELSE @,
                                         ![B] = IF B \in staged[w] THEN @ + 1 ELSE @]
               IN /\ db' = [after EXCEPT ![C] = db[C]]
                  /\ receipt' = [receipt EXCEPT ![w] = [before |-> seen[w], after |-> after]]
            /\ made' = made \cup {w}
            /\ version' = version + 1
            /\ cache' = Advanced(base[w])
            /\ applied' = [applied EXCEPT ![w] = @ + 1]
            /\ pc' = [pc EXCEPT ![w] = "idle"]
            /\ UNCHANGED <<base, seen, saw, plans, submits, outside>>

\* Undo is one command too; its reads and its commit are at the same version, so it is one step.
Undo(w) ==
    /\ pc[w] = "idle"
    /\ receipt[w] # NoReceipt
    /\ version < MaxVersion
    /\ IF CheckUndo /\ \E r \in {A, B} : db[r] # receipt[w].after[r]
       THEN UNCHANGED vars
       ELSE /\ db' = [receipt[w].before EXCEPT ![C] = db[C]]
            /\ made' = made \ {w}
            /\ version' = version + 1
            /\ cache' = Advanced(version)
            /\ receipt' = [receipt EXCEPT ![w] = NoReceipt]
            /\ applied' = [applied EXCEPT ![w] = @ - 1]
            /\ UNCHANGED <<pc, base, seen, saw, plans, submits, outside>>

Next ==
    \/ \E r \in Recs : OutsideWrite(r)
    \/ \E w \in Workers : Begin(w) \/ Commit(w) \/ Undo(w) \/ Fail(w) \/ \E r \in Recs : Read(w, r) \/ Stage(w, r)

Spec == Init /\ [][Next]_vars

RECURSIVE Sum(_)
Sum(S) == IF S = {} THEN 0 ELSE LET w == CHOOSE x \in S : TRUE IN applied[w] + Sum(S \ {w})

----
\* Every write, by the kernel or outside it, is still there: nothing is lost or counted twice.
NothingLost ==
    /\ db[A] = outside[A] - Sum(Workers)
    /\ db[B] = outside[B] + Sum(Workers)
    /\ db[C] = outside[C]

\* Submitting the same form again does not repeat the transfer.
AtMostOnce == \A w \in Workers : applied[w] \in {0, 1} /\ (applied[w] = 1 <=> w \in made)

\* An entry that claims to be current is current.
CacheHonest == \A r \in Recs : cache[r].at = version => cache[r].val = db[r]
====
