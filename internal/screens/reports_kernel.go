// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"context"
	"slices"
	"strings"

	reportskernel "github.com/monstercameron/CashFlux/internal/kernel/reports"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/CashFlux/internal/viewcache"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

type reportsAnswer[T any] struct {
	value T
	err   error
}

var (
	reportKernelPageCache  = newViewCache[reportsAnswer[reportskernel.Page]](16)
	reportKernelClassCache = newViewCache[reportsAnswer[reportskernel.Page]](8)
	reportKernelListCache  = newViewCache[reportsAnswer[reportskernel.Page]](32)
	reportKernelTaxCache   = newViewCache[reportsAnswer[reportskernel.Page]](8)
)

// askReports queries the kernel's reports area, memoized by dataset revision, day, identity, and question.
func askReports[T any](cache *viewcache.Cache[string, reportsAnswer[T]], rev, day, question string, ask func(context.Context, reportskernel.API) (T, error)) (T, error) {
	key := strings.Join([]string{rev, day, uistate.ActiveIdentityID(), question}, "|")
	read := memoByRev(cache, key, func() (out reportsAnswer[T]) {
		host, err := uistate.Kernel()
		if err != nil {
			return reportsAnswer[T]{err: err}
		}
		out.value, out.err = ask(context.Background(), host.Reports)
		return out
	})
	return read.value, read.err
}

// reportUniqueMissing merges and sorts distinct currency codes missing exchange rates.
func reportUniqueMissing(lists ...[]string) []string {
	var all []string
	for _, list := range lists {
		all = append(all, list...)
	}
	if len(all) == 0 {
		return nil
	}
	slices.Sort(all)
	return slices.Compact(all)
}

// reportMissingNotice names currencies left out for lack of an exchange rate, with a link to Settings.
func reportMissingNotice(testID, textKey string, currencies []string) ui.Node {
	if len(currencies) == 0 {
		return Fragment()
	}
	return P(ClassStr("t-caption "+tw.ColorClass("text-down")),
		Attr("data-testid", testID), Attr("role", "status"),
		uistate.T(textKey, strings.Join(currencies, ", ")),
		" ",
		A(css.Class("btn-link"), Href(uistate.RoutePath("/settings")), uistate.T("rpta.noRateAddLink")),
	)
}
