---- MODULE Windows ----
(***************************************************************************)
(* Two windows save one household on one device (internal/keep, with the   *)
(* format of internal/saved).                                              *)
(*                                                                         *)
(* A window reads the household when it opens, works on it in memory and   *)
(* writes the whole of it back. The device keeps a version beside the      *)
(* household that every write changes. A window can close at any step, and *)
(* any write can fail. A window that has nothing unsaved follows what the  *)
(* other one writes. One that has something unsaved stops, and then only   *)
(* the person can let it go.                                               *)
(*                                                                         *)
(* Compare says when a window looks whether the version is still the one   *)
(* it knows: inside the transaction of the write, before it, or never.     *)
(* CountCaptured counts as saved what the write took along, instead of     *)
(* what is in memory when it ends. Recheck looks again whether something   *)
(* is unsaved when the household of the other window has been read.        *)
(* OneTransaction writes household and version together. StayOff keeps a   *)
(* window that could not open the household from saving.                   *)
(*                                                                         *)
(* Some changes are the app's own: it books what is due, in every window   *)
(* that is open. A window whose only unsaved changes are of that kind      *)
(* gives them up, follows and does them again if they are still to be      *)
(* done. OnlyOwn keeps it from giving up anything else. Again remembers    *)
(* what is to be done again.                                               *)
(*                                                                         *)
(* A read to follow another window can also fail transiently (ReadFails).  *)
(* QuietRead keeps a window with nothing unsaved quiet instead of raising  *)
(* a false "not saved" alarm. RetryRead schedules another follow read      *)
(* instead of giving up so the window still converges (Follows).           *)
(***************************************************************************)
EXTENDS Integers

CONSTANTS Windows, Changes, Compare, CountCaptured, Recheck, OneTransaction, StayOff, Own, OnlyOwn, Again, QuietRead, RetryRead

ASSUME Compare \in {"inside", "before", "never"} /\ Own \subseteq Changes

VARIABLES
    disk,      \* what is on the device: changes and version
    torn,      \* a write is on the device in part
    state,     \* window -> "closed", "open", "failed" when it could not open, or "stopped"
    memory,    \* window -> the changes it holds
    counted,   \* window -> the changes it takes for saved
    known,     \* window -> the version it read or wrote last
    writing,   \* window -> what its running save took along, or Nothing
    reading,   \* window -> what it read to follow the other window, or Nothing
    due,       \* window -> the app's own work that it has to look at again
    did,       \* ghost: window -> the app's own work that it has done
    confirmed, \* ghost: the changes of which a window has said that they are saved
    unseen,    \* ghost: a window has written over a version that it did not know
    dropped,   \* ghost: a window has let go of an unsaved change by itself
    falseAlarm,\* ghost: a window raised a "not saved" alarm with nothing unsaved
    stuckRead  \* window -> gave up looking after a failed read (only when ~RetryRead)

vars == <<disk, torn, state, memory, counted, known, writing, reading, due, did, confirmed, unseen, dropped, falseAlarm, stuckRead>>
readVars == <<falseAlarm, stuckRead>>

Nothing == [changes |-> {}, version |-> -1]

Init ==
    /\ disk = [changes |-> {}, version |-> 0]
    /\ torn = FALSE
    /\ state = [w \in Windows |-> "closed"]
    /\ memory = [w \in Windows |-> {}]
    /\ counted = [w \in Windows |-> {}]
    /\ known = [w \in Windows |-> 0]
    /\ writing = [w \in Windows |-> Nothing]
    /\ reading = [w \in Windows |-> Nothing]
    /\ due = [w \in Windows |-> {}]
    /\ did = [w \in Windows |-> {}]
    /\ confirmed = {}
    /\ unseen = FALSE
    /\ dropped = FALSE
    /\ falseAlarm = FALSE
    /\ stuckRead = [w \in Windows |-> FALSE]

Unsaved(w) == memory[w] /= counted[w]
\* Something is unsaved that only a person can give up.
Theirs(w) == IF OnlyOwn THEN ~(memory[w] \ counted[w] \subseteq Own) ELSE FALSE
Works(w) == state[w] = "open" \/ (state[w] = "failed" /\ ~StayOff)

Open(w) ==
    /\ state[w] = "closed"
    /\ state' = [state EXCEPT ![w] = "open"]
    /\ memory' = [memory EXCEPT ![w] = disk.changes]
    /\ counted' = [counted EXCEPT ![w] = disk.changes]
    /\ known' = [known EXCEPT ![w] = disk.version]
    /\ UNCHANGED <<due, did, disk, torn, writing, reading, confirmed, unseen, dropped, readVars>>

\* The device does not give the household out, or not all of it. What the window shows is empty.
OpenFails(w) ==
    /\ state[w] = "closed"
    /\ state' = [state EXCEPT ![w] = "failed"]
    /\ memory' = [memory EXCEPT ![w] = {}]
    /\ counted' = [counted EXCEPT ![w] = {}]
    /\ known' = [known EXCEPT ![w] = disk.version]
    /\ UNCHANGED <<due, did, disk, torn, writing, reading, confirmed, unseen, dropped, readVars>>

\* A window goes on working while it saves, reads, or has stopped saving.
Change(w, c) ==
    /\ c \notin Own
    /\ Works(w) \/ state[w] = "stopped"
    /\ \A v \in Windows : c \notin memory[v]
    /\ c \notin disk.changes
    /\ memory' = [memory EXCEPT ![w] = @ \cup {c}]
    /\ UNCHANGED <<due, did, disk, torn, state, counted, known, writing, reading, confirmed, unseen, dropped, readVars>>

\* The app does its own work once in each window, unless it finds it done.
Work(w, c) ==
    /\ c \in Own
    /\ state[w] = "open"
    /\ c \notin memory[w]
    /\ c \notin did[w] \/ c \in due[w]
    /\ memory' = [memory EXCEPT ![w] = @ \cup {c}]
    /\ due' = [due EXCEPT ![w] = @ \ {c}]
    /\ did' = [did EXCEPT ![w] = @ \cup {c}]
    /\ UNCHANGED <<disk, torn, state, counted, known, writing, reading, confirmed, unseen, dropped, readVars>>

StartSave(w) ==
    /\ Works(w)
    /\ Unsaved(w)
    /\ writing[w] = Nothing
    /\ Compare = "before" => known[w] = disk.version
    /\ writing' = [writing EXCEPT ![w] = [changes |-> memory[w], version |-> known[w] + 1]]
    /\ UNCHANGED <<due, did, disk, torn, state, memory, counted, known, reading, confirmed, unseen, dropped, readVars>>

Saved(w) ==
    LET now == IF CountCaptured THEN writing[w].changes ELSE memory[w] IN
    /\ counted' = [counted EXCEPT ![w] = now]
    /\ confirmed' = confirmed \cup now
    /\ known' = [known EXCEPT ![w] = disk'.version]
    /\ writing' = [writing EXCEPT ![w] = Nothing]
    /\ UNCHANGED <<due, did, state, memory, reading, dropped, readVars>>

