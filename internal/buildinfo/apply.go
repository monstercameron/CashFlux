// SPDX-License-Identifier: MIT

package buildinfo

// ApplyStep is what the update banner's Reload button does next.
type ApplyStep int

const (
	// ApplyPlainReload reloads the page: nothing has to change in the service
	// worker first (there is none, it already runs the new build, or the device
	// is offline and could not fetch a newer one anyway).
	ApplyPlainReload ApplyStep = iota
	// ApplyActivateWaiting tells the waiting worker to take over; the page
	// reloads when it does.
	ApplyActivateWaiting
	// ApplyWaitForInstall waits while the newer worker finishes downloading the
	// new build, then activates it. Reloading now would only bring back the old
	// build, because the current worker serves its own copy of the app.
	ApplyWaitForInstall
	// ApplyResetWorker removes the worker before reloading, so the page loads
	// the new build from the server. Used when no newer worker is on its way
	// (its install failed or never started) and the device is online.
	ApplyResetWorker
)

// ApplyObservations is what the page knows about its service worker when the
// person asks to update.
type ApplyObservations struct {
	// Registered is true when a service worker registration exists.
	Registered bool
	// ControllerCurrent is true when the worker controlling the page already
	// serves the server's active build.
	ControllerCurrent bool
	// Waiting is true when a newer worker is installed and waiting.
	Waiting bool
	// Installing is true when a newer worker is still downloading.
	Installing bool
	// Online is the browser's online state.
	Online bool
}

// PlanApply decides how the Reload click reaches the new build. A plain
// reload is not enough while a stamped worker controls the page: it answers
// the reload with the build it cached, so the person would see the old app
// again and the banner would come back.
func PlanApply(o ApplyObservations) ApplyStep {
	switch {
	case !o.Registered, o.ControllerCurrent:
		return ApplyPlainReload
	case o.Waiting:
		return ApplyActivateWaiting
	case o.Installing:
		return ApplyWaitForInstall
	case !o.Online:
		return ApplyPlainReload
	default:
		return ApplyResetWorker
	}
}

// AfterInstall decides the next step when a worker the page was waiting for
// changes state: "installed" activates it, "redundant" (the install failed)
// falls back to removing the old worker, and anything else keeps waiting.
func AfterInstall(state string, online bool) (ApplyStep, bool) {
	switch state {
	case "installed":
		return ApplyActivateWaiting, true
	case "redundant":
		if online {
			return ApplyResetWorker, true
		}
		return ApplyPlainReload, true
	default:
		return ApplyWaitForInstall, false
	}
}
