---- MODULE Reconcile ----
(***************************************************************************)
(* Reconciling an account with a statement (internal/kernel/accounts,     *)
(* reconciling.go).                                                        *)
(*                                                                         *)
(* Two tabs have the dialog open for the same account and statement. Each  *)
(* shows the difference as it was when the tab last looked. Transactions   *)
(* are ticked and unticked one by one, the rest of the difference can be   *)
(* booked as an adjustment, and the reconciliation is finished when        *)
(* nothing is left. A balance correction stands in for the statement: it   *)
(* is on the account before and goes away when the statement is recorded.  *)
(*                                                                         *)
(* Every action here is one kernel command, so it is atomic; that is       *)
(* proved for all commands by KernelCommit. What is left to show is that   *)
(* a tab acting on an old picture does no harm.                            *)
(*                                                                         *)
(* CheckSeen, CheckMatch, CheckEntry and CheckKind switch the guards off.  *)
(***************************************************************************)
EXTENDS Integers, FiniteSets

CONSTANTS Tabs, Rows, Statement, MaxSubmits, KeepGuess, CheckSeen, CheckMatch, CheckEntry, CheckKind, CheckAfter

Guess == "guess"   \* the balance correction; it counts for one unit like a row

VARIABLES
    ticked,        \* rows ticked as being on the statement
    present,       \* whether the correction is still a provisional checkpoint on the account
    kept,          \* whether the correction stayed as a cleared statement adjustment
    booked,        \* tab -> what its adjustment added, or 0
    seen,          \* tab -> the difference it shows
    seenAfter,     \* tab -> today's balance after Finish that the tab showed before Finish
    entries,       \* tab -> how many adjustments it booked
    submits,       \* tab -> how often it asked for an adjustment
    finished,      \* the statement is recorded
    left,          \* ghost: the difference right after the last adjustment or finish
    closedAfter,   \* ghost: today's balance right after Close
    closedSeen     \* ghost: today's balance that the closing tab had shown before Close

vars == <<ticked, present, kept, booked, seen, seenAfter, entries, submits, finished, left, closedAfter, closedSeen>>

RECURSIVE Sum(_)
Sum(S) == IF S = {} THEN 0 ELSE LET t == CHOOSE x \in S : TRUE IN booked[t] + Sum(S \ {t})

Carried == IF (present /\ KeepGuess) \/ kept THEN 1 ELSE 0

Difference == Statement - Cardinality(ticked) - Carried - Sum(Tabs)

\* Today's balance after Close: every real row + every booked adjustment + the correction if it stays.
AfterBalance == Cardinality(Rows) + Sum(Tabs) + (IF KeepGuess \/ kept THEN 1 ELSE 0)

Init ==
    /\ ticked = {}
    /\ present = TRUE
    /\ kept = FALSE
    /\ booked = [t \in Tabs |-> 0]
    /\ seen = [t \in Tabs |-> Statement - (IF KeepGuess THEN 1 ELSE 0)]
    /\ seenAfter = [t \in Tabs |-> Cardinality(Rows) + (IF KeepGuess THEN 1 ELSE 0)]
    /\ entries = [t \in Tabs |-> 0]
    /\ submits = [t \in Tabs |-> 0]
    /\ finished = FALSE
    /\ left = 0
    /\ closedAfter = 0
    /\ closedSeen = 0

Look(t) ==
    /\ seen' = [seen EXCEPT ![t] = Difference]
    /\ seenAfter' = [seenAfter EXCEPT ![t] = AfterBalance]
    /\ UNCHANGED <<ticked, present, kept, booked, entries, submits, finished, left, closedAfter, closedSeen>>

Tickable == Rows \cup (IF present /\ ~CheckKind THEN {Guess} ELSE {})

Tick(r) ==
    /\ ~finished
    /\ r \in Tickable \ ticked
    /\ ticked' = ticked \cup {r}
    /\ UNCHANGED <<present, kept, booked, seen, seenAfter, entries, submits, finished, left, closedAfter, closedSeen>>

Untick(r) ==
    /\ ~finished
    /\ r \in ticked
    /\ ticked' = ticked \ {r}
    /\ UNCHANGED <<present, kept, booked, seen, seenAfter, entries, submits, finished, left, closedAfter, closedSeen>>

\* Books what is left. The entry has an id the tab chose when it opened, so asking again finds it.
Adjust(t) ==
    /\ ~finished
    /\ submits[t] < MaxSubmits
    /\ submits' = [submits EXCEPT ![t] = @ + 1]
    /\ IF \/ CheckEntry /\ entries[t] > 0
          \/ CheckSeen /\ seen[t] # Difference
          \/ seen[t] = 0
       THEN UNCHANGED <<ticked, present, kept, booked, seen, seenAfter, entries, finished, left, closedAfter, closedSeen>>
       ELSE /\ booked' = [booked EXCEPT ![t] = @ + seen[t]]
            /\ entries' = [entries EXCEPT ![t] = @ + 1]
            /\ left' = Difference - seen[t]
            /\ UNCHANGED <<ticked, present, kept, seen, seenAfter, finished, closedAfter, closedSeen>>

\* Records the statement as a match, keeping the correction as a cleared adjustment when KeepGuess holds
\* and taking it away otherwise. Refuses when today's balance after Finish no longer matches what the tab showed.
Close(t) ==
    /\ ~finished
    /\ IF CheckMatch THEN Difference = 0 ELSE seen[t] = 0
    /\ (~CheckAfter \/ seenAfter[t] = AfterBalance)
    /\ finished' = TRUE
    /\ present' = FALSE
    /\ kept' = (present /\ KeepGuess)
    /\ ticked' = ticked \ {Guess}
    /\ left' = Difference + (IF Guess \in ticked THEN 1 ELSE 0)
    /\ closedAfter' = AfterBalance
    /\ closedSeen' = seenAfter[t]
    /\ UNCHANGED <<booked, seen, seenAfter, entries, submits>>

Next ==
    \/ \E t \in Tabs : Look(t) \/ Adjust(t) \/ Close(t)
    \/ \E r \in Rows \cup {Guess} : Tick(r) \/ Untick(r)

Spec == Init /\ [][Next]_vars

----
\* An adjustment explains exactly what was left, and a recorded statement is a true match.
NothingLeft == left = 0

\* Submitting the same adjustment again does not book it twice.
BookedOnce == \A t \in Tabs : entries[t] <= 1

\* Finishing never leaves today's balance different from what the form showed before Finish was pressed.
AfterMatchesSeen == finished => closedAfter = closedSeen
====
