package player

import (
	"context"
	"testing"
	"time"

	"github.com/df-mc/dragonfly/server/entity"
	"github.com/df-mc/dragonfly/server/world"
	"github.com/go-gl/mathgl/mgl64"
)

// quits counts how often its player quit, as a player whose session ends does.
type quits struct {
	NopHandler
	n *int
}

func (q quits) HandleQuit(*Player) { *q.n++ }

// A player who only now arrived in a world views none of its chunks yet. Unloading unused chunks at that moment ended
// their session with "Connection closed." (2026-12-30), and closed what came along with them.
func TestArrivingPlayerOutlivesUnload(t *testing.T) {
	w := world.Config{ChunkUnloadInterval: time.Millisecond}.New()
	defer w.Close()
	do := func(f func(tx *world.Tx)) {
		t.Helper()
		if err := w.Do(f).Wait(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	left := 0
	var p, pet, far *world.EntityHandle
	do(func(tx *world.Tx) {
		p = world.NewEntity(Type, Config{Name: "a"})
		e := tx.AddEntityAt(p, mgl64.Vec3{15.5, 60, 8}).(*Player)
		e.Handle(quits{n: &left})
		pet = tx.AddEntity(entity.NewText("next to them, in the next chunk", mgl64.Vec3{16.5, 60, 8})).H()
		far = tx.AddEntity(entity.NewText("far off", mgl64.Vec3{500, 60, 8})).H()
		e.Teleport(mgl64.Vec3{15.5, 70, 8}) // as arriving somewhere does
	})
	time.Sleep(100 * time.Millisecond)
	do(func(tx *world.Tx) {
		if _, ok := p.Entity(tx); !ok || left != 0 {
			t.Errorf("the player was closed: there %v, quit %d times", ok, left)
		}
		if _, ok := pet.Entity(tx); !ok {
			t.Error("what came along was closed")
		}
		if _, ok := far.Entity(tx); ok {
			t.Error("chunks far from any player are not unloaded any more")
		}
	})
}
