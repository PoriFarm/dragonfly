package blockinternal

import (
	"math"
	"reflect"
	"testing"

	"github.com/df-mc/dragonfly/server/block"
	"github.com/df-mc/dragonfly/server/block/customblock"
	"github.com/df-mc/dragonfly/server/item"
	"github.com/df-mc/dragonfly/server/world"
)

type minedBlock struct {
	block.Stone
	hardness float64
}

func (b minedBlock) BreakInfo() block.BreakInfo {
	return block.BreakInfo{Hardness: b.hardness, Harvestable: func(item.Tool) bool { return true }, Effective: func(item.Tool) bool { return false }}
}

// The client takes 1.5 seconds per unit of the value, so that a block any hand may harvest has its hardness as value.
func TestMiningValueIsAHardness(t *testing.T) {
	for _, h := range []float64{0, 0.5, 1, 2, 5, 20} {
		if v := MiningValue(world.Block(minedBlock{hardness: h})); math.Abs(float64(v)-h) > 0.05 {
			t.Errorf("hardness %v is sent as %v", h, v)
		}
	}
}

// What a model leaves out next to its neighbours, and whether it can be clicked, is part of what the client is sent.
func TestGeometryCullingAndNoSelection(t *testing.T) {
	c := componentsFromProperties(customblock.Properties{Geometry: "geometry.a", Culling: "a:culling.b", CullingLayer: "a:c", NoSelection: true})
	want := map[string]any{"identifier": "geometry.a", "culling": "a:culling.b", "culling_layer": "a:c"}
	if g := c["minecraft:geometry"]; !reflect.DeepEqual(g, want) {
		t.Errorf("the geometry is sent as %v", g)
	}
	if s := c["minecraft:selection_box"]; !reflect.DeepEqual(s, map[string]any{"enabled": false, "origin": []float32{-8, 0, -8}, "size": []float32{16, 16, 16}}) {
		t.Errorf("the selection box is sent as %v", s)
	}
	c = componentsFromProperties(customblock.Properties{Geometry: "geometry.a"})
	if g := c["minecraft:geometry"]; !reflect.DeepEqual(g, map[string]any{"identifier": "geometry.a"}) || c["minecraft:selection_box"] != nil {
		t.Errorf("a plain block is sent as %v", c)
	}
}
