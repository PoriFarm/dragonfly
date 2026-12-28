package mcdb_test

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/df-mc/dragonfly/server/block"
	"github.com/df-mc/dragonfly/server/block/cube"
	"github.com/df-mc/dragonfly/server/entity"
	"github.com/df-mc/dragonfly/server/item"
	"github.com/df-mc/dragonfly/server/world"
	"github.com/df-mc/dragonfly/server/world/chunk"
	"github.com/df-mc/dragonfly/server/world/mcdb"
	"github.com/go-gl/mathgl/mgl64"
)

// keptDisk is a DB that can be full.
type keptDisk struct {
	*mcdb.DB
	full   atomic.Bool
	failed atomic.Int32
}

func (d *keptDisk) StoreColumn(pos world.ChunkPos, dim world.Dimension, col *chunk.Column) error {
	if d.full.Load() {
		d.failed.Add(1)
		return errors.New("disk is full")
	}
	return d.DB.StoreColumn(pos, dim, col)
}

func (d *keptDisk) StoreChangedColumn(pos world.ChunkPos, dim world.Dimension, col *chunk.Column, sum uint64) (uint64, error) {
	if d.full.Load() {
		d.failed.Add(1)
		return 0, errors.New("disk is full")
	}
	return d.DB.StoreChangedColumn(pos, dim, col, sum)
}

func keptOpen(t *testing.T, dir string, conf world.Config) (*world.World, *keptDisk) {
	t.Helper()
	db, err := mcdb.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	d := &keptDisk{DB: db}
	conf.Provider, conf.Entities, conf.Log = d, entity.DefaultRegistry, slog.New(slog.DiscardHandler)
	return conf.New(), d
}

