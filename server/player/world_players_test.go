package player

import (
	"context"
	"testing"

	"github.com/df-mc/dragonfly/server/entity"
	"github.com/df-mc/dragonfly/server/world"
)

// Tx.Players yields the players of a World and nothing else, through adding, leaving and coming back.
func TestWorldPlayers(t *testing.T) {
	w := world.New()
	defer w.Close()
	count := func(tx *world.Tx) (n int) {
		for e := range tx.Players() {
			if _, ok := e.(*Player); !ok {
				t.Errorf("%T is no player", e)
			}
			n++
		}
		return n
	}
	if err := w.Do(func(tx *world.Tx) {
		a := tx.AddEntity(world.NewEntity(Type, Config{Name: "a"}))
		tx.AddEntity(world.NewEntity(Type, Config{Name: "b"}))
		tx.AddEntity(entity.NewText("x", a.Position()))
		if n := count(tx); n != 2 {
			t.Errorf("%d players, want 2", n)
		}
		h := tx.RemoveEntity(a)
		if n := count(tx); n != 1 {
			t.Errorf("%d players after one left, want 1", n)
		}
		tx.AddEntity(h)
		if n := count(tx); n != 2 {
			t.Errorf("%d players after they came back, want 2", n)
		}
	}).Wait(context.Background()); err != nil {
		t.Fatal(err)
	}
}
