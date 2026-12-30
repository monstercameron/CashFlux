------------------------------ MODULE DueDates ------------------------------
(* Workflows that wait for a bill to be due: internal/kernel/workflows,       *)
(* due.go, and Begun of internal/workflow. The walks of                       *)
(* TestWaitingForDueDatesMatchesItsModel compare the two.                      *)
(*                                                                             *)
(* A bill is due on some days. A workflow is made or switched on on a day,    *)
(* and from then on every due date starts it once: whether the app is opened  *)
(* every day or stays closed, whether an earlier due date is still open, and  *)
(* also when somebody takes the work back. The app is closed whenever the     *)
(* model does not open it. Any number of days can pass meanwhile.             *)
EXTENDS Naturals

CONSTANTS
    LastDay,
    DueDays,     \* the days on which the bill is due
    NotesBegin,  \* the day of making or switching on is kept with the workflow, not the day of the first look
    EveryOne,    \* each due date counts, not only the latest one that has come
    Remembers,   \* a due date that was dealt with leaves a mark that undoing does not remove
    OffForgets,  \* switching off gives up the day from which due dates counted
    MarksEach    \* the mark is the due date itself, not the day on which the app looked

VARIABLES
    today,
    on,       \* the workflow is on
    since,    \* the day from which due dates count, 0 when nobody noted one
    mark,     \* the last due date that was dealt with
    owed,     \* the due dates that have to start it, kept by the model only
    ran,      \* how often each due date started it by itself
    kept,     \* the due dates with a run in the books
    last      \* the due dates of the latest opening, which Undo takes back

vars == <<today, on, since, mark, owed, ran, kept, last>>

Days == 1..LastDay

Init ==
    /\ today = 1 /\ on = FALSE /\ since = 0 /\ mark = 0
    /\ owed = {} /\ ran = [d \in Days |-> 0] /\ kept = {} /\ last = {}

DayPasses ==
    /\ today < LastDay
    /\ today' = today + 1
    /\ owed' = IF on /\ today + 1 \in DueDays THEN owed \cup {today + 1} ELSE owed
    /\ UNCHANGED <<on, since, mark, ran, kept, last>>

SwitchOn ==
    /\ ~on
    /\ on' = TRUE
    /\ since' = IF ~NotesBegin THEN 0 ELSE IF since = 0 THEN today ELSE since
    /\ owed' = IF today \in DueDays /\ ran[today] = 0 THEN owed \cup {today} ELSE owed
    /\ UNCHANGED <<today, mark, ran, kept, last>>

(* Due dates that nobody has looked at are given up with it. *)
SwitchOff ==
    /\ on
    /\ on' = FALSE /\ since' = IF OffForgets THEN 0 ELSE since
    /\ owed' = {d \in owed : ran[d] > 0}
    /\ UNCHANGED <<today, mark, ran, kept, last>>

Max(S) == CHOOSE x \in S : \A y \in S : y <= x

(* The app is opened and looks for due dates. *)
Open ==
    /\ on
    /\ LET from == IF since = 0 THEN today ELSE since
           come == {d \in DueDays : from <= d /\ d <= today /\ d \notin kept /\ (Remembers => d > mark)}
           take == IF EveryOne \/ come = {} THEN come ELSE {Max(come)}
       IN /\ since' = from
          /\ ran' = [d \in Days |-> IF d \in take /\ ran[d] < 2 THEN ran[d] + 1 ELSE ran[d]]
          /\ mark' = IF take = {} THEN mark ELSE IF MarksEach THEN Max(take) ELSE today + 1
          /\ kept' = kept \cup take
          /\ last' = IF take = {} THEN last ELSE take
    /\ UNCHANGED <<today, on, owed>>

(* The runs go, and the marks stay. *)
TakeBack ==
    /\ last /= {}
    /\ last' = {} /\ kept' = kept \ last
    /\ UNCHANGED <<today, on, since, mark, owed, ran>>

Next == DayPasses \/ SwitchOn \/ SwitchOff \/ Open \/ TakeBack

Spec == Init /\ [][Next]_vars

-----------------------------------------------------------------------------
TypeOK ==
    /\ today \in Days
    /\ since \in 0..LastDay
    /\ mark \in 0..(LastDay + 1)
    /\ ran \in [Days -> 0..2]
    /\ owed \subseteq DueDays

(* No due date starts it twice, also when the work was taken back. *)
OnceEach == \A d \in Days : ran[d] <= 1

(* Nothing from before it was made or while it was off. *)
NoneFromBefore == \A d \in Days : ran[d] > 0 => d \in owed

(* After a look none that has come is left: another look now would find nothing, and all of them have run. *)
Settled == on /\ since /= 0 /\ \A d \in DueDays : ~(since <= d /\ d <= today /\ d > mark /\ d \notin kept)
NoneLeftOut == Settled => \A d \in owed : d <= today => ran[d] >= 1
=============================================================================
