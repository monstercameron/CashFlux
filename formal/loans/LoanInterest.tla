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
(* lender's own charge is on record, the estimate of its month makes way   *)
(* for it. That of earlier months without a payment stays (CheckOwnMonth), *)
(* and the entry goes when the lender charged all of them. (A charge that  *)
(* is nearer to the whole entry than to one month stands for all of it:    *)
(* Book.lender in internal/repay.)                                         *)
(* Whenever an earlier payment, charge or rate changes, booked interest    *)
(* for affected months is recalculated forward so every month's booked     *)
(* amount matches the exact interest on the true running balance.          *)
(*                                                                         *)
(* When a person corrects a booked interest entry from a statement, its    *)
(* amount is kept as they decided it and later months start from what is   *)
(* owed with that corrected amount. Deleting the corrected entry or asking *)
(* for the estimate again lets the app book or recalculate it again.       *)
(*                                                                         *)
(* When the lender changes the rate starting on a day, earlier months keep *)
(* their rate and booked interest ("History stays") and only months from   *)
(* that day forward use the new rate. When the old rate was typed wrong,   *)
(* every un-corrected booked month is recalculated at the corrected rate.  *)
(*                                                                         *)
(* CheckOthers looks for another payment in the month before booking,      *)
(* CheckLeft before taking back, CheckCharge for the charge of the lender, *)
(* CheckHad whether a payment that moves had interest booked, CheckBatch   *)
(* books once for all payments of an imported statement, CheckRecalc       *)
(* recalculates booked amounts from the earliest affected month forward,   *)
(* CheckCorrected preserves person-corrected amounts, and CheckRateDay     *)
(* leaves months before a rate change's first day untouched. CheckZero      *)
(* keeps an entry that comes to nothing, as at a rate of zero: without it  *)
(* the month would count as one from before interest was booked, and get   *)
(* nothing back when the rate was a mistake.                               *)
(*                                                                         *)
(* A payment that was made while the rate was zero has no entry. CheckFree *)
(* books its interest when another rate counts since a day before it. When *)
(* the old rate was typed wrong, that is so once the loan has interest at  *)
(* all: whoever gives a loan that was free from its start a rate, without  *)
(* a day, changes nothing that is booked (FixRate, either way).            *)
(* CheckMoved also books it when such a payment moves to a month with      *)
(* another rate: without it whoever moves a payment to a day before the    *)
(* rate began, and back again, loses its interest.                         *)
(*                                                                         *)
(* A payment is charged for each month since the one before it. A month in *)
(* which nothing was paid counts with its own rate (CheckOwnRate), not     *)
(* with that of the month of the payment. So a payment in a month at a     *)
(* rate of zero can cost something, and gets its interest also when an     *)
(* earlier payment comes or leaves and it has to pay for those months.     *)
(***************************************************************************)
EXTENDS Integers, FiniteSets

CONSTANTS
    New, Saved, Months,
    Opening, Payment, ChargeAmt, CorrectedAmt, Rates, RateDen,
    CheckOthers, CheckLeft, CheckCharge, CheckHad, CheckBatch, CheckRecalc,
    CheckCorrected, CheckRateDay, CheckZero, CheckFree, CheckMoved, CheckOwnRate, CheckOwnMonth

Payments == New \cup Saved
Nowhere == 0

VARIABLES
    at,            \* payment -> the month it is in, or Nowhere
    booked,        \* month -> how many entries of interest it has
    bookedAmt,     \* month -> booked interest amount (0 when booked[m] = 0)
    corrected,     \* month -> TRUE when a person decided bookedAmt[m]
    personAmt,     \* ghost: month -> amount the person chose (0 when ~corrected[m])
    charged,       \* the months with a charge of the lender
    rateOf,        \* month -> monthly rate numerator (rateOf[m] / RateDen)
    counted,       \* ghost: the payments made since interest is booked
    invented,      \* ghost: interest was booked for a payment from before
    lost,          \* ghost: interest was taken back while a payment needed it
    pastRewritten, \* ghost: a dated rate change altered a month before its first day
    forgotten,     \* ghost: a change of the rate took away an entry
    uncharged      \* ghost: a payment made at a rate of zero has none, and another rate counts for it now

vars == <<at, booked, bookedAmt, corrected, personAmt, charged, rateOf, counted, invented, lost, pastRewritten, forgotten, uncharged>>

Max(S) == CHOOSE x \in S : \A y \in S : y <= x
Min(S) == CHOOSE x \in S : \A y \in S : x <= y

Others(p, m) == {q \in Payments \ {p} : at[q] = m}
InMonth(a, m) == {q \in Payments : a[q] = m}
Before(a, m) == {k \in Months : k < m /\ InMonth(a, k) # {}}
\* The months that a payment in month m is charged for: since the payment before, without those that the
\* lender charged. What payments ahead of their due date do with it is in PaidAhead.tla.
Gap(a, ch, m) ==
    (IF Before(a, m) = {} THEN {m} ELSE {k \in Months : k > Max(Before(a, m)) /\ k <= m}) \ ch
\* The charges that the app looks at.
Seen(ch) == IF CheckCharge THEN ch ELSE {}

RECURSIVE Sum(_, _)
Sum(rOf, ks) == IF ks = {} THEN 0 ELSE LET k == Max(ks) IN rOf[k] + Sum(rOf, ks \ {k})
\* The rates of those months together: what the payment in month m has to be charged, and what is charged.
TrueRate(a, ch, rOf, m) == Sum(rOf, Gap(a, ch, m))
Rate(a, ch, rOf, m) == IF CheckOwnRate THEN TrueRate(a, Seen(ch), rOf, m) ELSE Cardinality(Gap(a, Seen(ch), m)) * rOf[m]

RoundHalfUp(num, den) == IF num <= 0 THEN 0 ELSE (2 * num + den) \div (2 * den)
Interest(owed, r) == IF owed <= 0 \/ r <= 0 THEN 0 ELSE RoundHalfUp(owed * r, RateDen)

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
RECURSIVE RecalcFrom(_, _, _, _, _, _, _)
RecalcFrom(a, b, ch, rOf, corr, amt, m) ==
    IF m \notin Months THEN amt
    ELSE LET val == IF b[m] = 0 THEN 0
                    ELSE IF CheckCorrected /\ corr[m] THEN amt[m]
                    ELSE Interest(OwedBefore(a, ch, amt, m), Rate(a, ch, rOf, m))
             next == [amt EXCEPT ![m] = val]
         IN RecalcFrom(a, b, ch, rOf, corr, next, m + 1)

\* Reference true amounts: always keep person-corrected amounts and use each month's own rate.
RECURSIVE TrueFrom(_, _, _, _, _, _, _, _)
TrueFrom(a, b, ch, rOf, corr, pAmt, amt, m) ==
    IF m \notin Months THEN amt
    ELSE LET val == IF b[m] = 0 THEN 0
                    ELSE IF corr[m] THEN pAmt[m]
                    ELSE Interest(OwedBefore(a, ch, amt, m), TrueRate(a, ch, rOf, m))
             next == [amt EXCEPT ![m] = val]
         IN TrueFrom(a, b, ch, rOf, corr, pAmt, next, m + 1)

TrueAmounts(a, b, ch, rOf, corr, pAmt) ==
    TrueFrom(a, b, ch, rOf, corr, pAmt, [m \in Months |-> 0], 1)

Init ==
    /\ at = [p \in Payments |-> IF p \in Saved THEN 1 ELSE Nowhere]
    /\ booked = [m \in Months |-> 0]
    /\ bookedAmt = [m \in Months |-> 0]
    /\ corrected = [m \in Months |-> FALSE]
    /\ personAmt = [m \in Months |-> 0]
    /\ charged = {}
    /\ rateOf = [m \in Months |-> Min(Rates)]
    /\ counted = {}
    /\ invented = FALSE
    /\ lost = FALSE
    /\ pastRewritten = FALSE
    /\ forgotten = FALSE
    /\ uncharged = FALSE

\* A new payment gets no entry while there is no interest at all, as on a loan from the family.
\* What a month has after p came to it, and after p left it.
With(p, m, a, was) ==
    IF (CheckCorrected /\ corrected[m]) \/ (CheckOthers /\ Others(p, m) # {}) \/ Rate(a, charged, rateOf, m) = 0 THEN was ELSE was + 1
Without(p, m, was) ==
    IF (CheckCorrected /\ corrected[m]) \/ (CheckLeft /\ Others(p, m) # {}) THEN was ELSE 0

\* The months from one on that have a payment, and no entry because it was charged nothing, and that it is charged for now.
Free(a, ch, rOf, from) ==
    {m \in Months : m >= from /\ booked[m] = 0 /\ InMonth(at, m) # {} /\ InMonth(a, m) # {}
                    /\ Rate(at, charged, rateOf, m) = 0 /\ Rate(a, ch, rOf, m) > 0}
\* What the months ms get besides b.
WithFree(b, ms) == [m \in Months |-> IF m \in ms THEN 1 ELSE b[m]]
\* What is left of b: an entry goes when the lender charged every month that it is for.
Left(b, a, ch) ==
    [m \in Months |-> IF /\ ~(CheckCorrected /\ corrected[m])
                         /\ Gap(a, Seen(ch), m) = {} \/ (~CheckOwnMonth /\ m \in Seen(ch))
                       THEN 0 ELSE b[m]]

Pay(p, m) ==
    /\ at[p] = Nowhere
    /\ LET aNext == [at EXCEPT ![p] = m]
           ms == Free(aNext, charged, rateOf, m + 1)
           bNext == Left(WithFree([booked EXCEPT ![m] = With(p, m, aNext, @)], IF CheckFree THEN ms ELSE {}), aNext, charged)
       IN /\ at' = aNext
          /\ booked' = bNext
          /\ bookedAmt' =
               IF CheckRecalc
               THEN RecalcFrom(aNext, bNext, charged, rateOf, corrected, bookedAmt, m)
               ELSE [bookedAmt EXCEPT ![m] =
                       IF bNext[m] > booked[m]
                       THEN Interest(OwedBefore(aNext, charged, bookedAmt, m), Rate(aNext, charged, rateOf, m))
                       ELSE @]
          /\ uncharged' = (uncharged \/ \E k \in ms : bNext[k] = 0)
    /\ counted' = counted \cup {p}
    /\ UNCHANGED <<corrected, personAmt, charged, rateOf, invented, lost, pastRewritten, forgotten>>

Remove(p) ==
    /\ at[p] # Nowhere
    /\ LET from == at[p]
           aNext == [at EXCEPT ![p] = Nowhere]
           ms == Free(aNext, charged, rateOf, from + 1)
           bNext == Left(WithFree([booked EXCEPT ![from] = Without(p, from, @)], IF CheckFree THEN ms ELSE {}), aNext, charged)
       IN /\ at' = aNext
          /\ booked' = bNext
          /\ bookedAmt' =
               IF CheckRecalc
               THEN RecalcFrom(aNext, bNext, charged, rateOf, corrected, bookedAmt, from)
               ELSE [bookedAmt EXCEPT ![from] = IF bNext[from] = 0 THEN 0 ELSE @]
          /\ lost' = (lost \/ (booked[from] > 0 /\ bNext[from] = 0 /\ Others(p, from) # {}))
          /\ uncharged' = (uncharged \/ \E k \in ms : bNext[k] = 0)
    /\ UNCHANGED <<corrected, personAmt, charged, rateOf, counted, invented, pastRewritten, forgotten>>

Move(p, m) ==
    /\ at[p] \notin {Nowhere, m}
    /\ LET from == at[p]
           had == booked[from] > 0
           free == ~had /\ Rate(at, charged, rateOf, from) = 0
           goes == ~CheckHad \/ had \/ (CheckMoved /\ free)
           aNext == [at EXCEPT ![p] = m]
           earliest == IF from < m THEN from ELSE m
           ms == Free(aNext, charged, rateOf, earliest)
           bNext == Left(WithFree([booked EXCEPT ![from] = Without(p, from, @), ![m] = IF goes THEN With(p, m, aNext, @) ELSE @],
                                  IF CheckFree THEN ms ELSE {}), aNext, charged)
           cleared == [bookedAmt EXCEPT ![from] = IF bNext[from] = 0 THEN 0 ELSE @]
       IN /\ at' = aNext
          /\ booked' = bNext
          /\ bookedAmt' =
               IF CheckRecalc
               THEN RecalcFrom(aNext, bNext, charged, rateOf, corrected, bookedAmt, earliest)
               ELSE [cleared EXCEPT ![m] =
                       IF bNext[m] > booked[m]
                       THEN Interest(OwedBefore(aNext, charged, cleared, m), Rate(aNext, charged, rateOf, m))
                       ELSE @]
          /\ counted' = IF had \/ free THEN counted \cup {p} ELSE counted
          /\ invented' = (invented \/ (bNext[m] > booked[m] /\ m \notin ms /\ p \notin counted'))
          /\ lost' = (lost \/ (had /\ bNext[from] = 0 /\ Others(p, from) # {} /\ Gap(aNext, charged, from) # {}))
          /\ uncharged' = (uncharged \/ (\E k \in ms : bNext[k] = 0) \/
                         (free /\ TrueRate(aNext, charged, rateOf, m) > 0 /\ Others(p, m) = {} /\ bNext[m] = 0))
    /\ UNCHANGED <<corrected, personAmt, charged, rateOf, pastRewritten, forgotten>>

Charge(m) ==
    /\ m \notin charged
    /\ LET cNext == charged \cup {m}
           bNext == Left(booked, at, cNext)
       IN /\ charged' = cNext
          /\ booked' = bNext
          /\ bookedAmt' =
               IF CheckRecalc
               THEN RecalcFrom(at, bNext, cNext, rateOf, corrected, bookedAmt, m)
               ELSE [bookedAmt EXCEPT ![m] = IF bNext[m] = 0 THEN 0 ELSE @]
          /\ lost' = (lost \/ (booked[m] > 0 /\ bNext[m] = 0 /\ Gap(at, cNext, m) # {}))
    /\ UNCHANGED <<at, corrected, personAmt, rateOf, counted, invented, pastRewritten, forgotten, uncharged>>

\* A statement with the payments ps of a month, and with the lender's charge or without.
Import(ps, m, charge) ==
    /\ \A p \in ps : at[p] = Nowhere
    /\ LET had == {q \in Payments : at[q] = m}
           there == IF charge THEN charged \cup {m} ELSE charged
           new == IF CheckBatch THEN 1 ELSE Cardinality(ps)
           keep == CheckCorrected /\ corrected[m]
           aNext == [p \in Payments |-> IF p \in ps THEN m ELSE at[p]]
           ms == Free(aNext, there, rateOf, m + 1)
           bNext == Left(WithFree([booked EXCEPT ![m] =
                            IF keep \/ (CheckOthers /\ had # {}) \/ Rate(aNext, there, rateOf, m) = 0 THEN @ ELSE @ + new],
                            IF CheckFree THEN ms ELSE {}), aNext, there)
       IN /\ at' = aNext
          /\ charged' = there
          /\ booked' = bNext
          /\ bookedAmt' =
               IF CheckRecalc
               THEN RecalcFrom(aNext, bNext, there, rateOf, corrected, bookedAmt, m)
               ELSE [bookedAmt EXCEPT ![m] =
                       IF bNext[m] = 0 THEN 0
                       ELSE IF bNext[m] > booked[m]
                       THEN Interest(OwedBefore(aNext, there, bookedAmt, m), Rate(aNext, there, rateOf, m))
                       ELSE @]
          /\ uncharged' = (uncharged \/ \E k \in ms : bNext[k] = 0)
    /\ counted' = counted \cup ps
    /\ UNCHANGED <<corrected, personAmt, rateOf, invented, lost, pastRewritten, forgotten>>

\* A person corrects a booked interest entry to the statement amount; later months follow from it.
Correct(m) ==
    /\ booked[m] > 0
    /\ ~corrected[m]
    /\ LET cNext == [corrected EXCEPT ![m] = TRUE]
           pNext == [personAmt EXCEPT ![m] = CorrectedAmt]
           base == [bookedAmt EXCEPT ![m] = CorrectedAmt]
       IN /\ corrected' = cNext
          /\ personAmt' = pNext
          /\ bookedAmt' =
               IF CheckRecalc
               THEN RecalcFrom(at, booked, charged, rateOf, cNext, base, m + 1)
               ELSE base
    /\ UNCHANGED <<at, booked, charged, rateOf, counted, invented, lost, pastRewritten, forgotten, uncharged>>

\* A person asks for the app's estimate again on a corrected month.
UseEstimate(m) ==
    /\ booked[m] > 0
    /\ corrected[m]
    /\ LET stays == InMonth(at, m) # {} /\ Gap(at, charged, m) # {}
           bNext == [booked EXCEPT ![m] = IF stays THEN @ ELSE 0]
           cNext == [corrected EXCEPT ![m] = FALSE]
           pNext == [personAmt EXCEPT ![m] = 0]
       IN /\ booked' = bNext
          /\ corrected' = cNext
          /\ personAmt' = pNext
          /\ bookedAmt' =
               IF CheckRecalc
               THEN RecalcFrom(at, bNext, charged, rateOf, cNext, bookedAmt, m)
               ELSE [bookedAmt EXCEPT ![m] =
                       IF stays
                       THEN Interest(OwedBefore(at, charged, bookedAmt, m), Rate(at, charged, rateOf, m))
                       ELSE 0]
    /\ UNCHANGED <<at, charged, rateOf, counted, invented, lost, pastRewritten, forgotten, uncharged>>

\* A person deletes a corrected entry; later months follow and the app may book it again later.
DeleteCorrected(m) ==
    /\ booked[m] > 0
    /\ corrected[m]
    /\ LET bNext == [booked EXCEPT ![m] = 0]
           cNext == [corrected EXCEPT ![m] = FALSE]
           pNext == [personAmt EXCEPT ![m] = 0]
           base == [bookedAmt EXCEPT ![m] = 0]
       IN /\ booked' = bNext
          /\ corrected' = cNext
          /\ personAmt' = pNext
          /\ bookedAmt' =
               IF CheckRecalc
               THEN RecalcFrom(at, bNext, charged, rateOf, cNext, base, m + 1)
               ELSE base
    /\ UNCHANGED <<at, charged, rateOf, counted, invented, lost, pastRewritten, forgotten, uncharged>>

\* The months that keep their entry when the amounts become amt.
Kept(b, amt) == [m \in Months |-> IF CheckZero \/ corrected[m] \/ amt[m] > 0 THEN b[m] ELSE 0]

\* The old rate was typed wrong: replace the rate everywhere and recalculate un-corrected months.
FixRate(r, all) ==
    /\ r \in Rates
    /\ \E m \in Months : rateOf[m] # r
    /\ LET rNext == [m \in Months |-> r]
           bNext == WithFree(booked, IF CheckFree /\ all THEN Free(at, charged, rNext, 1) ELSE {})
           amtNext == IF CheckRecalc
                      THEN RecalcFrom(at, bNext, charged, rNext, corrected, bookedAmt, 1)
                      ELSE bookedAmt
       IN /\ rateOf' = rNext
          /\ bookedAmt' = amtNext
          /\ booked' = Kept(bNext, amtNext)
          /\ forgotten' = (forgotten \/ Kept(bNext, amtNext) # bNext)
    /\ UNCHANGED <<at, corrected, personAmt, charged, counted, invented, lost, pastRewritten, uncharged>>

\* The lender changes the rate starting on month from: earlier months stay as they are.
ChangeRate(r, from) ==
    /\ r \in Rates
    /\ from \in Months
    /\ \E m \in Months : m >= from /\ rateOf[m] # r
    /\ LET rNext == [m \in Months |-> IF m >= from THEN r ELSE rateOf[m]]
           wrongRates == [m \in Months |-> r]
           bNext == WithFree(booked, IF CheckFree THEN Free(at, charged, rNext, from) ELSE {})
           amtNext ==
             IF CheckRateDay
             THEN IF CheckRecalc
                  THEN RecalcFrom(at, bNext, charged, rNext, corrected, bookedAmt, from)
                  ELSE bookedAmt
             ELSE IF CheckRecalc
                  THEN RecalcFrom(at, bNext, charged, wrongRates, corrected, bookedAmt, 1)
                  ELSE bookedAmt
       IN /\ rateOf' = rNext
          /\ bookedAmt' = amtNext
          /\ booked' = Kept(bNext, amtNext)
          /\ forgotten' = (forgotten \/ Kept(bNext, amtNext) # bNext)
          /\ uncharged' = (uncharged \/ \E m \in Free(at, charged, rNext, from) : bNext[m] = 0)
          /\ pastRewritten' =
               (pastRewritten \/ (\E m \in Months : m < from /\ booked[m] > 0 /\ amtNext[m] # bookedAmt[m]))
    /\ UNCHANGED <<at, corrected, personAmt, charged, counted, invented, lost>>

Next ==
    \/ \E ps \in (SUBSET Payments) \ {{}}, m \in Months, charge \in BOOLEAN : Import(ps, m, charge)
    \/ \E p \in Payments : Remove(p) \/ \E m \in Months : Pay(p, m) \/ Move(p, m)
    \/ \E m \in Months : Charge(m) \/ Correct(m) \/ UseEstimate(m) \/ DeleteCorrected(m)
    \/ \E r \in Rates : (\E all \in BOOLEAN : FixRate(r, all)) \/ \E from \in Months : ChangeRate(r, from)

Spec == Init /\ [][Next]_vars

----
OncePerMonth == \A m \in Months : booked[m] <= 1
OnlyWithAPayment == \A m \in Months : booked[m] > 0 /\ ~corrected[m] => \E p \in Payments : at[p] = m
NeverBesideTheCharge == \A m \in charged : booked[m] = 0 \/ corrected[m] \/ Gap(at, charged, m) # {}
SavedStayAsTheyAre == ~invented
NothingLost == ~lost
CorrectedStays == \A m \in Months : (booked[m] > 0 /\ corrected[m]) => bookedAmt[m] = personAmt[m]
HistoryStays == ~pastRewritten
RateTakesNothing == ~forgotten
RateCounts == ~uncharged
AmountsMatchBalance == bookedAmt = TrueAmounts(at, booked, charged, rateOf, corrected, personAmt)
====
