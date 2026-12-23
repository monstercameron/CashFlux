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

The issue of a page is closed without this, because nobody can do it on a computer. Use VoiceOver on an iPhone or
TalkBack on Android. Everywhere: the title is read first, every button says what it does, and a sheet that
closes leads back to where it was opened.

| Page | What to try | Phone, system and day |
| --- | --- | --- |
| Help (#449) | Search for "passcode": the number of answers is said. Open an answer: it is said to be open, and its text comes next. Open a topic and go back. | not tried yet |
| About (#453) | Open `/privacy`: the headings come in order, privacy first. Open the license and close it. Follow the link to the backup and come back. | not tried yet |
| Net worth (#371) | Hear the answer and the reasons in order. Open a reason, then an account in it, and go back twice. Choose another time: the new answer is said once. | not tried yet |
| Health (#377) | Hear the score and its parts. Open a part and go back. Move the slider that tries a change: the new score is said. | not tried yet |
| To-do (#383) | Add a to-do, tick it and take it back: each time what happened is said. Move one to another day on the board and in the calendar. | not tried yet |
