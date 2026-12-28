package session

import (
	"testing"
	"time"

	"github.com/df-mc/dragonfly/server/block/cube"
	"github.com/df-mc/dragonfly/server/world"
	"github.com/df-mc/dragonfly/server/world/chunk"
)

func arrivalGround(air bool) *chunk.Chunk {
	c := chunk.New(world.DefaultBlockRegistry, cube.Range{-64, 319})
	if !air {
		c.SetBlock(0, 0, 0, 0, 1)
	}
	return c
}

// Nearby ground is hurried past the client's answers, no more than there is of it, and the usual pace returns after.
func TestArrivalPace(t *testing.T) {
	defer SetArrivalChunksPerTick(int(arrivalChunksPerTick.Load()))
	SetArrivalChunksPerTick(16)
	var a arrivalWatch
	now := time.Now()
	if load, _ := a.tick(0, 0, 0, now); load != chunksPerTick {
		t.Fatalf("usual pace %d", load)
	}
	if load, _ := a.tick(5, 0, maxChunkTransactions, now); load != 0 {
		t.Fatalf("usual pace with every answer owed: %d", load)
	}
	if !a.move(world.ChunkPos{10, 10}, true, now) {
		t.Fatal("changing worlds is an arrival")
	}
	for _, c := range []struct{ queued, answers, want int }{{37, 0, 16}, {21, 16, 16}, {5, 32, 5}, {2, 0, 4}, {0, 32, -24}, {0, 0, 4}} {
		if load, done := a.tick(c.queued, 0, c.answers, now); load != c.want || done != nil {
			t.Errorf("%+v: load %d, done %v", c, load, done)
		}
	}
	SetArrivalChunksPerTick(0)
	if load, _ := a.tick(37, 0, 0, now); load != chunksPerTick {
		t.Errorf("switched off: load %d", load)
	}
}

func TestArrivalReport(t *testing.T) {
	w := world.New() // the first world finalizes the block registry
	defer w.Close()
	var a arrivalWatch
	start := time.Now()
	at := func(ms int) time.Time { return start.Add(time.Duration(ms) * time.Millisecond) }
	centre := world.ChunkPos{0, 0}
	a.move(centre, true, start)
	if a.move(world.ChunkPos{arrivalRadius, 0}, false, start) || !a.watching() {
		t.Fatal("walking is not an arrival")
	}
	near := make([]world.ChunkPos, 0, len(a.near))
	for pos := range a.near {
		near = append(near, pos)
	}
	if len(near) != 37 {
		t.Fatalf("%d chunks watched", len(near))
	}
	a.sent(world.ChunkPos{9, 9}, arrivalGround(false), at(1))
	blobs := map[uint64]struct{}{7: {}}
	for i, pos := range near {
		a.sent(pos, arrivalGround(i == 0), at(100+i))
		if i > 0 { // the chunk of air is never asked for
			if !a.shown(pos) {
				t.Fatal("a nearby chunk was not known")
			}
		}
	}
	a.await(blobs)
	if _, done := a.tick(0, 0, 1, at(200)); done != nil {
		t.Fatal("done with an answer owed")
	}
	delete(blobs, 7)
	_, done := a.tick(0, 0, 0, at(250))
	if done == nil {
		t.Fatal("not done")
	}
	want := Arrival{World: true, Near: 37, First: 100 * time.Millisecond, Sent: 136 * time.Millisecond, Taken: 250 * time.Millisecond, Client: 1}
	if *done != want {
		t.Fatalf("report %+v, want %+v", *done, want)
	}
	if _, again := a.tick(0, 0, 0, at(300)); again != nil || a.watching() {
		t.Fatal("reported twice")
	}
}

// A client that never asks for the ground does not keep the watch, and with it the faster pace, for good; a jump
// within sight only waits for what is new.
func TestArrivalEnds(t *testing.T) {
	var a arrivalWatch
	now := time.Now()
	a.move(world.ChunkPos{}, true, now)
	if _, done := a.tick(0, 0, 0, now.Add(arrivalTimeout+time.Second)); done == nil || done.Left != 37 || done.Taken != 0 {
		t.Fatalf("timed out: %+v", done)
	}
	if !a.move(world.ChunkPos{arrivalRadius + 1, 0}, false, now) {
		t.Fatal("a jump is an arrival")
	}
	a.have(func(pos world.ChunkPos) bool { return true })
	if _, done := a.tick(0, 0, 0, now); done == nil || done.Left != 0 || done.World {
		t.Fatalf("everything was there already: %+v", done)
	}
}
