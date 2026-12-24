// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"errors"
	"strings"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/uistate"
)

// studioFormulaError turns an appstate/formula validation error into a plain,
// translated message instead of surfacing raw internal text such as
// `appstate: molecule "x" references itself` (#635).
func studioFormulaError(err error) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, kernel.ErrForbidden) || errors.Is(err, kernel.ErrConflict) || errors.Is(err, kernel.ErrNotFound) {
		return uistate.KernelProblem(err)
	}
	msg := strings.TrimPrefix(err.Error(), "appstate: ")
	switch {
	case strings.Contains(msg, "molecule needs a name and a formula"):
		return uistate.T("studio.errMolNeedBoth")
	case strings.Contains(msg, "molecule name is required"):
		return uistate.T("studio.errMolNameRequired")
	case strings.Contains(msg, "references itself"):
		if name := quotedPart(msg); name != "" {
			return uistate.T("studio.errMolSelfRef", name)
		}
		return uistate.T("studio.errMolInvalid")
	case strings.Contains(msg, "would create a reference cycle"):
		name := quotedPart(msg)
		cycle := ""
		if i := strings.Index(msg, "("); i >= 0 {
			if j := strings.Index(msg[i+1:], ")"); j >= 0 {
				cycle = msg[i+1 : i+1+j]
			}
		}
		if name != "" && cycle != "" {
			return uistate.T("studio.errMolCycle", name, cycle)
		}
		return uistate.T("studio.errMolInvalid")
	case strings.Contains(msg, "is a built-in variable"):
		if name := quotedPart(msg); name != "" {
			return uistate.T("studio.errMolReserved", name)
		}
		return uistate.T("studio.errSaveGeneric")
	case strings.Contains(msg, "is still used by"):
		name := quotedPart(msg)
		const marker = "is still used by "
		usedBy := ""
		if i := strings.Index(msg, marker); i >= 0 {
			rest := msg[i+len(marker):]
			if j := strings.Index(rest, " —"); j >= 0 {
				rest = rest[:j]
			}
			usedBy = strings.TrimSpace(rest)
		}
		if name != "" && usedBy != "" {
			return uistate.T("studio.errMolInUse", name, usedBy)
		}
		return uistate.T("studio.errSaveGeneric")
	case strings.Contains(msg, "invalid formula"):
		return uistate.T("studio.errMolInvalid")
	default:
		return uistate.T("studio.errSaveGeneric")
	}
}

// customFieldError formats custom-field save/delete failures through i18n /
// kernel problems rather than leaking raw Go errors (#635).
func customFieldError(err error) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, kernel.ErrForbidden) || errors.Is(err, kernel.ErrConflict) || errors.Is(err, kernel.ErrNotFound) {
		return uistate.KernelProblem(err)
	}
	msg := err.Error()
	if strings.Contains(msg, "already used by") {
		return uistate.T("cf.errDuplicateKey")
	}
	if strings.Contains(msg, "customField") || strings.Contains(msg, "is required") {
		return uistate.T("cf.errInvalid")
	}
	return uistate.T("studio.errSaveGeneric")
}

func quotedPart(s string) string {
	i := strings.Index(s, "\"")
	if i < 0 {
		return ""
	}
	j := strings.Index(s[i+1:], "\"")
	if j < 0 {
		return ""
	}
	return s[i+1 : i+1+j]
}
