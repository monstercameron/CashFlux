// SPDX-License-Identifier: MIT

package dashboardview

import (
	"maps"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/monstercameron/CashFlux/internal/dashlayout"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/widgetcfg"
	"github.com/monstercameron/CashFlux/internal/widgetvis"
)

// LayoutInput is the complete configurable surface. Financial revisions are
// intentionally absent: edits to transactions do not change placement schemas.
// The host supplies current defaults so registry/spec changes are explicit too.
type LayoutInput struct {
	Instance uint64
	Ready    bool
	Items    []dashlayout.Item
	Configs  map[string]widgetcfg.Config
	Hidden   widgetvis.Set
	// Specs are the saved contents by tile.
	Specs    map[string]domain.WidgetSpec
	Defaults map[string]domain.WidgetSpec
}

// LayoutEntry is either a validated placement or a graph-published card.
type LayoutEntry struct {
	Placement *domain.Placement
	Published dashlayout.Item
}

// PreparedLayout is shared and read-only. Entries are the shown tiles in order, including
// graph-published cards.
type PreparedLayout struct {
	Entries []LayoutEntry
	Hero    *domain.Placement
}

type layoutEntry struct {
	input  LayoutInput
	layout *PreparedLayout
}

// LayoutCache retains at most two immutable configurations. Equality checks
// typed inputs without JSON encoding or schema validation on a warm render.
type LayoutCache struct {
	mu      sync.Mutex
	entries []layoutEntry
	builds  atomic.Uint64
}

// Prepare returns a shared immutable layout and whether its configuration was cached.
func (c *LayoutCache) Prepare(input LayoutInput) (*PreparedLayout, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for i, entry := range c.entries {
		if reflect.DeepEqual(entry.input, input) {
			copy(c.entries[i:], c.entries[i+1:])
			c.entries[len(c.entries)-1] = entry
			return entry.layout, true
		}
	}
	frozen := cloneLayoutInput(input)
	c.builds.Add(1)
	result := buildLayout(frozen)
	if len(c.entries) == 2 {
		c.entries = c.entries[1:]
	}
	c.entries = append(c.entries, layoutEntry{input: frozen, layout: result})
	return result, false
}

// Builds counts configurations actually validated and serialized.
func (c *LayoutCache) Builds() uint64 { return c.builds.Load() }

func buildLayout(in LayoutInput) *PreparedLayout {
	result := &PreparedLayout{}
	if in.Ready {
		for _, item := range in.Items {
			if in.Hidden.IsHidden(item.ID) {
				continue
			}
			spec, builtin := in.Defaults[item.ID]
			if builtin {
				spec.Settings = in.Configs[item.ID]
				if spec.Settings == nil {
					spec.Settings = widgetcfg.Config{}
				}
				if saved, ok := in.Specs[item.ID]; ok {
					spec = OverlayStoredSpec(spec, saved)
				}
			} else if strings.HasPrefix(item.ID, "us:") {
				var found bool
				spec, found = in.Specs[item.ID]
				if !found {
					continue
				}
			} else if strings.HasPrefix(item.ID, "wb:") {
				result.Entries = append(result.Entries, LayoutEntry{Published: item})
				continue
			} else {
				continue
			}
			placement := domain.Placement{SchemaVersion: domain.WidgetSpecVersion, ID: item.ID, Surface: "dashboard", Spec: spec, Layout: item}
			if placement.Validate() == nil {
				result.Entries = append(result.Entries, LayoutEntry{Placement: &placement})
			}
		}
	}
	if spec, ok := in.Defaults["hero"]; ok {
		hero := domain.Placement{SchemaVersion: domain.WidgetSpecVersion, ID: "hero", Surface: "dashboard", Spec: spec, Layout: dashlayout.Item{ID: "hero", ColSpan: 4, RowSpan: 2}}
		if hero.Validate() == nil {
			result.Hero = &hero
		}
	}
	return result
}

// OverlayStoredSpec restores only configurable presentation; structural built-in
// bindings continue to follow the current registry definition.
func OverlayStoredSpec(def, saved domain.WidgetSpec) domain.WidgetSpec {
	if saved.Content.Mode == domain.LayoutCustom && len(saved.Content.Blocks) > 0 {
		def.Content = saved.Content
	}
	if !saved.Style.Empty() {
		def.Style = saved.Style
	}
	if saved.Title != "" {
		def.Title = saved.Title
	}
	return def
}
func cloneLayoutInput(in LayoutInput) LayoutInput {
	in.Items = slices.Clone(in.Items)
	in.Hidden = maps.Clone(in.Hidden)
	configs := make(map[string]widgetcfg.Config, len(in.Configs))
	for id, config := range in.Configs {
		configs[id] = maps.Clone(config)
	}
	if in.Configs != nil {
		in.Configs = configs
	}
	in.Specs, in.Defaults = cloneSpecs(in.Specs), cloneSpecs(in.Defaults)
	return in
}

func cloneSpecs(specs map[string]domain.WidgetSpec) map[string]domain.WidgetSpec {
	specs = maps.Clone(specs)
	for id, spec := range specs {
		specs[id] = cloneSpec(spec)
	}
	return specs
}

func cloneSpec(spec domain.WidgetSpec) domain.WidgetSpec {
	if spec.Scalar != nil {
		scalar := *spec.Scalar
		spec.Scalar = &scalar
	}
	if spec.Pipeline != nil {
		pipeline := *spec.Pipeline
		pipeline.Transform = slices.Clone(pipeline.Transform)
		spec.Pipeline = &pipeline
	}
	spec.Settings = maps.Clone(spec.Settings)
	spec.Graph = slices.Clone(spec.Graph)
	spec.Content.Blocks = slices.Clone(spec.Content.Blocks)
	return spec
}
