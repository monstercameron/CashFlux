---- MODULE HistorySize ----
(***************************************************************************)
(* How large the history of changes may get (#683). Every entry keeps the  *)
(* values its undo needs. When they are more than Limit together, those of *)
(* the oldest entries are dropped, when a device gets round to it (Trim).  *)
(*                                                                         *)
(* An entry keeps saying how large its values were. So what a device drops *)
(* depends only on which entries there are, and not on when it cleared up  *)
(* or what came later from another device, which can be older. Without     *)
(* CheckSaid a device counts only the values it still has: then an old     *)
(* entry that arrives late keeps its values although newer ones lost       *)
(* theirs, and on the other device it is the other way around.             *)
(***************************************************************************)
EXTENDS Integers, FiniteSets

CONSTANTS MaxAt, Sizes, Limit, CheckSaid

Devices == {1, 2}

VARIABLES
    has,      \* device -> set of [at, size, values]
    cleared   \* the devices that have cleared up since their entries last changed

vars == <<has, cleared>>

Init == has = [d \in Devices |-> {}] /\ cleared = {}

RECURSIVE Sum(_)
Sum(S) == IF S = {} THEN 0 ELSE LET e == CHOOSE e \in S : TRUE IN e.size + Sum(S \ {e})

From(S, e) == {f \in S : f.at >= e.at}
Fits(S, e) == Sum(From(S, e)) <= Limit

Used == {e.at : e \in has[1] \cup has[2]}

Make(d) ==
    /\ \E at \in (1..MaxAt) \ Used, size \in Sizes :
        has' = [has EXCEPT ![d] = @ \cup {[at |-> at, size |-> size, values |-> TRUE]}]
    /\ cleared' = cleared \ {d}

Trim(d) ==
    /\ LET counted == IF CheckSaid THEN has[d] ELSE {e \in has[d] : e.values}
       IN has' = [has EXCEPT ![d] = {[e EXCEPT !.values = e.values /\ Fits(counted, e)] : e \in @}]
    /\ cleared' = cleared \cup {d}

\* The devices hear everything of each other. Where their copies differ, those of w win.
Sync(w) ==
    /\ has[1] # has[2]
    /\ LET all == has[w] \cup {e \in has[3 - w] : ~\E f \in has[w] : f.at = e.at}
       IN has' = [d \in Devices |-> all]
    /\ cleared' = {}

Next == \E d \in Devices : Make(d) \/ Trim(d) \/ Sync(d)

Spec == Init /\ [][Next]_vars

----
\* A device that has cleared up keeps the values of the newest entries that fit, and of no others.
NewestThatFit == \A d \in cleared : \A e \in has[d] : e.values <=> Fits(has[d], e)

\* What it keeps is within the limit.
WithinLimit == \A d \in cleared : Sum({e \in has[d] : e.values}) <= Limit

\* Devices with the same entries that have both cleared up can undo the same.
SameEverywhere == cleared = Devices /\ {e.at : e \in has[1]} = {e.at : e \in has[2]} => has[1] = has[2]
====
