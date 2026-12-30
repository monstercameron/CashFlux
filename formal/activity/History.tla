---- MODULE History ----
(***************************************************************************)
(* The history of changes and undo (internal/kernel/activity, #594, #595,  *)
(* #597). KernelCommit has the rules of one commit and of the Undo in a    *)
(* message. This is about undo days later, from the list.                  *)
(*                                                                         *)
(* The household has an account "a" and a transaction "t" that points to   *)
(* it. Every command changes some of them and adds one entry, with what    *)
(* each record was before and after. An undo is a command too: its entry   *)
(* names the entries it took back. What was undone can be put back: that   *)
(* is a new change with an entry of its own, and can be undone in turn.    *)
(* Outside writes without an entry, as old code does. A change that        *)
(* arrives from another device brings its entry with it, which can be      *)
(* older than entries that are here already.                               *)
(*                                                                         *)
(* A person first looks at what an undo will do (Show) and presses later   *)
(* (Press). Anything can happen in between. A crash forgets what is on the *)
(* screen and nothing else.                                                *)
(*                                                                         *)
(* landed is a ghost: every write in the order it happened, whoever made   *)
(* it. The program sees only db and entries.                               *)
(*                                                                         *)
(* After two undos on a record both can be put back, the last one first:   *)
(* what was undone since and put back has changed nothing (CheckNothing).  *)
(* History.two-undos.cfg has five entries for that.                        *)
(*                                                                         *)
(* The eight Check constants switch the guards off. The broken             *)
(* configurations use them to show that each is needed.                    *)
(* Not covered: a write without an entry on a record that two devices also *)
(* changed at once. When it happens to leave the very value an undoable    *)
(* change left, the program cannot see it. History.cfg has other devices,  *)
(* History.outside.cfg has writes without an entry. History.five.cfg has   *)
(* one more change and only one other device: when a value arrives between *)
(* two changes of ours, and is what the first of them had written too, that*)
(* takes five.                                                             *)
(***************************************************************************)
EXTENDS Integers, Sequences, FiniteSets

CONSTANTS MaxEntries, MaxOutside, MaxArrive, CheckTogether, CheckCurrent, CheckLater, CheckOwn, CheckLinks, CheckShown, CheckSince, CheckNothing

Recs == {"a", "t"}
None == 0
Vals == {None, 1, 2}
Other == 0          \* the id of a write that has no entry

VARIABLES
    db,        \* record -> value, None when it does not exist
    entries,   \* set of [id, at, change, undoes, puts]
    clock,     \* the time of the last entry made here
    unlogged,  \* a write whose entry is not stored yet, only without CheckTogether
    shown,     \* what the open drawer says will be undone, {} when none is open
    landed,    \* ghost: sequence of [id, change, at, left, away]
    taken      \* ghost: ids of the changes that are not in force

vars == <<db, entries, clock, unlogged, shown, landed, taken>>

NoChange == <<>>
Change == [Recs -> {NoChange} \cup (Vals \X Vals)]
Touches(e, r) == e.change[r] # NoChange
Before(e, r) == e.change[r][1]
After(e, r) == e.change[r][2]

Init ==
    /\ db = [r \in Recs |-> None]
    /\ entries = {}
    /\ clock = 0
    /\ unlogged = {}
    /\ shown = {}
    /\ landed = <<>>
    /\ taken = {}

----
\* What the program works out from the entries.

Entry(id) == CHOOSE e \in entries : e.id = id
\* An undo is an entry that names others and does not put them back. Everything else is a change.
IsUndo(e) == e.undoes # {} /\ ~e.puts
Undone == UNION {e.undoes : e \in {x \in entries : IsUndo(x)}}
PutBack == UNION {e.undoes : e \in {x \in entries : x.puts}}
InForce == {e \in entries : ~IsUndo(e) /\ e.id \notin Undone}
LaterThan(e, f) == e.at > f.at \/ (e.at = f.at /\ e.id > f.id)
Newest(S) == CHOOSE e \in S : \A f \in S \ {e} : LaterThan(e, f)
Oldest(S) == CHOOSE e \in S : \A f \in S \ {e} : LaterThan(f, e)
On(S, r) == {e \in S : Touches(e, r)}

\* The household after taking back S, newest first.
Result(S) == [r \in Recs |-> IF On(S, r) = {} THEN db[r] ELSE Before(Oldest(On(S, r)), r)]
Dangling(d) == d["t"] # None /\ d["a"] = None

RECURSIVE Close(_)
\* S and every change in force that has to go with it: later changes to the same records, and the
\* change that made a link to a record that would be gone. {} when that cannot be found.
Close(S) ==
    LET later == {e \in InForce \ S : \E s \in S, r \in Recs : Touches(s, r) /\ Touches(e, r) /\ LaterThan(e, s)}
        next == IF CheckLater THEN S \cup later ELSE S
        links == On(InForce \ next, "t")
        gone == {e \in On(InForce \ next, "a") : After(e, "a") = None}
    IN IF next # S THEN Close(next)
       ELSE IF ~CheckLinks \/ ~Dangling(Result(S)) \/ Dangling(db) THEN S
       ELSE IF gone # {} THEN Close(S \cup {Newest(gone)})
       ELSE IF links # {} THEN Close(S \cup {Newest(links)})
       ELSE {}

\* Every record is still as the newest of S left it, or as the last entry on it did. Those are the same
\* here. They are not when an undo mended a record too, which HistoryMends has: then what was undone in
\* between left it otherwise. Unbroken makes sure that nothing else did.
Current(S) == \A r \in Recs : On(S, r) # {} => db[r] \in {After(Newest(On(S, r)), r), After(Newest(On(entries, r)), r)}

\* By time, each entry on a record starts from what the one before it left. Where one does not, two
\* devices changed the record at once or something wrote without an entry, and the order in which the
\* values landed is unknown. Such a break from S on means nobody can say what the record goes back
\* to. An older break does not matter, unless the value that lost its place there is one that the
\* record has had since the oldest of S: then it may have landed in between, or last, and the record is
\* not S's to take back.
Since(S, r) == {After(e, r) : e \in {x \in On(entries, r) : ~LaterThan(Oldest(On(S, r)), x)}}
Unbroken(S) == \A r \in Recs : On(S, r) # {} => LET all == On(entries, r) IN
    \A p, q \in all :
        (/\ LaterThan(q, p)
         /\ ~(\E m \in all : LaterThan(q, m) /\ LaterThan(m, p))
         /\ After(p, r) # Before(q, r))
        => /\ LaterThan(Oldest(On(S, r)), q)
           /\ After(p, r) # db[r]
           /\ CheckSince => After(p, r) \notin Since(S, r)

----
Id == Cardinality(entries) + Cardinality(unlogged) + 1

\* What one command does: the data and its entry in one step.
Commit(change, undoes, puts, at, away) ==
    LET e == [id |-> Id, at |-> at, change |-> change, undoes |-> undoes, puts |-> puts]
    IN /\ db' = [r \in Recs |-> IF change[r] = NoChange THEN db[r] ELSE change[r][2]]
       /\ IF CheckTogether THEN entries' = entries \cup {e} /\ UNCHANGED unlogged
          ELSE unlogged' = {e} /\ UNCHANGED entries
       /\ landed' = Append(landed, [id |-> e.id, change |-> change, at |-> at, left |-> db', away |-> away])

Room == Id <= MaxEntries /\ unlogged = {}

\* One change, or two at once, that leaves no transaction without its account.
Command ==
    /\ Room
    /\ \E new \in [Recs -> Vals] :
        /\ new # db
        /\ ~Dangling(new)
        /\ Commit([r \in Recs |-> IF new[r] = db[r] THEN NoChange ELSE <<db[r], new[r]>>], {}, FALSE, clock + 2, FALSE)
    /\ clock' = clock + 2
    /\ UNCHANGED <<shown, taken>>

\* The second half of a command that does not store its entry together with the data.
Log ==
    /\ unlogged # {}
    /\ entries' = entries \cup unlogged
    /\ unlogged' = {}
    /\ UNCHANGED <<db, clock, shown, landed, taken>>

Outsiders == Cardinality({i \in DOMAIN landed : landed[i].id = Other})

Outside ==
    /\ Outsiders < MaxOutside
    /\ unlogged = {}
    /\ \E r \in Recs, v \in Vals \ {None} :
        /\ db[r] # v
        /\ ~Dangling([db EXCEPT ![r] = v])
        /\ db' = [db EXCEPT ![r] = v]
        /\ landed' = Append(landed, [id |-> Other, change |-> [x \in Recs |-> IF x = r THEN <<db[r], v>> ELSE NoChange], at |-> clock, left |-> db', away |-> FALSE])
    /\ UNCHANGED <<entries, clock, unlogged, shown, taken>>

