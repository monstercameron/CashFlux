---- MODULE HouseholdSync ----
(***************************************************************************)
(* Household sync lifecycle for deleted households and refused server      *)
(* writes (internal/websync, internal/syncengine).                         *)
(*                                                                         *)
(* Models a single synced device interacting with a remote household:      *)
(*   - Local edits queued while a delete or write is in flight,            *)
(*   - Server refuses DeleteServerCopy -> local sync state restores        *)
(*     cleanly and concurrent in-flight edits remain queued (never lost),  *)
(*   - Server returns WORKSPACE_DELETED -> automatic sync and listener     *)
(*     halt immediately, user is shown the reason, no retry storm occurs,  *)
(*     and local data stays intact and accessible after Turn Off Sync      *)
(*     (StopSync),                                                         *)
(*   - Refused server writes (409 / 412 / 403 / 5xx) -> outbox entries     *)
(*     are preserved with no silent data drop.                             *)
(***************************************************************************)
EXTENDS Integers

CONSTANTS
    MaxEdits,
    MaxRefusals,
    CheckDisableBeforeDelete,             \* DeleteServerCopy disables local sync before RPC
    CheckKeepQueueUntilDeleteAccepted,    \* DeleteServerCopy keeps unsent/outbox until server accepts
    CheckRestoreOnDeleteRefusal,          \* DeleteServerCopy restores enabled state when server refuses
    CheckQueueInFlightEditsOnDeleteRefusal, \* DeleteServerCopy rollback queues edits made while delete was in flight
    CheckPreserveOutboxOnRefusedWrite,    \* Refused AppendChanges (409/412/403/5xx) preserves outbox
    CheckHaltAutoSyncOnDeleted,           \* WORKSPACE_DELETED halts automatic sync and scheduled retries
    CheckShowDeletedReason,               \* WORKSPACE_DELETED surfaces reason to the user until StopSync
    CheckStopListenOnDeleted,             \* WORKSPACE_DELETED stops the watch listener and blocks restart
    CheckPreserveLocalDataOnStopSync      \* StopSync (Turn Off Sync) keeps all local data intact

WriteErrors == {"409", "412", "403", "5xx"}

VARIABLES
    localData,              \* set of edit ids saved on this device
    serverData,             \* set of edit ids accepted by the server
    unsent,                 \* edit ids in UnsentBook (not yet moved to outbox)
    outbox,                 \* edit ids durably queued in outbox
    writeInFlight,          \* subset of outbox currently sent via AppendChanges
    syncEnabled,            \* persisted local Enabled flag
    stoppedByUser,          \* TRUE after StopSync or accepted DeleteServerCopy
    userDeleted,            \* TRUE after user's DeleteServerCopy was accepted
    deleteInFlight,         \* TRUE while DeleteServerCopy RPC is in flight
    preDeleteQueued,        \* edits already in unsent \cup outbox when BeginDelete started
    serverDeleted,          \* TRUE once the workspace is tombstoned on the server
    haltedDeleted,          \* TRUE once this device observed WORKSPACE_DELETED
    autoSyncAllowed,        \* whether automatic sync / background retries may run
    retryScheduled,         \* whether a background sync / retry timer is armed
    listening,              \* whether a Watch stream is open
    shownReason,            \* "none" or "WORKSPACE_DELETED"
    lastWriteError,         \* "none" or one of WriteErrors
    postDeleteAutoAttempts, \* count of automatic sync attempts fired after haltedDeleted
    made,                   \* number of local edits created so far (ids are 1..made)
    refusals                \* number of server refusals so far (bounds state space)

vars == <<localData, serverData, unsent, outbox, writeInFlight, syncEnabled,
          stoppedByUser, userDeleted, deleteInFlight, preDeleteQueued,
          serverDeleted, haltedDeleted, autoSyncAllowed, retryScheduled,
          listening, shownReason, lastWriteError, postDeleteAutoAttempts,
          made, refusals>>

Init ==
    /\ localData = {}
    /\ serverData = {}
    /\ unsent = {}
    /\ outbox = {}
    /\ writeInFlight = {}
    /\ syncEnabled = TRUE
    /\ stoppedByUser = FALSE
    /\ userDeleted = FALSE
    /\ deleteInFlight = FALSE
    /\ preDeleteQueued = {}
    /\ serverDeleted = FALSE
    /\ haltedDeleted = FALSE
    /\ autoSyncAllowed = TRUE
    /\ retryScheduled = FALSE
    /\ listening = TRUE
    /\ shownReason = "none"
    /\ lastWriteError = "none"
    /\ postDeleteAutoAttempts = 0
    /\ made = 0
    /\ refusals = 0

