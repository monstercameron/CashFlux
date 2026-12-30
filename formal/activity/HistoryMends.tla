---- MODULE HistoryMends ----
(***************************************************************************)
(* What an undo adds to what it takes back (internal/kernel/reversal.go,  *)
(* Hook.Mends, and accounts.reopen). History has the undo itself, also     *)
(* with other devices; this has one device and no link between records.    *)
(*                                                                         *)
(* A payment "t" has an amount. Its account "a" has a name and a match     *)
(* with a statement, which is the amount that the statement said, or none. *)
(* A match is true while it is the amount. A command that makes it untrue  *)
(* opens it, in the same entry. An older change that is undone can make    *)
(* one untrue that was made since: then the undo opens it as well, so its  *)
(* entry touches an account that nothing it took back had touched. It      *)
(* mended the account.                                                     *)
(*                                                                         *)
(* What was mended is no change that somebody made. An older change of the *)
(* account can still be undone, which leaves what was mended as it is, and *)
(* looks again. Putting the undo back takes the mending along, unless      *)
(* the account has changed since.                                          *)
(*                                                                         *)
(* An entry records what became of each field, and is of the records that  *)
(* the fields are in: later changes of the same record go along.           *)
(*                                                                         *)
(* CheckMends and CheckKnows switch the guards off.                        *)
(***************************************************************************)
EXTENDS Integers, Sequences, FiniteSets

CONSTANTS MaxEntries, CheckMends, CheckKnows

Fields == {"amount", "name", "match"}
Recs == {"t", "a"}
Rec(f) == IF f = "amount" THEN "t" ELSE "a"
Vals == {1, 2}
Open == 0
NoChange == <<>>

VARIABLES
    db,       \* field -> value
    entries   \* sequence of [change, undoes, puts, left]; left is a ghost: db after it

vars == <<db, entries>>

First == [f \in Fields |-> IF f = "match" THEN Open ELSE 1]

Init == db = First /\ entries = <<>>

Ids == DOMAIN entries
TouchesField(i, f) == entries[i].change[f] # NoChange
Touches(i, r) == \E f \in Fields : Rec(f) = r /\ TouchesField(i, f)
IsUndo(i) == entries[i].undoes # {} /\ ~entries[i].puts
Undone == UNION {entries[i].undoes : i \in {j \in Ids : IsUndo(j)}}
PutBack == UNION {entries[i].undoes : i \in {j \in Ids : entries[j].puts}}
InForce == {i \in Ids : ~IsUndo(i) /\ i \notin Undone}
Oldest(S) == CHOOSE i \in S : \A j \in S : i <= j
Newest(S) == CHOOSE i \in S : \A j \in S : i >= j

\* An undo wrote a record that nothing it took back had touched.
Mends(i, r) == IsUndo(i) /\ Touches(i, r) /\ \A j \in entries[i].undoes : ~Touches(j, r)

True(d) == d["match"] # Open => d["match"] = d["amount"]
Mended(d) == IF True(d) THEN d ELSE [d EXCEPT !["match"] = Open]

Commit(new, undoes, puts) ==
    /\ Len(entries) < MaxEntries
    /\ new # db
    /\ db' = new
    /\ entries' = Append(entries, [change |-> [f \in Fields |-> IF new[f] = db[f] THEN NoChange ELSE <<db[f], new[f]>>],
                                   undoes |-> undoes, puts |-> puts, left |-> new])

Pay(v) == Commit(Mended([db EXCEPT !["amount"] = v]), {}, FALSE)
Rename(v) == Commit([db EXCEPT !["name"] = v], {}, FALSE)
Match == Commit([db EXCEPT !["match"] = db["amount"]], {}, FALSE)

RECURSIVE Close(_)
Close(S) ==
    LET next == S \cup {i \in InForce : \E j \in S, r \in Recs : j < i /\ Touches(j, r) /\ Touches(i, r)}
    IN IF next = S THEN S ELSE Close(next)

Same(d, e, r) == \A f \in Fields : Rec(f) = r => d[f] = e[f]

\* Each record is as the newest of S left it, or else as the last entry that touched it did: what came
\* between them was undone, and an undo can have mended the record to something else than it was.
Known(S) == \A r \in Recs :
    LET on == {i \in S : Touches(i, r)}
        all == {i \in Ids : Touches(i, r)}
    IN on # {} => \/ Same(db, entries[Newest(on)].left, r)
                  \/ CheckKnows /\ Same(db, entries[Newest(all)].left, r)

Result(S) == [f \in Fields |->
    LET on == {i \in S : TouchesField(i, f)}
    IN IF on = {} THEN db[f] ELSE entries[Oldest(on)].change[f][1]]

After(d) == IF CheckMends THEN Mended(d) ELSE d

Undo(i) ==
    /\ i \in InForce
    /\ LET S == Close({i}) IN Known(S) /\ Commit(After(Result(S)), S, FALSE)

\* The records an undo took back are as it left them. What it mended comes along when that is so too.
Redo(u) ==
    /\ IsUndo(u) /\ u \notin PutBack
    /\ LET last(r) == \A i \in Ids : i > u => ~Touches(i, r)
           back == [f \in Fields |-> IF TouchesField(u, f) /\ last(Rec(f)) THEN entries[u].change[f][1] ELSE db[f]]
       IN /\ \A r \in Recs : Touches(u, r) /\ ~Mends(u, r) => last(r)
          /\ Commit(After(back), {u}, TRUE)

Next == Match \/ (\E v \in Vals : Pay(v) \/ Rename(v)) \/ (\E i \in Ids : Undo(i) \/ Redo(i))

Spec == Init /\ [][Next]_vars

----
\* No account counts as matched with a statement that it does not add up to.
MatchesAreTrue == True(db)

\* The value that the last change in force gave a field.
Last(f) == LET on == {i \in InForce : TouchesField(i, f)}
           IN IF on = {} THEN First[f] ELSE entries[Newest(on)].change[f][2]

\* What an undo mends is only ever the match.
ExactlyWhatIsInForce == db["amount"] = Last("amount") /\ db["name"] = Last("name")

\* No change becomes one that can't be undone because of what an undo mended.
NothingIsStuck == \A i \in InForce : Known(Close({i}))

\* Putting an undo back at once is as if nothing had happened.
BackAtOnce ==
    LET n == Len(entries)
    IN n > 1 /\ entries[n].puts /\ entries[n].undoes = {n - 1} =>
        db = IF n = 2 THEN First ELSE entries[n - 2].left
====
