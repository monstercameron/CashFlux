------------------------------ MODULE Schedule ------------------------------
(* A workflow that moves money on a schedule and leaves an errand behind:      *)
(* internal/kernel/workflows, RunDue, Run, Begin and Finish.                   *)
(*                                                                             *)
(* Two devices hold a copy of the household and bring them together now and    *)
(* then. On each, the schedule comes up when the app starts, a person runs the *)
(* workflow by hand, or deletes the transfer it booked. A schedule that missed *)
(* several days makes up for them once. One command is one step here, because *)
(* it is saved as a whole (formal/kernel/KernelCommit). A day stands for the   *)
(* period a transfer may happen once in.                                       *)
(*                                                                             *)
(* An errand is work another part of the app does once the run is saved, such  *)
(* as booking bills. The app can stop at any moment in between.                *)
EXTENDS Naturals, FiniteSets

CONSTANTS
    Devices,
    LastDay,
    SharedIds,   \* a transfer gets its id from its period, not from the device
    AsksRuns,    \* a transfer looks at earlier runs, not only at the ledger
    OwnPeriod,   \* a turn that comes late counts for the day it was planned for
    BeginsFirst, \* an errand is marked before it is done, not after
    Quietly      \* what an errand saves starts no workflow

VARIABLES
    today,
    next,      \* for each device, the day of the next turn
    ledger,    \* the booked transfers, as <<period, id>>
    gone,      \* the deleted ones
    runs,      \* the periods in which a run moved money
    taken,     \* the turns that were carried out
    times,     \* how often a device booked a transfer for a period
    errand,    \* for each device and turn: "none", "waiting", "begun" or "done"
    inHand,    \* the errands the running app has taken on
    done,      \* how often a device did the errand
    loops      \* runs that an errand started

vars == <<today, next, ledger, gone, runs, taken, times, errand, inHand, done, loops>>

Days == 1..LastDay
Rank == [none |-> 0, waiting |-> 1, begun |-> 2, done |-> 3]

Init ==
    /\ today = 1
    /\ next = [d \in Devices |-> 1]
    /\ ledger = [d \in Devices |-> {}]
    /\ gone = [d \in Devices |-> {}]
    /\ runs = [d \in Devices |-> {}]
    /\ taken = [d \in Devices |-> {}]
    /\ times = [d \in Devices |-> [p \in Days |-> 0]]
    /\ errand = [d \in Devices |-> [p \in Days |-> "none"]]
    /\ inHand = [d \in Devices |-> {}]
    /\ done = [d \in Devices |-> [p \in Days |-> 0]]
    /\ loops = 0

DayPasses ==
    /\ today < LastDay
    /\ today' = today + 1
    /\ UNCHANGED <<next, ledger, gone, runs, taken, times, errand, inHand, done, loops>>

Moved(d, p) ==
    \/ \E t \in ledger[d] \ gone[d] : t[1] = p
    \/ AsksRuns /\ p \in runs[d]

(* Moves the money of a period, unless that happened already. *)
Book(d, p) ==
    IF Moved(d, p) THEN UNCHANGED <<ledger, runs, times>>
    ELSE /\ ledger' = [ledger EXCEPT ![d] = @ \cup {<<p, IF SharedIds THEN "shared" ELSE d>>}]
         /\ runs' = [runs EXCEPT ![d] = @ \cup {p}]
         /\ times' = [times EXCEPT ![d][p] = @ + 1]

Turn(d) ==
    LET p == next[d] IN
    /\ p <= today
    /\ Book(d, IF OwnPeriod THEN p ELSE today)
    /\ next' = [next EXCEPT ![d] = today + 1]
    /\ taken' = [taken EXCEPT ![d] = @ \cup {p}]
    /\ errand' = [errand EXCEPT ![d][p] = IF @ = "none" THEN "waiting" ELSE @]
    /\ UNCHANGED <<today, gone, inHand, done, loops>>

