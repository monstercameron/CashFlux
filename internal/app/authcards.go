// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/browserstore"
	"github.com/monstercameron/CashFlux/internal/icon"
	"github.com/monstercameron/CashFlux/internal/prefs"
	"github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/state"
	uic "github.com/monstercameron/GoWebComponents/v8/ui"
)

// passwordAuthMode is which of the two password-fallback sub-forms
// PasswordAuthCard currently shows.
type passwordAuthMode string

const (
	passwordAuthLogin    passwordAuthMode = "login"
	passwordAuthRegister passwordAuthMode = "register"
	passwordAuthRecover  passwordAuthMode = "recover"
)

// authPrefsAtom is captured by rendered auth cards so boot-time handoffs and
// destructive settings callbacks can use the same durable preference commit
// without calling a UI hook outside render.
var authPrefsAtom state.Atom[prefs.Prefs]
var authPrefsAtomCaptured bool

func captureAuthPrefsAtom(atom state.Atom[prefs.Prefs]) {
	authPrefsAtom = atom
	authPrefsAtomCaptured = true
}

func commitCapturedAuthPreferences(next prefs.Prefs, done func(error)) {
	if !authPrefsAtomCaptured {
		if atom, ok := uistate.CurrentPrefsAtom(); ok {
			captureAuthPrefsAtom(atom)
		}
	}
	if !authPrefsAtomCaptured {
		done(errors.New("preferences are not ready for a durable session change"))
		return
	}
	commitAuthPreferences(authPrefsAtom, next, done)
}

// persistAuthSession verifies the new account, commits its scoped refresh
// credential and routing metadata, then commits preferences before reloading.
// It is safe to call from an event handler; failures retain the page for retry.
func persistAuthSession(prefsAtom state.Atom[prefs.Prefs], serverURL string, pair backendrpc.TokenPairResponse, startSync bool) {
	persistAuthSessionThen(prefsAtom, serverURL, pair, startSync, func(err error) {
		if err != nil {
			logSyncError("complete sign-in failed", err)
			uistate.PostNotice(uistate.T("bv6d1.signInSaveFailed"), true)
		}
	})
}

func persistAuthSessionThen(prefsAtom state.Atom[prefs.Prefs], serverURL string, pair backendrpc.TokenPairResponse, startSync bool, done func(error)) {
	captureAuthPrefsAtom(prefsAtom)
	persistAuthSessionWithCommitThen(prefsAtom.Get(), serverURL, pair, startSync,
		func(next prefs.Prefs, done func(error)) { commitAuthPreferences(prefsAtom, next, done) }, done)
}

// persistAuthSessionWithCommitThen is the sign-in core for event handlers that
// cannot retain a render hook. The caller supplies the current prefs and the
// app's durable commit callback; completion and reload happen only after it.
func persistAuthSessionWithCommitThen(current prefs.Prefs, serverURL string, pair backendrpc.TokenPairResponse, startSync bool, commit func(prefs.Prefs, func(error)), done func(error)) {
	previous := outgoingRefreshScope()
	beginSessionTransition()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		target, err := resolveAuthScope(ctx, serverURL, pair.AccessToken)
		if err != nil {
			done(err)
			return
		}
		pair, err = installSessionCookie(ctx, target, pair)
		if err != nil {
			done(err)
			return
		}
		saveScopedSessionThen(previous, target, pair, func(err error) {
			if err != nil {
				done(err)
				return
			}
			saveSessionRoutingThen(target, func(err error) {
				if err != nil {
					done(err)
					return
				}
				p := current
				p.ServerURL = target.Endpoint
				p.ServerToken, p.ServerCSRF = "", ""
				mode, segment := p.ServerMode, p.ConnectionSegment
				p.ServerMode = prefs.ServerSelfHosted
				p.BackendDisabled = cloudAuthDisablesSync(p.BackendDisabled, cloudSetupPending(), datasetEncryptionActive())
				p = p.Normalize()
				if mode == prefs.ServerCloud {
					p.ServerMode, p.ConnectionSegment = mode, segment
					p = p.Normalize()
				}
				commit(p, func(err error) {
					if err == nil {
						// A rejected credential from the outgoing session must not
						// keep the newly saved account at the sign-in step.
						if st := loadSyncStatus(); st.AuthFailed {
							st.AuthFailed = false
							st.Message = ""
							setSyncStatus(st)
						}
					}
					done(err)
					if err == nil && startSync {
						reloadAfterIdentityChange("sign-in")
					}
				})
			})
		})
	}()
}

