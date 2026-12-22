---- MODULE Sharing ----
(***************************************************************************)
(* A proposal of what to set aside, approved on several devices            *)
(* (goals.set-aside-all in internal/kernel/goals), with the round-ups      *)
(* that wait to be set aside.                                              *)
(*                                                                         *)
(* A proposal is worked out from what is there, and somebody approves it   *)
(* later: by then another device may have approved one, purchases may have  *)
(* come in, and the same approval may arrive twice. Approving is one       *)
(* kernel command, so it is atomic; KernelCommit shows that.               *)
(*                                                                         *)
(* Once, Stamps, Fits and SameRoundUps switch the guards off one at a      *)
(* time.                                                                   *)
(***************************************************************************)
EXTENDS Integers, Sequences, FiniteSets, TLC

CONSTANTS Goals, Devices, Ids, None,
          Need, Start, MostBought,
          Once, Stamps, Fits, SameRoundUps

VARIABLES
    room,     \* what the account holds
    log,      \* what was approved, oldest first
    jar,      \* the round-ups that wait
    bought,   \* ghost: all round-ups there ever were
    plan,     \* device -> the proposal it shows
    fresh     \* ids that no proposal has yet

vars == <<room, log, jar, bought, plan, fresh>>

RECURSIVE Add(_, _)
Add(f, S) == IF S = {} THEN 0 ELSE LET x == CHOOSE x \in S : TRUE IN f[x] + Add(f, S \ {x})

Entries == 1..Len(log)
\* What the month's part of a goal has got.
Got(g) == Add([i \in Entries |-> log[i].parts[g]], Entries)
\* What the entries of a goal say, which is what its stamp stands for.
Stamp(g) == {i \in Entries : log[i].parts[g] > 0}
RoundUps == Add([i \in Entries |-> log[i].roundUp], Entries)
Aside == Add([g \in Goals |-> Got(g)], Goals) + RoundUps

Init ==
    /\ room = Start /\ log = <<>> /\ jar = 0 /\ bought = 0 /\ fresh = Ids
    /\ plan = [d \in Devices |-> None]

Smaller(a, b) == IF a < b THEN a ELSE b
Lacks(g) == IF Got(g) < Need THEN Need - Got(g) ELSE 0

\* Shares out what is free among the goals of a view, in some order.
RECURSIVE Share(_, _)
Share(view, free) ==
    IF view = {} THEN [g \in Goals |-> 0]
    ELSE LET g == CHOOSE g \in view : TRUE
             part == Smaller(Lacks(g), free)
         IN [Share(view \ {g}, free - part) EXCEPT ![g] = part]

\* A device opens the drawer, for all goals or for those of one person.
Propose(d, view, id) ==
    /\ id \in fresh /\ room >= Aside
    /\ LET parts == Share(view, room - Aside)
           over == room - Aside - Add(parts, Goals)
           roundUp == IF jar <= over THEN jar ELSE 0
       IN /\ Add(parts, Goals) + roundUp > 0
          /\ plan' = [plan EXCEPT ![d] = [id |-> id, parts |-> parts, roundUp |-> roundUp,
                                          stamps |-> [g \in {g \in Goals : parts[g] > 0} |-> Stamp(g)]]]
    /\ fresh' = fresh \ {id}
    /\ UNCHANGED <<room, log, jar, bought>>

\* A purchase from money that is not set aside leaves a round-up.
Buy ==
    /\ bought < MostBought /\ room > Aside
    /\ room' = room - 1 /\ jar' = jar + 1 /\ bought' = bought + 1
    /\ UNCHANGED <<log, plan, fresh>>

Known(id) == \E i \in Entries : log[i].id = id

\* The proposal stays on the screen, so it can be sent again.
Approve(d) ==
    /\ plan[d] # None
    /\ Len(log) < Cardinality(Ids) + 1
    /\ LET p == plan[d] IN
       /\ ~(Once /\ Known(p.id))
       /\ Stamps => \A g \in DOMAIN p.stamps : p.stamps[g] = Stamp(g)
       /\ (SameRoundUps /\ p.roundUp > 0) => jar = p.roundUp
       /\ Fits => Aside + Add(p.parts, Goals) + p.roundUp <= room
       /\ log' = Append(log, [id |-> p.id, parts |-> p.parts, roundUp |-> p.roundUp])
       /\ jar' = IF p.roundUp > 0 THEN 0 ELSE jar
    /\ UNCHANGED <<room, bought, plan, fresh>>

\* Undo gives back the goals and the rule for rounding up as they were, so purchases since then
\* wait together with the ones that waited.
Undo ==
    /\ Len(log) > 0
    /\ jar' = jar + log[Len(log)].roundUp
    /\ log' = SubSeq(log, 1, Len(log) - 1)
    /\ UNCHANGED <<room, bought, plan, fresh>>

Next ==
    \/ \E d \in Devices, view \in SUBSET Goals, id \in Ids : Propose(d, view, id)
    \/ \E d \in Devices : Approve(d)
    \/ Buy
    \/ Undo

Spec == Init /\ [][Next]_vars

\* No approval is carried out twice.
OnlyOnce == \A i, j \in Entries : log[i].id = log[j].id => i = j
\* No goal gets more than its part of the month.
NoMoreThanItsPart == \A g \in Goals : Got(g) <= Need
\* What is set aside is there.
Covered == Aside <= room
\* Every round-up waits or is set aside, and none twice.
RoundUpsCount == jar + RoundUps = bought

Alike == Permutations(Ids) \cup Permutations(Devices)
====
