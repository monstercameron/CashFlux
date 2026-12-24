---- MODULE Occurrence ----
(***************************************************************************)
(* The due dates of one recurring item (internal/kernel/recurring).        *)
(*                                                                         *)
(* Two devices hold a copy of the data. On each, the app books what is due *)
(* by itself, a person pays a due date early or late or marks it as paid,  *)
(* and payments arrive from the bank and are matched to a due date. A      *)
(* device can take over the records of the other one at any time.          *)
(*                                                                         *)
(* Every action is one kernel command, so it is atomic; KernelCommit shows *)
(* that for all commands. Taking a match apart is modelled while both      *)
(* devices have the same data: what a deletion does to a change that the   *)
(* other device makes at the same moment is up to the sync, not to this    *)
(* area.                                                                   *)
(*                                                                         *)
(* With Undo, somebody can also take back the last thing that was booked   *)
(* or marked. Undoing (internal/kernel/undo.go) needs every record to be   *)
(* as that command left it, and the marks of all due dates are one record, *)
(* so only the last one can be undone. What is left behind for a due date  *)
(* is that it was booked once. Taking back is modelled while both devices  *)
(* have the same data too, and not for a due date that both dealt with     *)
(* before they had each other's records.                                   *)
(*                                                                         *)
(* CheckDealt, CheckBooked, CheckEarlier, GoBack, KeepRefused, SameIds,    *)
(* KeepBack and KeepOpen switch the guards off one at a time.              *)
(***************************************************************************)
EXTENDS Integers, FiniteSets, TLC

CONSTANTS Devices, Dates, Payments, Undo,
          CheckDealt, CheckBooked, CheckEarlier, GoBack, KeepRefused, SameIds, KeepBack, KeepOpen

\* Dates is the number of due dates and Payments how many of the first ones have a payment that
\* arrives from the bank.
Due == 1..Dates

VARIABLES
    today,  \* due dates up to this one have come
    dev,    \* device -> its copy: next, booked, rows, marked, arrived, links, refused, back, last
    twice,  \* ghost: something was paid for that was already dealt with
    again   \* ghost: the app booked by itself what somebody had taken back

vars == <<today, dev, twice, again>>

Links(s) == s.links
Dealt(s, o) == o \in s.booked \/ o \in s.marked \/ o \in Links(s)

\* The first due date from o on that is still open.
Open(s, o) == CHOOSE m \in o..(Dates + 1) :
    /\ m = Dates + 1 \/ ~Dealt(s, m)
    /\ \A k \in o..(m - 1) : Dealt(s, k)

\* The due dates up to today that are passed from o on because a payment was matched to them. One that was
\* marked or booked by an earlier command is not passed: undoing that command would not bring the next due
\* date back to it.
Passed(s, o) == CHOOSE m \in o..(Dates + 1) :
    LET over(k) == /\ k <= today
                   /\ Dealt(s, k)
                   /\ KeepOpen => k \notin s.marked \cup s.booked
    IN  /\ m = Dates + 1 \/ ~over(m)
        /\ \A k \in o..(m - 1) : over(k)

\* The last command that can be undone: its due date, whether it booked it, and the next due date before and
\* after it.
None == [o |-> 0, booked |-> FALSE, from |-> 0, to |-> 0]
Last(o, booked, from, to) == IF Undo THEN [o |-> o, booked |-> booked, from |-> from, to |-> to] ELSE None

Init ==
    /\ today = 0
    /\ dev = [d \in Devices |-> [next |-> 1, booked |-> {}, rows |-> {}, marked |-> {},
                                 arrived |-> {}, links |-> {}, refused |-> {}, back |-> {}, last |-> None]]
    /\ twice = FALSE
    /\ again = FALSE

DayPasses ==
    /\ today < Dates
    /\ today' = today + 1
    /\ UNCHANGED <<dev, twice, again>>

\* The booked rows carry an id. When it does not follow from the due date, each device makes its own.
\* What is booked is not taken back any more.
Book(s, o, d) == [s EXCEPT !.booked = @ \cup {o}, !.rows = @ \cup {<<o, IF SameIds THEN "id" ELSE d>>}, !.back = @ \ {o}]

\* The app books the first due date that is open, and leaves alone what somebody took back. The next due
\* date stays at the first of those.
PostDue(d) ==
    LET s == dev[d]
        ToBook == {o \in Due :
            /\ o >= s.next
            /\ o <= today
            /\ CheckDealt => ~Dealt(s, o)
            /\ KeepBack => o \notin s.back \/ Dealt(s, o)}
        o == CHOOSE m \in ToBook : \A k \in ToBook : m <= k
        b == Book(s, o, d)
        first == Open(b, s.next)
        next == IF first <= o THEN first ELSE Passed(b, o + 1)
    IN
    /\ IF ToBook = {}
       THEN dev' = [dev EXCEPT ![d].next = Passed(s, s.next)] /\ UNCHANGED <<twice, again>>
       ELSE /\ dev' = [dev EXCEPT ![d] = [b EXCEPT !.next = next, !.last = Last(o, TRUE, s.next, next)]]
            /\ twice' = (twice \/ Dealt(s, o))
            /\ again' = (again \/ o \in s.back)
    /\ UNCHANGED today

\* Somebody pays a due date, which can be a later one than the next, and one that was taken back.
Pay(d, o) ==
    LET s == dev[d]
        b == Book(s, o, d)
        next == IF o = s.next \/ ~CheckEarlier THEN Open(b, o + 1) ELSE s.next
    IN
    /\ o >= s.next
    /\ CheckDealt => ~Dealt(s, o)
    /\ dev' = [dev EXCEPT ![d] = [b EXCEPT !.next = next, !.last = Last(o, TRUE, s.next, next)]]
    /\ twice' = (twice \/ Dealt(s, o))
    /\ UNCHANGED <<today, again>>

\* Marking a due date that is booked or marked already leaves nothing that undoing could open.
Mark(d, o) ==
    LET s == dev[d] IN
    /\ dev' = [dev EXCEPT ![d] = [s EXCEPT !.marked = @ \cup {o},
                                         !.last = IF o \in s.marked \cup s.booked THEN None ELSE Last(o, FALSE, s.next, s.next)]]
    /\ UNCHANGED <<today, twice, again>>

