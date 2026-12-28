package mcdb_test

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"testing"

	"github.com/df-mc/dragonfly/server/block"
	"github.com/df-mc/dragonfly/server/block/cube"
	"github.com/df-mc/dragonfly/server/entity"
	"github.com/df-mc/dragonfly/server/item"
	"github.com/df-mc/dragonfly/server/world"
	"github.com/df-mc/dragonfly/server/world/chunk"
	"github.com/df-mc/dragonfly/server/world/mcdb"
	"github.com/go-gl/mathgl/mgl64"
)

// disk is a DB that counts the columns written and fails to write any while full.
type disk struct {
	*mcdb.DB
	written int
	full    bool
}

func (d *disk) StoreChangedColumn(pos world.ChunkPos, dim world.Dimension, col *chunk.Column, sum uint64) (uint64, error) {
	if d.full {
		return 0, errors.New("disk is full")
	}
	now, err := d.DB.StoreChangedColumn(pos, dim, col, sum)
	if now == 0 || now != sum {
		d.written++
	}
	return now, err
}

func open(t *testing.T, dir string) (*world.World, *disk) {
	t.Helper()
	db, err := mcdb.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	d := &disk{DB: db}
	return world.Config{Synchronous: true, Provider: d, Entities: entity.DefaultRegistry, Log: slog.New(slog.DiscardHandler)}.New(), d
}

