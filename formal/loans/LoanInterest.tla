---- MODULE LoanInterest ----
(***************************************************************************)
(* The interest that is booked with the payments of a loan                 *)
(* (internal/kernel/loans, booking.go).                                    *)
(*                                                                         *)
(* A payment lowers the debt by its whole amount, so the interest of the   *)
(* month is booked next to it, once per month and loan. Payments that were *)
(* saved before this was so get none, whatever happens to them later. A    *)
(* payment that is removed or moved to another month takes the interest    *)
(* along, unless another payment of that month still needs it. When the    *)
(* lender's own charge is on record, the estimate makes way for it.        *)
(* Whenever an earlier payment, charge or rate changes, booked interest    *)
(* for affected months is recalculated forward so every month's booked     *)
(* amount matches the exact interest on the true running balance.          *)
(*                                                                         *)
(* CheckOthers looks for another payment in the month before booking,      *)
(* CheckLeft before taking back, CheckCharge for the charge of the lender, *)
(* CheckHad whether a payment that moves had interest booked, CheckBatch   *)
(* books once for all payments of an imported statement, and CheckRecalc   *)
(* recalculates booked amounts from the earliest affected month forward.   *)
(***************************************************************************)
EXTENDS Integers, FiniteSets

CONSTANTS
    New, Saved, Months,
    Opening, Payment, ChargeAmt, Rates, RateDen,
    CheckOthers, CheckLeft, CheckCharge, CheckHad, CheckBatch, CheckRecalc

Payments == New \cup Saved
Nowhere == 0

VARIABLES
    at,        \* payment -> the month it is in, or Nowhere
    booked,    \* month -> how many entries of interest it has
    bookedAmt, \* month -> booked interest amount (0 when booked[m] = 0)
    charged,   \* the months with a charge of the lender
    rate,      \* monthly rate numerator (rate / RateDen per month)
    counted,   \* ghost: the payments made since interest is booked
    invented,  \* ghost: interest was booked for a payment from before
    lost       \* ghost: interest was taken back while a payment needed it

vars == <<at, booked, bookedAmt, charged, rate, counted, invented, lost>>

Max(S) == CHOOSE x \in S : \A y \in S : y <= x
Min(S) == CHOOSE x \in S : \A y \in S : x <= y

Others(p, m) == {q \in Payments \ {p} : at[q] = m}
InMonth(a, m) == {q \in Payments : a[q] = m}
Before(a, m) == {k \in Months : k < m /\ InMonth(a, k) # {}}
Gap(a, m) == IF Before(a, m) = {} THEN 1 ELSE m - Max(Before(a, m))

RoundHalfUp(num, den) == IF num <= 0 THEN 0 ELSE (2 * num + den) \div (2 * den)
Interest(owed, months, r) ==
    IF owed <= 0 \/ months <= 0 \/ r <= 0 THEN 0 ELSE RoundHalfUp(owed * r * months, RateDen)

\* Net balance change before month m: payments lower owed, charges and booked interest raise it.
RECURSIVE DeltaBefore(_, _, _, _)
DeltaBefore(a, ch, amt, m) ==
    IF m <= 1 THEN 0
    ELSE LET k == m - 1
             paid == Cardinality(InMonth(a, k)) * Payment
             cost == (IF k \in ch THEN ChargeAmt ELSE 0) + amt[k]
         IN DeltaBefore(a, ch, amt, k) - paid + cost

OwedBefore(a, ch, amt, m) ==
    LET raw == Opening + DeltaBefore(a, ch, amt, m)
    IN IF raw > 0 THEN raw ELSE 0

\* Recalculate booked interest amounts from month m forward in chronological order.
RECURSIVE RecalcFrom(_, _, _, _, _, _)
RecalcFrom(a, b, ch, r, amt, m) ==
    IF m \notin Months THEN amt
    ELSE LET val == IF b[m] > 0
                    THEN Interest(OwedBefore(a, ch, amt, m), Gap(a, m), r)
                    ELSE 0
             next == [amt EXCEPT ![m] = val]
         IN RecalcFrom(a, b, ch, r, next, m + 1)

TrueAmounts(a, b, ch, r) ==
    RecalcFrom(a, b, ch, r, [m \in Months |-> 0], 1)

Init ==
    /\ at = [p \in Payments |-> IF p \in Saved THEN 1 ELSE Nowhere]
    /\ booked = [m \in Months |-> 0]
    /\ bookedAmt = [m \in Months |-> 0]
    /\ charged = {}
    /\ rate = Min(Rates)
    /\ counted = {}
    /\ invented = FALSE
    /\ lost = FALSE

\* What a month has after p came to it, and after p left it.
With(p, m, was) ==
    IF (CheckOthers /\ Others(p, m) # {}) \/ (CheckCharge /\ m \in charged) THEN was ELSE was + 1
Without(p, m, was) ==
    IF CheckLeft /\ Others(p, m) # {} THEN was ELSE 0

Pay(p, m) ==
    /\ at[p] = Nowhere
    /\ LET aNext == [at EXCEPT ![p] = m]
           bNext == [booked EXCEPT ![m] = With(p, m, @)]
       IN /\ at' = aNext
          /\ booked' = bNext
          /\ bookedAmt' =
               IF CheckRecalc
               THEN RecalcFrom(aNext, bNext, charged, rate, bookedAmt, m)
               ELSE [bookedAmt EXCEPT ![m] =
                       IF bNext[m] > booked[m]
                       THEN Interest(OwedBefore(aNext, charged, bookedAmt, m), Gap(aNext, m), rate)
                       ELSE @]
    /\ counted' = counted \cup {p}
    /\ UNCHANGED <<charged, rate, invented, lost>>

Remove(p) ==
    /\ at[p] # Nowhere
    /\ LET from == at[p]
           aNext == [at EXCEPT ![p] = Nowhere]
           bNext == [booked EXCEPT ![from] = Without(p, from, @)]
       IN /\ at' = aNext
          /\ booked' = bNext
          /\ bookedAmt' =
               IF CheckRecalc
               THEN RecalcFrom(aNext, bNext, charged, rate, bookedAmt, from)
               ELSE [bookedAmt EXCEPT ![from] = IF bNext[from] = 0 THEN 0 ELSE @]
          /\ lost' = (lost \/ (booked[from] > 0 /\ bNext[from] = 0 /\ Others(p, from) # {}))
    /\ UNCHANGED <<charged, rate, counted, invented>>

Move(p, m) ==
    /\ at[p] \notin {Nowhere, m}
    /\ LET from == at[p]
           had == booked[from] > 0
           goes == ~CheckHad \/ had
           aNext == [at EXCEPT ![p] = m]
           bNext == [booked EXCEPT ![from] = Without(p, from, @), ![m] = IF goes THEN With(p, m, @) ELSE @]
           earliest == IF from < m THEN from ELSE m
           cleared == [bookedAmt EXCEPT ![from] = IF bNext[from] = 0 THEN 0 ELSE @]
       IN /\ at' = aNext
          /\ booked' = bNext
          /\ bookedAmt' =
               IF CheckRecalc
               THEN RecalcFrom(aNext, bNext, charged, rate, bookedAmt, earliest)
               ELSE [cleared EXCEPT ![m] =
                       IF bNext[m] > booked[m]
                       THEN Interest(OwedBefore(aNext, charged, cleared, m), Gap(aNext, m), rate)
                       ELSE @]
          /\ counted' = IF had THEN counted \cup {p} ELSE counted
          /\ invented' = (invented \/ (bNext[m] > booked[m] /\ p \notin counted'))
          /\ lost' = (lost \/ (had /\ bNext[from] = 0 /\ Others(p, from) # {}))
    /\ UNCHANGED <<charged, rate>>

Charge(m) ==
    /\ m \notin charged
    /\ LET cNext == charged \cup {m}
           bNext == [booked EXCEPT ![m] = 0]
       IN /\ charged' = cNext
          /\ booked' = bNext
          /\ bookedAmt' =
               IF CheckRecalc
               THEN RecalcFrom(at, bNext, cNext, rate, bookedAmt, m)
               ELSE [bookedAmt EXCEPT ![m] = 0]
    /\ UNCHANGED <<at, rate, counted, invented, lost>>

\* A statement with the payments ps of a month, and with the lender's charge or without.
Import(ps, m, charge) ==
    /\ \A p \in ps : at[p] = Nowhere
    /\ LET had == {q \in Payments : at[q] = m}
           there == IF charge THEN charged \cup {m} ELSE charged
           new == IF CheckBatch THEN 1 ELSE Cardinality(ps)
           was == IF charge /\ CheckCharge THEN 0 ELSE booked[m]
           aNext == [p \in Payments |-> IF p \in ps THEN m ELSE at[p]]
           bNext == [booked EXCEPT ![m] =
                       IF (CheckOthers /\ had # {}) \/ (CheckCharge /\ m \in there) THEN was ELSE was + new]
       IN /\ at' = aNext
          /\ charged' = there
          /\ booked' = bNext
          /\ bookedAmt' =
               IF CheckRecalc
               THEN RecalcFrom(aNext, bNext, there, rate, bookedAmt, m)
               ELSE [bookedAmt EXCEPT ![m] =
                       IF bNext[m] = 0 THEN 0
                       ELSE IF bNext[m] > booked[m]
                       THEN Interest(OwedBefore(aNext, there, bookedAmt, m), Gap(aNext, m), rate)
                       ELSE @]
    /\ counted' = counted \cup ps
    /\ UNCHANGED <<rate, invented, lost>>

\* Changing the loan's interest rate recalculates booked months from the beginning.
SetRate(r) ==
    /\ r \in Rates
    /\ r # rate
    /\ rate' = r
    /\ bookedAmt' =
         IF CheckRecalc
         THEN RecalcFrom(at, booked, charged, r, bookedAmt, 1)
         ELSE bookedAmt
    /\ UNCHANGED <<at, booked, charged, counted, invented, lost>>

Next ==
    \/ \E ps \in (SUBSET Payments) \ {{}}, m \in Months, charge \in BOOLEAN : Import(ps, m, charge)
    \/ \E p \in Payments : Remove(p) \/ \E m \in Months : Pay(p, m) \/ Move(p, m)
    \/ \E m \in Months : Charge(m)
    \/ \E r \in Rates : SetRate(r)

Spec == Init /\ [][Next]_vars

----
OncePerMonth == \A m \in Months : booked[m] <= 1
OnlyWithAPayment == \A m \in Months : booked[m] > 0 => \E p \in Payments : at[p] = m
NeverBesideTheCharge == \A m \in charged : booked[m] = 0
SavedStayAsTheyAre == ~invented
NothingLost == ~lost
AmountsMatchBalance == bookedAmt = TrueAmounts(at, booked, charged, rate)
====