\* User saves a local edit. Always persists locally; KeepUnsent records into
\* UnsentBook whenever syncEnabled is TRUE (while DeleteServerCopy is in flight
\* with CheckDisableBeforeDelete=TRUE, syncEnabled is temporarily FALSE).
LocalEdit ==
    /\ made < MaxEdits
    /\ LET id == made + 1 IN
       /\ made' = id
       /\ localData' = localData \cup {id}
       /\ IF syncEnabled /\ ~stoppedByUser
          THEN unsent' = unsent \cup {id}
          ELSE UNCHANGED unsent
       /\ IF syncEnabled /\ ~stoppedByUser /\ ~deleteInFlight /\ autoSyncAllowed
          THEN retryScheduled' = TRUE
          ELSE UNCHANGED retryScheduled
    /\ UNCHANGED <<serverData, outbox, writeInFlight, syncEnabled, stoppedByUser,
                   userDeleted, deleteInFlight, preDeleteQueued, serverDeleted,
                   haltedDeleted, autoSyncAllowed, listening, shownReason,
                   lastWriteError, postDeleteAutoAttempts, refusals>>

\* Move queued UnsentBook edits into the durable outbox before sending.
FlushUnsentToOutbox ==
    /\ syncEnabled /\ ~stoppedByUser /\ ~deleteInFlight /\ ~haltedDeleted
    /\ unsent # {}
    /\ outbox' = outbox \cup unsent
    /\ unsent' = {}
    /\ UNCHANGED <<localData, serverData, writeInFlight, syncEnabled, stoppedByUser,
                   userDeleted, deleteInFlight, preDeleteQueued, serverDeleted,
                   haltedDeleted, autoSyncAllowed, retryScheduled, listening,
                   shownReason, lastWriteError, postDeleteAutoAttempts, made, refusals>>

\* Start an AppendChanges write for the current outbox.
BeginWrite ==
    /\ syncEnabled /\ ~stoppedByUser /\ ~deleteInFlight /\ ~haltedDeleted
    /\ writeInFlight = {}
    /\ outbox # {}
    /\ writeInFlight' = outbox
    /\ retryScheduled' = FALSE
    /\ UNCHANGED <<localData, serverData, unsent, outbox, syncEnabled, stoppedByUser,
                   userDeleted, deleteInFlight, preDeleteQueued, serverDeleted,
                   haltedDeleted, autoSyncAllowed, listening, shownReason,
                   lastWriteError, postDeleteAutoAttempts, made, refusals>>

\* Server accepts the in-flight AppendChanges batch.
FinishWriteOK ==
    /\ writeInFlight # {}
    /\ ~serverDeleted
    /\ serverData' = serverData \cup writeInFlight
    /\ outbox' = outbox \ writeInFlight
    /\ writeInFlight' = {}
    /\ lastWriteError' = "none"
    /\ UNCHANGED <<localData, unsent, syncEnabled, stoppedByUser, userDeleted,
                   deleteInFlight, preDeleteQueued, serverDeleted, haltedDeleted,
                   autoSyncAllowed, retryScheduled, listening, shownReason,
                   postDeleteAutoAttempts, made, refusals>>

\* Server refuses the in-flight AppendChanges batch (409/412/403/5xx).
\* Outbox must be preserved with no silent drop.
FinishWriteRefused(errCode) ==
    /\ errCode \in WriteErrors
    /\ writeInFlight # {}
    /\ ~serverDeleted
    /\ refusals < MaxRefusals
    /\ refusals' = refusals + 1
    /\ writeInFlight' = {}
    /\ lastWriteError' = errCode
    /\ IF CheckPreserveOutboxOnRefusedWrite
       THEN UNCHANGED outbox
       ELSE outbox' = outbox \ writeInFlight
    /\ retryScheduled' = autoSyncAllowed
    /\ UNCHANGED <<localData, serverData, unsent, syncEnabled, stoppedByUser,
                   userDeleted, deleteInFlight, preDeleteQueued, serverDeleted,
                   haltedDeleted, autoSyncAllowed, listening, shownReason,
                   postDeleteAutoAttempts, made>>

\* User starts DeleteServerCopy: disables sync locally first, stops listener,
\* and keeps queued changes intact until the server accepts deletion.
BeginDelete ==
    /\ syncEnabled /\ ~stoppedByUser /\ ~deleteInFlight /\ ~haltedDeleted
    /\ writeInFlight = {}
    /\ deleteInFlight' = TRUE
    /\ preDeleteQueued' = unsent \cup outbox
    /\ syncEnabled' = IF CheckDisableBeforeDelete THEN FALSE ELSE syncEnabled
    /\ listening' = FALSE
    /\ retryScheduled' = FALSE
    /\ IF CheckKeepQueueUntilDeleteAccepted
       THEN UNCHANGED <<unsent, outbox>>
       ELSE /\ unsent' = {}
            /\ outbox' = {}
    /\ UNCHANGED <<localData, serverData, writeInFlight, stoppedByUser, userDeleted,
                   serverDeleted, haltedDeleted, autoSyncAllowed, shownReason,
                   lastWriteError, postDeleteAutoAttempts, made, refusals>>

