---- MODULE HistoryDevices ----
(***************************************************************************)
(* The history of changes on two devices of a household. History.tla says  *)
(* what an undo does to the records. This says that both devices come to   *)
(* the same history: undoing a change on both, before they hear of each    *)
(* other, is undoing it once, and what can still be undone does not depend *)
(* on which device one looks at.                                           *)
(*                                                                         *)
(* An entry is a change (step 0), the undo of it (1), the entry that put   *)
(* it back (2), and so on. Its id follows from what it takes back. The     *)
(* values an undo needs are dropped when the entry is Keep days old, when  *)
(* a device gets round to it (Trim). A device that was off keeps them      *)
(* longer.                                                                 *)
(*                                                                         *)
(* When both have an entry with the same id, either copy can win, but the  *)
(* same one on both: that is what a sync does. Changes do not affect each  *)
(* other here, so one is enough to check. The clocks of the two agree      *)
(* here; HistoryClocks.tla is about one that is ahead.                     *)
(***************************************************************************)
EXTENDS Integers, FiniteSets

CONSTANTS MaxChanges, MaxSteps, MaxDay, Keep, CheckSameId, CheckByTime

Devices == {1, 2}

VARIABLES
    today,
    has,      \* device -> set of [change, step, by, at, got, values]
    changes,  \* how many changes were made
    met       \* the devices have heard everything of each other

vars == <<today, has, changes, met>>

Init == today = 0 /\ has = [d \in Devices |-> {}] /\ changes = 0 /\ met = TRUE

Id(e) == <<e.change, e.step, e.by>>
Of(d, c) == {e \in has[d] : e.change = c}
\* The last word on a change.
Standing(d, c) == CHOOSE e \in Of(d, c) : \A f \in Of(d, c) : f.step <= e.step
Known(d) == {e.change : e \in has[d]}

\* got is the day an entry came to a device. The program does not look at it.
Old(e) == today - (IF CheckByTime THEN e.at ELSE e.got) > Keep
CanReverse(d, c) == LET e == Standing(d, c) IN e.values /\ ~Old(e)

New(d, c, step) == [change |-> c, step |-> step, by |-> IF step = 0 \/ CheckSameId THEN 0 ELSE d, at |-> today, got |-> today, values |-> TRUE]

Make(d) ==
    /\ changes < MaxChanges
    /\ changes' = changes + 1
    /\ has' = [has EXCEPT ![d] = @ \cup {New(d, changes', 0)}]
    /\ met' = FALSE
    /\ UNCHANGED today

\* Undo, or put back.
Reverse(d, c) ==
    /\ CanReverse(d, c)
    /\ Standing(d, c).step < MaxSteps
    /\ has' = [has EXCEPT ![d] = @ \cup {New(d, c, Standing(d, c).step + 1)}]
    /\ met' = FALSE
    /\ UNCHANGED <<today, changes>>

Trim(d) ==
    /\ has' = [has EXCEPT ![d] = {[e EXCEPT !.values = e.values /\ ~Old(e)] : e \in @}]
    /\ has' # has
    /\ UNCHANGED <<today, changes, met>>

\* The copies of device w win. An entry that is new to a device came today.
Sync(w) ==
    /\ ~met
    /\ LET lose == 3 - w
           fresh == {e \in has[lose] : ~\E f \in has[w] : Id(f) = Id(e)}
           all == has[w] \cup fresh
           Got(d, e) == IF \E f \in has[d] : Id(f) = Id(e) THEN (CHOOSE f \in has[d] : Id(f) = Id(e)).got ELSE today
       IN has' = [d \in Devices |-> {[e EXCEPT !.got = Got(d, e)] : e \in all}]
    /\ met' = TRUE
    /\ UNCHANGED <<today, changes>>

Tomorrow == today < MaxDay /\ today' = today + 1 /\ UNCHANGED <<has, changes, met>>

Next == Tomorrow \/ \E d \in Devices : Make(d) \/ Trim(d) \/ Sync(d) \/ \E c \in Known(d) : Reverse(d, c)

Spec == Init /\ [][Next]_vars

----
\* However many devices undo a change, or put it back, it happened once.
Once == \A d \in Devices : \A e, f \in has[d] : (e.change = f.change /\ e.step = f.step) => e = f

\* Devices that have heard everything of each other say the same: which changes stand, and which can
\* still be undone, whether or not one of them has cleared up yet.
SameEverywhere == met =>
    /\ Known(1) = Known(2)
    /\ \A c \in Known(1) : Standing(1, c).step = Standing(2, c).step /\ (CanReverse(1, c) <=> CanReverse(2, c))

\* A change can be undone for as long as was promised. Clearing up never cuts that short.
KeptAsPromised == \A d \in Devices : \A e \in has[d] : today - e.at <= Keep => e.values

\* Not true: HistoryDevices.can-meet.broken.cfg shows that both do undo the same change on their own.
NeverBoth == ~\E e \in has[1], f \in has[2] : e.step = 1 /\ f.step = 1 /\ e.change = f.change /\ ~met /\ e.at # f.at
====
