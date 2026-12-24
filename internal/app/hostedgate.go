// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"context"
	"strings"
	"syscall/js"
	"time"

	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/icon"
	"github.com/monstercameron/CashFlux/internal/prefs"
	"github.com/monstercameron/CashFlux/internal/rpcprotocol"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/state"
	uic "github.com/monstercameron/GoWebComponents/v8/ui"
)

const hostedAppMetaSelector = `meta[name="cashflux-hosted-app"][content="true"]`

type hostedGatePhase string

const (
	hostedGateChecking hostedGatePhase = "checking"
	hostedGateSignIn   hostedGatePhase = "signIn"
	hostedGateAllowed  hostedGatePhase = "allowed"
	hostedGateError    hostedGatePhase = "error"
)

type HostedAuthGateProps struct {
	Content       uic.Node
	PublicContent uic.Node
}

type HostedPublicPageProps struct {
	View func() uic.Node
}

// HostedPublicPage renders a static disclosure page (/about or /privacy) on a
// hosted server before sign-in, showing fixed text, the version, and a link
// back to sign in without mounting the household shell or reading any records.
func HostedPublicPage(props HostedPublicPageProps) uic.Node {
	var body uic.Node
	if props.View != nil {
		body = props.View()
	}
	return Div(css.Class(tw.HScreen, tw.BgBase, tw.TextFg, tw.FontSans, tw.Flex, tw.JustifyCenter, tw.Px5, tw.Py2),
		Attr("style", "overflow:auto;"),
		Div(css.Class(tw.WFull, tw.MxAuto, tw.Flex, tw.FlexCol, tw.Gap4),
			Attr("style", "max-width:64rem;padding-top:var(--space-5);padding-bottom:var(--space-7);"),
			Attr("data-testid", "hosted-public-page"),
			Div(css.Class(tw.Flex, tw.ItemsCenter, tw.JustifyBetween, tw.Gap3, tw.FlexWrap),
				Div(css.Class(tw.Flex, tw.ItemsCenter, tw.Gap2),
					Span(css.Class("brand-mark", tw.W9, tw.H9, tw.Rounded, tw.FontDisplay, tw.FontSemibold), "C"),
					Span(css.Class(tw.FontXL, tw.FontSemibold), uistate.T("app.name")),
				),
				A(css.Class("btn btn-primary"),
					Attr("href", uistate.RoutePath("/")),
					Attr("data-testid", "hosted-public-signin"),
					uistate.T("hostedAuth.signIn")),
			),
			body,
		),
		uic.CreateElement(Toast),
	)
}

var hostedValidatedRefreshToken string

// hostedPage caches whether the server marked this page as the hosted app. The
// marker is written into the HTML when it is served, so it is fixed for the life
// of the page; background guards ask on every slice and must not query the DOM
// each time.
var hostedPage pageFlag

func hostedDocument() bool {
	return hostedPage.get(func() (bool, bool) {
		doc := jsDocument()
		if !doc.Truthy() {
			return false, false
		}
		return doc.Call("querySelector", hostedAppMetaSelector).Truthy(), true
	})
}

func jsDocument() js.Value {
	return js.Global().Get("document")
}

// configureHostedPrefs runs after browserstore initialization but before the
// router mounts. A hosted client always talks to its own origin and always
// enables that connection; without a user session BackendActive still remains
// false because there is no bearer token.
func configureHostedPrefs() {
	if !hostedDocument() {
		return
	}
	p := uistate.LoadPrefs()
	p.ServerURL = appOrigin()
	p.ServerMode = prefs.ServerSelfHosted
	p.ConnectionSegment = prefs.ConnectionLocal
	p.BackendDisabled = false
	uistate.PersistPrefs(p.Normalize())
}

func initialHostedGatePhase() hostedGatePhase {
	refresh := hostedSessionKey()
	if refresh == "" {
		return hostedGateSignIn
	}
	if refresh == hostedValidatedRefreshToken {
		return hostedGateAllowed
	}
	return hostedGateChecking
}

func hostedSessionValidated(refresh, validated string, authFailed bool) bool {
	return refresh != "" && refresh == validated && !authFailed
}

