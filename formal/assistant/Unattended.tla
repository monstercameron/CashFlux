---- MODULE Unattended ----
(***************************************************************************)
(* A helper of the assistant asks an AI service by itself, with the app    *)
(* open in two windows (kept.go in internal/kernel/assistant, helpers.go   *)
(* in internal/routines).                                                  *)
(*                                                                         *)
(* A helper that is due notes that it has run, waits until that is on the  *)
(* disk, looks again and only then asks. In between, the settings can name *)
(* another service, the other window can save something, and a window can   *)
(* be closed. A window that did not see what the other one saved does not  *)
(* write over it: it takes what is on the disk.                            *)
(*                                                                         *)
(* KeepFirst waits for the disk before it asks. LookAgain compares the     *)
(* service with the one that somebody agreed to at the moment of sending.  *)
(* TakeBack removes the note when nobody was asked. Fresh writes only over *)
(* what the window has read.                                               *)
(*                                                                         *)
(* A consent that is taken back in the other window in the moment after    *)
(* the second look is not here: it reaches this window later, and ends the *)
(* request that is under way.                                              *)
(***************************************************************************)
EXTENDS Integers

CONSTANTS KeepFirst, LookAgain, TakeBack, Fresh

Windows == {1, 2}
Services == {"a", "b"}
Other(w) == 3 - w

VARIABLES
    now,     \* the service that the settings of this device name
    changes, \* how often that was changed
    disk,    \* the household as it is saved: who may be asked, and whether the helper has run
    mem,     \* window -> the household as it has it
    fresh,   \* window -> whether that is made of what is on the disk
    step,    \* window -> how far its helper is
    sent,    \* how many requests were made
    wrong,   \* ghost: one of them went to a service that nobody agreed to
    cut      \* ghost: a window was closed or overtaken while its helper was at work

vars == <<now, changes, disk, mem, fresh, step, sent, wrong, cut>>

Init ==
    /\ now = "a" /\ changes = 0
    /\ disk = [agreed |-> "a", ran |-> FALSE]
    /\ mem = [w \in Windows |-> disk]
    /\ fresh = [w \in Windows |-> TRUE]
    /\ step = [w \in Windows |-> "idle"]
    /\ sent = 0 /\ wrong = FALSE /\ cut = FALSE

\* The settings belong to the device, so both windows have them at once.
Switch ==
    /\ changes < 3
    /\ changes' = changes + 1
    /\ now' \in Services \ {now}
    /\ UNCHANGED <<disk, mem, fresh, step, sent, wrong, cut>>

\* Window w saves a household h.
Save(w, h) ==
    /\ disk' = h
    /\ mem' = [mem EXCEPT ![w] = h]
    /\ fresh' = [fresh EXCEPT ![w] = TRUE, ![Other(w)] = FALSE]

\* Window w takes what is on the disk.
Load(w) ==
    /\ mem' = [mem EXCEPT ![w] = disk]
    /\ fresh' = [fresh EXCEPT ![w] = TRUE]
    /\ UNCHANGED disk

\* A person agrees to the service of the settings.
Agree(w) ==
    /\ step[w] = "idle" /\ fresh[w]
    /\ mem[w].agreed /= now
    /\ Save(w, [mem[w] EXCEPT !.agreed = now])
    /\ UNCHANGED <<now, changes, step, sent, wrong, cut>>

Reload(w) ==
    /\ step[w] = "idle" /\ ~fresh[w]
    /\ Load(w)
    /\ UNCHANGED <<now, changes, step, sent, wrong, cut>>

Note(w) ==
    /\ step[w] = "idle"
    /\ ~mem[w].ran /\ mem[w].agreed = now
    /\ mem' = [mem EXCEPT ![w].ran = TRUE]
    /\ step' = [step EXCEPT ![w] = "noted"]
    /\ UNCHANGED <<now, changes, disk, fresh, sent, wrong, cut>>

KeepNote(w) ==
    /\ step[w] = IF KeepFirst THEN "noted" ELSE "sent"
    /\ IF fresh[w] \/ ~Fresh
         THEN /\ Save(w, mem[w])
              /\ step' = [step EXCEPT ![w] = IF KeepFirst THEN "kept" ELSE "idle"]
         ELSE /\ Load(w)
              /\ step' = [step EXCEPT ![w] = "idle"]
    /\ UNCHANGED <<now, changes, sent, wrong, cut>>

Ready(w) == step[w] = IF KeepFirst THEN "kept" ELSE "noted"

Send(w) ==
    /\ Ready(w)
    /\ LookAgain => mem[w].agreed = now
    /\ sent' = sent + 1
    /\ wrong' = (wrong \/ mem[w].agreed /= now)
    /\ step' = [step EXCEPT ![w] = IF KeepFirst THEN "idle" ELSE "sent"]
    /\ UNCHANGED <<now, changes, disk, mem, fresh, cut>>

GiveUp(w) ==
    /\ Ready(w)
    /\ LookAgain /\ mem[w].agreed /= now
    /\ step' = [step EXCEPT ![w] = "idle"]
    /\ IF fresh[w]
         THEN /\ Save(w, IF TakeBack THEN [mem[w] EXCEPT !.ran = FALSE] ELSE mem[w])
              /\ UNCHANGED cut
         ELSE Load(w) /\ cut' = TRUE
    /\ UNCHANGED <<now, changes, sent, wrong>>

\* A window is closed and opened again.
Close(w) ==
    /\ step[w] /= "idle"
    /\ Load(w)
    /\ step' = [step EXCEPT ![w] = "idle"]
    /\ cut' = TRUE
    /\ UNCHANGED <<now, changes, sent, wrong>>

Next ==
    \/ Switch
    \/ \E w \in Windows : Agree(w) \/ Reload(w) \/ Note(w) \/ KeepNote(w) \/ Send(w) \/ GiveUp(w) \/ Close(w)

Spec == Init /\ [][Next]_vars

----
\* On one day the service is asked once, whatever the windows do.
AskedOnce == sent <= 1

\* Nobody else gets anything.
OnlyTheAgreed == ~wrong

\* A helper that asked nobody is due as before, unless its window was closed or overtaken.
StaysDue == disk.ran /\ sent = 0 => cut \/ \E w \in Windows : step[w] = "kept"
====
