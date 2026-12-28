// SPDX-License-Identifier: MIT

package smartengine

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/smart"
)

func TestEveryEngineIsAFreeFeatureOfTheCatalog(t *testing.T) {
	for code := range engines {
		if f, known := smart.ByCode(code); !known || f.Tier != smart.TierFree {
			t.Errorf("%s is not a free feature of the catalog", code)
		}
	}
	for code := range subsBacked {
		if !HasEngine(code) {
			t.Errorf("%s reads the subscriptions and has no engine", code)
		}
	}
}
