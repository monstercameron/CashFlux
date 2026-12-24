// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"strings"

	"github.com/monstercameron/CashFlux/internal/backendauth"
	"github.com/monstercameron/CashFlux/internal/prefs"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/state"
	uic "github.com/monstercameron/GoWebComponents/v8/ui"
)

type cloudConnection struct {
	Segment, URL, Token       string
	Error                     string
	Discovery                 backendauth.Discovery
	Phase                     discoveryPhase
	OnSegment, OnURL, OnToken func(string)
	Test, SaveToken           func()
}

// Discovery contains only public server capabilities. Keep the last successful
// response for this page so a Settings remount does not strand sign-in while a
// fresh probe is in flight. An error clears it, and another URL never reuses it.
var cloudDiscoveryCache struct {
	endpoint string
	value    backendauth.Discovery
}

// useCloudServer owns drafts. Typing never switches server/account scope. Only
// the explicit connection check commits the address, after a successful probe.
func useCloudServer(atom state.Atom[prefs.Prefs], step cloudStep, discover bool) cloudConnection {
	p := atom.Get().Normalize()
	cached := cloudDiscoveryCache.endpoint != "" && cloudDiscoveryCache.endpoint == normalizedBackendEndpoint(p.ServerURL)
	initialPhase := discoveryIdle
	initialDiscovery := backendauth.Discovery{}
	if cached {
		initialPhase, initialDiscovery = discoveryOK, cloudDiscoveryCache.value
	}
	segment := uic.UseState(segmentFor(p))
	url := uic.UseState(p.ServerURL)
	token := uic.UseState(p.ServerToken)
	discovery := uic.UseState(initialDiscovery)
	phase := uic.UseState(initialPhase)
	connectionError := uic.UseState("")
	generation := uic.UseRef(0)
	mounted := uic.UseRef(true)
	// A static dependency runs this cleanup only when the Cloud pane unmounts.
	// The probe effect below may clean up during a setup render and must not
	// invalidate an otherwise current response.
	uic.UseEffect(func() func() {
		mounted.Set(true)
		return func() {
			mounted.Set(false)
			generation.Set(generation.Get() + 1)
		}
	}, true)
	probe := func(address string, save bool) {
		g := generation.Get() + 1
		generation.Set(g)
		endpoint := normalizedBackendEndpoint(address)
		if save || cloudDiscoveryCache.endpoint != endpoint {
			phase.Set(discoveryChecking)
		}
		connectionError.Set("")
		testBackendConnection(address, func(d backendauth.Discovery) {
			if !mounted.Get() || generation.Get() != g {
				return
			}
			cloudDiscoveryCache.endpoint, cloudDiscoveryCache.value = endpoint, d
			complete := func() { discovery.Set(d); phase.Set(discoveryOK) }
			if !save {
				complete()
				return
			}
			next := atom.Get()
			next.ServerURL = address
			if segment.Get() == "commercial" {
				next.ServerMode = prefs.ServerCloud
			} else {
				next.ServerMode = prefs.ServerSelfHosted
				next.ConnectionSegment = prefs.ConnectionSegment(segment.Get())
			}
			hostChanged := normalizedBackendEndpoint(next.ServerURL) != normalizedBackendEndpoint(atom.Get().ServerURL)
			hadSession := uistate.Session(atom.Get().ServerURL, atom.Get().ServerToken).Present()
			if hostChanged {
				next.ServerToken = ""
				next.ServerCSRF = ""
			}
			if !cloudConnectionChanged(atom.Get(), next) {
				// Testing the saved connection again has nothing to commit. Going
				// through the dataset write left the pane on "Checking the
				// connection" even though both the test and the write succeeded.
				complete()
				return
			}
			outgoing := outgoingRefreshScope()
			commit := func() {
				cloudCommitPreferences(atom, next, func(err error) {
					if err != nil {
						logSyncError("save cloud connection failed", err)
						if generation.Get() == g {
							connectionError.Set(uistate.T("cloud1.saveFailed"))
							phase.Set(discoveryError)
						}
						return
					}
					if hostChanged && (outgoing != nil || hadSession) {
						reloadAfterIdentityChange("cloud server changed")
						return
					}
					if generation.Get() == g {
						complete()
					}
				})
			}
			if hostChanged {
				if outgoing != nil {
					beginSessionTransition()
					resetScopeForServerChangeThen(*outgoing, func(_ bool, err error) {
						if err != nil {
							logSyncError("remove outgoing server session failed", err)
							connectionError.Set(uistate.T("cloud1.saveFailed"))
							phase.Set(discoveryError)
							return
						}
						commit()
					})
				} else if !backendSessionReady() {
					phase.Set(discoveryError)
				} else {
					resetScopeForServerChange()
					commit()
				}
			} else {
				commit()
			}
		}, func(message string) {
			if !mounted.Get() || generation.Get() != g {
				return
			}
			if cloudDiscoveryCache.endpoint == endpoint {
				cloudDiscoveryCache.endpoint, cloudDiscoveryCache.value = "", backendauth.Discovery{}
			}
			connectionError.Set(message)
			phase.Set(discoveryError)
		})
	}
	uic.UseEffect(func() func() {
		if discover && step != cloudOff && step != cloudWhere {
			probe(p.ServerURL, false)
		}
		// The next probe or a draft-address edit invalidates the previous result.
		// Cleanup can run after a render while this probe is still in flight;
		// invalidating here stranded the sign-in pane at "Checking the connection".
		return nil
	}, p.ServerURL, string(step), discover)
	test := func() {
		// Sign-in retries the already selected server. A capability check must
		// not write preferences (or race a pending local dataset save).
		if step != cloudWhere {
			probe(atom.Get().ServerURL, false)
			return
		}
		address := strings.TrimSpace(url.Get())
		if segment.Get() == "local" {
			address = currentPageOrigin()
			url.Set(address)
		}
		if address == "" {
			connectionError.Set("Enter a server address before checking the connection.")
			phase.Set(discoveryError)
			return
		}
		if backendHost(address) != backendHost(atom.Get().ServerURL) && uistate.Session(atom.Get().ServerURL, atom.Get().ServerToken).Present() {
			uistate.ConfirmModalLabeled(uistate.T("cloud1.changeServerConfirm", backendHost(address)), uistate.T("cloud1.changeConnection"), true,
				func(ok bool) {
					if ok {
						probe(address, true)
					}
				})
			return
		}
		probe(address, true)
	}
	saveToken := func() {
		if phase.Get() != discoveryOK || !atom.Get().BackendDisabled {
			return
		}
		next := atom.Get()
		next.ServerToken = strings.TrimSpace(token.Get())
		commit := func() {
			cloudCommitPreferences(atom, next, func(err error) {
				if err != nil {
					logSyncError("save cloud access code failed", err)
					connectionError.Set(uistate.T("cloud1.saveFailed"))
					phase.Set(discoveryError)
					return
				}
				reloadAfterIdentityChange("cloud access code sign-in")
			})
		}
		if outgoing := outgoingRefreshScope(); outgoing != nil {
			beginSessionTransition()
			resetScopeForServerChangeThen(*outgoing, func(_ bool, err error) {
				if err != nil {
					logSyncError("remove outgoing session failed", err)
					connectionError.Set(uistate.T("cloud1.saveFailed"))
					phase.Set(discoveryError)
					return
				}
				commit()
			})
		} else if backendSessionReady() {
			resetScopeForServerChange()
			commit()
		} else {
			phase.Set(discoveryError)
		}
	}
	return cloudConnection{Segment: segment.Get(), URL: url.Get(), Token: token.Get(), Error: connectionError.Get(), Discovery: discovery.Get(), Phase: phase.Get(),
		OnSegment: func(v string) {
			segment.Set(v)
			phase.Set(discoveryIdle)
			connectionError.Set("")
			generation.Set(generation.Get() + 1)
		},
		OnURL: func(v string) {
			url.Set(v)
			phase.Set(discoveryIdle)
			connectionError.Set("")
			generation.Set(generation.Get() + 1)
		},
		OnToken: func(v string) { token.Set(v) }, Test: test, SaveToken: saveToken}
}

