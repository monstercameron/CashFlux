---- MODULE HistoryFollows ----
(***************************************************************************)
(* The Undo in a message and the one in Activity follow one rule           *)
(* (internal/kernel/undo.go, takeBack; reversal.go, addLater, disturbed    *)
(* and apply; accounts.holdSaid). History has the undo from the list with  *)
(* other devices, and HistoryClocks the message when clocks differ. This   *)
(* has one device and a record that follows others.                        *)
(*                                                                         *)
(* An account "a" knows the balance that somebody said it had, or None.    *)
(* The payments "t1" and "t2" are 0 while they are not there. The          *)
(* correction "c" is what is missing: the balance that was said without    *)
(* the payments. Whoever pays did not say anything about the balance, but  *)
(* the app works c out again in the same entry, which marks it as worked.  *)
(*                                                                         *)
(* The receipt of a message has the last word on its records only while    *)
(* nothing at all touched them since (Strict). With that alone a message   *)
(* refused, after one more payment, what Activity could take back. So when *)
(* it has not, the history decides: the message goes through when the list *)
(* would take back this change and no other (Alone).                       *)
(* The receipt can still do a little more: it puts an undo back after      *)
(* later changes were undone together with older ones, where the list says *)
(* that nobody knows. ExactlyWhatIsInForce holds then too.                 *)
(*                                                                         *)
(* CheckHistory, CheckAlone and CheckMends switch the guards off.          *)
(***************************************************************************)
EXTENDS Integers, Sequences, FiniteSets

CONSTANTS MaxEntries, CheckHistory, CheckAlone, CheckMends

Pays == {"t1", "t2"}
Recs == Pays \cup {"a", "c"}
Says == {1, 2}
None == -9
NoChange == <<>>

VARIABLES
    db,       \* record -> value
    entries,  \* sequence of [change, worked, undoes, puts]
    late      \* ghost: a message took back what its receipt alone would have refused

vars == <<db, entries, late>>

Init ==
    /\ db = [r \in Recs |-> IF r \in Pays THEN 0 ELSE None]
    /\ entries = <<>>
    /\ late = FALSE

Ids == DOMAIN entries
Touches(i, r) == entries[i].change[r] # NoChange
Before(i, r) == entries[i].change[r][1]
After(i, r) == entries[i].change[r][2]
Decided(i, r) == Touches(i, r) /\ ~(r = "c" /\ entries[i].worked)
IsUndo(i) == entries[i].undoes # {} /\ ~entries[i].puts
Undone == UNION {entries[i].undoes : i \in {j \in Ids : IsUndo(j)}}
PutBack == UNION {entries[i].undoes : i \in {j \in Ids : entries[j].puts}}
InForce == {i \in Ids : ~IsUndo(i) /\ i \notin Undone}
Newest(S) == CHOOSE i \in S : \A j \in S : i >= j

\* The correction that the balance which was said needs.
Missing(d) == IF d["a"] = None THEN None ELSE d["a"] - d["t1"] - d["t2"]
Mended(d) == IF CheckMends THEN [d EXCEPT !["c"] = Missing(d)] ELSE d

Commit(new, undoes, puts) ==
    /\ Len(entries) < MaxEntries
    /\ new # db
    /\ db' = new
    /\ entries' = Append(entries, [change |-> [r \in Recs |-> IF new[r] = db[r] THEN NoChange ELSE <<db[r], new[r]>>],
                                   worked |-> new["a"] = db["a"], undoes |-> undoes, puts |-> puts])

Pay == \E t \in Pays, v \in {0, 1} : LET d == [db EXCEPT ![t] = v] IN Commit([d EXCEPT !["c"] = Missing(d)], {}, FALSE) /\ UNCHANGED late
Say == \E v \in Says \cup {None} : LET d == [db EXCEPT !["a"] = v] IN Commit([d EXCEPT !["c"] = Missing(d)], {}, FALSE) /\ UNCHANGED late

