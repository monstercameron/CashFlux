------------------------------- MODULE Alerts -------------------------------
(* The life of an alert: internal/notifyfeed.Reconcile and the commands of     *)
(* internal/kernel/notifications.                                              *)
(*                                                                             *)
(* Something in the household's data holds for a while: a budget is over its   *)
(* limit, a bill is due. A check looks at the data now and then, raises an     *)
(* alert for what holds and takes away what no longer does. In between, the    *)
(* person dismisses alerts and changes their mind. "delivered" is the stored   *)
(* list of what was raised already. "refused" and "told" are only here to say  *)
(* what must be true.                                                          *)
EXTENDS Naturals, Sequences, FiniteSets

CONSTANTS
    Findings,    \* the things that can be worth an alert
    MaxChanges,  \* how often the data changes, to keep the model finite
    LogCheck,    \* a check skips what was raised already
    LogForgets,  \* a check forgets what no longer holds
    LogDismissal \* a dismissal is written down even if no check has seen the alert

VARIABLES
    holds,      \* the findings that are true of the data now
    feed,       \* the alerts, newest first, at most one for each finding
    delivered,  \* the stored list of findings that were raised
    refused,    \* dismissed, and still true at every check since
    told,       \* raised since the finding last stopped being true at a check
    fresh,      \* TRUE right after a check, before anything else happens
    changes

vars == <<holds, feed, delivered, refused, told, fresh, changes>>

Standing == {feed[i] : i \in 1..Len(feed)}

(* Alerts of an older version stand in the feed without being in the list. *)
Init ==
    /\ holds \in SUBSET Findings
    /\ feed \in {<<>>} \cup {<<f>> : f \in Findings}
    /\ delivered = {}
    /\ refused = {}
    /\ told = Standing
    /\ fresh = FALSE
    /\ changes = 0

Change(f) ==
    /\ changes < MaxChanges
    /\ holds' = IF f \in holds THEN holds \ {f} ELSE holds \cup {f}
    /\ changes' = changes + 1
    /\ fresh' = FALSE
    /\ UNCHANGED <<feed, delivered, refused, told>>

RECURSIVE Prepend(_, _)
Prepend(set, seq) ==
    IF set = {} THEN seq
    ELSE LET f == CHOOSE x \in set : TRUE IN Prepend(set \ {f}, <<f>> \o seq)

Check ==
    LET kept   == SelectSeq(feed, LAMBDA f : f \in holds)
        there  == {kept[i] : i \in 1..Len(kept)}
        known  == (IF LogForgets THEN delivered \cap holds ELSE delivered) \cup there
        raised == {f \in holds : f \notin there /\ (LogCheck => f \notin known)}
    IN  /\ feed' = Prepend(raised, kept)
        /\ delivered' = known \cup raised
        /\ refused' = refused \cap holds
        /\ told' = (told \cap holds) \cup raised
        /\ fresh' = TRUE
        /\ UNCHANGED <<holds, changes>>

Dismiss(f) ==
    /\ f \in Standing
    /\ feed' = SelectSeq(feed, LAMBDA g : g /= f)
    /\ delivered' = IF LogDismissal THEN delivered \cup {f} ELSE delivered
    /\ refused' = refused \cup {f}
    /\ fresh' = FALSE
    /\ UNCHANGED <<holds, told, changes>>

(* Undoing a dismissal, however much later. *)
Restore(f) ==
    /\ f \in refused
    /\ feed' = IF f \in Standing THEN feed ELSE <<f>> \o feed
    /\ refused' = refused \ {f}
    /\ fresh' = FALSE
    /\ UNCHANGED <<holds, delivered, told, changes>>

Next == Check \/ \E f \in Findings : Change(f) \/ Dismiss(f) \/ Restore(f)

Spec == Init /\ [][Next]_vars

-----------------------------------------------------------------------------
TypeOK ==
    /\ holds \subseteq Findings
    /\ Standing \subseteq Findings
    /\ delivered \subseteq Findings

(* The same thing never stands twice. *)
NoDuplicates == Cardinality(Standing) = Len(feed)

(* What the person dismissed stays away for as long as it is so. *)
DismissedStaysAway == refused \cap Standing = {}

(* After a check, exactly what holds and was not dismissed stands. *)
CheckIsComplete == fresh => Standing = holds \ refused

(* Whatever holds has been told since it last began. *)
NothingGoesUntold == fresh => holds \subseteq told
=============================================================================
