// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/notify"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/CashFlux/internal/unusual"
)

type notifyCandidateJob struct {
	generators         []func() []notify.Candidate
	position           int
	candidates         []notify.Candidate
	config             notify.RuleConfig
	app                *appstate.App
	now                time.Time
	txns               []domain.Transaction
	lastID             string
	loaded             bool
	err                error
	merchant           *unusual.MerchantJob
	merchantDone       bool
	merchantPosition   int
	merchantCandidates []notify.Candidate
}

func newNotifyCandidateJob(app *appstate.App, now time.Time, config notify.RuleConfig) *notifyCandidateJob {
	return &notifyCandidateJob{app: app, now: now, config: config}
}

// Step executes one producer; no producer runs in the transaction-write observer.
func (j *notifyCandidateJob) Step() bool {
	if !j.loaded {
		page, err := j.app.Store().TransactionsPage(j.lastID, 64)
		if err != nil {
			j.err = err
			return true
		}
		j.txns = append(j.txns, page...)
		if len(page) > 0 {
			j.lastID = page[len(page)-1].ID
		}
		if len(page) < 64 {
			j.loaded = true
			base := j.app.Settings().BaseCurrency
			if base == "" {
				base = "USD"
			}
			var floor int64
			for _, rule := range notify.DefaultRules() {
				if rule.ID == "default-unusual" {
					floor = notify.EffectiveThreshold(rule.ID, j.config, int64(rule.Threshold))
				}
			}
			j.merchant = unusual.NewMerchantJob(j.txns, floor, j.now.AddDate(0, 0, -30), currency.Rates{Base: base, Rates: j.app.Settings().FXRates})
		}
		return false
	}

	if !j.merchantDone {
		if !j.merchant.Step(64) {
			return false
		}
		findings := j.merchant.Findings()
		if j.merchant.Err() != nil {
			findings = nil
		}
		end := min(j.merchantPosition+32, len(findings))
		for ; j.merchantPosition < end; j.merchantPosition++ {
			j.merchantCandidates = append(j.merchantCandidates, unusualNotificationCandidate(findings[j.merchantPosition], j.app.Settings().BaseCurrency))
		}
		if j.merchantPosition < len(findings) {
			return false
		}
		j.merchantDone = true
		j.generators = notifyCandidateGenerators(j.app, j.txns, j.merchantCandidates, j.now, j.config)
		return false
	}
	if j.position == len(j.generators) {
		return true
	}
	candidates := j.generators[j.position]()
	j.position++
	for i := range candidates {
		candidates[i].MemberID = j.config.MemberFor(candidates[i].RuleID)
	}
	j.candidates = append(j.candidates, candidates...)
	return j.position == len(j.generators)
}

var notifySchedule struct {
	notifyRuns
	timer *time.Timer
}

// scheduleNotifyCatchUp (re)starts the notification catch-up job. Every call
// cancels the previous run at once (the epoch moves), but a call that replaces a
// run still in flight, or a run that sees the data change, starts again only
// after notifyQuietPeriod without further changes. The revision, clock and rule
// settings are read when the run actually starts, and the revision is checked
// after every slice and again before publishing, so what is published always
// reflects the latest data.
func scheduleNotifyCatchUp() {
	if notifySchedule.timer != nil {
		notifySchedule.timer.Stop()
	}
	app := appstate.Default
	epoch, supersedes := notifySchedule.begin(app != nil && !bootFinancialJobsPaused())
	if notifySchedule.active != epoch {
		return
	}
	scheduledRevision, workspace := app.Rev(), recordWorkspace()
	finish := func() { notifySchedule.end(epoch) }
	var (
		revision uint64
		now      time.Time
		config   notify.RuleConfig
		job      *notifyCandidateJob
	)
	var step func()
	step = func() {
		defer func() {
			if recovered := recover(); recovered != nil {
				finish()
				app.Log().Error("notification job failed", "panic", recovered)
				uistate.PostNotice(uistate.T("notify.catchUpError"), true)
			}
		}()
		if epoch != notifySchedule.epoch || appstate.Default != app || recordWorkspace() != workspace || bootFinancialJobsPaused() {
			finish()
			return
		}
		if job == nil {
			if app.Rev() != scheduledRevision {
				// Still changing since this run was scheduled: wait for quiet.
				scheduleNotifyCatchUp()
				return
			}
			revision, now = scheduledRevision, time.Now()
			config = notify.UnmarshalRuleConfig(uistate.SettingKVGet(notify.RuleConfigKey()))
			job = newNotifyCandidateJob(app, now, config)
		} else if app.Rev() != revision {
			scheduleNotifyCatchUp()
			return
		}
		start := time.Now()
		done, _ := runStepsWithin(notifySliceBudget, time.Now, job.Step)
		if notifySliceObserve != nil {
			notifySliceObserve(time.Since(start))
		}
		if epoch != notifySchedule.epoch || recordWorkspace() != workspace {
			finish()
			return
		}
		if app.Rev() != revision {
			scheduleNotifyCatchUp()
			return
		}
		if !done {
			notifySchedule.timer = time.AfterFunc(notifySliceYield, step)
			return
		}
		if job.err != nil {
			finish()
			app.Log().Warn("notification candidates could not be read", "err", job.err)
			return
		}
		if bootFinancialJobsPaused() {
			finish()
			return
		}
		app.RequestDurable(func(result appstate.DurableResult) {
			if result.Err != nil || epoch != notifySchedule.epoch || recordWorkspace() != workspace {
				finish()
				return
			}
			if app.Rev() != revision {
				scheduleNotifyCatchUp()
				return
			}
			finish()
			if notifyPublishObserve != nil {
				notifyPublishObserve(revision)
			}
			publishNotifyCatchUp(app, now, config, job.candidates)
		})
	}
	notifySchedule.timer = time.AfterFunc(notifyRunDelay(supersedes), step)
}

// notifySliceObserve, when set by a test, receives how long each slice (a run
// of steps within notifySliceBudget) held the main thread.
var notifySliceObserve func(time.Duration)

var notifyPublishObserve func(uint64)
