---- MODULE DebtUndo ----
(***************************************************************************)
(* Undoing the conversion of a debt that stored what is owed as a          *)
(* positive number (debts_undo.go in internal/kernel/accounts, and         *)
(* debts.go in internal/routines). DebtSign.tla has the conversion itself. *)
(*                                                                         *)
(* The app converts such a debt by itself, and looks again after every     *)
(* change. A person can undo it, put it back, or ask for it. Entries are   *)
(* booked in between, each in the sign that the debt has then, and those   *)
(* with the old sign are converted later.                                  *)
(*                                                                         *)
(* RespectUndo keeps the app from converting again what was undone.        *)
(* CheckLater refuses an Undo while an entry from after the conversion is  *)
(* there: it would stay with the new sign on a debt with the old one.      *)
(***************************************************************************)
CONSTANTS RespectUndo, CheckLater

VARIABLES
    sign,     \* of the debt: "old" while what is owed is positive, then "new"
    undone,   \* the last conversion was undone and not put back
    booked,   \* the signs of the entries that came after the first conversion
    overruled \* ghost: the app did again what somebody had undone

vars == <<sign, undone, booked, overruled>>

Init ==
    /\ sign = "old"
    /\ undone = FALSE
    /\ booked = {}
    /\ overruled = FALSE

\* A conversion turns every entry with the old sign, also those that came later.
Converted == {"new" : s \in booked}

AppConverts ==
    /\ sign = "old" \/ "old" \in booked
    /\ RespectUndo => ~undone
    /\ sign' = "new"
    /\ booked' = Converted
    /\ overruled' = (overruled \/ undone)
    /\ UNCHANGED undone

PersonConverts ==
    /\ sign = "old"
    /\ sign' = "new"
    /\ undone' = FALSE
    /\ booked' = Converted
    /\ UNCHANGED overruled

Undo ==
    /\ sign = "new"
    /\ CheckLater => "new" \notin booked
    /\ sign' = "old"
    /\ undone' = TRUE
    /\ UNCHANGED <<booked, overruled>>

\* Entries that were booked while it was undone keep the old sign, and the app converts them next.
PutBack ==
    /\ sign = "old"
    /\ undone
    /\ sign' = "new"
    /\ undone' = FALSE
    /\ UNCHANGED <<booked, overruled>>

Book ==
    /\ booked' = booked \cup {sign}
    /\ UNCHANGED <<sign, undone, overruled>>

Remove ==
    /\ \E s \in booked : booked' = booked \ {s}
    /\ UNCHANGED <<sign, undone, overruled>>

Next == AppConverts \/ PersonConverts \/ Undo \/ PutBack \/ Book \/ Remove

Spec == Init /\ [][Next]_vars /\ WF_vars(AppConverts)

----
StaysUndone == ~overruled

\* No entry counts the wrong way round for good: on a debt with the old sign there is none with the new one.
OneSign == (sign = "old") => ("new" \notin booked)

\* No debt is stuck: it is converted, or somebody wanted it as it is.
Converts == []<>((sign = "new" /\ "old" \notin booked) \/ undone)
====
