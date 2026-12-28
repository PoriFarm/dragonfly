package chunk

import (
	"bytes"
	"testing"

	"github.com/df-mc/dragonfly/server/block/cube"
)

// emptyRegistry knows air and one solid block.
type emptyRegistry struct{ BlockRegistry }

func (emptyRegistry) AirRuntimeID() uint32          { return 0 }
func (emptyRegistry) LightBlock(uint32) uint8       { return 0 }
func (emptyRegistry) FilteringBlock(r uint32) uint8 { return uint8(min(r, 1) * 15) }

// TestEmptyChunkShares: a chunk without blocks keeps no light or biomes of its own, and changing one chunk does not
// reach another.
func TestEmptyChunkShares(t *testing.T) {
	r := cube.Range{-64, 319}
	a, b := New(emptyRegistry{}, r), New(emptyRegistry{}, r)
	LightArea([]*Chunk{a}, 0, 0).Fill()
	for i, sub := range a.sub {
		if &sub.skyLight[0] != fullLightPtr || &sub.blockLight[0] != noLightPtr {
			t.Fatal("light is not shared in section", i)
		}
	}
	a.SetBiome(3, 70, 4, 7)
	a.SetBiome(3, 100, 4, 0)
	if a.Biome(3, 70, 4) != 7 || a.Biome(4, 70, 4) != 0 || b.Biome(3, 70, 4) != 0 || noBiomes.At(3, 6, 4) != 0 || a.biomes[a.SubIndex(100)] != noBiomes {
		t.Fatal("biome reached the shared storage")
	}
	c := a.Clone()
	c.SetBiome(3, 70, 4, 9)
	c.SetBiome(3, 0, 4, 9)
	if a.Biome(3, 70, 4) != 7 || a.Biome(3, 0, 4) != 0 {
		t.Fatal("clone reached the original")
	}

	// A roof: light below it is worked out as before, and the shared slices stay what they are.
	for x := uint8(0); x < 16; x++ {
		for z := uint8(0); z < 16; z++ {
			b.SetBlock(x, 40, z, 0, 1)
		}
	}
	LightArea([]*Chunk{b}, 0, 0).Fill()
	if b.SkyLight(5, 41, 5) != 15 || b.SkyLight(5, 200, 5) != 15 || b.SkyLight(5, 40, 5) != 0 || b.SkyLight(5, 39, 5) != 0 || b.SkyLight(5, -60, 5) != 0 {
		t.Fatal("light around a roof", b.SkyLight(5, 41, 5), b.SkyLight(5, 200, 5), b.SkyLight(5, 40, 5), b.SkyLight(5, 39, 5), b.SkyLight(5, -60, 5))
	}
	if !bytes.Equal(fullLight, bytes.Repeat([]byte{0xff}, 2048)) || !bytes.Equal(noLight, make([]byte, 2048)) {
		t.Fatal("shared light was changed")
	}
}
