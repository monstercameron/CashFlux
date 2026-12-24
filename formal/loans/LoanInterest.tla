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
(*                                                                         *)
(* CheckOthers looks for another payment in the month before booking,      *)
(* CheckLeft before taking back, CheckCharge for the charge of the lender, *)
(* and CheckHad whether a payment that moves had interest booked. An       *)
(* imported statement brings several payments, and often the charge, in    *)
(* one command; CheckBatch books once for all of them.                     *)
(***************************************************************************)
EXTENDS Integers, FiniteSets

CONSTANTS New, Saved, Months, CheckOthers, CheckLeft, CheckCharge, CheckHad, CheckBatch

Payments == New \cup Saved
Nowhere == 0

VARIABLES
    at,        \* payment -> the month it is in, or Nowhere
    booked,    \* month -> how many entries of interest it has
    charged,   \* the months with a charge of the lender
    counted,   \* ghost: the payments made since interest is booked
    invented,  \* ghost: interest was booked for a payment from before
    lost       \* ghost: interest was taken back while a payment needed it

vars == <<at, booked, charged, counted, invented, lost>>

Others(p, m) == {q \in Payments \ {p} : at[q] = m}

Init ==
    /\ at = [p \in Payments |-> IF p \in Saved THEN 1 ELSE Nowhere]
    /\ booked = [m \in Months |-> 0]
    /\ charged = {}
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
    /\ at' = [at EXCEPT ![p] = m]
    /\ booked' = [booked EXCEPT ![m] = With(p, m, @)]
    /\ counted' = counted \cup {p}
    /\ UNCHANGED <<charged, invented, lost>>

Remove(p) ==
    /\ at[p] # Nowhere
    /\ at' = [at EXCEPT ![p] = Nowhere]
    /\ booked' = [booked EXCEPT ![at[p]] = Without(p, at[p], @)]
    /\ lost' = (lost \/ (booked[at[p]] > 0 /\ booked'[at[p]] = 0 /\ Others(p, at[p]) # {}))
    /\ UNCHANGED <<charged, counted, invented>>

Move(p, m) ==
    /\ at[p] \notin {Nowhere, m}
    /\ LET from == at[p]
           had == booked[from] > 0
           goes == ~CheckHad \/ had
       IN /\ at' = [at EXCEPT ![p] = m]
          /\ booked' = [booked EXCEPT ![from] = Without(p, from, @), ![m] = IF goes THEN With(p, m, @) ELSE @]
          /\ counted' = IF had THEN counted \cup {p} ELSE counted
          /\ invented' = (invented \/ (booked'[m] > booked[m] /\ p \notin counted'))
          /\ lost' = (lost \/ (had /\ booked'[from] = 0 /\ Others(p, from) # {}))
    /\ UNCHANGED charged

Charge(m) ==
    /\ m \notin charged
    /\ charged' = charged \cup {m}
    /\ booked' = [booked EXCEPT ![m] = 0]
    /\ UNCHANGED <<at, counted, invented, lost>>

\* A statement with the payments ps of a month, and with the lender's charge or without.
Import(ps, m, charge) ==
    /\ \A p \in ps : at[p] = Nowhere
    /\ LET had == {q \in Payments : at[q] = m}
           there == IF charge THEN charged \cup {m} ELSE charged
           new == IF CheckBatch THEN 1 ELSE Cardinality(ps)
           was == IF charge /\ CheckCharge THEN 0 ELSE booked[m]
       IN /\ at' = [p \in Payments |-> IF p \in ps THEN m ELSE at[p]]
          /\ charged' = there
          /\ booked' = [booked EXCEPT ![m] =
                IF (CheckOthers /\ had # {}) \/ (CheckCharge /\ m \in there) THEN was ELSE was + new]
    /\ counted' = counted \cup ps
    /\ UNCHANGED <<invented, lost>>

Next ==
    \/ \E ps \in (SUBSET Payments) \ {{}}, m \in Months, charge \in BOOLEAN : Import(ps, m, charge)
    \/ \E p \in Payments : Remove(p) \/ \E m \in Months : Pay(p, m) \/ Move(p, m)
    \/ \E m \in Months : Charge(m)

Spec == Init /\ [][Next]_vars

----
OncePerMonth == \A m \in Months : booked[m] <= 1
OnlyWithAPayment == \A m \in Months : booked[m] > 0 => \E p \in Payments : at[p] = m
NeverBesideTheCharge == \A m \in charged : booked[m] = 0
SavedStayAsTheyAre == ~invented
NothingLost == ~lost
====
