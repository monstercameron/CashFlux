---- MODULE MoveOut ----
(***************************************************************************)
(* Moving the contents of a file out of its record and into the store for  *)
(* files (Files.tla). A backup carries the contents inside the records, so *)
(* after a restore they are there, and in a household that was restored    *)
(* with an earlier version they still are.                                 *)
(*                                                                         *)
(* A restore writes the whole household in one step, with the contents in  *)
(* the records. Only then, and again whenever the household is opened, the *)
(* app moves them (device.MoveFiles): it puts the contents into the store  *)
(* (ContentsFirst), reads them back and compares (ReadBack), and takes     *)
(* them out of the record only when nobody has written that since it began *)
(* (Untouched). That the record holds the same contents is not enough: the *)
(* file can have been removed, tidied up and restored in between. The      *)
(* record names the file all the time. So the app can end between any two  *)
(* steps, and nothing is lost and nothing is done twice.                   *)
(*                                                                         *)
(* A backup of another device can bring other contents for an ID that this *)
(* one has in its store. Those in the store stay (KeepOthers), because a   *)
(* restore point can name them, those of the backup stay in the record,    *)
(* and reading looks into the record first (RecordFirst).                  *)
(*                                                                         *)
(* A clean-up counts a record with contents among those that name the file *)
(* (InlineNames). Contents are not synced, so a record that comes from     *)
(* another device has none, and those in the record here stay (KeepOwn).   *)
(***************************************************************************)
EXTENDS Naturals

CONSTANTS ContentsFirst, ReadBack, Untouched, KeepOthers, InlineNames, KeepOwn, RecordFirst, Steps

Values == {1, 2}    \* different contents under one ID
Torn == 3           \* what is in the store after a write that went wrong

None == [is |-> "none", holds |-> 0]
In(v) == [is |-> "in", holds |-> v]
\* What a record without contents should lead to is only known to this model.
Out(v) == [is |-> "out", holds |-> v]
Records == {None} \cup {In(v) : v \in Values} \cup {Out(v) : v \in Values}

VARIABLES
    store,  \* the contents in the store for files, 0 for none
    house,  \* the record in the open household
    disk,   \* the record in the saved one
    copy,   \* the record in a restore point
    moving, \* how far the move is: "idle", "put" or "checked", or "late" when it broke the order
    takes,  \* the contents that it moves
    since,  \* somebody has written the record since the move began
    left    \* how much else still happens

vars == <<store, house, disk, copy, moving, takes, since, left>>

Init ==
    /\ store = 0 /\ house = None /\ disk = None /\ copy = None
    /\ moving = "idle" /\ takes = 0 /\ since = FALSE /\ left = Steps

Else == left > 0 /\ left' = left - 1

\* All or nothing: device.enter writes the household in one step, or everything stays as it was.
Restore(v) ==
    /\ Else /\ house' = In(v) /\ disk' = In(v) /\ since' = TRUE
    /\ UNCHANGED <<store, copy, moving, takes>>

Keep ==
    /\ Else /\ disk # None /\ copy' = disk
    /\ UNCHANGED <<store, house, disk, moving, takes, since>>

GoBack ==
    /\ Else /\ copy # None /\ house' = copy /\ disk' = copy /\ since' = TRUE
    /\ UNCHANGED <<store, copy, moving, takes>>

Forget ==
    /\ Else /\ copy' = None
    /\ UNCHANGED <<store, house, disk, moving, takes, since>>

Remove ==
    /\ Else /\ house' = None /\ disk' = None /\ since' = TRUE
    /\ UNCHANGED <<store, copy, moving, takes>>

\* Another device has renamed the file.
Arrive ==
    /\ Else /\ house # None
    /\ house' = IF KeepOwn THEN house ELSE Out(house.holds)
    /\ disk' = house' /\ since' = TRUE
    /\ UNCHANGED <<store, copy, moving, takes>>

\* The app ends at any time and is opened again.
Crash ==
    /\ Else /\ house' = disk /\ moving' = "idle" /\ takes' = 0
    /\ UNCHANGED <<store, disk, copy, since>>

Named(r) == IF InlineNames THEN r # None ELSE r.is = "out"

Tidy ==
    /\ Else /\ store # 0 /\ ~Named(house) /\ ~Named(disk) /\ ~Named(copy) /\ store' = 0
    /\ UNCHANGED <<house, disk, copy, moving, takes, since>>

\* A write that goes wrong is one of the things that happen, so it does not happen for ever.
Write(v) ==
    \/ store' = v /\ UNCHANGED left
    \/ store # v /\ store' = Torn /\ Else

Put ==
    /\ moving = "idle" /\ house.is = "in"
    /\ KeepOthers => store \in {0, house.holds, Torn}
    /\ takes' = house.holds /\ since' = FALSE
    /\ IF ContentsFirst
       THEN Write(house.holds) /\ moving' = "put" /\ UNCHANGED house
       ELSE house' = Out(house.holds) /\ moving' = "late" /\ UNCHANGED <<store, left>>
    /\ UNCHANGED <<disk, copy>>

Late ==
    /\ moving = "late" /\ Write(takes) /\ moving' = "idle" /\ takes' = 0
    /\ UNCHANGED <<house, disk, copy, since>>

Check ==
    /\ moving = "put"
    /\ IF ReadBack /\ store # takes
       THEN moving' = "idle" /\ takes' = 0
       ELSE moving' = "checked" /\ UNCHANGED takes
    /\ UNCHANGED <<store, house, disk, copy, since, left>>

Commit ==
    /\ moving = "checked" /\ moving' = "idle" /\ takes' = 0
    /\ IF house.is = "in" /\ (Untouched => ~since)
       THEN house' = Out(house.holds)
       ELSE UNCHANGED house
    /\ UNCHANGED <<store, disk, copy, since, left>>

Save ==
    /\ disk # house /\ disk' = house
    /\ UNCHANGED <<store, house, copy, moving, takes, since, left>>

Next ==
    \/ \E v \in Values : Restore(v)
    \/ Keep \/ GoBack \/ Forget \/ Remove \/ Arrive \/ Crash \/ Tidy
    \/ Put \/ Late \/ Check \/ Commit \/ Save

Spec ==
    /\ Init /\ [][Next]_vars
    /\ WF_vars(Put) /\ WF_vars(Late) /\ WF_vars(Check) /\ WF_vars(Commit) /\ WF_vars(Save)

----
TypeOK ==
    /\ store \in {0, Torn} \cup Values /\ {house, disk, copy} \subseteq Records
    /\ moving \in {"idle", "put", "checked", "late"} /\ takes \in {0} \cup Values /\ since \in BOOLEAN /\ left \in 0..Steps

\* What somebody sees who opens the file.
Read(r) ==
    CASE r.is = "none" -> 0
      [] r.is = "in" /\ (RecordFirst \/ store = 0) -> r.holds
      [] OTHER -> store

\* Every record leads to its contents, here, on the disk and in a restore point.
Whole == \A r \in {house, disk, copy} : Read(r) = r.holds

\* In the end no record holds contents that the store could have.
AllMoved == <>[](\A r \in {house, disk} : r.is = "in" => store \in Values \ {r.holds})
====
