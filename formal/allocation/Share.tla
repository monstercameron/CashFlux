---- MODULE Share ----
(***************************************************************************)
(* Sharing money out (allocation.share in internal/kernel/allocation) and  *)
(* the transfers it leaves to be made, on several devices.                 *)
(*                                                                         *)
(* A plan is worked out from what is there and shared out later: by then   *)
(* another device may have shared out the same money, some of it may be     *)
(* spent, and the same command may arrive twice. A transfer that somebody  *)
(* decided on waits, with its money still in the account, until it is      *)
(* entered or somebody drops it. internal/waiting works out from the       *)
(* transfers which ones wait each time somebody looks, so one that is      *)
(* taken back waits again. A decision knows the transfers that were there  *)
(* when it was made, and none of them makes it. Every action is one kernel *)
(* command, so it is atomic; KernelCommit shows that.                      *)
(*                                                                         *)
(* There are two places: a card, which is paid off first by a transfer,    *)
(* and a goal, which gets what is left up to its target and is set aside   *)
(* at once.                                                                *)
(*                                                                         *)
(* Once, Same, Fits, CountWaiting, MoneyOnce, ExactFirst, NotBefore and    *)
(* Knows switch the guards off one at a time.                              *)
(***************************************************************************)
EXTENDS Integers, Sequences, FiniteSets, TLC

CONSTANTS Devices, Ids, None,
          Start, Debt, Target, MostEntered,
          Once, Same, Fits, CountWaiting, MoneyOnce, ExactFirst, NotBefore, Knows

VARIABLES
    cash,     \* what the account holds
    owed,     \* what the card still costs
    log,      \* what was shared out, oldest first
    dropped,  \* the entries of log whose transfer somebody took off the list
    plan,     \* device -> the plan it shows
    fresh,    \* ids that no plan has yet
    pays      \* the transfers that were entered, oldest first; one that is taken back moves nothing

vars == <<cash, owed, log, dropped, plan, fresh, pays>>

RECURSIVE Add(_, _)
Add(f, S) == IF S = {} THEN 0 ELSE LET x == CHOOSE x \in S : TRUE IN f[x] + Add(f, S \ {x})

Smaller(a, b) == IF a < b THEN a ELSE b
Above(a) == IF a > 0 THEN a ELSE 0

Entries == 1..Len(log)
Aside == Add([i \in Entries |-> log[i].goal], Entries)

\* Whether a transfer can make a decision true.
Settles(k, i) == /\ NotBefore => ~pays[k].before
                 /\ Knows => log[i].knew < k

\* The entries of S that a transfer of this amount makes true: the one that is just as much, or else the
\* oldest ones, as long as its money lasts.
RECURSIVE Lasts(_, _)
Lasts(S, amount) ==
    IF S = {} THEN {}
    ELSE LET i == CHOOSE i \in S : \A j \in S : i <= j IN
         IF log[i].card <= amount
         THEN {i} \cup Lasts(S \ {i}, IF MoneyOnce THEN amount - log[i].card ELSE amount)
         ELSE Lasts(S \ {i}, amount)
Made(S, amount) ==
    LET just == {i \in S : log[i].card = amount} IN
    IF ExactFirst /\ just # {} THEN {CHOOSE i \in just : \A j \in just : i <= j} ELSE Lasts(S, amount)

\* The entries that the first k transfers have made true, and those that still wait.
Wanted == {i \in Entries : log[i].card > 0} \ dropped
RECURSIVE After(_)
After(k) ==
    IF k = 0 THEN {}
    ELSE LET done == After(k - 1) IN done \cup Made({i \in Wanted \ done : Settles(k, i)}, pays[k].amount)
Done == After(Len(pays))
open == Wanted \ Done
Waiting == Add([i \in Entries |-> log[i].card], open)

\* What the rules see of the transfers that wait.
Seen == IF CountWaiting THEN Waiting ELSE 0
Free == cash - Aside - Seen

Init ==
    /\ cash = Start /\ owed = Debt /\ log = <<>> /\ dropped = {} /\ fresh = Ids
    /\ pays = <<>>
    /\ plan = [d \in Devices |-> None]

\* The split of an amount as things are now.
Split(amount) ==
    LET card == Smaller(amount, Above(owed - Seen))
    IN [card |-> card, goal |-> Smaller(amount - card, Above(Target - Aside))]
Gives(parts) == parts.card + parts.goal