\* The payments that matching links to their due date.
Matches(s) == {p \in s.arrived :
    /\ p \notin Links(s)
    /\ CheckBooked => p \notin s.booked
    /\ KeepRefused => p \notin s.refused}

\* A payment arrives, or any other transaction changes when p has arrived already.
Arrive(d, p) ==
    LET s == [dev[d] EXCEPT !.arrived = @ \cup {p}] IN
    /\ dev' = [dev EXCEPT ![d] = [s EXCEPT !.links = @ \cup Matches(s)]]
    /\ twice' = (twice \/ Matches(s) \cap s.booked # {})
    /\ UNCHANGED <<today, again>>

\* The next due date also goes back to one that is marked, because the mark can still be taken back.
Unmatch(p) ==
    LET s == dev[CHOOSE d \in Devices : TRUE]
        t == [s EXCEPT !.links = @ \ {p}, !.refused = @ \cup {p}]
        back == GoBack /\ p < s.next /\ p \notin s.booked /\ Open(t, p + 1) >= s.next
    IN
    /\ \A d \in Devices : dev[d] = s
    /\ p \in Links(s)
    /\ dev' = [d \in Devices |-> IF back THEN [t EXCEPT !.next = p] ELSE t]
    /\ UNCHANGED <<today, twice, again>>

\* Somebody undoes the last booking or mark. When that moved the next due date, it moves back, and it has to
\* be where that command left it.
TakeBack ==
    LET s == dev[CHOOSE d \in Devices : TRUE]
        l == s.last
        t == [s EXCEPT !.marked = @ \ {l.o},
                       !.booked = IF l.booked THEN @ \ {l.o} ELSE @,
                       !.rows = IF l.booked THEN {r \in @ : r[1] # l.o} ELSE @,
                       !.back = IF l.booked THEN @ \cup {l.o} ELSE @,
                       !.next = IF l.from = l.to THEN @ ELSE l.from,
                       !.last = None]
    IN
    /\ \A d \in Devices : dev[d] = s
    /\ l.o # 0
    /\ l.from = l.to \/ s.next = l.to
    /\ dev' = [d \in Devices |-> t]
    /\ UNCHANGED <<today, twice, again>>

\* What can still be undone when s and t are put together: the last command of the side that has everything
\* the other one has, when the other one did not deal with that due date.
Newer(s, t) ==
    LET have(c) == c.marked \cup c.booked IN
    CASE have(s) = have(t) -> (IF s.last = t.last THEN s.last ELSE None)
      [] have(s) \subseteq have(t) /\ have(s) # have(t) -> (IF t.last.o \in have(s) THEN None ELSE t.last)
      [] have(t) \subseteq have(s) /\ have(s) # have(t) -> (IF s.last.o \in have(t) THEN None ELSE s.last)
      [] OTHER -> None

\* d takes over the records of e. The item itself is one record, so its next due date is that of
\* either side. Records with the same id are the same record.
Sync(d, e) ==
    LET s == dev[d] t == dev[e] IN
    \E n \in {s.next, t.next} :
        /\ dev' = [dev EXCEPT ![d] = [next |-> n, booked |-> s.booked \cup t.booked, rows |-> s.rows \cup t.rows,
             marked |-> s.marked \cup t.marked, arrived |-> s.arrived \cup t.arrived,
             links |-> s.links \cup t.links, refused |-> s.refused \cup t.refused,
             back |-> (s.back \cup t.back) \ (s.booked \cup t.booked), last |-> Newer(s, t)]]
        /\ UNCHANGED <<today, twice, again>>

Next ==
    \/ DayPasses
    \/ \E d \in Devices :
        \/ PostDue(d)
        \/ \E o \in Due : Pay(d, o) \/ Mark(d, o)
        \/ \E p \in 1..Payments : Arrive(d, p)
        \/ \E e \in Devices \ {d} : Sync(d, e)
    \/ \E p \in 1..Payments : Unmatch(p)
    \/ TakeBack

\* The two devices are alike.
Alike == Permutations(Devices)

Spec == Init /\ [][Next]_vars

\* On one device nothing is booked or matched that was dealt with before.
NeverTwice == ~twice

\* However the copies are combined, a due date is booked at most once.
BookedOnce == \A d \in Devices, o \in Due : Cardinality({r \in dev[d].rows : r[1] = o}) <= 1

\* The next due date never passes one that is still open, so no bill is forgotten.
NothingForgotten == \A d \in Devices : \A o \in Due : o < dev[d].next => Dealt(dev[d], o)

\* A match that somebody took apart does not come back.
PersonDecides == \A d \in Devices : Links(dev[d]) \cap dev[d].refused = {}

\* The app does not book again by itself what somebody took back.
StaysBack == ~again
====
