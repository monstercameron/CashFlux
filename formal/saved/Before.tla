---- MODULE Before ----
(***************************************************************************)
(* The first save in a newer form, and the way back to the version before. *)
(*                                                                         *)
(* A household is saved in the old form or in the new one. The version     *)
(* before reads only the old one. The new app reads both and writes the    *)
(* new one, so its first save would end the way back. It keeps the         *)
(* household as it was, and going back puts that in place again.           *)
(*                                                                         *)
(* Several windows of the new app are open, also while somebody goes back. *)
(*                                                                         *)
(* Together writes the copy in the transaction of the first save; without  *)
(* it the app can stop between the two. Once leaves the copy alone after   *)
(* that. Stays makes a window stop that has the new form and finds the old *)
(* one: without it the window follows, and its next save ends the way back *)
(* that somebody has just taken.                                           *)
(***************************************************************************)
EXTENDS Integers

CONSTANTS Windows, Limit, Together, Once, Stays

VARIABLES
    disk,   \* the household on the device: [form, state, gen]
    copy,   \* the state in the copy, or None
    win,    \* what each window knows: [on, form, gen]
    owed,   \* a save has written the household and not yet the copy of this state, or None
    next,   \* ghost: the number of the next state and generation
    old,    \* ghost: the last state in the old form
    before, \* ghost: the windows that were open when somebody went back
    undone  \* ghost: one of them has brought the new form back

vars == <<disk, copy, win, owed, next, old, before, undone>>

None == -1
Closed == [on |-> FALSE, form |-> "old", gen |-> None]

Init ==
    /\ disk = [form |-> "old", state |-> 0, gen |-> 0]
    /\ copy = None
    /\ win = [w \in Windows |-> Closed]
    /\ owed = None
    /\ next = 1
    /\ old = 0
    /\ before = {}
    /\ undone = FALSE

Idle == owed = None

\* The version before saves. It leaves the new form alone.
SaveOld ==
    /\ Idle
    /\ disk.form = "old"
    /\ next <= Limit
    /\ disk' = [form |-> "old", state |-> next, gen |-> next]
    /\ old' = next
    /\ next' = next + 1
    /\ UNCHANGED <<copy, win, owed, before, undone>>

Open(w) ==
    /\ Idle
    /\ ~win[w].on
    /\ win' = [win EXCEPT ![w] = [on |-> TRUE, form |-> disk.form, gen |-> disk.gen]]
    /\ before' = before \ {w}
    /\ UNCHANGED <<disk, copy, owed, next, old, undone>>

Close(w) ==
    /\ win[w].on
    /\ win' = [win EXCEPT ![w] = Closed]
    /\ before' = before \ {w}
    /\ UNCHANGED <<disk, copy, owed, next, old, undone>>

\* A save compares the generation in its transaction.
Save(w) ==
    /\ Idle
    /\ win[w].on
    /\ win[w].gen = disk.gen
    /\ next <= Limit
    /\ disk' = [form |-> "new", state |-> next, gen |-> next]
    /\ LET first == disk.form = "old" \/ ~Once
       IN /\ copy' = IF first /\ Together THEN disk.state ELSE copy
          /\ owed' = IF first /\ ~Together THEN disk.state ELSE None
    /\ win' = [win EXCEPT ![w] = [on |-> TRUE, form |-> "new", gen |-> next]]
    /\ undone' = (undone \/ (w \in before /\ disk.form = "old"))
    /\ next' = next + 1
    /\ UNCHANGED <<old, before>>

\* Only without Together: the second transaction, or the app stops before it.
Copy ==
    /\ owed /= None
    /\ copy' = owed
    /\ owed' = None
    /\ UNCHANGED <<disk, win, next, old, before, undone>>

Stop ==
    /\ owed /= None
    /\ owed' = None
    /\ win' = [w \in Windows |-> Closed]
    /\ before' = {}
    /\ UNCHANGED <<disk, copy, next, old, undone>>

\* A window finds that somebody else has saved.
Follow(w) ==
    /\ Idle
    /\ win[w].on
    /\ win[w].gen /= disk.gen
    /\ win' = [win EXCEPT ![w] =
         IF Stays /\ win[w].form = "new" /\ disk.form = "old"
         THEN Closed
         ELSE [on |-> TRUE, form |-> disk.form, gen |-> disk.gen]]
    /\ before' = IF win'[w].on THEN before ELSE before \ {w}
    /\ UNCHANGED <<disk, copy, owed, next, old, undone>>

\* Somebody goes back to the version before.
GoBack ==
    /\ Idle
    /\ disk.form = "new"
    /\ copy /= None
    /\ next <= Limit
    /\ disk' = [form |-> "old", state |-> copy, gen |-> next]
    /\ before' = {w \in Windows : win[w].on /\ win[w].form = "new"}
    /\ next' = next + 1
    /\ UNCHANGED <<copy, win, owed, old, undone>>

Next ==
    \/ SaveOld \/ Copy \/ Stop \/ GoBack
    \/ \E w \in Windows : Open(w) \/ Close(w) \/ Save(w) \/ Follow(w)

Spec == Init /\ [][Next]_vars

\* Whenever the version before cannot read the household, the copy has the last one that it could read.
ThereIsAWayBack == (Idle /\ disk.form = "new") => copy = old

\* The household in the old form is the last one that was there, also after going back.
NothingOldIsLost == disk.form = "old" => disk.state = old

\* A window that was open then does not undo going back.
GoingBackHolds == ~undone
====
