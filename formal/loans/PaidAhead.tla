---- MODULE PaidAhead ----
(***************************************************************************)
(* What a loan is charged when its payments do not fall in the months they *)
(* are for (internal/repay, book.go, passed.go and second.go).             *)
(*                                                                         *)
(* Payment m is due in the first half of month m. A payment in the second  *)
(* half may be late for month m or ahead for m + 1. Interest is booked     *)
(* with the first payment of a month, for all months since the one before. *)
(* Taxes and insurance are an entry of their own with every payment that   *)
(* contains them, under the id of its month; LoanInterest.tla has one      *)
(* payment a month and knows of no due dates, so it proved nothing here.   *)
(*                                                                         *)
(* CheckShown has the pages count the months from the payments, and not    *)
(* from the booked entry of the month in which was paid. CheckCharged      *)
(* leaves out months with the lender's own charge. CheckSecond books the   *)
(* taxes of a second payment in a month when it is for a due date of its   *)
(* own, and CheckRelease takes them back when the first payment of the     *)
(* next month turns out to be the one for that due date.                   *)
(***************************************************************************)
EXTENDS Integers, Sequences, FiniteSets

CONSTANTS Months, Most, CheckShown, CheckCharged, CheckSecond, CheckRelease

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

\* The due date that a payment is for when last was the last one paid, or 0.
Serves(half, last) ==
    IF last > 0 /\ last < Own(half) - 1 THEN Own(half) - 1
    ELSE IF last < Own(half) THEN Own(half) ELSE 0

InMonth(p, m) == SelectSeq(p, LAMBDA half : MonthOf(half) = m)

\* How many payments of a month after its first one have an entry, and the last due date that was paid then.
RECURSIVE Seconds(_, _, _)
Seconds(rest, main, last) ==
    IF rest = <<>> THEN [n |-> 0, last |-> last]
    ELSE LET due == Serves(Head(rest), last)
         IN IF due = 0 THEN Seconds(Tail(rest), main, last)
            ELSE IF CheckRelease /\ main # 0 /\ Serves(main, due) = 0 THEN [n |-> 0, last |-> last]
            ELSE LET more == Seconds(Tail(rest), main, due) IN [n |-> more.n + 1, last |-> more.last]

RECURSIVE Entries(_, _, _)
Entries(p, m, last) ==
    IF m > Months THEN 0
    ELSE LET here == InMonth(p, m)
             later == {k \in All : k > m /\ InMonth(p, k) # <<>>}
             main == IF later = {} THEN 0 ELSE InMonth(p, CHOOSE k \in later : \A j \in later : k <= j)[1]
         IN IF here = <<>> THEN Entries(p, m + 1, last)
            ELSE LET due == Serves(here[1], last)
                     first == IF due = 0 THEN last + 1 ELSE due
                     seconds == IF CheckSecond THEN Seconds(Tail(here), main, first) ELSE [n |-> 0, last |-> first]
                 IN 1 + seconds.n + Entries(p, m + 1, seconds.last)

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
\* The most due dates that these payments can pay, each payment for one of the two that it may be for.
Suits(half, due) == due \in All \cup {Months + 1} /\ due \in {Own(half) - 1, Own(half)}
Payable(p) ==
    IF p = <<>> THEN 0 ELSE Max({Cardinality(S) : S \in {T \in SUBSET (All \cup {Months + 1}) :
        \E f \in [T -> DOMAIN p] : (\A a, b \in T : a # b => f[a] # f[b]) /\ \A due \in T : Suits(p[f[due]], due)}})

\* Every month from the first payment to the last is charged once, by the app or by the lender.
EveryMonthOnce ==
    pays # <<>> => \A m \in All :
        /\ times[m] <= 1
        /\ (m >= MonthOf(pays[1]) /\ m <= Max(Paid(pays))) => times[m] = 1

\* The payments up to the first one of month m, with it or without it.
Upto(p, m, with) == LET n == Cardinality({i \in DOMAIN p : MonthOf(p[i]) < m}) IN SubSeq(p, 1, n + with)

\* Only after a payment in the first half of a month can another one in it be for the next due date.
CouldBeAhead(rows) == Len(rows) > 1 /\ rows[1] % 2 = 0

\* The months whose first payment is for no due date of its own, and where no second payment of the month
\* before could have been the extra one instead. These keep the entry that a month always had.
Lone(p) == {m \in Paid(p) : Payable(Upto(p, m, 1)) = Payable(Upto(p, m, 0)) /\ ~CouldBeAhead(InMonth(p, m - 1))}

\* Every payment for a due date has its taxes, and nothing else has. The first payment may be for the due date
\* before the records begin.
TaxesOnce ==
    pays # <<>> =>
        LET n == Entries(pays, 1, 0) IN Payable(pays) - 1 <= n /\ n <= Payable(pays) + Cardinality(Lone(pays))
AheadHasTaxes == (Len(pays) = 2 /\ pays[1] % 2 = 0 /\ pays[2] = pays[1] + 1) => Entries(pays, 1, 0) = 2

\* The pages name as many months for the next open due date as are left without a charge until then.
Shown(open) == IF CheckShown THEN For(pays, charged, open) ELSE {open}
ShownIsBooked ==
    pays # <<>> => \A open \in All :
        (open > Max(Paid(pays)) /\ open > MonthOf(now) /\ open <= Own(pays[Len(pays)]) + 1) =>
            Cardinality(Shown(open)) = Cardinality({k \in MonthOf(pays[1])..open : times[k] = 0})
====
