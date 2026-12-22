---- MODULE Spending ----
(***************************************************************************)
(* What purchases take out of a sinking fund (goals.ApplySpending, run by  *)
(* the reaction goals.spend in internal/kernel/goals).                     *)
(*                                                                         *)
(* Money is set aside in the fund and taken out of it again by hand.       *)
(* Purchases in its category are added, corrected, moved to another        *)
(* category, deleted and merged with a second copy of themselves. The fund *)
(* remembers what each purchase took. Every action is one kernel command,  *)
(* so it is atomic; KernelCommit shows that for all commands.              *)
(*                                                                         *)
(* Record, Forget, Floor and BackFirst switch the guards off one at a      *)
(* time.                                                                   *)
(***************************************************************************)
EXTENDS Integers, FiniteSets, TLC

CONSTANTS Purchases, MostSetAside, MostPrice,
          Record, Forget, Floor, BackFirst

VARIABLES
    fund,   \* what the fund holds
    price,  \* purchase -> what it spends in the category, 0 when it does not exist
    took,   \* purchase -> what the fund remembers that it took
    own     \* ghost: what people set aside, less what they took out by hand

vars == <<fund, price, took, own>>

Least(a, b) == IF a < b THEN a ELSE b

RECURSIVE Sum(_, _)
Sum(f, S) == IF S = {} THEN 0 ELSE LET p == CHOOSE p \in S : TRUE IN f[p] + Sum(f, S \ {p})

Init ==
    /\ fund = 0 /\ own = 0
    /\ price = [p \in Purchases |-> 0]
    /\ took = [p \in Purchases |-> 0]

SetAside ==
    /\ own < MostSetAside
    /\ own' = own + 1 /\ fund' = fund + 1
    /\ UNCHANGED <<price, took>>

TakeOut ==
    /\ fund > 0
    /\ own' = own - 1 /\ fund' = fund - 1
    /\ UNCHANGED <<price, took>>

\* What a purchase takes from a fund that holds h.
Take(h, cost) == IF Floor THEN Least(h, cost) ELSE cost

\* What comes back for a purchase. Without the record it is guessed from the price.
Back(p) == IF Record THEN took[p] ELSE price[p]

\* A purchase gets a new price: 0 deletes it or moves it to another category, and a price for one
\* that has none adds it or moves it here. The amount it took before comes back first.
Change(p, cost) ==
    LET back == IF BackFirst THEN Back(p) ELSE 0
        now == Take(fund + back, cost)
    IN
    /\ cost # price[p]
    /\ price' = [price EXCEPT ![p] = cost]
    /\ fund' = fund + back - now
    /\ took' = [took EXCEPT ![p] = IF cost = 0 /\ ~Forget THEN @ ELSE now]
    /\ UNCHANGED own

\* q turns out to be the same purchase as p. It goes away and p stays as it is.
Merge(p, q) ==
    /\ p # q
    /\ price[p] > 0 /\ price[p] = price[q]
    /\ Change(q, 0)

Next ==
    \/ SetAside
    \/ TakeOut
    \/ \E p \in Purchases, cost \in 0..MostPrice : Change(p, cost)
    \/ \E p, q \in Purchases : Merge(p, q)

Alike == Permutations(Purchases)

Spec == Init /\ [][Next]_vars

\* Nothing appears or disappears: the fund holds what people set aside, less what purchases took.
Conserved == fund = own - Sum(took, Purchases)

\* No fund falls below zero.
NeverBelowZero == fund >= 0

\* A purchase takes no more than it cost, and nothing when it does not exist.
NoMoreThanItCost == \A p \in Purchases : took[p] <= price[p]

\* When all purchases are gone, the fund holds what people set aside.
AllComesBack == (\A p \in Purchases : price[p] = 0) => fund = own
====
