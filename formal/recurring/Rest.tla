---- MODULE Rest ----
(***************************************************************************)
(* What is still due of a bill that is paid in parts, late or ahead        *)
(* (internal/repay, done.go and household.go; internal/kernel/recurring,   *)
(* Pay; internal/kernel/accounts, the form for a transfer).                *)
(*                                                                         *)
(* Due date k is on day 4k. Day 4k+1 is its day of grace, and money of     *)
(* those two days is for it. Money of days 4k+2 and 4k+3 makes up what is  *)
(* missing for k first, and the rest is for k+1. Once a due date is paid,  *)
(* what comes next in its days is for the one after it, and never for one  *)
(* that is further ahead. A due date that nobody dealt with stays on the   *)
(* list of the bill, and gets money first, however late it comes. Pay in   *)
(* Bills names its due date; a transfer does not, but the one that covers  *)
(* what is left of the bill in the form marks that bill as settled that    *)
(* day.                                                                    *)
(*                                                                         *)
(* CheckSaved keeps the amount of the bill when only the rest was paid.    *)
(* CheckArrives compares what arrives with what is left, and not what is   *)
(* off the debt after interest. CheckBill waits for the amount of the      *)
(* bill, and not for the smallest payment of the lender. CheckDay leaves   *)
(* late money up to the payment that settled a bill with that bill, and    *)
(* CheckLate also when the next bill was due by then: without them one     *)
(* payment settles two. CheckNext gives what comes after a due date was    *)
(* paid to the next one: without it a part of the next bill is lost for    *)
(* it. CheckOldest gives late money to older due dates that are open also  *)
(* when the next one was due by then: without it somebody who is two       *)
(* months behind pays both and is still asked for the first.               *)
(* Somebody can also skip a due date. A payment close to it, a day before  *)
(* or after here, pays it after all. CheckSkipped gives any other money to *)
(* the next one: without it that is lost for a due date that asks nothing. *)
(* internal/repay/rest_model_test.go takes random ways through this        *)
(* specification and compares Given and Rest with the code.                *)
(* internal/kernel/apphost/randomtest holds random households in two       *)
(* currencies against the same rules, also when the amount changes.        *)
(***************************************************************************)
EXTENDS Integers, Sequences, FiniteSets

CONSTANTS Dues, Most, Ask, Least, Interest, Sums,
    CheckSaved, CheckArrives, CheckBill, CheckDay, CheckLate, CheckNext, CheckOldest, CheckSkipped

VARIABLES
    day,
    pays,       \* the payments in order: [day, sum, for], where for is a due date, or 0 for a transfer
    settled,    \* due date -> the day on which it was marked, 0, or Skipped
    amount,     \* what the saved bill asks for
    onlyMarked, \* ghost: the due dates that somebody marked without a payment
    short       \* ghost: the form said that something was left after all of it was sent

vars == <<day, pays, settled, amount, onlyMarked, short>>

Last == 4 * Dues + 3
All == 1..Dues
Skipped == -1
Asked == IF CheckBill THEN amount ELSE Least

RECURSIVE SumOf(_, _)
SumOf(f, n) == IF n = 0 THEN 0 ELSE f[n] + SumOf(f, n - 1)

\* Whether a due date was settled with a payment and not only marked.
WithPayment(p, s, k) == \E i \in DOMAIN p : p[i].for = k \/ (p[i].for = 0 /\ p[i].day = s[k])

Lower(a, b) == IF a < b THEN a ELSE b
Lacks(given, k) == IF given[k] >= amount THEN 0 ELSE amount - given[k]

\* Whether money of a day still makes up what is missing for a due date before the one in whose days it came.
LateFor(p, s, day0, k) ==
    IF day0 < 4 * (k + 1)
    THEN day0 >= 4 * k + 2 /\ (s[k] = 0 \/ (CheckDay /\ WithPayment(p, s, k) /\ day0 <= s[k]))
    ELSE (CheckOldest /\ s[k] = 0) \/ (CheckLate /\ day0 <= s[k] /\ WithPayment(p, s, k))

