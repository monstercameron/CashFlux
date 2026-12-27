------------------------------ MODULE SyncTwins ------------------------------
(* What Combine both makes of the same command on both devices when it is     *)
(* undone, put back and done anew on each of them (internal/syncengine:       *)
(* droppedElsewhere, filterIdenticalCommands, adjustListsForLosingCommands,   *)
(* reapplyWinningStaleLists).                                                  *)
(*                                                                             *)
(* There is one bill. A run is a payment of it with all its undos: it begins   *)
(* with "do", "undo" takes the payment away and "back" is the undo of that.    *)
(* A run is live when its payment is there. The first steps of the phone can   *)
(* be some that it had sent and that the choice of another device dropped      *)
(* ("old"). The others wait. The laptop's steps are on the server. The phone   *)
(* combines, and its side is preferred, as in the app.                         *)
(*                                                                             *)
(* SyncReturn.tla has other commands and accounts, and no command that both    *)
(* devices did. TestSyncTwinsFollowsTheSpecification plays the same histories  *)
(* through the real merge and holds the result against these rules.            *)
(*                                                                             *)
(* Each guard has a *.broken.cfg that names the rule which breaks without it:  *)
(*   UndoBringsItsCommand   droppedElsewhere: an undo that waits needs the     *)
(*                          command that it undid, also when the server has    *)
(*                          the same command undone                            *)
(*   LiveTwinStandsForIt    droppedElsewhere: a payment that was put back is   *)
(*                          there already when the server has the same one      *)
(*   LostPairsStayOut       withoutUndonePairs in adjustListsForLosingCommands *)
(*   ReturnedPairsStayOut   withoutUndonePairs in reapplyWinningStaleLists     *)
EXTENDS Naturals, Integers, Sequences, FiniteSets

CONSTANTS UndoBringsItsCommand, LiveTwinStandsForIt, LostPairsStayOut, ReturnedPairsStayOut,
          MaxPhone, MaxLaptop

VARIABLES phone, old, laptop, stage, pairs, stale, kept
vars == <<phone, old, laptop, stage, pairs, stale, kept>>

-----------------------------------------------------------------------------
Last(s) == s[Len(s)]
IsThere(s) == s /= <<>> /\ Last(s) /= "undo"
NextSteps(s) == IF s = <<>> THEN {"do"} ELSE IF Last(s) = "undo" THEN {"do", "back"} ELSE {"undo"}

\* A run is known by the number of its first step.
Runs(s) == {i \in DOMAIN s : s[i] = "do"}
StepsOfRun(s, r) == {i \in DOMAIN s : i >= r /\ \A q \in Runs(s) : q > r => i < q}
LiveRun(s, r) == LET all == StepsOfRun(s, r) IN s[CHOOSE i \in all : \A j \in all : j <= i] /= "undo"

Init ==
    /\ phone = <<>> /\ laptop = <<>> /\ old = 0
    /\ stage = "working" /\ pairs = {} /\ stale = {} /\ kept = {}

PhoneWorks == /\ stage = "working" /\ Len(phone) < MaxPhone
    /\ \E e \in NextSteps(phone) : phone' = Append(phone, e)
    /\ UNCHANGED <<old, laptop, stage, pairs, stale, kept>>
\* Everything up to now was sent, and another choice dropped it.
Dropped == /\ stage = "working" /\ old = 0 /\ phone /= <<>> /\ laptop = <<>>
    /\ old' = Len(phone) /\ UNCHANGED <<phone, laptop, stage, pairs, stale, kept>>
LaptopWorks == /\ stage = "working" /\ Len(laptop) < MaxLaptop
    /\ \E e \in NextSteps(laptop) : laptop' = Append(laptop, e)
    /\ UNCHANGED <<phone, old, stage, pairs, stale, kept>>

-----------------------------------------------------------------------------
\* The same run on both devices, one with one. Only what waits as a whole is compared here.
WaitingRuns == {r \in Runs(phone) : r > old}
OldRuns == {r \in Runs(phone) : r <= old}
Pairings == {f \in SUBSET (WaitingRuns \X Runs(laptop)) :
    /\ \A x \in f : LiveRun(phone, x[1]) = LiveRun(laptop, x[2])
    /\ \A x, y \in f : (x[1] = y[1]) = (x[2] = y[2])}
Fullest == {f \in Pairings : \A g \in Pairings : Cardinality(g) <= Cardinality(f)}

Match == /\ stage = "working" /\ Len(phone) > old /\ laptop /= <<>>
    /\ stage' = "matched" /\ pairs' \in Fullest
    /\ UNCHANGED <<phone, old, laptop, stale, kept>>

\* A run whose command was dropped elsewhere. When the server has the same, that one stands for it.
SameThere(r) == \E l \in Runs(laptop) : LiveRun(laptop, l) = LiveRun(phone, r)
UndoWaits(r) == \E i \in StepsOfRun(phone, r) : i > old /\ phone[i] = "undo"
IsStale(r) ==
    \/ ~SameThere(r)
    \/ UndoWaits(r) /\ (IF LiveRun(phone, r) THEN ~LiveTwinStandsForIt ELSE UndoBringsItsCommand)

\* The twin on the server stands for the payment. That it was undone and put back is known only here.
OldSteps(r) == LET all == {i \in StepsOfRun(phone, r) : i <= old} IN
    IF IsStale(r) THEN all ELSE IF LiveRun(phone, r) THEN all \ {r} ELSE {}

Return == /\ stage = "matched" /\ stage' = "returned"
    /\ stale' = UNION {OldSteps(r) : r \in OldRuns}
    /\ UNCHANGED <<phone, old, laptop, pairs, kept>>

\* The phone's work stays, and of the laptop's what the phone has as well.
Standing == {l \in Runs(laptop) : \E r \in OldRuns : LiveRun(laptop, l) = LiveRun(phone, r)}
Finish == /\ stage = "returned" /\ stage' = "combined"
    /\ kept' = {<<"p", i>> : i \in {j \in DOMAIN phone : j > old \/ j \in stale}}
          \cup {<<"l", i>> : i \in UNION {StepsOfRun(laptop, l) : l \in {q \in Standing : \A x \in pairs : x[2] /= q}}}
    /\ UNCHANGED <<phone, old, laptop, pairs, stale>>

Next == PhoneWorks \/ Dropped \/ LaptopWorks \/ Match \/ Return \/ Finish
Spec == Init /\ [][Next]_vars

-----------------------------------------------------------------------------
\* The paid mark. It is part of a list that both devices write.
StepAt(x) == IF x[1] = "p" THEN phone[x[2]] ELSE laptop[x[2]]
Marked(e) == e /= "undo"

\* The steps of a set that did something. An undo leaves together with what it took back.
Effective(s, set) ==
    LET from[i \in 0..Len(s)] ==
        IF i = 0 THEN <<>>
        ELSE IF i \notin set THEN from[i - 1]
        ELSE IF s[i] /= "do" /\ from[i - 1] /= <<>> /\ Last(from[i - 1]) = i - 1
             THEN SubSeq(from[i - 1], 1, Len(from[i - 1]) - 1)
        ELSE Append(from[i - 1], i)
    IN from[Len(s)]
Listed(s, set) ==
    LET from[i \in 0..Len(s)] == IF i = 0 THEN <<>> ELSE IF i \in set THEN Append(from[i - 1], i) ELSE from[i - 1]
    IN from[Len(s)]

\* Takes steps out of the mark, the latest first, or does them again, the first one first.
TakeOut(mark, s, order) == IF order = <<>> THEN mark ELSE ~Marked(s[order[1]])
DoAgain(mark, s, order) == IF order = <<>> THEN mark ELSE Marked(s[Last(order)])

LostSteps == {i \in DOMAIN laptop : <<"l", i>> \notin kept /\ \A x \in pairs : i \notin StepsOfRun(laptop, x[2])}
ReturnedSteps == {i \in DOMAIN phone : i <= old /\ <<"p", i>> \in kept}
Lost == IF LostPairsStayOut THEN Effective(laptop, LostSteps) ELSE Listed(laptop, LostSteps)
Returned == IF ReturnedPairsStayOut THEN Effective(phone, ReturnedSteps) ELSE Listed(phone, ReturnedSteps)

Mine == IsThere(phone)
Before == IsThere(SubSeq(phone, 1, old))
Changed == Mine /= IsThere(SubSeq(phone, 1, old))
Theirs ==
    LET left == DoAgain(TakeOut(IsThere(laptop), laptop, Lost), phone, Returned)
        takenOff == ~Mine /\ \E x \in kept : x[1] = "p" /\ x[2] > old /\ StepAt(x) = "undo"
    IN left /\ ~takenOff
ResultMark == IF ~Changed THEN Theirs ELSE IF Before THEN Mine /\ Theirs ELSE Mine \/ Theirs

-----------------------------------------------------------------------------
TypeOK == /\ stage \in {"working", "matched", "returned", "combined"} /\ old \in 0..Len(phone)
          /\ stale \subseteq 1..old /\ pairs \subseteq (WaitingRuns \X Runs(laptop))
Combined == stage = "combined"

RECURSIVE Sum(_)
Sum(steps) == IF steps = {} THEN 0 ELSE
    LET x == CHOOSE y \in steps : TRUE IN (IF StepAt(x) = "undo" THEN -1 ELSE 1) + Sum(steps \ {x})

\* The payment is there exactly as often as the commands in Activity make it.
ActivityExplainsPayments == Combined => Sum(kept) = IF Mine THEN 1 ELSE 0

\* The bill is marked as paid exactly when its payment is there.
MarkMatchesPayment == Combined => ResultMark = Mine

\* An undo that counts has its command in Activity.
UndoHasItsCommand == Combined =>
    \A r \in Runs(phone) : ~LiveRun(phone, r) /\ (\E i \in StepsOfRun(phone, r) : <<"p", i>> \in kept) => <<"p", r>> \in kept
=============================================================================
