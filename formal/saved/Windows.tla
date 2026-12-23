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
(***************************************************************************)
EXTENDS Integers

CONSTANTS Windows, Changes, Compare, CountCaptured, Recheck, OneTransaction, StayOff

ASSUME Compare \in {"inside", "before", "never"}

VARIABLES
    disk,      \* what is on the device: changes and version
    torn,      \* a write is on the device in part
    state,     \* window -> "closed", "open", "failed" when it could not open, or "stopped"
    memory,    \* window -> the changes it holds
    counted,   \* window -> the changes it takes for saved
    known,     \* window -> the version it read or wrote last
    writing,   \* window -> what its running save took along, or Nothing
    reading,   \* window -> what it read to follow the other window, or Nothing
    confirmed, \* ghost: the changes of which a window has said that they are saved
    unseen,    \* ghost: a window has written over a version that it did not know
    dropped    \* ghost: a window has let go of an unsaved change by itself

vars == <<disk, torn, state, memory, counted, known, writing, reading, confirmed, unseen, dropped>>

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
    /\ confirmed = {}
    /\ unseen = FALSE
    /\ dropped = FALSE

Unsaved(w) == memory[w] /= counted[w]
Works(w) == state[w] = "open" \/ (state[w] = "failed" /\ ~StayOff)

Open(w) ==
    /\ state[w] = "closed"
    /\ state' = [state EXCEPT ![w] = "open"]
    /\ memory' = [memory EXCEPT ![w] = disk.changes]
    /\ counted' = [counted EXCEPT ![w] = disk.changes]
    /\ known' = [known EXCEPT ![w] = disk.version]
    /\ UNCHANGED <<disk, torn, writing, reading, confirmed, unseen, dropped>>

\* The device does not give the household out, or not all of it. What the window shows is empty.
OpenFails(w) ==
    /\ state[w] = "closed"
    /\ state' = [state EXCEPT ![w] = "failed"]
    /\ memory' = [memory EXCEPT ![w] = {}]
    /\ counted' = [counted EXCEPT ![w] = {}]
    /\ known' = [known EXCEPT ![w] = disk.version]
    /\ UNCHANGED <<disk, torn, writing, reading, confirmed, unseen, dropped>>

\* A window goes on working while it saves, reads, or has stopped saving.
Change(w, c) ==
    /\ Works(w) \/ state[w] = "stopped"
    /\ \A v \in Windows : c \notin memory[v]
    /\ c \notin disk.changes
    /\ memory' = [memory EXCEPT ![w] = @ \cup {c}]
    /\ UNCHANGED <<disk, torn, state, counted, known, writing, reading, confirmed, unseen, dropped>>

StartSave(w) ==
    /\ Works(w)
    /\ Unsaved(w)
    /\ writing[w] = Nothing
    /\ Compare = "before" => known[w] = disk.version
    /\ writing' = [writing EXCEPT ![w] = [changes |-> memory[w], version |-> known[w] + 1]]
    /\ UNCHANGED <<disk, torn, state, memory, counted, known, reading, confirmed, unseen, dropped>>

Saved(w) ==
    LET now == IF CountCaptured THEN writing[w].changes ELSE memory[w] IN
    /\ counted' = [counted EXCEPT ![w] = now]
    /\ confirmed' = confirmed \cup now
    /\ known' = [known EXCEPT ![w] = disk'.version]
    /\ writing' = [writing EXCEPT ![w] = Nothing]
    /\ UNCHANGED <<state, memory, reading, dropped>>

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
    /\ UNCHANGED <<state, memory, counted, known, writing, reading, confirmed, unseen, dropped>>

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
    /\ UNCHANGED <<disk, torn, state, memory, counted, known, reading, confirmed, unseen, dropped>>

\* The other window has written. This one has something unsaved, so it stops.
Stop(w) ==
    /\ state[w] = "open"
    /\ Unsaved(w)
    /\ Compare /= "never"
    /\ known[w] /= disk.version
    /\ state' = [state EXCEPT ![w] = "stopped"]
    /\ writing' = [writing EXCEPT ![w] = Nothing]
    /\ reading' = [reading EXCEPT ![w] = Nothing]
    /\ UNCHANGED <<disk, torn, memory, counted, known, confirmed, unseen, dropped>>

Read(w) ==
    /\ state[w] = "open"
    /\ ~Unsaved(w)
    /\ reading[w] = Nothing
    /\ known[w] /= disk.version
    /\ reading' = [reading EXCEPT ![w] = disk]
    /\ UNCHANGED <<disk, torn, state, memory, counted, known, writing, confirmed, unseen, dropped>>

\* Takes over what it read.
Take(w, what) ==
    /\ memory' = [memory EXCEPT ![w] = what.changes]
    /\ counted' = [counted EXCEPT ![w] = what.changes]
    /\ known' = [known EXCEPT ![w] = what.version]
    /\ reading' = [reading EXCEPT ![w] = Nothing]
    /\ UNCHANGED <<disk, torn, writing, confirmed, unseen>>

Follow(w) ==
    /\ state[w] = "open"
    /\ reading[w] /= Nothing
    /\ writing[w] = Nothing
    /\ Recheck => ~Unsaved(w)
    /\ dropped' = (dropped \/ Unsaved(w))
    /\ UNCHANGED state
    /\ Take(w, reading[w])

ForgetReading(w) ==
    /\ reading[w] /= Nothing
    /\ Unsaved(w)
    /\ reading' = [reading EXCEPT ![w] = Nothing]
    /\ UNCHANGED <<disk, torn, state, memory, counted, known, writing, confirmed, unseen, dropped>>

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
    /\ UNCHANGED <<disk, torn, known, confirmed, unseen, dropped>>

Next == \E w \in Windows :
    \/ Open(w) \/ OpenFails(w) \/ Close(w)
    \/ \E c \in Changes : Change(w, c)
    \/ StartSave(w) \/ Write(w) \/ WriteHalf(w) \/ WriteRest(w) \/ WriteFails(w)
    \/ Stop(w) \/ Read(w) \/ Follow(w) \/ ForgetReading(w) \/ Decide(w)

\* The app goes on by itself: it saves, stops and follows. A device that takes nothing for ever is no
\* fault of the app, so writing is only asked to succeed sometimes.
Fair == \A w \in Windows :
    /\ WF_vars(StartSave(w)) /\ SF_vars(Write(w)) /\ WF_vars(Stop(w))
    /\ WF_vars(Read(w)) /\ WF_vars(Follow(w)) /\ WF_vars(ForgetReading(w))

Spec == Init /\ [][Next]_vars /\ Fair

----
\* What a window has called saved is on the device, whatever happens.
ConfirmedStays == confirmed \subseteq disk.changes

NothingUnseen == ~unseen

\* A window that opens finds one state, never half of the next one.
AlwaysWhole == ~torn

NothingDropped == ~dropped

\* A window that shows nothing has nothing to say: all it holds is on the device.
QuietIsSaved == \A w \in Windows : state[w] = "open" /\ ~Unsaved(w) => memory[w] \subseteq confirmed

\* Every change is saved, or its window has said that it is not, or it was closed.
NothingWaits == \A w \in Windows : state[w] = "open" /\ Unsaved(w) ~> ~Unsaved(w) \/ state[w] /= "open"

\* A window that stays open does not show an old household for ever.
Follows == \A w \in Windows : state[w] = "open" /\ known[w] /= disk.version ~> known[w] = disk.version \/ state[w] /= "open"
====