// Hosted sign-in may precede dataset hydration; its protected bootstrap prefs
// still need an explicit durable receipt without serializing household data.
func commitAuthPreferences(atom state.Atom[prefs.Prefs], p prefs.Prefs, done func(error)) {
	if hostedDocument() {
		raw, err := json.Marshal(p.Normalize())
		if err != nil {
			done(err)
			return
		}
		browserstore.SetSecure("cashflux:prefs", string(raw), func(err error) {
			if err == nil {
				atom.Set(p.Normalize())
				uistate.PersistPrefs(p.Normalize())
			}
			done(err)
		})
		return
	}
	cloudCommitPreferences(atom, p, done)
}

// sessionFromSetPassword lifts the replacement session out of a SetPassword
// response, and reports whether there was one.
//
// Setting or changing a password now revokes every session on the account — the
// point of a credential change is to evict whoever else is holding one — and
// that includes the session that made the call. The server issues the caller a
// replacement in the same response; a client that ignored it would keep using a
// token whose refresh family has just been revoked and find itself silently
// signed out when the access token expires fifteen minutes later.
func sessionFromSetPassword(out backendrpc.SetPasswordResponse) (backendrpc.TokenPairResponse, bool) {
	if strings.TrimSpace(out.AccessToken) == "" {
		return backendrpc.TokenPairResponse{}, false
	}
	return backendrpc.TokenPairResponse{
		AccessToken:      out.AccessToken,
		RefreshToken:     out.RefreshToken,
		ExpiresInSeconds: out.ExpiresInSeconds,
		DeviceID:         out.DeviceID,
	}, true
}

// PasswordAuthCard is the username/password sign-in surface (TODOS.md C422
// client UI). Standalone component (its own hooks), composed into the /sync
// page.
type PasswordAuthCardProps struct {
	AllowRegistration bool
	InitiallyExpanded bool
}

