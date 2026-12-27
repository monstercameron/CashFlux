---- MODULE Rest ----
(***************************************************************************)
(* What is still due of a bill that is paid in parts, late or ahead        *)
(* (internal/repay, done.go and household.go; internal/kernel/recurring,   *)
(* Pay; internal/kernel/accounts, the form for a transfer).                *)
(*                                                                         *)
(* Due date k is on day 4k. Day 4k+1 is its day of grace, and money of     *)
(* those two days is for it alone. Money of days 4k+2 and 4k+3 makes up    *)
(* what is missing for k first, and the rest is for k+1. Pay in Bills      *)
(* names its due date; a transfer does not, but the one that covers what   *)
(* is left of the bill in the form marks that bill as settled that day.    *)
(*                                                                         *)
(* CheckSaved keeps the amount of the bill when only the rest was paid.    *)
(* CheckArrives compares what arrives with what is left, and not what is   *)
(* off the debt after interest. CheckBill waits for the amount of the      *)
(* bill, and not for the smallest payment of the lender. CheckDay leaves   *)
(* late money up to the payment that settled a bill with that bill, and    *)
(* CheckLate also when the next bill was due by then: without them one     *)
(* payment settles two. internal/kernel/apphost/randomtest holds random    *)
(* households in two currencies against the same rules.                     *)
(***************************************************************************)
EXTENDS Integers, Sequences, FiniteSets

CONSTANTS Dues, Most, Ask, Least, Interest, Sums,
    CheckSaved, CheckArrives, CheckBill, CheckDay, CheckLate

VARIABLES
    day,
    pays,       \* the payments in order: [day, sum, for], where for is a due date, or 0 for a transfer
    settled,    \* due date -> the day on which it was marked, or 0
    amount,     \* what the saved bill asks for
    onlyMarked, \* ghost: the due dates that somebody marked without a payment
    short       \* ghost: the form said that something was left after all of it was sent

vars == <<day, pays, settled, amount, onlyMarked, short>>

Last == 4 * Dues + 3
All == 1..Dues
Asked == IF CheckBill THEN amount ELSE Least

RECURSIVE SumOf(_, _)
SumOf(f, n) == IF n = 0 THEN 0 ELSE f[n] + SumOf(f, n - 1)

\* Takes at most room from the payments of the days that pass a test, the oldest first.
RECURSIVE Take(_, _, _, _, _)
Take(p, left, days, room, i) ==
    IF i > Len(p) THEN [left |-> left, got |-> 0]
    ELSE LET part == IF p[i].for = 0 /\ p[i].day \in days THEN (IF left[i] < room THEN left[i] ELSE room) ELSE 0
             next == Take(p, [left EXCEPT ![i] = @ - part], days, room - part, i + 1)
         IN [left |-> next.left, got |-> part + next.got]

Everything == 1000

\* Whether a due date was settled with a payment and not only marked.
WithPayment(p, s, k) == \E i \in DOMAIN p : p[i].for = k \/ (p[i].for = 0 /\ p[i].day = s[k])

\* What each due date was given, one after the other. left is what is not given yet of every payment.
RECURSIVE Give(_, _, _, _, _)
Give(p, s, left, given, k) ==
    IF k > Dues THEN given
    ELSE LET named == SumOf([i \in DOMAIN p |-> IF p[i].for = k THEN p[i].sum ELSE 0], Len(p))
             own == Take(p, left, {4 * k - 2, 4 * k - 1, 4 * k, 4 * k + 1}, Everything, 1)
             first == named + own.got
             open == IF first >= amount THEN 0 ELSE amount - first
             zone == {4 * k + 2, 4 * k + 3}
             days == IF s[k] = 0 THEN zone
                     ELSE IF CheckDay /\ WithPayment(p, s, k) THEN {d \in zone : d <= s[k]} ELSE {}
             late == Take(p, own.left, days, open, 1)
             after == IF CheckLate /\ s[k] >= 4 * (k + 1) THEN {s[k]} ELSE {}
             later == Take(p, late.left, after, open - late.got, 1)
         IN Give(p, s, later.left, [given EXCEPT ![k] = first + late.got + later.got], k + 1)

Given(p, s) == Give(p, s, [i \in DOMAIN p |-> p[i].sum], [k \in All |-> 0], 1)
Done(p, s, k) == s[k] # 0 \/ Given(p, s)[k] >= Asked
Rest(k) == IF Done(pays, settled, k) THEN 0 ELSE amount - Given(pays, settled)[k]
Open == {k \in All : Rest(k) > 0}
First(S) == CHOOSE k \in S : \A j \in S : k <= j

Init ==
    /\ day = 2
    /\ pays = <<>>
    /\ settled = [k \in All |-> 0]
    /\ amount = Ask
    /\ onlyMarked = {}
    /\ short = FALSE

Tick == day < Last /\ day' = day + 1 /\ UNCHANGED <<pays, settled, amount, onlyMarked, short>>

Entry(sum, for) == Append(pays, [day |-> day, sum |-> sum, for |-> for])

\* A transfer to the debt that names no bill.
Send(sum) ==
    /\ Len(pays) < Most
    /\ pays' = Entry(sum, 0)
    /\ UNCHANGED <<day, settled, amount, onlyMarked, short>>

\* A transfer for the bill that the form offers: the first one that is open.
SendFor(sum) ==
    /\ Len(pays) < Most
    /\ Open # {}
    /\ LET k == First(Open)
           counts == IF CheckArrives THEN sum ELSE sum - Interest
           covers == counts >= Rest(k)
       IN /\ settled' = IF covers THEN [settled EXCEPT ![k] = day] ELSE settled
          /\ short' = (short \/ (sum >= Rest(k) /\ ~covers))
    /\ pays' = Entry(sum, 0)
    /\ UNCHANGED <<day, amount, onlyMarked>>

\* Pay in Bills books what is left of a bill.
Pay(k) ==
    /\ Len(pays) < Most
    /\ k \in Open
    /\ pays' = Entry(Rest(k), k)
    /\ settled' = [settled EXCEPT ![k] = day]
    /\ amount' = IF CheckSaved THEN amount ELSE Rest(k)
    /\ UNCHANGED <<day, onlyMarked, short>>

Mark(k) ==
    /\ k \in Open
    /\ settled' = [settled EXCEPT ![k] = day]
    /\ onlyMarked' = onlyMarked \cup {k}
    /\ UNCHANGED <<day, pays, amount, short>>

Next ==
    \/ Tick
    \/ \E sum \in Sums : Send(sum) \/ SendFor(sum)
    \/ \E k \in All : Pay(k) \/ Mark(k)

Spec == Init /\ [][Next]_vars

----
AmountStays == amount = Ask
AllOfItIsAllOfIt == ~short

\* Every bill that is done without somebody's word alone was paid in full, and no money counted twice.
SettledIsPaid ==
    Ask * Cardinality({k \in All \ onlyMarked : Done(pays, settled, k)})
        <= SumOf([i \in DOMAIN pays |-> pays[i].sum], Len(pays))
====