ByHand(d) ==
    /\ Book(d, today)
    /\ UNCHANGED <<today, next, gone, taken, errand, inHand, done, loops>>

Delete(d) ==
    /\ \E t \in ledger[d] \ gone[d] : gone' = [gone EXCEPT ![d] = @ \cup {t}]
    /\ UNCHANGED <<today, next, ledger, runs, taken, times, errand, inHand, done, loops>>

Begin(d, p) ==
    /\ errand[d][p] = "waiting"
    /\ p \notin inHand[d]
    /\ inHand' = [inHand EXCEPT ![d] = @ \cup {p}]
    /\ errand' = IF BeginsFirst THEN [errand EXCEPT ![d][p] = "begun"] ELSE errand
    /\ UNCHANGED <<today, next, ledger, gone, runs, taken, times, done, loops>>

(* Doing it and reporting back are two steps, and the app can stop between them. *)
Do(d, p) ==
    /\ p \in inHand[d]
    /\ done[d][p] < 2
    /\ done' = [done EXCEPT ![d][p] = @ + 1]
    /\ inHand' = [inHand EXCEPT ![d] = @ \ {p}]
    /\ loops' = IF Quietly THEN loops ELSE 1
    /\ UNCHANGED <<today, next, ledger, gone, runs, taken, times, errand>>

Finish(d, p) ==
    /\ done[d][p] > 0
    /\ errand[d][p] \in {"waiting", "begun"}
    /\ errand' = [errand EXCEPT ![d][p] = "done"]
    /\ UNCHANGED <<today, next, ledger, gone, runs, taken, times, inHand, done, loops>>

Restart(d) ==
    /\ inHand[d] /= {}
    /\ inHand' = [inHand EXCEPT ![d] = {}]
    /\ UNCHANGED <<today, next, ledger, gone, runs, taken, times, errand, done, loops>>

(* The second device takes over what the first one has. *)
Share(from, to) ==
    /\ from /= to
    /\ next' = [next EXCEPT ![to] = IF next[from] > @ THEN next[from] ELSE @]
    /\ ledger' = [ledger EXCEPT ![to] = @ \cup ledger[from]]
    /\ gone' = [gone EXCEPT ![to] = @ \cup gone[from]]
    /\ runs' = [runs EXCEPT ![to] = @ \cup runs[from]]
    /\ taken' = [taken EXCEPT ![to] = @ \cup taken[from]]
    /\ errand' = [errand EXCEPT ![to] = [p \in Days |->
                    IF Rank[errand[from][p]] > Rank[@[p]] THEN errand[from][p] ELSE @[p]]]
    /\ UNCHANGED <<today, times, inHand, done, loops>>

Next ==
    \/ DayPasses
    \/ \E d \in Devices :
        \/ Turn(d) \/ ByHand(d) \/ Delete(d) \/ Restart(d)
        \/ \E p \in Days : Begin(d, p) \/ Do(d, p) \/ Finish(d, p)
        \/ \E other \in Devices : Share(d, other)

Spec == Init /\ [][Next]_vars

-----------------------------------------------------------------------------
TypeOK ==
    /\ today \in Days
    /\ next \in [Devices -> 1..(LastDay + 1)]
    /\ runs \in [Devices -> SUBSET Days]
    /\ errand \in [Devices -> [Days -> DOMAIN Rank]]

(* However the devices take turns, a ledger has one transfer for a period. *)
OneTransferAPeriod ==
    \A d \in Devices : \A s, t \in ledger[d] : s[1] = t[1] => s = t

(* Deleting a transfer does not make the workflow book it again. *)
BookedOnce == \A d \in Devices, p \in Days : times[d][p] <= 1

(* A turn that comes late does not use up the money of a later period. *)
EveryTurnMovesItsOwn == \A d \in Devices : taken[d] \subseteq runs[d]

ErrandDoneOnce == \A d \in Devices, p \in Days : done[d][p] <= 1

NothingGoesRound == loops = 0
=============================================================================