func PasswordAuthCard(props PasswordAuthCardProps) uic.Node {
	prefsAtom := uistate.UsePrefs()
	captureAuthPrefsAtom(prefsAtom)
	noticeAtom := uistate.UseNotice()

	expanded := uic.UseState(props.InitiallyExpanded)
	mode := uic.UseState(string(passwordAuthLogin))
	username := uic.UseState("")
	password := uic.UseState("")
	recoveryInput := uic.UseState("")
	submitting := uic.UseState(false)
	signedIn := uic.UseState(false)
	// recoveryCode holds Register's one-time RecoveryCode so it can be shown
	// exactly once; there is no way to fetch it again afterward (TODOS.md
	// C422 — the deliberate stand-in for email-based password reset).
	recoveryCode := uic.UseState("")
	// pendingPair holds Register/ResetPassword's fresh session only while the
	// one-time recovery code is visible. Persisting it immediately would make
	// CloudTab classify the page as signed in and unmount this card before the
	// user can save the code.
	pendingPair := uic.UseState(backendrpc.TokenPairResponse{})
	// idempotencyKey is cleared whenever the username/password inputs change
	// (a different logical request) and minted fresh the first time a submit
	// with the current inputs is attempted, so retries of one submission
	// reuse it — matching the pattern in authhelpers.go's newIdempotencyKey.
	idempotencyKey := uic.UseState("")

	notify := func(text string, isErr bool) { noticeAtom.Set(noticeAtom.Get().With(text, isErr)) }

	onToggleExpand := uic.UseEvent(func() { expanded.Set(!expanded.Get()) })
	onMode := func(v string) {
		mode.Set(v)
		recoveryCode.Set("")
		recoveryInput.Set("")
		password.Set("")
	}
	onUsernameInput := uic.UseEvent(func(v string) {
		username.Set(v)
		idempotencyKey.Set("")
	})
	onPasswordInput := uic.UseEvent(func(v string) {
		password.Set(v)
		idempotencyKey.Set("")
	})
	onRecoveryInput := uic.UseEvent(func(v string) {
		recoveryInput.Set(v)
		idempotencyKey.Set("")
	})

	registerErrorMessage := func(err error) string {
		switch err {
		case ErrUsernameRequired:
			return uistate.T("authCards.usernameRequired")
		case ErrPasswordRequired:
			return uistate.T("authCards.passwordRequired")
		case ErrPasswordTooShort:
			return uistate.T("authCards.passwordTooShort", authMinPasswordLength)
		default:
			return uistate.T("authCards.registerFailed")
		}
	}
	loginErrorMessage := func(err error) string {
		switch err {
		case ErrUsernameRequired:
			return uistate.T("authCards.usernameRequired")
		case ErrPasswordRequired:
			return uistate.T("authCards.passwordRequired")
		default:
			return uistate.T("authCards.loginFailed")
		}
	}

	onSubmit := uic.UseEvent(Prevent(func() {
		pr := prefsAtom.Get().Normalize()
		u := normalizeUsername(username.Get())
		pw := password.Get()
		registering := passwordAuthMode(mode.Get()) == passwordAuthRegister
		recovering := passwordAuthMode(mode.Get()) == passwordAuthRecover

		if registering {
			if err := validateRegisterCredentials(u, pw); err != nil {
				notify(registerErrorMessage(err), true)
				return
			}
		} else if recovering {
			if u == "" {
				notify(uistate.T("authCards.usernameRequired"), true)
				return
			}
			if strings.TrimSpace(recoveryInput.Get()) == "" {
				notify(uistate.T("authCards.recoveryRequired"), true)
				return
			}
			if err := validateRegisterCredentials(u, pw); err != nil {
				notify(registerErrorMessage(err), true)
				return
			}
		} else if err := validateLoginCredentials(u, pw); err != nil {
			notify(loginErrorMessage(err), true)
			return
		}

		key := idempotencyKey.Get()
		if key == "" {
			key = newIdempotencyKey()
			idempotencyKey.Set(key)
		}

		submitting.Set(true)
		go func() {
			ctx := context.Background()
			// Register/Login are skip-listed server-side for both auth AND
			// entitlement (see authinterceptor_skip.go), so any non-empty
			// placeholder token satisfies syncbridge's client-side "a bearer
			// token is required" guard without being checked server-side. A
			// brand-new device with no session yet has no token
			// (pr.ServerToken is empty), so dialing with it directly would fail
			// this client-side guard before any network request is made —
			// before it even reaches the point of registering or logging in at
			// all.
			token := effectiveServerToken(pr)
			if token == "" {
				token = "refresh"
			}
			var out backendrpc.TokenPairResponse
			var err error
			if registering {
				err = invokeWorkerRPC(ctx, pr.ServerURL, token, backendrpc.MethodAuthRegister, backendrpc.RegisterRequest{
					Username:    u,
					Password:    pw,
					DeviceLabel: customSyncDeviceLabel(),
				}, &out)
			} else if recovering {
				err = invokeWorkerRPC(ctx, pr.ServerURL, token, backendrpc.MethodAuthResetPassword, backendrpc.ResetPasswordRequest{
					Username:       u,
					RecoveryCode:   strings.TrimSpace(recoveryInput.Get()),
					NewPassword:    pw,
					DeviceLabel:    customSyncDeviceLabel(),
					IdempotencyKey: key,
				}, &out)
			} else {
				err = invokeWorkerRPC(ctx, pr.ServerURL, token, backendrpc.MethodAuthLogin, backendrpc.LoginRequest{
					Username:       u,
					Password:       pw,
					DeviceLabel:    customSyncDeviceLabel(),
					IdempotencyKey: key,
				}, &out)
			}
			submitting.Set(false)
			if err != nil {
				if registering {
					notify(customSyncErrorMessage(err, uistate.T("authCards.registerFailed")), true)
				} else if recovering {
					notify(customSyncErrorMessage(err, uistate.T("authCards.resetFailed")), true)
				} else {
					notify(customSyncErrorMessage(err, uistate.T("authCards.loginFailed")), true)
				}
				return
			}
			password.Set("")
			recoveryInput.Set("")
			if registering || recovering {
				pendingPair.Set(out)
				recoveryCode.Set(strings.TrimSpace(out.RecoveryCode))
				if registering {
					notify(uistate.T("authCards.registerSuccess"), false)
				} else {
					notify(uistate.T("authCards.resetSuccess"), false)
				}
			} else {
				submitting.Set(true)
				persistAuthSessionThen(prefsAtom, pr.ServerURL, out, true, func(err error) {
					submitting.Set(false)
					if err != nil {
						logSyncError("complete password sign-in failed", err)
						notify(uistate.T("bv6d1.signInSaveFailedRetry"), true)
						return
					}
					signedIn.Set(true)
					notify(uistate.T("authCards.loggedInAs", u), false)
				})
			}
		}()
	}))

	onStartOver := uic.UseEvent(func() {
		signedIn.Set(false)
		username.Set("")
		password.Set("")
		recoveryInput.Set("")
		recoveryCode.Set("")
		pendingPair.Set(backendrpc.TokenPairResponse{})
		idempotencyKey.Set("")
	})
	onDismissRecovery := uic.UseEvent(func() {
		pair := pendingPair.Get()
		pr := prefsAtom.Get().Normalize()
		submitting.Set(true)
		persistAuthSessionThen(prefsAtom, pr.ServerURL, pair, true, func(err error) {
			submitting.Set(false)
			if err != nil {
				notify(uistate.T("bv6d1.signInSaveFailedRetry"), true)
				return
			}
			recoveryCode.Set("")
			pendingPair.Set(backendrpc.TokenPairResponse{})
			signedIn.Set(true)
		})
	})

	registering := passwordAuthMode(mode.Get()) == passwordAuthRegister
	recovering := passwordAuthMode(mode.Get()) == passwordAuthRecover
	code := recoveryCode.Get()

	if !expanded.Get() {
		return Div(Attr("data-testid", "password-auth-collapsed"),
			Button(css.Class("btn-link", tw.FontXS, tw.TextDim), Type("button"), Attr("data-testid", "password-auth-expand"),
				OnClick(onToggleExpand), uistate.T("authCards.usePasswordInstead")),
		)
	}

	modeOptions := []ui.SegOption{
		{Value: string(passwordAuthLogin), Label: uistate.T("authCards.modeLogin")},
	}
	if props.AllowRegistration {
		modeOptions = append(modeOptions, ui.SegOption{Value: string(passwordAuthRegister), Label: uistate.T("authCards.modeRegister")})
	}
	modeOptions = append(modeOptions, ui.SegOption{Value: string(passwordAuthRecover), Label: uistate.T("authCards.modeRecover")})

	return Div(css.Class("card", "password-auth-card", tw.Mt1, tw.Flex, tw.FlexCol, tw.Gap2), Attr("data-testid", "password-auth-card"),
		Div(css.Class(tw.Flex, tw.ItemsCenter, tw.Gap2),
			ui.Icon(icon.Lock, css.Class(tw.W5, tw.H5, tw.ShrinkO, tw.TextDim)),
			Span(css.Class(tw.FontLG, tw.FontSemibold), uistate.T("authCards.passwordTitle")),
		),
		P(css.Class(tw.TextFaint, tw.FontXS), uistate.T("authCards.passwordIntro")),

		If(signedIn.Get() && code == "", Fragment(
			P(css.Class(tw.FontXS), Attr("data-testid", "password-auth-signedin"),
				IfElse(registering, Text(uistate.T("authCards.registerSuccess")), Text(uistate.T("authCards.loggedInAs", username.Get())))),
			Button(css.Class("btn btn-sm"), Type("button"), Attr("data-testid", "password-auth-different"),
				OnClick(onStartOver), uistate.T("authCards.useDifferentAccount")),
		)),

		// The one-time recovery code: shown exactly once, right after a
		// successful Register, then gone for good (TODOS.md C422).
		If(code != "", Div(css.Class("card", tw.Flex, tw.FlexCol, tw.Gap2), Attr("data-testid", "password-auth-recovery"),
			Span(css.Class(tw.FontSM, tw.FontSemibold), uistate.T("authCards.recoveryTitle")),
			P(css.Class(tw.TextFaint, tw.FontXS), uistate.T("authCards.recoveryIntro")),
			Div(css.Class("set-input", tw.FontLG), Attr("data-testid", "password-auth-recovery-code"), Text(code)),
			Button(css.Class("btn btn-sm btn-primary"), Type("button"), Attr("data-testid", "password-auth-recovery-dismiss"),
				OnClick(onDismissRecovery), uistate.T("authCards.recoveryDismiss")),
		)),

		If(!signedIn.Get() && code == "", Form(css.Class(tw.Flex, tw.FlexCol, tw.Gap2), OnSubmit(onSubmit),
			ui.Segmented(ui.SegmentedProps{
				Label:    uistate.T("authCards.modeGroupLabel"),
				Options:  modeOptions,
				Selected: mode.Get(),
				OnSelect: onMode,
			}),
			Input(css.Class("set-input"), Type("text"), Attr("autocomplete", "username"),
				Attr("aria-label", uistate.T("authCards.usernameLabel")), Attr("data-testid", "password-auth-username"),
				Placeholder(uistate.T("authCards.usernamePlaceholder")), OnInput(onUsernameInput), ui.FieldValue(username.Get())),
			Input(css.Class("set-input"), Type("password"),
				Attr("autocomplete", IfElseValue(registering || recovering, "new-password", "current-password")),
				Attr("aria-label", uistate.T("authCards.passwordLabel")), Attr("data-testid", "password-auth-password"),
				Placeholder(IfElseValue(registering || recovering, uistate.T("authCards.passwordPlaceholderRegister"), uistate.T("authCards.passwordPlaceholderLogin"))), OnInput(onPasswordInput), ui.FieldValue(password.Get())),
			If(recovering, Input(css.Class("set-input"), Type("text"), Attr("autocomplete", "one-time-code"),
				Attr("aria-label", uistate.T("authCards.recoveryCodeLabel")), Attr("data-testid", "password-auth-recovery-input"),
				Placeholder(uistate.T("authCards.recoveryCodePlaceholder")), OnInput(onRecoveryInput), ui.FieldValue(recoveryInput.Get()))),
			Button(css.Class("btn btn-primary"), Type("submit"), Attr("data-testid", "password-auth-submit"),
				DisabledIf(submitting.Get()),
				passwordAuthSubmitLabel(registering, recovering, submitting.Get())),
		)),
	)
}

