---- MODULE Drawer ----
(***************************************************************************)
(* The drawer with a form, and the answers that come after it was closed   *)
(* (internal/webui/design/editor.go, conflict.go and drawer.go).           *)
(*                                                                         *)
(* One drawer shows one record at a time. Each time it opens is an opening *)
(* of its own, also for the same record. A save holds the drawer for a     *)
(* while. When it takes long, the person can close the drawer and open     *)
(* another record; the write goes on, and its answer comes when it comes.  *)
(* The person can also leave at any moment, by another address.            *)
(*                                                                         *)
(* CheckHold keeps the drawer open over a save that is not slow yet.       *)
(* CheckOwn lets an answer close only the opening it belongs to.           *)
(* CheckKeep lets the write go on when the drawer closes. CheckBusy        *)
(* ignores Save while one is written. CheckTold says a failure in a        *)
(* message when the form is gone. CheckAsk asks which version to keep only *)
(* where the form still is, and ends the question with the form.           *)
(*                                                                         *)
(* The store answers every write in the end. One that never does is not    *)
(* covered. TestLateAnswersFollowTheSpecification,                         *)
(* TestASlowSaveIsWrittenOnce and TestTheQuestionEndsWithItsForm play this *)
(* on the real drawer.                                                     *)
(***************************************************************************)
EXTENDS Integers

CONSTANTS
    Openings,  \* how often the drawer opens
    Presses,   \* how often Save is pressed in one opening
    CheckHold, CheckOwn, CheckKeep, CheckBusy, CheckTold, CheckAsk

VARIABLES
    shown,     \* the opening that the drawer shows, or Nobody
    last,      \* the latest opening
    save,      \* what became of the save of each opening
    writes,    \* the writes of each opening that the store has not answered
    presses,   \* how often Save was pressed
    stored,    \* how often the store took the record of each opening
    told,      \* the person was told how the save of each opening ended
    wrong,     \* ghost: an answer closed the drawer of another opening
    early      \* ghost: closing worked while a save was not slow yet

vars == <<shown, last, save, writes, presses, stored, told, wrong, early>>

Nobody == 0
All == 1..Openings
States == {"none", "writing", "slow", "asking", "saved", "failed", "aborted"}
Writing == {"writing", "slow"}

TypeOK ==
    /\ shown \in 0..Openings
    /\ last \in 0..Openings
    /\ save \in [All -> States]
    /\ writes \in [All -> 0..Presses]
    /\ presses \in [All -> 0..Presses]
    /\ stored \in [All -> 0..Presses]
    /\ told \in [All -> BOOLEAN]

Init ==
    /\ shown = Nobody
    /\ last = 0
    /\ save = [o \in All |-> "none"]
    /\ writes = [o \in All |-> 0]
    /\ presses = [o \in All |-> 0]
    /\ stored = [o \in All |-> 0]
    /\ told = [o \in All |-> FALSE]
    /\ wrong = FALSE
    /\ early = FALSE

Open ==
    /\ shown = Nobody
    /\ last < Openings
    /\ last' = last + 1
    /\ shown' = last + 1
    /\ UNCHANGED <<save, writes, presses, stored, told, wrong, early>>

\* Pressing Save writes the record. A form that was refused can be saved again.
Press(o) ==
    /\ shown = o
    /\ presses[o] < Presses
    /\ save[o] \in {"none", "failed"} \/ (~CheckBusy /\ save[o] \in Writing)
    /\ save' = [save EXCEPT ![o] = "writing"]
    /\ writes' = [writes EXCEPT ![o] = @ + 1]
    /\ presses' = [presses EXCEPT ![o] = @ + 1]
    /\ told' = [told EXCEPT ![o] = FALSE]
    /\ UNCHANGED <<shown, last, stored, wrong, early>>

Slow(o) ==
    /\ save[o] = "writing"
    /\ save' = [save EXCEPT ![o] = "slow"]
    /\ UNCHANGED <<shown, last, writes, presses, stored, told, wrong, early>>

\* What a save becomes when its form goes away.
Left(o) ==
    IF save[o] \in Writing /\ ~CheckKeep THEN "aborted"
    ELSE IF save[o] = "asking" /\ CheckAsk THEN "failed"
    ELSE save[o]

Away(o) ==
    /\ shown' = Nobody
    /\ save' = [save EXCEPT ![o] = Left(o)]
    /\ writes' = [writes EXCEPT ![o] = IF Left(o) = "aborted" THEN 0 ELSE @]
    /\ told' = [told EXCEPT ![o] = IF save[o] = "asking" /\ CheckAsk THEN CheckTold ELSE @]
    /\ UNCHANGED <<last, presses, stored, wrong>>

