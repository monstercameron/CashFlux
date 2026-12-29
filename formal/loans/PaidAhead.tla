---- MODULE PaidAhead ----
(***************************************************************************)
(* What interest a loan with a due day is charged when its payments do not *)
(* fall in the calendar months of their due dates                          *)
(* (internal/repay/interest_due.go, chargeAnchor and ratesFor).            *)
(*                                                                         *)
(* Payment m is due in the first half of month m (half 2m). A payment in   *)
(* the second half of month m (half 2m + 1) falls in due date m + 1's      *)
(* window (Own(2m + 1) = m + 1). Interest follows the due dates, not the   *)
(* calendar months of the payments: every due date from the first paid one *)
(* to the last costs one month of interest, carried by the first payment   *)
(* for that due date (plus any missed earlier due dates <= now).           *)
(*                                                                         *)
(* CheckByDue keys booking by Own(now) instead of calendar MonthOf(now).   *)
(* CheckShown has the pages count the uncharged due dates up to open.      *)
(* CheckCharged leaves out due dates with the lender's own charge.         *)
(***************************************************************************)
EXTENDS Integers, Sequences, FiniteSets

CONSTANTS Months, Most, CheckByDue, CheckShown, CheckCharged

VARIABLES
    now,     \* half months since the beginning; month m is halves 2m (due m) and 2m + 1 (early for m + 1)
    pays,    \* the halves of the payments, in order
    times,   \* due date -> how often its interest was booked (by app or lender)
    charged, \* due dates with the lender's own charge
    booking  \* due date -> the due dates that its entry is for

vars == <<now, pays, times, charged, booking>>

All == 1..(Months + 1)
MonthOf(half) == half \div 2
Own(half) == MonthOf(half) + (half % 2)
Max(S) == CHOOSE x \in S : \A y \in S : y <= x
Min(S) == CHOOSE x \in S : \A y \in S : x <= y

PaidDues(p) == {Own(p[i]) : i \in DOMAIN p}
PaidMonths(p) == {MonthOf(p[i]) : i \in DOMAIN p}
Booked == UNION {booking[k] : k \in All}

\* Due dates charged when paying due date d on half h.
DueFor(p, ch, d) ==
    (IF PaidDues(p) = {} THEN {d}
     ELSE {k \in All : k >= Min(PaidDues(p)) /\ k <= d /\ k \notin Booked})
    \ (IF CheckCharged THEN ch ELSE {})

\* Broken calendar-month counting (the old bug): counts calendar months since last payment month.
CalFor(p, ch, m) ==
    (IF PaidMonths(p) = {} THEN {m}
     ELSE {k \in All : k > Max(PaidMonths(p)) /\ k <= m})
    \ (IF CheckCharged THEN ch ELSE {})

Init ==
    /\ now = 2
    /\ pays = <<>>
    /\ times = [d \in All |-> 0]
    /\ booking = [d \in All |-> {}]
    /\ charged = {}

\* The charge of the lender takes the place of its due date, leaving earlier missed due dates in the entry.
Tick(lender) ==
    /\ now < 2 * Months + 1
    /\ now' = now + 1
    /\ LET d == MonthOf(now + 1)
       IN IF lender /\ now % 2 = 0 /\ d \in All
          THEN /\ charged' = charged \cup {d}
               /\ times' = [times EXCEPT ![d] = @ + 1 - (IF d \in booking[d] THEN 1 ELSE 0)]
               /\ booking' = [booking EXCEPT ![d] = @ \ {d}]
          ELSE UNCHANGED <<charged, times, booking>>
    /\ UNCHANGED pays

Pay ==
    /\ Len(pays) < Most
    /\ Own(now) \in All
    /\ pays' = Append(pays, now)
    /\ IF CheckByDue
       THEN LET d == Own(now)
                new == IF d \in PaidDues(pays) THEN {} ELSE DueFor(pays, charged, d)
            IN /\ times' = [k \in All |-> times[k] + (IF k \in new THEN 1 ELSE 0)]
               /\ booking' = [booking EXCEPT ![d] = IF new = {} THEN @ ELSE new]
       ELSE LET m == MonthOf(now)
                new == IF m \in PaidMonths(pays) THEN {} ELSE CalFor(pays, charged, m)
            IN /\ times' = [k \in All |-> times[k] + (IF k \in new THEN 1 ELSE 0)]
               /\ booking' = [booking EXCEPT ![m] = IF new = {} THEN @ ELSE new]
    /\ UNCHANGED <<now, charged>>

Next == Pay \/ \E lender \in BOOLEAN : Tick(lender)
Spec == Init /\ [][Next]_vars

----
\* Every due date from the first paid one to the highest paid one is charged exactly once,
\* and no due date is ever charged twice (by app or lender).
EveryDueOnce ==
    pays # <<>> => \A d \in All :
        /\ times[d] <= 1
        /\ (d >= Min(PaidDues(pays)) /\ d <= Max(PaidDues(pays))) => times[d] = 1

\* The pages name as many months for the next open due date as remain uncharged up to open.
Shown(open) ==
    IF CheckShown
    THEN (IF PaidDues(pays) = {} THEN {open}
          ELSE {k \in All : k >= Min(PaidDues(pays)) /\ k <= open /\ k \notin Booked})
         \ (IF CheckCharged THEN charged ELSE {})
    ELSE {open}

ShownIsBooked ==
    pays # <<>> => \A open \in All :
        (open > Max(PaidDues(pays)) /\ open > MonthOf(now)) =>
            Cardinality(Shown(open)) = Cardinality({k \in Min(PaidDues(pays))..open : times[k] = 0})
====
