# To-do

Baseline: [pages/todo.md](../pages/todo.md). Issues: #383 (page), #384 (phone).

## 1. Question and kind

**Is anything late, and what is next?** A **register**. On an ordinary day a person ticks something off, or notes something before they forget it. On a bad day ten things are late, and they want the pile under control with a few presses. So the list is grouped by when things are due, a new to-do is one line of text, and a late pile moves in one press.

Every week: tick, add, move to another day. A few times a year: checklists, saved views, own order.

## 2. The answer

From `Page.Standing`, `Page.Counts` and `Page.Next` (section 9). The member in the head rules it, the filters do not. Counts are `design.Figure`: tone `Bad` when late, otherwise `Plain`. The first sentence of each state is the answer, the others are a note under it. Titles stand in the note, because one can be longer than an answer may be. "Late" is the word Home uses.

| State | Sentence |
| --- | --- |
| `Behind`, several / one | **2** to-dos are late. The oldest is Cancel the gym trial, due Dec 18. / **1** to-do is late. Cancel the gym trial was due Dec 18. |
| … and some due today | … **1** more is due today. |
| `Busy`, several / one | **3** to-dos are due today. Nothing is late. / **1** to-do is due today. Nothing is late. |
| `OnTrack`, `Next` has a day | Nothing is due today. Next is Pay the water bill, due Friday. |
| `OnTrack`, no days at all | **7** to-dos are open. None of them has a day. |
| `AllDone` | Everything on the list is done. |
| `Empty` | No answer; the empty view speaks. |

No attention entries: what needs a decision is the first group of the list, right below, and its heading has the action.

## 3. Wireframes (Monday, Dec 21)

```
PHONE, 360 px                          SELECTING                              A TO-DO (drawer from the bottom)
┌────────────────────────────────────┐ ┌────────────────────────────────────┐ ┌────────────────────────────────────┐
│ CashFlux                         🔔│ │ To-do        [Everyone ▾]  More ▾  │ │ Month-end close                    │
│ To-do        [Everyone ▾]  More ▾  │ │ …                                  │ │ Due Dec 31. 1 of 5 steps is done.  │
│ 2 to-dos are late.                 │ │ ☑ Late  2                          │ │ [Mark as done]  Edit  Move to ▾    │
│ 1 more is due today.               │ │ ☑ Cancel the gym trial             │ │ Repeats   Every month              │
│ [Add a to-do              ] [Add]  │ │   Was due Dec 18   For Alex        │ │ Reminder  3 days before            │
│ [ List │ Board │ Calendar ]        │ │ ☑ Chase the Amazon refund          │ │ For       Alex                     │
│ [Search and filter]         Select │ │   Was due Dec 19                   │ │ About     Everyday checking        │
│ Late  2          Move all to today │ │ ☐ Today  1                         │ │ Note                               │
│ ☐ Cancel the gym trial           ⋯ │ │ ☑ Pay the water bill               │ │ Statements are in the blue folder. │
│   Was due Dec 18   For Alex        │ │   Important   Every month          │ │ Steps                              │
│ ☐ Chase the Amazon refund        ⋯ │ │ ☐ Next 7 days  1                   │ │ ☑ Reconcile Everyday checking    ⋯ │
│   Was due Dec 19  Closes by itself │ │ ☐ Review waiting payments          │ │ ☐ Review waiting payments        ⋯ │
│ Today  1                           │ ├────────────────────────────────────┤ │   Due Dec 29                       │
│ ☐ Pay the water bill             ⋯ │ │ 3 selected     Select all        ✕ │ │ [Add a step              ] [Add]   │
│   Important   Every month          │ │ [Mark as done] [Move to ▾] [More ▾]│ │                             Close  │
│ Next 7 days  1                     │ └────────────────────────────────────┘ └────────────────────────────────────┘
│ ☐ Review waiting payments        ⋯ │  The bar covers the bottom bar.
│   Due Thursday                     │ BOARD, PHONE                           CALENDAR, PHONE
│   Step of Month-end close          │ [ Important 1 │ Normal 8 │ Low 2 ]     ‹  December 2026  ›
│ Later  5                           │ ☐ Pay the water bill             ⋯      S  M  T  W  T  F  S
│ …                                  │   Due today   Every month              20 21 22 23 24 25 26
│ Done  41  ▸                        │ One priority at a time;                    1        1
│ Suggested for you (2)  ▸           │ ⋯ changes it.                          Today
│ Home Transactions Add Budgets More │                                        [Add for today     ] [Add]
└────────────────────────────────────┘                                        ☐ Pay the water bill             ⋯

WIDE, from 56.25 rem
┌ rail ───┬──────────────────────────────────────────────────────────────────────────────────────────┐
│ …       │ To-do                                                        [Everyone ▾]    More ▾      │
│ To-do   │ 2 to-dos are late. 1 more is due today.                                                  │
│         │ [Call the insurer Friday                 ] [Add]      ┌ Suggested for you (2) ──────┐    │
│         │ Adds “Call the insurer”, due Friday.                  │ Update the balance of       │    │
│         │ Keep my words   More details                          │ Car loan      Add   Not now │    │
│         │ [ List │ Board │ Calendar ] [Search ] [Filters] Select└─────────────────────────────┘    │
│         │ Late  2                            Move all to today                                     │
│         │ ☐ Cancel the gym trial                             ⋯                                     │
└─────────┴──────────────────────────────────────────────────────────────────────────────────────────┘
```

