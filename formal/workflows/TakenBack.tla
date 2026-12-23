------------------------------ MODULE TakenBack ------------------------------
(* A schedule whose work somebody takes back: internal/kernel/workflows,      *)
(* RunDue and what it remembers in "workflow-handled:".                       *)
(*                                                                             *)
(* Opening the app carries out the turn that has come, and turns that were    *)
(* missed count as one. Undoing gives the schedule its day back, so the day    *)
(* alone would start the same work again at the next opening. The mark stays. *)
(*                                                                             *)
(* The work and its mark are saved in one step. With two, the app can stop      *)
(* between them, and work that somebody takes back then comes once more.       *)
EXTENDS Naturals, Sequences

CONSTANTS
    LastDay,
    Remembers,  \* a turn that was carried out leaves a mark that undoing does not remove
    GoesOn,     \* the schedule goes on after the marked turn, not after today
    CoversMissed, \* the mark covers the missed turns that counted as one with it
    Together    \* the mark is saved in one step with the work

VARIABLES
    today,
    next,     \* the day of the next turn
    mark,     \* the last turn: the day it was planned for and the day it was carried out
    started,  \* how often each turn was dealt with by itself
    history,  \* the days that undoing puts back, the latest last
    unsaved   \* a mark that is not saved yet, or <<0, 0>>

vars == <<today, next, mark, started, history, unsaved>>

Days == 1..LastDay

Init ==
    /\ today = 1
    /\ next = 1
    /\ mark = <<0, 0>>
    /\ started = [d \in Days |-> 0]
    /\ history = <<>>
    /\ unsaved = <<0, 0>>

DayPasses ==
    /\ today < LastDay
    /\ today' = today + 1
    /\ UNCHANGED <<next, mark, started, history, unsaved>>

(* The turn to carry out, which is a later one when this one was taken back. *)
Turn ==
    IF ~Remembers \/ next > mark[1] THEN next
    ELSE IF ~GoesOn THEN today + 1
    ELSE IF CoversMissed THEN mark[2] + 1 ELSE mark[1] + 1

Open ==
    /\ next <= today
    /\ unsaved = <<0, 0>>
    /\ history' = Append(history, next)
    /\ IF Turn > today
       THEN next' = Turn /\ UNCHANGED <<mark, started, unsaved>>
       ELSE /\ next' = today + 1
            /\ IF Together THEN mark' = <<Turn, today>> /\ UNCHANGED unsaved
               ELSE unsaved' = <<Turn, today>> /\ UNCHANGED mark
            /\ started' = [d \in Days |-> IF d \in Turn..today /\ started[d] < 2 THEN started[d] + 1 ELSE started[d]]
    /\ UNCHANGED today

Note ==
    /\ unsaved /= <<0, 0>>
    /\ mark' = unsaved
    /\ unsaved' = <<0, 0>>
    /\ UNCHANGED <<today, next, started, history>>

(* The app stops before the mark is saved. *)
Stop ==
    /\ unsaved /= <<0, 0>>
    /\ unsaved' = <<0, 0>>
    /\ UNCHANGED <<today, next, mark, started, history>>

TakeBack ==
    /\ history /= <<>>
    /\ next' = history[Len(history)]
    /\ history' = SubSeq(history, 1, Len(history) - 1)
    /\ UNCHANGED <<today, mark, started, unsaved>>

Next == DayPasses \/ Open \/ Note \/ Stop \/ TakeBack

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