func do(t *testing.T, w *world.World, f func(tx *world.Tx)) {
	t.Helper()
	if err := w.Do(f).Wait(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// killed is what a server started after this one was killed finds: the files as they are now.
func killed(t *testing.T, dir string) *world.World {
	t.Helper()
	left := t.TempDir()
	if err := os.CopyFS(left, os.DirFS(dir)); err != nil {
		t.Fatal(err)
	}
	w, _ := open(t, left)
	t.Cleanup(func() { _ = w.Close() })
	return w
}

var stone, chest = cube.Pos{1, 1, 1}, cube.Pos{40, 1, 40}

func put(t *testing.T, w *world.World, slot, count int) {
	do(t, w, func(tx *world.Tx) {
		c, ok := tx.Block(chest).(block.Chest)
		if !ok {
			c = block.NewChest()
			tx.SetBlock(chest, c, nil)
		}
		// The way a session changes a chest: nothing tells the world.
		if err := c.Inventory(tx, chest).SetItem(slot, item.NewStack(item.Diamond{}, count)); err != nil {
			t.Error(err)
		}
	})
}

func holds(t *testing.T, w *world.World, slot, count int) {
	t.Helper()
	do(t, w, func(tx *world.Tx) {
		c, ok := tx.Block(chest).(block.Chest)
		if !ok {
			t.Errorf("no chest but %#v", tx.Block(chest))
			return
		}
		if s, _ := c.Inventory(tx, chest).Item(slot); s.Count() != count {
			t.Errorf("slot %d has %d, want %d", slot, s.Count(), count)
		}
	})
}

func TestOnlyChangedColumnsAreWritten(t *testing.T) {
	dir := t.TempDir()
	w, d := open(t, dir)
	do(t, w, func(tx *world.Tx) { tx.SetBlock(stone, block.Stone{}, nil) })
	put(t, w, 0, 5)
	w.Save()
	if d.written != 2 {
		t.Fatalf("wrote %d columns, want 2", d.written)
	}
	for range 3 {
		w.Save()
	}
	if d.written != 2 {
		t.Errorf("wrote columns without a change: %d", d.written-2)
	}
	do(t, w, func(tx *world.Tx) { tx.SetBlock(stone, block.Dirt{}, nil) })
	w.Save()
	if d.written != 3 {
		t.Errorf("wrote %d columns for one changed block", d.written-2)
	}
	put(t, w, 1, 7)
	w.Save()
	if d.written != 4 {
		t.Errorf("wrote %d columns for one changed chest", d.written-3)
	}
	// There and back again between two saves is no change.
	do(t, w, func(tx *world.Tx) { tx.SetBlock(stone, block.Stone{}, nil); tx.SetBlock(stone, block.Dirt{}, nil) })
	w.Save()
	if d.written != 4 {
		t.Error("wrote a column that is as it was stored")
	}
	k := killed(t, dir)
	holds(t, k, 0, 5)
	holds(t, k, 1, 7)
	do(t, k, func(tx *world.Tx) {
		if b := tx.Block(stone); b != (block.Dirt{}) {
			t.Errorf("block %#v", b)
		}
	})
	_ = w.Close()
}

// A chest that was loaded, not placed, is in a column nothing marks as changed.
func TestLoadedChestIsWritten(t *testing.T) {
	dir := t.TempDir()
	w, _ := open(t, dir)
	put(t, w, 0, 5)
	_ = w.Close()

	w, _ = open(t, dir)
	put(t, w, 1, 7)
	w.Save()
	holds(t, killed(t, dir), 1, 7)
	put(t, w, 2, 9) // changed right before it closes
	_ = w.Close()

	w, _ = open(t, dir)
	for slot, count := range []int{5, 7, 9} {
		holds(t, w, slot, count)
	}
	_ = w.Close()
}

func TestFailedColumnIsWrittenLater(t *testing.T) {
	dir := t.TempDir()
	w, d := open(t, dir)
	put(t, w, 0, 5)
	w.Save()
	d.full = true
	put(t, w, 1, 7)
	w.Save()
	holds(t, killed(t, dir), 1, 0)
	d.full = false
	w.Save() // nothing changed since the save that failed
	holds(t, killed(t, dir), 1, 7)
	// Back to what was stored before the failure.
	d.full = true
	put(t, w, 1, 8)
	w.Save()
	put(t, w, 1, 7)
	d.full = false
	w.Save()
	holds(t, killed(t, dir), 1, 7)
	_ = w.Close()
}

// An entity that went to another chunk is there after a restart, whichever chunk is stored first.
func TestEntityGoesToAnotherColumn(t *testing.T) {
	a, b := world.ChunkPos{0, 0}, world.ChunkPos{5, 0}
	for _, first := range []world.ChunkPos{a, b} {
		dir := t.TempDir()
		w, d := open(t, dir)
		do(t, w, func(tx *world.Tx) {
			tx.AddEntity(entity.NewItem(world.EntitySpawnOpts{Position: mgl64.Vec3{8, 1, 8}}, item.NewStack(item.Diamond{}, 3)))
		})
		w.Save()
		col, err := d.LoadColumn(a, world.Overworld)
		if err != nil || len(col.Entities) != 1 {
			t.Fatalf("%v %v", err, col)
		}
		gone, err := d.LoadColumn(a, world.Overworld)
		if err != nil {
			t.Fatal(err)
		}
		gone.Entities = nil
		cols := map[world.ChunkPos]*chunk.Column{a: gone, b: col}
		for _, pos := range []world.ChunkPos{first, {a[0] + b[0] - first[0], 0}} {
			if _, err := d.DB.StoreChangedColumn(pos, world.Overworld, cols[pos], 0); err != nil {
				t.Fatal(err)
			}
		}
		if got, err := d.LoadColumn(b, world.Overworld); err != nil || len(got.Entities) != 1 {
			t.Errorf("chunk %v stored first: the entity is gone (%v)", first, err)
		}
		if got, err := d.LoadColumn(a, world.Overworld); err != nil || len(got.Entities) != 0 {
			t.Errorf("chunk %v stored first: the entity is in both (%v)", first, err)
		}
		col.Entities = nil // and it can still be removed for good
		if _, err := d.DB.StoreChangedColumn(b, world.Overworld, col, 0); err != nil {
			t.Fatal(err)
		}
		if got, err := d.LoadColumn(b, world.Overworld); err != nil || len(got.Entities) != 0 {
			t.Errorf("removed entity came back (%v)", err)
		}
	}
}
