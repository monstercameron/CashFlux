---- MODULE KeyRotation ----
(***************************************************************************)
(* Household key rotation across devices (internal/keyring and             *)
(* internal/syncengine).                                                   *)
(*                                                                         *)
(* A household encrypts synced change batches and compacted snapshots      *)
(* under a versioned workspace data key (epoch). The server stores the     *)
(* committed keyring envelope (current active key plus retained old keys   *)
(* needed to decrypt existing history), an append-only encrypted change    *)
(* log, and the latest compacted encrypted snapshot.                       *)
(*                                                                         *)
(* Rotation is two-step: a device first stages a new key envelope in       *)
(* memory (StageRotation) and then commits it to the server with a         *)
(* compare-and-swap on the current epoch (CommitKeyring). A crash forgets  *)
(* only uncommitted staged state.                                          *)
(*                                                                         *)
(* The five Check constants toggle each safety guard so dedicated          *)
(* *.broken.cfg runs prove every guard is required:                        *)
(*   CheckCommitBeforeRetire  old key retires only after the new keyring   *)
(*                            envelope is durably committed on the server  *)
(*   CheckRetainOldKeys       old keys remain in the keyring while any     *)
(*                            live server record or snapshot needs them    *)
(*   CheckEpochMatch          a stale-key device cannot push or overwrite  *)
(*                            with a mismatched epoch                      *)
(*   CheckKeepInFlight        in-flight local records from an old epoch    *)
(*                            are re-sealed on keyring refresh, never lost *)
(*   CheckKeyringCAS          concurrent rotations at the same epoch       *)
(*                            cannot overwrite each other's key            *)
(***************************************************************************)
EXTENDS Integers, Sequences, FiniteSets, TLC

CONSTANTS
    Devices,
    InitBy,
    MaxEpoch,
    MaxRecords,
    MaxCrashes,
    CheckCommitBeforeRetire,
    CheckRetainOldKeys,
    CheckEpochMatch,
    CheckKeepInFlight,
    CheckKeyringCAS

VARIABLES
    serverKey,   \* current active key committed on the server: [epoch, by]
    serverKeys,  \* set of keys currently retained in the server keyring
    log,         \* sequence of [id, by, key, atEpoch]
    snap,        \* [covers, key, atEpoch]
    devKey,      \* device -> active key used to seal new local records
    devKeys,     \* device -> set of keys known to this device
    staged,      \* device -> uncommitted rotated key in memory, or NoKey
    outbox,      \* device -> set of pending records [id, key]
    made,        \* total records created
    crashes      \* total device crashes

vars == <<serverKey, serverKeys, log, snap, devKey, devKeys, staged, outbox, made, crashes>>

InitKey == [epoch |-> 1, by |-> InitBy]
NoKey == [epoch |-> 0, by |-> InitBy]
Alike == Permutations(Devices)

LiveLogKeys == {log[i].key : i \in (snap.covers + 1)..Len(log)}
LiveSnapKeys == IF snap.covers > 0 THEN {snap.key} ELSE {}
LiveServerKeys == LiveLogKeys \cup LiveSnapKeys

AllOutboxIds == UNION {{r.id : r \in outbox[d]} : d \in Devices}
AllLogIds == {log[i].id : i \in 1..Len(log)}

Init ==
    /\ serverKey = InitKey
    /\ serverKeys = {InitKey}
    /\ log = <<>>
    /\ snap = [covers |-> 0, key |-> InitKey, atEpoch |-> 1]
    /\ devKey = [d \in Devices |-> InitKey]
    /\ devKeys = [d \in Devices |-> {InitKey}]
    /\ staged = [d \in Devices |-> NoKey]
    /\ outbox = [d \in Devices |-> {}]
    /\ made = 0
    /\ crashes = 0

\* A device records a local household edit sealed under its active key.
CreateRecord(d) ==
    /\ made < MaxRecords
    /\ made' = made + 1
    /\ outbox' = [outbox EXCEPT ![d] = @ \cup {[id |-> made + 1, key |-> devKey[d]]}]
    /\ UNCHANGED <<serverKey, serverKeys, log, snap, devKey, devKeys, staged, crashes>>

\* A device generates and wraps the next key epoch in memory before committing it.
StageRotation(d) ==
    /\ staged[d] = NoKey
    /\ devKey[d].epoch < MaxEpoch
    /\ staged' = [staged EXCEPT ![d] = [epoch |-> devKey[d].epoch + 1, by |-> d]]
    /\ UNCHANGED <<serverKey, serverKeys, log, snap, devKey, devKeys, outbox, made, crashes>>

\* A device commits its staged keyring envelope to the server.
CommitKeyring(d) ==
    /\ staged[d] # NoKey
    /\ IF CheckKeyringCAS
       THEN staged[d].epoch = serverKey.epoch + 1
       ELSE staged[d].epoch >= serverKey.epoch
    /\ LET nk == staged[d]
           nextKeys == IF CheckKeyringCAS
                       THEN serverKeys \cup {nk}
                       ELSE (serverKeys \ {k \in serverKeys : k.epoch = nk.epoch}) \cup {nk}
       IN /\ serverKey' = nk
          /\ serverKeys' = nextKeys
          /\ devKey' = [devKey EXCEPT ![d] = nk]
          /\ devKeys' = [devKeys EXCEPT ![d] = nextKeys]
          /\ staged' = [staged EXCEPT ![d] = NoKey]
    /\ UNCHANGED <<log, snap, outbox, made, crashes>>

\* A device fetches the latest committed keyring from the server and re-seals pending outbox work.
FetchKeyring(d) ==
    /\ devKey[d] # serverKey \/ devKeys[d] # serverKeys
    /\ devKey' = [devKey EXCEPT ![d] = serverKey]
    /\ devKeys' = [devKeys EXCEPT ![d] = serverKeys]
    /\ staged' = [staged EXCEPT ![d] = IF @ # NoKey /\ @.epoch <= serverKey.epoch THEN NoKey ELSE @]
    /\ outbox' = [outbox EXCEPT ![d] =
           IF CheckKeepInFlight
           THEN {[id |-> r.id, key |-> serverKey] : r \in @}
           ELSE {r \in @ : r.key = serverKey}]
    /\ UNCHANGED <<serverKey, serverKeys, log, snap, made, crashes>>