Write(w) ==
    /\ OneTransaction
    /\ writing[w] /= Nothing
    /\ Compare = "inside" => known[w] = disk.version
    /\ unseen' = (unseen \/ known[w] /= disk.version)
    /\ disk' = [changes |-> writing[w].changes, version |-> disk.version + 1]
    /\ UNCHANGED torn
    /\ Saved(w)

\* Without OneTransaction the household comes first and its version with the next step.
WriteHalf(w) ==
    /\ ~OneTransaction
    /\ writing[w] /= Nothing
    /\ ~torn
    /\ known[w] = disk.version
    /\ torn' = TRUE
    /\ disk' = [disk EXCEPT !.changes = writing[w].changes]
    /\ UNCHANGED <<due, did, state, memory, counted, known, writing, reading, confirmed, unseen, dropped, readVars>>

WriteRest(w) ==
    /\ torn
    /\ writing[w] /= Nothing
    /\ torn' = FALSE
    /\ disk' = [disk EXCEPT !.version = @ + 1]
    /\ UNCHANGED unseen
    /\ Saved(w)

\* No room, or the device refuses. The next save tries again.
WriteFails(w) ==
    /\ writing[w] /= Nothing
    /\ writing' = [writing EXCEPT ![w] = Nothing]
    /\ UNCHANGED <<due, did, disk, torn, state, memory, counted, known, reading, confirmed, unseen, dropped, readVars>>

\* The device compares, and refuses what would be written over another window's household.
WriteRefused(w) ==
    /\ writing[w] /= Nothing
    /\ Compare = "inside"
    /\ known[w] /= disk.version
    /\ writing' = [writing EXCEPT ![w] = Nothing]
    /\ UNCHANGED <<due, did, disk, torn, state, memory, counted, known, reading, confirmed, unseen, dropped, readVars>>

\* The other window has written. This one has something unsaved of the person, so it stops.
Stop(w) ==
    /\ state[w] = "open"
    /\ Theirs(w)
    /\ Compare /= "never"
    /\ known[w] /= disk.version
    /\ state' = [state EXCEPT ![w] = "stopped"]
    /\ writing' = [writing EXCEPT ![w] = Nothing]
    /\ reading' = [reading EXCEPT ![w] = Nothing]
    /\ UNCHANGED <<due, did, disk, torn, memory, counted, known, confirmed, unseen, dropped, readVars>>

Read(w) ==
    /\ state[w] = "open"
    /\ ~Theirs(w)
    /\ ~stuckRead[w]
    /\ reading[w] = Nothing
    /\ known[w] /= disk.version
    /\ reading' = [reading EXCEPT ![w] = disk]
    /\ UNCHANGED <<due, did, disk, torn, state, memory, counted, known, writing, confirmed, unseen, dropped, readVars>>

