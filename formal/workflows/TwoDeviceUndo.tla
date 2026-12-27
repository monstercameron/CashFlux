---------------------------- MODULE TwoDeviceUndo ----------------------------
(* Two-device workflow Undo (including ActionApplyRules) over CashFlux's real  *)
(* server sync protocol:                                                       *)
(* internal/kernel/workflows/effects.go (applyRules),                          *)
(* internal/kernel/undo.go (Undo, onlyOwn), internal/kernel/history.go,        *)
(* internal/syncengine/reconcile.go (ReconcileBatches, MergeDatasets),         *)
(* internal/syncengine/whole.go (keepWhole).                                   *)
(*                                                                             *)
(* A device runs a workflow with ActionApplyRules on uncategorized             *)
(* transactions, while another device can concurrently edit a transaction's    *)
(* category, and either device can Undo the batch and Sync through a shared    *)
(* server:                                                                     *)
(*   - SyncClean: auto-merge when local pending and server changes are         *)
(*     disjoint (ReconcileBatches finds no colliding keys).                    *)
(*   - SyncConflict: pause in conflict when both sides changed a record        *)
(*     (never silently overwrite with a "newer edit wins" rule).               *)
(*   - Resolve: user chooses "here", "server", "combine_local", or             *)
(*     "combine_server" (MergeDatasets + keepWhole taking coupled batches as   *)
(*     a whole from the preferred side).                                       *)
(*                                                                             *)
(* Seven guards keep both devices consistent, each with a broken config:       *)
(*   FillOnlyEmpty   - applyRules fills only uncategorized transactions        *)
(*   CheckCurrent    - Undo refuses when any batch transaction changed since   *)
(*   AtomicUndo      - Undo reverts all batch transactions or none             *)
(*   DetectConflict  - Sync pauses in conflict on overlap (no silent clobber)  *)
(*   WholeBatchMerge - Combine takes a colliding Undo/Apply batch as a whole   *)
(*   KeepAuditTrail  - Clean sync keeps both devices' audit trails             *)
(*   SameUndoId      - Undo derives a deterministic id from the batch entry    *)
EXTENDS Naturals, FiniteSets

CONSTANTS
    Devices,
    Txns,
    MaxClock,
    FillOnlyEmpty,
    CheckCurrent,
    AtomicUndo,
    DetectConflict,
    WholeBatchMerge,
    KeepAuditTrail,
    SameUndoId

VARIABLES
    clock,          \* global monotonic timestamp counter (0..MaxClock)
    cat,            \* device -> [txn -> "none" | "rule" | "user"]
    ts,             \* device -> [txn -> 0..MaxClock], revision of last write
    pending,        \* device -> subset of Txns modified locally since last sync
    pendingBatch,   \* device -> whether an atomic apply/undo ran since last sync
    conflict,       \* device -> whether paused in a sync conflict awaiting Resolve
    srvCat,         \* server -> [txn -> "none" | "rule" | "user"]
    srvTs,          \* server -> [txn -> 0..MaxClock]
    srvAudit,       \* server -> set of audit entries
    snapSince,      \* device -> whether server received a snapshot since device's last sync
    baseTs,         \* device -> server's srvTs at device's last sync
    applied,        \* whether the applyRules batch has run
    applyTs,        \* timestamp of the applyRules batch (0 before it runs)
    batch,          \* subset of Txns modified by the applyRules batch
    preExisting,    \* ghost: Txns that already had "user" when applyRules ran
    audit,          \* device -> set of audit entries <<kind, idOrTxn, seq>>
    undoClobbered,  \* ghost: Undo overwrote a transaction modified since applyRules
    silentOverwrite,\* ghost: SyncClean overwrote a colliding local edit unasked
    droppedAudit    \* ghost: SyncClean dropped a device's non-conflicting audit entry

vars == <<clock, cat, ts, pending, pendingBatch, conflict, srvCat, srvTs, srvAudit, snapSince, baseTs,
          applied, applyTs, batch, preExisting, audit, undoClobbered, silentOverwrite, droppedAudit>>

Categories == {"none", "rule", "user"}
Choices == {"here", "server", "combine_local", "combine_server"}
Entries ==
    ({"apply"} \X {"shared"} \X {0})
    \cup ({"undo"} \X (Devices \cup {"shared"}) \X {0})
    \cup ({"edit"} \X Txns \X (1..MaxClock))

HasApply(d) == <<"apply", "shared", 0>> \in audit[d]
UndoEntries(d) == {e \in audit[d] : e[1] = "undo"}
HasUndo(d) == UndoEntries(d) /= {}
SrvHasUndo == {e \in srvAudit : e[1] = "undo"} /= {}
SrvChanged(d) == {t \in Txns : srvTs[t] /= baseTs[d][t]}

Init ==
    /\ clock = 0
    /\ cat = [d \in Devices |-> [t \in Txns |-> "none"]]
    /\ ts = [d \in Devices |-> [t \in Txns |-> 0]]
    /\ pending = [d \in Devices |-> {}]
    /\ pendingBatch = [d \in Devices |-> FALSE]
    /\ conflict = [d \in Devices |-> FALSE]
    /\ srvCat = [t \in Txns |-> "none"]
    /\ srvTs = [t \in Txns |-> 0]
    /\ srvAudit = {}
    /\ snapSince = [d \in Devices |-> FALSE]
    /\ baseTs = [d \in Devices |-> [t \in Txns |-> 0]]
    /\ applied = FALSE
    /\ applyTs = 0
    /\ batch = {}
    /\ preExisting = {}
    /\ audit = [d \in Devices |-> {}]
    /\ undoClobbered = FALSE
    /\ silentOverwrite = FALSE
    /\ droppedAudit = FALSE

(* A workflow runs ActionApplyRules, filling uncategorized transactions in     *)
(* one atomic commit and recording an audit entry.                             *)
ApplyRules(d) ==
    LET c == clock + 1
        touched == IF FillOnlyEmpty THEN {t \in Txns : cat[d][t] = "none"} ELSE Txns
        entry == <<"apply", "shared", 0>>
    IN
    /\ ~conflict[d]
    /\ ~applied
    /\ clock < MaxClock
    /\ touched /= {}
    /\ LET newCat == [t \in Txns |-> IF t \in touched THEN "rule" ELSE cat[d][t]]
           newTs  == [t \in Txns |-> IF t \in touched THEN c ELSE ts[d][t]]
       IN /\ cat' = [cat EXCEPT ![d] = newCat]
          /\ ts' = [ts EXCEPT ![d] = newTs]
          /\ pending' = [pending EXCEPT ![d] = @ \cup touched]
          /\ pendingBatch' = [pendingBatch EXCEPT ![d] = TRUE]
    /\ applied' = TRUE
    /\ applyTs' = c
    /\ batch' = touched
    /\ preExisting' = {t \in Txns : cat[d][t] = "user"}
    /\ audit' = [audit EXCEPT ![d] = @ \cup {entry}]
    /\ clock' = c
    /\ UNCHANGED <<conflict, srvCat, srvTs, srvAudit, snapSince, baseTs, undoClobbered, silentOverwrite, droppedAudit>>

(* A user manually sets a transaction's category on device d.                  *)
UserEdit(d, t) ==
    LET c == clock + 1
        entry == <<"edit", t, c>>
    IN
    /\ ~conflict[d]
    /\ clock < MaxClock
    /\ cat[d][t] /= "user"
    /\ cat' = [cat EXCEPT ![d][t] = "user"]
    /\ ts' = [ts EXCEPT ![d][t] = c]
    /\ pending' = [pending EXCEPT ![d] = @ \cup {t}]
    /\ audit' = [audit EXCEPT ![d] = @ \cup {entry}]
    /\ clock' = c
    /\ UNCHANGED <<pendingBatch, conflict, srvCat, srvTs, srvAudit, snapSince, baseTs, applied, applyTs, batch, preExisting, undoClobbered, silentOverwrite, droppedAudit>>

(* Device d undoes the applyRules batch. With CheckCurrent and AtomicUndo,     *)
(* Undo succeeds only when every batch transaction still matches the batch,    *)
(* reverting all of them and appending a deterministic Undo audit entry.       *)
Undo(d) ==
    LET stale == {t \in batch : cat[d][t] /= "rule" \/ ts[d][t] /= applyTs}
        revert == IF CheckCurrent THEN batch \ stale ELSE batch
        entry == <<"undo", IF SameUndoId THEN "shared" ELSE d, 0>>
        c == clock + 1
    IN
    /\ ~conflict[d]
    /\ clock < MaxClock
    /\ HasApply(d)
    /\ ~HasUndo(d)
    /\ revert /= {}
    /\ (CheckCurrent /\ AtomicUndo) => stale = {}
    /\ LET newCat == [t \in Txns |-> IF t \in revert THEN "none" ELSE cat[d][t]]
           newTs  == [t \in Txns |-> IF t \in revert THEN c ELSE ts[d][t]]
           complete == (~CheckCurrent \/ stale = {})
       IN /\ cat' = [cat EXCEPT ![d] = newCat]
          /\ ts' = [ts EXCEPT ![d] = newTs]
          /\ pending' = [pending EXCEPT ![d] = @ \cup revert]
          /\ pendingBatch' = [pendingBatch EXCEPT ![d] = TRUE]
          /\ audit' = IF complete THEN [audit EXCEPT ![d] = @ \cup {entry}] ELSE audit
          /\ undoClobbered' = (undoClobbered \/ (~CheckCurrent /\ stale /= {}))
    /\ clock' = c
    /\ UNCHANGED <<conflict, srvCat, srvTs, srvAudit, snapSince, baseTs, applied, applyTs, batch, preExisting, silentOverwrite, droppedAudit>>

(* Device d syncs cleanly with the server when either:                         *)
(*   (a) server published a snapshot and d has no pending edits (fast-forward) *)
(*   (b) no snapshot crossed, and any overlapping edits produced the exact     *)
(*       same final value on both devices (identical edits auto-merge without  *)
(*       a conflict and deduplicate the redundant local edit audit entry in    *)
(*       favor of the server's equivalent entry; non-duplicate local audit     *)
(*       entries are always preserved).                                        *)
SyncClean(d) ==
    /\ ~conflict[d]
    /\ LET locCh == pending[d]
           srvCh == SrvChanged(d)
           overlap == locCh \cap srvCh
           realOverlap == {t \in overlap : cat[d][t] /= srvCat[t]}
           sameOverlap == {t \in overlap : cat[d][t] = srvCat[t]}
           snapFF == snapSince[d] /\ locCh = {}
           snapCross == snapSince[d] /\ locCh /= {}
           mergedCat == IF snapFF THEN srvCat
                        ELSE [t \in Txns |-> IF t \in locCh /\ t \notin overlap THEN cat[d][t] ELSE srvCat[t]]
           mergedTs  == IF snapFF THEN srvTs
                        ELSE [t \in Txns |-> IF t \in locCh /\ t \notin overlap THEN ts[d][t] ELSE srvTs[t]]
           deduped == {e \in audit[d] :
                          e[1] = "edit" /\ e[2] \in sameOverlap /\
                          \E s \in srvAudit : s[1] = "edit" /\ s[2] = e[2]}
           keptLocal == audit[d] \ deduped
           mergedAudit == IF snapFF THEN srvAudit
                          ELSE IF KeepAuditTrail THEN keptLocal \cup srvAudit ELSE srvAudit
       IN /\ (locCh /= {} \/ srvCh /= {} \/ snapFF)
          /\ DetectConflict => (realOverlap = {} /\ ~snapCross)
          /\ cat' = [cat EXCEPT ![d] = mergedCat]
          /\ ts' = [ts EXCEPT ![d] = mergedTs]
          /\ pending' = [pending EXCEPT ![d] = {}]
          /\ pendingBatch' = [pendingBatch EXCEPT ![d] = FALSE]
          /\ srvCat' = mergedCat
          /\ srvTs' = mergedTs
          /\ srvAudit' = mergedAudit
          /\ snapSince' = [snapSince EXCEPT ![d] = FALSE]
          /\ audit' = [audit EXCEPT ![d] = mergedAudit]
          /\ baseTs' = [baseTs EXCEPT ![d] = mergedTs]
          /\ silentOverwrite' = (silentOverwrite \/ (realOverlap /= {} \/ snapCross))
          /\ droppedAudit' = (droppedAudit \/ (~snapFF /\ ~(keptLocal \subseteq mergedAudit)))
    /\ UNCHANGED <<clock, conflict, applied, applyTs, batch, preExisting, undoClobbered>>

(* Device d detects overlapping local and server edits with different values   *)
(* (or a remote snapshot crossing local edits) and pauses in conflict.         *)
SyncConflict(d) ==
    /\ ~conflict[d]
    /\ ((\E t \in pending[d] \cap SrvChanged(d) : cat[d][t] /= srvCat[t]) \/ (snapSince[d] /\ pending[d] /= {}))
    /\ conflict' = [conflict EXCEPT ![d] = TRUE]
    /\ UNCHANGED <<clock, cat, ts, pending, pendingBatch, srvCat, srvTs, srvAudit, snapSince, baseTs, applied, applyTs, batch, preExisting, audit, undoClobbered, silentOverwrite, droppedAudit>>

(* User resolves device d's conflict by choosing "here", "server",             *)
(* "combine_local", or "combine_server". With WholeBatchMerge = TRUE, an       *)
(* overlapping applyRules or Undo batch is taken as a whole (with its audit    *)
(* entry) from the preferred side; when both devices undid the same batch,     *)
(* both undo audit entries merge by ID (requiring SameUndoId).                 *)
Resolve(d, choice) ==
    /\ conflict[d]
    /\ choice \in Choices
    /\ LET locCh == pending[d]
           srvCh == SrvChanged(d)
           colliding == locCh \cap srvCh
           batchCollides == (pendingBatch[d] \/ (srvCh \cap batch /= {}) \/ snapSince[d]) /\ ((colliding \cap batch /= {}) \/ snapSince[d])
           wholeComp == IF WholeBatchMerge /\ batchCollides THEN colliding \cup batch ELSE colliding
           takeLocal(t) ==
               CASE choice = "here" -> TRUE
                 [] choice = "server" -> FALSE
                 [] choice = "combine_local" ->
                      (t \in locCh) \/ (t \in wholeComp)
                 [] choice = "combine_server" ->
                      (t \in locCh) /\ (t \notin wholeComp)
           mergedCat == [t \in Txns |-> IF takeLocal(t) THEN cat[d][t] ELSE srvCat[t]]
           mergedTs  == [t \in Txns |-> IF takeLocal(t) THEN ts[d][t] ELSE srvTs[t]]
           bothUndid == HasUndo(d) /\ SrvHasUndo
           localWonBatch ==
               CASE choice = "here" -> TRUE
                 [] choice = "server" -> FALSE
                 [] choice = "combine_local" -> TRUE
                 [] choice = "combine_server" -> FALSE
           keepFromLocal ==
               {e \in audit[d] :
                   \/ e \in srvAudit
                   \/ (e[1] = "edit" /\ e[2] \in locCh /\ takeLocal(e[2]))
                   \/ (e[1] \in {"apply", "undo"} /\ (localWonBatch \/ bothUndid))}
           keepFromServer ==
               {e \in srvAudit :
                   \/ e \in audit[d]
                   \/ (e[1] = "edit" /\ ~takeLocal(e[2]))
                   \/ (e[1] \in {"apply", "undo"} /\ (~localWonBatch \/ bothUndid))}
           mergedAudit ==
               CASE choice = "here" -> audit[d]
                 [] choice = "server" -> srvAudit
                 [] choice = "combine_local" ->
                      IF KeepAuditTrail THEN keepFromLocal \cup keepFromServer ELSE audit[d]
                 [] choice = "combine_server" ->
                      IF KeepAuditTrail THEN keepFromLocal \cup keepFromServer ELSE srvAudit
           publishes == choice /= "server"
       IN /\ cat' = [cat EXCEPT ![d] = mergedCat]
          /\ ts' = [ts EXCEPT ![d] = mergedTs]
          /\ pending' = [pending EXCEPT ![d] = {}]
          /\ pendingBatch' = [pendingBatch EXCEPT ![d] = FALSE]
          /\ conflict' = [conflict EXCEPT ![d] = FALSE]
          /\ audit' = [audit EXCEPT ![d] = mergedAudit]
          /\ srvCat' = IF publishes THEN mergedCat ELSE srvCat
          /\ srvTs' = IF publishes THEN mergedTs ELSE srvTs
          /\ srvAudit' = IF publishes THEN mergedAudit ELSE srvAudit
          /\ snapSince' = IF publishes THEN [x \in Devices |-> x /= d] ELSE [snapSince EXCEPT ![d] = FALSE]
          /\ baseTs' = [baseTs EXCEPT ![d] = mergedTs]
          /\ UNCHANGED <<clock, applied, applyTs, batch, preExisting, undoClobbered, silentOverwrite, droppedAudit>>

Next ==
    \E d \in Devices :
        \/ ApplyRules(d)
        \/ Undo(d)
        \/ \E t \in Txns : UserEdit(d, t)
        \/ SyncClean(d)
        \/ SyncConflict(d)
        \/ \E c \in Choices : Resolve(d, c)

Spec == Init /\ [][Next]_vars

-----------------------------------------------------------------------------
TypeOK ==
    /\ clock \in 0..MaxClock
    /\ cat \in [Devices -> [Txns -> Categories]]
    /\ ts \in [Devices -> [Txns -> 0..MaxClock]]
    /\ pending \in [Devices -> SUBSET Txns]
    /\ pendingBatch \in [Devices -> BOOLEAN]
    /\ conflict \in [Devices -> BOOLEAN]
    /\ srvCat \in [Txns -> Categories]
    /\ srvTs \in [Txns -> 0..MaxClock]
    /\ srvAudit \subseteq Entries
    /\ snapSince \in [Devices -> BOOLEAN]
    /\ baseTs \in [Devices -> [Txns -> 0..MaxClock]]
    /\ applied \in BOOLEAN
    /\ applyTs \in 0..MaxClock
    /\ batch \in SUBSET Txns
    /\ preExisting \in SUBSET Txns
    /\ audit \in [Devices -> SUBSET Entries]
    /\ undoClobbered \in BOOLEAN
    /\ silentOverwrite \in BOOLEAN
    /\ droppedAudit \in BOOLEAN

(* applyRules never overwrites a transaction that already has a category.      *)
RuleRespectsExisting == batch \cap preExisting = {}

(* Undo never clobbers a transaction that was edited since applyRules ran.     *)
UndoRespectsEdits == ~undoClobbered

(* While the applyRules batch still stands (not undone), no transaction in     *)
(* the batch has been half-reverted back to uncategorized.                     *)
StandingBatchIntact ==
    \A d \in Devices, t \in batch :
        (HasApply(d) /\ ~HasUndo(d)) => cat[d][t] /= "none"

(* Sync never silently overwrites a colliding edit without pausing in conflict *)
(* so the person can choose how to settle it.                                  *)
NoSilentOverwrite == ~silentOverwrite

(* Clean sync never drops a device's audit trail.                              *)
AuditTrailPreserved == ~droppedAudit

(* Concurrent Undo on both devices converges to a single Undo audit entry.     *)
OneUndoEntryPerBatch ==
    \A d \in Devices : Cardinality(UndoEntries(d)) <= 1
=============================================================================
