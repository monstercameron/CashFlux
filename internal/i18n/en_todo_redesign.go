// SPDX-License-Identifier: MIT

package i18n

// todoRedesignKeys holds plain-English copy for the redesigned To-do hub
// (URL-driven view tabs, job captions, StatusHero + 3-node Pipeline, and
// view-aware section headers).
var todoRedesignKeys = Catalog{
	// Tab-level one-line job captions below the sliding tab strip.
	"todoRedesign.jobList":     "Work through tasks in priority order, expand sub-tasks, or edit several at once.",
	"todoRedesign.jobBoard":    "Scan tasks grouped by status or priority and advance completed work in one click.",
	"todoRedesign.jobCalendar": "See upcoming due dates across the month and schedule new tasks directly on any day.",

	// StatusHero headlines + subtitles.
	"todoRedesign.heroOverdueTitle": "%d overdue tasks need attention",
	"todoRedesign.heroOverdueSub":   "Past-due items sit at the top so you can tackle or reschedule them first.",
	"todoRedesign.heroTodayTitle":   "%d tasks due today",
	"todoRedesign.heroTodaySub":     "No overdue backlog — focus on today's items to stay ahead.",
	"todoRedesign.heroOpenTitle":    "%d open tasks on your list",
	"todoRedesign.heroOpenSub":      "Everything is on schedule. Use quick lenses or saved views to focus.",
	"todoRedesign.heroAllDoneTitle": "Everything on your list is done",
	"todoRedesign.heroAllDoneSub":   "All tasks are complete. Add a new task or pull in a financial checklist anytime.",
	"todoRedesign.heroEmptyTitle":   "Your to-do list is ready",
	"todoRedesign.heroEmptySub":     "Capture bill follow-ups, money rituals, and household reminders in one place.",

	// StatusHero 3-node Pipeline metrics.
	"todoRedesign.pipelineAria":      "Task completion overview",
	"todoRedesign.nodeOpenDetail":    "Still in progress",
	"todoRedesign.nodeOverdueDetail": "Past their due date",
	"todoRedesign.progressPill":      "%d%% complete",

	// View-aware Card section headers.
	"todoRedesign.listSub":     "Sorted by urgency and due date. Click any task to edit details or add sub-tasks.",
	"todoRedesign.boardTitle":  "Task board",
	"todoRedesign.boardSub":    "Grouped into lanes. Click a card to edit or hover to mark open tasks done.",
	"todoRedesign.calTitle":    "Task calendar",
	"todoRedesign.calSub":      "Tasks with due dates appear on their day. Click + on any day to schedule one.",
	"todoRedesign.showingCount": "%d of %d",
	"todoRedesign.suggestSub":   "Optional tasks spotted from your budgets, accounts, and unreviewed transactions.",

	// Edit task flip modal controls & status indicators.
	"todoRedesign.statusOpen":    "Open",
	"todoRedesign.statusOverdue": "Overdue",
	"todoRedesign.statusDone":    "Completed",
	"todoRedesign.markDone":      "Mark done",
	"todoRedesign.reopen":        "Reopen",
	"todoRedesign.deleteAria":    "Delete this task",
	"todoRedesign.notesLabel":    "Notes",
}

func init() {
	for k, v := range todoRedesignKeys {
		english[k] = v
	}
}
