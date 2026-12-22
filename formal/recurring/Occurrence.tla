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
(* CheckDealt, CheckBooked, CheckEarlier, GoBack, KeepRefused and SameIds  *)
(* switch the guards off one at a time.                                    *)
(***************************************************************************)
EXTENDS Integers, FiniteSets, TLC

CONSTANTS Devices, Dates, Payments,
          CheckDealt, CheckBooked, CheckEarlier, GoBack, KeepRefused, SameIds

\* Dates is the number of due dates and Payments how many of the first ones have a payment that
\* arrives from the bank.
Due == 1..Dates

VARIABLES
    today,  \* due dates up to this one have come
    dev,    \* device -> its copy: next, booked, rows, marked, arrived, links, refused
    twice   \* ghost: something was paid for that was already dealt with

vars == <<today, dev, twice>>

Links(s) == s.links
Dealt(s, o) == o \in s.booked \/ o \in s.marked \/ o \in Links(s)

\* The first due date from o on that is still open.
Open(s, o) == CHOOSE m \in o..(Dates + 1) :
    /\ m = Dates + 1 \/ ~Dealt(s, m)
    /\ \A k \in o..(m - 1) : Dealt(s, k)

Init ==
    /\ today = 0
    /\ dev = [d \in Devices |-> [next |-> 1, booked |-> {}, rows |-> {}, marked |-> {},
                                 arrived |-> {}, links |-> {}, refused |-> {}]]
    /\ twice = FALSE

DayPasses ==
    /\ today < Dates
    /\ today' = today + 1
    /\ UNCHANGED <<dev, twice>>

\* The booked rows carry an id. When it does not follow from the due date, each device makes its own.
Book(s, o, d) == [s EXCEPT !.booked = @ \cup {o}, !.rows = @ \cup {<<o, IF SameIds THEN "id" ELSE d>>}]

PostDue(d) ==
    LET s == dev[d] o == s.next IN
    /\ o <= today
    /\ o <= Dates
    /\ IF CheckDealt /\ Dealt(s, o)
       THEN dev' = [dev EXCEPT ![d].next = o + 1] /\ UNCHANGED twice
       ELSE /\ dev' = [dev EXCEPT ![d] = [Book(s, o, d) EXCEPT !.next = o + 1]]
            /\ twice' = (twice \/ Dealt(s, o))
    /\ UNCHANGED today

\* Somebody pays a due date, which can be a later one than the next.
Pay(d, o) ==
    LET s == dev[d] b == Book(s, o, d) IN
    /\ o >= s.next
    /\ CheckDealt => ~Dealt(s, o)
    /\ dev' = [dev EXCEPT ![d] =
         [b EXCEPT !.next = IF o = s.next \/ ~CheckEarlier THEN Open(b, o + 1) ELSE @]]
    /\ twice' = (twice \/ Dealt(s, o))
    /\ UNCHANGED today

Mark(d, o) ==
    /\ dev' = [dev EXCEPT ![d].marked = @ \cup {o}]
    /\ UNCHANGED <<today, twice>>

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
    /\ UNCHANGED today

Unmatch(p) ==
    LET s == dev[CHOOSE d \in Devices : TRUE]
        t == [s EXCEPT !.links = @ \ {p}, !.refused = @ \cup {p}]
        back == GoBack /\ p < s.next /\ ~Dealt(t, p) /\ Open(t, p + 1) >= s.next
    IN
    /\ \A d \in Devices : dev[d] = s
    /\ p \in Links(s)
    /\ dev' = [d \in Devices |-> IF back THEN [t EXCEPT !.next = p] ELSE t]
    /\ UNCHANGED <<today, twice>>

\* d takes over the records of e. The item itself is one record, so its next due date is that of
\* either side. Records with the same id are the same record.
Sync(d, e) ==
    LET s == dev[d] t == dev[e] IN
    \E n \in {s.next, t.next} :
        /\ dev' = [dev EXCEPT ![d] = [next |-> n, booked |-> s.booked \cup t.booked, rows |-> s.rows \cup t.rows,
             marked |-> s.marked \cup t.marked, arrived |-> s.arrived \cup t.arrived,
             links |-> s.links \cup t.links, refused |-> s.refused \cup t.refused]]
        /\ UNCHANGED <<today, twice>>

Next ==
    \/ DayPasses
    \/ \E d \in Devices :
        \/ PostDue(d)
        \/ \E o \in Due : Pay(d, o) \/ Mark(d, o)
        \/ \E p \in 1..Payments : Arrive(d, p)
        \/ \E e \in Devices \ {d} : Sync(d, e)
    \/ \E p \in 1..Payments : Unmatch(p)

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
====
