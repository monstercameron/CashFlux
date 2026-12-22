---- MODULE Files ----
(***************************************************************************)
(* The contents of one file and the record that names them (#430, #601).   *)
(* The contents are in a store of their own on the device, which all       *)
(* windows and all households share, so the two cannot be written in one   *)
(* step, and the app can end between any two steps.                        *)
(*                                                                         *)
(* Adding (DoWithFiles) puts the contents first, writes the record second  *)
(* if the contents are still there (ReadBack), and saves the household     *)
(* last. A clean-up (TidyFiles) looks first (Look) and deletes later       *)
(* (Drop). It deletes only contents that                                   *)
(*   - this version of the app put there (OursOnly),                       *)
(*   - no record names and no undo can name again (SeeHistory),            *)
(*   - nothing else on the device names (SeeElsewhere): a restore point,   *)
(*     another household, or what is saved of this one, whose changes      *)
(*     could still be undone too (SeeSavedUndo),                           *)
(* and only while no other window is open (Alone) and its own window       *)
(* neither adds a file nor runs a command (Hold).                          *)
(***************************************************************************)
CONSTANTS ContentsFirst, ReadBack, OursOnly, SeeHistory, SeeElsewhere, SeeSavedUndo, Alone, Hold

Windows == {1, 2}

VARIABLES
    store,      \* the contents: "none", "ours", or "earlier" from an earlier version
    open,       \* the windows that are open
    house,      \* what the household of a window says of the file: "no", "named", or "undo" when
                \* undoing its removal is possible
    disk,       \* what the saved household says
    adding,     \* how far a window is: "idle", "half", or "unsaved"
    elsewhere,  \* a restore point or another household names it
    tidying     \* the window that has decided to delete the contents, or 0

vars == <<store, open, house, disk, adding, elsewhere, tidying>>

Init ==
    /\ \/ store = "none" /\ disk = "no"
       \/ store = "earlier" /\ disk \in {"no", "named"}
    /\ open = {} /\ house = [w \in Windows |-> "no"] /\ adding = [w \in Windows |-> "idle"]
    /\ elsewhere = FALSE /\ tidying = 0

\* A window may run a command or add a file.
Free(w) == w \in open /\ (Hold => tidying # w)

Open(w) ==
    /\ w \notin open /\ (Alone => tidying = 0)
    /\ open' = open \cup {w} /\ house' = [house EXCEPT ![w] = disk]
    /\ UNCHANGED <<store, disk, adding, elsewhere, tidying>>

\* Closed by a person or by a crash, at any time.
Close(w) ==
    /\ w \in open /\ open' = open \ {w}
    /\ house' = [house EXCEPT ![w] = "no"] /\ adding' = [adding EXCEPT ![w] = "idle"]
    /\ tidying' = IF tidying = w THEN 0 ELSE tidying
    /\ UNCHANGED <<store, disk, elsewhere>>

Put == store' = "ours"

Begin(w) ==
    /\ Free(w) /\ adding[w] = "idle" /\ adding' = [adding EXCEPT ![w] = "half"]
    /\ IF ContentsFirst
       THEN Put /\ UNCHANGED house
       ELSE house' = [house EXCEPT ![w] = "named"] /\ UNCHANGED store
    /\ UNCHANGED <<open, disk, elsewhere, tidying>>

Finish(w) ==
    /\ adding[w] = "half"
    /\ \/ /\ ContentsFirst /\ ReadBack /\ store = "none"
          /\ adding' = [adding EXCEPT ![w] = "idle"] /\ UNCHANGED <<store, house>>
       \/ /\ ContentsFirst /\ (ReadBack => store # "none")
          /\ house' = [house EXCEPT ![w] = "named"] /\ UNCHANGED store
          /\ adding' = [adding EXCEPT ![w] = "unsaved"]
       \/ /\ ~ContentsFirst /\ Put /\ UNCHANGED house
          /\ adding' = [adding EXCEPT ![w] = "unsaved"]
    /\ UNCHANGED <<open, disk, elsewhere, tidying>>

\* The kernel refuses the record.
GiveUp(w) ==
    /\ adding[w] = "half" /\ adding' = [adding EXCEPT ![w] = "idle"]
    /\ UNCHANGED <<store, open, house, disk, elsewhere, tidying>>

Save(w) ==
    /\ w \in open /\ adding[w] # "half"
    /\ disk' = house[w] /\ adding' = [adding EXCEPT ![w] = "idle"]
    /\ UNCHANGED <<store, open, house, elsewhere, tidying>>

Remove(w) ==
    /\ Free(w) /\ house[w] = "named" /\ house' = [house EXCEPT ![w] = "undo"]
    /\ UNCHANGED <<store, open, disk, adding, elsewhere, tidying>>

Undo(w) ==
    /\ Free(w) /\ house[w] = "undo" /\ house' = [house EXCEPT ![w] = "named"]
    /\ UNCHANGED <<store, open, disk, adding, elsewhere, tidying>>

\* Time passes everywhere at once, also for what is saved.
TooOld ==
    LET old(h) == IF h = "undo" THEN "no" ELSE h IN
    /\ disk = "undo" \/ \E w \in Windows : house[w] = "undo"
    /\ disk' = old(disk) /\ house' = [w \in Windows |-> old(house[w])]
    /\ UNCHANGED <<store, open, adding, elsewhere, tidying>>

Copy ==
    /\ disk = "named" /\ ~elsewhere /\ elsewhere' = TRUE
    /\ UNCHANGED <<store, open, house, disk, adding, tidying>>

GoBack(w) ==
    /\ Free(w) /\ elsewhere /\ house' = [house EXCEPT ![w] = "named"]
    /\ UNCHANGED <<store, open, disk, adding, elsewhere, tidying>>

Forget ==
    /\ elsewhere /\ elsewhere' = FALSE
    /\ UNCHANGED <<store, open, house, disk, adding, tidying>>

Named == elsewhere \/ disk # "no" \/ \E w \in Windows : house[w] # "no"

\* A window of an earlier version deletes contents whose record it has deleted. It knows no undo and
\* asks nobody.
EarlierDrops ==
    /\ store # "none" /\ ~Named /\ store' = "none"
    /\ UNCHANGED <<open, house, disk, adding, elsewhere, tidying>>

Look(w) ==
    /\ w \in open /\ tidying = 0 /\ store # "none" /\ (OursOnly => store = "ours")
    /\ Alone => open = {w}
    /\ Hold => adding[w] # "half"
    /\ house[w] # "named" /\ (SeeHistory => house[w] # "undo")
    /\ SeeElsewhere => ~elsewhere /\ disk # "named"
    /\ SeeSavedUndo => disk # "undo"
    /\ tidying' = w
    /\ UNCHANGED <<store, open, house, disk, adding, elsewhere>>

Drop ==
    /\ tidying # 0 /\ tidying' = 0 /\ store' = "none"
    /\ UNCHANGED <<open, house, disk, adding, elsewhere>>

Next ==
    \/ \E w \in Windows : \/ Open(w) \/ Close(w) \/ Begin(w) \/ Finish(w) \/ GiveUp(w) \/ Save(w)
                          \/ Remove(w) \/ Undo(w) \/ GoBack(w) \/ Look(w)
    \/ TooOld \/ Copy \/ Forget \/ EarlierDrops \/ Drop

Spec ==
    /\ Init /\ [][Next]_vars
    /\ WF_vars(TooOld) /\ SF_vars(Drop)
    /\ \A w \in Windows : SF_vars(Look(w)) /\ WF_vars(Finish(w) \/ GiveUp(w))

----
\* No record is ever without its contents, here, on the disk or in a restore point.
Whole ==
    elsewhere \/ disk = "named" \/ (\E w \in Windows : house[w] = "named") => store # "none"

\* A clean-up never touches what an earlier version kept.
EarlierStays == tidying # 0 => store # "earlier"

\* Contents of this version that nothing can name again do not stay, if now and then one window is
\* open alone and adds nothing.
Quiet == \E w \in Windows : open = {w} /\ adding[w] = "idle"
NothingPilesUp == []<>Quiet => ((store = "ours" /\ ~Named) ~> (store = "none" \/ Named))
====
