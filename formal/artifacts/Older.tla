---- MODULE Older ----
(***************************************************************************)
(* Storing a file of an early version the way that new ones are stored    *)
(* (artifactstore.SealOlder). Such a file lies in the store as it is, and *)
(* new ones are sealed.                                                   *)
(*                                                                         *)
(* The app writes the sealed contents beside the old ones (Beside), reads *)
(* them back, opens them and compares (ReadBack), and only then puts them *)
(* in the place of the old ones, in one step of the store. Both writes    *)
(* happen only when the file is still as it was read (Untouched), because *)
(* another window can store the same file anew or delete it meanwhile.    *)
(* The app can end between any two steps. What it leaves beside the file  *)
(* is checked again the next time, or written again.                      *)
(***************************************************************************)
EXTENDS Naturals

CONSTANTS Beside, ReadBack, Untouched, Steps

VARIABLES
    file,   \* what is stored: "none", "old", "new", or "torn" when it cannot be opened
    side,   \* what is sealed beside it: "none", "good" or "torn"
    age,    \* changes when somebody else writes the file
    wanted, \* the file was not deleted
    step,   \* how far the app is: "idle", "read" or "checked"
    seen,   \* the age of what it has read
    left    \* how much else still happens

vars == <<file, side, age, wanted, step, seen, left>>

Init ==
    /\ file = "old" /\ side = "none" /\ age = 0 /\ wanted = TRUE
    /\ step = "idle" /\ seen = 0 /\ left = Steps

Else == left > 0 /\ left' = left - 1

\* Another window adds the same file, which stores it sealed.
Add ==
    /\ Else /\ file' = "new" /\ side' = "none" /\ age' = age + 1 /\ wanted' = TRUE
    /\ UNCHANGED <<step, seen>>

Delete ==
    /\ Else /\ file # "none" /\ file' = "none" /\ side' = "none" /\ age' = age + 1 /\ wanted' = FALSE
    /\ UNCHANGED <<step, seen>>

Crash ==
    /\ Else /\ step' = "idle" /\ UNCHANGED <<file, side, age, wanted, seen>>

Same == file = "old" /\ age = seen

\* Reads the file and what is beside it.
Read ==
    /\ step = "idle" /\ file = "old" /\ seen' = age
    /\ step' = IF side = "good" \/ (~ReadBack /\ side # "none") THEN "checked" ELSE "read"
    /\ UNCHANGED <<file, side, age, wanted, left>>

\* A write that goes wrong is one of the things that happen, so it does not happen for ever.
Write ==
    /\ step = "read" /\ step' = "idle"
    /\ IF Untouched /\ ~Same
       THEN UNCHANGED <<file, side, left>>
       ELSE IF Beside
       THEN /\ file' = "old"
            /\ \/ side' = "good" /\ UNCHANGED left
               \/ side' = "torn" /\ Else
       ELSE /\ side' = "none"
            /\ \/ file' = "new" /\ UNCHANGED left
               \/ file' = "torn" /\ Else
    /\ UNCHANGED <<age, wanted, seen>>

Swap ==
    /\ step = "checked" /\ step' = "idle"
    /\ IF Untouched /\ ~Same
       THEN UNCHANGED <<file, side>>
       ELSE file' = (IF side = "torn" THEN "torn" ELSE "new") /\ side' = "none"
    /\ UNCHANGED <<age, wanted, seen, left>>

Next == Add \/ Delete \/ Crash \/ Read \/ Write \/ Swap

Spec == Init /\ [][Next]_vars /\ WF_vars(Read) /\ WF_vars(Write) /\ WF_vars(Swap)

TypeOK ==
    /\ file \in {"none", "old", "new", "torn"} /\ side \in {"none", "good", "torn"}
    /\ age \in 0..Steps /\ seen \in 0..Steps /\ wanted \in BOOLEAN
    /\ step \in {"idle", "read", "checked"} /\ left \in 0..Steps

\* A file that is there can be opened at any point, and one that was deleted does not come back.
Whole == file # "torn" /\ (wanted <=> file # "none")

\* In the end no file is stored the old way.
AllNew == <>[](file # "old")
====