\* A transient read failure while looking for another window's save (internal/keep/keeper.go: follow).
\* With QuietRead and RetryRead, a window with nothing unsaved stays quiet and retries later.
ReadFails(w) ==
    /\ state[w] = "open"
    /\ ~Theirs(w)
    /\ ~stuckRead[w]
    /\ reading[w] = Nothing
    /\ known[w] /= disk.version
    /\ falseAlarm' = (falseAlarm \/ (~QuietRead /\ ~Unsaved(w)))
    /\ stuckRead' = IF ~RetryRead /\ ~Unsaved(w) THEN [stuckRead EXCEPT ![w] = TRUE] ELSE stuckRead
    /\ UNCHANGED <<due, did, disk, torn, state, memory, counted, known, writing, reading, confirmed, unseen, dropped>>

\* Takes over what it read.
Take(w, what) ==
    /\ memory' = [memory EXCEPT ![w] = what.changes]
    /\ counted' = [counted EXCEPT ![w] = what.changes]
    /\ known' = [known EXCEPT ![w] = what.version]
    /\ reading' = [reading EXCEPT ![w] = Nothing]
    /\ due' = [due EXCEPT ![w] = IF Again THEN did[w] \ what.changes ELSE {}]
    /\ UNCHANGED <<did, disk, torn, writing, confirmed, unseen, readVars>>

Follow(w) ==
    /\ state[w] = "open"
    /\ reading[w] /= Nothing
    /\ writing[w] = Nothing
    /\ Recheck => ~Theirs(w)
    /\ dropped' = (dropped \/ ~(memory[w] \ counted[w] \subseteq Own))
    /\ UNCHANGED state
    /\ Take(w, reading[w])

ForgetReading(w) ==
    /\ reading[w] /= Nothing
    /\ Theirs(w)
    /\ reading' = [reading EXCEPT ![w] = Nothing]
    /\ UNCHANGED <<due, did, disk, torn, state, memory, counted, known, writing, confirmed, unseen, dropped, readVars>>

\* The person opens what is saved, after a copy of this window or although it was asked again.
Decide(w) ==
    /\ state[w] = "stopped"
    /\ state' = [state EXCEPT ![w] = "open"]
    /\ UNCHANGED dropped
    /\ Take(w, disk)

Close(w) ==
    /\ state[w] /= "closed"
    /\ state' = [state EXCEPT ![w] = "closed"]
    /\ memory' = [memory EXCEPT ![w] = {}]
    /\ counted' = [counted EXCEPT ![w] = {}]
    /\ writing' = [writing EXCEPT ![w] = Nothing]
    /\ reading' = [reading EXCEPT ![w] = Nothing]
    /\ due' = [due EXCEPT ![w] = {}]
    /\ did' = [did EXCEPT ![w] = {}]
    /\ stuckRead' = [stuckRead EXCEPT ![w] = FALSE]
    /\ UNCHANGED <<disk, torn, known, confirmed, unseen, dropped, falseAlarm>>

Next == \E w \in Windows :
    \/ Open(w) \/ OpenFails(w) \/ Close(w)
    \/ \E c \in Changes : Change(w, c) \/ Work(w, c)
    \/ StartSave(w) \/ Write(w) \/ WriteHalf(w) \/ WriteRest(w) \/ WriteFails(w) \/ WriteRefused(w)
    \/ Stop(w) \/ Read(w) \/ ReadFails(w) \/ Follow(w) \/ ForgetReading(w) \/ Decide(w)

\* The app goes on by itself: it saves, stops and follows. A device that takes nothing for ever is no
\* fault of the app, so writing and reading are only asked to succeed sometimes.
Fair == \A w \in Windows :
    /\ WF_vars(StartSave(w)) /\ SF_vars(Write(w)) /\ WF_vars(Stop(w))
    /\ SF_vars(Read(w)) /\ SF_vars(Follow(w)) /\ WF_vars(ForgetReading(w)) /\ WF_vars(WriteRefused(w))

Spec == Init /\ [][Next]_vars /\ Fair

----
\* What a window has called saved is on the device, whatever happens.
ConfirmedStays == confirmed \subseteq disk.changes

NothingUnseen == ~unseen

\* A window that opens finds one state, never half of the next one.
AlwaysWhole == ~torn

NothingDropped == ~dropped

\* A failed follow read with nothing unsaved never raises the "not saved" alarm.
NoFalseAlarm == ~falseAlarm

\* The app's own work that a window gave up is done, or that window looks at it again.
NothingForgotten == \A w \in Windows : state[w] = "open" => did[w] \subseteq memory[w] \cup due[w]

\* A window that shows nothing has nothing to say: all it holds is on the device.
QuietIsSaved == \A w \in Windows : state[w] = "open" /\ ~Unsaved(w) => memory[w] \subseteq confirmed

\* Every change is saved, or its window has said that it is not, or it was closed.
NothingWaits == \A w \in Windows : state[w] = "open" /\ Unsaved(w) ~> ~Unsaved(w) \/ state[w] /= "open"

\* A window that stays open does not show an old household for ever.
Follows == \A w \in Windows : state[w] = "open" /\ known[w] /= disk.version ~> known[w] = disk.version \/ state[w] /= "open"
====