func keptDo(t *testing.T, w *world.World, f func(tx *world.Tx)) {
	t.Helper()
	if err := w.Do(f).Wait(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// keptKilled opens the files as they are now, as a server started after a kill does.
func keptKilled(t *testing.T, dir string) *world.World {
	t.Helper()
	left := t.TempDir()
	if err := os.CopyFS(left, os.DirFS(dir)); err != nil {
		t.Fatal(err)
	}
	w, _ := keptOpen(t, left, world.Config{Synchronous: true})
	return w
}

type keptViewer struct{ block.ContainerViewer }

func (keptViewer) ViewSlotChange(int, item.Stack) {}

var keptSync = world.Config{Synchronous: true}

// keptUse opens the container at pos as a player does, puts a stack in slot and closes it again.
func keptUse(t *testing.T, w *world.World, pos cube.Pos, slot, count int) {
	keptDo(t, w, func(tx *world.Tx) {
		c := tx.Block(pos).(block.Container)
		v := &keptViewer{}
		c.AddViewer(v, tx, pos)
		if err := c.Inventory(tx, pos).SetItem(slot, item.NewStack(item.Diamond{}, count)); err != nil {
			t.Error(err)
		}
		tx.Block(pos).(block.Container).RemoveViewer(v, tx, pos)
	})
}

func keptCount(t *testing.T, w *world.World, pos cube.Pos, slot int) (n int) {
	keptDo(t, w, func(tx *world.Tx) {
		if c, ok := tx.Block(pos).(block.Container); ok {
			s, _ := c.Inventory(tx, pos).Item(slot)
			n = s.Count()
		}
	})
	return n
}

// TestKeptInContainer: what is put in a container after its chunk was read from disk.
func TestKeptInContainer(t *testing.T) {
	pos := cube.Pos{40, 1, 40}
	for _, c := range []struct {
		name string
		put  func(tx *world.Tx)
		also func(tx *world.Tx) // something else in the same chunk after it was loaded
	}{
		{"chest", func(tx *world.Tx) { tx.SetBlock(pos, block.NewChest(), nil) }, nil},
		{"barrel", func(tx *world.Tx) { tx.SetBlock(pos, block.NewBarrel(), nil) }, nil},
		{"chest, a block changed too", func(tx *world.Tx) { tx.SetBlock(pos, block.NewChest(), nil) }, func(tx *world.Tx) { tx.SetBlock(pos.Add(cube.Pos{2}), block.Stone{}, nil) }},
	} {
		for _, end := range []string{"closed", "killed after a save"} {
			dir := t.TempDir()
			w, _ := keptOpen(t, dir, keptSync)
			keptDo(t, w, c.put)
			keptUse(t, w, pos, 0, 5)
			_ = w.Close()

			w, _ = keptOpen(t, dir, keptSync)
			if c.also != nil {
				keptDo(t, w, c.also)
			}
			keptUse(t, w, pos, 1, 7)
			var after *world.World
			if end == "closed" {
				_ = w.Close()
				after, _ = keptOpen(t, dir, keptSync)
			} else {
				w.Save()
				w.Save()
				after = keptKilled(t, dir)
			}
			old, now := keptCount(t, after, pos, 0), keptCount(t, after, pos, 1)
			if old != 5 || now != 7 {
				t.Errorf("%s, %s: %d of 5 and %d of 7 are left", c.name, end, old, now)
			}
			_ = after.Close()
		}
	}
}

// TestKeptWhileDiskFails: a chunk that is dropped while it cannot be saved.
func TestKeptWhileDiskFails(t *testing.T) {
	pos := cube.Pos{40, 1, 40}
	dir := t.TempDir()
	w, d := keptOpen(t, dir, world.Config{ChunkUnloadInterval: 100 * time.Millisecond, SaveInterval: time.Hour})
	l := world.NewLoader(2, w, world.NopViewer{})
	keptDo(t, w, func(tx *world.Tx) {
		l.Move(tx, pos.Vec3())
		l.Load(tx, 25)
		tx.SetBlock(pos, block.NewChest(), nil)
	})
	keptUse(t, w, pos, 0, 5)
	w.Save()
	d.full.Store(true)
	keptUse(t, w, pos, 1, 7)
	keptDo(t, w, func(tx *world.Tx) { l.Close(tx) }) // the player leaves
	time.Sleep(time.Second)
	d.full.Store(false) // the disk works again, the server never stopped
	if old, now := keptCount(t, w, pos, 0), keptCount(t, w, pos, 1); old != 5 || now != 7 || d.failed.Load() == 0 {
		t.Errorf("left while nothing could be saved (%d failures): %d of 5 and %d of 7 are left", d.failed.Load(), old, now)
	}
	_ = w.Close()
}

func keptItems(t *testing.T, w *world.World) (n int) {
	keptDo(t, w, func(tx *world.Tx) {
		for x := range 4 {
			tx.Block(cube.Pos{x*16 + 1, 60, 1}) // load it
		}
		for range tx.Entities() {
			n++
		}
	})
	return n
}

// TestKeptEntityThatMoved: an entity that went from one chunk to the next by itself.
func TestKeptEntityThatMoved(t *testing.T) {
	const tries = 12
	for _, c := range []struct {
		name             string
		fromMod, nextMod bool // whether a block was changed there since the chunk was loaded
	}{
		{"only the first chunk was changed", true, false},
		{"both chunks were changed", true, true},
		{"only the second chunk was changed", false, true},
		{"no chunk was changed", false, false},
	} {
		for _, end := range []string{"closed", "killed after one save", "killed after two saves", "picked up, then closed"} {
			var gone, twice, back int
			for range tries {
				dir := t.TempDir()
				w, _ := keptOpen(t, dir, keptSync)
				keptDo(t, w, func(tx *world.Tx) {
					for _, x := range []int{1, 17} {
						tx.SetBlock(cube.Pos{x, 60, 1}, block.Stone{}, nil)
					}
					tx.AddEntity(entity.NewItem(world.EntitySpawnOpts{Position: mgl64.Vec3{15.6, 200, 8}}, item.NewStack(item.Diamond{}, 3)))
				})
				_ = w.Close()

				w, _ = keptOpen(t, dir, keptSync)
				keptDo(t, w, func(tx *world.Tx) {
					for i, mod := range []bool{c.fromMod, c.nextMod} {
						p := cube.Pos{i*16 + 1, 62, 1}
						if tx.Block(p); mod {
							tx.SetBlock(p, block.Stone{}, nil)
						}
					}
					for e := range tx.Entities() {
						e.(*entity.Ent).SetVelocity(mgl64.Vec3{0.4, 0, 0})
					}
				})
				for range 6 {
					w.AdvanceTick()
				}
				moved := false
				keptDo(t, w, func(tx *world.Tx) {
					for e := range tx.Entities() {
						moved = e.Position()[0] > 16
						if end == "picked up, then closed" {
							_ = e.Close()
						}
					}
				})
				if !moved {
					t.Fatal("the entity did not move")
				}
				var after *world.World
				switch end {
				case "killed after one save":
					w.Save()
					after = keptKilled(t, dir)
					_ = w.Close()
				case "killed after two saves":
					w.Save()
					w.Save()
					after = keptKilled(t, dir)
					_ = w.Close()
				default:
					_ = w.Close()
					after, _ = keptOpen(t, dir, keptSync)
				}
				n := keptItems(t, after)
				_ = after.Close()
				switch {
				case end == "picked up, then closed":
					back += n
				case n == 0:
					gone++
				case n > 1:
					twice++
				}
			}
			if gone+twice+back > 0 {
				t.Errorf("%s, %s: of %d entities %d are gone, %d are there twice, %d came back", c.name, end, tries, gone, twice, back)
			}
		}
	}
}
