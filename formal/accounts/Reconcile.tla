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

CONSTANTS Tabs, Rows, Statement, MaxSubmits, CheckSeen, CheckMatch, CheckEntry, CheckKind

Guess == "guess"   \* the balance correction; it counts for one unit like a row

VARIABLES
    ticked,    \* rows ticked as being on the statement
    present,   \* whether the correction is still on the account
    booked,    \* tab -> what its adjustment added, or 0
    seen,      \* tab -> the difference it shows
    entries,   \* tab -> how many adjustments it booked
    submits,   \* tab -> how often it asked for an adjustment
    finished,  \* the statement is recorded
    left       \* ghost: the difference right after the last adjustment or finish

vars == <<ticked, present, booked, seen, entries, submits, finished, left>>

RECURSIVE Sum(_)
Sum(S) == IF S = {} THEN 0 ELSE LET t == CHOOSE x \in S : TRUE IN booked[t] + Sum(S \ {t})

Difference == Statement - Cardinality(ticked) - Sum(Tabs)

Init ==
    /\ ticked = {}
    /\ present = TRUE
    /\ booked = [t \in Tabs |-> 0]
    /\ seen = [t \in Tabs |-> Statement]
    /\ entries = [t \in Tabs |-> 0]
    /\ submits = [t \in Tabs |-> 0]
    /\ finished = FALSE
    /\ left = 0

Look(t) ==
    /\ seen' = [seen EXCEPT ![t] = Difference]
    /\ UNCHANGED <<ticked, present, booked, entries, submits, finished, left>>

Tickable == Rows \cup (IF present /\ ~CheckKind THEN {Guess} ELSE {})

Tick(r) ==
    /\ ~finished
    /\ r \in Tickable \ ticked
    /\ ticked' = ticked \cup {r}
    /\ UNCHANGED <<present, booked, seen, entries, submits, finished, left>>

Untick(r) ==
    /\ ~finished
    /\ r \in ticked
    /\ ticked' = ticked \ {r}
    /\ UNCHANGED <<present, booked, seen, entries, submits, finished, left>>

\* Books what is left. The entry has an id the tab chose when it opened, so asking again finds it.
Adjust(t) ==
    /\ ~finished
    /\ submits[t] < MaxSubmits
    /\ submits' = [submits EXCEPT ![t] = @ + 1]
    /\ IF \/ CheckEntry /\ entries[t] > 0
          \/ CheckSeen /\ seen[t] # Difference
          \/ seen[t] = 0
       THEN UNCHANGED <<ticked, present, booked, seen, entries, finished, left>>
       ELSE /\ booked' = [booked EXCEPT ![t] = @ + seen[t]]
            /\ entries' = [entries EXCEPT ![t] = @ + 1]
            /\ left' = Difference - seen[t]
            /\ UNCHANGED <<ticked, present, seen, finished>>

\* Records the statement as a match and takes the correction away.
Close(t) ==
    /\ ~finished
    /\ IF CheckMatch THEN Difference = 0 ELSE seen[t] = 0
    /\ finished' = TRUE
    /\ present' = FALSE
    /\ ticked' = ticked \ {Guess}
    /\ left' = Difference + (IF Guess \in ticked THEN 1 ELSE 0)
    /\ UNCHANGED <<booked, seen, entries, submits>>

Next ==
    \/ \E t \in Tabs : Look(t) \/ Adjust(t) \/ Close(t)
    \/ \E r \in Rows \cup {Guess} : Tick(r) \/ Untick(r)

Spec == Init /\ [][Next]_vars

----
\* An adjustment explains exactly what was left, and a recorded statement is a true match.
NothingLeft == left = 0

\* Submitting the same adjustment again does not book it twice.
BookedOnce == \A t \in Tabs : entries[t] <= 1
====
