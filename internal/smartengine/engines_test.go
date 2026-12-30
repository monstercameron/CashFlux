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

// A formula can ask how many features are on. The catalog answers that without the engines, so both have to agree.
func TestTheCatalogKnowsWhichFeaturesHaveAnEngine(t *testing.T) {
	for _, f := range smart.Catalog() {
		if smart.HasRule(f.Code) != HasEngine(f.Code) {
			t.Errorf("%s: the catalog says %v, and there is an engine: %v", f.Code, smart.HasRule(f.Code), HasEngine(f.Code))
		}
	}
	if smart.HasRule("SMART-X99") {
		t.Error("a feature that does not exist has a rule")
	}
}