// passwordAuthSubmitLabel picks the submit button's label/busy text for the
// current mode and in-flight state.
func passwordAuthSubmitLabel(registering, recovering, submitting bool) string {
	if registering {
		if submitting {
			return uistate.T("authCards.registering")
		}
		return uistate.T("authCards.registerSubmit")
	}
	if recovering {
		if submitting {
			return uistate.T("authCards.resetting")
		}
		return uistate.T("authCards.resetSubmit")
	}
	if submitting {
		return uistate.T("authCards.loggingIn")
	}
	return uistate.T("authCards.loginSubmit")
}

// IfElseValue returns a when cond is true, otherwise b — a plain-value
// counterpart to the framework's IfElse (which builds nodes), used here to
// pick between two string attribute values.
func IfElseValue[T any](cond bool, a, b T) T {
	if cond {
		return a
	}
	return b
}

// DeviceLinkCardProps configures which of this card's two jobs it is doing.
type DeviceLinkCardProps struct {
	// Primary promotes the card from a secondary "already have an account?"
	// disclosure to the tab's MAIN sign-in surface: always expanded, and
	// worded as activating this device rather than linking it to an account
	// that already exists elsewhere. Set on a server whose only way in is an
	// admin-minted activation code (Register disabled — see cloudtab.go's
	// activationOnly), where redeeming a code is not "another way in", it is
	// the way in.
	Primary bool
}