\* Server accepts DeleteServerCopy. Local data remains intact while sync stops.
FinishDeleteOK ==
    /\ deleteInFlight
    /\ deleteInFlight' = FALSE
    /\ preDeleteQueued' = {}
    /\ serverDeleted' = TRUE
    /\ userDeleted' = TRUE
    /\ stoppedByUser' = TRUE
    /\ autoSyncAllowed' = FALSE
    /\ retryScheduled' = FALSE
    /\ listening' = FALSE
    /\ unsent' = {}
    /\ outbox' = {}
    /\ lastWriteError' = "none"
    /\ IF CheckDisableBeforeDelete
       THEN syncEnabled' = FALSE
       ELSE syncEnabled' \in {FALSE, TRUE}
    /\ UNCHANGED <<localData, serverData, writeInFlight, haltedDeleted, shownReason,
                   postDeleteAutoAttempts, made, refusals>>

\* Server refuses DeleteServerCopy: restore local sync state and queue any
\* local edits saved while the delete was in flight (recordWholeUnsent).
FinishDeleteRefused ==
    /\ deleteInFlight
    /\ ~serverDeleted
    /\ refusals < MaxRefusals
    /\ refusals' = refusals + 1
    /\ deleteInFlight' = FALSE
    /\ preDeleteQueued' = {}
    /\ syncEnabled' = IF CheckRestoreOnDeleteRefusal THEN TRUE ELSE FALSE
    /\ listening' = IF CheckRestoreOnDeleteRefusal THEN TRUE ELSE FALSE
    /\ IF CheckQueueInFlightEditsOnDeleteRefusal
       THEN unsent' = unsent \cup (localData \ (serverData \cup outbox))
       ELSE UNCHANGED unsent
    /\ UNCHANGED <<localData, serverData, outbox, writeInFlight, stoppedByUser,
                   userDeleted, serverDeleted, haltedDeleted, autoSyncAllowed,
                   retryScheduled, shownReason, lastWriteError,
                   postDeleteAutoAttempts, made>>

\* Another device deletes the household on the server.
RemoteDeleteWorkspace ==
    /\ ~serverDeleted
    /\ ~stoppedByUser
    /\ serverDeleted' = TRUE
    /\ UNCHANGED <<localData, serverData, unsent, outbox, writeInFlight, syncEnabled,
                   stoppedByUser, userDeleted, deleteInFlight, preDeleteQueued,
                   haltedDeleted, autoSyncAllowed, retryScheduled, listening,
                   shownReason, lastWriteError, postDeleteAutoAttempts, made, refusals>>

\* This device receives WORKSPACE_DELETED (from sync, write, or watch stream):
\* automatic sync and listener halt immediately, reason is surfaced, outbox intact.
ObserveWorkspaceDeleted ==
    /\ serverDeleted
    /\ syncEnabled /\ ~stoppedByUser /\ ~deleteInFlight /\ ~haltedDeleted
    /\ haltedDeleted' = TRUE
    /\ writeInFlight' = {}
    /\ shownReason' = IF CheckShowDeletedReason THEN "WORKSPACE_DELETED" ELSE "none"
    /\ autoSyncAllowed' = IF CheckHaltAutoSyncOnDeleted THEN FALSE ELSE autoSyncAllowed
    /\ retryScheduled' = IF CheckHaltAutoSyncOnDeleted THEN FALSE ELSE TRUE
    /\ listening' = IF CheckStopListenOnDeleted THEN FALSE ELSE listening
    /\ UNCHANGED <<localData, serverData, unsent, outbox, syncEnabled, stoppedByUser,
                   userDeleted, deleteInFlight, preDeleteQueued, serverDeleted,
                   lastWriteError, postDeleteAutoAttempts, made, refusals>>