func hostedSessionKey() string {
	if !backendSessionReady() {
		return ""
	}
	if hasCookieSession() {
		return strings.TrimSpace(lsGet(authAccessTokenKey))
	}
	if hasRotatableSession() {
		return strings.TrimSpace(lsGet(authRefreshTokenKey))
	}
	return ""
}

func clearHostedUserSession(prefsAtom state.Atom[prefs.Prefs]) {
	p := prefsAtom.Get()
	endPageSessionThen(p, func(err error) {
		if err != nil {
			logSyncError("remove hosted sign-in failed", err)
			uistate.PostNotice(uistate.T("bv6d1.signOutSaveFailed"), true)
			return
		}
		p.ServerToken, p.ServerCSRF = "", ""
		p.BackendDisabled = false
		p.ServerURL, p.ServerMode, p.ConnectionSegment = appOrigin(), prefs.ServerSelfHosted, prefs.ConnectionLocal
		commitAuthPreferences(prefsAtom, p.Normalize(), func(err error) {
			if err != nil {
				logSyncError("save hosted sign-out failed", err)
				uistate.PostNotice(uistate.T("bv6d1.signOutSaveFailed"), true)
				return
			}
			reloadAfterIdentityChange("hosted session ended")
		})
	})
}

// HostedAuthGate prevents every routed financial screen from mounting until a
// rotating account session is accepted by the same-origin server. Static,
// GitHub Pages, desktop, and offline bundles have no server-injected marker and
// return their content immediately.
func HostedAuthGate(props HostedAuthGateProps) uic.Node {
	if !hostedDocument() {
		return props.Content
	}
	return uic.CreateElement(hostedAuthGateActive, props)
}