// DeviceLinkCard redeems a short-lived code minted elsewhere and turns it
// into a real session on this device (TODOS.md C421 client UI). It ONLY ever
// resolves an already-existing account — the code carries the identity; this
// card never creates one.
//
// Two shapes, same mechanism (see DeviceLinkCardProps.Primary): a collapsed
// "already have an account? link this device" footnote next to
// PasswordAuthCard's sign-in form, or the primary "activate this device" form
// on a server where an admin-minted activation code is the only way in.
// Standalone component (its own hooks) apart from that one prop.
func DeviceLinkCard(props DeviceLinkCardProps) uic.Node {
	prefsAtom := uistate.UsePrefs()
	noticeAtom := uistate.UseNotice()

	// Collapsed by default: linking an EXISTING device via a pairing code is
	// a secondary, occasional action, not the primary sign-in path. A Primary
	// card is read as open without consulting this state at all, so a prop
	// that flips after mount (discovery resolving) can never leave the card
	// stuck shut on stale initial state.
	expanded := uic.UseState(false)
	code := uic.UseState("")
	submitting := uic.UseState(false)
	linked := uic.UseState(false)
	idempotencyKey := uic.UseState("")

	notify := func(text string, isErr bool) { noticeAtom.Set(noticeAtom.Get().With(text, isErr)) }

	onToggleExpand := uic.UseEvent(func() { expanded.Set(!expanded.Get()) })

	onCodeInput := uic.UseEvent(func(v string) {
		code.Set(v)
		idempotencyKey.Set("")
	})

	onSubmit := uic.UseEvent(func() {
		pr := prefsAtom.Get().Normalize()
		normalized, err := normalizePairingCode(code.Get())
		if err != nil {
			if err == ErrPairingCodeMissing {
				notify(uistate.T("authCards.pairingCodeRequired"), true)
			} else {
				notify(uistate.T("authCards.pairingCodeInvalid"), true)
			}
			return
		}

		key := idempotencyKey.Get()
		if key == "" {
			key = newIdempotencyKey()
			idempotencyKey.Set(key)
		}

		submitting.Set(true)
		go func() {
			ctx := context.Background()
			// RedeemPairingCode is skip-listed server-side the same as
			// Register/Login (see this file's PasswordAuthCard.onSubmit for
			// the full rationale) — a brand-new device linking via a
			// portal-minted code has no session token yet either.
			token := effectiveServerToken(pr)
			if token == "" {
				token = "refresh"
			}
			var out backendrpc.TokenPairResponse
			err := invokeWorkerRPC(ctx, pr.ServerURL, token, backendrpc.MethodAuthRedeemPairingCode, backendrpc.RedeemPairingCodeRequest{
				PairingCode:    normalized,
				DeviceLabel:    customSyncDeviceLabel(),
				IdempotencyKey: key,
			}, &out)
			submitting.Set(false)
			if err != nil {
				notify(customSyncErrorMessage(err, uistate.T("authCards.linkFailed")), true)
				return
			}
			submitting.Set(true)
			persistAuthSessionThen(prefsAtom, pr.ServerURL, out, true, func(err error) {
				submitting.Set(false)
				if err != nil {
					notify("Sign-in could not be saved. Please try again.", true)
					return
				}
				linked.Set(true)
				notify(IfElseValue(props.Primary, uistate.T("authCards.activated"), uistate.T("authCards.deviceLinked")), false)
			})
		}()
	})

	onStartOver := uic.UseEvent(func() {
		linked.Set(false)
		code.Set("")
		idempotencyKey.Set("")
	})

	if !props.Primary && !expanded.Get() {
		return Div(Attr("data-testid", "device-link-collapsed"),
			Button(css.Class("btn-link", tw.FontXS, tw.TextDim), Type("button"), Attr("data-testid", "device-link-expand"),
				OnClick(onToggleExpand), uistate.T("authCards.haveAnAccount")),
		)
	}

	title := uistate.T("authCards.deviceLinkTitle")
	intro := uistate.T("authCards.deviceLinkIntro")
	submitLabel := uistate.T("authCards.linkDevice")
	doneLabel := uistate.T("authCards.deviceLinked")
	if props.Primary {
		title = uistate.T("authCards.activateTitle")
		intro = uistate.T("authCards.activateIntro")
		submitLabel = uistate.T("authCards.activate")
		doneLabel = uistate.T("authCards.activated")
	}

	return Div(css.Class("card", "device-link-card", tw.Mt1, tw.Flex, tw.FlexCol, tw.Gap2), Attr("data-testid", "device-link-card"),
		Div(css.Class(tw.Flex, tw.ItemsCenter, tw.Gap2),
			ui.Icon(icon.Repeat, css.Class(tw.W5, tw.H5, tw.ShrinkO, tw.TextDim)),
			Span(css.Class(tw.FontLG, tw.FontSemibold), title),
		),
		P(css.Class(tw.TextFaint, tw.FontXS), intro),

		If(linked.Get(), Fragment(
			P(css.Class(tw.FontXS), Attr("data-testid", "device-link-linked"), doneLabel),
			Button(css.Class("btn btn-sm"), Type("button"), Attr("data-testid", "device-link-different"),
				OnClick(onStartOver), uistate.T("authCards.linkAnotherDevice")),
		)),

		If(!linked.Get(), Fragment(
			Input(css.Class("set-input"), Type("text"), Attr("inputmode", "numeric"), Attr("autocomplete", "one-time-code"),
				Attr("aria-label", uistate.T("authCards.pairingCodeLabel")), Attr("data-testid", "device-link-code"),
				Placeholder(uistate.T("authCards.pairingCodePlaceholder")), OnInput(onCodeInput), ui.FieldValue(code.Get())),
			Button(css.Class("btn btn-primary"), Type("button"), Attr("data-testid", "device-link-submit"),
				DisabledIf(submitting.Get()), OnClick(onSubmit),
				IfElse(submitting.Get(), Text(uistate.T("authCards.linking")), Text(submitLabel))),
		)),
	)
}