\* Cancel, Escape, the cross and a click beside the drawer. The question lies over all of them.
Close(o) ==
    /\ shown = o
    /\ save[o] # "asking"
    /\ CheckHold => save[o] # "writing"
    /\ early' = (early \/ save[o] = "writing")
    /\ Away(o)

\* Another address, such as Back.
Leave(o) ==
    /\ shown = o
    /\ UNCHANGED early
    /\ Away(o)

Taken(o) ==
    /\ writes[o] > 0
    /\ writes' = [writes EXCEPT ![o] = @ - 1]
    /\ stored' = [stored EXCEPT ![o] = @ + 1]
    /\ save' = [save EXCEPT ![o] = "saved"]
    /\ told' = [told EXCEPT ![o] = TRUE] \* the message with Undo does not need the form
    /\ shown' = IF CheckOwn /\ shown # o THEN shown ELSE Nobody
    /\ wrong' = (wrong \/ (shown \notin {o, Nobody} /\ shown' = Nobody))
    /\ UNCHANGED <<last, presses, early>>

Refused(o) ==
    /\ writes[o] > 0
    /\ writes' = [writes EXCEPT ![o] = @ - 1]
    /\ save' = [save EXCEPT ![o] = "failed"]
    /\ told' = [told EXCEPT ![o] = shown = o \/ CheckTold]
    /\ UNCHANGED <<shown, last, presses, stored, wrong, early>>

\* Somebody else changed the record meanwhile.
Changed(o) ==
    /\ writes[o] > 0
    /\ writes' = [writes EXCEPT ![o] = @ - 1]
    /\ LET asks == shown = o \/ ~CheckAsk
       IN /\ save' = [save EXCEPT ![o] = IF asks THEN "asking" ELSE "failed"]
          /\ told' = [told EXCEPT ![o] = ~asks /\ CheckTold]
    /\ UNCHANGED <<shown, last, presses, stored, wrong, early>>

\* "Use mine" writes on top of the newer version. "Use theirs" leaves nothing to save. Closing the
\* question goes back to the form, which says that nothing was saved.
UseMine(o) ==
    /\ shown = o
    /\ save[o] = "asking"
    /\ presses[o] < Presses \* each round is another change by somebody else, so it counts as a press
    /\ save' = [save EXCEPT ![o] = "writing"]
    /\ writes' = [writes EXCEPT ![o] = @ + 1]
    /\ presses' = [presses EXCEPT ![o] = @ + 1]
    /\ UNCHANGED <<shown, last, stored, told, wrong, early>>

UseTheirs(o) ==
    /\ shown = o
    /\ save[o] = "asking"
    /\ save' = [save EXCEPT ![o] = "none"]
    /\ shown' = Nobody
    /\ UNCHANGED <<last, writes, presses, stored, told, wrong, early>>

Undecided(o) ==
    /\ shown = o
    /\ save[o] = "asking"
    /\ save' = [save EXCEPT ![o] = "failed"]
    /\ told' = [told EXCEPT ![o] = TRUE]
    /\ UNCHANGED <<shown, last, writes, presses, stored, wrong, early>>

Answer(o) == Taken(o) \/ Refused(o) \/ Changed(o)

Next ==
    \/ Open
    \/ \E o \in All :
        \/ Press(o) \/ Slow(o) \/ Close(o) \/ Leave(o)
        \/ Answer(o) \/ UseMine(o) \/ UseTheirs(o) \/ Undecided(o)

Spec == Init /\ [][Next]_vars /\ \A o \in All : WF_vars(Answer(o))

-----------------------------------------------------------------------------

\* A late answer never closes the drawer of another record.
OthersStay == ~wrong

\* No save is done twice: what one opening saves, the store takes once.
Once == \A o \in All : stored[o] <= 1

\* No save is lost: closing does not stop a write, and "saved" means that the store has it.
NotLost == \A o \in All : save[o] # "aborted" /\ (save[o] = "saved" => stored[o] > 0)

\* However a save ends, the person hears it, also after closing.
Told == \A o \in All : save[o] \in {"saved", "failed"} => told[o]

\* Nobody closes the drawer by accident while an ordinary save is under way.
Held == ~early

\* A question is open only where its form is.
AskedWhereSeen == \A o \in All : save[o] = "asking" => shown = o

\* Every write ends with an outcome or with a question.
Ends == \A o \in All : save[o] \in Writing ~> save[o] \notin Writing
====