\* Another device changed a record when it had seen the first n writes, and its change arrives now,
\* with its entry. What it had not seen are changes with an entry.
Arrive ==
    /\ Room
    /\ Cardinality({i \in DOMAIN landed : landed[i].away}) < MaxArrive
    /\ \E n \in 0..Len(landed), r \in Recs, v \in Vals \ {None} :
        LET was == IF n = 0 THEN None ELSE landed[n].left[r]
            at == IF n = 0 THEN 1 ELSE landed[n].at + 1
        IN /\ \A i \in n + 1..Len(landed) : landed[i].id # Other
           /\ was # v
           /\ ~Dangling([db EXCEPT ![r] = v])
           /\ Commit([x \in Recs |-> IF x = r THEN <<was, v>> ELSE NoChange], {}, FALSE, at, TRUE)
    /\ UNCHANGED <<clock, shown, taken>>

Plan(e) == IF IsUndo(e) THEN {e} ELSE Close({e})
CanTake(e) == IF IsUndo(e) THEN e.id \notin PutBack ELSE e \in InForce

Show(e) ==
    /\ CanTake(e)
    /\ shown' = Plan(e)
    /\ UNCHANGED <<db, entries, clock, unlogged, landed, taken>>

RECURSIVE Nothing(_, _, _)
\* To a record, e only puts something back that was there before f, and that was undone after f.
Nothing(e, f, r) ==
    /\ e.puts
    /\ \A u \in e.undoes :
        /\ LaterThan(Entry(u), f)
        /\ \A c \in Entry(u).undoes : ~Touches(Entry(c), r) \/ LaterThan(f, Entry(c)) \/ Nothing(Entry(c), f, r)