type cloudWhereProps struct {
	Connection cloudConnection
	OnContinue func()
	Busy       bool
}

func cloudWhereView(p cloudWhereProps) uic.Node {
	c := p.Connection
	return Div(css.Class(tw.Flex, tw.FlexCol, tw.Gap3), Attr("data-testid", "cloud-setup-where"),
		H3(css.Class(tw.FontLG, tw.FontSemibold), uistate.T("cloud1.step.where")),
		P(css.Class(tw.FontMD, tw.TextDim), uistate.T("cloud1.whereHint")),
		Div(css.Class(tw.Flex, tw.FlexCol, tw.Gap2),
			Div(css.Class(tw.FontXS, tw.FontSemibold, tw.TextDim), Attr("data-testid", "cloud-server-options"), uistate.T("cloud1.destination")),
			uiw.Segmented(uiw.SegmentedProps{Label: uistate.T("cloud1.destination"), Selected: c.Segment, OnSelect: c.OnSegment,
				Options: []uiw.SegOption{{Value: "commercial", Label: uistate.T("sync.segmentCommercial")}, {Value: "local", Label: uistate.T("cloud1.sameServer")}, {Value: "remote", Label: uistate.T("cloud1.ownServer")}}}),
			If(c.Segment == "local", P(css.Class(tw.FontXS, tw.TextDim), uistate.T("cloud1.sameServerHint"))),
			If(c.Segment != "local", uic.CreateElement(cloudAddressField, c)),
			If(c.Segment == "remote", A(css.Class("btn-link", tw.FontXS), Attr("href", "https://github.com/monstercameron/CashFlux/blob/main/docs/SELF_HOSTING.md"), Attr("target", "_blank"), Attr("rel", "noreferrer"), uistate.T("settings.deploySelfHost"))),
		),
		uic.CreateElement(cloudConnectionFeedback, cloudFeedbackProps{Phase: c.Phase, Error: c.Error}),
		Div(css.Class(tw.Flex, tw.FlexWrap, tw.ItemsCenter, tw.Gap2),
			uic.CreateElement(cloudAction, cloudActionProps{Label: uistate.T("cloud1.test"), TestID: "sync-test", OnClick: c.Test, Disabled: p.Busy || c.Phase == discoveryChecking}),
			uic.CreateElement(cloudAction, cloudActionProps{Label: uistate.T("cloud1.continue"), TestID: "cloud-where-continue", Kind: cloudActionPrimary, OnClick: p.OnContinue, Disabled: p.Busy || c.Phase != discoveryOK}),
		),
	)
}