\* App lifecycle resume trigger (NotifyVisible / NotifyOnline / NotifyUnlocked / NotifyAuthChanged).
ResumeTrigger ==
    /\ syncEnabled /\ ~stoppedByUser /\ ~deleteInFlight
    /\ IF haltedDeleted THEN
           /\ IF CheckStopListenOnDeleted
              THEN UNCHANGED listening
              ELSE listening' = TRUE
           /\ IF CheckHaltAutoSyncOnDeleted
              THEN UNCHANGED retryScheduled
              ELSE retryScheduled' = TRUE
       ELSE
           /\ listening' = TRUE
           /\ IF (unsent # {} \/ outbox # {}) /\ autoSyncAllowed
              THEN retryScheduled' = TRUE
              ELSE UNCHANGED retryScheduled
    /\ UNCHANGED <<localData, serverData, unsent, outbox, writeInFlight, syncEnabled,
                   stoppedByUser, userDeleted, deleteInFlight, preDeleteQueued,
                   serverDeleted, haltedDeleted, autoSyncAllowed, shownReason,
                   lastWriteError, postDeleteAutoAttempts, made, refusals>>

\* Background poll or scheduled retry fires after WORKSPACE_DELETED if auto-sync did not halt.
AutoSyncAttempt ==
    /\ syncEnabled /\ ~stoppedByUser /\ ~deleteInFlight
    /\ haltedDeleted
    /\ (autoSyncAllowed \/ retryScheduled)
    /\ postDeleteAutoAttempts < 1
    /\ postDeleteAutoAttempts' = postDeleteAutoAttempts + 1
    /\ UNCHANGED <<localData, serverData, unsent, outbox, writeInFlight, syncEnabled,
                   stoppedByUser, userDeleted, deleteInFlight, preDeleteQueued,
                   serverDeleted, haltedDeleted, autoSyncAllowed, retryScheduled,
                   listening, shownReason, lastWriteError, made, refusals>>

\* User turns off sync (StopSync): clears sync state and dead queue while keeping
\* all local household data intact and accessible.
StopSync ==
    /\ syncEnabled /\ ~stoppedByUser /\ ~deleteInFlight
    /\ writeInFlight = {}
    /\ syncEnabled' = FALSE
    /\ stoppedByUser' = TRUE
    /\ haltedDeleted' = FALSE
    /\ autoSyncAllowed' = FALSE
    /\ retryScheduled' = FALSE
    /\ listening' = FALSE
    /\ shownReason' = "none"
    /\ lastWriteError' = "none"
    /\ unsent' = {}
    /\ outbox' = {}
    /\ IF CheckPreserveLocalDataOnStopSync
       THEN UNCHANGED localData
       ELSE localData' = {}
    /\ UNCHANGED <<serverData, writeInFlight, userDeleted, deleteInFlight,
                   preDeleteQueued, serverDeleted, postDeleteAutoAttempts,
                   made, refusals>>

Next ==
    \/ LocalEdit
    \/ FlushUnsentToOutbox
    \/ BeginWrite
    \/ FinishWriteOK
    \/ \E errCode \in WriteErrors : FinishWriteRefused(errCode)
    \/ BeginDelete
    \/ FinishDeleteOK
    \/ FinishDeleteRefused
    \/ RemoteDeleteWorkspace
    \/ ObserveWorkspaceDeleted
    \/ ResumeTrigger
    \/ AutoSyncAttempt
    \/ StopSync

Spec == Init /\ [][Next]_vars

----
\* Every edit ever saved on this device stays intact in localData, including
\* after WORKSPACE_DELETED and after Turn Off Sync (StopSync).
LocalDataAlwaysIntact ==
    localData = 1..made

\* Once DeleteServerCopy is accepted by the server, local sync is never left enabled.
NoSyncEnabledAfterUserDelete ==
    (userDeleted /\ serverDeleted) => ~syncEnabled

\* Local sync remains enabled unless the user stopped/deleted sync or a delete is in flight.
SyncStateConsistent ==
    (~stoppedByUser /\ ~deleteInFlight) => syncEnabled

\* Already-queued edits are never cleared before the server confirms DeleteServerCopy.
QueueIntactWhileDeleteInFlight ==
    deleteInFlight => (preDeleteQueued \subseteq (unsent \cup outbox \cup serverData))

\* While sync is active (not stopped and not mid-delete), no local edit is ever
\* silently dropped: every edit is on the server, in unsent, or in outbox.
NoQueuedEditLost ==
    (syncEnabled /\ ~stoppedByUser /\ ~deleteInFlight) =>
        (localData \subseteq (serverData \cup unsent \cup outbox))

\* Once WORKSPACE_DELETED is observed, automatic sync and retries halt immediately
\* and no post-delete automatic retry storm ever runs.
NoRetryStormAfterDeleted ==
    /\ haltedDeleted => (~autoSyncAllowed /\ ~retryScheduled)
    /\ postDeleteAutoAttempts = 0

\* Once WORKSPACE_DELETED is observed, the reason stays surfaced until Turn Off Sync.
DeletedReasonShown ==
    (haltedDeleted /\ ~stoppedByUser) => (shownReason = "WORKSPACE_DELETED")

\* Once WORKSPACE_DELETED is observed, the watch listener stays stopped.
NoListenerAfterDeleted ==
    haltedDeleted => ~listening
====
