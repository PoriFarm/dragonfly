package block

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/df-mc/dragonfly/server/block/cube"
	"github.com/df-mc/dragonfly/server/item"
	"github.com/df-mc/dragonfly/server/item/potion"
	"github.com/df-mc/dragonfly/server/world"
)

// brokenViewer panics in every update of a furnace or brewing stand.
type brokenViewer struct{ world.NopViewer }

func (brokenViewer) ViewSlotChange(int, item.Stack) {}
func (brokenViewer) ViewFurnaceUpdate(_, _, _, _, _, _ time.Duration) {
	panic("broken furnace view")
}
func (brokenViewer) ViewBrewingUpdate(_, _ time.Duration, _, _, _, _ int32) {
	panic("broken brewing view")
}

// A furnace and a brewing stand that panic every tick stay unlocked, use and give no more than they should, and are not logged every tick.
func TestSmelterAndBrewerSurvivePanic(t *testing.T) {
	var out bytes.Buffer
	w := world.Config{Synchronous: true, Log: slog.New(slog.NewTextHandler(&out, nil))}.New()
	defer w.Close()
	f, b := NewFurnace(cube.North), NewBrewingStand()
	fp, bp := cube.Pos{1, 10, 1}, cube.Pos{3, 10, 1}
	water := item.Potion{Type: potion.Water()}
	w.Do(func(tx *world.Tx) {
		tx.SetBlock(fp, f, nil)
		tx.SetBlock(bp, b, nil)
		_ = f.Inventory(tx, fp).SetItem(0, item.NewStack(item.RawIron{}, 3))
		_ = f.Inventory(tx, fp).SetItem(1, item.NewStack(item.Coal{}, 2))
		_ = b.Inventory(tx, bp).SetItem(1, item.NewStack(water, 1))
		_ = b.Inventory(tx, bp).SetItem(0, item.NewStack(NetherWart{}, 2))
		_ = b.Inventory(tx, bp).SetItem(4, item.NewStack(item.BlazePowder{}, 2))
		f.AddViewer(brokenViewer{}, tx, fp)
		b.AddViewer(brokenViewer{}, tx, bp)
	})
	run := func(ticks int) {
		for range ticks {
			w.Do(func(tx *world.Tx) {
				for _, tick := range []func(){func() { tx.Block(fp).(Furnace).Tick(0, fp, tx) }, func() { b.Tick(0, bp, tx) }} {
					tx.Guard("block tick", tick)
				}
			})
		}
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		run(300)
		// Once whoever broke them is gone, they work again.
		w.Do(func(tx *world.Tx) {
			f.RemoveViewer(brokenViewer{}, tx, fp)
			b.RemoveViewer(brokenViewer{}, tx, bp)
		})
		run(420)
	}()
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Fatal("the world is stuck")
	}
	w.Do(func(tx *world.Tx) {
		in := f.Inventory(tx, fp)
		ore, _ := in.Item(0)
		coal, _ := in.Item(1)
		iron, _ := in.Item(2)
		if ore.Count()+iron.Count() != 3 || iron.Empty() || coal.Count() != 1 {
			t.Error("furnace", ore, coal, iron)
		}
		in = b.Inventory(tx, bp)
		wart, _ := in.Item(0)
		bottle, _ := in.Item(1)
		powder, _ := in.Item(4)
		// No recipe is registered here: only the powder is used, once.
		if wart.Count() != 2 || powder.Count() != 1 || bottle.Item() != any(water) {
			t.Error("brewing stand", wart, bottle, powder)
		}
	})
	if n := strings.Count(out.String(), "world callback panicked"); n == 0 || n > 4 {
		t.Errorf("logged %d times", n)
	}
}
