package mcdb_test

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/df-mc/dragonfly/server/block"
	"github.com/df-mc/dragonfly/server/block/cube"
	"github.com/df-mc/dragonfly/server/world"
)

// TestSaveMoved: only the marked chunk is written, once, and a kill right after finds it.
func TestSaveMoved(t *testing.T) {
	near, far := cube.Pos{40, 1, 40}, cube.Pos{200, 1, 200}
	dir := t.TempDir()
	w, disk := keptOpen(t, dir, keptSync)
	keptDo(t, w, func(tx *world.Tx) {
		tx.SetBlock(near, block.NewChest(), nil)
		tx.SetBlock(far, block.NewChest(), nil)
	})
	keptUse(t, w, near, 0, 5)
	keptUse(t, w, far, 0, 5)
	w.Save()
	keptUse(t, w, near, 0, 3)
	keptUse(t, w, far, 0, 3)
	keptDo(t, w, func(tx *world.Tx) {
		if tx.Moved() {
			t.Error("moved before anything was marked")
		}
		tx.MarkMoved(near)
		disk.full.Store(true)
		tx.SaveMoved()
		if !tx.Moved() {
			t.Error("a failed save forgot what was moved")
		}
		disk.full.Store(false)
		tx.SaveMoved()
		if tx.Moved() {
			t.Error("still moved after the save")
		}
		tx.MarkMoved(cube.Pos{-300, 1, -300}) // not loaded
		if tx.Moved() {
			t.Error("a chunk that is not loaded was marked")
		}
	})
	after := keptKilled(t, dir)
	if a, b := keptCount(t, after, near, 0), keptCount(t, after, far, 0); a != 3 || b != 5 {
		t.Errorf("%d in the marked chest, want 3; %d in the other, want 5", a, b)
	}
	_ = after.Close()
	_ = w.Close()
}

// TestSaveWaitsForTheBags: while the bags cannot be stored, chunks that items were moved in stay as they were
// stored, together with the bags; everything else is saved. Once the bags can be stored, so are they.
func TestSaveWaitsForTheBags(t *testing.T) {
	moved, other := cube.Pos{40, 1, 40}, cube.Pos{200, 1, 200}
	dir := t.TempDir()
	var can atomic.Bool
	var asked atomic.Int64
	w, _ := keptOpen(t, dir, world.Config{SaveInterval: 20 * time.Millisecond, BeforeSave: func(*world.Tx) bool {
		asked.Add(1)
		return can.Load()
	}})
	keptDo(t, w, func(tx *world.Tx) {
		tx.SetBlock(moved, block.NewChest(), nil)
		tx.SetBlock(other, block.NewChest(), nil)
	})
	keptUse(t, w, moved, 0, 5)
	keptUse(t, w, other, 0, 5)
	w.Save()
	keptDo(t, w, func(tx *world.Tx) { tx.MarkMoved(moved) })
	keptUse(t, w, moved, 0, 3)
	keptUse(t, w, other, 0, 3)
	saves := func() {
		t.Helper()
		for from, end := asked.Load(), time.Now().Add(20*time.Second); asked.Load() < from+3; time.Sleep(5 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatal("the world is not saved")
			}
		}
	}
	check := func(when string, want int) {
		t.Helper()
		after := keptKilled(t, dir)
		if a, b := keptCount(t, after, moved, 0), keptCount(t, after, other, 0); a != want || b != 3 {
			t.Errorf("%s: %d in the marked chest, want %d; %d in the other, want 3", when, a, want, b)
		}
		_ = after.Close()
	}
	saves()
	check("the bags cannot be stored", 5)
	can.Store(true)
	saves()
	check("they can again", 3)
	_ = w.Close()
}
