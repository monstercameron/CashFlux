---------------------------- MODULE TwoDeviceUndo ----------------------------
(* Two-device workflow Undo (including ActionApplyRules):                      *)
(* internal/kernel/workflows/effects.go (applyRules),                          *)
(* internal/kernel/undo.go (Undo, onlyOwn), internal/kernel/history.go.        *)
(*                                                                             *)
(* A device runs a workflow with ActionApplyRules on uncategorized             *)
(* transactions, while another device can concurrently edit a transaction's    *)
(* category, and either device can Undo the batch and Sync with the other.     *)
(*                                                                             *)
(* Six guards keep both devices consistent without clobbering newer edits or   *)
(* losing the audit trail:                                                     *)
(*   FillOnlyEmpty   - applyRules fills only uncategorized transactions        *)
(*   CheckCurrent    - Undo refuses when any batch transaction changed since   *)
(*   AtomicUndo      - Undo reverts all batch transactions or none             *)
(*   NewerWinsOnSync - Sync keeps the newer per-record write (never clobbers)  *)
(*   KeepAuditTrail  - Undo appends and Sync unions audit entries              *)
(*   SameUndoId      - Undo derives a deterministic id from the batch entry    *)
EXTENDS Naturals, FiniteSets

CONSTANTS
    Devices,
    Txns,
    MaxClock,
    FillOnlyEmpty,
    CheckCurrent,
    AtomicUndo,
    NewerWinsOnSync,
    KeepAuditTrail,
    SameUndoId

VARIABLES
    clock,         \* global monotonic timestamp counter (0..MaxClock)
    cat,           \* device -> [txn -> "none" | "rule" | "user"]
    ts,            \* device -> [txn -> 0..MaxClock], timestamp of last write
    maxTs,         \* ghost: highest timestamp ever held per device and txn
    applied,       \* whether the applyRules batch has run
    applyTs,       \* timestamp of the applyRules batch (0 before it runs)
    batch,         \* subset of Txns modified by the applyRules batch
    preExisting,   \* ghost: Txns that already had "user" when applyRules ran
    audit,         \* device -> set of audit entries <<kind, idOrTxn, seq>>
    recorded,      \* ghost: device -> audit entries created locally on device
    undoClobbered  \* ghost: whether Undo overwrote a transaction modified since

vars == <<clock, cat, ts, maxTs, applied, applyTs, batch, preExisting, audit, recorded, undoClobbered>>

Categories == {"none", "rule", "user"}
Entries ==
    ({"apply"} \X {"shared"} \X {0})
    \cup ({"undo"} \X (Devices \cup {"shared"}) \X {0})
    \cup ({"edit"} \X Txns \X (1..MaxClock))

Max(a, b) == IF a >= b THEN a ELSE b
HasApply(d) == <<"apply", "shared", 0>> \in audit[d]
UndoEntries(d) == {e \in audit[d] : e[1] = "undo"}
HasUndo(d) == UndoEntries(d) /= {}

Init ==
    /\ clock = 0
    /\ cat = [d \in Devices |-> [t \in Txns |-> "none"]]
    /\ ts = [d \in Devices |-> [t \in Txns |-> 0]]
    /\ maxTs = [d \in Devices |-> [t \in Txns |-> 0]]
    /\ applied = FALSE
    /\ applyTs = 0
    /\ batch = {}
    /\ preExisting = {}
    /\ audit = [d \in Devices |-> {}]
    /\ recorded = [d \in Devices |-> {}]
    /\ undoClobbered = FALSE

(* A workflow runs ActionApplyRules, filling uncategorized transactions in     *)
(* one atomic commit and recording an audit entry.                             *)
ApplyRules(d) ==
    LET c == clock + 1
        touched == IF FillOnlyEmpty THEN {t \in Txns : cat[d][t] = "none"} ELSE Txns
        entry == <<"apply", "shared", 0>>
    IN
    /\ ~applied
    /\ clock < MaxClock
    /\ touched /= {}
    /\ LET newCat == [t \in Txns |-> IF t \in touched THEN "rule" ELSE cat[d][t]]
           newTs == [t \in Txns |-> IF t \in touched THEN c ELSE ts[d][t]]
       IN /\ cat' = [cat EXCEPT ![d] = newCat]
          /\ ts' = [ts EXCEPT ![d] = newTs]
          /\ maxTs' = [maxTs EXCEPT ![d] = [t \in Txns |-> Max(@[t], newTs[t])]]
    /\ applied' = TRUE
    /\ applyTs' = c
    /\ batch' = touched
    /\ preExisting' = {t \in Txns : cat[d][t] = "user"}
    /\ audit' = [audit EXCEPT ![d] = @ \cup {entry}]
    /\ recorded' = [recorded EXCEPT ![d] = @ \cup {entry}]
    /\ clock' = c
    /\ UNCHANGED undoClobbered

(* A user manually sets a transaction's category on device d.                  *)
UserEdit(d, t) ==
    LET c == clock + 1
        entry == <<"edit", t, c>>
    IN
    /\ clock < MaxClock
    /\ cat[d][t] /= "user"
    /\ cat' = [cat EXCEPT ![d][t] = "user"]
    /\ ts' = [ts EXCEPT ![d][t] = c]
    /\ maxTs' = [maxTs EXCEPT ![d][t] = Max(@, c)]
    /\ audit' = [audit EXCEPT ![d] = @ \cup {entry}]
    /\ recorded' = [recorded EXCEPT ![d] = @ \cup {entry}]
    /\ clock' = c
    /\ UNCHANGED <<applied, applyTs, batch, preExisting, undoClobbered>>

(* Device d undoes the applyRules batch. With CheckCurrent and AtomicUndo,     *)
(* Undo succeeds only when every batch transaction still matches the batch,    *)
(* reverting all of them and appending a deterministic Undo audit entry.       *)
Undo(d) ==
    LET stale == {t \in batch : cat[d][t] /= "rule" \/ ts[d][t] /= applyTs}
        revert == IF CheckCurrent THEN batch \ stale ELSE batch
        entry == <<"undo", IF SameUndoId THEN "shared" ELSE d, 0>>
        c == clock + 1
    IN
    /\ clock < MaxClock
    /\ HasApply(d)
    /\ ~HasUndo(d)
    /\ revert /= {}
    /\ (CheckCurrent /\ AtomicUndo) => stale = {}
    /\ LET newCat == [t \in Txns |-> IF t \in revert THEN "none" ELSE cat[d][t]]
           newTs == [t \in Txns |-> IF t \in revert THEN c ELSE ts[d][t]]
           complete == (~CheckCurrent \/ stale = {})
       IN /\ cat' = [cat EXCEPT ![d] = newCat]
          /\ ts' = [ts EXCEPT ![d] = newTs]
          /\ maxTs' = [maxTs EXCEPT ![d] = [t \in Txns |-> Max(@[t], newTs[t])]]
          /\ audit' = IF complete THEN [audit EXCEPT ![d] = @ \cup {entry}] ELSE audit
          /\ recorded' = IF complete THEN [recorded EXCEPT ![d] = @ \cup {entry}] ELSE recorded
          /\ undoClobbered' = (undoClobbered \/ (~CheckCurrent /\ stale /= {}))
    /\ clock' = c
    /\ UNCHANGED <<applied, applyTs, batch, preExisting>>

(* Device to merges state from device from: per-record newer-write-wins,       *)
(* and set-union of audit trails.                                              *)
Sync(from, to) ==
    /\ from /= to
    /\ LET take(t) == ts[from][t] > 0 /\ (~NewerWinsOnSync \/ ts[from][t] > ts[to][t])
           newCat == [t \in Txns |-> IF take(t) THEN cat[from][t] ELSE cat[to][t]]
           newTs == [t \in Txns |-> IF take(t) THEN ts[from][t] ELSE ts[to][t]]
       IN /\ cat' = [cat EXCEPT ![to] = newCat]
          /\ ts' = [ts EXCEPT ![to] = newTs]
          /\ maxTs' = [maxTs EXCEPT ![to] = [t \in Txns |-> Max(@[t], newTs[t])]]
          /\ audit' = [audit EXCEPT ![to] = IF KeepAuditTrail THEN @ \cup audit[from] ELSE audit[from]]
    /\ UNCHANGED <<clock, applied, applyTs, batch, preExisting, recorded, undoClobbered>>

Next ==
    \E d \in Devices :
        \/ ApplyRules(d)
        \/ Undo(d)
        \/ \E t \in Txns : UserEdit(d, t)
        \/ \E other \in Devices : Sync(d, other)

Spec == Init /\ [][Next]_vars

-----------------------------------------------------------------------------
TypeOK ==
    /\ clock \in 0..MaxClock
    /\ cat \in [Devices -> [Txns -> Categories]]
    /\ ts \in [Devices -> [Txns -> 0..MaxClock]]
    /\ maxTs \in [Devices -> [Txns -> 0..MaxClock]]
    /\ applied \in BOOLEAN
    /\ applyTs \in 0..MaxClock
    /\ batch \in SUBSET Txns
    /\ preExisting \in SUBSET Txns
    /\ audit \in [Devices -> SUBSET Entries]
    /\ recorded \in [Devices -> SUBSET Entries]
    /\ undoClobbered \in BOOLEAN

(* applyRules never overwrites a transaction that already has a category.      *)
RuleRespectsExisting == batch \cap preExisting = {}

(* Undo never clobbers a transaction that was edited since applyRules ran.     *)
UndoRespectsEdits == ~undoClobbered

(* While the applyRules batch still stands (not undone), no transaction in     *)
(* the batch has been half-reverted back to uncategorized.                     *)
StandingBatchIntact ==
    \A d \in Devices, t \in batch :
        (HasApply(d) /\ ~HasUndo(d)) => cat[d][t] /= "none"

(* Sync never lets an older write (such as an offline Undo) regress a newer    *)
(* edit made on another device.                                                *)
SyncNeverRegresses ==
    \A d \in Devices, t \in Txns : ts[d][t] = maxTs[d][t]

(* Neither Undo nor Sync ever drops a device's audit trail.                    *)
AuditTrailPreserved ==
    \A d \in Devices : recorded[d] \subseteq audit[d]

(* Concurrent Undo on both devices converges to a single Undo audit entry.     *)
OneUndoEntryPerBatch ==
    \A d \in Devices : Cardinality(UndoEntries(d)) <= 1
=============================================================================
