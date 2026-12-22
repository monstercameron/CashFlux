---- MODULE Moving ----
(***************************************************************************)
(* Money that is moved to another account for a goal, and taken back       *)
(* (goals.set-aside and goals.take-back in internal/kernel/goals).          *)
(*                                                                         *)
(* A form can be sent twice, and an Undo can meet a purchase that has used *)
(* the money. Every action is one kernel command, so it is atomic;         *)
(* KernelCommit shows that for all commands.                               *)
(*                                                                         *)
(* BothSides, Once, WithTheMoney and OnlyWhatIsLeft switch the guards off  *)
(* one at a time. Without BothSides this is issue #586.                    *)
(***************************************************************************)
EXTENDS Integers, Sequences, FiniteSets, TLC

CONSTANTS Requests, Most, Start,
          BothSides, Once, WithTheMoney, OnlyWhatIsLeft

VARIABLES
    from, to,  \* what the two accounts hold
    aside,     \* what is set aside for the goal in the second account
    log,       \* the entries of the goal, oldest first: [id, amount]
    spent,     \* ghost: what purchases took out of the household
    meant      \* ghost: request -> what the person wanted moved by it, 0 when it is not in force

vars == <<from, to, aside, log, spent, meant>>

RECURSIVE Sum(_, _)
Sum(f, S) == IF S = {} THEN 0 ELSE LET r == CHOOSE r \in S : TRUE IN f[r] + Sum(f, S \ {r})

Init ==
    /\ from = Start /\ to = 0 /\ aside = 0 /\ log = <<>> /\ spent = 0
    /\ meant = [r \in Requests |-> 0]

Known(r) == \E i \in 1..Len(log) : log[i].id = r

\* A form is sent, possibly for the second time.
Move(r, amount) ==
    /\ Len(log) < Cardinality(Requests) + 1
    /\ meant[r] \in {0, amount}
    /\ from >= amount
    /\ meant' = [meant EXCEPT ![r] = amount]
    /\ IF Once /\ Known(r)
       THEN UNCHANGED <<from, to, aside, log, spent>>
       ELSE /\ from' = from - amount
            /\ to' = IF BothSides THEN to + amount ELSE to
            /\ aside' = aside + amount
            /\ log' = Append(log, [id |-> r, amount |-> amount])
            /\ UNCHANGED spent

\* A purchase in the category of the goal is paid with money that is set aside.
Spend(amount) ==
    /\ aside >= amount /\ to >= amount
    /\ aside' = aside - amount /\ to' = to - amount /\ spent' = spent + amount
    /\ UNCHANGED <<from, log, meant>>

\* The last entry is taken back, with the transactions booked for it.
TakeBack ==
    /\ Len(log) > 0
    /\ LET last == log[Len(log)] IN
       /\ OnlyWhatIsLeft => aside >= last.amount
       /\ aside' = aside - last.amount
       /\ IF WithTheMoney
          THEN from' = from + last.amount /\ to' = to - last.amount
          ELSE UNCHANGED <<from, to>>
       /\ log' = SubSeq(log, 1, Len(log) - 1)
       /\ meant' = [meant EXCEPT ![last.id] = 0]
       /\ UNCHANGED spent

Next ==
    \/ \E r \in Requests, amount \in 1..Most : Move(r, amount)
    \/ \E amount \in 1..Most : Spend(amount)
    \/ TakeBack

Spec == Init /\ [][Next]_vars

\* Saving makes nobody richer or poorer: only purchases take money out of the household.
NetWorthKept == from + to + spent = Start
\* The second account holds what is set aside in it.
Covered == aside <= to
NeverBelowZero == aside >= 0
\* What is set aside is what the person asked for, once, less what was spent of it.
AsAsked == aside + spent = Sum(meant, Requests)
\* The first account lacks what the person wanted moved and nothing else, also after a take-back.
OnlyWhatWasMoved == from = Start - Sum(meant, Requests)

Alike == Permutations(Requests)
====