func cloudAddressField(c cloudConnection) uic.Node {
	return uiw.Field(uiw.FieldProps{Label: uistate.T("cloud1.serverAddress"), Hint: uistate.T("cloud1.addressHint"), Control: func(a uiw.FieldA11y) uic.Node {
		return Input(css.Class("set-input"), Type("url"), ID(a.ID), Attr("aria-describedby", a.DescribedBy), Attr("data-testid", "sync-server-url"),
			Placeholder(prefs.DefaultServerURL), OnInput(c.OnURL), uiw.FieldValue(c.URL))
	}})
}

type cloudFeedbackProps struct {
	Phase discoveryPhase
	Error string
}

func cloudConnectionFeedback(c cloudFeedbackProps) uic.Node {
	key, id, tone := "cloud1.testHint", "cloud-connection-idle", uiw.CalloutInfo
	switch c.Phase {
	case discoveryChecking:
		key, id, tone = "cloud1.testing", "sync-discovery-checking", uiw.CalloutInfo
	case discoveryOK:
		key, id, tone = "cloud1.testOK", "sync-discovery-ok", uiw.CalloutOK
	case discoveryError:
		key, id, tone = "cloud1.testFailed", "sync-discovery-error", uiw.CalloutDanger
	}
	message := uistate.T(key)
	if c.Phase == discoveryError && c.Error != "" {
		message = c.Error
	}
	return uiw.Callout(uiw.CalloutProps{
		Tone:   tone,
		Live:   uiw.CalloutLiveStatus,
		Body:   Span(message),
		TestID: id,
	})
}

type cloudFirstProps struct {
	Facts             cloudFacts
	Household, Server string
	Busy              bool
	OnStart           func()
	OnRetry           func()
}

func cloudFirstView(p cloudFirstProps) uic.Node {
	return Div(css.Class(tw.Flex, tw.FlexCol, tw.Gap3), Attr("data-testid", "cloud-setup-first"),
		H3(css.Class(tw.FontLG, tw.FontSemibold), uistate.T("cloud1.step.first")),
		P(css.Class(tw.FontMD, tw.TextDim), uistate.T("cloud1.firstHint")),
		If(p.Household != "" && p.Server != "", uiw.Callout(uiw.CalloutProps{
			Tone: uiw.CalloutInfo,
			Body: Span(uistate.T("cloud1.firstSummary", p.Household, p.Server)),
		})),
		If(!p.Facts.Disabled && p.Facts.State != "sample-data", P(css.Class(tw.FontMD, tw.TextDim), Attr("role", "status"), Attr("aria-live", "polite"), uistate.T("cloud1.syncingHint"))),
		Div(css.Class(tw.Flex, tw.FlexWrap, tw.ItemsCenter, tw.Gap2),
			uic.CreateElement(cloudAction, cloudActionProps{Label: uistate.T("cloud1.enable"), TestID: "cloud-start-encrypted-sync", Kind: cloudActionPrimary, OnClick: p.OnStart,
				Disabled: p.Busy || !p.Facts.Disabled || !p.Facts.Protected || !p.Facts.SignedIn}),
			If(!p.Facts.Disabled && p.Facts.State != "syncing", uic.CreateElement(cloudAction, cloudActionProps{Label: uistate.T("cloud1.retry"), TestID: "cloud-first-retry", OnClick: p.OnRetry, Disabled: p.Busy || !cloudCanSync(p.Facts)})),
		),
	)
}
