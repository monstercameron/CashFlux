---- MODULE KernelCommit ----
(***************************************************************************)
(* The commit protocol and kept-answer cache (kernel.Cached) of            *)
(* internal/kernel (docs/adr/0001-kernel.md, internal/kernel/kernel.go,    *)
(* cache.go, derived.go, undo.go).                                         *)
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
(* The table cache holds one entry per record with the version it is valid *)
(* at. C is a record that commands read but never write, such as an        *)
(* exchange rate. A commit moves its entry to the new version when the     *)
(* entry was valid at the version the commit was planned on.               *)
(*                                                                         *)
(* The derived cache (kernel.Cached) keeps worked-out answers with the     *)
(* tables they depend on: answer A depends on table A (written by Commit   *)
(* and Undo), and answer C depends on table C (written only by Outside).   *)
(* A reader calculates an answer on a miss (StartCalc -> FinishCalc) and   *)
(* only stores it if neither the storage version nor the cache generation  *)
(* moved during the calculation. On Commit and Undo, kept answers that     *)
(* depend on a touched table are dropped and untouched answers advance     *)
(* only from the commit's base version. A failed save (SaveFail) leaves    *)
(* the database, version, and kept answers unchanged.                      *)
(*                                                                         *)
(* The transfer is a series of two commands that share one commit, as with *)
(* Kernel.Together: the first takes the unit out of A, the second puts it  *)
(* into B. Both stage on what the plan has read. The second can fail, and  *)
(* whoever runs the series may ignore that and go on to commit.            *)
(*                                                                         *)
(* CheckVersion, CheckId, CheckUndo, CheckAdvance, CheckFailed,            *)
(* CheckDerivedDep, CheckDerivedAdvance, CheckDerivedInFlight,             *)
(* CheckDerivedUndo and CheckDerivedSave switch each guard off one at a    *)
(* time in the broken configurations to show that each is needed.          *)
(***************************************************************************)
EXTENDS Integers, FiniteSets

CONSTANTS
    Workers, MaxVersion, MaxSubmits, MaxCalcs, MaxSaveFails,
    CheckVersion, CheckId, CheckUndo, CheckAdvance, CheckFailed,
    CheckDerivedDep, CheckDerivedAdvance, CheckDerivedInFlight,
    CheckDerivedUndo, CheckDerivedSave

A == "a"
B == "b"
C == "c"
Recs == {A, B, C}
DerivedKeys == {A, C}
None == -99

VARIABLES
    db,        \* balances
    made,      \* transfer records that exist
    version,   \* dataset version
    cache,     \* record -> [at, val]
    derived,   \* derived key -> [at, val] (kernel.Cached)
    cacheSeq,  \* derived cache generation counter (c.seq)
    calc,      \* in-flight kernel.Cached build: [busy, key, base, seq, val]
    calcs,     \* how many Cached builds have started
    saveFails, \* how many storage.Commit failures have occurred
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

vars == <<db, made, version, cache, derived, cacheSeq, calc, calcs, saveFails,
          pc, base, seen, saw, staged, failed, submits, receipt, applied, outside>>

plans == <<staged, failed>>
derivedVars == <<derived, cacheSeq, calc, calcs, saveFails>>

NoReceipt == [before |-> [r \in Recs |-> None], after |-> [r \in Recs |-> None]]
NoCalc == [busy |-> FALSE, key |-> A, base |-> 0, seq |-> 0, val |-> None]

Init ==
    /\ db = [r \in Recs |-> 0]
    /\ made = {}
    /\ version = 0
    /\ cache = [r \in Recs |-> [at |-> None, val |-> None]]
    /\ derived = [k \in DerivedKeys |-> [at |-> None, val |-> None]]
    /\ cacheSeq = 0
    /\ calc = NoCalc
    /\ calcs = 0
    /\ saveFails = 0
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
    /\ UNCHANGED <<made, cache, derivedVars, pc, base, seen, saw, plans, submits, receipt, applied>>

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
    /\ UNCHANGED <<db, made, version, cache, derivedVars, receipt, applied, outside>>

\* Start the same submission over, on the current version.
Restart(w) ==
    /\ base' = [base EXCEPT ![w] = version]
    /\ seen' = [seen EXCEPT ![w] = [r \in Recs |-> None]]
    /\ saw' = [saw EXCEPT ![w] = w \in made]
    /\ staged' = [staged EXCEPT ![w] = {}]
    /\ failed' = [failed EXCEPT ![w] = FALSE]
    /\ UNCHANGED <<db, made, version, derivedVars, pc, submits, receipt, applied, outside>>

Read(w, r) ==
    /\ pc[w] = "plan"
    /\ seen[w][r] = None
    /\ IF cache[r].at = base[w]
       THEN /\ seen' = [seen EXCEPT ![w][r] = cache[r].val]
            /\ UNCHANGED <<db, made, version, cache, derivedVars, pc, base, saw, plans, submits, receipt, applied, outside>>
       ELSE IF CheckVersion /\ version # base[w]
       THEN /\ Restart(w)
            /\ UNCHANGED cache
       ELSE /\ seen' = [seen EXCEPT ![w][r] = db[r]]
            /\ cache' = [cache EXCEPT ![r] = [at |-> base[w], val |-> db[r]]]
            /\ UNCHANGED <<db, made, version, derivedVars, pc, base, saw, plans, submits, receipt, applied, outside>>

\* One command of the series: the first stages A, the second B.
Stage(w, r) ==
    /\ pc[w] = "plan"
    /\ seen[w][r] # None
    /\ ~failed[w]
    /\ \/ r = A /\ staged[w] = {}
       \/ r = B /\ staged[w] = {A}
    /\ staged' = [staged EXCEPT ![w] = @ \cup {r}]
    /\ UNCHANGED <<db, made, version, cache, derivedVars, pc, base, seen, saw, failed, submits, receipt, applied, outside>>

\* The second command fails, and nobody looks at its error.
Fail(w) ==
    /\ pc[w] = "plan"
    /\ staged[w] = {A}
    /\ ~failed[w]
    /\ failed' = [failed EXCEPT ![w] = TRUE]
    /\ UNCHANGED <<db, made, version, cache, derivedVars, pc, base, seen, saw, staged, submits, receipt, applied, outside>>

\* The table cache after a commit planned at version v wrote A and B.
Advanced(v) ==
    [r \in Recs |->
        IF r \in {A, B} THEN [at |-> None, val |-> None]
        ELSE IF cache[r].at = v \/ (~CheckAdvance /\ cache[r].at # None)
        THEN [cache[r] EXCEPT !.at = version + 1]
        ELSE cache[r]]

\* The derived cache (kernel.Cached) after a commit or undo planned at version v wrote A and B.
\* Mirrors advanceDerivedLocked in internal/kernel/derived.go.
AdvanceDerived(v, checkDep) ==
    [k \in DerivedKeys |->
        IF k \in {A, B} THEN
            IF checkDep THEN [at |-> None, val |-> None]
            ELSE IF derived[k].at = v THEN [derived[k] EXCEPT !.at = version + 1]
            ELSE derived[k]
        ELSE IF derived[k].at = v \/ (~CheckDerivedAdvance /\ derived[k].at # None)
        THEN [derived[k] EXCEPT !.at = version + 1]
        ELSE [at |-> None, val |-> None]]

NextSeq == IF MaxCalcs > 0 THEN cacheSeq + 1 ELSE cacheSeq

Commit(w) ==
    /\ pc[w] = "plan"
    /\ \A r \in Recs : seen[w][r] # None
    /\ (saw[w] /\ CheckId) \/ staged[w] = {A, B} \/ failed[w]
    /\ IF (saw[w] /\ CheckId) \/ (failed[w] /\ CheckFailed)
       THEN \* the transfer exists already, or a part of it failed: nothing is changed
            /\ pc' = [pc EXCEPT ![w] = "idle"]
            /\ UNCHANGED <<db, made, version, cache, derivedVars, base, seen, saw, plans, submits, receipt, applied, outside>>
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
            /\ derived' = AdvanceDerived(base[w], CheckDerivedDep)
            /\ cacheSeq' = NextSeq
            /\ applied' = [applied EXCEPT ![w] = @ + 1]
            /\ pc' = [pc EXCEPT ![w] = "idle"]
            /\ UNCHANGED <<base, seen, saw, plans, submits, outside, calc, calcs, saveFails>>

\* Storage refuses to save the staged changes (e.g. disk/I/O error in storage.Commit).
\* Nothing is written to db or version, and staged values must never enter derived.
SaveFail(w) ==
    /\ pc[w] = "plan"
    /\ \A r \in Recs : seen[w][r] # None
    /\ staged[w] = {A, B}
    /\ ~(saw[w] /\ CheckId)
    /\ ~failed[w]
    /\ saveFails < MaxSaveFails
    /\ pc' = [pc EXCEPT ![w] = "idle"]
    /\ saveFails' = saveFails + 1
    /\ derived' = IF CheckDerivedSave
                  THEN derived
                  ELSE [derived EXCEPT ![A] = [at |-> version, val |-> seen[w][A] - 1]]
    /\ UNCHANGED <<db, made, version, cache, cacheSeq, calc, calcs, base, seen, saw, plans, submits, receipt, applied, outside>>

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
            /\ derived' = AdvanceDerived(version, CheckDerivedUndo)
            /\ cacheSeq' = NextSeq
            /\ receipt' = [receipt EXCEPT ![w] = NoReceipt]
            /\ applied' = [applied EXCEPT ![w] = @ - 1]
            /\ UNCHANGED <<pc, base, seen, saw, plans, submits, outside, calc, calcs, saveFails>>

\* A reader starts computing a kept answer (kernel.Cached miss on table k).
StartCalc(k) ==
    /\ ~calc.busy
    /\ calcs < MaxCalcs
    /\ derived[k].at # version
    /\ calc' = [busy |-> TRUE, key |-> k, base |-> version, seq |-> cacheSeq, val |-> db[k]]
    /\ calcs' = calcs + 1
    /\ UNCHANGED <<db, made, version, cache, derived, cacheSeq, saveFails, pc, base, seen, saw, plans, submits, receipt, applied, outside>>

\* The reader finishes computing the kept answer (putDerived in internal/kernel/derived.go).
\* It keeps the answer only if neither storage version nor cacheSeq moved during calculation.
FinishCalc ==
    /\ calc.busy
    /\ calc' = NoCalc
    /\ derived' = IF ~CheckDerivedInFlight \/ (calc.base = version /\ calc.seq = cacheSeq)
                  THEN [derived EXCEPT ![calc.key] = [at |-> version, val |-> calc.val]]
                  ELSE derived
    /\ UNCHANGED <<db, made, version, cache, cacheSeq, calcs, saveFails, pc, base, seen, saw, plans, submits, receipt, applied, outside>>

Next ==
    \/ \E r \in Recs : OutsideWrite(r)
    \/ \E k \in DerivedKeys : StartCalc(k)
    \/ FinishCalc
    \/ \E w \in Workers :
        \/ Begin(w) \/ Commit(w) \/ SaveFail(w) \/ Undo(w) \/ Fail(w)
        \/ \E r \in Recs : Read(w, r) \/ Stage(w, r)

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

\* A table-cache entry that claims to be current is current.
CacheHonest == \A r \in Recs : cache[r].at = version => cache[r].val = db[r]

\* A kept answer (kernel.Cached) valid at the current version matches the tables it depends on.
DerivedHonest == \A k \in DerivedKeys : derived[k].at = version => derived[k].val = db[k]
====
