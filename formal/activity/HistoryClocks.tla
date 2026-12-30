---- MODULE HistoryClocks ----
(***************************************************************************)
(* Undoing from the message right after a change (Undo and touchedSince in *)
(* internal/kernel/undo.go), and the order in which an undo from the list  *)
(* finds the entries (Tx.after in internal/kernel/order.go), when the      *)
(* clocks of two devices differ.                                           *)
(* HistoryDevices.tla says that both devices come to the same history, and *)
(* History.tla what an undo from the list does.                            *)
(*                                                                         *)
(* An entry has the time of the device that made it. Device 2's clock is   *)
(* Ahead, so what comes from it can be later than what device 1 does next. *)
(* By the times alone, it then looks as if somebody had changed the record *)
(* after device 1 did, and its message could not undo anything (Ahead      *)
(* stands for any reason: this device's clock that was set back gives      *)
(* entries like that too). And an undo from the list, which goes by the    *)
(* times, could not say what the record goes back to.                      *)
(*                                                                         *)
(* So an entry is always later than those on the same record that its      *)
(* device knows (CheckAfter). Earlier versions of the app did not do that, *)
(* and their entries are still there. HistoryClocks.earlier.cfg has them.  *)
(*                                                                         *)
(* With those, the entries say more than the times. Each one says what the *)
(* record was before and after it. Whatever came after the message began   *)
(* with the record as it is now, and left it like that, or the undo stops  *)
(* because the record is different. When none of the later entries began   *)
(* with it, or the last of them left something else, they were all there   *)
(* before.                                                                 *)
(*                                                                         *)
(* One record is enough. A device changes it only when it has heard        *)
(* everything: that two devices change it at once is a question that       *)
(* SyncMerge.tla covers. The number of an entry is the order in which they *)
(* were made, which the program does not know. It sees at.                 *)
(*                                                                         *)
(* Not covered: what an earlier version on a device with a clock that is   *)
(* behind did after the message, there and back, looks older than the      *)
(* message. The record is as the message left it then, and the undo goes   *)
(* through.                                                                *)
(***************************************************************************)
EXTENDS Integers, FiniteSets

CONSTANTS MaxEntries, Vals, Ahead, CheckAfter, CheckLater, CheckBegan, CheckLeft

Devices == {1, 2}

VARIABLES
    entries,  \* set of [id, by, at, before, after, undoes, puts, knew], undoes is 0 for a change
    here,     \* device -> ids of the entries it has
    value,    \* device -> the record
    message,  \* device -> the entry that its message can undo, 0 without one
    wrote     \* the devices that did something the other has not heard of

vars == <<entries, here, value, message, wrote>>

Init ==
    /\ entries = {}
    /\ here = [d \in Devices |-> {}]
    /\ value = [d \in Devices |-> CHOOSE v \in Vals : TRUE]
    /\ message = [d \in Devices |-> 0]
    /\ wrote = {}

Entry(id) == CHOOSE e \in entries : e.id = id
On(d) == {e \in entries : e.id \in here[d]}
IsUndo(e) == e.undoes # 0 /\ ~e.puts
Undone(d, id) == \E e \in On(d) : e.undoes = id
InForce(d) == {e \in On(d) : ~IsUndo(e) /\ ~Undone(d, e.id)}
LaterThan(e, f) == e.at > f.at \/ (e.at = f.at /\ e.id > f.id)
Newest(S) == CHOOSE e \in S : \A f \in S \ {e} : LaterThan(e, f)

\* Whether something may have come after the message, as the program works it out.
TouchedSince(d) ==
    LET others == {e \in On(d) : LaterThan(e, Entry(message[d]))}
    IN /\ others # {}
       /\ CheckBegan => \E e \in others : e.before = value[d]
       /\ CheckLeft => Newest(others).after = value[d]

Standing(d) == message[d] # 0 /\ ~Undone(d, message[d]) /\ value[d] = Entry(message[d]).after
Allowed(d) ==
    /\ Standing(d)
    /\ CheckLater => ~(TouchedSince(d) /\ \E e \in InForce(d) : e.id # message[d] /\ LaterThan(e, Entry(message[d])))

\* The time of the next entry of a device: that of its clock, or just after the newest one it knows.
Stamp(d, id) ==
    LET clock == id + (IF d = 2 THEN Ahead ELSE 0)
        known == {e.at : e \in On(d)}
        after == IF known = {} THEN 0 ELSE 1 + CHOOSE t \in known : \A u \in known : u <= t
    IN IF CheckAfter /\ after > clock THEN after ELSE clock

Write(d, new, undoes, puts) ==
    LET id == Cardinality(entries) + 1
    IN /\ id <= MaxEntries
       /\ wrote \subseteq {d}
       /\ entries' = entries \cup {[id |-> id, by |-> d, at |-> Stamp(d, id),
                                    before |-> value[d], after |-> new, undoes |-> undoes, puts |-> puts, knew |-> here[d]]}
       /\ here' = [here EXCEPT ![d] = @ \cup {id}]
       /\ value' = [value EXCEPT ![d] = new]
       /\ message' = [message EXCEPT ![d] = id]
       /\ wrote' = {d}

Change(d) == \E v \in Vals \ {value[d]} : Write(d, v, 0, FALSE)
Undo(d) == Allowed(d) /\ LET e == Entry(message[d]) IN Write(d, e.before, e.id, IsUndo(e))
Sync ==
    /\ wrote # {}
    /\ LET d == CHOOSE x \in wrote : TRUE
       IN here' = [x \in Devices |-> here[d]] /\ value' = [x \in Devices |-> value[d]]
    /\ wrote' = {}
    /\ UNCHANGED <<entries, message>>

Next == Sync \/ \E d \in Devices : Change(d) \/ Undo(d)
Spec == Init /\ [][Next]_vars

----
\* What is in force here and came after the message, whatever its time says.
Since(d) == {e \in InForce(d) : e.id # message[d] /\ e.id \notin Entry(message[d]).knew}

\* A message never takes back what somebody did after it (#594). Without CheckAfter that is only true of
\* device 1: device 2 sees a clock that is behind its own.
NothingElse == \A d \in Devices : Allowed(d) /\ (CheckAfter \/ d = 1) => Since(d) = {}

\* The times say in which order the changes were made. By that order an undo from the list takes along what
\* came after a change, and knows what the record goes back to.
InOrder == \A d \in Devices : \A e, f \in On(d) : e.id > f.id => LaterThan(e, f)

\* A message can be undone, and that undone in turn, as long as nothing came after it, whatever the clocks
\* say. The only exception is that the other device had changed the record from what it is now and back to
\* it: then the entries fit both ways, and the undo is refused.
UndoIsThere == \A d \in Devices :
    /\ Standing(d)
    /\ here[d] \subseteq Entry(message[d]).knew \cup {message[d]}
    /\ ~\E e, f \in On(d) : e.by # d /\ f.by # d /\ e.before = value[d] /\ f.after = value[d]
    => Allowed(d)
====
