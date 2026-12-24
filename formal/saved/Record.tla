---- MODULE Record ----
(***************************************************************************)
(* One record from the edit to the disk and back: a person edits it, the   *)
(* app saves, crashes and starts again, the person takes a change back,    *)
(* and sync brings a change to the same record from another device.        *)
(*                                                                         *)
(* Every value of the record has a number of its own, and knows on which   *)
(* values it was made. So "lost" has a meaning: a value is lost when what  *)
(* is on the disk was made without knowing it.                             *)
(*                                                                         *)
(* It also knows whose content it shows: taking a change back shows an      *)
(* earlier value again, and then the change before it can be taken back    *)
(* as well, although the number is a new one.                              *)
(*                                                                         *)
(* The history lies beside the record and is saved in the same             *)
(* transaction, so that a change can still be taken back after a start.    *)
(*                                                                         *)
(* Compare keeps undo to a record that is as the change left it. Whole     *)
(* saves the record together with its history. Confirm says that a change  *)
(* is saved only when its transaction has ended. Knows lets sync change    *)
(* the record only when this device has nothing that the other one has not  *)
(* seen; otherwise it keeps both and asks.                                 *)
(***************************************************************************)
EXTENDS Integers

CONSTANTS Limit, Compare, Whole, Confirm, Knows

VARIABLES
    memory,    \* the record in the open window: [value, shows, made], or Closed
    log,       \* the changes in memory that can be taken back: [from, to, was, is]
    disk,      \* what the disk holds: [row, log]
    writing,   \* what a running save took along, or None
    sent,      \* the values that the other device knows
    asked,     \* a change from the other device waits for the person
    next,      \* ghost: the number of the next value
    confirmed, \* ghost: the values of which the window has said that they are saved
    overran    \* ghost: undo has replaced a newer edit

vars == <<memory, log, disk, writing, sent, asked, next, confirmed, overran>>

Closed == [value |-> -1, shows |-> -1, made |-> {}]
None == [row |-> Closed, log |-> {}]
First == [value |-> 0, shows |-> 0, made |-> {0}]

Init ==
    /\ memory = First
    /\ log = {}
    /\ disk = [row |-> First, log |-> {}]
    /\ writing = None
    /\ sent = {0}
    /\ asked = FALSE
    /\ next = 1
    /\ confirmed = {0}
    /\ overran = FALSE

Open == memory /= Closed

\* A new value that is made on what the window has, and shows the content of shows.
Make(change, shows) ==
    /\ next <= Limit
    /\ memory' = [value |-> next, shows |-> shows, made |-> memory.made \cup {next}]
    /\ log' = (log \ {change}) \cup {[from |-> memory.value, to |-> next, was |-> memory.shows, is |-> shows]}
    /\ next' = next + 1

Edit ==
    /\ Open
    /\ Make([from |-> -1, to |-> -1, was |-> -1, is |-> -1], next)
    /\ UNCHANGED <<disk, writing, sent, asked, confirmed, overran>>

\* Taking a change back is a change as well, and can be taken back.
Undo(change) ==
    /\ Open
    /\ change \in log
    /\ Compare => change.is = memory.shows
    /\ overran' = (overran \/ change.is /= memory.shows)
    /\ Make(change, change.was)
    /\ UNCHANGED <<disk, writing, sent, asked, confirmed>>

Start ==
    /\ Open
    /\ writing = None
    /\ memory /= disk.row \/ log /= disk.log
    /\ writing' = [row |-> memory, log |-> log]
    /\ confirmed' = IF Confirm THEN confirmed ELSE confirmed \cup {memory.value}
    /\ UNCHANGED <<memory, log, disk, sent, asked, next, overran>>

Write ==
    /\ writing /= None
    /\ disk' = [row |-> writing.row, log |-> IF Whole THEN writing.log ELSE disk.log]
    /\ confirmed' = confirmed \cup {writing.row.value}
    /\ writing' = None
    /\ UNCHANGED <<memory, log, sent, asked, next, overran>>

Fail ==
    /\ writing /= None
    /\ writing' = None
    /\ UNCHANGED <<memory, log, disk, sent, asked, next, confirmed, overran>>

\* A crash takes the window and a running save.
Crash ==
    /\ Open
    /\ memory' = Closed
    /\ log' = {}
    /\ writing' = None
    /\ UNCHANGED <<disk, sent, asked, next, confirmed, overran>>

Reload ==
    /\ ~Open
    /\ memory' = disk.row
    /\ log' = disk.log
    /\ UNCHANGED <<disk, writing, sent, asked, next, confirmed, overran>>

\* The other device gets what is on the disk.
Send ==
    /\ sent' = sent \cup disk.row.made
    /\ sent' /= sent
    /\ UNCHANGED <<memory, log, disk, writing, asked, next, confirmed, overran>>

\* The other device has changed the record, on the values that it knows.
Arrive ==
    /\ Open
    /\ next <= Limit
    /\ next' = next + 1
    /\ sent' = sent \cup {next}
    /\ IF Knows /\ ~(memory.made \subseteq sent)
       THEN asked' = TRUE /\ UNCHANGED memory
       ELSE asked' = asked /\ memory' = [value |-> next, shows |-> next, made |-> sent \cup {next}]
    /\ UNCHANGED <<log, disk, writing, confirmed, overran>>

Next == Edit \/ (\E change \in log : Undo(change)) \/ Start \/ Write \/ Fail \/ Crash \/ Reload \/ Send \/ Arrive

Spec == Init /\ [][Next]_vars

----
\* What was called saved is on the disk, or what is there was made by somebody who knew it.
NothingSavedIsLost == confirmed \subseteq disk.row.made

UndoKeepsNewerEdits == ~overran

\* The newest change on the disk is in the history on the disk, unless it came from the other device.
HistoryFitsTheRecord ==
    \/ disk.row.value \in sent \cup {0}
    \/ \E change \in disk.log : change.to = disk.row.value
====