\* A device shows a plan. A person may ask for more than is free, and then it cannot be shared out yet.
Show(d, amount, id) ==
    /\ id \in fresh
    /\ plan' = [plan EXCEPT ![d] = [id |-> id, amount |-> amount, parts |-> Split(amount)]]
    /\ fresh' = fresh \ {id}
    /\ UNCHANGED <<cash, owed, log, dropped, pays>>

Known(id) == \E i \in Entries : log[i].id = id

\* The plan stays on the screen, so it can be sent again.
ShareOut(d) ==
    /\ plan[d] # None
    /\ Len(log) < Cardinality(Ids) + 1
    /\ LET p == plan[d]
           now == Split(p.amount) IN
       /\ ~(Once /\ Known(p.id))
       /\ Same => now = p.parts
       /\ Fits => p.amount <= Free
       /\ Gives(now) > 0
       /\ log' = Append(log, [id |-> p.id, card |-> now.card, goal |-> now.goal, shown |-> p.parts,
                              knew |-> Len(pays), needed |-> now.card <= Above(owed - Waiting)])
    /\ UNCHANGED <<cash, owed, dropped, plan, fresh, pays>>

Enter(amount, before) ==
    /\ Len(pays) < MostEntered
    /\ pays' = Append(pays, [amount |-> amount, before |-> before])
    /\ cash' = cash - amount
    /\ owed' = owed - amount
    /\ UNCHANGED <<log, dropped, plan, fresh>>

\* Somebody pays the card and enters the transfer: one that was planned, all of them in one go, or
\* from money that is free.
Pay(amount) ==
    /\ amount <= owed
    /\ \/ amount <= cash - Aside - Waiting
       \/ amount = Waiting
       \/ \E i \in open : log[i].card = amount
    /\ Enter(amount, FALSE)

\* A file brings a payment from before the plan.
PaidBefore(amount) ==
    /\ amount <= owed /\ amount <= cash - Aside - Waiting
    /\ Enter(amount, TRUE)

\* A transfer is taken back or removed.
TakeBack(k) ==
    /\ pays[k].amount > 0
    /\ pays' = [pays EXCEPT ![k].amount = 0]
    /\ cash' = cash + pays[k].amount
    /\ owed' = owed + pays[k].amount
    /\ UNCHANGED <<log, dropped, plan, fresh>>

\* Money that is free is spent.
Spend ==
    /\ cash > Aside + Waiting
    /\ cash' = cash - 1
    /\ UNCHANGED <<owed, log, dropped, plan, fresh, pays>>

\* Somebody drops a transfer from the list. The money is free again.
Forget(i) ==
    /\ dropped' = dropped \cup {i}
    /\ UNCHANGED <<cash, owed, log, plan, fresh, pays>>

\* History only undoes what is still as the command left it, so what was dropped stays.
Undo ==
    /\ Len(log) > 0
    /\ Len(log) \notin dropped
    /\ log' = SubSeq(log, 1, Len(log) - 1)
    /\ UNCHANGED <<cash, owed, dropped, plan, fresh, pays>>

Next ==
    \/ \E d \in Devices, amount \in 1..Start, id \in Ids : Show(d, amount, id)
    \/ \E d \in Devices : ShareOut(d)
    \/ \E amount \in 1..Debt : Pay(amount) \/ PaidBefore(amount)
    \/ \E k \in 1..Len(pays) : TakeBack(k)
    \/ \E i \in open : Forget(i)
    \/ Spend
    \/ Undo

Spec == Init /\ [][Next]_vars

\* Nothing is shared out twice.
OnlyOnce == \A i, j \in Entries : log[i].id = log[j].id => i = j
\* What happened is what the person saw.
AsShown == \A i \in Entries : log[i].shown = [card |-> log[i].card, goal |-> log[i].goal]
\* The money that was given away is there.
Covered == Aside + Waiting <= cash
\* No place gets more than it can take.
NoMoreThanItTakes == Aside <= Target /\ \A i \in Entries : log[i].needed
\* No decision counts as made that nobody made: what was decided once k transfers were there is paid by
\* the money of later ones.
OnlyMade == \A k \in 0..Len(pays) :
    Add([i \in Entries |-> log[i].card], {i \in Done : log[i].knew >= k})
        <= Add([j \in 1..Len(pays) |-> pays[j].amount], {j \in (k + 1)..Len(pays) : ~pays[j].before})
\* A decision that is made stays so when somebody decides again.
StaysMade == [][(\E d \in Devices : ShareOut(d)) => Done \subseteq Done']_vars

Alike == Permutations(Ids) \cup Permutations(Devices)
====