\* A device pushes one pending outbox record to the server change log.
PushRecord(d, r) ==
    /\ r \in outbox[d]
    /\ IF CheckEpochMatch
       THEN r.key = serverKey
       ELSE r.key \in serverKeys
    /\ log' = Append(log, [id |-> r.id, by |-> d, key |-> r.key, atEpoch |-> serverKey.epoch])
    /\ outbox' = [outbox EXCEPT ![d] = @ \ {r}]
    /\ UNCHANGED <<serverKey, serverKeys, snap, devKey, devKeys, staged, made, crashes>>

\* A device that can decrypt all live server data uploads a compacted snapshot under its active key.
PutSnapshot(d) ==
    /\ Len(log) > 0
    /\ (snap.covers < Len(log) \/ snap.key # devKey[d])
    /\ LiveServerKeys \subseteq devKeys[d]
    /\ (CheckEpochMatch => devKey[d] = serverKey)
    /\ snap' = [covers |-> Len(log), key |-> devKey[d], atEpoch |-> serverKey.epoch]
    /\ UNCHANGED <<serverKey, serverKeys, log, devKey, devKeys, staged, outbox, made, crashes>>

\* A device retires an old key version from the keyring once superseded and unused.
RetireKey(d, k) ==
    /\ k \in serverKeys
    /\ IF CheckCommitBeforeRetire
       THEN k.epoch < serverKey.epoch /\ devKey[d] = serverKey
       ELSE (k.epoch < serverKey.epoch /\ devKey[d] = serverKey)
            \/ (staged[d] # NoKey /\ k.epoch < staged[d].epoch)
    /\ (CheckRetainOldKeys => k \notin LiveServerKeys)
    /\ serverKeys' = serverKeys \ {k}
    /\ devKeys' = [devKeys EXCEPT ![d] = @ \ {k}]
    /\ UNCHANGED <<serverKey, log, snap, devKey, staged, outbox, made, crashes>>

\* A crash loses only uncommitted staged rotation state in memory.
Crash(d) ==
    /\ staged[d] # NoKey
    /\ crashes < MaxCrashes
    /\ staged' = [staged EXCEPT ![d] = NoKey]
    /\ crashes' = crashes + 1
    /\ UNCHANGED <<serverKey, serverKeys, log, snap, devKey, devKeys, outbox, made>>

Next ==
    \E d \in Devices :
        \/ CreateRecord(d)
        \/ StageRotation(d)
        \/ CommitKeyring(d)
        \/ FetchKeyring(d)
        \/ \E r \in outbox[d] : PushRecord(d, r)
        \/ PutSnapshot(d)
        \/ \E k \in serverKeys : RetireKey(d, k)
        \/ Crash(d)

Spec == Init /\ [][Next]_vars

\* The server's committed active key is never retired out from under the household.
ActiveKeyAlwaysRetained == serverKey \in serverKeys

\* Every live uncompacted log entry and the active snapshot remain decryptable via serverKeys.
LiveRecordsDecryptable == LiveServerKeys \subseteq serverKeys

\* No device with a stale key appends a mismatched-epoch record or overwrites with a stale snapshot.
NoStaleEpochWrite ==
    /\ \A i \in 1..Len(log) : log[i].key.epoch = log[i].atEpoch
    /\ \A i, j \in 1..Len(log) : i < j => log[i].key.epoch <= log[j].key.epoch
    /\ snap.covers > 0 => (snap.key.epoch = snap.atEpoch /\ snap.key.epoch >= log[snap.covers].key.epoch)

\* No locally created in-flight record is silently dropped across key rotations.
NoRecordLost == \A id \in 1..made : id \in (AllOutboxIds \cup AllLogIds)

\* Each epoch in the keyring maps to a single unique key.
UniqueEpochKey == \A k1, k2 \in serverKeys : k1.epoch = k2.epoch => k1 = k2

\* No record is appended twice to the log.
NoDuplicateLogRecords == \A i, j \in 1..Len(log) : i # j => log[i].id # log[j].id
====