\* Gives the due dates before a day what they lack of the money of that day, the oldest first.
RECURSIVE Late(_, _, _, _, _, _)
Late(p, s, given, day0, left, k) ==
    IF k > Dues THEN [given |-> given, left |-> left]
    ELSE LET part == IF LateFor(p, s, day0, k) THEN Lower(left, Lacks(given, k)) ELSE 0
         IN Late(p, s, [given EXCEPT ![k] = @ + part], day0, left - part, k + 1)

\* Whether a due date was paid before a day.
PaidUp(p, s, given, day0, k) ==
    /\ given[k] > 0
    /\ given[k] >= amount \/ (s[k] # 0 /\ WithPayment(p, s, k) /\ day0 > s[k])

Close(day0, k) == day0 >= 4 * k - 1 /\ day0 <= 4 * k + 1

\* Whether a due date was skipped and money of a day is not for it.
PassedOver(s, day0, k) == CheckSkipped /\ k \in All /\ s[k] = Skipped /\ ~Close(day0, k)

\* What each due date was given, one payment after the other. Pay named its due date.
RECURSIVE Give(_, _, _, _)
Give(p, s, given, i) ==
    IF i > Len(p) THEN given
    ELSE IF p[i].for # 0 THEN Give(p, s, given, i + 1)
    ELSE LET late == Late(p, s, given, p[i].day, p[i].sum, 1)
             own == (p[i].day + 2) \div 4
             over == PassedOver(s, p[i].day, own) \/ (CheckNext /\ own \in All /\ PaidUp(p, s, late.given, p[i].day, own))
             to == IF over /\ ~PassedOver(s, p[i].day, own + 1) THEN own + 1 ELSE own
         IN Give(p, s, IF to \in All THEN [late.given EXCEPT ![to] = @ + late.left] ELSE late.given, i + 1)

Given(p, s) ==
    Give(p, s, [k \in All |-> SumOf([i \in DOMAIN p |-> IF p[i].for = k THEN p[i].sum ELSE 0], Len(p))], 1)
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

Skip(k) ==
    /\ k \in Open
    /\ settled' = [settled EXCEPT ![k] = Skipped]
    /\ onlyMarked' = onlyMarked \cup {k}
    /\ UNCHANGED <<day, pays, amount, short>>

Next ==
    \/ Tick
    \/ \E sum \in Sums : Send(sum) \/ SendFor(sum)
    \/ \E k \in All : Pay(k) \/ Mark(k) \/ Skip(k)

Spec == Init /\ [][Next]_vars

----
AmountStays == amount = Ask
AllOfItIsAllOfIt == ~short

\* Every bill that is done without somebody's word alone was paid in full, and no money counted twice.
SettledIsPaid ==
    Ask * Cardinality({k \in All \ onlyMarked : Done(pays, settled, k)})
        <= SumOf([i \in DOMAIN pays |-> pays[i].sum], Len(pays))

\* What was sent once everything was due is never asked for again: what is still asked for is what is missing.
NotAskedAgain ==
    LET total == SumOf([i \in DOMAIN pays |-> pays[i].sum], Len(pays))
        due == Dues * amount
    IN (\A k \in All : settled[k] = 0) /\ (\A i \in DOMAIN pays : pays[i].for = 0 /\ pays[i].day >= 4 * Dues)
        => SumOf([k \in All |-> Rest(k)], Dues) = IF total >= due THEN 0 ELSE due - total

\* A paid due date keeps no more than what the payment that completed it was too much, as long as the next one asks for
\* something. When that one was skipped, more money is something extra on the debt.
NothingIsLost == settled[2] # Skipped => Given(pays, settled)[1] < amount + (CHOOSE m \in Sums : \A n \in Sums : n <= m)

\* A skipped due date keeps no money that did not come close to it, unless the one after it was skipped too.
SkippedTakesNothing ==
    \A k \in All :
        /\ settled[k] = Skipped
        /\ k + 1 \in All => settled[k + 1] # Skipped
        /\ \A i \in DOMAIN pays : pays[i].for # k /\ ~Close(pays[i].day, k)
        => Given(pays, settled)[k] = 0
====
