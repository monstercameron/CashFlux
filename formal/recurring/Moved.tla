---- MODULE Moved ----
(***************************************************************************)
(* One payment put on another day (internal/domain/recurring_moves.go and  *)
(* Move in internal/kernel/recurring).                                     *)
(*                                                                         *)
(* The rhythm of an item puts its payments Every days apart. Somebody can  *)
(* move the next open one, pay or skip any open one, and the app books by  *)
(* itself what is due. A page shows the day a payment is due, and a        *)
(* command gets that day; the payment itself is known by its day in the    *)
(* rhythm. Every list covers one stretch of time, here a month of Month    *)
(* days, and the lists of all months together have to hold every payment   *)
(* once.                                                                   *)
(*                                                                         *)
(* When a payment is dealt with before the schedule moves on, its move stays,*)
(* so that undoing it finds the day again. Moving the next one drops it.    *)
(*                                                                         *)
(* KeepBetween, OnlyNext, DropUsed, FindName, LeaveOut and TakeIn switch    *)
(* the guards off one at a time.                                           *)
(***************************************************************************)
EXTENDS Integers, FiniteSets

CONSTANTS Dates, Every, Month,
          KeepBetween, OnlyNext, DropUsed, FindName, LeaveOut, TakeIn

Payments == 1..Dates
LastDay == (Dates + 1) * Every
Days == 1..LastDay
Months == 0..(LastDay \div Month)
None == 0

\* The day the rhythm has for a payment. It is its name.
Rhythm(o) == o * Every

VARIABLES
    today,
    next,   \* the next due date of the item: every payment before it is dealt with
    moved,  \* payment -> the day somebody put it on, or None
    names,  \* the days that are stored as dealt with
    meant   \* ghost: the payments that somebody or the app dealt with

vars == <<today, next, moved, names, meant>>

DayOf(o) == IF moved[o] = None THEN Rhythm(o) ELSE moved[o]

\* The name of the payment that a page shows on a day.
NameOn(day) ==
    IF FindName /\ \E o \in Payments : moved[o] = day
    THEN Rhythm(CHOOSE o \in Payments : moved[o] = day)
    ELSE day

Dealt(o) == Rhythm(o) \in names

Open(o) == o >= next /\ ~Dealt(o)

FirstOpen(o) == Open(o) /\ \A p \in Payments : p < o => ~Open(p)

Init ==
    /\ today = 1
    /\ next = 1
    /\ moved = [o \in Payments |-> None]
    /\ names = {}
    /\ meant = {}

DayPasses ==
    /\ today < LastDay
    /\ today' = today + 1
    /\ UNCHANGED <<next, moved, names, meant>>

\* The next due date goes past what is dealt with, and the moves of those payments are dropped.
After(set) ==
    CHOOSE n \in next..(Dates + 1) :
        /\ n = Dates + 1 \/ Rhythm(n) \notin set
        /\ \A k \in next..(n - 1) : Rhythm(k) \in set

Move(o, day) ==
    /\ IF OnlyNext THEN FirstOpen(o) ELSE Open(o)
    /\ day >= today
    /\ KeepBetween => day > Rhythm(o - 1) /\ day < Rhythm(o + 1)
    \* Moves of the payments before it are used up.
    /\ moved' = [p \in Payments |-> IF p < o /\ DropUsed THEN None ELSE IF p # o THEN moved[p]
                                   ELSE IF day = Rhythm(o) THEN None ELSE day]
    /\ UNCHANGED <<today, next, names, meant>>

\* Somebody deals with the payment that a page shows on its day. Whether the schedule moves on at once
\* or later makes no difference to what is due.
Deal(o, moveOn) ==
    LET set == names \cup {NameOn(DayOf(o))} n == IF moveOn THEN After(set) ELSE next IN
    /\ Open(o)
    /\ names' = set
    /\ meant' = meant \cup {o}
    /\ next' = n
    /\ moved' = [p \in Payments |-> IF p < n THEN None ELSE moved[p]]
    /\ UNCHANGED today

\* The app books what is due by itself, from the next due date on.
Book ==
    \E o \in Payments : FirstOpen(o) /\ DayOf(o) <= today /\ Deal(o, TRUE)

Next ==
    \/ DayPasses
    \/ Book
    \/ \E o \in Payments :
        \/ \E day \in Days : Move(o, day)
        \/ \E moveOn \in BOOLEAN : Deal(o, moveOn)

Spec == Init /\ [][Next]_vars

\* The month of a day, and how often the list of a month has a payment.
In(day, m) == day \div Month = m
Listed(o, m) ==
    (IF In(Rhythm(o), m) /\ (moved[o] = None \/ ~LeaveOut) THEN 1 ELSE 0)
    + (IF moved[o] # None /\ In(moved[o], m) /\ TakeIn THEN 1 ELSE 0)

RECURSIVE Sum(_, _)
Sum(o, m) == IF m < 0 THEN 0 ELSE Listed(o, m) + Sum(o, m - 1)

\* Over all months together every payment is there once.
CountsOnce == \A o \in Payments : Sum(o, LastDay \div Month) = 1

\* What is stored as dealt with is what somebody dealt with, and nothing else.
TheRightOne == names = {Rhythm(o) : o \in meant}

\* The next due date never passes a payment that is still open.
NothingForgotten == \A o \in Payments : o < next => o \in meant

\* A move is dropped with its payment, so the list of moves does not grow.
UsedUp == \A o \in Payments : o < next => moved[o] = None

\* The move that a dealt payment leaves behind neither hides nor moves an open one: the day of an open
\* payment always means that payment.
LeftBehind == \A o \in Payments : Open(o) => NameOn(DayOf(o)) = Rhythm(o)

\* There is never more than one such move.
OneLeft == Cardinality({p \in Payments : Dealt(p) /\ moved[p] # None}) <= 1

\* No two open payments are due on one day, so the day a page shows always means one payment.
OneADay == \A o, p \in Payments : o # p /\ Open(o) /\ Open(p) => DayOf(o) # DayOf(p)
====
