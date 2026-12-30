------------------------------- MODULE Alerts -------------------------------
(* The life of an alert: internal/notifyfeed.Reconcile and the commands of     *)
(* internal/kernel/notifications.                                              *)
(*                                                                             *)
(* Something in the household's data holds for a while: a budget is over its   *)
(* limit, a bill is due. A check looks at the data now and then, raises an     *)
(* alert for what holds and takes away what no longer does. In between, the    *)
(* person dismisses alerts and changes their mind. "delivered" is the stored   *)
(* list of what was raised already, and "answers" the stored list of what was  *)
(* dismissed. Each finding has a figure: its amount and its due date. "refused",*)
(* "told" and "held" are only here to say what must be true.                   *)
(*                                                                             *)
(* When a finding ends and comes back with the figure it had, as an Undo does  *)
(* it, a dismissed alert stays away. With another figure it is a new alert.    *)
EXTENDS Naturals, Sequences, FiniteSets

CONSTANTS
    Findings,    \* the things that can be worth an alert
    Figures,     \* what a finding can be about
    MaxChanges,  \* how often the data changes, to keep the model finite
    LogCheck,    \* a check skips what was raised already
    LogForgets,  \* a check forgets what no longer holds
    LogDismissal, \* a dismissal is written down even if no check has seen the alert
    LogAnswers,  \* a dismissal is remembered after the finding has ended
    LogFigure    \* ... and counts only for the figure it was about

VARIABLES
    holds,      \* the findings that are true of the data now
    feed,       \* the alerts, newest first, at most one for each finding
    delivered,  \* the stored list of findings that were raised
    figure,     \* the figure each finding has now, or had when it ended
    answers,    \* the stored list of findings that were dismissed
    about,      \* the stored figure of each alert and each dismissed one
    refused,    \* dismissed, and since then only away and back with the same figure
    told,       \* raised since the finding last came back with another figure
    held,       \* what counts as true until the next check: what was so at the last one, and what
                \* the person put back in the list since
    fresh,      \* TRUE right after a check, before anything else happens
    changes

vars == <<holds, feed, delivered, figure, answers, about, refused, told, held, fresh, changes>>

Standing == {feed[i] : i \in 1..Len(feed)}

(* Alerts of an older version stand in the feed without being in the list. *)
Init ==
    /\ holds \in SUBSET Findings
    /\ feed \in {<<>>} \cup {<<f>> : f \in Findings}
    /\ delivered = {}
    /\ figure = [f \in Findings |-> CHOOSE x \in Figures : TRUE]
    /\ about = figure
    /\ answers = {}
    /\ refused = {}
    /\ told = Standing
    /\ held = Standing
    /\ fresh = FALSE
    /\ changes = 0

(* A finding begins with any figure, gets another one, or ends. *)
Change(f) ==
    /\ changes < MaxChanges
    /\ \/ /\ holds' = holds \ {f}
          /\ f \in holds
          /\ UNCHANGED figure
       \/ /\ holds' = holds \cup {f}
          /\ \E x \in Figures :
                /\ f \in holds => x /= figure[f]
                /\ figure' = [figure EXCEPT ![f] = x]
    /\ changes' = changes + 1
    /\ fresh' = FALSE
    /\ UNCHANGED <<feed, delivered, answers, about, refused, told, held>>

(* What is no news: true all along, or away and back with its figure. *)
Same(f) == f \notin holds \/ f \in held \/ figure[f] = about[f]

RECURSIVE Prepend(_, _)
Prepend(set, seq) ==
    IF set = {} THEN seq
    ELSE LET f == CHOOSE x \in set : TRUE IN Prepend(set \ {f}, <<f>> \o seq)

Check ==
    LET kept   == SelectSeq(feed, LAMBDA f : f \in holds)
        there  == {kept[i] : i \in 1..Len(kept)}
        known  == (IF LogForgets THEN delivered \cap holds ELSE delivered) \cup there
        away   == {f \in answers \cap (holds \ known) :
                     LogAnswers /\ (LogFigure => figure[f] = about[f])}
        raised == {f \in holds : f \notin there /\ (LogCheck => f \notin known \cup away)}
    IN  /\ feed' = Prepend(raised, kept)
        /\ delivered' = known \cup raised \cup away
        /\ answers' = answers \ (Standing \cup raised)
        /\ about' = [f \in Findings |-> IF f \in holds THEN figure[f] ELSE about[f]]
        /\ refused' = {f \in refused : Same(f)}
        /\ told' = {f \in told : Same(f)} \cup raised
        /\ held' = holds
        /\ fresh' = TRUE
        /\ UNCHANGED <<holds, figure, changes>>

Dismiss(f) ==
    /\ f \in Standing
    /\ feed' = SelectSeq(feed, LAMBDA g : g /= f)
    /\ delivered' = IF LogDismissal THEN delivered \cup {f} ELSE delivered
    /\ answers' = answers \cup {f}
    /\ refused' = refused \cup {f}
    /\ fresh' = FALSE
    /\ UNCHANGED <<holds, figure, about, told, held, changes>>

(* Undoing a dismissal, however much later. *)
Restore(f) ==
    /\ f \in refused
    /\ feed' = IF f \in Standing THEN feed ELSE <<f>> \o feed
    /\ refused' = refused \ {f}
    /\ fresh' = FALSE
    /\ held' = held \cup {f}
    /\ UNCHANGED <<holds, delivered, figure, answers, about, told, changes>>

Next == Check \/ \E f \in Findings : Change(f) \/ Dismiss(f) \/ Restore(f)

Spec == Init /\ [][Next]_vars

-----------------------------------------------------------------------------
TypeOK ==
    /\ holds \subseteq Findings
    /\ Standing \subseteq Findings
    /\ delivered \subseteq Findings
    /\ answers \subseteq Findings
    /\ figure \in [Findings -> Figures]
    /\ about \in [Findings -> Figures]

(* The same thing never stands twice. *)
NoDuplicates == Cardinality(Standing) = Len(feed)

(* What the person dismissed stays away while it is so, and when it comes back the same. *)
DismissedStaysAway == refused \cap Standing = {}

(* After a check, exactly what holds and was not dismissed stands. *)
CheckIsComplete == fresh => Standing = holds \ refused

(* Whatever holds has been told since it last began as something new. *)
NothingGoesUntold == fresh => holds \subseteq told
=============================================================================
