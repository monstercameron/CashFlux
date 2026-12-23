------------------------------ MODULE TakenBack ------------------------------
(* A schedule whose work somebody takes back: internal/kernel/workflows,      *)
(* RunDue and what it remembers in "workflow-handled:".                       *)
(*                                                                             *)
(* Opening the app carries out the turn that has come, and turns that were    *)
(* missed count as one. Undoing gives the schedule its day back, so the day    *)
(* alone would start the same work again at the next opening. The mark stays. *)
(*                                                                             *)
(* The mark is saved by a command of its own right after the work. They are   *)
(* one step here, so this says nothing about an app that stops between them:  *)
(* the work is done then, and comes again if somebody takes it back.          *)
EXTENDS Naturals, Sequences

CONSTANTS
    LastDay,
    Remembers,  \* a turn that was carried out leaves a mark that undoing does not remove
    GoesOn,     \* the schedule goes on after the marked turn, not after today
    CoversMissed \* the mark covers the missed turns that counted as one with it

VARIABLES
    today,
    next,     \* the day of the next turn
    mark,     \* the last turn: the day it was planned for and the day it was carried out
    started,  \* how often each turn was dealt with by itself
    history   \* the days that undoing puts back, the latest last

vars == <<today, next, mark, started, history>>

Days == 1..LastDay

Init ==
    /\ today = 1
    /\ next = 1
    /\ mark = <<0, 0>>
    /\ started = [d \in Days |-> 0]
    /\ history = <<>>

DayPasses ==
    /\ today < LastDay
    /\ today' = today + 1
    /\ UNCHANGED <<next, mark, started, history>>

(* The turn to carry out, which is a later one when this one was taken back. *)
Turn ==
    IF ~Remembers \/ next > mark[1] THEN next
    ELSE IF ~GoesOn THEN today + 1
    ELSE IF CoversMissed THEN mark[2] + 1 ELSE mark[1] + 1

Open ==
    /\ next <= today
    /\ history' = Append(history, next)
    /\ IF Turn > today
       THEN next' = Turn /\ UNCHANGED <<mark, started>>
       ELSE /\ next' = today + 1
            /\ mark' = <<Turn, today>>
            /\ started' = [d \in Days |-> IF d \in Turn..today /\ started[d] < 2 THEN started[d] + 1 ELSE started[d]]
    /\ UNCHANGED today

TakeBack ==
    /\ history /= <<>>
    /\ next' = history[Len(history)]
    /\ history' = SubSeq(history, 1, Len(history) - 1)
    /\ UNCHANGED <<today, mark, started>>

Next == DayPasses \/ Open \/ TakeBack

Spec == Init /\ [][Next]_vars

-----------------------------------------------------------------------------
TypeOK ==
    /\ today \in Days
    /\ next \in 1..(LastDay + 1)
    /\ started \in [Days -> 0..2]

(* What somebody took back is not done again by itself. *)
OnceByItself == \A d \in Days : started[d] <= 1

(* No turn is left out because an earlier one was taken back. *)
NoneLeftOut == \A d \in Days : d < next => started[d] >= 1
=============================================================================