\* Something changed a record after S.
Later(S) == \E e \in InForce \ S, f \in S, r \in Recs :
    Touches(e, r) /\ Touches(f, r) /\ LaterThan(e, f) /\ ~(CheckNothing /\ Nothing(e, f, r))

Reverse(S) == [r \in Recs |->
    IF Result(S)[r] = db[r] THEN NoChange ELSE <<db[r], Result(S)[r]>>]

Press ==
    /\ shown # {}
    /\ Room
    /\ LET first == Oldest(shown)
           S == IF CheckShown THEN shown ELSE Plan(first)
           puts == IsUndo(first)
       IN /\ CanTake(first)
          /\ S # {}
          /\ CheckShown => Plan(first) = shown
          /\ CheckCurrent => Current(S)
          /\ CheckLater => ~Later(S)
          /\ CheckOwn => Unbroken(S)
          /\ Reverse(S) # [r \in Recs |-> NoChange]
          /\ CheckLinks => (Dangling(Result(S)) => Dangling(db))
          /\ Commit(Reverse(S), {e.id : e \in S}, puts, clock + 2, FALSE)
          /\ taken' = IF puts THEN taken ELSE taken \cup {e.id : e \in S}
    /\ clock' = clock + 2
    /\ shown' = {}

Crash ==
    /\ shown # {} \/ unlogged # {}
    /\ shown' = {}
    /\ unlogged' = {}
    /\ UNCHANGED <<db, entries, clock, landed, taken>>

Next == Command \/ Log \/ Outside \/ Arrive \/ Press \/ Crash \/ \E e \in entries : Show(e)

Spec == Init /\ [][Next]_vars

----
Undos == {e.id : e \in {x \in entries \cup unlogged : IsUndo(x)}}

RECURSIVE Last(_, _)
\* The value the last write in force gave a record, reading the first n writes.
Last(r, n) ==
    IF n = 0 THEN None
    ELSE IF landed[n].change[r] = NoChange \/ landed[n].id \in taken \cup Undos THEN Last(r, n - 1)
    ELSE landed[n].change[r][2]

\* The data is what the changes in force make of it. An undo took back its own changes and nothing
\* else, whether they were made here, on another device, or without an entry.
ExactlyWhatIsInForce == \A r \in Recs : db[r] = Last(r, Len(landed))

\* Every change by a command is in the history once, also after a crash.
HistoryComplete ==
    unlogged = {} => {landed[i].id : i \in DOMAIN landed} \ {Other} = {e.id : e \in entries}

\* What the history says is undone is what has been taken back.
HistoryTrue == unlogged = {} => Undone = taken

\* No transaction is left without its account.
NoLooseEnds == ~Dangling(db)

\* Not true, and that is the point: History.can-put-back.broken.cfg shows that the guards leave room
\* to undo something and to put it back.
NothingPutBack == \A e \in entries : ~e.puts

\* After an undo, others on its records were only undone, and all of that was put back again.
Quiet(u) == \A e \in entries : (LaterThan(e, u) /\ \E r \in Recs : Touches(e, r) /\ Touches(u, r)) =>
    IF e.puts THEN \A v \in e.undoes : LaterThan(Entry(v), u) ELSE IsUndo(e) /\ e.id \in PutBack

\* Then it can be put back too, unless that would leave a transaction without its account.
\* History.two-undos.cfg has it: no other device, and nothing without an entry.
BothComeBack == \A u \in entries :
    (IsUndo(u) /\ u.id \notin PutBack /\ Quiet(u) /\ ~Dangling(Result({u}))) => (Current({u}) /\ ~Later({u}) /\ Unbroken({u}))

\* An undo takes back what the person was shown, all of it and nothing more.
OnlyWhatWasShown == [][taken' # taken => taken' \ taken = {e.id : e \in shown}]_vars
====