func hostedAuthGateActive(props HostedAuthGateProps) uic.Node {
	prefsAtom := uistate.UsePrefs()
	authRev := uistate.UseAuthRevision()
	uistate.CaptureAuthRevision(authRev)
	_ = authRev.Get()
	_ = state.UseAtom(syncRevAtomID, 0).Get()
	phase := uic.UseState(string(initialHostedGatePhase()))
	errMsg := uic.UseState("")
	retry := uic.UseState(0)

	pr := prefsAtom.Get().Normalize()
	refresh := hostedSessionKey()
	authFailed := loadSyncStatus().AuthFailed
	sessionKey := pr.ServerURL + "\x00" + pr.ServerToken + "\x00" + refresh + "\x00" + itoa(retry.Get())

	uic.UseEffect(func() func() {
		if refresh == "" {
			hostedValidatedRefreshToken = ""
			phase.Set(string(hostedGateSignIn))
			errMsg.Set("")
			return nil
		}
		if hostedSessionValidated(refresh, hostedValidatedRefreshToken, authFailed) {
			phase.Set(string(hostedGateAllowed))
			return nil
		}

		phase.Set(string(hostedGateChecking))
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		var queue uistate.RenderQueue
		go func() {
			var out backendrpc.ListDevicesResponse
			err := invokeAuthed(ctx, pr, backendrpc.MethodAuthListDevices, backendrpc.ListDevicesRequest{}, &out)
			// An earlier request cannot validate or revoke a different account's
			// newly installed session after a sign-in or cross-tab rotation.
			if ctx.Err() != nil || hostedSessionKey() != refresh {
				return
			}
			if err == nil {
				hostedValidatedRefreshToken = refresh
				if st := loadSyncStatus(); st.AuthFailed {
					st.AuthFailed = false
					if st.State == "error" {
						st.State = "offline"
						st.Message = ""
					}
					setSyncStatus(st)
				}
				queue.Post(func() {
					if ctx.Err() == nil && hostedSessionKey() == refresh {
						errMsg.Set("")
						phase.Set(string(hostedGateAllowed))
					}
				})
				return
			}
			if isAuthError(err) || rpcprotocol.IsCode(err, "PermissionDenied") {
				hostedValidatedRefreshToken = ""
				clearHostedUserSession(prefsAtom)
				msg := customSyncErrorMessage(err, uistate.T("hostedAuth.sessionEnded"))
				queue.Post(func() {
					if ctx.Err() == nil && hostedSessionKey() == refresh {
						errMsg.Set(msg)
						phase.Set(string(hostedGateSignIn))
					}
				})
				return
			}
			msg := customSyncErrorMessage(err, uistate.T("hostedAuth.checkFailed"))
			queue.Post(func() {
				if ctx.Err() == nil && hostedSessionKey() == refresh {
					errMsg.Set(msg)
					phase.Set(string(hostedGateError))
				}
			})
		}()
		return func() {
			cancel()
			queue.Close()
		}
	}, sessionKey, authFailed)
	onRetry := uic.UseEvent(func() { retry.Set(retry.Get() + 1) })

	p := hostedGatePhase(phase.Get())
	if authFailed && p == hostedGateAllowed {
		p = hostedGateChecking
	}
	if p == hostedGateAllowed && refresh != "" && !authFailed {
		// Keep one subscribed boundary mounted even after Ready. Parent renders
		// must not decide hydration from a non-reactive Required read.
		return uic.CreateElement(hostedDataHydrationGate, props)
	}
	if props.PublicContent != nil {
		return props.PublicContent
	}

	content := Fragment(
		Div(css.Class(tw.Flex, tw.ItemsCenter, tw.Gap2, tw.JustifyCenter),
			Span(css.Class("brand-mark", tw.W9, tw.H9, tw.Rounded, tw.FontDisplay, tw.FontSemibold), "C"),
			Span(css.Class(tw.FontXL, tw.FontSemibold), uistate.T("app.name")),
		),
		H1(css.Class(tw.Font2XL, tw.FontDisplay, tw.TextCenter), uistate.T("hostedAuth.title")),
		P(css.Class(tw.FontMD, tw.TextDim, tw.TextCenter), uistate.T("hostedAuth.intro")),
	)

	switch p {
	case hostedGateChecking:
		content = Fragment(content,
			Div(css.Class("card", tw.TextCenter), Attr("role", "status"), Attr("data-testid", "hosted-auth-checking"),
				uiw.Icon(icon.Cloud, css.Class(tw.W5, tw.H5, tw.TextDim)),
				P(css.Class(tw.FontSM, tw.TextDim, tw.Mt2), uistate.T("hostedAuth.checking"))),
		)
	case hostedGateError:
		content = Fragment(content,
			Div(css.Class("card", tw.Flex, tw.FlexCol, tw.Gap2), Attr("role", "alert"), Attr("data-testid", "hosted-auth-error"),
				P(css.Class(tw.FontSM, tw.TextDanger), errMsg.Get()),
				Button(css.Class("btn btn-primary"), Type("button"), OnClick(onRetry), uistate.T("hostedAuth.retry"))),
		)
	default:
		content = Fragment(content,
			uic.CreateElement(PasswordAuthCard, PasswordAuthCardProps{
				AllowRegistration: false,
				InitiallyExpanded: true,
			}),
			Div(css.Class(tw.Flex, tw.ItemsCenter, tw.Gap2),
				Span(css.Class(tw.Flex1, tw.BorderT, tw.BorderLine)),
				Span(css.Class(tw.FontXS, tw.Uppercase, tw.Tracking008, tw.TextFaint), uistate.T("hostedAuth.newAccount")),
				Span(css.Class(tw.Flex1, tw.BorderT, tw.BorderLine)),
			),
			uic.CreateElement(PendingDeviceCard, PendingDeviceCardProps{Primary: true}),
		)
	}

	footerLinks := Div(css.Class(tw.Flex, tw.ItemsCenter, tw.JustifyCenter, tw.Gap4, tw.FlexWrap),
		A(css.Class("btn-link", tw.FontXS, tw.TextDim, tw.TextCenter),
			Attr("href", uistate.RoutePath("/privacy")),
			Attr("data-testid", "hosted-auth-privacy"),
			uistate.T("nav.aboutPrivacyLink")),
		A(css.Class("btn-link", tw.FontXS, tw.TextDim, tw.TextCenter),
			Attr("href", "/console/"),
			uistate.T("hostedAuth.adminConsole")),
	)

	return Div(css.Class(tw.HScreen, tw.BgBase, tw.TextFg, tw.FontSans, tw.Flex, tw.JustifyCenter, tw.Px5, tw.Py2),
		Attr("style", "overflow:auto;"),
		Div(css.Class(tw.WFull, tw.MxAuto, tw.Flex, tw.FlexCol, tw.Gap4),
			Attr("style", "max-width:32rem;padding-top:clamp(2rem,8vh,6rem);padding-bottom:var(--space-7);"),
			Attr("data-testid", "hosted-auth-gate"),
			content,
			footerLinks,
		),
		uic.CreateElement(Toast),
		uic.CreateElement(DialogHost), // the question about a sign-in link
	)
}