// SetPasswordCard lets a device that is ALREADY signed in attach a username and
// password to its account, so the next sign-in on this or any other device needs
// no activation code from the operator.
//
// Collapsed by default and offered only once signed in: it is an upgrade to an
// existing session, never a way to create an account. That distinction is what
// keeps the deployment invite-only — Register stays blocked server-side
// (pairingOnlyAuthServer), and the only route to a credential runs through an
// activation code someone with admin access chose to mint.
func SetPasswordCard() uic.Node {
	prefsAtom := uistate.UsePrefs()
	noticeAtom := uistate.UseNotice()

	expanded := uic.UseState(false)
	username := uic.UseState("")
	password := uic.UseState("")
	submitting := uic.UseState(false)
	done := uic.UseState(false)
	recoveryCode := uic.UseState("")
	errMsg := uic.UseState("")

	notify := func(text string, isErr bool) { noticeAtom.Set(noticeAtom.Get().With(text, isErr)) }
	onToggle := uic.UseEvent(func() { expanded.Set(!expanded.Get()) })
	onUser := uic.UseEvent(func(v string) { username.Set(v); errMsg.Set("") })
	onPass := uic.UseEvent(func(v string) { password.Set(v); errMsg.Set("") })

	onSubmit := uic.UseEvent(func() {
		u := normalizeUsername(username.Get())
		pw := password.Get()
		if err := validateRegisterCredentials(u, pw); err != nil {
			switch err {
			case ErrUsernameRequired:
				errMsg.Set(uistate.T("authCards.usernameRequired"))
			case ErrPasswordRequired:
				errMsg.Set(uistate.T("authCards.passwordRequired"))
			case ErrPasswordTooShort:
				errMsg.Set(uistate.T("authCards.passwordTooShort", authMinPasswordLength))
			}
			return
		}
		submitting.Set(true)
		go func() {
			ctx := context.Background()
			pr := prefsAtom.Get().Normalize()
			var out backendrpc.SetPasswordResponse
			err := invokeWorkerRPC(ctx, pr.ServerURL, effectiveServerToken(pr), backendrpc.MethodAuthSetPassword,
				backendrpc.SetPasswordRequest{Username: u, Password: pw}, &out)
			submitting.Set(false)
			if err != nil {
				errMsg.Set(customSyncErrorMessage(err, uistate.T("authCards.pendingSetPasswordFailed")))
				return
			}
			// Never keep the plaintext around once the server has the hash.
			password.Set("")
			// Adopt the replacement session before anything else touches the
			// backend: the token this call was made with has just been revoked.
			if pair, ok := sessionFromSetPassword(out); ok {
				submitting.Set(true)
				persistAuthSessionThen(prefsAtom, pr.ServerURL, pair, true, func(err error) {
					submitting.Set(false)
					if err != nil {
						errMsg.Set("Your password changed, but this device could not save its replacement sign-in. Sign in again to reconnect.")
						return
					}
					recoveryCode.Set(strings.TrimSpace(out.RecoveryCode))
					done.Set(true)
					notify(uistate.T("authCards.pendingSetPasswordSuccess"), false)
				})
				return
			}
			recoveryCode.Set(strings.TrimSpace(out.RecoveryCode))
			done.Set(true)
			notify(uistate.T("authCards.pendingSetPasswordSuccess"), false)
		}()
	})
	onDismissRecovery := uic.UseEvent(func() { recoveryCode.Set("") })

	if done.Get() {
		return Div(css.Class("card", tw.Mt1, tw.Flex, tw.FlexCol, tw.Gap2), Attr("data-testid", "set-password-done"),
			P(css.Class(tw.FontXS, tw.TextDim), uistate.T("authCards.pendingSetPasswordSuccess")),
			If(recoveryCode.Get() != "", Fragment(
				Span(css.Class(tw.FontSM, tw.FontSemibold), uistate.T("authCards.recoveryTitle")),
				P(css.Class(tw.TextFaint, tw.FontXS), uistate.T("authCards.recoveryIntro")),
				Div(css.Class("set-input", tw.FontLG), Attr("data-testid", "set-password-recovery-code"), Text(recoveryCode.Get())),
				Button(css.Class("btn btn-sm btn-primary"), Type("button"), Attr("data-testid", "set-password-recovery-dismiss"),
					OnClick(onDismissRecovery), uistate.T("authCards.recoveryDismiss")),
			)),
		)
	}
	if !expanded.Get() {
		return Div(Attr("data-testid", "set-password-collapsed"),
			Button(css.Class("btn-link", tw.FontXS, tw.TextDim), Type("button"), Attr("data-testid", "set-password-expand"),
				OnClick(onToggle), uistate.T("authCards.setPasswordToggle")),
		)
	}
	return Div(css.Class("card", tw.Mt1, tw.Flex, tw.FlexCol, tw.Gap2), Attr("data-testid", "set-password-card"),
		Span(css.Class(tw.FontLG, tw.FontSemibold), uistate.T("authCards.pendingSetPasswordTitle")),
		P(css.Class(tw.TextFaint, tw.FontXS), uistate.T("authCards.setPasswordHint")),
		If(errMsg.Get() != "", P(css.Class(tw.FontXS, tw.TextDanger), errMsg.Get())),
		Input(css.Class("set-input"), Type("text"), Attr("autocomplete", "username"),
			Attr("aria-label", uistate.T("authCards.usernameLabel")), Attr("data-testid", "set-password-username"),
			Placeholder(uistate.T("authCards.usernamePlaceholder")), OnInput(onUser), ui.FieldValue(username.Get())),
		Input(css.Class("set-input"), Type("password"), Attr("autocomplete", "new-password"),
			Attr("aria-label", uistate.T("authCards.passwordLabel")), Attr("data-testid", "set-password-password"),
			Placeholder(uistate.T("authCards.passwordPlaceholderRegister")), OnInput(onPass), ui.FieldValue(password.Get())),
		Div(css.Class(tw.Flex, tw.Gap2, tw.Mt1),
			Button(css.Class("btn btn-sm btn-primary"), Type("button"), Attr("data-testid", "set-password-submit"),
				DisabledIf(submitting.Get()), OnClick(onSubmit),
				IfElse(submitting.Get(), Text(uistate.T("authCards.pendingSetPasswordSaving")), Text(uistate.T("authCards.pendingSetPasswordSubmit")))),
		),
	)
}
