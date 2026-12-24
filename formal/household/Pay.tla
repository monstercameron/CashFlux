---- MODULE Pay ----
(***************************************************************************)
(* Marking a debt as paid (internal/kernel/household)                      *)
(*                                                                         *)
(* Two devices hold a copy of the costs and payments. On each, costs are   *)
(* added, and somebody marks the debt that the page shows as paid, all of  *)
(* it or a part. The page can be older than the data. A device can take    *)
(* over the records of the other one at any time.                          *)
(*                                                                         *)
(* A debt is named after the costs and payments it rests on, and the       *)
(* payment after the debt. Every action is one kernel command, so it is    *)
(* atomic; KernelCommit shows that for all commands.                       *)
(*                                                                         *)
(* CheckShown and SameIds switch the guards off one at a time.             *)
(***************************************************************************)
EXTENDS Integers, FiniteSets, TLC

CONSTANTS Devices, Costs, Each, CheckShown, SameIds

VARIABLES
    dev,    \* device -> its copy: costs, and payments with the debt, who made the id, and the amount
    shown,  \* device -> the debt on the page, or the copy it was read from
    wrong   \* ghost: a payment was recorded for a debt that was not there any more

vars == <<dev, shown, wrong>>

RECURSIVE Sum(_)
Sum(paid) == IF paid = {} THEN 0 ELSE LET p == CHOOSE p \in paid : TRUE IN p.amount + Sum(paid \ {p})

Owed(s) == Each * Cardinality(s.costs) - Sum(s.paid)

\* The debt: the costs, and the ids of the payments made so far.
Debt(s) == <<s.costs, {<<p.debt, p.by>> : p \in s.paid}>>

Init ==
    /\ dev = [d \in Devices |-> [costs |-> {}, paid |-> {}]]
    /\ shown = dev
    /\ wrong = FALSE

Split(d, c) ==
    /\ c \notin dev[d].costs
    /\ dev' = [dev EXCEPT ![d].costs = @ \cup {c}]
    /\ UNCHANGED <<shown, wrong>>

Look(d) ==
    /\ shown' = [shown EXCEPT ![d] = dev[d]]
    /\ UNCHANGED <<dev, wrong>>

\* Somebody marks what the page shows. Without the check the command would book it on whatever is there.
Mark(d, amount) ==
    LET s == dev[d] seen == shown[d] IN
    /\ amount <= Owed(seen)
    /\ CheckShown => Debt(seen) = Debt(s)
    /\ dev' = [dev EXCEPT ![d].paid = @ \cup
         {[debt |-> Debt(s), by |-> IF SameIds THEN "id" ELSE d, amount |-> amount]}]
    /\ wrong' = (wrong \/ Debt(seen) # Debt(s))
    /\ UNCHANGED shown

\* d takes over the records of e. A payment that both have is one record, with the amount of either side.
Sync(d, e) ==
    LET mine == dev[d].paid theirs == dev[e].paid
        Same(p, q) == p.debt = q.debt /\ p.by = q.by IN
    \E keep \in {mine, theirs} :
        LET other == IF keep = mine THEN theirs ELSE mine IN
        /\ dev' = [dev EXCEPT ![d] = [costs |-> dev[d].costs \cup dev[e].costs,
             paid |-> keep \cup {q \in other : \A p \in keep : ~Same(p, q)}]]
        /\ UNCHANGED <<shown, wrong>>

Next == \E d \in Devices :
    \/ Look(d)
    \/ \E c \in Costs : Split(d, c)
    \/ \E amount \in 1..(Each * Cardinality(Costs)) : Mark(d, amount)
    \/ \E e \in Devices \ {d} : Sync(d, e)

Alike == Permutations(Devices) \cup Permutations(Costs)

Spec == Init /\ [][Next]_vars

\* Nothing is recorded for a debt that has changed or was paid since the page showed it.
AsShown == ~wrong

\* However the copies are combined, one debt is paid at most once.
PaidOnce == \A d \in Devices : \A p, q \in dev[d].paid : p.debt = q.debt => p = q
====