// hostedDataHydrationGate keeps every financial component unmounted while a
// fresh hosted browser resolves the account's authoritative server workspace.
// Encrypted accounts must prove the existing App Lock passcode before that
// credential is installed locally and the shell is admitted.
func hostedDataHydrationGate(props HostedAuthGateProps) uic.Node {
	rev := state.UseAtom(hostedHydrationRevAtomID, 0)
	capturedHostedHydrationRev = rev
	hostedHydrationRevCaptured = true
	_ = rev.Get()

	passcode := uic.UseState("")
	confirm := uic.UseState("")
	localError := uic.UseState("")
	status := currentHostedHydration()

	onPasscode := uic.UseEvent(func(v string) { passcode.Set(v) })
	onConfirm := uic.UseEvent(func(v string) { confirm.Set(v) })
	onSubmit := uic.UseEvent(Prevent(func() {
		pass := strings.TrimSpace(passcode.Get())
		switch {
		case pass == "":
			localError.Set(uistate.T("applock.needPasscode"))
		case currentHostedHydration().Phase == hostedHydrationProtect && legacyPasscodeError(pass) != "":
			localError.Set(uistate.T(legacyPasscodeError(pass)))
		case pass != strings.TrimSpace(confirm.Get()):
			localError.Set(uistate.T("applock.mismatch"))
		default:
			localError.Set("")
			if currentHostedHydration().Phase == hostedHydrationProtect {
				enableHostedLegacyProtection(pass)
			} else {
				unlockHostedHydrationWithAppLock(pass)
			}
		}
	}))
	onRetry := uic.UseEvent(func() {
		localError.Set("")
		retryHostedHydration()
	})
	onStartBudget := uic.UseEvent(startHostedEmptyAccount)
	onImportBackup := uic.UseEvent(restoreFromBackupEncrypted)

	if status.Phase == hostedHydrationReady || !status.Required {
		return props.Content
	}

	// Show the checking-account header only while a check is still in flight;
	// retire loading copy once the phase settles into empty/locked/error (#247).
	headerTitle := uistate.T("hostedHydration.title")
	headerIntro := uistate.T("hostedHydration.intro")
	switch status.Phase {
	case hostedHydrationEmpty:
		headerTitle = uistate.T("hostedFirstOpen.emptyTitle")
		headerIntro = ""
	case hostedHydrationLocked:
		headerTitle = uistate.T("hostedHydration.lockedTitle")
		headerIntro = ""
	case hostedHydrationProtect:
		headerTitle = uistate.T("migration.title")
		headerIntro = ""
	case hostedHydrationError:
		headerTitle = "Could not open your budget"
		headerIntro = ""
	}
	body := Fragment(
		Div(css.Class(tw.Flex, tw.ItemsCenter, tw.Gap2, tw.JustifyCenter),
			Span(css.Class("brand-mark", tw.W9, tw.H9, tw.Rounded, tw.FontDisplay, tw.FontSemibold), "C"),
			Span(css.Class(tw.FontXL, tw.FontSemibold), uistate.T("app.name")),
		),
		H1(css.Class(tw.Font2XL, tw.FontDisplay, tw.TextCenter), headerTitle),
		If(headerIntro != "", P(css.Class(tw.FontMD, tw.TextDim, tw.TextCenter), headerIntro)),
	)

	switch status.Phase {
	case hostedHydrationLocked, hostedHydrationProtect:
		detail := status.Message
		title, button := "hostedHydration.lockedTitle", "hostedHydration.enableLock"
		if status.Phase == hostedHydrationProtect {
			title, button = "migration.title", "migration.enableLock"
			if detail == "" {
				detail = uistate.T("migration.intro")
			}
		}
		if detail == "" {
			detail = uistate.T("hostedHydration.lockedHint")
		}
		body = Fragment(body,
			Form(css.Class("card", tw.Flex, tw.FlexCol, tw.Gap3),
				Attr("data-testid", "hosted-hydration-lock"),
				OnSubmit(onSubmit),
				Span(css.Class(tw.FontLG, tw.FontSemibold), uistate.T(title)),
				P(css.Class(tw.FontSM, tw.TextDim), detail),
				Input(css.Class("set-input"), Type("password"), Attr("inputmode", "numeric"),
					Attr("aria-label", uistate.T("applock.passcode")),
					Attr("data-testid", "hosted-hydration-passcode"),
					Placeholder(uistate.T("applock.passcode")), OnInput(onPasscode), uiw.FieldValue(passcode.Get())),
				Input(css.Class("set-input"), Type("password"), Attr("inputmode", "numeric"),
					Attr("aria-label", uistate.T("applock.confirm")),
					Attr("data-testid", "hosted-hydration-confirm"),
					Placeholder(uistate.T("applock.confirm")), OnInput(onConfirm), uiw.FieldValue(confirm.Get())),
				If(localError.Get() != "", P(css.Class(tw.FontSM, tw.TextDanger), Attr("role", "alert"), localError.Get())),
				Button(css.Class("btn btn-primary"), Type("submit"),
					Attr("data-testid", "hosted-hydration-enable-lock"),
					uistate.T(button)),
			),
		)
	case hostedHydrationError:
		body = Fragment(body,
			Div(css.Class("card", tw.Flex, tw.FlexCol, tw.Gap3),
				Attr("data-testid", "hosted-hydration-error"), Attr("role", "alert"),
				P(css.Class(tw.FontSM, tw.TextDanger), status.Message),
				Button(css.Class("btn btn-primary"), Type("button"), OnClick(onRetry), uistate.T("hostedHydration.retry"))),
		)
	case hostedHydrationEmpty:
		body = Fragment(body,
			Div(css.Class("card", tw.Flex, tw.FlexCol, tw.Gap3),
				Attr("data-testid", "hosted-hydration-empty-account"),
				P(css.Class(tw.FontLG, tw.FontSemibold), uistate.T("hostedFirstOpen.emptyTitle")),
				P(css.Class(tw.FontSM, tw.TextDim), uistate.T("hostedFirstOpen.emptyIntro")),
				Button(css.Class("btn btn-primary"), Type("button"), Attr("data-testid", "hosted-start-budget"),
					OnClick(onStartBudget), uistate.T("hostedFirstOpen.startBudget")),
				Button(css.Class("btn btn-secondary"), Type("button"), Attr("data-testid", "hosted-import-backup"),
					OnClick(onImportBackup), uistate.T("hostedFirstOpen.importBackup")),
			),
		)
	default:
		label := uistate.T("hostedHydration.loading")
		if status.Phase == hostedHydrationVerifying {
			label = uistate.T("hostedHydration.verifying")
		} else if status.Phase == hostedHydrationApplying {
			label = uistate.T("hostedHydration.applying")
		}
		body = Fragment(body,
			Div(css.Class("card", tw.TextCenter), Attr("role", "status"), Attr("data-testid", "hosted-hydration-loading"),
				uiw.Icon(icon.Cloud, css.Class(tw.W5, tw.H5, tw.TextDim)),
				P(css.Class(tw.FontSM, tw.TextDim, tw.Mt2), label)),
		)
	}

	return Div(css.Class(tw.HScreen, tw.BgBase, tw.TextFg, tw.FontSans, tw.Flex, tw.JustifyCenter, tw.Px5, tw.Py2),
		Attr("style", "overflow:auto;"),
		Div(css.Class(tw.WFull, tw.MxAuto, tw.Flex, tw.FlexCol, tw.Gap4),
			Attr("style", "max-width:32rem;padding-top:clamp(2rem,8vh,6rem);padding-bottom:var(--space-7);"),
			Attr("data-testid", "hosted-hydration-gate"),
			body,
		),
		uic.CreateElement(Toast),
		uic.CreateElement(DialogHost), // the questions before a backup is opened
	)
}
