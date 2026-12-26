package mcdb_test

import (
	"os"
	"testing"

	"github.com/df-mc/dragonfly/server/block"
	"github.com/df-mc/dragonfly/server/block/cube"
	"github.com/df-mc/dragonfly/server/entity"
	"github.com/df-mc/dragonfly/server/item"
	"github.com/df-mc/dragonfly/server/world"
	"github.com/go-gl/mathgl/mgl64"
)

// Chunks 2 and 3 meet between x=47 and x=48.
var keptWest, keptEast = cube.Pos{47, 1, 40}, cube.Pos{48, 1, 40}

// keptDouble places a double chest with one half on either side of the border.
func keptDouble(tx *world.Tx) {
	half := func(other cube.Pos) world.Block {
		return block.NewChest().DecodeNBT(map[string]any{"pairx": int32(other[0]), "pairz": int32(other[2])}).(world.Block)
	}
	tx.SetBlock(keptWest, half(keptEast), nil)
	tx.SetBlock(keptEast, half(keptWest), nil)
}

// TestKeptDoubleChestOverBorder: a double chest of which each half is in another chunk.
func TestKeptDoubleChestOverBorder(t *testing.T) {
	for _, from := range []cube.Pos{keptWest, keptEast} {
		for _, end := range []string{"closed", "killed after a save"} {
			dir := t.TempDir()
			w, _ := keptOpen(t, dir, keptSync)
			keptDo(t, w, keptDouble)
			keptUse(t, w, from, 0, 5)
			keptUse(t, w, from, 30, 6)
			_ = w.Close()

			w, _ = keptOpen(t, dir, keptSync)
			keptUse(t, w, from, 1, 7)
			keptUse(t, w, from, 31, 8)
			after := w
			if end == "closed" {
				_ = w.Close()
				after, _ = keptOpen(t, dir, keptSync)
			} else {
				w.Save()
				after = keptKilled(t, dir)
			}
			for slot, want := range map[int]int{0: 5, 30: 6, 1: 7, 31: 8} {
				if n := keptCount(t, after, from, slot); n != want {
					t.Errorf("double chest %v, %s, slot %d: %d of %d are left", from, end, slot, n, want)
				}
			}
			_ = after.Close()
		}
	}
}

// TestKeptChestBesideBorder: a single chest at the border, used by someone who came in on its own side of the
// border or on the other side.
func TestKeptChestBesideBorder(t *testing.T) {
	for name, x := range map[string]float64{"same side": 46.5, "other side": 48.5} {
		dir := t.TempDir()
		w, _ := keptOpen(t, dir, keptSync)
		keptDo(t, w, func(tx *world.Tx) { tx.SetBlock(keptWest, block.NewChest(), nil) })
		keptUse(t, w, keptWest, 0, 5)
		_ = w.Close()

		w, _ = keptOpen(t, dir, keptSync)
		keptDo(t, w, func(tx *world.Tx) {
			tx.AddEntity(entity.NewItem(world.EntitySpawnOpts{Position: mgl64.Vec3{x, 1, 40.5}}, item.NewStack(item.Coal{}, 1)))
		})
		keptUse(t, w, keptWest, 1, 7)
		_ = w.Close()
		w, _ = keptOpen(t, dir, keptSync)
		if old, now := keptCount(t, w, keptWest, 0), keptCount(t, w, keptWest, 1); old != 5 || now != 7 {
			t.Errorf("chest at %v, opened from the %s: %d of 5 and %d of 7 are left", keptWest, name, old, now)
		}
		_ = w.Close()
	}
}

// TestKeptOtherBuild writes a world to KEPT_WRITE or checks the one in KEPT_READ, for two builds to read each other's.
func TestKeptOtherBuild(t *testing.T) {
	single := cube.Pos{8, 1, 8}
	if dir := os.Getenv("KEPT_WRITE"); dir != "" {
		w, _ := keptOpen(t, dir, keptSync)
		keptDo(t, w, func(tx *world.Tx) {
			keptDouble(tx)
			tx.SetBlock(single, block.NewChest(), nil)
			tx.SetBlock(cube.Pos{20, 1, 8}, block.Stone{}, nil)
			tx.AddEntity(entity.NewItem(world.EntitySpawnOpts{Position: mgl64.Vec3{1.5, 60, 1.5}}, item.NewStack(item.Diamond{}, 3)))
		})
		keptUse(t, w, single, 2, 9)
		keptUse(t, w, keptWest, 3, 10)
		keptUse(t, w, keptWest, 33, 11)
		w.Save()
		_ = w.Close()
		return
	}
	dir := os.Getenv("KEPT_READ")
	if dir == "" {
		t.Skip("no world of another build")
	}
	w, _ := keptOpen(t, dir, keptSync)
	a, b, c := keptCount(t, w, single, 2), keptCount(t, w, keptWest, 3), keptCount(t, w, keptWest, 33)
	stone := false
	keptDo(t, w, func(tx *world.Tx) { _, stone = tx.Block(cube.Pos{20, 1, 8}).(block.Stone) })
	if n := keptItems(t, w); a != 9 || b != 10 || c != 11 || n != 1 || !stone {
		t.Errorf("read %d of 9, %d of 10, %d of 11, %d of 1 entities, stone %v", a, b, c, n, stone)
	}
	_ = w.Close()
}
