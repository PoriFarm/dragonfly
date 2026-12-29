package blockinternal

import (
	"math"
	"testing"

	"github.com/df-mc/dragonfly/server/block"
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
