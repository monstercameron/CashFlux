---- MODULE Proposal ----
(***************************************************************************)
(* Changes that an AI service proposed (proposal.go in                     *)
(* internal/kernel/assistant).                                             *)
(*                                                                         *)
(* A proposal has one change for each record. People look at it on several  *)
(* pages, choose some of its changes, and approve or decline it, while     *)
(* others edit the same records.                                           *)
(*                                                                         *)
(* CheckOpen refuses a proposal that was decided. CheckSeen refuses one    *)
(* that is not as it was shown. CheckRecord refuses a change of a record   *)
(* that is no longer as the proposal found it. Together makes all chosen   *)
(* changes in the commit that decides, or none.                            *)
(***************************************************************************)
EXTENDS Integers, FiniteSets

CONSTANTS Records, Pages, CheckOpen, CheckSeen, CheckRecord, Together

VARIABLES
    state,   \* of the proposal
    decided, \* ghost: the first decision made, or "open" before any decision
    record,  \* record -> its version; the proposal found version 1
    made,    \* record -> how often its change was made
    wanted,  \* the changes the person chose who approved
    page,    \* page -> what it shows, or nothing
    edits,
    lost     \* ghost: a change wrote over an edit

vars == <<state, decided, record, made, wanted, page, edits, lost>>

Nothing == [state |-> "none", record |-> [r \in Records |-> 0]]

Init ==
    /\ state = "open"
    /\ decided = "open"
    /\ record = [r \in Records |-> 1]
    /\ made = [r \in Records |-> 0]
    /\ wanted = {}
    /\ page = [p \in Pages |-> Nothing]
    /\ edits = 0
    /\ lost = FALSE

Look(p) ==
    /\ page' = [page EXCEPT ![p] = [state |-> state, record |-> record]]
    /\ UNCHANGED <<state, decided, record, made, wanted, edits, lost>>

Edit(r) ==
    /\ edits < 2
    /\ record' = [record EXCEPT ![r] = @ + 10]
    /\ edits' = edits + 1
    /\ UNCHANGED <<state, decided, made, wanted, page, lost>>

May(p) ==
    /\ page[p].state = "open"
    /\ CheckOpen => state = "open"
    /\ CheckSeen => page[p].record = record

Make(done) ==
    /\ made' = [r \in Records |-> IF r \in done THEN made[r] + 1 ELSE made[r]]
    /\ record' = [r \in Records |-> IF r \in done THEN record[r] + 1 ELSE record[r]]
    /\ lost' = (lost \/ \E r \in done : record[r] >= 10)

Approve(p, chosen) ==
    /\ chosen /= {} /\ May(p)
    /\ LET fine == {r \in chosen : CheckRecord => record[r] = 1} IN
        IF Together THEN fine = chosen /\ Make(chosen) ELSE fine /= {} /\ Make(fine)
    /\ state' = "approved"
    /\ decided' = IF decided = "open" THEN "approved" ELSE decided
    /\ wanted' = chosen
    /\ UNCHANGED <<page, edits>>

Decline(p) ==
    /\ May(p)
    /\ state' = "declined"
    /\ decided' = IF decided = "open" THEN "declined" ELSE decided
    /\ UNCHANGED <<record, made, wanted, page, edits, lost>>

Next ==
    \/ \E r \in Records : Edit(r)
    \/ \E p \in Pages : Look(p) \/ Decline(p) \/ \E chosen \in SUBSET Records : Approve(p, chosen)

Spec == Init /\ [][Next]_vars

----
\* No change is made twice.
Once == \A r \in Records : made[r] <= 1

\* What a person approved is done, all of it and nothing else. What was declined is not.
AsDecided ==
    /\ state = "approved" => {r \in Records : made[r] > 0} = wanted
    /\ state /= "approved" => \A r \in Records : made[r] = 0

\* Nobody's edit is written over.
NothingLost == ~lost

\* Once a proposal is decided, its decision never changes (no declined -> approved or approved -> declined).
DecidedOnce == decided /= "open" => state = decided

\* A person decides on what they saw: the step that decides finds the records as the page shows them.
Shown == [][state' /= state => \E p \in Pages : page[p].record = record]_vars
====