----
\* The undo from the list.

RECURSIVE Close(_)
\* With every later change of something that somebody decided.
Close(S) ==
    LET next == S \cup {i \in InForce : \E j \in S, r \in Recs : j < i /\ Decided(j, r) /\ Decided(i, r)}
    IN IF next = S THEN S ELSE Close(next)

Last(r) == Newest({i \in Ids : Touches(i, r)})
\* Each record that somebody decided is as the newest of S left it, or as the last entry on it did.
Known(S) == \A r \in Recs : LET on == {i \in S : Decided(i, r)} IN
    on # {} => db[r] \in {After(Newest(on), r), After(Last(r), r)}

RECURSIVE Apply(_, _)
\* Newest first. What was worked out goes back only while it is as that entry left it.
Apply(S, d) ==
    IF S = {} THEN d
    ELSE LET i == Newest(S)
         IN Apply(S \ {i}, [r \in Recs |-> IF ~Touches(i, r) \/ (~Decided(i, r) /\ d[r] # After(i, r)) THEN d[r] ELSE Before(i, r)])

RECURSIVE Cancelled(_, _)
\* Changes of a record that came to nothing, because they took each other back.
Cancelled(S, r) ==
    IF S = {} THEN TRUE
    ELSE LET i == Newest(S)
             back == {j \in entries[i].undoes : Touches(j, r)}
         IN back # {} /\ back \subseteq S /\ Cancelled(S \ ({i} \cup back), r)

\* An undo is put back alone, and only while it has the last word on what somebody decided.
Plan(i) == IF IsUndo(i) THEN {i} ELSE Close({i})
Fits(i) == IF IsUndo(i) THEN \A r \in Recs : Decided(i, r) => Cancelled({j \in Ids : j > i /\ Touches(j, r)}, r) ELSE Known(Plan(i))
Standing(i) == IF IsUndo(i) THEN i \notin PutBack ELSE i \in InForce
Listed(i) == Standing(i) /\ Fits(i)
ByList(i) == Mended(Apply(Plan(i), db))
Alone(i) == Listed(i) /\ (CheckAlone => Plan(i) = {i})

----
\* The undo from the message.

Strict(i) ==
    /\ Standing(i)
    /\ \A r \in Recs : Touches(i, r) => db[r] = After(i, r) /\ \A j \in InForce : j > i => ~Touches(j, r)
ByReceipt(i) == Mended([r \in Recs |-> IF Touches(i, r) THEN Before(i, r) ELSE db[r]])

Offered(i) == Strict(i) \/ (CheckHistory /\ Alone(i))
ByMessage(i) == IF Strict(i) THEN ByReceipt(i) ELSE Mended(Apply({i}, db))

InActivity(i) == Listed(i) /\ Commit(ByList(i), Plan(i), IsUndo(i)) /\ UNCHANGED late
InMessage(i) == Offered(i) /\ Commit(ByMessage(i), {i}, IsUndo(i)) /\ late' = (late \/ ~Strict(i))

Next == Pay \/ Say \/ \E i \in Ids : InActivity(i) \/ InMessage(i)
Spec == Init /\ [][Next]_vars

----
\* The day keeps the balance that was said for it, whatever is taken back.
StaysAsSaid == db["c"] = Missing(db)

\* Everything that somebody decided is what the last change in force made of it.
ExactlyWhatIsInForce == \A r \in Recs \ {"c"} :
    LET on == {i \in InForce : Touches(i, r)}
    IN db[r] = IF on = {} THEN (IF r \in Pays THEN 0 ELSE None) ELSE After(Newest(on), r)

\* A message offers its Undo whenever Activity takes back that change and no other, and does the same.
OneRule == \A i \in Ids : (Listed(i) /\ Plan(i) = {i}) => (Offered(i) /\ ByMessage(i) = ByList(i))

\* Not true, and that is the point: HistoryFollows.can-be-late.broken.cfg shows that it happens.
NeverLate == ~late
====
