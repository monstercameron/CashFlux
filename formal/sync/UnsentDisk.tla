---- MODULE UnsentDisk ----
(***************************************************************************)
(* What is on disk compared with what is only in memory when local changes *)
(* are saved and moved to the outbox before sync (#763, #851).             *)
(*                                                                         *)
(* On disk (survives a close or crash):                                    *)
(*   diskData    changes saved in the household                            *)
(*   diskUnsent  changes waiting to move into the outbox                   *)
(*   diskOutbox  changes waiting to be sent to the server                  *)
(*   server      changes accepted by the server                            *)
(*                                                                         *)
(* Only in memory (lost on a close or crash):                              *)
(*   signedIn    whether the sign-in is confirmed right now                *)
(*   pending     changes saved to diskData whose unsent write is not done  *)
(*               yet (only reachable when CheckAtomicUnsent is FALSE)      *)
(*   moving      changes being moved from diskUnsent to diskOutbox         *)
(*   dropped     changes removed from diskUnsent before diskOutbox has     *)
(*               them (only reachable when CheckForgetAfterOutbox is FALSE)*)
(***************************************************************************)
EXTENDS Integers, FiniteSets

CONSTANTS
    MaxChanges,
    MaxCrashes,
    CheckAtomicUnsent,      \* household and unsent book are written together in one transaction
    CheckForgetAfterOutbox, \* a change leaves the unsent book only once the outbox has it
    CheckKeepWhileUnsigned, \* changes are recorded even while sign-in is not confirmed
    CheckNotePutBack        \* a household that is put back from a file or a copy is recorded like a change

VARIABLES
    diskData,
    diskUnsent,
    diskOutbox,
    server,
    signedIn,
    pending,
    moving,
    dropped,
    made,
    crashes

vars == <<diskData, diskUnsent, diskOutbox, server, signedIn, pending, moving, dropped, made, crashes>>
Disk == <<diskData, diskUnsent, diskOutbox, server>>

Init ==
    /\ diskData = {}
    /\ diskUnsent = {}
    /\ diskOutbox = {}
    /\ server = {}
    /\ signedIn = FALSE
    /\ pending = {}
    /\ moving = {}
    /\ dropped = {}
    /\ made = 0
    /\ crashes = 0

\* Confirm or lose sign-in confirmation (memory only).
ToggleSignIn ==
    /\ signedIn' = ~signedIn
    /\ UNCHANGED <<Disk, pending, moving, dropped, made, crashes>>

\* Save a local change to the household.
SaveChange ==
    /\ made < MaxChanges
    /\ LET id == made + 1 IN
       /\ made' = id
       /\ diskData' = diskData \cup {id}
       /\ IF CheckAtomicUnsent THEN
              /\ IF CheckKeepWhileUnsigned \/ signedIn
                 THEN diskUnsent' = diskUnsent \cup {id}
                 ELSE UNCHANGED diskUnsent
              /\ UNCHANGED pending
          ELSE
              /\ pending' = pending \cup {id}
              /\ UNCHANGED diskUnsent
    /\ UNCHANGED <<diskOutbox, server, signedIn, moving, dropped, crashes>>

\* Put the household back from a file or a copy, also in a workspace that is not open. For the other
\* devices that is one more change, and the household is saved with its note in one transaction.
PutBack ==
    /\ made < MaxChanges
    /\ LET id == made + 1 IN
       /\ made' = id
       /\ diskData' = diskData \cup {id}
       /\ diskUnsent' = IF CheckNotePutBack THEN diskUnsent \cup {id} ELSE diskUnsent
    /\ UNCHANGED <<diskOutbox, server, signedIn, pending, moving, dropped, crashes>>

\* Second write when household and unsent book are not saved atomically.
FlushPending ==
    /\ pending # {}
    /\ \E id \in pending :
        /\ pending' = pending \ {id}
        /\ IF CheckKeepWhileUnsigned \/ signedIn
           THEN diskUnsent' = diskUnsent \cup {id}
           ELSE UNCHANGED diskUnsent
    /\ UNCHANGED <<diskData, diskOutbox, server, signedIn, moving, dropped, made, crashes>>

\* Begin moving a change from diskUnsent into diskOutbox once sign-in is confirmed.
BeginMove ==
    /\ signedIn
    /\ \E id \in diskUnsent \ (moving \cup dropped) :
        IF CheckForgetAfterOutbox THEN
            /\ moving' = moving \cup {id}
            /\ UNCHANGED <<diskUnsent, dropped>>
        ELSE
            /\ diskUnsent' = diskUnsent \ {id}
            /\ dropped' = dropped \cup {id}
            /\ UNCHANGED moving
    /\ UNCHANGED <<diskData, diskOutbox, server, signedIn, pending, made, crashes>>

\* Complete the move into diskOutbox and forget it from diskUnsent only after it is durable.
FinishMove ==
    /\ \/ \E id \in moving :
            /\ moving' = moving \ {id}
            /\ diskOutbox' = diskOutbox \cup {id}
            /\ diskUnsent' = diskUnsent \ {id}
            /\ UNCHANGED dropped
       \/ \E id \in dropped :
            /\ dropped' = dropped \ {id}
            /\ diskOutbox' = diskOutbox \cup {id}
            /\ UNCHANGED <<diskUnsent, moving>>
    /\ UNCHANGED <<diskData, server, signedIn, pending, made, crashes>>

\* Send an outbox entry to the server.
SendOutbox ==
    /\ signedIn
    /\ \E id \in diskOutbox :
        /\ diskOutbox' = diskOutbox \ {id}
        /\ server' = server \cup {id}
    /\ UNCHANGED <<diskData, diskUnsent, signedIn, pending, moving, dropped, made, crashes>>

\* Crash / close the app: everything only in memory is lost.
Crash ==
    /\ crashes < MaxCrashes
    /\ (pending # {} \/ moving # {} \/ dropped # {} \/ signedIn)
    /\ crashes' = crashes + 1
    /\ signedIn' = FALSE
    /\ pending' = {}
    /\ moving' = {}
    /\ dropped' = {}
    /\ UNCHANGED <<Disk, made>>

Next == ToggleSignIn \/ SaveChange \/ PutBack \/ FlushPending \/ BeginMove \/ FinishMove \/ SendOutbox \/ Crash
Spec == Init /\ [][Next]_vars

\* Every change saved in the household on disk is still tracked in diskUnsent, diskOutbox, or server.
NoSavedChangeLost ==
    \A id \in diskData : id \in (diskUnsent \cup diskOutbox \cup server \cup pending \cup moving)

\* When the app starts fresh from disk (nothing in memory), every saved change is durable somewhere.
DurableAfterCrash ==
    (pending = {} /\ moving = {} /\ dropped = {}) =>
        \A id \in diskData : id \in (diskUnsent \cup diskOutbox \cup server)
====
