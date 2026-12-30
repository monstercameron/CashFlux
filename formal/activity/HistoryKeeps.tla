---- MODULE HistoryKeeps ----
(***************************************************************************)
(* When an undo from the history may leave something that is not right     *)
(* (internal/kernel/keeping.go, keep, and activity.tiesOut).              *)
(* TestWhatAnUndoMayLeaveMatchesItsModel walks through it.                 *)
(*                                                                         *)
(* A transfer has two sides, "out" and "back". Each is gone or has a       *)
(* value. A side is wrong while the other one is gone, and the finding     *)
(* names only the side that is there. Books of an earlier version can      *)
(* have such a side from the start, and commands are not refused for it.   *)
(*                                                                         *)
(* An undo may put a wrong side back when it was wrong in the household    *)
(* just before the change that is undone, and nothing changed it since.    *)
(* That household is not stored: Stood works it out by taking back what    *)
(* came later. An undo is an entry too, and undoing that puts the change   *)
(* back. History has the rule that a record which changed since is not     *)
(* undone at all.                                                          *)
(*                                                                         *)
(* AllowBack, CheckStood and CheckSince switch the parts of the rule off.  *)
(***************************************************************************)
EXTENDS Integers, Sequences

CONSTANTS MaxEntries, AllowBack, CheckStood, CheckSince

Sides == {"out", "back"}
Other(r) == IF r = "out" THEN "back" ELSE "out"
Gone == 0
Values == 0..2
NoChange == <<>>
Households == [Sides -> Values]

VARIABLES
    db,       \* side -> value
    entries,  \* sequence of [change, undoes, left]; left is a ghost: db after it
    first,    \* ghost: the household that there was before the first entry
    undid     \* ghost: the last undo, as [of, wrong]: the entry, and the sides that it made wrong

vars == <<db, entries, first, undid>>

Nothing == [of |-> 0, wrong |-> {}]

Init == /\ db \in Households
        /\ entries = <<>>
        /\ first = db
        /\ undid = Nothing

Wrong(d) == {r \in Sides : d[r] # Gone /\ d[Other(r)] = Gone}

Ids == DOMAIN entries
Touches(i, r) == entries[i].change[r] # NoChange

RECURSIVE Undone(_)
Undone(i) == \E j \in Ids : j > i /\ entries[j].undoes = i /\ ~Undone(j)

\* Since: a change that was undone in the meantime counts as none, and neither does its undo.
Since(i, r) == \E j \in Ids : j > i /\ Touches(j, r) /\ ~Undone(j) /\ entries[j].undoes <= i

After(i) == [r \in Sides |-> IF Touches(i, r) THEN entries[i].change[r][1] ELSE db[r]]

\* The household just before entry i: the oldest later change of a side says how it was.
Stood(i) == [r \in Sides |->
    IF Touches(i, r) \/ ~Since(i, r) THEN After(i)[r]
    ELSE LET j == CHOOSE j \in Ids : /\ j > i /\ Touches(j, r)
                                     /\ \A k \in Ids : k > i /\ Touches(k, r) => j <= k
         IN entries[j].change[r][1]]

New(i) == Wrong(After(i)) \ Wrong(db)

Kept(i) == \A r \in New(i) :
    /\ AllowBack
    /\ CheckStood => r \in Wrong(Stood(i))
    /\ CheckSince => ~Since(i, r)

May(i) == /\ ~Undone(i)
          /\ \A r \in Sides : Touches(i, r) => ~Since(i, r)
          /\ Kept(i)

Commit(new, undoes) ==
    /\ Len(entries) < MaxEntries
    /\ new # db
    /\ db' = new
    /\ entries' = Append(entries, [change |-> [r \in Sides |-> IF new[r] = db[r] THEN NoChange ELSE <<db[r], new[r]>>],
                                   undoes |-> undoes, left |-> new])
    /\ UNCHANGED first

Change == /\ \E new \in Households : Commit(new, 0)
          /\ undid' = Nothing

Undo(i) == /\ May(i)
           /\ Commit(After(i), i)
           /\ undid' = [of |-> i, wrong |-> New(i)]

Next == Change \/ \E i \in Ids : Undo(i)

Spec == Init /\ [][Next]_vars

----
Before(i) == IF i = 1 THEN first ELSE entries[i - 1].left

\* What an undo makes wrong was wrong just before the change that it takes back.
OnlyWhatStoodBefore == undid.of # 0 => undid.wrong \subseteq Wrong(Before(undid.of))

\* It is as it was then: nobody's later work ends up in something wrong.
OnlyAsItWas == undid.of # 0 => \A r \in undid.wrong : db[r] = Before(undid.of)[r]

\* The undo right after a change always works, and so does putting it back.
RightAfterAlwaysWorks == entries # <<>> => May(Len(entries))
====
