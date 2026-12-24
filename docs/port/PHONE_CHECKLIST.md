# What to try on real phones

No test on a computer answers these. Write down the phone, its system, the day and what happened. A point
without an entry was not tried.

## 1. Does it start on an iPhone at all?

The program has 260 MB, and Safari ends a page that takes too much memory. Reports speak of about 300 MB for one
page ([WebKit bug 269777](https://bugs.webkit.org/show_bug.cgi?id=269777)), and Safari doesn't say what the
limit of a phone is. In Chromium on a computer the page needs about 1.3 GB at its highest
([OFFLINE.md](OFFLINE.md)). So this comes before everything else. Try it on the oldest iPhone that has to work.

1. Open the address of a release in Safari, not of a preview: a preview stores nothing.
2. Home shows its figures. Note how many seconds that took.
3. Leave the page open for a minute, open three other pages from the menu, and come back. The page must not
   load itself again, and Safari must not say that a problem occurred.
4. Close Safari, switch on flight mode, and open the address again. Home shows its figures again.
5. Put CashFlux on the home screen, start it there once with a network, and repeat 4 from the icon.
6. Enter a payment, wait ten seconds, close the app and open it again. The payment is there.

| Phone and system | Day | 2 | 3 | 4 | 5 | 6 |
| --- | --- | --- | --- | --- | --- | --- |
| not tried yet | | | | | | |

If it does not start, everything else on this list has to wait: the program must become smaller first.

## 2. The same on an Android phone with little memory

Steps 1 to 6 in Chrome, on a phone with 4 GB or less.

| Phone and system | Day | 2 | 3 | 4 | 5 | 6 |
| --- | --- | --- | --- | --- | --- | --- |
| not tried yet | | | | | | |

## 3. Each page with a finger and a screen reader

A machine cannot do this. The issue of a page may close when its automatic checks are good and its steps are in this table;
the owner decided that on 23 December 2026. A person then goes through all 35 pages before release, and
[#797](https://github.com/monstercameron/CashFlux/issues/797) stays open until that is done. Until a line has a day in its last column,
nobody has tried that page with a screen reader. Use NVDA on Windows, VoiceOver on an iPhone and
TalkBack on Android. Everywhere: the title is read first, every button says what it does, and a sheet that
closes leads back to where it was opened.

| Page | What to try | Phone, system and day |
| --- | --- | --- |
| Help (#449) | Search for "passcode": the number of answers is said. Open an answer: it is said to be open, and its text comes next. Open a topic and go back. | not tried yet |
| About (#453) | Open `/privacy`: the headings come in order, privacy first. Open the license and close it. Follow the link to the backup and come back. | not tried yet |
| Net worth (#371) | Hear the answer and the reasons in order. Open a reason, then an account in it, and go back twice. Choose another time: the new answer is said once. | not tried yet |
| Health (#377) | Hear the score and its parts. Open a part and go back. Move the slider that tries a change: the new score is said. | not tried yet |
| To-do (#383) | Add a to-do, tick it and take it back: each time what happened is said. Move one to another day on the board and in the calendar. | not tried yet |
| Home (#299) | Hear the answer and what needs a look. Open "How it adds up" and go back. Tick a to-do. Arrange the tiles: move one down and make it wider, each time its new place is said. | not tried yet |
| Transactions (#305) | Add a payment. Select three and change their category: the number is said first, and what happened after. File one in the review: the next one is read. Swipe through a long list without losing the place. | not tried yet |
| Accounts (#311) | Hear what is owned and what is owed. Move money between two accounts. Match a statement: ticking a line says what is still missing. | not tried yet |
| Bills & recurring (#317) | Hear the days in order, each with what it leaves. Mark a bill as paid and take it back. Move a bill to another day. Open the calendar and go from day to day. | not tried yet |
| Budgets (#323) | Hear what is left in a budget. Move money from one to another. Finish a month. Open the whole year: a cell is read with its budget and its month. | not tried yet |
| Goals (#329) | Set aside this month's amounts. Move the day of a goal: the new amount a month is said. Pause a goal and hear what that costs. Change the order. | not tried yet |
| Debt (#335) | Move the slider for paying more: the new end and the interest saved are said, not every step in between. Choose another order of the debts. | not tried yet |
| Loans (#477) | Open a loan, move its slider and hear the new end. Open a year to its months. | not tried yet |
| Cards (#471) | Hear that this is no score of a credit bureau. Open a card and hear which payment reaches the target. | not tried yet |
| Allocate (#341) | Type an amount and hear how it is shared out. Leave a place out and bring it back. Open a place: the reasons are read before the button. | not tried yet |
| Plan (#347) | Go through all views. Try a purchase and hear the answer. In Retirement, change a number and hear the new year. | not tried yet |
| Events (#353) | Add an event with two days. The number of payments it finds is said before they are added. | not tried yet |
| Reports (#359) | Choose another month and hear the new answer once. Follow one stream of the picture down and back. Open the table: a cell is read with its line and column. | not tried yet |
| Investments (#365) | Open a holding. Sell a part of it and take that back. Go through the prices one after the other. | not tried yet |
| Notifications (#389) | Hear why an alert is there. Put one off and dismiss one: the next one gets the focus, and Undo can be reached. | not tried yet |
| Assistant (#395) | Ask something. That it works is said once, and then the answer. Hear a proposal in full before the button that carries it out. | not tried yet |
| Fix my finances (#401) | Answer a question and hear the next one. Take an answer back. Open a step and follow its link. | not tried yet |
| Studio (#407) | Add a tile. When a choice changes the preview, its new figure is said. | not tried yet |
| Household (#413) | Split a cost: the sum of the shares is said while they are typed. Settle up. | not tried yet |
| Categories (#419) | Open and close a category: how many it holds is said. Merge two: what happens to their payments is read first. | not tried yet |
| Rules (#425) | Write a rule: how many payments it fits is said after a pause, not at each letter. Change the order of two rules. | not tried yet |
| Files (#431) | Add a photo from the camera. Attach it to a payment. Hear how much space is used. | not tried yet |
| Activity (#437) | Open a change: before and after can be told apart by ear. Undo it. | not tried yet |
| Settings (#443) | Find a setting by searching. Turn a switch: its new state is said. Choose a color: whether it can be read is said. | not tried yet |
| Admin (#459) | Search for a user. Without the right to look, the page says so and offers no figures. | not tried yet |
| Setup (#465) | Go through all steps, and skip two. Each step says its number. | not tried yet |
| Documents (#483) | Choose a file. Answer the questions about its lines: the next one gets the focus. Before anything is sent, it is said what leaves the phone and to whom. | not tried yet |
| Duplicates (#489) | Merge two entries with the buttons, and two with a swipe. Hear what each entry says and where they differ. | not tried yet |
| Plans (#493) | Compare the two plans: each price is read with its plan. | not tried yet |
| Custom pages (#499) | Open a page. Move a tile and make it wider, as on Home. | not tried yet |
