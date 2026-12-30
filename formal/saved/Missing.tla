---- MODULE Missing ----
(***************************************************************************)
(* What the app says when it opens a household whose saves are not all     *)
(* there any more (saved.Snapshot.Recovered and lacks).                    *)
(*                                                                         *)
(* A household is kept as a whole copy and a journal of the saves after    *)
(* it, each one with a checksum. The head of the journal and a value of    *)
(* its own both name the last save, and a copy from before lies beside the *)
(* whole one. When the household is saved as a whole again, a record of    *)
(* the journal can be left over. Then parts of all this get lost or        *)
(* damaged, and somebody opens the app: it reads as many saves as follow   *)
(* each other, and asks when something may be missing.                     *)
(*                                                                         *)
(* Compare, Sum, Unread and LeftOver switch the guards one at a time.      *)
(***************************************************************************)
EXTENDS Integers, FiniteSets

CONSTANTS Limit, Faults,
          Compare,  \* the save that was reached is compared with the one that was named last
          Sum,      \* a record with a wrong checksum counts as missing
          Unread,   \* without the name of the last save, everything else has to fit together
          LeftOver  \* what is left over in the journal asks as well, also when the last save is there

Saves == 1..Limit
Bad == -1       \* a name that cannot be read
Closed == [reached |-> -1, wrong |-> FALSE, asks |-> FALSE]

VARIABLES
    last,    \* ghost: the number of the last save
    base,    \* the save up to which the whole copy goes
    copy,    \* the same of the copy from before
    whole,   \* the whole copy can be read
    head,    \* the save that the head of the journal names, or Bad
    name,    \* the save that the value beside it names, or Bad
    journal, \* save -> "none", "good" or "damaged"
    faults,  \* how many parts were lost or damaged
    opened   \* what the app read and whether it asks, or Closed

vars == <<last, base, copy, whole, head, name, journal, faults, opened>>

Init ==
    /\ last = 0 /\ base = 0 /\ copy = 0 /\ whole = TRUE /\ head = 0 /\ name = 0
    /\ journal = [i \in Saves |-> "none"] /\ faults = 0 /\ opened = Closed

Save ==
    /\ faults = 0 /\ last < Limit
    /\ last' = last + 1 /\ head' = last + 1 /\ name' = last + 1
    /\ journal' = [journal EXCEPT ![last + 1] = "good"]
    /\ UNCHANGED <<base, copy, whole, faults, opened>>

\* The household is saved as a whole, and at most one record of the journal is left over.
SaveWhole ==
    /\ faults = 0 /\ last > base
    /\ \E kept \in {{}} \cup {{k} : k \in {n \in Saves : journal[n] # "none"}} :
           journal' = [i \in Saves |-> IF i \in kept THEN journal[i] ELSE "none"]
    /\ copy' = base /\ base' = last /\ head' = last /\ name' = last
    /\ UNCHANGED <<last, whole, faults, opened>>

Break ==
    /\ faults < Faults /\ faults' = faults + 1
    /\ \/ \E i \in Saves, to \in {"none", "damaged"} :
              /\ journal[i] = "good" /\ journal' = [journal EXCEPT ![i] = to]
              /\ UNCHANGED <<whole, head, name>>
       \/ head # Bad /\ head' = Bad /\ UNCHANGED <<whole, name, journal>>
       \/ name # Bad /\ name' = Bad /\ UNCHANGED <<whole, head, journal>>
       \/ whole /\ whole' = FALSE /\ UNCHANGED <<head, name, journal>>
    /\ UNCHANGED <<last, base, copy, opened>>

Start == IF whole THEN base ELSE copy
Usable(i) == journal[i] = "good" \/ (~Sum /\ journal[i] = "damaged")
\* The journal belongs to one whole copy. Without its head, the records themselves say how they follow each other.
End == IF Start # base THEN Start ELSE IF head = Bad THEN Limit ELSE head
Reached == CHOOSE r \in Start..End :
    /\ \A i \in (Start + 1)..r : Usable(i)
    /\ r = End \/ ~Usable(r + 1)
Used == (Start + 1)..Reached
Left == \E i \in Saves \ Used : journal[i] # "none"
Asks ==
    IF name # Bad THEN (Compare /\ Reached # name) \/ (LeftOver /\ Left)
    ELSE Unread /\ (~whole \/ head = Bad \/ Reached # head \/ Left)

Open ==
    /\ opened' = [reached |-> Reached, wrong |-> \E i \in Used : journal[i] = "damaged", asks |-> Asks]
    /\ UNCHANGED <<last, base, copy, whole, head, name, journal, faults>>

Next == opened = Closed /\ (Save \/ SaveWhole \/ Break \/ Open)
Spec == Init /\ [][Next]_vars

IsOpen == opened # Closed
\* Nobody goes on with a household that lacks a save without having heard of it.
LossIsTold == IsOpen /\ opened.reached # last => opened.asks
\* A household that is complete asks nothing, whatever else is left of the journal.
NoFalseAlarm == IsOpen /\ opened.reached = last /\ name # Bad => ~opened.asks
\* No page shows what a damaged record says.
NothingWrong == ~opened.wrong
\* Without a fault everything is there.
AllIsRead == IsOpen /\ faults = 0 => opened.reached = last
====
