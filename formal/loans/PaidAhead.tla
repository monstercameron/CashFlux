---- MODULE PaidAhead ----
(***************************************************************************)
(* What interest a loan is charged when its payments do not fall in the    *)
(* months they are for (internal/repay, book.go and passed.go).            *)
(*                                                                         *)
(* Payment m is due in the first half of month m. A payment in the second  *)
(* half may be late for month m or ahead for m + 1. Interest is booked     *)
(* with the first payment of a month, for all months since the one before. *)
(* Taxes and insurance go by due date: TaxesPerDue.tla.                    *)
(*                                                                         *)
(* CheckShown has the pages count the months from the payments, and not    *)
(* from the booked entry of the month in which was paid. CheckCharged      *)
(* leaves out months with the lender's own charge.                         *)
(***************************************************************************)
EXTENDS Integers, Sequences, FiniteSets

CONSTANTS Months, Most, CheckShown, CheckCharged

VARIABLES
    now,     \* half months since the beginning; month m is the halves 2m and 2m + 1
    pays,    \* the halves of the payments, in order
    times,   \* month -> how often its interest was booked
    lender,  \* whether the lender's charges are entered as well, each in the second half of its month
    charged, \* the months with such a charge
    booking  \* month -> the months that the entry of this month is for

vars == <<now, pays, times, lender, charged, booking>>

All == 1..Months
MonthOf(half) == half \div 2
Max(S) == CHOOSE x \in S : \A y \in S : y <= x
Paid(p) == {MonthOf(p[i]) : i \in DOMAIN p}

\* The due date in whose days a payment falls.
Own(half) == MonthOf(half) + (half % 2)

\* The months that a first payment in month m is charged for.
For(p, ch, m) ==
    IF Paid(p) = {} THEN {m}
    ELSE {k \in All : k > Max(Paid(p)) /\ k <= m /\ (k = m \/ ~CheckCharged \/ k \notin ch)}

Init ==
    /\ now = 2
    /\ pays = <<>>
    /\ times = [m \in All |-> 0]
    /\ booking = [m \in All |-> {}]
    /\ lender \in BOOLEAN
    /\ charged = {}

\* The charge of the lender takes the place of the entry of its month.
Tick ==
    /\ now < 2 * Months + 1
    /\ now' = now + 1
    /\ LET m == MonthOf(now + 1)
       IN IF lender /\ now % 2 = 0
          THEN /\ charged' = charged \cup {m}
               /\ times' = [k \in All |-> times[k] + (IF k = m THEN 1 ELSE 0) - (IF k \in booking[m] THEN 1 ELSE 0)]
               /\ booking' = [booking EXCEPT ![m] = {}]
          ELSE UNCHANGED <<charged, times, booking>>
    /\ UNCHANGED <<pays, lender>>

Pay ==
    /\ Len(pays) < Most
    /\ pays' = Append(pays, now)
    /\ LET m == MonthOf(now)
           new == IF m \in Paid(pays) \/ m \in charged THEN {} ELSE For(pays, charged, m)
       IN /\ times' = [k \in All |-> times[k] + (IF k \in new THEN 1 ELSE 0)]
          /\ booking' = [booking EXCEPT ![m] = IF new = {} THEN @ ELSE new]
    /\ UNCHANGED <<now, lender, charged>>

Next == Tick \/ Pay
Spec == Init /\ [][Next]_vars

----
\* Every month from the first payment to the last is charged once, by the app or by the lender.
EveryMonthOnce ==
    pays # <<>> => \A m \in All :
        /\ times[m] <= 1
        /\ (m >= MonthOf(pays[1]) /\ m <= Max(Paid(pays))) => times[m] = 1

\* The pages name as many months for the next open due date as are left without a charge until then.
Shown(open) == IF CheckShown THEN For(pays, charged, open) ELSE {open}
ShownIsBooked ==
    pays # <<>> => \A open \in All :
        (open > Max(Paid(pays)) /\ open > MonthOf(now) /\ open <= Own(pays[Len(pays)]) + 1) =>
            Cardinality(Shown(open)) = Cardinality({k \in MonthOf(pays[1])..open : times[k] = 0})
====
