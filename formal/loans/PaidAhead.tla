---- MODULE PaidAhead ----
(***************************************************************************)
(* What interest a loan with a due day is charged when its payments do not *)
(* fall in the calendar months of their due dates                          *)
(* (internal/repay/interest_due.go, chargeAt, promotePostConfirmAnchors,   *)
(* and ratesFor).                                                          *)
(*                                                                         *)
(* Payment m is due in the first half of month m (half 2m). A payment in   *)
(* the second half of month m (half 2m + 1) falls in due date m + 1's      *)
(* window (Own(2m + 1) = m + 1). Interest follows the due dates, not the   *)
(* calendar months of the payments: every due date from the first paid one *)
(* to the last costs one month of interest, carried by the first payment   *)
(* for that due date (plus any missed earlier due dates <= now).           *)
(*                                                                         *)
(* When a balance is confirmed after half conf (conf > 0), payments at     *)
(* half <= conf book no interest, and missed due dates start at            *)
(* FirstPost = (conf + 1) \div 2. A pre-confirmation partial payment       *)
(* (half <= conf) for a post-confirmation due date d >= FirstPost does not *)
(* suppress d: the first post-confirmation payment for d promotes to the   *)
(* anchor and carries d's interest (7a9d33b9d).                            *)
(*                                                                         *)
(* CheckByDue keys booking by Own(now) instead of calendar MonthOf(now).   *)
(* CheckShown has the pages count the uncharged due dates up to open.      *)
(* CheckCharged leaves out due dates with the lender's own charge.         *)
(* CheckConfirmPromote promotes unbooked pre-confirmation early payments   *)
(* to the first post-confirmation payment for the same due date.           *)
(* CheckTaxOnce books taxes & insurance at most once per due date (never a *)
(* second time for the same due date across a calendar-month boundary).    *)
(***************************************************************************)
EXTENDS Integers, Sequences, FiniteSets

CONSTANTS Months, Most, CheckByDue, CheckShown, CheckCharged, CheckConfirmPromote, CheckTaxOnce

VARIABLES
    now,     \* half months since the beginning; month m is halves 2m (due m) and 2m + 1 (early for m + 1)
    conf,    \* 0 = no confirmation, or half after which balance was confirmed (e.g. 3 = between early-for-2 and due-2)
    pays,    \* the halves of the payments, in order
    times,   \* due date -> how often its interest was booked (by app or lender)
    taxes,   \* due date -> how often its taxes & insurance were booked
    charged, \* due dates with the lender's own charge
    booking  \* due date -> the due dates that its entry is for

vars == <<now, conf, pays, times, taxes, charged, booking>>

All == 1..(Months + 1)
MonthOf(half) == half \div 2
Own(half) == MonthOf(half) + (half % 2)
Max(S) == CHOOSE x \in S : \A y \in S : y <= x
Min(S) == CHOOSE x \in S : \A y \in S : x <= y

FirstPost == IF conf = 0 THEN 1 ELSE (conf + 1) \div 2
PaidDues(p) == {Own(p[i]) : i \in DOMAIN p}
PostPays(p) == {i \in DOMAIN p : conf = 0 \/ p[i] > conf}
PostPaidDues(p) == {Own(p[i]) : i \in PostPays(p)}
PaidMonths(p) == {MonthOf(p[i]) : i \in DOMAIN p}
Booked == UNION {booking[k] : k \in All}

\* Due dates already handled so another payment for them books no interest.
SuppressedDues(p) ==
    IF CheckConfirmPromote
    THEN PostPaidDues(p) \cup Booked \cup {d \in All : d < FirstPost}
    ELSE PaidDues(p)

\* Due dates charged when paying due date d on half h.
DueFor(p, ch, d) ==
    (IF conf > 0
     THEN {k \in All : k >= FirstPost /\ k <= d /\ k \notin Booked}
     ELSE IF PaidDues(p) = {} THEN {d}
          ELSE {k \in All : k >= Min(PaidDues(p)) /\ k <= d /\ k \notin Booked})
    \ (IF CheckCharged THEN ch ELSE {})

\* Broken calendar-month counting (the old bug): counts calendar months since last payment month.
CalFor(p, ch, m) ==
    (IF PaidMonths(p) = {} THEN {m}
     ELSE {k \in All : k > Max(PaidMonths(p)) /\ k <= m})
    \ (IF CheckCharged THEN ch ELSE {})

Init ==
    /\ now = 2
    /\ conf \in {0, 3}
    /\ pays = <<>>
    /\ times = [d \in All |-> 0]
    /\ taxes = [d \in All |-> 0]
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
    /\ UNCHANGED <<pays, conf, taxes>>

Pay ==
    /\ Len(pays) < Most
    /\ Own(now) \in All
    /\ pays' = Append(pays, now)
    /\ IF conf > 0 /\ now <= conf
       THEN UNCHANGED <<times, taxes, booking>>
       ELSE LET d == Own(now)
                m == MonthOf(now)
                addTax == IF CheckTaxOnce
                          THEN (d >= FirstPost /\ d \notin PostPaidDues(pays))
                          ELSE (d >= FirstPost /\ (d \notin PostPaidDues(pays) \/ m \notin PaidMonths(pays)))
            IN /\ taxes' = IF addTax THEN [taxes EXCEPT ![d] = @ + 1] ELSE taxes
               /\ IF CheckByDue
                  THEN LET new == IF d < FirstPost \/ d \in SuppressedDues(pays) THEN {} ELSE DueFor(pays, charged, d)
                       IN /\ times' = [k \in All |-> times[k] + (IF k \in new THEN 1 ELSE 0)]
                          /\ booking' = [booking EXCEPT ![d] = IF new = {} THEN @ ELSE new]
                  ELSE LET new == IF m \in PaidMonths(pays) THEN {} ELSE CalFor(pays, charged, m)
                       IN /\ times' = [k \in All |-> times[k] + (IF k \in new THEN 1 ELSE 0)]
                          /\ booking' = [booking EXCEPT ![m] = IF new = {} THEN @ ELSE new]
    /\ UNCHANGED <<now, conf, charged>>

Next == Pay \/ \E lender \in BOOLEAN : Tick(lender)
Spec == Init /\ [][Next]_vars

----
\* Every due date from the first paid one (or FirstPost when confirmed) to the highest post-confirmation
\* paid one is charged exactly once, and no due date is ever charged twice (by app or lender).
EveryDueOnce ==
    /\ \A d \in All : times[d] <= 1
    /\ IF conf = 0
       THEN pays # <<>> => \A d \in All :
                (d >= Min(PaidDues(pays)) /\ d <= Max(PaidDues(pays))) => times[d] = 1
       ELSE PostPaidDues(pays) # {} => \A d \in All :
                (d >= FirstPost /\ d <= Max(PostPaidDues(pays))) => times[d] = 1

\* Taxes & insurance are booked at most once per due date, and every post-confirmation paid due date
\* carries both one taxes entry and one interest charge (never taxes a second time with $0 interest).
InterestAndTaxesAgree ==
    /\ \A d \in All : taxes[d] <= 1
    /\ \A d \in All :
           (d >= FirstPost /\ d \in PostPaidDues(pays)) => (taxes[d] = 1 /\ times[d] = 1)

\* The pages name as many months for the next open due date as remain uncharged up to open.
Shown(open) ==
    IF CheckShown
    THEN IF open < FirstPost \/ open \in SuppressedDues(pays)
         THEN {}
         ELSE DueFor(pays, charged, open)
    ELSE {open}

ShownIsBooked ==
    IF conf = 0
    THEN pays # <<>> => \A open \in All :
             (open > Max(PaidDues(pays)) /\ open > MonthOf(now)) =>
                 Cardinality(Shown(open)) = Cardinality({k \in Min(PaidDues(pays))..open : times[k] = 0})
    ELSE (now > conf) => \A open \in All :
             (open >= FirstPost /\ open >= MonthOf(now) /\ open \notin PostPaidDues(pays) /\
              (PostPaidDues(pays) = {} \/ open > Max(PostPaidDues(pays)))) =>
                 Cardinality(Shown(open)) = Cardinality({k \in FirstPost..open : times[k] = 0})
====