**48 to 56.25 rem**: one column, with the search field on the page and drawers from the right. **From 56.25 rem**: suggestions stand open beside the list (`design.Beside`; one column when there are none), the board shows three lanes, the calendar has the list of its month beside it.

## 4. Parts

| Part | Component and options | Data | Action |
| --- | --- | --- | --- |
| Head | `design.Page` without `Main`: the add field is the main action. `Scope`: `design.MemberFilter`, from two members. `MoreFn`, with `CanEdit`: Add with details → `?open=new`, Add a checklist → `?open=checklist` | `CanEdit`, `Members` | `?member` |
| Add | `design.QuickAdd`, above `design.Load`, with `CanEdit` | `Read` | `Add` |
| View | `kit.Segmented`: List, Board, Calendar | | `?view` |
| Search, filter | `design.Filters`: Arrange by (Day, Priority, My order; list only), Priority, About (Accounts, Budgets, Goals, Payments, Nothing); saved views | `View`, `Matching`, `SavedViews`, `ActiveView`, `About` | `SaveView`, `RemoveView` |
| List | `design.Rows` with `Groups` and `Selection`; an empty group is left out. A group shows ten rows, and a button says how many more there are. Any group folds (`OnFold`) until the page is left | `Sections` | below |
| Tick | `Row.Tick` "Mark {title} as done", in Done "Reopen {title}". Through `Command.Queue`, so that quick ticks all count | `Row.Done` | `Complete`, `Reopen` |
| Title | `Row.Href` `?open=<id>` | `Row.Wording` | |
| Facts, in this order | `Row.Facts`: day, Important (`Watch`), step of, about, for, repeats, steps, closes by itself, with a note. "Was due" is `Bad`. No day in the group Today; "Due today" in other arrangements. Under a heading with the day, a late one only says Late | `Due`, `DueStatus`, `Priority`, `Parent`, `Link`, `Assignee`, `Repeat`, `Steps`, `StepsDone`, `ClosesItself`, `Notes` | |
| Row menu ⋯ | `Row.Menu`: heading Move to: Today, Tomorrow, In a week, In a month, No day. Then Edit, Go to {name} (when linked and not `Missing`), Delete. Arranged by priority and on the board, heading Priority with Important, Normal, Low (`Radio`) replaces Move to; in my order and among steps, Move to top, Move up, Move down do. A done row: Edit, Delete | | `Reschedule`, `Prioritize`, `Move(id, id of the first, previous or next row)`, `Remove` |
| Late heading | `Group.Action` "Move all to today", from two rows on | ids of the group | `Reschedule(Today, …)` |
| Done | starts `Folded`; opening sets `?done=1`. It is shortened like the other groups | `Section.Count`, `Rows` | |
| Selection bar | `design.SelectionBar`, list view only. Mark as done; Move to: as in the row, and One week later; More: heading For with Nobody in particular and the members, heading Priority, Delete | | `Complete`, `Reschedule`, `Assign`, `Prioritize`, `Remove` |
| Suggestions | `design.Rows` with one group, `Folded` below 56.25 rem; list view only; absent when there are none. Add and Not now are `Row.Actions` | `Suggestions` | Add → `AcceptSuggestion(key, kernel.NewID(), title shown)`; Not now → `DismissSuggestion` |
| Board, from 56.25 rem | three `design.Rows` side by side in a `widgets.Grid`, one for each priority. `widgets.Board` with cards to drag takes their place once a row fits on its card, [GoWebFrameWidgets#273](https://github.com/monstercameron/GoWebFrameWidgets/issues/273) | `Sections`, `Group: ByLevel` | `Prioritize`, from the row menu |
| Board, below 56.25 rem | `kit.Segmented` with counts, then `design.Rows` with the one section | same | row menu |
| Calendar | `widgets.Calendar`: `Month`, `Today`, `Value`, `OnChange`; it brings the month and its two buttons. `DayContent` draws the number of to-dos at every width: a day is too small for titles. It stands on a line of its own, because beside the day 1 and 1 read as 11, and the calendar's label "To-dos by day" explains it. `DayMetaFn` says the number as part of the day's name. Below or beside: `QuickAdd` and `design.Rows` with a heading for each day of the month that has something due, so that nobody opens the calendar on an empty day. Pressing a day shows only that day, with "Show the whole month" in its heading and where nothing is due. A new to-do goes to the chosen day, or to today | `Month`, `Days` | `Add` with `Due` |
| A to-do | `design.Drawer` with `design.Record`: `Answer` day and steps; `Main` Mark as done, or Reopen; `Actions` Edit; `More` Move to; `Sections`: `widgets.Descriptions` with what is set (About is a `kit.Link`), Note, Steps as `design.Rows` (`Plain`) with `design.QuickAdd`. A step says "Step of {title}", a link | `Open` | as in the list; `Add` with `ParentID` |
| Form | `design.Drawer`, `design.Editor`. What needs doing (text, required), Day (`DayInput`), Repeats and Remind me (`ChoiceInput`, both hidden without a day), For (`ChoiceInput`, from two members), Priority and About (`ChoiceInput`), Which one (`PickInput`, hidden for Nothing), Note (`TextInput`, textarea) | `Open`, `Targets` | `Add`, `Edit`, `Remove` |
| Checklists | drawer `?open=checklist`: `kit.RadioGroup` (`RadioCards`, the only layout that shows a description) of five, each with "5 steps, done by Jan 31" as `Description`; the steps of the chosen one with their days; button "Add checklist" | `Checklists` | `AddChecklist` |

**Links**: `/accounts?open=<id>`, `/budgets?open=<id>`, `/goals?open=<id>`, `/transactions?open=<id>` for a payment, and the review inbox at the address Transactions gives it.

**Focus**: ticking, moving or deleting a row gives focus to the same control of the next row, else of the previous one, else to the group's heading. After Move up and Move down it stays on that row's ⋯. A closed drawer gives it back to the row.

## 5. States

- **Loading**: eight lines; no add field until `CanEdit` is known. **Failed**: `design.Load`; the add field stays once shown. Suggestions fail on their own.
- **Empty**: the add field, then `EmptyOpts` with "Add a checklist". Suggestions still show.
- **Nothing matches**: says so, with "Clear filters". With a search also "Add “{text}” as a to-do", which adds it at once.
- **All done**: the answer says it; the list is the heading Done, folded. Board and calendar show open to-dos only.
- **View-only**: no add field, ticks, Select or Delete; ⋯ has only "Go to {name}" and is left out without it. Titles open the drawer, which has only Close. Views can be saved.
- **Conflict**: `design.Editor`. Ticks and moves carry no stamp: the last one wins, and Undo refuses if somebody changed it since. **Gone**: `design.Gone`.
- **Partial**: a link whose record is gone reads "About something that was removed". There are no totals.

## 6. What changed

| Before | Now |
| --- | --- |
| Three figures and the share done | The sentence, and the count in each heading. "72% done" is dropped: it falls whenever somebody plans ahead |
| All, today, overdue | The groups. To-dos without a day no longer disappear. A saved view with one shows everything, late first |
| Sort: smart, due day, priority, A to Z, custom | Arrange by day, priority, my order. Smart and due day were the same to a person. A to Z is dropped: search finds a name faster. Such views open by day |
| Hide done | Done is always the last heading, folded |
| Board by status | Dropped: its columns were "open" and "done", which the tick does. The board is the place to set priorities; views saved by status open by priority |
| Pages of 10 to 100 | Dropped: each group shows ten and counts the others, which one press opens |
| Steps in the list as a tree that folds | A step with its own day stands under that day and names its parent; one without is in the parent's drawer. No indents at 360 px |
| Notes and reminder in the row; priority as the colour of the circle | "With a note"; both in the drawer. "Important" in words. Search still reads notes |
| Edit dialog with done, reopen, delete | Drawer to read and tick, form to change. Delete no longer asks: Undo |
| Dragging in custom order | Move to top, up, down in ⋯. Dragging returns with Widgets#201. On the wide board cards are dragged once Widgets#273 is there |
| Shift-click; one press takes several back | Kept: shift-click and Shift+arrows; Undo in the message |
| Reading a day out of the title (missing in the baseline) | The add field, on the device. The version that asked an AI service is dropped: the assistant adds to-dos |
| Plus on each calendar day; buttons today, in a week, none beside the date | The add field for the chosen day; "Move to" in ⋯ and in the drawer |

New: the member filter, as on Home. The link to Workflows is left out until that area has an address; then it is an entry in More. Kept: checklists, suggestions, saved views, to-dos that close by themselves (their message comes through `Notices`).

## 7. Addresses and keys

`/todo` with `member=<id>`, `view=board|calendar`, `by=priority|mine`, `q`, `priority=high|medium|low`, `about=account|budget|goal|payment|nothing`, `done=1`, `month=2026-12`, `day=2026-12-24` (the chosen day), and for one record `account`, `budget`, `goal` or `transaction` with its id. One record shows as a chip, "About {name}", which takes the way back to all. Drawers: `open=<id>`, `open=new`, `open=checklist`, `edit=<id>`, `step=<id>` (add a step to it). One is open at a time; saving closes it. Defaults are left out.

- **A new to-do starts with what the page shows**: `member`, `priority`, `day` and the record fill in the add field's draft and the form. So other pages open the form with `/todo?open=new&budget=<id>`, and may add `title` and `note`. "More details" in the add field passes on what was typed as `line`, which the form reads again.
- `/todo/list`, `/todo/board`, `/todo/calendar` lead to the new addresses, and `#<id>` becomes `open=<id>`.
- Selecting is not in the address. Leaving the page or changing the view ends it.
- `n` goes to the add field, `/` to the search (below 48 rem it opens the filters), `Esc` ends selecting or closes the top layer. In a list, arrows, Home and End move between titles, Enter opens, Space selects, Shift+arrows extends.

## 8. Copy

Keys start with `web.todo.`. Plural forms are written one / other.

| About | Key and text |
| --- | --- |
| page | `title` To-do<br>`view` View<br>`view.list` List<br>`view.board` Board<br>`view.calendar` Calendar<br>`view.saved` View saved<br>`view.forgotten` View forgotten<br>`search` Search to-dos<br>`more.details` Add with details |
| answer | `answer.late` {count} to-do is late. / {count} to-dos are late.<br>`answer.oldest` {todo} was due {day}. / The oldest is {todo}, due {day}.<br>`answer.alsoToday` {count} more is due today. / {count} more are due today.<br>`answer.today` {count} to-do is due today. / {count} to-dos are due today.<br>`answer.noneLate` Nothing is late.<br>`answer.noneToday` Nothing is due today.<br>`answer.next` Next is {todo}, due {day}.<br>`answer.open` {count} to-do is open. / {count} to-dos are open.<br>`answer.noDays` It has no day. / None of them has a day.<br>`answer.done` Everything on the list is done. |
| adding | `add` Add a to-do<br>`add.example` Call the insurer Friday<br>`add.day` Add for {day}<br>`add.step` Add a step<br>`add.reads` Adds “{title}”, due {day}.<br>`add.repeats.weekly` Adds “{title}”, due {day}, every week. (and `.daily` every day, `.biweekly` every two weeks, `.semimonthly` twice a month, `.monthly` every month, `.quarterly` every quarter, `.yearly` every year) |
| groups | `group.overdue` Late<br>`group.today` Today<br>`group.soon` Next 7 days<br>`group.later` Later<br>`group.someday` No day<br>`group.high` Important<br>`group.med` Normal<br>`group.low` Low<br>`group.open` Open<br>`group.done` Done<br>`group.allToday` Move all to today |
| filters | `by` Arrange by<br>`by.day` Day<br>`by.priority` Priority<br>`by.mine` My order<br>`about` About<br>`about.any` Any<br>`about.account` Accounts<br>`about.budget` Budgets<br>`about.goal` Goals<br>`about.payment` Payments<br>`about.nothing` Nothing<br>`level.any` Any<br>`level.high`, `level.medium`, `level.low` Important, Normal, Low<br>`matches` Show {count} to-do / Show {count} to-dos |
| facts | `fact.late` Was due {day}<br>`fact.due` Due {day}<br>`fact.important` Important<br>`fact.stepOf` Step of {title}<br>`fact.about` About {name}<br>`fact.review` About payments waiting for review<br>`fact.aboutGone` About something that was removed<br>`fact.for` For {name}<br>`fact.forGone` For someone who left<br>`fact.steps` {done} of {count} step is done / {done} of {count} steps done<br>`fact.closes` Closes by itself<br>`fact.note` With a note |
| repeats | `repeat.never` Does not repeat<br>`repeat.daily` Every day<br>`repeat.weekly` Every week<br>`repeat.biweekly` Every two weeks<br>`repeat.semimonthly` Twice a month<br>`repeat.monthly` Every month<br>`repeat.quarterly` Every quarter<br>`repeat.yearly` Every year |
| actions | `tick` Mark {title} as done<br>`untick` Reopen {title}<br>`do.done` Mark as done<br>`do.reopen` Reopen<br>`do.edit` Edit<br>`do.delete` Delete<br>`do.close` Close<br>`goTo` Go to {name}<br>`move` Move to<br>`move.today` Today<br>`move.tomorrow` Tomorrow<br>`move.week` In a week<br>`move.month` In a month<br>`move.none` No day<br>`move.push` One week later<br>`move.top` Move to top<br>`move.up` Move up<br>`move.down` Move down<br>`priority` Priority<br>`priority.high` Important<br>`priority.med` Normal<br>`priority.low` Low |
| messages | `did.done` To-do done / {count} to-dos done<br>`did.doneNext` To-do done. The next one is due {day}.<br>`did.reopened` To-do reopened<br>`did.moved` To-do moved / {count} to-dos moved<br>`did.ordered` Order changed<br>`did.assigned` To-do handed over / {count} to-dos handed over<br>`did.priority` Priority changed / Priority of {count} to-dos changed<br>`did.deleted` To-do deleted / {count} to-dos deleted, steps included<br>`did.added` To-do added<br>`did.step` Step added<br>`did.saved` To-do saved<br>`did.checklist` Checklist added with {count} step / Checklist added with {count} steps |
| form, drawer | `form.add` Add to-do<br>`form.edit` Edit to-do<br>`form.step` Add step<br>`form.save` Save to-do<br>`form.title` What needs doing<br>`form.day` Day<br>`form.dayHelp` Give it a day to repeat it or to be reminded.<br>`form.repeat` Repeats<br>`form.remind` Remind me<br>`form.for` For<br>`form.nobody` Nobody in particular<br>`form.left` Someone who left<br>`form.which` Which one<br>`form.payment` {name}, {day}, {amount}<br>`form.note` Note<br>`kind.account` An account<br>`kind.budget` A budget<br>`kind.goal` A goal<br>`kind.payment` A payment<br>`kind.review` Payments waiting for review<br>`remind.day` On the day<br>`remind.before` {count} day before / {count} days before<br>`reminder` Reminder<br>`steps` Steps |
| reading a to-do | `details` Details<br>`stepOf` Step of<br>`removed` Something that was removed<br>`closes` Closes<br>`closes.how` By itself, once it is done<br>`record.done` This is done.<br>`record.late` It was due {day}.<br>`record.due` It is due {day}.<br>`record.noDay` It has no day.<br>`record.steps` {done} of {count} step is done. / {done} of {count} steps are done. |
| board, calendar | `board.lane` Priority shown<br>`board.handle` Move {title}<br>`board.moved` {title} is now {priority}<br>`board.empty` Nothing here<br>`board.count` {priority} {count}<br>`calendar.label` To-dos by day<br>`calendar.empty` Nothing is due on this day<br>`calendar.emptyMonth` Nothing is due in this month<br>`calendar.month` Show the whole month<br>`calendar.count` {count} to-do / {count} to-dos |
| suggestions | `suggest` Suggested for you<br>`suggest.stale` Update the balance of {name}<br>`suggest.review` Review {count} waiting payment / Review {count} waiting payments<br>`suggest.over` Bring {name} back under its limit<br>`suggest.add` Add<br>`suggest.later` Not now<br>`suggest.hidden` Hidden for 30 days |
| checklists | `list.title` Add a checklist (also the entry in More)<br>`list.sum` {count} step, done by {day} / {count} steps, done by {day}<br>`list.add` Add checklist |
| nothing there | `empty.title` Keep your money chores in one place<br>`empty.text` Type the first one above, such as “Call the insurer Friday”, or start with a ready-made checklist.<br>`empty.look` Nothing is on the list yet<br>`none.title` No to-do matches<br>`none.clear` Clear filters<br>`none.add` Add “{text}” as a to-do |
| shared: `web.` | `add` Add<br>`add.plain` Keep my words<br>`add.details` More details<br>`select` Select<br>`select.count` {count} selected<br>`select.all` Select all<br>`select.group` Select all in {group}<br>`select.row` Select {name}<br>`select.stop` Stop selecting<br>`filter` Filters<br>`filter.search` Search<br>`filter.both` Search and filter<br>`filter.on` {count} filter on / {count} filters on<br>`filter.views` Saved views<br>`filter.save` Save this view<br>`filter.name` Name<br>`filter.forget` Forget this view<br>`filter.saved` View saved<br>`filter.forgotten` View forgotten |

Checklists, their steps and to-dos the app made come with a `TitleKey`; that wording stays in `internal/i18n`.

## 9. Missing

**9a. Shared parts.** The shapes are in [KIT.md](../KIT.md). This page is the first to use three of them, so this is how they behave everywhere: Transactions, Bills & recurring and Notifications do the same.

*Rows and selecting.* **A tick or nothing at the left, a title that opens the record, a ⋯ with the rest.** No swipes and no long press: both are invisible, and a swipe collides with the phone's own Back.

- "Select" starts a mode, as does Space on a title. The place at the left then holds the selection box and the whole row toggles it; ticks, links and ⋯ rest. The box in a group's heading takes the group, half ticked when only some are chosen. Shift+click and Shift+arrows take a range.
- The bar is fixed at the bottom edge below 48 rem, in place of the bottom bar; above that it sticks to the bottom of the list. It announces the number politely, offers "Select all", at most two actions and "More". Its buttons are disabled at 0.
- "All" is every record that matches the filter, shown or not. A record that no longer matches leaves the selection.
- A command that succeeds ends the mode and its message with Undo takes the place of the bar; one that fails keeps the selection. Escape or ✕ ends it, and the focus returns to where it began.
- A wide `DataTable` always has its boxes (`Selection: SelectMultiple`, no `Actions` of its own), and the same bar appears with the first one. For that, `Selection` has to hand out its `*rx.Signal[[]string]` for `DataTableOpts.Selected`: `func (s *Selection) Signal() *rx.Signal[[]string]`.

*Quick add.* A field, a primary "Add", and while something is typed one line that says what will be added, with "Keep my words" (add it as typed) and "More details" (the full form). Nothing is read in silence. Enter adds, empties the field and leaves the caret there, so several can follow; a failure keeps the text and shows why below it. Each line gets its own id. `n` leads to it. On a phone the line below the field stays above the keyboard. Only for records that one line can describe; a page that has it needs no main button.

*Filters.* Changes apply at once, and the drawer's last button shows `Matches` and closes it. The search field stands on the page from 48 rem and is the drawer's first field below it, unless `KeepSearch` (Transactions). Filters that are on show as removable `kit.Chip`s under the button.

Still to do for the coordinator: `Selection.Signal`; the old address `/todo#<id>`.

**9b. `tasks.API`**

```go
Read(ctx context.Context, line string) (Reading, error) // duedate.Parse for the household's today
RescheduleTo(ctx context.Context, day time.Time, ids ...string) (Outcome, error) // later: "Pick a day" in Move to
type Reading struct { Fields Fields; Matched string }
type Section struct { Key string; Count int; Rows []Row } // overdue today soon later someday | high medium low | open; then done
type Parent struct { ID string; Wording } // Row gains Parent *Parent
// Page gains Sections []Section; Next *Row; About *Link (the record LinkID names); WeekStart time.Weekday
// View gains MemberID string (that member's and nobody's, also in Counts, Standing and Next); Done int (how many finished ones to return)
// Details gains Row Row; StepRows []Row (in the household's own order). Outcome gains Next time.Time, when one task was completed
const ( ByDay Group = "day"; InOrder Group = "order" ) // Group now also arranges the list
```

`Sections` are flat. By day and by priority, a step with a day has its own row; one without is shown only when its parent is not listed (done or filtered out) or a search finds it. `InOrder` has top-level tasks only. `soon` is tomorrow to seven days ahead, `Next` the open task due first. Done is newest first, which needs the day a task was finished; until then by due day. Saved views are translated as in section 6. With the old screen go `Lens`, `HideDone`, `Page`, `PageSize`, `Collapsed`, `Rows`, `Columns`, `ByTitle`, `ByStatus` and `RemovalSize`.

Decided with the coordinator: when a repeating to-do is done very late, `Complete` skips to the first day of its rhythm that is not past.

**9c. Widgets**: [#205](https://github.com/monstercameron/GoWebFrameWidgets/issues/205) FilterBar folded, [#206](https://github.com/monstercameron/GoWebFrameWidgets/issues/206) SelectionBar, [#207](https://github.com/monstercameron/GoWebFrameWidgets/issues/207) Board with one lane at a time. [#214](https://github.com/monstercameron/GoWebFrameWidgets/issues/214) Calendar with days that follow the data, [#215](https://github.com/monstercameron/GoWebFrameWidgets/issues/215) its plural forms and first day of the week, [#227](https://github.com/monstercameron/GoWebFrameWidgets/issues/227) descriptions in every RadioGroup layout. Already open: #201 reordering without dragging, #202 a record's title as a link.
