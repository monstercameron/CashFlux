---- MODULE Share ----
(***************************************************************************)
(* Sharing money out (allocation.share in internal/kernel/allocation) and  *)
(* the transfers it leaves to be made, on several devices.                 *)
(*                                                                         *)
(* A plan is worked out from what is there and shared out later: by then   *)
(* another device may have shared out the same money, some of it may be     *)
(* spent, and the same command may arrive twice. A transfer that somebody  *)
(* decided on waits, with its money still in the account, until it is      *)
(* entered or somebody drops it. The reaction allocation.transferred and   *)
(* internal/waiting take it off the list. Every action is one kernel       *)
(* command, so it is atomic; KernelCommit shows that.                      *)
(*                                                                         *)
(* There are two places: a card, which is paid off first by a transfer,    *)
(* and a goal, which gets what is left up to its target and is set aside   *)
(* at once.                                                                *)
(*                                                                         *)
(* Once, Same, Fits, CountWaiting, MoneyOnce, ExactFirst and NotBefore     *)
(* switch the guards off one at a time.                                    *)
(***************************************************************************)
EXTENDS Integers, Sequences, FiniteSets, TLC

CONSTANTS Devices, Ids, None,
          Start, Debt, Target, MostEntered,
          Once, Same, Fits, CountWaiting, MoneyOnce, ExactFirst, NotBefore

VARIABLES
    cash,     \* what the account holds
    owed,     \* what the card still costs
    log,      \* what was shared out, oldest first
    open,     \* the entries of log whose transfer waits
    plan,     \* device -> the plan it shows
    fresh,    \* ids that no plan has yet
    entered,  \* how many transfers were entered
    paid,     \* ghost: the money of transfers made after somebody decided on them
    closed    \* ghost: the money of the transfers that were taken off the list as made

vars == <<cash, owed, log, open, plan, fresh, entered, paid, closed>>

RECURSIVE Add(_, _)
Add(f, S) == IF S = {} THEN 0 ELSE LET x == CHOOSE x \in S : TRUE IN f[x] + Add(f, S \ {x})

Smaller(a, b) == IF a < b THEN a ELSE b
Above(a) == IF a > 0 THEN a ELSE 0

Entries == 1..Len(log)
Aside == Add([i \in Entries |-> log[i].goal], Entries)
Waiting == Add([i \in Entries |-> log[i].card], open)

\* What the rules see of the transfers that wait.
Seen == IF CountWaiting THEN Waiting ELSE 0
Free == cash - Aside - Seen

Init ==
    /\ cash = Start /\ owed = Debt /\ log = <<>> /\ open = {} /\ fresh = Ids
    /\ entered = 0 /\ paid = 0 /\ closed = 0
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
    /\ UNCHANGED <<cash, owed, log, open, entered, paid, closed>>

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
                              needed |-> now.card <= Above(owed - Waiting)])
       /\ open' = IF now.card > 0 THEN open \cup {Len(log) + 1} ELSE open
    /\ UNCHANGED <<cash, owed, plan, fresh, entered, paid, closed>>

\* The entries that a transfer of this amount makes true: the one that is just as much, or else the
\* oldest ones, as long as its money lasts.
RECURSIVE Lasts(_, _)
Lasts(S, amount) ==
    IF S = {} THEN {}
    ELSE LET i == CHOOSE i \in S : \A j \in S : i <= j IN
         IF log[i].card <= amount
         THEN {i} \cup Lasts(S \ {i}, IF MoneyOnce THEN amount - log[i].card ELSE amount)
         ELSE Lasts(S \ {i}, amount)
Made(amount) ==
    LET just == {i \in open : log[i].card = amount} IN
    IF ExactFirst /\ just # {} THEN {CHOOSE i \in just : \A j \in just : i <= j} ELSE Lasts(open, amount)

Enter(amount, makes) ==
    /\ entered < MostEntered
    /\ entered' = entered + 1
    /\ cash' = cash - amount
    /\ owed' = owed - amount
    /\ open' = open \ makes
    /\ closed' = closed + Add([i \in Entries |-> log[i].card], makes)
    /\ UNCHANGED <<log, plan, fresh>>

\* Somebody pays the card and enters the transfer: one that was planned, all of them in one go, or
\* from money that is free.
Pay(amount) ==
    /\ amount <= owed
    /\ \/ amount <= cash - Aside - Waiting
       \/ amount = Waiting
       \/ \E i \in open : log[i].card = amount
    /\ Enter(amount, Made(amount))
    /\ paid' = paid + amount

\* A file brings a payment from before the plan.
PaidBefore(amount) ==
    /\ amount <= owed /\ amount <= cash - Aside - Waiting
    /\ Enter(amount, IF NotBefore THEN {} ELSE Made(amount))
    /\ UNCHANGED paid

\* Money that is free is spent.
Spend ==
    /\ cash > Aside + Waiting
    /\ cash' = cash - 1
    /\ UNCHANGED <<owed, log, open, plan, fresh, entered, paid, closed>>

\* Somebody drops a transfer from the list. The money is free again.
Forget(i) ==
    /\ open' = open \ {i}
    /\ UNCHANGED <<cash, owed, log, plan, fresh, entered, paid, closed>>

\* History only undoes what is still as the command left it, so a transfer that is made stays.
Undo ==
    /\ Len(log) > 0
    /\ log[Len(log)].card = 0 \/ Len(log) \in open
    /\ log' = SubSeq(log, 1, Len(log) - 1)
    /\ open' = open \ {Len(log)}
    /\ UNCHANGED <<cash, owed, plan, fresh, entered, paid, closed>>

Next ==
    \/ \E d \in Devices, amount \in 1..Start, id \in Ids : Show(d, amount, id)
    \/ \E d \in Devices : ShareOut(d)
    \/ \E amount \in 1..Debt : Pay(amount) \/ PaidBefore(amount)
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
\* No transfer leaves the list as made that nobody made.
OnlyMade == closed <= paid

Alike == Permutations(Ids) \cup Permutations(Devices)
====
